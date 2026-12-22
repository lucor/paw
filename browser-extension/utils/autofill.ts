// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { Browser, browser } from "wxt/browser";
import {
  buildFillParams,
  type FillCommand,
  type FillStart,
  type FillTarget,
  isCredentialRequest,
  isFillCommand,
  isFillId,
  isTargetDocument,
} from "./autofill-messages.ts";
import {
  type CredentialResult,
  isCredentialField,
  isObject,
} from "./browser-protocol.ts";
import { REQUEST_TIMEOUT_MS } from "./native-messaging.ts";
import { extractPageOrigin } from "./popup-search.ts";
import type { AuthorizationSession, FillGuard } from "./session.ts";

// ShortcutTarget leaves account selection to the guarded operation.
type ShortcutTarget = FillTarget & {
  type: "shortcut";
};

/**
 * FillOperation handles one popup or keyboard request in a specific browser tab.
 * It keeps track of the page and the connection to Paw. Once cancelled,
 * the request stays cancelled even if the user returns to the same page.
 */
class FillOperation implements FillGuard {
  readonly id = crypto.randomUUID();
  readonly expires = Date.now() + REQUEST_TIMEOUT_MS;
  private readonly stopped = Promise.withResolvers<false>();
  // started prevents redemption before delivery to a verified instance.
  private started = false;
  private consumed = false;
  private cancelled = false;

  // constructor binds the operation to the original target and connection.
  constructor(
    readonly api: typeof browser,
    readonly target: FillCommand | ShortcutTarget,
    readonly origin: string,
    readonly connection: AbortSignal,
  ) {}

  /** valid checks whether the operation can still use the same connection to Paw. */
  valid() {
    return (
      !this.cancelled && !this.connection.aborted && Date.now() < this.expires
    );
  }

  /**
   * hasWindowFocus checks whether the target window or its popup has focus.
   * Chrome on macOS can say the window lost focus when its own popup has focus.
   */
  private async hasWindowFocus(win: Browser.windows.Window) {
    if (win.focused) return true;
    const popupWindow = await this.api.runtime
      .sendMessage("fill.focus")
      .catch(() => null);
    if (popupWindow === this.target.windowId) {
      return (
        (await this.api.windows.getLastFocused()).id === this.target.windowId
      );
    }
    // The popup may have closed. Check the window again.
    return (await this.api.windows.get(this.target.windowId)).focused;
  }

  // verifyTarget also checks the retained shortcut plan once the page has requested credentials.
  async verifyTarget() {
    try {
      const [tab, win] = await Promise.all([
        this.api.tabs.get(this.target.tabId),
        this.api.windows.get(this.target.windowId),
      ]);
      if (this.consumed && this.target.type === "shortcut") {
        const valid: unknown = await this.api.tabs.sendMessage(
          this.target.tabId,
          {
            type: "fill.check",
            id: this.id,
          },
          {
            frameId: 0,
          },
        );
        if (valid !== true) return false;
      }
      return (
        this.valid() &&
        (await this.hasWindowFocus(win)) &&
        win.id === this.target.windowId &&
        tab.active &&
        tab.windowId === win.id &&
        tab.id === this.target.tabId &&
        tab.url === this.target.url &&
        tab.status === "complete" &&
        !tab.pendingUrl
      );
    } catch {
      return false;
    }
  }

  /** cancel ends the fill and releases anyone waiting for its result. */
  private cancel = () => {
    this.cancelled = true;
    this.stopped.resolve(false);
  };

  /** onTabActivated cancels when the user selects another tab in the target window. */
  private onTabActivated = ({
    tabId,
    windowId,
  }: Browser.tabs.OnActivatedInfo) => {
    if (windowId === this.target.windowId && tabId !== this.target.tabId)
      this.cancel();
  };

  /** onWindowFocusChanged cancels when focus leaves the target window. */
  private onWindowFocusChanged = (id: number) => {
    if (id !== this.target.windowId) this.cancel();
  };

  /** onTabUpdated cancels on reload because the document can change at the same URL. */
  private onTabUpdated = (id: number, change: Browser.tabs.OnUpdatedInfo) => {
    if (
      id === this.target.tabId &&
      (change.status === "loading" || change.url !== undefined)
    )
      this.cancel();
  };

  /** onTabRemoved cancels when the target tab closes or leaves its window. */
  private onTabRemoved = (id: number) => {
    if (id === this.target.tabId) this.cancel();
  };

  // resolveLogin opens the popup in the original window when the account is unclear.
  private async resolveLogin(
    target: ShortcutTarget,
    session: AuthorizationSession,
    fields: unknown,
  ): Promise<FillCommand | undefined> {
    const outcome = await session.search({
      url: this.origin,
    });
    if (
      outcome.kind !== "success" ||
      !this.valid() ||
      session.connection !== this.connection
    )
      return;
    const { logins, truncated, vaults } = outcome.result;
    const matches = logins.filter((login) => login.matches_origin);
    if (
      truncated ||
      vaults.some((vault) => vault.locked) ||
      matches.length > 1
    ) {
      // The popup starts fresh. Never resume this operation after selection.
      if (
        (await this.verifyTarget()) &&
        this.valid() &&
        session.connection === this.connection
      )
        await this.api.action.openPopup({
          windowId: target.windowId,
        });
      return;
    }
    const [login] = matches;
    if (
      !login?.urls.some((url) => extractPageOrigin(url) === this.origin) ||
      (!login.has_totp && Array.isArray(fields) && fields.includes("totp"))
    )
      return;
    return {
      ...target,
      type: "login.fill",
      vault_id: login.vault_id,
      item_id: login.item_id,
    };
  }

  // redeem consumes the document request before waiting for a shortcut search.
  async redeem(
    message: Record<string, unknown>,
    sender: Browser.runtime.MessageSender,
    session: AuthorizationSession,
  ): Promise<CredentialResult | false> {
    if (
      !this.started ||
      !this.valid() ||
      this.consumed ||
      message.id !== this.id
    )
      return false;
    if (!isTargetDocument(sender, this.target, this.origin)) return false;

    let target = this.target;
    if (target.type === "shortcut") {
      this.consumed = true;
      const selected = await this.resolveLogin(target, session, message.fields);
      if (!selected || !this.valid() || session.connection !== this.connection)
        return false;
      target = selected;
    }
    const params = buildFillParams(target, this.origin, message.fields);
    if (!params) return false;
    this.consumed = true;

    // Stop the document from waiting as soon as the fill is cancelled.
    // Paw's connection still waits for the reply or timeout before sending the next request.
    const outcome = await Promise.race([
      session.fill(params, this),
      this.stopped.promise,
    ]);
    if (outcome === false || outcome.kind !== "success") return false;
    // The operation may expire or lose authorization during the browser query.
    if (!this.valid()) return false;
    if (
      !(await this.verifyTarget()) ||
      !this.valid() ||
      session.connection !== this.connection
    )
      return false;
    return outcome.result;
  }

  /** run starts listening before the first check to catch quick tab or window switches. */
  async run() {
    const { tabs, windows, scripting } = this.api;
    const timer = setTimeout(this.cancel, REQUEST_TIMEOUT_MS);
    try {
      this.connection.addEventListener("abort", this.cancel);
      tabs.onActivated.addListener(this.onTabActivated);
      windows.onFocusChanged.addListener(this.onWindowFocusChanged);
      tabs.onUpdated.addListener(this.onTabUpdated);
      tabs.onRemoved.addListener(this.onTabRemoved);
      tabs.onDetached.addListener(this.onTabRemoved);
      return await Promise.race([
        this.stopped.promise,
        this.inject(scripting),
      ]);
    } finally {
      this.cancel();
      clearTimeout(timer);
      this.connection.removeEventListener("abort", this.cancel);
      tabs.onActivated.removeListener(this.onTabActivated);
      windows.onFocusChanged.removeListener(this.onWindowFocusChanged);
      tabs.onUpdated.removeListener(this.onTabUpdated);
      tabs.onRemoved.removeListener(this.onTabRemoved);
      tabs.onDetached.removeListener(this.onTabRemoved);
    }
  }

  /**
   * inject binds one start message to the top frame's new listener.
   * Navigation or loss of authorization during injection must block delivery.
   * A manual operation carries the field selected in the popup.
   */
  private async inject(scripting: typeof browser.scripting) {
    if (!(await this.verifyTarget()) || !this.valid()) return false;
    const results = await scripting.executeScript({
      target: {
        tabId: this.target.tabId,
        frameIds: [
          0,
        ],
      },
      world: "ISOLATED",
      files: [
        "/autofill.js",
      ],
    });
    const instanceId = results[0]?.result;
    if (
      results.length !== 1 ||
      results[0]?.frameId !== 0 ||
      !isFillId(instanceId) ||
      !this.valid() ||
      !(await this.verifyTarget()) ||
      !this.valid()
    )
      return false;
    this.started = true;
    const status: unknown = await this.api.tabs.sendMessage(
      this.target.tabId,
      {
        type: "fill.start",
        instanceId,
        id: this.id,
        url: this.target.url,
        origin: this.origin,
        expires: this.expires,
        ...(this.target.field !== undefined
          ? {
              field: this.target.field,
            }
          : {}),
      } satisfies FillStart,
      {
        frameId: 0,
      },
    );
    return this.valid() && this.consumed && status === true;
  }
}

// Autofill shares one active operation between the popup and browser commands.
export class Autofill {
  private current?: FillOperation;

  /** constructor uses the extension's shared session so each fill uses the existing authorization. */
  constructor(
    private api: typeof browser,
    private session: AuthorizationSession,
  ) {}

  // onCommand binds the browser's active tab synchronously so a switch cannot retarget the fill.
  readonly onCommand = (command: string, tab?: Browser.tabs.Tab) => {
    if (
      !tab?.active ||
      tab.id === undefined ||
      !tab.url ||
      tab.pendingUrl ||
      tab.status !== "complete"
    )
      return;
    if (!command.startsWith("fill-")) return;
    const field = command.slice(5);
    if (field !== "login" && !isCredentialField(field)) return;
    void this.start({
      type: "shortcut",
      tabId: tab.id,
      windowId: tab.windowId,
      url: tab.url,
      ...(field === "login"
        ? {}
        : {
            field,
          }),
    }).catch(() => false);
  };

  /** onMessage lets the popup start a fill and the target page ask for credentials. */
  readonly onMessage = (
    message: unknown,
    sender: Browser.runtime.MessageSender,
    respond: (value: boolean | CredentialResult) => void,
  ) => {
    if (sender.id !== this.api.runtime.id || !isObject(message)) return;
    if (isFillCommand(message)) {
      if (sender.url !== this.api.runtime.getURL("/popup.html")) return;
      // The popup receives only completion status and may close at any point.
      void this.start(message)
        .catch(() => false)
        .then(respond)
        .catch(() => {
          // The popup may have closed while the operation was running.
        });
      return true;
    }

    if (!isCredentialRequest(message)) return;
    const operation = this.current;
    const reply =
      operation?.redeem(message, sender, this.session) ??
      Promise.resolve(false);
    void reply
      .catch(() => false)
      .then((credentials) => {
        // The operation may have been cancelled since the last check.
        // After sending the reply, only the document can decide whether to write.
        respond(operation?.valid() ? credentials : false);
      })
      .catch(() => {
        // The tab may have left the page that asked for credentials.
      });
    return true;
  };

  // start reserves the connection and registers cancellation guards before either path waits.
  private async start(target: FillCommand | ShortcutTarget) {
    const origin = extractPageOrigin(target.url);
    if (this.current || !origin) return false;
    const connection = this.session.beginFill();
    if (!connection) return false;
    const operation = new FillOperation(this.api, target, origin, connection);
    this.current = operation;
    try {
      return await operation.run();
    } finally {
      this.current = undefined;
      this.session.endFill();
    }
  }
}
