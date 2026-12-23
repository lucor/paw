// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { Browser, browser } from "wxt/browser";
import {
  buildFillParams,
  type FillCommand,
  type FillFailure,
  type FillOutcome,
  type FillStart,
  type FillTarget,
  isCredentialRequest,
  isFillCommand,
  isFillId,
  isTargetDocument,
} from "./autofill-messages.ts";
import { type CredentialResult, isObject } from "./browser-protocol.ts";
import { REQUEST_TIMEOUT_MS } from "./native-messaging.ts";
import { extractPageOrigin, originMatches } from "./popup-search.ts";
import type { AuthorizationSession, FillGuard } from "./session.ts";

// blockedCheck labels the first failed browser guard without repeating browser queries.
function blockedCheck(code: string): false {
  console.debug("[Paw Fill]", code);
  return false;
}

// requestFailure keeps native errors separate from website failures.
function requestFailure(code: string): FillFailure {
  switch (code) {
    case "request_in_progress":
    case "application_busy":
      return code;
    case "login_unavailable":
    case "credential_unavailable":
      return "credential_unavailable";
    default:
      return "failed";
  }
}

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
  // running ends credential access before the popup finishes opening.
  private running = false;
  // started prevents redemption before delivery to a verified instance.
  private started = false;
  // denial records why the document received no credentials.
  private denial: FillOutcome = "cancelled";
  private delivered = false;
  private timer?: ReturnType<typeof setTimeout>;
  private consumed = false;
  private cancelled = false;

  // constructor binds the operation to the original target and connection.
  constructor(
    readonly api: typeof browser,
    readonly target: FillCommand | ShortcutTarget,
    readonly origin: string,
    readonly connection: AbortSignal,
  ) {}

  // live includes the original deadline even while showing connection guidance.
  live() {
    return (
      !this.cancelled && (Date.now() < this.expires || blockedCheck("expired"))
    );
  }

  // valid guards native requests and the final reply to the document.
  valid() {
    return (
      (this.running || blockedCheck("ended")) &&
      this.live() &&
      (!this.connection.aborted || blockedCheck("disconnected"))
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

  // verifyTarget checks the retained automatic plan once the page requests credentials.
  async verifyTarget() {
    if (!this.valid() || !(await this.verifyPage())) return false;
    if (
      this.consumed &&
      (this.target.type === "shortcut" || this.target.field === undefined)
    ) {
      try {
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
        if (valid !== true) return blockedCheck("preflight_rejected");
      } catch {
        return blockedCheck("preflight_unreachable");
      }
    }
    return this.valid();
  }

  // verifyPage checks browser state even after the document has discarded its plan.
  async verifyPage() {
    try {
      const [tab, win] = await Promise.all([
        this.api.tabs.get(this.target.tabId),
        this.api.windows.get(this.target.windowId),
      ]);
      return (
        ((await this.hasWindowFocus(win)) || blockedCheck("window_focus")) &&
        this.live() &&
        (win.id === this.target.windowId || blockedCheck("window_identity")) &&
        (tab.active || blockedCheck("inactive_tab")) &&
        (tab.windowId === win.id || blockedCheck("tab_window")) &&
        (tab.id === this.target.tabId || blockedCheck("tab_identity")) &&
        (tab.url === this.target.url || blockedCheck("tab_url")) &&
        (tab.status === "complete" || blockedCheck("tab_loading")) &&
        (!tab.pendingUrl || blockedCheck("navigation_pending"))
      );
    } catch {
      return blockedCheck("page_query_failed");
    }
  }

  // disconnect stops credential work while leaving browser cancellation guards active.
  private disconnect = () => {
    console.debug("[Paw Fill] connection_aborted");
    this.stopped.resolve(false);
  };

  /** cancel ends the fill and releases anyone waiting for its result. */
  private cancel = (reason = "timeout") => {
    if (!this.cancelled && reason !== "dispose")
      console.debug("[Paw Fill] cancel", reason);
    this.cancelled = true;
    this.stopped.resolve(false);
  };

  /** onTabActivated cancels when the user selects another tab in the target window. */
  private onTabActivated = ({
    tabId,
    windowId,
  }: Browser.tabs.OnActivatedInfo) => {
    if (windowId === this.target.windowId && tabId !== this.target.tabId)
      this.cancel("tab_switch");
  };

  /** onWindowFocusChanged cancels when focus leaves the target window. */
  private onWindowFocusChanged = (id: number) => {
    if (id !== this.target.windowId) this.cancel("window_focus");
  };

  /** onTabUpdated cancels on reload because the document can change at the same URL. */
  private onTabUpdated = (id: number, change: Browser.tabs.OnUpdatedInfo) => {
    if (
      id === this.target.tabId &&
      (change.status === "loading" || change.url !== undefined)
    )
      this.cancel("navigation");
  };

  /** onTabRemoved cancels when the target tab closes or leaves its window. */
  private onTabRemoved = (id: number) => {
    if (id === this.target.tabId) this.cancel("tab_removed_or_detached");
  };

  // resolveLogin requires one confirmed match or opens a fresh search in the verified window.
  private async resolveLogin(
    target: ShortcutTarget,
    session: AuthorizationSession,
    fields: unknown,
  ): Promise<FillCommand | undefined> {
    const outcome = await session.search({
      url: this.origin,
    });
    if (!this.valid() || session.connection !== this.connection) {
      console.debug("[Paw Fill] search_stale");
      return;
    }
    if (outcome.kind !== "success") {
      console.debug("[Paw Fill] search", outcome.kind);
      if (outcome.kind === "failure")
        this.denial = requestFailure(outcome.code);
      return;
    }
    const { matches, mayBeIncomplete } = originMatches(outcome.result);
    console.debug(
      "[Paw Fill] matches_incomplete",
      matches.length,
      mayBeIncomplete,
    );
    if (matches.length !== 1 || mayBeIncomplete) {
      // The popup starts fresh. Never resume this operation after selection.
      if (
        (await this.verifyTarget()) &&
        this.valid() &&
        session.connection === this.connection
      ) {
        this.denial = "selection";
        console.debug("[Paw Fill] selection_open");
        try {
          await this.api.action.openPopup({
            windowId: target.windowId,
          });
        } catch (error) {
          console.debug("[Paw Fill] selection_open_failed");
          throw error;
        }
        console.debug("[Paw Fill] selection_open_resolved");
      } else console.debug("[Paw Fill] selection_stale");
      return;
    }
    console.debug("[Paw Fill] direct");
    const [login] = matches;
    if (!login?.urls.some((url) => extractPageOrigin(url) === this.origin)) {
      console.debug("[Paw Fill] origin_mismatch");
      this.denial = "failed";
      return;
    }
    if (!login.has_totp && Array.isArray(fields) && fields.includes("totp")) {
      console.debug("[Paw Fill] totp_unavailable");
      this.denial = "credential_unavailable";
      return;
    }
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
      return blockedCheck("invalid_redemption");
    if (!isTargetDocument(sender, this.target, this.origin)) return false;

    let target = this.target;
    if (target.type === "shortcut") {
      this.consumed = true;
      const selected = await this.resolveLogin(target, session, message.fields);
      if (
        !selected ||
        !this.valid() ||
        session.connection !== this.connection
      ) {
        if (selected) console.debug("[Paw Fill] selected_login_stale");
        return false;
      }
      target = selected;
    }
    const params = buildFillParams(target, this.origin, message.fields);
    if (!params) return blockedCheck("invalid_fields");
    this.consumed = true;

    // Stop the document from waiting as soon as the fill is cancelled.
    // Paw's connection still waits for the reply or timeout before sending the next request.
    console.debug("[Paw Fill] credential_request");
    const outcome = await Promise.race([
      session.fill(params, this),
      this.stopped.promise,
    ]);
    if (outcome === false) return blockedCheck("request_stopped");
    console.debug("[Paw Fill] credential_response", outcome.kind);
    if (outcome.kind === "failure") this.denial = requestFailure(outcome.code);
    if (outcome.kind !== "success") return false;
    // The operation may expire or lose authorization during the browser query.
    if (!this.valid()) return false;
    if (
      !(await this.verifyTarget()) ||
      !this.valid() ||
      session.connection !== this.connection
    )
      return blockedCheck("delivery_stale");
    console.debug("[Paw Fill] delivery_valid");
    this.delivered = true;
    return outcome.result;
  }

  // reject stops unexpected redemption errors from being mistaken for a page failure.
  reject() {
    console.debug("[Paw Fill] redemption_exception");
    if (this.denial !== "selection") this.denial = "failed";
    return false as const;
  }

  // run keeps cancellation guards active through the decision to present a failure.
  async run(
    blocked?: "disconnected" | "request_in_progress",
  ): Promise<FillOutcome> {
    const { tabs, windows, scripting } = this.api;
    this.timer = setTimeout(this.cancel, REQUEST_TIMEOUT_MS);
    this.connection.addEventListener("abort", this.disconnect);
    tabs.onActivated.addListener(this.onTabActivated);
    windows.onFocusChanged.addListener(this.onWindowFocusChanged);
    tabs.onUpdated.addListener(this.onTabUpdated);
    tabs.onRemoved.addListener(this.onTabRemoved);
    tabs.onDetached.addListener(this.onTabRemoved);
    if (blocked) {
      console.debug("[Paw Fill] blocked", blocked);
      return blocked;
    }
    this.running = true;
    try {
      const result = await Promise.race([
        this.stopped.promise,
        this.inject(scripting),
      ]);
      if (this.cancelled) return "cancelled";
      if (this.denial === "selection") return "selection";
      if (this.connection.aborted) return "disconnected";
      return result || "cancelled";
    } catch {
      console.debug("[Paw Fill] injection_or_message_failed");
      if (this.denial === "selection") return "selection";
      return this.delivered ? "partial" : "failed";
    } finally {
      // Revoke in-flight replies while keeping the browser guards for feedback.
      this.running = false;
      this.stopped.resolve(false);
    }
  }

  // dispose releases all guards once the caller finishes handling the result.
  dispose() {
    const { tabs, windows } = this.api;
    this.cancel("dispose");
    clearTimeout(this.timer);
    this.connection.removeEventListener("abort", this.disconnect);
    tabs.onActivated.removeListener(this.onTabActivated);
    windows.onFocusChanged.removeListener(this.onWindowFocusChanged);
    tabs.onUpdated.removeListener(this.onTabUpdated);
    tabs.onRemoved.removeListener(this.onTabRemoved);
    tabs.onDetached.removeListener(this.onTabRemoved);
  }

  /**
   * inject binds one start message to the top frame's new listener.
   * Navigation or loss of authorization during injection must block delivery.
   * A manual operation carries the field selected in the popup.
   */
  private async inject(
    scripting: typeof browser.scripting,
  ): Promise<FillOutcome> {
    if (!(await this.verifyTarget()) || !this.valid()) return "cancelled";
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
      !isFillId(instanceId)
    ) {
      console.debug("[Paw Fill] invalid_injection");
      return "failed";
    }
    if (!(await this.verifyTarget()) || !this.valid()) return "cancelled";
    console.debug("[Paw Fill] injected");
    this.started = true;
    const field =
      this.target.type === "login.fill" ? this.target.field : undefined;
    const status: unknown = await this.api.tabs.sendMessage(
      this.target.tabId,
      {
        type: "fill.start",
        instanceId,
        id: this.id,
        url: this.target.url,
        origin: this.origin,
        expires: this.expires,
        ...(field !== undefined
          ? {
              field,
            }
          : {}),
      } satisfies FillStart,
      {
        frameId: 0,
      },
    );
    if (!this.valid()) return "cancelled";
    switch (status) {
      case "cancelled":
      case "unsafe":
      case "unrecognized":
      case "failed":
        return status;
      case "denied":
        return this.denial;
      case "write_failed":
      case "partial":
      case "filled":
        return this.delivered ? status : "failed";
      default:
        return this.delivered ? "partial" : "failed";
    }
  }
}

// Autofill shares one active operation between the popup and browser commands.
export class Autofill {
  private current?: FillOperation;
  private pending?: {
    code: FillFailure;
    target: FillTarget;
    connection: AbortSignal;
    expires: number;
  };

  /** constructor uses the extension's shared session so each fill uses the existing authorization. */
  constructor(
    private api: typeof browser,
    private session: AuthorizationSession,
  ) {}

  // onCommand binds the browser's active tab synchronously so a switch cannot retarget the fill.
  readonly onCommand = (command: string, tab?: Browser.tabs.Tab) => {
    if (
      command !== "fill-login" ||
      !tab?.active ||
      tab.id === undefined ||
      !tab.url ||
      tab.pendingUrl ||
      tab.status !== "complete"
    ) {
      if (command === "fill-login")
        console.debug("[Paw Fill] shortcut_tab_unavailable");
      return;
    }
    void this.start({
      type: "shortcut",
      tabId: tab.id,
      windowId: tab.windowId,
      url: tab.url,
    }).catch(() => {
      console.debug("[Paw Fill] shortcut_exception");
      return false;
    });
  };

  // onMessage limits Fill commands and one-time feedback to the popup and redemption to the target document.
  readonly onMessage = (
    message: unknown,
    sender: Browser.runtime.MessageSender,
    respond: (value: false | FillOutcome | CredentialResult) => void,
  ) => {
    if (sender.id !== this.api.runtime.id || !isObject(message)) return;
    if (message.type === "fill.feedback") {
      if (sender.url !== this.api.runtime.getURL("/popup.html")) return;
      // Even an unrelated popup consumes the slot so it cannot reappear later.
      const failure = this.pending;
      this.pending = undefined;
      const feedback =
        failure &&
        (Date.now() < failure.expires || blockedCheck("feedback_expired")) &&
        (failure.connection === this.session.connection ||
          blockedCheck("feedback_connection")) &&
        (failure.target.tabId === message.tabId ||
          blockedCheck("feedback_tab")) &&
        (failure.target.windowId === message.windowId ||
          blockedCheck("feedback_window")) &&
        (failure.target.url === message.url || blockedCheck("feedback_url"))
          ? failure.code
          : false;
      if (feedback) console.debug("[Paw Fill] feedback_forwarded");
      respond(feedback);
      return;
    }
    if (isFillCommand(message)) {
      if (sender.url !== this.api.runtime.getURL("/popup.html")) return;
      // The popup receives only completion status and may close at any point.
      void this.start(message)
        .catch((): FillFailure => {
          console.debug("[Paw Fill] popup_operation_failed");
          return "failed";
        })
        .then(respond)
        .catch(() => {
          console.debug("[Paw Fill] popup_reply_failed");
        });
      return true;
    }

    if (!isCredentialRequest(message)) return;
    const operation = this.current;
    const reply =
      operation?.redeem(message, sender, this.session) ??
      Promise.resolve(false as const);
    void reply
      .catch(() => operation?.reject() ?? (false as const))
      .then((credentials) => {
        // The operation may have been cancelled since the last check.
        // After sending the reply, only the document can decide whether to write.
        respond(operation?.valid() ? credentials : false);
      })
      .catch(() => {
        console.debug("[Paw Fill] document_reply_failed");
      });
    return true;
  };

  // start reserves the connection and registers cancellation guards before either path waits.
  private async start(
    target: FillCommand | ShortcutTarget,
  ): Promise<FillOutcome> {
    this.pending = undefined;
    console.debug(
      "[Paw Fill] start",
      target.type === "shortcut"
        ? "shortcut"
        : target.field === undefined
          ? "popup_login"
          : "popup_focused",
    );
    const origin = extractPageOrigin(target.url);
    if (!origin) {
      console.debug("[Paw Fill] cancel_invalid_origin");
      return "cancelled";
    }
    if (this.current) {
      console.debug("[Paw Fill] request_in_progress");
      return "request_in_progress";
    }
    const connection = this.session.beginFill();
    const active = this.session.connection;
    // An aborted signal makes a disconnected operation ineligible for any credentials.
    const operation = new FillOperation(
      this.api,
      target,
      origin,
      connection ?? active ?? AbortSignal.abort(),
    );
    this.current = operation;
    try {
      const outcome = await operation.run(
        connection
          ? undefined
          : active
            ? "request_in_progress"
            : "disconnected",
      );
      console.debug("[Paw Fill] outcome", outcome);
      if (
        target.type === "shortcut" &&
        outcome !== "filled" &&
        outcome !== "selection" &&
        outcome !== "cancelled"
      ) {
        if (!(await operation.verifyPage()) || !operation.live()) {
          console.debug("[Paw Fill] feedback_stale_page");
          return "cancelled";
        }
        if (outcome === "disconnected") {
          if (this.session.connection) {
            console.debug("[Paw Fill] feedback_reconnected");
            return "cancelled";
          }
        } else {
          if (
            operation.connection.aborted ||
            operation.connection !== this.session.connection
          ) {
            console.debug("[Paw Fill] feedback_stale_connection");
            return "cancelled";
          }
          this.pending = {
            code: outcome,
            target,
            connection: operation.connection,
            expires: Math.min(operation.expires, Date.now() + 3000),
          };
        }
        try {
          await this.api.action.openPopup({
            windowId: target.windowId,
          });
          console.debug("[Paw Fill] feedback_popup_resolved");
        } catch {
          console.debug("[Paw Fill] feedback_popup_failed");
          this.pending = undefined;
        }
      } else if (target.type === "shortcut")
        console.debug("[Paw Fill] no_failure_feedback", outcome);
      return outcome;
    } finally {
      operation.dispose();
      this.current = undefined;
      if (connection) this.session.endFill();
    }
  }
}
