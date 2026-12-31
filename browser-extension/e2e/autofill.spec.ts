// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { compileFunction } from "node:vm";
import { expect, type Locator, type Page, test } from "@playwright/test";
import type {
  DocumentOutcome,
  FillFailure,
  FillStart,
} from "../utils/autofill-messages.ts";
import type {
  CredentialField,
  CredentialResult,
  SearchResult,
} from "../utils/browser-protocol.ts";
import type { SessionMessage } from "../utils/session-messages.ts";

// StartListener models the temporary WebExtension channel, including malformed runtime data.
type StartListener = (
  message: unknown,
  sender: {
    id: string;
  },
  respond: (status: DocumentOutcome | boolean) => void,
) => boolean | undefined;

import { EventPort, FakePort } from "../utils/test-helpers/fake-port.ts";

// copyModifier follows the platform of the local Playwright browser.
const copyModifier = process.platform === "darwin" ? "Control" : "Alt";

// FillOptions controls changes to the document and simulated credential replies.
type FillOptions = {
  field?: CredentialField;
  focus?: string;
  fullPage?: boolean;
  unrelated?: boolean;
  replaceSubmit?: boolean;
  outside?: "password" | "hint";
  offscreen?: boolean;
  react?: boolean;
  rejectValue?: boolean;
  onInput?: boolean;
  unsafeOn?: "credentials" | "input" | "change";
  mutation?:
    | "duplicate"
    | "replace"
    | "expire"
    | "remove"
    | "purpose"
    | "reveal"
    | "action"
    | "owner"
    | "populated"
    | "spa"
    | "restore";
  changeFocus?: "other" | "return";
  changeConstraint?: boolean;
  usernameMutation?:
    | "value"
    | "replace"
    | "remove"
    | "owner"
    | "constraint"
    | "hidden"
    | "disabled";
  partial?: false | CredentialResult;
};

declare global {
  // Window exposes the simulated runtime and recorded browser actions to Playwright.
  // Window exposes the simulated browser and popup controls to Playwright.
  interface Window {
    sendToBackground?: (message: unknown) => Promise<unknown>;
    redeem: (message: unknown) => Promise<unknown>;
    submissions: number;
    fillEvents: string[];
    listeners: Set<StartListener>;
    requests: string[];
    popupState: {
      openedTabs: {
        active: boolean;
        url: string;
      }[];
      commands: {
        type: string;
      }[];
      didClose?: boolean;
      disconnected?: boolean;
      listener?: (
        message: unknown,
        sender: {
          id: string;
          tab?: object;
        },
      ) => void;
      pauseSearch?: boolean;
      searchFailure?: "timeout" | "application_busy";
      rejectWebsite?: boolean;
      resumeSearch?: () => void;
      pauseFill?: boolean;
      resumeFill?: () => void;
      failure?: FillFailure;
      fillError?: "malformed" | "rejected";
      success?: boolean;
      copied?: string;
      pauseClipboard?: boolean;
      finishClipboard?: (success: boolean) => void;
      pauseCopy?: boolean;
      resumeCopy?: () => void;
      copyFailure?:
        | "request_in_progress"
        | "login_unavailable"
        | "send_failed"
        | "authorization_required";
      vaultFailure?:
        | "request_in_progress"
        | "timeout"
        | "vault_unavailable"
        | "login_unavailable"
        | "website_already_associated";
      disconnectOnQuery?: boolean;
      pauseNavigation?: boolean;
      resumeNavigation?: () => void;
      changedTab?: {
        id?: number;
        windowId?: number;
        url?: string;
        pendingUrl?: string;
      };
      truncated?: boolean;
      omitWebsites?: boolean;
      extraLogins?: number;
      lockedVaultIDs: string[];
      unlockedVaultIDs: string[];
    };
    finish: (instanceId: string) => Promise<{
      status: DocumentOutcome | boolean;
      requests: number;
      fields: unknown;
      events: string[];
      eventTargets: number[];
      original: string[];
      current: string[];
    }>;
  }
}

// origin defines the document origin trusted by the local login fixtures.
const origin = "https://accounts.example";
// url binds the simulated active tab and the injected request to the same page.
const url = `${origin}/login`;
// login exercises username and password detection without autocomplete hints.
const login = "<input type=email><input type=password>";
// values supplies synthetic credentials shared by the browser scenarios.
const values = {
  username: "test@example.org",
  password: "synthetic",
  totp: "012345",
};
// populatedLogin reproduces a formless login step with an unrelated text field.
const populatedLogin = `<input id="email" type="email" autocomplete="username" value="${values.username}"><input id="unrelated" autocomplete="off"><input id="password" type="password" autocomplete="current-password">`;
/**
 * productionBackground runs the built background with an optional live target page.
 * A null tabURL simulates a browser withholding the active tab's URL.
 * Only browser APIs and the Native Messaging transport are simulated.
 */
async function productionBackground(
  build: "chrome" | "firefox",
  page?: Page,
  tabURL: string | null = url,
) {
  const port = new FakePort();
  const onMessage = new EventPort();
  const popup = {
    id: "paw",
    url: "chrome-extension://paw/popup.html",
  };
  const injected = Promise.withResolvers<string>();
  // completed reports the final document response independently of target checks.
  const completed = Promise.withResolvers<DocumentOutcome | boolean>();
  // popupWindows records where the background requests account selection.
  const popupWindows: (number | undefined)[] = [];
  // api connects the production scripts through simulated browser events.
  const api = {
    action: {
      // openPopup records the requested window for a simulated popup opening.
      async openPopup(options?: { windowId: number }) {
        popupWindows.push(options?.windowId);
      },
    },
    commands: {
      onCommand: new EventPort(),
    },
    runtime: {
      id: popup.id,
      // getURL supplies the extension popup URL for sender checks.
      getURL: () => popup.url,
      onMessage,
      // connectNative returns the simulated Native Messaging transport.
      connectNative: () => port,
      // sendMessage accepts disconnect notifications when no popup is listening.
      sendMessage: async () => undefined,
      // getBrowserInfo supplies the runtime browser name on Firefox.
      getBrowserInfo:
        build === "firefox"
          ? async () => ({
              name: "Firefox",
            })
          : undefined,
    },
    tabs: {
      // sendMessage forwards background messages to the injected document.
      async sendMessage(
        _tab: number,
        message:
          | FillStart
          | {
              type: "fill.check";
              id: string;
            },
      ) {
        if (!page) return false;
        const status = await page.evaluate(
          (message) =>
            new Promise<DocumentOutcome | boolean>((resolve) => {
              for (const listener of window.listeners) {
                if (
                  listener(
                    message,
                    {
                      id: "paw",
                    },
                    resolve,
                  )
                )
                  return;
              }
              resolve(false);
            }),
          message,
        );
        if (message.type === "fill.start") completed.resolve(status);
        return status;
      },
      // get returns the active tab metadata exposed to the command.
      get: async () => ({
        active: true,
        id: 1,
        windowId: 2,
        ...(tabURL === null
          ? {}
          : {
              url: tabURL,
            }),
        status: "complete",
      }),
      onActivated: new EventPort(),
      onRemoved: new EventPort(),
      onDetached: new EventPort(),
      onUpdated: new EventPort(),
    },
    windows: {
      // get returns the focused window containing the active tab.
      get: async () => ({
        id: 2,
        focused: true,
      }),
      onFocusChanged: new EventPort(),
    },
    scripting: {
      // executeScript runs the production file only when a live page is supplied.
      executeScript: async ({ files }: { files: string[] }) => {
        expect(files).toEqual([
          "/autofill.js",
        ]);
        injected.resolve(
          readFileSync(
            new URL(`../.output/${build}-mv3${files[0]}`, import.meta.url),
            "utf8",
          ),
        );
        if (!page) return [];
        return [
          {
            frameId: 0,
            result: await page.evaluate(await injected.promise),
          },
        ];
      },
    },
  };
  const background = readFileSync(
    new URL(`../.output/${build}-mv3/background.js`, import.meta.url),
    "utf8",
  );
  compileFunction(background, [
    "globalThis",
    "navigator",
  ])(
    {
      browser: api,
      chrome: api,
    },
    {
      userAgentData: {
        brands: [
          {
            brand: "Chromium",
          },
        ],
      },
    },
  );
  // Let the simulated runtime lookup finish before exercising the recognized label.
  await new Promise<void>((resolve) => setImmediate(resolve));
  const auth = new Promise<unknown>((resolve) =>
    onMessage.emit(
      {
        type: "session.authorize",
      },
      popup,
      resolve,
    ),
  );
  await expect
    .poll(() => port.sent[0])
    .toEqual({
      action: "session.authorize",
      params: {
        browser_name:
          build === "firefox" ? "Firefox" : "Chromium-based browser",
      },
    });
  port.receive({
    result: {
      authorized: true,
    },
  });
  expect(await auth).toHaveProperty("status", "authorized");
  return {
    api,
    port,
    onMessage,
    popup,
    injected,
    completed,
    popupWindows,
  };
}

// navigationResult supplies a confirmed match and one eligible destination.
const navigationResult: SearchResult = {
  vaults: [
    {
      id: "v",
      name: "Test",
      icon: "vault",
      color: "none",
      locked: false,
    },
  ],
  logins: [
    {
      vault_id: "v",
      item_id: "i",
      title: "Test",
      matches_origin: true,
      urls: [
        url,
      ],
      has_totp: false,
    },
  ],
  theme: "system",
  truncated: false,
};

// settleCommand drains the simulated browser and native promise replies.
async function settleCommand() {
  await new Promise<void>((resolve) => setImmediate(resolve));
}

for (const build of [
  "chrome",
  "firefox",
] as const) {
  // checkNavigation drives both registered listeners through the production background.
  test(`${build} global navigation serializes desktop actions without injection`, async function checkNavigation() {
    const { api, port, popupWindows, injected } =
      await productionBackground(build);
    const tab = {
      ...(await api.tabs.get()),
      title: "Accounts",
    };
    let injectedScript = false;
    // recordInjection detects any unexpected request for a page script.
    void injected.promise.then(function recordInjection() {
      injectedScript = true;
    });
    const commands = api.commands.onCommand;
    commands.emit("view-login", tab);
    commands.emit("new-login", tab);
    expect(port.sent[1]).toEqual({
      action: "login.search",
      params: {
        url: origin,
      },
    });
    port.receive({
      result: {
        ...navigationResult,
        vaults: [
          ...navigationResult.vaults,
          {
            ...navigationResult.vaults[0],
            id: "locked",
            locked: true,
          },
        ],
        truncated: true,
        logins: [
          ...navigationResult.logins,
          {
            ...navigationResult.logins[0],
            item_id: "other",
            matches_origin: false,
            urls: [],
          },
        ],
      },
    });
    await settleCommand();
    expect(port.sent[2]).toEqual({
      action: "login.view",
      params: {
        vault_id: "v",
        item_id: "i",
      },
    });
    commands.emit("view-login", tab);
    const opened = {
      result: {
        opened: true,
      },
    };
    port.receive(opened);
    await settleCommand();
    commands.emit("new-login", tab);
    tab.title = "Changed";
    port.receive({
      result: navigationResult,
    });
    await settleCommand();
    expect(port.sent[4]).toEqual({
      action: "login.new",
      params: {
        vault_id: "v",
        url: origin,
        title: "Accounts",
      },
    });
    port.receive(opened);
    await settleCommand();
    expect(port.sent).toHaveLength(5);
    expect(port.sent[3]).toEqual(port.sent[1]);
    expect(injectedScript).toBe(false);
    expect(popupWindows).toEqual([]);
  });
}

// checkFallback covers ambiguous, incomplete, locked and missing destinations.
test("global navigation opens a fresh popup for unresolved targets", async function checkFallback({
  page,
}) {
  const { api, port, popupWindows } = await productionBackground("chrome");
  const tab = await api.tabs.get();
  const [vault] = navigationResult.vaults;
  const [match] = navigationResult.logins;
  if (!vault || !match) throw new Error("missing navigation fixture");
  const locked = {
    ...vault,
    id: "locked",
    locked: true,
  };
  const open = api.action.openPopup;
  // openPopup connects the first fallback to the built popup.
  api.action.openPopup = async (options) => {
    await open(options);
    if (popupWindows.length === 1) await openProductionPopup(page);
  };
  // fallback checks that each invocation ends after its search.
  async function fallback(command: string, changes: Partial<SearchResult>) {
    const count = port.sent.length;
    api.commands.onCommand.emit(command, tab);
    port.receive({
      result: {
        ...navigationResult,
        ...changes,
      },
    });
    await settleCommand();
    expect(popupWindows).toHaveLength(count);
    expect(port.sent).toHaveLength(count + 1);
    expect(port.sent[count]?.action).toBe("login.search");
    expect(popupWindows.at(-1)).toBe(tab.windowId);
  }
  await fallback("view-login", {
    logins: [],
  });
  await expect(page.locator(".login-title").first()).toBeVisible();
  expect(
    await page.evaluate(() =>
      window.popupState.commands.map(({ type }) => type),
    ),
  ).toEqual([
    "session.status",
    "login.search",
  ]);
  await expect.poll(() => api.tabs.onUpdated.listeners.size).toBe(0);
  await fallback("view-login", {
    logins: [
      match,
      {
        ...match,
        item_id: "second",
      },
    ],
  });
  await fallback("view-login", {
    truncated: true,
  });
  await fallback("view-login", {
    logins: [
      {
        ...match,
        urls: [
          "https://other.example",
        ],
      },
    ],
  });
  await fallback("view-login", {
    vaults: [
      locked,
    ],
    logins: [],
  });
  await fallback("new-login", {
    vaults: [
      vault,
      {
        ...vault,
        id: "other",
      },
    ],
  });
  await fallback("new-login", {
    vaults: [
      vault,
      locked,
    ],
  });
  await fallback("new-login", {
    vaults: [
      locked,
    ],
    logins: [],
  });
  await fallback("new-login", {
    vaults: [],
    logins: [],
  });
});

// checkStale verifies cancellation even if the original page appears current again.
test("global navigation cancels stale pages and replacement sessions", async function checkStale() {
  const { api, port, popupWindows, onMessage, popup } =
    await productionBackground("chrome");
  const tab = await api.tabs.get();
  for (const change of [
    "tab",
    "focus",
    "reload",
    "url",
    "detach",
    "inactive",
    "replacement",
  ]) {
    const count = port.sent.length;
    api.commands.onCommand.emit("view-login", tab);
    if (change === "tab")
      api.tabs.onActivated.emit({
        windowId: 2,
        tabId: 3,
      });
    if (change === "focus") api.windows.onFocusChanged.emit(3);
    if (change === "reload")
      api.tabs.onUpdated.emit(1, {
        status: "loading",
      });
    if (change === "url")
      api.tabs.onUpdated.emit(1, {
        url: origin,
      });
    if (change === "detach") api.tabs.onDetached.emit(1);
    const next = new FakePort();
    // get simulates a state change during the final browser query.
    api.tabs.get = async () => {
      if (change === "replacement") {
        onMessage.emit(
          {
            type: "session.disconnect",
          },
          popup,
          () => {},
        );
        // connectNative returns a distinct connection for reauthorization.
        api.runtime.connectNative = () => next;
        onMessage.emit(
          {
            type: "session.authorize",
          },
          popup,
          () => {},
        );
        next.receive({
          result: {
            authorized: true,
          },
        });
        await settleCommand();
      }
      return {
        ...tab,
        active: change !== "inactive",
      };
    };
    port.receive({
      result: navigationResult,
    });
    await expect.poll(() => api.tabs.onUpdated.listeners.size).toBe(0);
    expect(port.sent).toHaveLength(count + 1);
    expect(next.sent).toHaveLength(change === "replacement" ? 1 : 0);
    expect(popupWindows).toEqual([]);
  }
});

// checkRecovery verifies manual recovery without retrying a failed draft.
test("global navigation handles HTTP, native failures and disconnection", async function checkRecovery() {
  const { api, port, popupWindows, onMessage, popup } =
    await productionBackground("chrome");
  const tab = await api.tabs.get();
  tab.url = "http://example.org/private";
  // get keeps the browser query in sync with the current test page.
  api.tabs.get = async () => tab;
  const commands = api.commands.onCommand;
  commands.emit("view-login", tab);
  await settleCommand();
  expect(port.sent).toHaveLength(1);
  commands.emit("new-login", {
    ...tab,
    title: "Private",
  });
  expect(port.sent[1]).toEqual({
    action: "login.search",
    params: {},
  });
  port.receive({
    result: navigationResult,
  });
  await settleCommand();
  expect(port.sent[2]).toEqual({
    action: "login.new",
    params: {
      vault_id: "v",
    },
  });
  const failure = {
    error: {
      code: "application_busy",
    },
  };
  port.receive(failure);
  await settleCommand();
  commands.emit("new-login", tab);
  port.receive(failure);
  await settleCommand();
  tab.url = url;
  onMessage.emit(
    {
      type: "session.disconnect",
    },
    popup,
    () => {},
  );
  commands.emit("view-login", tab);
  await settleCommand();
  commands.emit("new-login", tab);
  await settleCommand();
  expect(port.sent).toHaveLength(4);
  expect(popupWindows).toEqual([
    2,
    2,
    2,
    2,
    2,
  ]);
});

// checkMissingURL keeps restricted pages usable without sending page defaults.
test("global navigation handles a missing tab URL", async function checkMissingURL() {
  const { api, port, popupWindows, onMessage, popup } =
    await productionBackground("chrome", undefined, null);
  const tab = {
    ...(await api.tabs.get()),
    title: "Private",
  };
  const commands = api.commands.onCommand;
  commands.emit("view-login", tab);
  await settleCommand();
  expect(port.sent).toHaveLength(1);
  expect(popupWindows.pop()).toBe(tab.windowId);

  commands.emit("new-login", tab);
  expect(port.sent[1]).toEqual({
    action: "login.search",
    params: {},
  });
  port.receive({
    result: navigationResult,
  });
  await settleCommand();
  expect(port.sent[2]).toEqual({
    action: "login.new",
    params: {
      vault_id: "v",
    },
  });
  port.receive({
    result: {
      opened: true,
    },
  });
  await settleCommand();
  expect(popupWindows).toEqual([]);

  const [vault] = navigationResult.vaults;
  if (!vault) throw new Error("missing navigation vault");
  const locked = {
    ...vault,
    id: "locked",
    locked: true,
  };
  for (const vaults of [
    [
      vault,
      locked,
    ],
    [
      locked,
    ],
    [],
  ]) {
    commands.emit("new-login", tab);
    port.receive({
      result: {
        ...navigationResult,
        vaults,
        logins: [],
      },
    });
    await settleCommand();
    expect(popupWindows.pop()).toBe(tab.windowId);
  }
  onMessage.emit(
    {
      type: "session.disconnect",
    },
    popup,
    () => {},
  );
  for (const command of [
    "view-login",
    "new-login",
  ]) {
    commands.emit(command, tab);
    await settleCommand();
    expect(popupWindows.pop()).toBe(tab.windowId);
  }
  expect(port.sent).toHaveLength(6);
});

// checkMissingURLCancellation rejects target changes even without an initial URL.
test("global navigation cancels stale drafts with a missing tab URL", async function checkMissingURLCancellation() {
  const { api, port, popupWindows } = await productionBackground(
    "firefox",
    undefined,
    null,
  );
  const tab = await api.tabs.get();
  for (const change of [
    "switch",
    "reload",
    "visible",
  ]) {
    const count = port.sent.length;
    api.commands.onCommand.emit("new-login", tab);
    expect(port.sent[count]?.action).toBe("login.search");
    if (change === "switch")
      api.tabs.onActivated.emit({
        windowId: tab.windowId,
        tabId: 3,
      });
    if (change === "reload")
      api.tabs.onUpdated.emit(tab.id, {
        status: "loading",
      });
    // get exposes a newly visible URL only during the final target check.
    if (change === "visible")
      api.tabs.get = async () => ({
        ...tab,
        url,
      });
    port.receive({
      result: navigationResult,
    });
    await settleCommand();
    expect(port.sent).toHaveLength(count + 1);
    expect(popupWindows).toEqual([]);
  }
});

// productionScript loads the file selected by the production popup fill path.
async function productionScript(build: "chrome" | "firefox") {
  const { onMessage, popup, injected } = await productionBackground(build);
  const status = new Promise((resolve) =>
    onMessage.emit(
      {
        type: "login.fill",
        tabId: 1,
        windowId: 2,
        url,
        vault_id: "v",
        item_id: "i",
      },
      popup,
      resolve,
    ),
  );
  await status;
  return injected.promise;
}

// openProductionPopup loads the built popup with synthetic logins and an active page.
async function openProductionPopup(
  page: Page,
  websiteFixtures = false,
  activeUrl = url,
  pauseSearch = false,
  activeTitle?: string,
): Promise<void> {
  await page.route("https://popup.example/**", (route) =>
    route.fulfill({
      path: fileURLToPath(
        new URL(
          `../.output/chrome-mv3${new URL(route.request().url()).pathname}`,
          import.meta.url,
        ),
      ),
    }),
  );
  const fixture = {
    url,
    websiteFixtures,
    activeUrl,
    activeTitle,
    pauseSearch,
  };
  await page.addInitScript((fixture) => {
    const { url, websiteFixtures, activeUrl, pauseSearch } = fixture;
    const login = {
      vault_id: "v",
      item_id: "i",
      title: "Match",
      matches_origin: activeUrl === url,
      has_totp: false,
      urls: [
        url,
      ],
    };
    window.popupState = {
      pauseSearch,
      commands: [],
      openedTabs: [],
      lockedVaultIDs: [],
      unlockedVaultIDs: [
        "v",
      ],
    };
    Object.defineProperty(navigator, "clipboard", {
      value: {
        // writeText can leave the write pending before recording a successful copy.
        async writeText(value: string) {
          if (window.popupState.pauseClipboard) {
            const success = await new Promise<boolean>((resolve) => {
              window.popupState.finishClipboard = resolve;
            });
            delete window.popupState.finishClipboard;
            if (!success) throw new Error("clipboard write rejected");
          }
          window.popupState.copied = value;
        },
      },
    });
    // close records the popup's attempt to close without closing the fixture page.
    window.close = () => {
      window.popupState.didClose = true;
    };
    Object.assign(window, {
      browser: {
        tabs: {
          // create records the destination and whether the new tab is active.
          async create(options: { url: string; active: boolean }) {
            if (window.popupState.rejectWebsite) throw Error();
            window.popupState.openedTabs.push(options);
          },
          // query returns the active tab used by the popup to match logins.
          query: async () => {
            if (window.popupState.disconnectOnQuery) {
              window.popupState.disconnected = true;
              window.popupState.listener?.("session.disconnected", {
                id: "paw",
              });
            }
            return [
              {
                id: 1,
                windowId: 2,
                url: activeUrl,
                title: fixture.activeTitle,
                ...window.popupState.changedTab,
              },
            ];
          },
        },
        runtime: {
          id: "paw",
          // getURL resolves extension assets against the routed popup page.
          getURL: (path: string) => path,
          onMessage: {
            // addListener exposes background notifications to the popup tests.
            addListener(listener: Window["popupState"]["listener"]) {
              window.popupState.listener = listener;
            },
          },
          // sendMessage records commands and provides the simulated background replies.
          sendMessage: async (
            message:
              | SessionMessage
              | {
                  type: "login.fill" | "fill.feedback";
                },
          ) => {
            if (message.type === "fill.feedback")
              return window.sendToBackground?.(message) ?? false;
            window.popupState.commands.push(message);
            if (message.type === "login.fill" && window.sendToBackground)
              return window.sendToBackground(message);
            if (
              message.type === "vault.open" ||
              message.type === "login.new" ||
              message.type === "login.view" ||
              message.type === "login.add_website"
            ) {
              if (window.popupState.pauseNavigation) {
                await new Promise<void>((resolve) => {
                  window.popupState.resumeNavigation = resolve;
                });
              }
              return window.popupState.success
                ? {
                    kind: "success",
                    result: {
                      opened: true,
                    },
                  }
                : {
                    kind: "failure",
                    code: window.popupState.vaultFailure ?? "application_busy",
                  };
            }
            if (message.type === "session.status")
              return {
                status: window.popupState.disconnected
                  ? "disconnected"
                  : "authorized",
              };
            if (
              message.type === "login.search" &&
              window.popupState.pauseSearch
            ) {
              await new Promise<void>((resolve) => {
                window.popupState.resumeSearch = resolve;
              });
            }
            if (
              message.type === "login.search" &&
              window.popupState.disconnected
            )
              return {
                kind: "unavailable",
                state: {
                  status: "disconnected",
                  failure: {
                    kind: "backend",
                    code: "authorization_required",
                  },
                },
              };
            if (
              message.type === "login.search" &&
              window.popupState.searchFailure
            )
              return {
                kind: "failure",
                code: window.popupState.searchFailure,
              };
            if (message.type === "login.search")
              return {
                kind: "success",
                result: {
                  vaults: [
                    {
                      id: "v",
                      icon: "paw",
                      color: "none",
                      name: "Vault",
                    },
                    {
                      id: "work",
                      icon: "vault",
                      color: "none",
                      name: "Work",
                    },
                    {
                      id: "shared",
                      icon: "vault",
                      color: "none",
                      name: "Shared",
                    },
                    {
                      id: "long",
                      icon: "house",
                      color: "none",
                      name: "Shared infrastructure accounts for the engineering department",
                    },
                  ]
                    .filter(
                      (vault) =>
                        window.popupState.unlockedVaultIDs.includes(vault.id) ||
                        window.popupState.lockedVaultIDs.includes(vault.id),
                    )
                    .map((vault) => ({
                      ...vault,
                      locked: window.popupState.lockedVaultIDs.includes(
                        vault.id,
                      ),
                    })),
                  logins: [
                    ...Array.from(
                      {
                        length: window.popupState.extraLogins ?? 0,
                      },
                      (_, index) => ({
                        ...login,
                        title: `Account ${index + 1}`,
                        item_id: `account-${index}`,
                      }),
                    ),
                    login,
                    {
                      ...login,
                      vault_id: "work",
                      item_id: "work-match",
                      title: "Work match",
                    },
                    {
                      ...login,
                      item_id: "j",
                      title: "Other",
                      matches_origin: false,
                      has_totp: true,
                      urls: window.popupState.omitWebsites
                        ? []
                        : websiteFixtures
                          ? [
                              "javascript:void(0)",
                            ]
                          : login.urls,
                    },
                    {
                      ...login,
                      item_id: "code",
                      title: "With code",
                      has_totp: true,
                      urls: websiteFixtures
                        ? [
                            url,
                            "https://second.example/login",
                            "file:///example",
                            "http://localhost:8080/login",
                          ]
                        : login.urls,
                    },
                  ].filter(
                    (login) =>
                      window.popupState.unlockedVaultIDs.includes(
                        login.vault_id,
                      ) &&
                      (!message.params.vault_id ||
                        login.vault_id === message.params.vault_id) &&
                      login.title
                        .toLowerCase()
                        .includes(message.params.query ?? ""),
                  ),
                  truncated: window.popupState.truncated ?? false,
                  theme: "system",
                },
              };
            if (message.type === "login.fill") {
              if (window.popupState.pauseFill) {
                await new Promise<void>((resolve) => {
                  window.popupState.resumeFill = resolve;
                });
              }
              if (window.popupState.fillError === "rejected") throw Error();
              if (window.popupState.fillError === "malformed") return null;
              return window.popupState.success
                ? "filled"
                : (window.popupState.failure ?? "unsafe");
            }
            if (message.type === "login.copy") {
              if (window.popupState.pauseCopy) {
                await new Promise<void>((resolve) => {
                  window.popupState.resumeCopy = resolve;
                });
              }
              if (window.popupState.copyFailure) {
                if (window.popupState.copyFailure === "authorization_required")
                  window.popupState.disconnected = true;
                return {
                  kind: "failure",
                  code: window.popupState.copyFailure,
                };
              }
              const { fields, item_id } = message.params;
              if (item_id === "j" && fields[0] === "password") {
                return {
                  kind: "failure",
                  code: "credential_unavailable",
                };
              }
              return {
                kind: "success",
                result: {
                  [fields[0]]: {
                    username: "test@example.org",
                    password: "synthetic-password",
                    totp: "123456",
                  }[fields[0]],
                },
              };
            }
            throw Error();
          },
        },
      },
    });
  }, fixture);
  await page.goto("https://popup.example/popup.html");
}

// capturePopup checks the inline layout and records both system themes.
async function capturePopup(page: Page, name: string): Promise<void> {
  for (const colorScheme of [
    "light",
    "dark",
  ] as const) {
    await page.emulateMedia({
      colorScheme,
    });
    const popup = page.locator("main");
    await expect(popup).toHaveCSS("width", "360px");
    expect(
      await popup.evaluate((element) => {
        const bounds = element.getBoundingClientRect();
        let bottom = 0;
        for (const child of element.querySelectorAll(
          "#authorized-view > :not([hidden], .action-menu)",
        )) {
          const rect = child.getBoundingClientRect();
          if (!rect.height) continue;
          if (
            rect.top < bottom ||
            rect.bottom > bounds.bottom ||
            child.scrollWidth > child.clientWidth
          )
            return false;
          bottom = rect.bottom;
        }
        return element.scrollHeight <= element.clientHeight;
      }),
    ).toBe(true);
    await popup.screenshot({
      path: test.info().outputPath(`${name}-${colorScheme}.png`),
    });
  }
}

// checkInitialFocus tests the first response before any credential request.
test("production popup focuses a single match without activating it", async function checkInitialFocus({
  page,
}) {
  await openProductionPopup(page, false, url, true);
  await page.waitForFunction(() => !!window.popupState.resumeSearch);
  await page.evaluate(() => {
    window.popupState.unlockedVaultIDs = [
      "work",
    ];
    window.popupState.resumeSearch?.();
  });
  await expect(page.locator(".login-fill")).toBeFocused();
  expect(
    await page.evaluate(() =>
      window.popupState.commands.map(({ type }) => type),
    ),
  ).toEqual([
    "session.status",
    "login.search",
  ]);
  await page.keyboard.press("Enter");
  expect(
    await page.evaluate(() =>
      window.popupState.commands.filter(({ type }) => type === "login.fill"),
    ),
  ).toHaveLength(1);
});

// checkPendingSearch preserves the user's choice to edit while results load.
test("production popup keeps search focus after interaction during the initial search", async function checkPendingSearch({
  page,
}) {
  await openProductionPopup(page, false, url, true);
  await page.waitForFunction(() => !!window.popupState.resumeSearch);
  const search = page.getByRole("searchbox");
  await search.click();
  await page.evaluate(() => {
    window.popupState.pauseSearch = false;
    window.popupState.resumeSearch?.();
  });
  await expect(page.locator(".login-fill")).toHaveCount(2);
  await expect(search).toBeFocused();
  for (const key of [
    "U",
    "P",
    "O",
  ]) {
    await page.keyboard.press(`Shift+${key}`);
  }
  await expect(search).toHaveValue("UPO");
  await search.fill("");
  await expect(page.locator(".login-fill")).toHaveCount(2);
  await expect(search).toBeFocused();
});

test("production popup derives website guidance again after clearing a query or vault filter", async ({
  page,
}) => {
  await openProductionPopup(page, false, "https://unrelated.example/");
  const search = page.getByRole("searchbox");
  const status = page.locator("#search-status");
  const trigger = page.locator("#vault-trigger");
  const message = "No available login for this website.";
  await expect(status).toHaveText(message);
  await expect(status).toHaveClass("info");
  await expect(status).toHaveRole("status");
  await capturePopup(page, "no-match");
  await expect(search).toBeFocused();
  await expect(page.locator(".login-title")).toHaveText([
    "Match",
    "Other",
    "With code",
  ]);
  await expect(
    page.getByRole("button", {
      name: "Actions for Other",
    }),
  ).toBeVisible();
  await page.evaluate(() => {
    window.popupState.lockedVaultIDs.push("work");
    window.popupState.truncated = true;
  });
  await search.fill("other");
  await expect(page.locator(".login-title")).toHaveText("Other");
  await expect(status).toBeEmpty();
  await expect(page.locator("#search-badges > span:visible")).toHaveText([
    "1 locked",
    "1+ results",
  ]);
  await expect(page.locator("#truncated-notice")).toHaveAttribute(
    "title",
    "Showing the first 1 login. Refine your search.",
  );
  await search.clear();
  await expect(status).toHaveText(message);
  await expect(page.locator("#locked-notice")).toBeVisible();
  await expect(page.locator("#truncated-notice")).toBeVisible();
  await expect(page.locator("#search-badges > span:visible")).toHaveText([
    "1 locked",
    "3+ results",
  ]);
  await capturePopup(page, "combined");
  await trigger.click();
  await page.locator('#vault-menu button[value="v"]').click();
  await expect(status).toBeEmpty();
  await expect(page.locator("#locked-notice")).toBeHidden();
  await expect(page.locator("#truncated-notice")).toBeVisible();
  await trigger.click();
  await page.locator('#vault-menu button[value=""]').click();
  await expect(status).toHaveText(message);
});

test("production popup keeps retry guidance until a new search succeeds", async ({
  page,
}) => {
  await openProductionPopup(page);
  const search = page.getByRole("searchbox");
  const retry = page.locator("#retry-button");
  const error = page.locator("#search-error");
  await page.evaluate(() => {
    window.popupState.searchFailure = "timeout";
  });
  await search.fill("match");
  await expect(error).toHaveRole("alert");
  await expect(error).toHaveClass("error");
  await expect(retry).toHaveAccessibleDescription(
    "Error Paw did not respond in time. Try the search again.",
  );
  await page.evaluate(() => {
    window.popupState.searchFailure = "application_busy";
  });
  await retry.click();
  await expect(error).toHaveClass("warning");
  await page.evaluate(() => {
    delete window.popupState.searchFailure;
  });
  await retry.click();
  await expect(page.locator(".login-title")).toHaveText("Match");
  await expect(error).toBeHidden();
  await expect(retry).toBeHidden();
});

test("production popup avoids a negative claim for an empty truncated prefix", async ({
  page,
}) => {
  await openProductionPopup(page);
  const search = page.getByRole("searchbox");
  await search.fill("other");
  await expect(page.locator(".login-title")).toHaveText("Other");
  await page.evaluate(() => {
    window.popupState.unlockedVaultIDs = [
      "shared",
    ];
    window.popupState.truncated = true;
  });
  await search.clear();
  await expect(page.locator("#truncated-notice")).toBeVisible();
  await expect(page.locator("#truncated-notice")).toHaveText("More results");
  await expect(page.locator("#truncated-notice")).toHaveAttribute(
    "title",
    "More results are available. Refine your search.",
  );
  await expect(page.locator(".login-title")).toHaveCount(0);
  await expect(page.locator("#search-status")).toBeEmpty();
});

test("production popup omits website guidance for an HTTP page", async ({
  page,
}) => {
  await openProductionPopup(page, false, "http://unrelated.example/");
  await expect(page.locator(".login-title").first()).toBeVisible();
  await expect(page.locator("#search-status")).toBeEmpty();
  await expect(page.locator("#search-badges")).toHaveCSS("display", "none");
  await capturePopup(page, "ordinary");
  await page.evaluate(() => {
    window.popupState.extraLogins = 42;
    window.popupState.truncated = true;
  });
  await page.getByRole("searchbox").fill("account");
  await expect(page.locator(".login-title")).toHaveCount(42);
  await expect(page.locator("#truncated-notice")).toHaveText("42+ results");
  await expect(page.locator("#truncated-notice")).toHaveAttribute(
    "title",
    "Showing the first 42 logins. Refine your search.",
  );
  await expect(page.locator("#locked-notice")).toBeHidden();
  expect(
    await page
      .locator("#results")
      .evaluate((node) => node.scrollHeight > node.clientHeight),
  ).toBe(true);
  await capturePopup(page, "truncated");
});

test("production popup lists vault lock states and preserves an unlocked selection", async ({
  page,
}) => {
  await openProductionPopup(page);
  const notice = page.locator("#locked-notice");
  const selector = page.locator("#vault-trigger");
  const menu = page.locator("#vault-menu");
  const options = menu.locator("button");
  const regularOptions = menu.locator(":scope > button");
  const lockedGroup = menu.locator('[role="group"]');
  const lockedOptions = lockedGroup.locator("button");
  const personalOption = menu.locator('button[value="v"]');
  const workOption = menu.locator('button[value="work"]');
  const label = page.locator("#vault-label");
  const search = page.locator("#search-input");
  const logins = page.locator(".login-title");
  const status = page.locator("#search-status");

  // refresh supplies the current enabled vaults and waits for the new results.
  async function refresh(
    unlockedVaultIDs: string[],
    lockedVaultIDs: string[],
    query: string,
    titles: string[],
    emptyMessage = "No matching logins.",
  ): Promise<void> {
    await page.evaluate(
      ({ unlockedVaultIDs, lockedVaultIDs }) => {
        window.popupState.unlockedVaultIDs = unlockedVaultIDs;
        window.popupState.lockedVaultIDs = lockedVaultIDs;
      },
      {
        unlockedVaultIDs,
        lockedVaultIDs,
      },
    );
    await search.fill(query);
    if (titles.length === 0) await expect(status).toHaveText(emptyMessage);
    await expect(logins).toHaveText(titles);
  }

  await expect(label).toHaveText("Vault");
  await expect(
    page.getByRole("heading", {
      name: "For this website",
    }),
  ).toBeVisible();
  await expect(status).toHaveText("Multiple logins found. Choose one.");
  await expect(status).toHaveClass("info");
  await capturePopup(page, "multiple");
  await expect(selector).toBeHidden();
  await expect(lockedGroup).toHaveCount(0);
  await expect(notice).toBeHidden();

  const personal = [
    "v",
  ];
  const work = [
    "work",
  ];
  const both = [
    ...personal,
    ...work,
  ];
  await refresh(personal, work, "match", [
    "Match",
  ]);
  await capturePopup(page, "locked");
  await expect(label).toHaveText("All vaults");
  await expect(selector).toBeVisible();
  await expect(selector).toHaveJSProperty("value", "");
  const before = await search.boundingBox();
  await selector.press("Enter");
  await expect(selector).toHaveAttribute("aria-expanded", "true");
  await expect(regularOptions.first()).toBeFocused();
  await expect(regularOptions.first()).toHaveAttribute("aria-checked", "true");
  await expect(workOption.locator(".vault-lock")).toBeVisible();
  expect(await search.boundingBox()).toEqual(before);
  await expect(options).toHaveText([
    "All vaults",
    "Vault",
    "Work",
  ]);
  await expect(regularOptions).toHaveText([
    "All vaults",
    "Vault",
  ]);
  await expect(lockedGroup).toHaveAccessibleName("Locked vaults");
  await expect(lockedOptions).toHaveText([
    "Work",
  ]);
  await expect(personalOption).toBeEnabled();
  await expect(workOption).toBeEnabled();
  await expect(notice).toBeVisible();
  await expect(notice).toHaveText("1 locked");
  await expect(notice).toHaveAttribute(
    "title",
    "1 vault is locked. Unlock it in Paw to access its logins.",
  );

  await page.keyboard.press("ArrowUp");
  await expect(workOption).toBeFocused();
  await page.keyboard.press("Home");
  await expect(regularOptions.first()).toBeFocused();
  await page.keyboard.press("End");
  await expect(workOption).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(selector).toBeFocused();
  await expect(menu).toBeHidden();
  await selector.press("ArrowDown");
  await page.keyboard.press("ArrowDown");
  await expect(personalOption).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(selector).toBeFocused();
  await expect(menu).toBeHidden();
  await expect(logins).toHaveText([
    "Match",
  ]);
  await expect(selector).toHaveJSProperty("value", "v");
  await expect(label).toHaveText("Vault");
  await expect(label.locator("img:visible")).toHaveAttribute(
    "src",
    /\/paw\.png$/,
  );
  await expect(notice).toBeHidden();
  await selector.click();
  await expect(personalOption).toHaveAttribute("aria-checked", "true");
  await workOption.click();
  await expect(selector).toBeFocused();
  await expect(page.locator("#action-feedback")).toHaveText(
    "Paw is busy. Try again.",
  );
  await expect(page.locator("#action-feedback")).toHaveClass("warning");
  await expect(selector).toHaveJSProperty("value", "v");
  await expect(search).toHaveValue("match");
  await expect(logins).toHaveText([
    "Match",
  ]);
  expect(await page.evaluate(() => window.popupState.didClose)).toBeFalsy();
  expect(await page.evaluate(() => window.popupState.commands.at(-1))).toEqual({
    type: "vault.open",
    params: {
      vault_id: "work",
    },
  });
  await page.evaluate(() => {
    window.popupState.vaultFailure = "request_in_progress";
  });
  await selector.click();
  await workOption.click();
  await expect(page.locator("#action-feedback")).toHaveText(
    "Another action is in progress. Try again.",
  );
  await page.evaluate(() => {
    window.popupState.vaultFailure = "timeout";
  });
  await selector.click();
  await workOption.click();
  await expect(page.locator("#action-feedback.error")).toHaveText(
    "Could not open vault in Paw.",
  );
  await refresh(
    both,
    [
      "shared",
    ],
    "mat",
    [
      "Match",
    ],
  );
  await expect(selector).toHaveJSProperty("value", "v");
  await expect(options).toHaveText([
    "All vaults",
    "Vault",
    "Work",
    "Shared",
  ]);
  await expect(regularOptions).toHaveText([
    "All vaults",
    "Vault",
    "Work",
  ]);
  await expect(lockedOptions).toHaveText([
    "Shared",
  ]);
  await expect(workOption).toBeEnabled();
  await expect(menu.locator('button[value="shared"]')).toBeEnabled();
  await expect(notice).toBeHidden();
  await selector.click();
  await regularOptions.first().click();
  await expect(logins).toHaveText([
    "Match",
    "Work match",
  ]);
  await expect(notice).toBeVisible();
  await selector.click();
  await personalOption.click();
  await refresh(personal, work, "matc", [
    "Match",
  ]);
  await expect(selector).toHaveJSProperty("value", "v");
  await expect(lockedOptions).toHaveText([
    "Work",
  ]);
  await expect(workOption).toBeEnabled();
  await expect(notice).toBeHidden();
  await refresh(personal, [], "ma", [
    "Match",
  ]);
  await expect(label).toHaveText("Vault");
  await expect(selector).toBeHidden();
  await expect(selector).not.toHaveAttribute("title");
  await expect(selector).not.toHaveAttribute("value");
  await expect(selector).not.toHaveAttribute("aria-label");
  await refresh(both, [], "m", [
    "Match",
  ]);
  await expect(selector).toHaveJSProperty("value", "v");
  await expect(notice).toBeHidden();

  await refresh(
    work,
    [
      ...personal,
      "shared",
    ],
    "match",
    [
      "Work match",
    ],
  );
  await expect(label).toHaveText("All vaults");
  await expect(selector).toHaveJSProperty("value", "");
  await expect(options).toHaveText([
    "All vaults",
    "Work",
    "Vault",
    "Shared",
  ]);
  await expect(lockedOptions).toHaveText([
    "Vault",
    "Shared",
  ]);
  await expect(personalOption).toBeEnabled();
  await expect(workOption).toBeEnabled();
  await expect(notice).toBeVisible();

  await refresh(both, [], "mat", [
    "Match",
    "Work match",
  ]);
  await expect(selector).toHaveJSProperty("value", "");
  await expect(lockedGroup).toHaveCount(0);
  await expect(regularOptions).toHaveText([
    "All vaults",
    "Vault",
    "Work",
  ]);
  await expect(personalOption).toBeEnabled();
  await expect(notice).toBeHidden();
  await refresh([], both, "match", []);
  await expect(label).toHaveText("All vaults");
  await expect(selector).toBeVisible();
  await expect(selector).toHaveJSProperty("value", "");
  await expect(options).toHaveText([
    "All vaults",
    "Vault",
    "Work",
  ]);
  await expect(regularOptions).toHaveText([
    "All vaults",
  ]);
  await expect(lockedOptions).toHaveText([
    "Vault",
    "Work",
  ]);
  await expect(personalOption).toBeEnabled();
  await expect(workOption).toBeEnabled();
  await expect(notice).toBeVisible();
  await expect(notice).toHaveText("2 locked");
  await expect(notice).toHaveAttribute(
    "title",
    "2 vaults are locked. Unlock them in Paw to access their logins.",
  );

  await refresh(
    [],
    personal,
    "mat",
    [],
    "This vault is locked. Unlock it in Paw.",
  );
  await expect(label).toHaveText("Vault");
  await expect(label.locator("img:visible")).toHaveAttribute(
    "src",
    /\/paw\.png$/,
  );
  await expect(selector).toBeHidden();
  await expect(lockedGroup).toHaveCount(0);
  await expect(notice).toBeHidden();

  const unlock = page.getByRole("button", {
    name: "Unlock in Paw",
  });
  await search.clear();
  await expect(status).toHaveText("This vault is locked. Unlock it in Paw.");
  await expect(status).toHaveClass("warning");
  await expect(unlock).toHaveAccessibleDescription(
    "Warning This vault is locked. Unlock it in Paw.",
  );
  await expect(unlock).toBeVisible();
  await page.evaluate(() => {
    window.popupState.success = true;
  });
  await unlock.click();
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose))
    .toBe(true);
  expect(await page.evaluate(() => window.popupState.commands.at(-1))).toEqual({
    type: "vault.open",
    params: {
      vault_id: "v",
    },
  });
  await refresh(personal, [], "match", [
    "Match",
  ]);
  await expect(unlock).toBeHidden();
  await expect(label).toHaveText("Vault");
  await expect(selector).toBeHidden();
  await expect(status).toBeEmpty();

  await refresh(both, [], "mat", [
    "Match",
    "Work match",
  ]);
  await selector.click();
  await personalOption.click();
  await expect(logins).toHaveText([
    "Match",
  ]);
  await refresh(
    work,
    [
      "shared",
    ],
    "match",
    [
      "Work match",
    ],
  );
  await expect(selector).toHaveJSProperty("value", "");
  await expect(label).toHaveText("All vaults");
  await expect(options).toHaveText([
    "All vaults",
    "Work",
    "Shared",
  ]);
  await expect(notice).toBeVisible();
});

// checkPopupMenus verifies placement, keyboard order and outside dismissal.
test("production popup anchors the vault menu and dismisses competing actions", async function checkPopupMenus({
  page,
}, testInfo) {
  await openProductionPopup(page);
  const search = page.locator("#search-input");
  await expect(page.locator(".login-title").first()).toHaveText("Match");
  const truncated = page.locator("#truncated-notice");
  await expect(truncated).toBeHidden();
  await page.evaluate(() => {
    window.popupState.truncated = true;
    window.popupState.unlockedVaultIDs.push("work");
    window.popupState.lockedVaultIDs.push("shared");
  });
  await search.fill("mat");
  const trigger = page.getByRole("button", {
    name: "Vault: All vaults",
  });
  const actions = page.locator(".login-actions").first();
  const copy = page.locator("#credential-menu");
  const vaults = page.locator("#vault-menu");
  await expect(trigger).toBeVisible();
  await expect(truncated).toBeVisible();
  await expect(truncated).toHaveText("2+ results");
  await capturePopup(page, "both");
  await search.press("Tab");
  await expect(page.locator("#new-login")).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(page.locator(".login-fill").first()).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(page.locator("#new-login")).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(search).toBeFocused();
  await page.evaluate(() => {
    window.popupState.copyFailure = "request_in_progress";
  });
  await actions.focus();
  await page.keyboard.press(`${copyModifier}+u`);
  await expect(page.locator("#action-feedback.warning")).toBeVisible();
  await expect(page.locator("#search-badges > span:visible")).toHaveCount(2);
  await capturePopup(page, "both-warning");
  await actions.click();
  await expect(copy).toBeVisible();
  // In a short popup the menu opens above the row, leaving the vault icon exposed.
  await trigger.locator(".vault-icon").click();
  await expect(copy).toBeHidden();
  await expect(vaults).toBeVisible();
  const header = await trigger.boundingBox();
  const box = await vaults.boundingBox();
  if (!header || !box) throw new Error("missing vault menu geometry");
  expect(box.x).toBeCloseTo(header.x);
  expect(box.y).toBeCloseTo(header.y + header.height);
  // checkHighlights distinguishes hover from keyboard focus in both themes.
  async function checkHighlights(menu: Locator, name: string): Promise<void> {
    const items = menu.locator("button");
    const hovered = items.nth(1);
    const focused = items.nth(2);
    await hovered.hover();
    await expect(items.first()).toBeFocused();
    await expect(items.first()).toHaveCSS(
      "background-color",
      "rgba(0, 0, 0, 0)",
    );
    await page.keyboard.press("ArrowDown");
    await page.keyboard.press("ArrowDown");
    await expect(focused).toBeFocused();
    for (const colorScheme of [
      "light",
      "dark",
    ] as const) {
      await page.emulateMedia({
        colorScheme,
      });
      await expect(hovered).not.toHaveCSS(
        "background-color",
        "rgba(0, 0, 0, 0)",
      );
      await expect(focused).toHaveCSS("background-color", "rgba(0, 0, 0, 0)");
      await expect(focused).toHaveCSS("outline-style", "solid");
      await page.locator(".popup").screenshot({
        path: testInfo.outputPath(`${name}-${colorScheme}.png`),
      });
    }
  }

  await checkHighlights(vaults, "vault");
  await actions.click();
  await expect(vaults).toBeHidden();
  await expect(copy).toBeVisible();
  await checkHighlights(copy, "copy-fill");
  await page.keyboard.press("Escape");
  await expect(actions).toBeFocused();
  await trigger.click();
  // Click outside the menu while staying clear of the search field's reset control.
  const field = await search.boundingBox();
  if (!field) throw new Error("missing search field");
  await search.click({
    position: {
      x: field.width - 34,
      y: 12,
    },
  });
  await expect(vaults).toBeHidden();
  await expect(search).toBeFocused();
});

test("production popup scrolls long vault menus inside the viewport", async ({
  page,
}) => {
  await page.setViewportSize({
    width: 360,
    height: 160,
  });
  await openProductionPopup(page);
  await expect(page.locator("#vault-label")).toHaveText("Vault");
  await page.evaluate(() => {
    window.popupState.unlockedVaultIDs.push("work", "shared", "long");
  });
  await page.locator("#search-input").fill("mat");
  const trigger = page.locator("#vault-trigger");
  await expect(trigger).toBeVisible();
  await trigger.press("ArrowUp");
  const menu = page.locator("#vault-menu");
  const last = menu.locator("button").last();
  await expect(last).toBeFocused();
  await expect(last).toBeInViewport({
    ratio: 1,
  });
  expect(await menu.evaluate((node) => node.scrollTop)).toBeGreaterThan(0);
  expect(
    await menu.evaluate((node) => node.scrollWidth <= node.clientWidth),
  ).toBe(true);
  expect(
    await last
      .locator(".vault-name")
      .evaluate((name) => name.scrollWidth > name.clientWidth),
  ).toBe(true);
  await page.keyboard.press("Enter");
  await expect(trigger).toHaveJSProperty("value", "long");
  await expect(trigger).toBeFocused();
  expect(await page.evaluate(() => document.body.scrollWidth)).toBe(360);
});

test("production popup discards pending searches when the background disconnects", async ({
  page,
}) => {
  await openProductionPopup(page);
  await expect(page.locator(".login-title")).toHaveCount(3);
  await page.evaluate(() => {
    const state = window.popupState;
    state.listener?.("session.disconnected", {
      id: "other",
    });
    state.listener?.("session.disconnected", {
      id: "paw",
      tab: {},
    });
    state.listener?.(
      {
        type: "session.disconnected",
      },
      {
        id: "paw",
      },
    );
    state.pauseSearch = true;
  });
  await expect(page.locator(".login-title")).toHaveCount(3);
  await page.locator("#search-input").fill("match");
  await page.waitForFunction(() => !!window.popupState.resumeSearch);
  await page.evaluate(() => {
    window.popupState.disconnected = true;
    window.popupState.listener?.("session.disconnected", {
      id: "paw",
    });
    window.popupState.resumeSearch?.();
  });
  await expect(page.locator("#connect-button")).toBeVisible();
  await expect(page.locator("#results")).toBeEmpty();
  await expect(page.locator("#search-input")).toHaveValue("");
  await expect(page.locator("#single-vault")).toBeEmpty();
});

test("website issue link sends only the fixed destination after explicit activation", async ({
  page,
  context,
}) => {
  const destination =
    "https://github.com/lucor/paw/issues/new?template=website_autofill.yml";
  const requests: string[] = [];
  await context.route("https://github.com/**", async (route) => {
    requests.push(route.request().url());
    expect(route.request().headers().referer).toBeUndefined();
    await route.fulfill({
      body: "Website autofill issue",
    });
  });
  await openProductionPopup(page);
  const feedback = page.locator("#action-feedback");
  const link = feedback.getByRole("link", {
    name: "reporting a website issue",
  });
  for (const failure of [
    "unrecognized",
    "write_failed",
  ] as const) {
    await page.evaluate((code) => {
      window.popupState.failure = code;
    }, failure);
    await page.locator(".login-fill").first().click();
    await expect(feedback).toContainText(
      failure === "unrecognized"
        ? "Paw couldn't recognize this login form."
        : "Paw couldn't fill this form. Some fields may already be filled.",
    );
    await expect(link).toHaveAttribute("href", destination);
    await expect(feedback).toContainText(
      "Help us improve autofill by reporting a website issue.",
    );
    await capturePopup(page, failure);
    expect(requests).toHaveLength(failure === "unrecognized" ? 0 : 1);
    const opened = context.waitForEvent("page");
    if (failure === "unrecognized") await link.click();
    else await link.press("Enter");
    const report = await opened;
    await expect(report).toHaveURL(destination);
    await report.close();
  }
  expect(requests).toEqual([
    destination,
    destination,
  ]);
  for (const failure of [
    "unsafe",
    "credential_unavailable",
    "failed",
    "partial",
    "request_in_progress",
    "application_busy",
  ] as const) {
    await page.evaluate((code) => {
      window.popupState.failure = code;
    }, failure);
    await page.locator(".login-fill").first().click();
    await expect(feedback).toHaveClass(
      failure === "request_in_progress" || failure === "application_busy"
        ? "warning"
        : "error",
    );
    await expect(feedback).not.toBeEmpty();
    await expect(link).toHaveCount(0);
  }
});

test("failed fill refreshes the query and drops a newly locked vault", async ({
  page,
}) => {
  await page.clock.install();
  await openProductionPopup(page);
  await expect(page.locator(".login-title")).toHaveCount(3);
  await page.evaluate(() => {
    window.popupState.unlockedVaultIDs.push("work");
  });
  const search = page.locator("#search-input");
  await search.fill("match");
  const selector = page.locator("#vault-trigger");
  await selector.click();
  await page.locator('#vault-menu button[value="work"]').click();
  await expect(page.locator(".login-title")).toHaveText([
    "Work match",
  ]);
  await page.evaluate(() => {
    window.popupState.unlockedVaultIDs = [
      "v",
    ];
    window.popupState.lockedVaultIDs = [
      "work",
    ];
    window.popupState.truncated = true;
    window.popupState.pauseSearch = true;
  });
  await page.locator(".login-fill").click();
  await page.waitForFunction(() => !!window.popupState.resumeSearch);
  await expect(page.locator("#results")).toBeEmpty();
  expect(
    await page.evaluate(() => window.popupState.commands.at(-1)),
  ).toMatchObject({
    type: "login.search",
    params: {
      query: "match",
      vault_id: "work",
    },
  });
  await page.evaluate(() => {
    window.popupState.pauseSearch = false;
    window.popupState.resumeSearch?.();
  });
  await expect(page.locator(".login-title")).toHaveText([
    "Match",
  ]);
  await expect(search).toHaveValue("match");
  await expect(selector).toHaveJSProperty("value", "");
  await expect(page.locator("#locked-notice")).toBeVisible();
  const feedback = page.locator("#action-feedback");
  await page.clock.fastForward(6000);
  await expect(feedback).toHaveText("Paw couldn't safely fill this form.");
  await expect(feedback).toHaveClass("error");
  await expect(page.locator("#search-badges > span:visible")).toHaveText([
    "1 locked",
    "1+ results",
  ]);
  await capturePopup(page, "fill-failure");
  await search.clear();
  await expect(feedback).toBeEmpty();
});

test("failed fill supersedes a pending search without moving focus from another control", async ({
  page,
}) => {
  await openProductionPopup(page);
  await page.evaluate(() => {
    window.popupState.pauseFill = true;
    window.popupState.pauseSearch = true;
  });
  const search = page.getByRole("searchbox");
  const fill = page.getByRole("button", {
    name: "Fill Match",
  });
  await expect(fill).toBeVisible();
  await expect(fill).toBeFocused();
  await page.keyboard.press("Enter");
  await page.waitForFunction(() => !!window.popupState.resumeFill);
  expect(await page.evaluate(() => window.popupState.commands.at(-1))).toEqual({
    type: "login.fill",
    tabId: 1,
    windowId: 2,
    url,
    vault_id: "v",
    item_id: "i",
  });
  await expect(fill).toBeDisabled();
  await search.press("ArrowDown");
  await expect(
    page.getByRole("button", {
      name: "Actions for Match",
    }),
  ).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(search).toBeFocused();
  await search.fill("match");
  await page.waitForFunction(() => !!window.popupState.resumeSearch);
  const disconnect = page.locator("#disconnect-button");
  await disconnect.focus();
  await page.evaluate(() => window.popupState.resumeFill?.());
  await expect(page.locator("#action-feedback")).toHaveText(
    "Paw couldn't safely fill this form.",
  );
  await page.evaluate(() => {
    window.popupState.resumeSearch?.();
    delete window.popupState.resumeSearch;
  });
  await page.waitForFunction(() => !!window.popupState.resumeSearch);
  await expect(page.locator("#results")).toBeEmpty();
  await page.evaluate(() => {
    window.popupState.unlockedVaultIDs = [
      "work",
    ];
    window.popupState.resumeSearch?.();
  });
  await expect(page.locator(".login-title")).toHaveText([
    "Work match",
  ]);
  await expect(disconnect).toBeFocused();
});

test("production popup distinguishes lost authorization from broken fill replies", async ({
  page,
}) => {
  await openProductionPopup(page);
  await expect(page.locator(".login-fill").first()).toBeVisible();
  await page.evaluate(() => {
    window.popupState.disconnected = true;
  });
  await page.locator(".login-fill").first().click();
  await expect(page.locator("#connect-button")).toBeVisible();
  await expect(page.locator("#connection-error")).toHaveText(
    "Your connection to Paw ended. Select Connect to continue.",
  );
  await expect(page.locator("#connection-error")).toHaveRole("alert");
  await expect(page.locator("#connection-error")).toHaveClass("error");
  await expect(page.locator("#results")).toBeEmpty();
  for (const error of [
    "rejected",
    "malformed",
  ] as const) {
    await page.reload();
    await page.evaluate((error) => {
      window.popupState.fillError = error;
    }, error);
    await page.locator(".login-fill").first().click();
    await expect(page.locator("#connection-heading")).toHaveText(
      "Connection status unavailable",
    );
    await expect(page.locator("#connection-detail")).toHaveText(
      "Select Check status to try again.",
    );
    await expect(page.locator("#connection-error")).toHaveText(
      "Could not communicate with the Paw extension.",
    );
    await expect(
      page.getByRole("button", {
        name: "Check status",
      }),
    ).toBeVisible();
    await expect(page.locator("#results")).toBeEmpty();
  }
});

test("production popup aligns login actions with keyboard order", async ({
  page,
}) => {
  await openProductionPopup(page);
  const fill = page.getByRole("button", {
    name: "Fill Match",
  });
  const website = page.getByRole("button", {
    name: `Open website for Match: ${url}`,
  });
  const actions = page.getByRole("button", {
    name: "Actions for Match",
  });
  const otherWebsite = page.getByRole("button", {
    name: `Open website for Other: ${url}`,
  });
  const otherActions = page.getByRole("button", {
    name: "Actions for Other",
  });
  await expect(actions).toBeVisible();
  const fillBox = await fill.boundingBox();
  const websiteBox = await website.boundingBox();
  const actionsBox = await actions.boundingBox();
  const otherWebsiteBox = await otherWebsite.boundingBox();
  const otherActionsBox = await otherActions.boundingBox();
  expect(fillBox).not.toBeNull();
  expect(websiteBox).not.toBeNull();
  expect(actionsBox).not.toBeNull();
  expect(otherWebsiteBox).not.toBeNull();
  expect(otherActionsBox).not.toBeNull();
  if (
    !fillBox ||
    !websiteBox ||
    !actionsBox ||
    !otherWebsiteBox ||
    !otherActionsBox
  )
    throw new Error("login actions are not visible");
  expect(fillBox.x).toBeLessThan(websiteBox.x);
  expect(websiteBox.x).toBeLessThan(actionsBox.x);
  expect(otherWebsiteBox.x).toBeLessThan(otherActionsBox.x);
  await fill.focus();
  await page.keyboard.press("Tab");
  await expect(website).toBeFocused();
  await page.keyboard.press("Tab");
  await expect(actions).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(website).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(fill).toBeFocused();
  await otherWebsite.focus();
  await page.keyboard.press("Tab");
  await expect(otherActions).toBeFocused();
  await page.keyboard.press("Shift+Tab");
  await expect(otherWebsite).toBeFocused();
});

// checkDraftNavigation verifies page binding and exclusive dispatch without results.
test("new login uses the single vault and captured HTTPS defaults", async function checkDraftNavigation({
  page,
}) {
  const title = "  Sign in to Example  ";
  await openProductionPopup(
    page,
    false,
    "https://accounts.example:8443/login?token=private#form",
    false,
    title,
  );
  const search = page.getByRole("searchbox");
  const create = page.getByRole("button", {
    name: "New login in Paw",
  });
  await search.fill("absent");
  await expect(page.getByText("No matching logins.")).toBeVisible();
  await expect(create).toHaveAttribute(
    "title",
    `New login in Paw (${copyModifier}+C)`,
  );
  await expect(create).toHaveAttribute(
    "aria-keyshortcuts",
    `${copyModifier}+C`,
  );
  await page.evaluate(() => {
    window.popupState.changedTab = {
      url: "https://accounts.example:8443/other",
    };
  });
  await search.press("Tab");
  await expect(create).toBeFocused();
  await create.press("Enter");
  await expect(page.locator("#action-feedback")).toContainText("Page changed");
  await page.evaluate(() => {
    delete window.popupState.changedTab;
    window.popupState.pauseNavigation = true;
    window.popupState.success = true;
  });
  await search.press(`${copyModifier}+c`);
  await expect(create).toBeDisabled();
  await page.keyboard.press(`${copyModifier}+c`);
  await create.dispatchEvent("click");
  await page.evaluate(() => window.popupState.resumeNavigation?.());
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose))
    .toBe(true);
  expect(
    await page.evaluate(() =>
      window.popupState.commands.filter(
        (command) => command.type === "login.new",
      ),
    ),
  ).toEqual([
    {
      type: "login.new",
      params: {
        vault_id: "v",
        title,
        url: "https://accounts.example:8443",
      },
    },
  ]);
});

// checkUnavailableDestination verifies that a stale destination triggers a catalog refresh.
test("new login refreshes a destination that locked after search", async function checkUnavailableDestination({
  page,
}) {
  await openProductionPopup(page);
  const search = page.getByRole("searchbox");
  await search.fill("missing");
  await expect(page.getByText("No matching logins.")).toBeVisible();
  // lockDestination changes the next catalog without updating the displayed vault.
  await page.evaluate(function lockDestination() {
    window.popupState.unlockedVaultIDs = [];
    window.popupState.lockedVaultIDs = [
      "v",
    ];
    window.popupState.vaultFailure = "vault_unavailable";
  });
  const create = page.locator("#new-login");
  await create.click();
  await expect(page.locator("#action-feedback.error")).toHaveText(
    "Could not open vault in Paw.",
  );
  await expect(page.locator("#unlock-vault")).toBeVisible();
  await expect(create).toBeHidden();
  await search.press(`${copyModifier}+c`);
  // draftRequests counts attempts before and after the destination became locked.
  expect(
    await page.evaluate(function draftRequests() {
      return window.popupState.commands.filter(
        ({ type }) => type === "login.new",
      );
    }),
  ).toHaveLength(1);
  await expect(search).toHaveValue("missing");
});

// checkDraftVault verifies that choosing a destination never selects a filter.
test("new login requires an explicit unlocked destination under All vaults", async function checkDraftVault({
  page,
}) {
  await openProductionPopup(
    page,
    false,
    "http://example.org/login",
    false,
    "Private title",
  );
  const search = page.getByRole("searchbox");
  const create = page.locator("#new-login");
  const destinations = page.locator("#destination-menu button");
  const filter = page.locator("#vault-trigger");
  await page.evaluate(() => {
    window.popupState.lockedVaultIDs.push("shared");
  });
  await search.fill("absent");
  await expect(filter).toHaveAccessibleName("Vault: All vaults");
  await expect(search).toBeFocused();
  await page.keyboard.press(`${copyModifier}+c`);
  await expect(destinations).toHaveText([
    "Vault",
  ]);
  const anchor = await create.boundingBox();
  const menu = await page.locator("#destination-menu").boundingBox();
  if (!anchor || !menu) throw new Error("missing destination menu geometry");
  expect(menu.x + menu.width).toBeCloseTo(anchor.x + anchor.width);
  expect(menu.y).toBeCloseTo(anchor.y + anchor.height);
  await expect(destinations).toBeInViewport();
  await expect(destinations).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(create).toBeFocused();
  await create.press("ArrowDown");
  await page.keyboard.press("Enter");
  await expect(page.locator("#action-feedback")).toContainText("Paw is busy");
  await expect(search).toHaveValue("absent");
  await expect(filter).toHaveJSProperty("value", "");
  await page.evaluate(() => {
    window.popupState.unlockedVaultIDs.push("work");
  });
  await search.fill("missing");
  await expect(destinations).toHaveCount(2);
  await create.press("ArrowUp");
  await expect(destinations.last()).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(destinations.first()).toBeFocused();
  await page.keyboard.press("End");
  await page.keyboard.press("Enter");
  await expect(page.locator("#action-feedback")).toContainText("Paw is busy");
  await expect(filter).toHaveJSProperty("value", "");
  await filter.click();
  await page
    .getByRole("menuitemradio", {
      name: "Work",
    })
    .click();
  await expect(filter).toHaveJSProperty("value", "work");
  await expect(page.getByText("No matching logins.")).toBeVisible();
  await create.click();
  await expect(page.locator("#action-feedback")).toContainText("Paw is busy");
  await expect(search).toHaveValue("missing");
  await expect(filter).toHaveJSProperty("value", "work");
  expect(
    await page.evaluate(() =>
      window.popupState.commands.filter(
        (command) => command.type === "login.new",
      ),
    ),
  ).toEqual(
    [
      "v",
      "work",
      "work",
    ].map((vault_id) => ({
      type: "login.new",
      params: {
        vault_id,
      },
    })),
  );
  await page.evaluate(() => {
    window.popupState.unlockedVaultIDs = [];
  });
  await search.fill("empty");
  await expect(create).toBeHidden();
});

for (const title of [
  undefined,
  "  ",
  "é".repeat(4096),
]) {
  // checkDraftTitle keeps the origin even when the title cannot be sent.
  test(`new login omits a title of length ${title?.length ?? 0}`, async function checkDraftTitle({
    page,
  }) {
    await openProductionPopup(
      page,
      false,
      "https://example.org/login",
      false,
      title,
    );
    await page.locator("#new-login").click();
    await expect(page.locator("#action-feedback")).toContainText("Paw is busy");
    expect(
      await page.evaluate(() => window.popupState.commands.at(-1)),
    ).toEqual({
      type: "login.new",
      params: {
        vault_id: "v",
        url: "https://example.org",
      },
    });
  });
}

// checkWebsiteNavigation keeps the proposal tied to the original page and saved IDs.
test("production popup adds only the retained website origin", async function checkWebsiteNavigation({
  page,
}) {
  await openProductionPopup(
    page,
    false,
    "https://accounts.example:8443/login?q=private#form",
  );
  const trigger = page.getByRole("button", {
    name: "Actions for Other",
  });
  const add = page.getByRole("menuitem", {
    name: "Add website",
  });
  const feedback = page.locator("#action-feedback");
  for (const change of [
    {
      id: 3,
    },
    {
      windowId: 4,
    },
    {
      url: "https://accounts.example:8443/other",
    },
    {
      pendingUrl: "https://other.example",
    },
  ]) {
    await page.evaluate((tab) => {
      window.popupState.changedTab = tab;
    }, change);
    await trigger.click();
    await page.keyboard.press("End");
    await expect(add).toBeFocused();
    await expect(add).toHaveAttribute("aria-keyshortcuts", `${copyModifier}+A`);
    await page.keyboard.press("Enter");
    await expect(feedback).toHaveText(
      "Page changed. Reopen the popup and try again.",
    );
    await expect(trigger).toBeFocused();
  }
  expect(
    await page.evaluate(() =>
      window.popupState.commands.filter(
        (command) => command.type === "login.add_website",
      ),
    ),
  ).toHaveLength(0);
  await page.evaluate(() => {
    delete window.popupState.changedTab;
    window.popupState.vaultFailure = "website_already_associated";
  });
  const search = page.getByRole("searchbox");
  await search.fill("other");
  await expect(page.locator(".login-title")).toHaveCount(1);
  await trigger.press(`${copyModifier}+a`);
  await expect(feedback).toHaveText(
    "Website already associated with this login.",
  );
  await expect(search).toHaveValue("other");
  await expect
    .poll(() => page.evaluate(() => window.popupState.commands.at(-1)?.type))
    .toBe("login.search");
  await page.evaluate(() => {
    window.popupState.success = true;
  });
  await trigger.click();
  await add.click();
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose))
    .toBe(true);
  const commands = await page.evaluate(() =>
    window.popupState.commands.filter(
      (command) => command.type === "login.add_website",
    ),
  );
  expect(commands).toHaveLength(2);
  for (const command of commands) {
    expect(command).toEqual({
      type: "login.add_website",
      params: {
        vault_id: "v",
        item_id: "j",
        url: "https://accounts.example:8443",
      },
    });
  }
});

// checkWebsiteDisconnect verifies that losing consent during the tab query aborts dispatch.
test("production popup adds only while the original session remains active", async function checkWebsiteDisconnect({
  page,
}) {
  await openProductionPopup(page);
  await page
    .getByRole("button", {
      name: "Actions for Other",
    })
    .click();
  await page.evaluate(() => {
    window.popupState.disconnectOnQuery = true;
  });
  await page
    .getByRole("menuitem", {
      name: "Add website",
    })
    .click();
  await expect(page.locator("#connect-button")).toBeVisible();
  expect(
    await page.evaluate(() =>
      window.popupState.commands.some(
        (command) => command.type === "login.add_website",
      ),
    ),
  ).toBe(false);
});

// checkLoginNavigation exercises the menu on an HTTP page without a fill target.
test("production popup opens a saved login without a page target", async function checkLoginNavigation({
  page,
}) {
  await openProductionPopup(page, false, "http://unrelated.example/");
  const search = page.getByRole("searchbox");
  await expect(page.locator(".login-title").first()).toBeVisible();
  await page.evaluate(() => {
    window.popupState.omitWebsites = true;
    window.popupState.unlockedVaultIDs.push("work");
  });
  await search.fill("other");
  await expect(page.locator(".login-title")).toHaveCount(1);
  await expect(page.locator(".website-action")).toHaveCount(0);
  await expect(page.locator("#vault-label")).toHaveText("All vaults");
  const trigger = page.getByRole("button", {
    name: "Actions for Other",
  });
  const menu = page.getByRole("menu", {
    name: "Login actions",
  });
  const view = menu.getByRole("menuitem", {
    name: "View in Paw",
  });
  await trigger.click();
  await expect(menu.getByText("Add website")).toHaveCount(0);
  await expect(menu.getByRole("separator")).toHaveCount(1);
  await expect(menu.getByRole("menuitem").first()).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(view).toBeFocused();
  await expect(view).toHaveAttribute("aria-keyshortcuts", `${copyModifier}+V`);
  await page.keyboard.press(`${copyModifier}+a`);
  await expect(view).toBeFocused();
  await page.keyboard.press("Enter");
  const feedback = page.locator("#action-feedback");
  await expect(feedback).toHaveText("Paw is busy. Try again.");
  await expect(trigger).toBeFocused();
  await expect(menu).toBeHidden();
  await page.locator("#vault-trigger").click();
  await page.locator('#vault-menu button[value="v"]').click();
  await expect(page.locator("#vault-label")).toHaveText("Vault");
  for (const [code, message] of [
    [
      "request_in_progress",
      "Another action is in progress. Try again.",
    ],
    [
      "timeout",
      "Could not open login in Paw.",
    ],
    [
      "login_unavailable",
      "Login unavailable.",
    ],
  ] as const) {
    await page.evaluate((code) => {
      window.popupState.vaultFailure = code;
    }, code);
    await trigger.click();
    await view.click();
    await expect(feedback).toHaveText(message);
    await expect(search).toHaveValue("other");
    await expect(page.locator("#vault-trigger")).toHaveJSProperty("value", "v");
  }
  await expect(search).toBeFocused();
  await expect(trigger).toBeVisible();
  const commands = await page.evaluate(() => window.popupState.commands);
  expect(commands.at(-1)?.type).toBe("login.search");
  expect(commands.filter(({ type }) => type === "login.view")).toHaveLength(4);
  await page.evaluate(() => {
    window.popupState.success = true;
  });
  await trigger.click();
  await page.keyboard.press(`${copyModifier}+v`);
  await expect(menu).toBeHidden();
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose))
    .toBe(true);
  expect(await page.evaluate(() => window.popupState.commands.at(-1))).toEqual({
    type: "login.view",
    params: {
      vault_id: "v",
      item_id: "j",
    },
  });
});

// checkCredentialMenu verifies the actions and hints available for each login.
test("production popup offers explicit fill and copy actions for the selected login", async function checkCredentialMenu({
  page,
}) {
  await openProductionPopup(page);
  await expect(page.locator(".login-fill").first()).toBeFocused();
  const fill = page.getByRole("button", {
    name: "Fill Match",
  });
  await expect(fill).toBeVisible({
    timeout: 3000,
  });
  await expect(page.locator(".login-fill")).toHaveCount(2);
  await expect(page.locator(".login-actions")).toHaveCount(3);
  await expect(page.locator(".website-action")).toHaveCount(3);
  const menu = page.getByRole("menu", {
    name: "Login actions",
  });
  const items = menu.getByRole("menuitem");
  await page
    .getByRole("button", {
      name: "Actions for Other",
    })
    .click();
  await expect(items).toHaveText([
    /^Copy username(?:Alt|Control)\+U$/,
    /^Copy password(?:Alt|Control)\+P$/,
    /^Copy OTP(?:Alt|Control)\+O$/,
    `View in Paw${copyModifier}+V`,
    `Add website${copyModifier}+A`,
  ]);
  await page.keyboard.press("Escape");
  const matchActions = page.getByRole("button", {
    name: "Actions for Match",
  });
  await matchActions.click();
  await expect(items).toHaveText([
    /^Copy username(?:Alt|Control)\+U$/,
    /^Copy password(?:Alt|Control)\+P$/,
    /^Fill usernameShift\+U$/,
    /^Fill passwordShift\+P$/,
    `View in Paw${copyModifier}+V`,
  ]);
  await page.keyboard.press("Escape");
  const codeActions = page.getByRole("button", {
    name: "Actions for With code",
  });
  await codeActions.click();
  await expect(items).toHaveText([
    /^Copy username(?:Alt|Control)\+U$/,
    /^Copy password(?:Alt|Control)\+P$/,
    /^Copy OTP(?:Alt|Control)\+O$/,
    /^Fill usernameShift\+U$/,
    /^Fill passwordShift\+P$/,
    /^Fill OTPShift\+O$/,
    `View in Paw${copyModifier}+V`,
  ]);
  for (const name of [
    "Copy OTP",
    "Fill OTP",
  ]) {
    const action = menu.getByRole("menuitem", {
      name,
      exact: true,
    });
    await expect(action).toBeInViewport({
      ratio: 1,
    });
    expect(
      await action.evaluate(
        (button) => button.scrollWidth <= button.clientWidth,
      ),
    ).toBe(true);
  }
  expect(
    await page.evaluate(() =>
      window.popupState.commands.map((command) => command.type),
    ),
  ).toStrictEqual([
    "session.status",
    "login.search",
  ]);
  await items
    .filter({
      hasText: "Copy username",
    })
    .click();
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose))
    .toBe(true);
  expect(await page.evaluate(() => window.popupState.copied)).toBe(
    "test@example.org",
  );
  expect(await page.evaluate(() => window.popupState.commands.at(-1))).toEqual({
    type: "login.copy",
    params: {
      mode: "copy",
      vault_id: "v",
      item_id: "code",
      fields: [
        "username",
      ],
    },
  });
  await page.reload();
  await codeActions.click();
  await page.keyboard.press("End");
  await expect(items.last()).toBeFocused();
  await expect(items.last()).toHaveText(`View in Paw${copyModifier}+V`);
  await page.keyboard.press("ArrowUp");
  await expect(menu.getByText("Fill OTP")).toBeFocused();
  await page.keyboard.press("Enter");
  const warning = page.getByText("Paw couldn't safely fill this field.");
  await expect(warning).toBeVisible();
  await expect(page.locator("#search-input")).toBeFocused();
  expect(
    await warning.evaluate(
      (node) =>
        node.scrollWidth <= node.clientWidth &&
        node.getBoundingClientRect().left >= 0,
    ),
  ).toBe(true);
  expect(await page.evaluate(() => window.popupState.didClose)).toBeUndefined();
  expect(await page.evaluate(() => window.popupState.commands.at(-2))).toEqual({
    type: "login.fill",
    tabId: 1,
    windowId: 2,
    url,
    vault_id: "v",
    item_id: "code",
    field: "totp",
  });
  await fill.click();
  await expect(page.locator("#search-input")).toBeFocused();
  await expect(
    page.getByText("Paw couldn't safely fill this form."),
  ).toBeVisible({
    timeout: 3000,
  });
  expect(await page.evaluate(() => window.popupState.didClose)).toBeUndefined();
  expect(
    await page.evaluate(() => window.popupState.commands.at(-2)),
  ).toStrictEqual({
    type: "login.fill",
    tabId: 1,
    windowId: 2,
    url,
    vault_id: "v",
    item_id: "i",
  });
  expect(
    await page.evaluate(() =>
      window.popupState.commands.slice(-4).map(({ type }) => type),
    ),
  ).toEqual([
    "login.fill",
    "login.search",
    "login.fill",
    "login.search",
  ]);
  await page.evaluate(() => {
    window.popupState.success = true;
  });
  await fill.click();
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose), {
      timeout: 3000,
    })
    .toBe(true);
  await page.reload();
  await matchActions.click();
  await page.evaluate(() => {
    window.popupState.success = true;
  });
  await items
    .filter({
      hasText: "Fill password",
    })
    .click();
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose))
    .toBe(true);
});

test("production popup replaces transient copy feedback and clears it on schedule", async ({
  page,
}) => {
  const start = new Date("2026-01-01T00:00:00Z");
  await page.clock.install({
    time: start,
  });
  await openProductionPopup(page);
  const action = page.locator(".login-actions").first();
  await action.focus();
  const feedback = page.locator("#action-feedback");
  await expect(feedback).toHaveAttribute("role", "status");
  await expect(feedback).toHaveAttribute("aria-atomic", "true");
  await page.clock.pauseAt(new Date(start.getTime() + 60_000));

  await page.evaluate(() => {
    window.popupState.pauseCopy = true;
    window.popupState.copyFailure = "request_in_progress";
  });
  await page.keyboard.press(`${copyModifier}+u`);
  await page.keyboard.press(`${copyModifier}+u`);
  await expect(feedback).toHaveText("Copy in progress");
  await expect(feedback).toHaveClass("warning");
  expect(await page.evaluate(() => window.popupState.didClose)).toBeUndefined();
  await page.clock.fastForward(1000);
  const other = page.getByRole("button", {
    name: "Actions for Other",
  });
  const menu = page.locator("#credential-menu");
  await other.click();
  // expectAnchored checks the menu above the last row without moving focus.
  async function expectAnchored(): Promise<void> {
    const anchor = await other.boundingBox();
    const box = await menu.boundingBox();
    if (!anchor || !box) throw new Error("missing credential menu geometry");
    expect(Math.abs(box.y + box.height - anchor.y)).toBeLessThan(1);
    await expect(menu.locator("button").first()).toBeFocused();
  }
  await expectAnchored();
  await page.evaluate(() => {
    window.popupState.pauseCopy = false;
    window.popupState.resumeCopy?.();
  });
  await expect(feedback).toHaveText(
    "Another action is in progress. Try again.",
  );
  await page.clock.fastForward(4000);
  await expectAnchored();
  await expect(feedback).toHaveClass("warning");
  await expect(feedback).toHaveText(
    "Another action is in progress. Try again.",
  );
  await page.clock.fastForward(999);
  await expect(feedback).toHaveText(
    "Another action is in progress. Try again.",
  );
  await page.clock.fastForward(1);
  await expect(feedback).toBeEmpty();
  await expectAnchored();
  await page.keyboard.press("Escape");
  await action.focus();

  const commandCount = await page.evaluate(() => {
    window.popupState.copyFailure = "login_unavailable";
    return window.popupState.commands.length;
  });
  await page.keyboard.press(`${copyModifier}+u`);
  await expect(feedback).toHaveText("Credential unavailable");
  await expect(page.getByRole("searchbox")).toBeFocused();
  await expect(page.locator(".login-actions")).toHaveCount(3);
  expect(
    await page.evaluate(
      (offset) =>
        window.popupState.commands.slice(offset).map(({ type }) => type),
      commandCount,
    ),
  ).toEqual([
    "login.copy",
    "login.search",
  ]);
  expect(await page.evaluate(() => window.popupState.didClose)).toBeUndefined();
});

test("production popup waits for the clipboard before closing after a menu copy", async ({
  page,
}) => {
  const start = new Date("2026-01-01T00:00:00Z");
  await page.clock.install({
    time: start,
  });
  await openProductionPopup(page);
  const action = page.locator(".login-actions").first();
  const feedback = page.locator("#action-feedback");
  const copy = page.getByRole("menuitem", {
    name: "Copy username",
  });
  await page.clock.pauseAt(new Date(start.getTime() + 60_000));
  await page.evaluate(() => {
    window.popupState.pauseClipboard = true;
  });
  await action.click();
  await copy.click();
  await expect
    .poll(() => page.evaluate(() => typeof window.popupState.finishClipboard))
    .toBe("function");
  await expect(action).toBeFocused();
  expect(await page.evaluate(() => window.popupState.didClose)).toBeUndefined();

  await page.keyboard.press(`${copyModifier}+p`);
  await expect(feedback).toHaveText("Copy in progress");
  expect(
    await page.evaluate(() =>
      window.popupState.commands.filter(({ type }) => type === "login.copy"),
    ),
  ).toHaveLength(1);
  await page.evaluate(() => window.popupState.finishClipboard?.(false));
  await expect(feedback).toHaveText("Clipboard write failed");
  await expect(feedback).toHaveClass("error");
  await capturePopup(page, "clipboard-failure");
  await expect(action).toBeFocused();
  expect(await page.evaluate(() => window.popupState.didClose)).toBeUndefined();
  expect(await page.evaluate(() => window.popupState.copied)).toBeUndefined();

  await action.click();
  await copy.click();
  await expect
    .poll(() => page.evaluate(() => typeof window.popupState.finishClipboard))
    .toBe("function");
  expect(await page.evaluate(() => window.popupState.didClose)).toBeUndefined();
  await page.evaluate(() => window.popupState.finishClipboard?.(true));
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose))
    .toBe(true);
  expect(await page.evaluate(() => window.popupState.copied)).toBe(
    "test@example.org",
  );
  await expect(feedback).toBeEmpty();
});

test("production popup stays open when copy retrieval or authorization fails", async ({
  page,
}) => {
  await openProductionPopup(page);
  const action = page.locator(".login-actions").first();
  const feedback = page.locator("#action-feedback");
  await action.focus();
  await page.evaluate(() => {
    window.popupState.copyFailure = "send_failed";
  });
  await page.keyboard.press(`${copyModifier}+u`);
  await expect(feedback).toHaveText("Could not copy credential");
  await expect(feedback).toHaveClass("error");
  await expect(action).toBeFocused();
  expect(await page.evaluate(() => window.popupState.didClose)).toBeUndefined();
  expect(await page.evaluate(() => window.popupState.copied)).toBeUndefined();

  await page.evaluate(() => {
    window.popupState.copyFailure = "authorization_required";
  });
  await page.keyboard.press(`${copyModifier}+u`);
  await expect(
    page.getByRole("region", {
      name: "Not connected to Paw",
    }),
  ).toBeVisible();
  await expect(action).toHaveCount(0);
  await expect(feedback).toBeVisible();
  await expect(feedback).toHaveText("Connection to Paw lost");
  await expect(feedback).toHaveClass("error");
  expect(await page.evaluate(() => window.popupState.didClose)).toBeUndefined();
  expect(await page.evaluate(() => window.popupState.copied)).toBeUndefined();
});

test("production popup navigates and copies only from an explicitly focused login", async ({
  page,
}) => {
  await openProductionPopup(page);
  const search = page.getByRole("searchbox");
  const actions = page.locator(".login-actions");
  const fill = page.getByRole("button", {
    name: "Fill Match",
  });
  const codeFill = page.getByRole("button", {
    name: "Fill With code",
  });
  const feedback = page.locator("#action-feedback");
  const menu = page.getByRole("menu");
  await expect(page.locator(".login-fill").first()).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(search).toBeFocused();
  await expect(actions).toHaveCount(3);
  await page.keyboard.press(`${copyModifier}+u`);
  await page.keyboard.press("ArrowUp");
  await expect(search).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(fill).toBeFocused();
  await expect(actions.nth(0).locator("..")).toHaveCSS(
    "outline-style",
    "solid",
  );
  for (const keys of [
    "Alt+k",
    "Shift+k",
    "Alt+Shift+u",
    "Alt+Shift+k",
    "Alt+Shift+o",
    "Alt+Shift+p",
  ]) {
    await page.keyboard.press(keys);
  }
  await page.keyboard.press(`${copyModifier}+o`);
  await page.keyboard.press("ArrowUp");
  await expect(search).toBeFocused();
  expect(
    await page.evaluate(() =>
      window.popupState.commands.map(({ type }) => type),
    ),
  ).toEqual([
    "session.status",
    "login.search",
  ]);

  await page.keyboard.press("ArrowDown");
  await page.keyboard.press(`${copyModifier}+u`);
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose))
    .toBe(true);
  expect(await page.evaluate(() => window.popupState.copied)).toBe(
    "test@example.org",
  );
  expect(
    await page.evaluate(() => window.popupState.commands.at(-1)),
  ).toMatchObject({
    type: "login.copy",
    params: {
      item_id: "i",
      fields: [
        "username",
      ],
    },
  });
  await page.reload();
  await expect(fill).toBeVisible();
  await search.press("ArrowDown");
  await expect(fill).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(codeFill).toBeFocused();
  await page.keyboard.press(`${copyModifier}+p`);
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose))
    .toBe(true);
  expect(
    await page.evaluate(() => window.popupState.commands.at(-1)),
  ).toMatchObject({
    type: "login.copy",
    params: {
      item_id: "code",
      fields: [
        "password",
      ],
    },
  });
  expect(await page.evaluate(() => window.popupState.copied)).toBe(
    "synthetic-password",
  );
  await page.reload();
  await actions.nth(1).focus();
  await page.keyboard.press("Enter");
  await expect(menu.getByText("Copy username")).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(menu.getByText("Copy password")).toBeFocused();
  await page.keyboard.press(`${copyModifier}+o`);
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose))
    .toBe(true);
  await expect(menu).toBeHidden();
  await expect(actions.nth(1)).toBeFocused();
  expect(await page.evaluate(() => window.popupState.copied)).toBe("123456");

  await page.reload();
  await expect(fill).toBeVisible();
  await page.addStyleTag({
    content: "#results { max-height: 120px }",
  });
  await search.press("ArrowDown");
  await expect(fill).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(codeFill).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(actions.nth(2)).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(codeFill).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(actions.nth(2)).toBeFocused();
  await expect(actions.nth(2)).toBeInViewport();
  await expect
    .poll(() =>
      page.locator("#results").evaluate((results) => results.scrollTop),
    )
    .toBeGreaterThan(0);
  await page.keyboard.press("ArrowDown");
  await expect(actions.nth(2)).toBeFocused();
  await page.keyboard.press(`${copyModifier}+p`);
  await expect(feedback).toHaveText("Credential unavailable");
  expect(
    await page.evaluate(() => window.popupState.commands.at(-1)),
  ).toMatchObject({
    type: "login.copy",
    params: {
      item_id: "j",
      fields: [
        "password",
      ],
    },
  });
  expect(await page.evaluate(() => window.popupState.didClose)).toBeUndefined();
  expect(await page.evaluate(() => window.popupState.copied)).toBeUndefined();
  await page.keyboard.press("Enter");
  await expect(menu).toBeVisible();
  await search.fill("other");
  await expect(actions).toHaveCount(1);
  await expect(menu).toBeHidden();
  await expect(search).toBeFocused();
  await page.keyboard.press(`${copyModifier}+u`);
  expect(
    await page.evaluate(() =>
      window.popupState.commands.filter(({ type }) => type === "login.copy"),
    ),
  ).toHaveLength(1);
  await page.keyboard.press("ArrowDown");
  await expect(actions.first()).toHaveAccessibleName("Actions for Other");
  await expect(actions.first()).toBeFocused();
  await page.keyboard.press("Enter");
  await expect(menu.getByText("Copy username")).toBeFocused();
});

test("production popup fills only from an explicitly focused login or its open menu", async ({
  page,
}) => {
  await openProductionPopup(page);
  const search = page.getByRole("searchbox");
  const actions = page.locator(".login-actions");
  const fill = page.getByRole("button", {
    name: "Fill Match",
  });
  const menu = page.getByRole("menu", {
    name: "Login actions",
  });
  await expect(actions).toHaveCount(3);
  await expect(page.locator(".login-fill").first()).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(search).toBeFocused();
  await page.keyboard.press("ArrowDown");
  await expect(fill).toBeFocused();
  await page.keyboard.press("Shift+o");
  await actions.nth(2).focus();
  await page.keyboard.press("Shift+p");
  await page.keyboard.press("Enter");
  await expect(
    menu.getByRole("menuitem", {
      name: "Copy username",
    }),
  ).toBeFocused();
  await page.keyboard.press("Shift+u");
  await expect(menu).toBeVisible();
  await page.keyboard.press("Escape");
  expect(
    await page.evaluate(() =>
      window.popupState.commands.map(({ type }) => type),
    ),
  ).toEqual([
    "session.status",
    "login.search",
  ]);
  await expect(menu).toBeHidden();

  await search.press("ArrowDown");
  await expect(fill).toBeFocused();
  await page.keyboard.press("Shift+u");
  await expect(
    page.getByRole("status").filter({
      hasText: "Paw couldn't safely fill this field.",
    }),
  ).toBeVisible();
  await expect(search).toBeFocused();
  await expect(actions).toHaveCount(3);
  expect(await page.evaluate(() => window.popupState.didClose)).toBeUndefined();
  await page.evaluate(() => {
    window.popupState.success = true;
  });
  await actions.nth(0).focus();
  await page.keyboard.press("Shift+p");
  await expect
    .poll(() => page.evaluate(() => window.popupState.didClose))
    .toBe(true);

  await actions.nth(1).click();
  await expect(
    menu.getByRole("menuitem", {
      name: "Copy username",
    }),
  ).toBeFocused();
  await page.keyboard.press("Shift+o");
  await expect(menu).toBeHidden();
  await expect(actions.nth(1)).toBeFocused();
  await page.evaluate(() => {
    window.popupState.disconnected = true;
    window.popupState.listener?.("session.disconnected", {
      id: "paw",
    });
  });
  await expect(page.locator("#connect-button")).toBeVisible();
  await page.keyboard.press("Shift+p");
  await page.keyboard.press(`${copyModifier}+p`);
  expect(
    await page.evaluate(() =>
      window.popupState.commands.filter(
        ({ type }) => type.startsWith("login.") && type !== "login.search",
      ),
    ),
  ).toEqual([
    {
      type: "login.fill",
      tabId: 1,
      windowId: 2,
      url,
      vault_id: "v",
      item_id: "i",
      field: "username",
    },
    {
      type: "login.fill",
      tabId: 1,
      windowId: 2,
      url,
      vault_id: "v",
      item_id: "i",
      field: "password",
    },
    {
      type: "login.fill",
      tabId: 1,
      windowId: 2,
      url,
      vault_id: "v",
      item_id: "code",
      field: "totp",
    },
  ]);
});

// checkMacCopy verifies Control and rejects Option in the same login menu.
test("production popup uses macOS Control for copy and websites", async function checkMacCopy({
  page,
}) {
  // useMacPlatform selects macOS shortcuts on every test host.
  await page.addInitScript(function useMacPlatform() {
    Object.defineProperty(navigator, "platform", {
      value: "MacIntel",
    });
  });
  await openProductionPopup(page, true);
  for (const [key, field] of [
    [
      "u",
      "username",
    ],
    [
      "p",
      "password",
    ],
    [
      "o",
      "totp",
    ],
  ] as const) {
    await page
      .getByRole("button", {
        name: "Actions for With code",
      })
      .click();
    await page.keyboard.press(`Alt+${key}`);
    await expect(page.getByRole("menuitem").first()).toBeFocused();
    await page.keyboard.press(`Control+${key}`);
    await expect(page.getByRole("menu")).toBeHidden();
    // copyRequests includes any accidental dispatch from the obsolete shortcut.
    const copies = await page.evaluate(function copyRequests() {
      return window.popupState.commands.filter(
        ({ type }) => type === "login.copy",
      );
    });
    expect(copies).toHaveLength(1);
    expect(copies[0]).toMatchObject({
      params: {
        item_id: "code",
        fields: [
          field,
        ],
      },
    });
    await page.reload();
  }
  await page
    .getByRole("button", {
      name: "Actions for With code",
    })
    .click();
  await page.keyboard.press("Alt+g");
  await expect(page.getByRole("menuitem").first()).toBeFocused();
  await page.keyboard.press("Control+g");
  await expect(
    page.locator(".website-destinations button").first(),
  ).toBeFocused();
});

for (const [platform, modifier] of [
  [
    "Linux x86_64",
    "Alt",
  ],
  [
    "MacIntel",
    "Control",
  ],
] as const) {
  // checkActionRouting verifies which keystrokes the popup consumes on each platform.
  test(`production popup routes ${modifier} actions by focus and availability`, async function checkActionRouting({
    page,
  }) {
    // usePlatform selects the shortcut modifier independently of the test host.
    await page.addInitScript(function usePlatform(platform) {
      Object.defineProperty(navigator, "platform", {
        value: platform,
      });
    }, platform);
    await openProductionPopup(page);
    const search = page.getByRole("searchbox");
    const fill = page.locator(".login-fill").first();
    await expect(fill).toBeFocused();

    // consumed dispatches a cancelable keydown to observe preventDefault directly.
    function consumed(key: string) {
      // dispatch sends the shortcut to the actual focused control.
      return page.evaluate(
        function dispatch({ key, modifier }) {
          return !document.activeElement?.dispatchEvent(
            new KeyboardEvent("keydown", {
              key,
              bubbles: true,
              cancelable: true,
              altKey: modifier === "Alt",
              ctrlKey: modifier === "Control",
            }),
          );
        },
        {
          key,
          modifier,
        },
      );
    }

    expect(await consumed("a")).toBe(false);
    await search.focus();
    for (const key of [
      "u",
      "p",
      "o",
      "a",
      "v",
      "g",
    ]) {
      expect(await consumed(key)).toBe(false);
    }
    expect(await consumed("c")).toBe(true);
    await expect(page.locator("#action-feedback")).toContainText("Paw is busy");
    const other = page.getByRole("button", {
      name: "Actions for Other",
    });
    await other.focus();
    await page.keyboard.press(`${modifier}+v`);
    await other.click();
    await expect(
      page
        .getByRole("menuitem", {
          name: "Add website",
        })
        .locator(".credential-shortcut"),
    ).toHaveText(`${modifier}+A`);
    await page.keyboard.press(`${modifier}+a`);
    await expect(other).toBeFocused();
    await other.click();
    await page.keyboard.press(`${modifier}+c`);
    await expect(page.getByRole("menu")).toBeHidden();
    // commandTypes includes unexpected navigation from ignored keys.
    expect(
      await page.evaluate(function commandTypes() {
        return window.popupState.commands.map(({ type }) => type);
      }),
    ).toEqual([
      "session.status",
      "login.search",
      "login.new",
      "login.view",
      "login.add_website",
      "login.new",
    ]);
  });

  // checkHints verifies labels, accessibility and layout on both platforms.
  test(`production popup shows ${modifier} shortcuts without adding tab stops`, async function checkHints({
    page,
  }, testInfo) {
    await page.addInitScript((platform) => {
      Object.defineProperty(navigator, "platform", {
        value: platform,
      });
    }, platform);
    await openProductionPopup(page);
    await page
      .getByRole("button", {
        name: "Actions for With code",
      })
      .click();
    const menu = page.getByRole("menu", {
      name: "Login actions",
    });
    for (const [name, keys] of [
      [
        "Copy username",
        `${modifier}+U`,
      ],
      [
        "Copy password",
        `${modifier}+P`,
      ],
      [
        "Copy OTP",
        `${modifier}+O`,
      ],
      [
        "Fill username",
        "Shift+U",
      ],
      [
        "Fill password",
        "Shift+P",
      ],
      [
        "Fill OTP",
        "Shift+O",
      ],
      [
        "View in Paw",
        `${modifier}+V`,
      ],
    ] as const) {
      const item = menu.getByRole("menuitem", {
        name,
        exact: true,
      });
      await expect(item).toHaveAttribute("aria-keyshortcuts", keys);
      await expect(item).toHaveAttribute("tabindex", "-1");
      const hint = item.locator(".credential-shortcut");
      await expect(hint).toHaveText(keys);
      expect(await hint.evaluate((element) => element.tabIndex)).toBe(-1);
    }

    for (const colorScheme of [
      "light",
      "dark",
    ] as const) {
      await page.emulateMedia({
        colorScheme,
      });
      await expect(
        menu.getByText("View in Paw").locator("img:visible"),
      ).toHaveAttribute("src", `/icons/ui/${colorScheme}/paw.png`);
      expect(
        await menu.evaluate((element) => {
          const bounds = element.getBoundingClientRect();
          return (
            bounds.left >= 0 &&
            bounds.right <= document.body.clientWidth &&
            element.scrollWidth <= element.clientWidth
          );
        }),
      ).toBe(true);
      await page.locator("main").screenshot({
        path: testInfo.outputPath(
          `paw-credential-menu-${modifier.toLowerCase()}-${colorScheme}.png`,
        ),
      });
    }
  });
}

// checkWebsiteChoice verifies focus and explicit selection for multiple websites.
test("production popup opens websites only for the selected login and requires a destination choice", async function checkWebsiteChoice({
  page,
}) {
  await openProductionPopup(page, true);
  const search = page.getByRole("searchbox");
  const actions = page.locator(".login-actions");
  const menu = page.getByRole("menu");
  await expect(actions).toHaveCount(3);
  const noWebsite = page.getByRole("button", {
    name: "Actions for Other",
  });
  const matchActions = page.getByRole("button", {
    name: "Actions for Match",
  });
  await expect(noWebsite.locator("..").locator(".website-action")).toHaveCount(
    0,
  );
  const noWebsiteBox = await noWebsite.boundingBox();
  const website = matchActions.locator("..").locator(".website-action");
  await expect(website).toHaveAttribute(
    "aria-keyshortcuts",
    `${copyModifier}+G`,
  );
  const matchActionsBox = await matchActions.boundingBox();
  if (!noWebsiteBox || !matchActionsBox)
    throw new Error("login actions are not visible");
  expect(noWebsiteBox.x).toBeCloseTo(matchActionsBox.x, 0);
  await expect(page.locator(".login-fill").first()).toBeFocused();
  await page.keyboard.press("ArrowUp");
  await expect(search).toBeFocused();
  await page.keyboard.press(`${copyModifier}+g`);
  await page
    .getByRole("button", {
      name: "Actions for Other",
    })
    .focus();
  await page.keyboard.press(`${copyModifier}+g`);
  expect(await page.evaluate(() => window.popupState.openedTabs)).toEqual([]);

  await search.press("ArrowDown");
  await expect(
    page.getByRole("button", {
      name: "Fill Match",
    }),
  ).toBeFocused();
  await page.keyboard.press(`${copyModifier}+g`);
  expect(await page.evaluate(() => window.popupState.openedTabs)).toEqual([
    {
      url,
      active: true,
    },
  ]);
  await matchActions.focus();
  await page.keyboard.press(`${copyModifier}+g`);
  expect(await page.evaluate(() => window.popupState.openedTabs)).toEqual([
    {
      url,
      active: true,
    },
    {
      url,
      active: true,
    },
  ]);
  await page
    .getByRole("button", {
      name: "Actions for With code",
    })
    .click();
  await expect(menu.getByText("Copy username")).toBeFocused();
  await page.keyboard.press(`${copyModifier}+g`);
  await expect(menu).toBeHidden();
  const chooser = page.getByRole("button", {
    name: "Open websites for With code",
  });
  const first = page.getByRole("button", {
    name: `Open website for With code: ${url}`,
  });
  const second = page.getByRole("button", {
    name: "Open website for With code: https://second.example/login",
  });
  await expect(chooser).toHaveAttribute("aria-expanded", "true");
  await expect(first).toBeFocused();
  await expect(second).toBeVisible();
  await expect(
    page.getByRole("button", {
      name: /file:\/\/\/example|http:\/\/localhost:8080/,
    }),
  ).toHaveCount(0);
  await page.keyboard.press("Tab");
  await expect(second).toBeFocused();
  await page.keyboard.press(`${copyModifier}+g`);
  await expect(first).toBeFocused();
  expect(await page.evaluate(() => window.popupState.openedTabs)).toHaveLength(
    2,
  );
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");
  expect(await page.evaluate(() => window.popupState.openedTabs)).toEqual([
    {
      url,
      active: true,
    },
    {
      url,
      active: true,
    },
    {
      url: "https://second.example/login",
      active: true,
    },
  ]);
  expect(
    await page.evaluate(() =>
      window.popupState.commands.map(({ type }) => type),
    ),
  ).toEqual([
    "session.status",
    "login.search",
  ]);
  await page.evaluate(() => {
    window.popupState.rejectWebsite = true;
  });
  await first.click();
  await expect(page.locator("#action-feedback.error")).toHaveText(
    "Could not open this website.",
  );
});

for (const build of [
  "chrome",
  "firefox",
] as const) {
  for (const scenario of [
    "login",
    "populated-shortcut",
    "populated-popup",
    "disabled-shortcut",
    "readonly-popup",
    "sender-fragment",
    "populated-before-retrieval",
    "username",
    "password",
    "totp",
    "return",
    "select",
    "unrecognized",
    "replace",
    "get",
  ] as const) {
    test(`${build} browser command or manual popup fill retains the original inputs for ${scenario}`, async ({
      page,
    }) => {
      // command reuses the populated login checks for password-step variants.
      const command =
        scenario === "disabled-shortcut"
          ? "populated-shortcut"
          : scenario === "readonly-popup" || scenario === "sender-fragment"
            ? "populated-popup"
            : scenario;
      const populated =
        command === "populated-shortcut" ||
        command === "populated-popup" ||
        command === "populated-before-retrieval";
      const shortcut = command !== "populated-popup";
      // action exercises cross-origin submission while login.get stays bound to origin.
      const action =
        command === "login" || command === "password"
          ? ' action="https://auth.example.net/session"'
          : "";
      await page.route(url, (route) =>
        route.fulfill({
          contentType: "text/html",
          body: populated
            ? `<!doctype html>${populatedLogin}`
            : `<!doctype html><form method="${command === "get" ? "get" : "post"}"${action}>${login}<input autocomplete="one-time-code"><button>Submit</button></form>`,
        }),
      );
      await page.goto(url);
      const { api, port, onMessage, popup, completed, popupWindows } =
        await productionBackground(build, page);
      const tab = await api.tabs.get();
      // selection connects the built popup to the same background as the shortcut.
      const selection =
        (command === "select" ||
          command === "unrecognized" ||
          command === "populated-popup") &&
        build === "chrome"
          ? await page.context().newPage()
          : undefined;
      if (selection) {
        await selection.exposeFunction(
          "sendToBackground",
          (message: unknown) =>
            new Promise((resolve) => onMessage.emit(message, popup, resolve)),
        );
        const open = api.action.openPopup;
        // openPopup loads a new document with a different set of available accounts.
        api.action.openPopup = async (options) => {
          await open(options);
          await openProductionPopup(selection);
        };
        await page.bringToFront();
      }
      await page.exposeFunction(
        "redeem",
        (message: unknown) =>
          new Promise((resolve) =>
            onMessage.emit(
              message,
              {
                id: "paw",
                tab,
                frameId: 0,
                url: scenario === "sender-fragment" ? `${url}#previous` : url,
                origin,
              },
              resolve,
            ),
          ),
      );
      await page.evaluate(() => {
        window.submissions = 0;
        window.fillEvents = [];
        // recordEvent records fill events and their original target.
        function recordEvent(event: Event) {
          if (event.target instanceof HTMLInputElement)
            window.fillEvents.push(`${event.type}:${event.target.id}`);
        }
        document.addEventListener("input", recordEvent);
        document.addEventListener("change", recordEvent);
        // preventSubmission records attempts without leaving the fixture.
        function preventSubmission(event: Event) {
          event.preventDefault();
          window.submissions++;
        }
        document.addEventListener("submit", preventSubmission);
        window.listeners = new Set();
        Object.assign(window, {
          browser: {
            runtime: {
              id: "paw",
              onMessage: {
                // addListener connects the injected script to the simulated tab.
                addListener: (listener: StartListener) =>
                  window.listeners.add(listener),
                // removeListener tracks cleanup after completion.
                removeListener: (listener: StartListener) =>
                  window.listeners.delete(listener),
              },
              sendMessage: window.redeem,
            },
          },
        });
      });
      const inputs = page.locator("input");
      if (scenario === "disabled-shortcut" || scenario === "readonly-popup") {
        await inputs
          .first()
          .evaluate(
            (input, attribute) => input.setAttribute(attribute, ""),
            scenario === "disabled-shortcut" ? "disabled" : "readonly",
          );
      }
      // ambiguous exercises popup selection with an intact or replaced input.
      const ambiguous = command === "select" || command === "replace";
      // fills identifies operations that can write to the original inputs.
      const fills = !ambiguous && command !== "return";
      // field selects the credential requested by a manual popup fill.
      const field =
        ambiguous || populated
          ? undefined
          : command === "return" || command === "get"
            ? "password"
            : command === "login" || command === "unrecognized"
              ? undefined
              : command;
      // fields lists only the credentials required by the captured inputs.
      const fields =
        field === undefined
          ? Object.keys(values).filter((key) => !populated || key !== "totp")
          : [
              field,
            ];
      await inputs
        .nth(
          populated
            ? 1
            : field === undefined
              ? 0
              : Object.keys(values).indexOf(field),
        )
        .focus();
      if (command === "unrecognized")
        await page.locator("form").evaluate((form) => form.remove());
      const status =
        field === undefined && (shortcut || selection)
          ? completed.promise
          : new Promise((resolve) =>
              onMessage.emit(
                {
                  type: "login.fill",
                  tabId: tab.id,
                  windowId: tab.windowId,
                  url,
                  vault_id: "v",
                  item_id: "i",
                  ...(field === undefined
                    ? {}
                    : {
                        field,
                      }),
                },
                popup,
                resolve,
              ),
            );
      if (field === undefined && shortcut)
        api.commands.onCommand.emit("fill-login", tab);
      if (command === "populated-popup" && selection) {
        await openProductionPopup(selection);
        await selection
          .getByRole("button", {
            name: "Fill Match",
            exact: true,
          })
          .click();
      }
      if (command === "unrecognized") {
        expect(await status).toBe("unrecognized");
        await expect
          .poll(() => popupWindows)
          .toEqual([
            tab.windowId,
          ]);
        if (selection) {
          const feedback = selection.locator("#action-feedback");
          await expect(feedback).toContainText(
            "Paw couldn't recognize this login form.",
          );
          await expect(feedback.getByRole("link")).toBeVisible();
          await expect(selection.getByRole("searchbox")).toBeFocused();
          await capturePopup(selection, "shortcut-failure");
          await selection.reload();
          await expect(selection.locator(".login-fill").first()).toBeVisible();
          await expect(feedback).toBeEmpty();
        }
        expect(port.sent).toHaveLength(1);
        return;
      }
      if (command === "get") {
        expect(await status).toBe("unsafe");
        expect(port.sent).toHaveLength(1);
        await expect(inputs.nth(1)).toHaveValue("");
        return;
      }
      await expect
        .poll(() => port.sent[1]?.action)
        .toBe(field === undefined && shortcut ? "login.search" : "login.get");
      if (command === "replace") {
        await inputs
          .first()
          .evaluate((input) => input.replaceWith(input.cloneNode()));
      }
      if (command === "populated-before-retrieval")
        await page.locator("#email").evaluate((input: HTMLInputElement) => {
          input.value = "changed@example.org";
        });
      if (command === "return") {
        await inputs.first().focus();
        await inputs.nth(1).focus();
        expect(await status).toBe("cancelled");
      }
      if (field === undefined && shortcut)
        port.receive({
          result: {
            vaults: [
              {
                id: "v",
                name: "Test",
                icon: "vault",
                color: "none",
                locked: false,
              },
            ],
            logins: [
              {
                vault_id: "v",
                item_id: "i",
                title: "Test",
                matches_origin: true,
                urls: [
                  url,
                ],
                has_totp: true,
              },
            ],
            truncated: ambiguous,
            theme: "system",
          },
        });
      if (command === "populated-before-retrieval") {
        expect(await status).toBe("denied");
        expect(port.sent).toHaveLength(2);
        await expect(page.locator("#password")).toHaveValue("");
        expect(await page.evaluate(() => window.fillEvents)).toEqual([]);
        return;
      }
      if (fills || command === "return") {
        await expect
          .poll(
            () => port.sent[field === undefined && shortcut ? 2 : 1]?.params,
          )
          .toEqual({
            mode: "fill",
            item_id: "i",
            vault_id: "v",
            url: origin,
            fields,
          });
        port.receive({
          result: Object.fromEntries(
            Object.entries(values).filter(([key]) => fields.includes(key)),
          ),
        });
      }
      expect(await status).toBe(
        fills ? "filled" : ambiguous ? "denied" : "cancelled",
      );
      if (populated) {
        await expect(page.locator("#email")).toHaveValue(values.username);
        await expect(page.locator("#unrelated")).toBeFocused();
        await expect(page.locator("#unrelated")).toHaveValue("");
        await expect(page.locator("#password")).toHaveValue(values.password);
        expect(await page.evaluate(() => window.fillEvents)).toEqual([
          "input:password",
          "change:password",
        ]);
        expect(await page.evaluate(() => window.submissions)).toBe(0);
        expect(port.sent).toHaveLength(shortcut ? 3 : 2);
        if (selection)
          await expect
            .poll(() => selection.evaluate(() => window.popupState.didClose))
            .toBe(true);
        return;
      }
      expect(popupWindows).toEqual(
        command === "select"
          ? [
              tab.windowId,
            ]
          : [],
      );
      for (const [index, [key, value]] of Object.entries(values).entries()) {
        await expect(inputs.nth(index)).toHaveValue(
          fills && fields.includes(key) ? value : "",
        );
      }
      expect(await page.evaluate(() => window.submissions)).toBe(0);
      expect(port.sent).toHaveLength(field === undefined && fills ? 3 : 2);
      if (selection) {
        await expect(
          selection.getByRole("heading", {
            name: "For this website",
          }),
        ).toBeVisible();
        await expect(selection.locator("#search-status")).toHaveText(
          "Multiple logins found. Choose one.",
        );
        await expect(
          selection.getByRole("button", {
            name: "Fill Match",
            exact: true,
          }),
        ).toBeFocused();
        expect(port.sent).toHaveLength(2);
        await selection
          .getByRole("button", {
            name: "Fill With code",
            exact: true,
          })
          .click();
        await expect
          .poll(() => port.sent[2])
          .toEqual({
            action: "login.get",
            params: {
              mode: "fill",
              item_id: "code",
              vault_id: "v",
              url: origin,
              fields,
            },
          });
        port.receive({
          result: values,
        });
        await expect
          .poll(() => selection.evaluate(() => window.popupState.didClose))
          .toBe(true);
        await expect(inputs.nth(1)).toHaveValue(values.password);
        expect(await page.evaluate(() => window.submissions)).toBe(0);
      }
    });
  }

  test(`${build} production script fills only its original automatic or focused plan`, async ({
    page,
  }) => {
    const source = await productionScript(build);
    await page.route(url, (route) =>
      route.fulfill({
        contentType: "text/html",
        body: "<!doctype html><body>",
      }),
    );
    await page.goto(url);
    /**
     * run records requests, events and values for one fill. Complete fixtures
     * control their own form associations. Manual fills use actual DOM focus.
     */
    async function run(html: string, opts: FillOptions = {}) {
      await page.evaluate(
        async ({ html, opts, values }) => {
          document.body.innerHTML = opts.fullPage
            ? html
            : `<form id="login" method="post">${html}</form>`;
          const form = document.querySelector("form");
          // inputs retains the original nodes so replacements cannot hide a write.
          const inputs = [
            ...document.querySelectorAll("input"),
          ];
          const last = inputs.at(-1);
          if (!last || (!form && !opts.fullPage)) {
            throw new Error("Missing required controls in the fill fixture");
          }
          if (opts.focus)
            document.querySelector<HTMLElement>(opts.focus)?.focus();
          /**
           * mutateTarget simulates page changes while credentials are pending
           * or during a synchronous input event. Unrelated changes must be safe.
           */
          const mutateTarget = () => {
            if (opts.unrelated)
              document.body.append(document.createElement("input"));
            if (opts.replaceSubmit) {
              // submit is replaced with an identical clone to test node identity.
              const submit = document.querySelector(
                "button,input[type=submit],input[type=image]",
              );
              if (!submit) throw new Error("The fixture has no submit control");
              submit.replaceWith(submit.cloneNode());
            }
            if (opts.outside === "password") last.type = "password";
            if (opts.outside === "hint") last.autocomplete = "one-time-code";
            if (opts.offscreen) last.style.transform = "translateX(110vw)";
            const username = inputs[0];
            if (!username) return;
            switch (opts.usernameMutation) {
              case "value":
                username.value = "changed@example.org";
                break;
              case "replace":
                username.replaceWith(username.cloneNode());
                break;
              case "remove":
                username.remove();
                break;
              case "owner":
                username.setAttribute("form", "other");
                break;
              case "constraint":
                username.maxLength = 100;
                break;
              case "hidden":
                username.hidden = true;
                break;
              case "disabled":
                username.disabled = true;
                break;
            }
          };
          const events: string[] = [];
          // eventTargets records original input indices so a write to the wrong field cannot pass.
          const eventTargets: number[] = [];
          let fields: unknown = [];
          let requests = 0;
          // onsubmit records unexpected submissions without navigating away.
          document.onsubmit = (e) => {
            e.preventDefault();
            events.push("submit");
          };
          // oninput applies synchronous changes before the next field can be filled.
          document.oninput = (event) => {
            events.push("input");
            eventTargets.push(
              event.target instanceof HTMLInputElement
                ? inputs.indexOf(event.target)
                : -1,
            );
            if (opts.rejectValue && inputs[0]) inputs[0].value = "";
            if (opts.react) last.replaceWith(last.cloneNode());
            if (opts.onInput) mutateTarget();
            if (opts.unsafeOn === "input") form?.setAttribute("method", "get");
          };
          // onchange records whether the fill reached the second event for a field.
          document.onchange = (event) => {
            events.push("change");
            eventTargets.push(
              event.target instanceof HTMLInputElement
                ? inputs.indexOf(event.target)
                : -1,
            );
            if (opts.unsafeOn === "change")
              document
                .querySelector("button")
                ?.setAttribute("formmethod", "get");
          };
          const listeners = new Set<StartListener>();
          const id = crypto.randomUUID();
          Object.assign(window, {
            browser: {
              runtime: {
                id: "paw",
                onMessage: {
                  // addListener captures the production listener for simulated delivery.
                  addListener(listener: StartListener) {
                    listeners.add(listener);
                  },
                  // removeListener ends delivery when the script consumes a start.
                  removeListener(listener: StartListener) {
                    listeners.delete(listener);
                  },
                },
                /**
                 * sendMessage rejects requests with an unexpected operation or shape.
                 * It can change the page before returning synthetic credentials.
                 */
                sendMessage: async (message: Record<string, unknown>) => {
                  requests++;
                  if (
                    message.type !== "fill.credentials" ||
                    message.id !== id ||
                    Object.keys(message).length !== 3
                  )
                    throw Error();
                  fields = message.fields;
                  if (!opts.onInput) mutateTarget();
                  if (opts.unsafeOn === "credentials")
                    form?.setAttribute("method", "GeT");
                  if (opts.changeFocus) {
                    document.querySelector<HTMLElement>("#other")?.focus();
                    if (opts.changeFocus === "return") last.focus();
                  }
                  if (opts.changeConstraint) last.maxLength = 100;
                  switch (opts.mutation) {
                    case "duplicate":
                      (form ?? document.body).append(last.cloneNode());
                      break;
                    case "replace":
                      last.replaceWith(last.cloneNode());
                      break;
                    case "expire":
                      // checkVisibility simulates expiration during the last layout check.
                      last.checkVisibility = () => {
                        Date.now = () => expires;
                        return true;
                      };
                      break;
                    case "remove":
                      last.remove();
                      break;
                    case "purpose":
                      last.autocomplete = "new-password";
                      break;
                    case "reveal":
                      last.hidden = false;
                      last.style.visibility = "";
                      break;
                    case "action":
                      if (form) form.action = "/other";
                      break;
                    case "owner":
                      last.setAttribute("form", "other");
                      break;
                    case "populated":
                      last.value = "user";
                      break;
                    case "spa":
                      history.pushState(null, "", "/elsewhere");
                      history.replaceState(null, "", "/login");
                      break;
                    case "restore":
                      for (const event of [
                        "pagehide",
                        "pageshow",
                      ])
                        window.dispatchEvent(
                          new PageTransitionEvent(event, {
                            persisted: true,
                          }),
                        );
                      break;
                  }
                  return (
                    opts.partial ??
                    (opts.field
                      ? {
                          [opts.field]: values[opts.field],
                        }
                      : values)
                  );
                },
              },
            },
          });
          const now = Date.now;
          let expires = 0;
          // finish simulates the background sending arguments after injection.
          window.finish = async (instanceId) => {
            expires = now() + 5000;
            const status = await new Promise<DocumentOutcome | boolean>(
              (resolve) => {
                for (const listener of listeners)
                  listener(
                    {
                      type: "fill.start",
                      instanceId,
                      id,
                      url: location.href,
                      origin: location.origin,
                      expires,
                      ...(opts.field
                        ? {
                            field: opts.field,
                          }
                        : {}),
                    },
                    {
                      id: "paw",
                    },
                    resolve,
                  );
              },
            );
            if (listeners.size) throw Error("Listener leaked");
            Date.now = now;
            return {
              status,
              requests,
              fields,
              events,
              eventTargets,
              original: inputs.map((i) => i.value),
              current: [
                ...document.querySelectorAll("input"),
              ].map((i) => i.value),
            };
          };
        },
        {
          html,
          opts,
          values,
        },
      );
      const instanceId = await page.evaluate(source);
      if (typeof instanceId !== "string") throw Error("Missing instance ID");
      return page.evaluate((id: string) => window.finish(id), instanceId);
    }
    // emailStep uses an explicit email hint on a default GET form.
    const emailStep =
      '<form><input type="text" name="email" autocomplete="email"></form>';
    for (const html of [
      emailStep,
      '<input type="email" autocomplete="email">',
      '<form><input id="phone-or-email" type="text" autocomplete="tel-national"></form>',
      '<input type="tel" autocomplete="tel">',
    ]) {
      const result = await run(html, {
        fullPage: true,
      });
      expect(result.status, html).toBe("filled");
      expect(result.requests).toBe(1);
      expect(result.fields).toEqual([
        "username",
      ]);
      expect(result.current).toEqual([
        values.username,
      ]);
      expect(result.events).toEqual([
        "input",
        "change",
      ]);
    }

    for (const mutation of [
      "replace",
      "purpose",
      "owner",
      "duplicate",
    ] as const) {
      const result = await run(emailStep, {
        fullPage: true,
        mutation,
      });
      expect(result.status, mutation).toBe("unsafe");
      expect(result.requests).toBe(1);
      expect(result.events).toEqual([]);
      expect(result.original).toEqual([
        "",
      ]);
      expect(result.current.every((value) => !value)).toBe(true);
    }

    // formlessUsername reproduces the first step of a JavaScript-managed login.
    const formlessUsername = await run(
      '<input type="email" autocomplete="username"><input autocomplete="off" aria-hidden="true" tabindex="-1" style="position:fixed;left:110vw">',
      {
        fullPage: true,
      },
    );
    expect(formlessUsername.status).toBe("filled");
    expect(formlessUsername.requests).toBe(1);
    expect(formlessUsername.fields).toEqual([
      "username",
    ]);
    expect(formlessUsername.current).toEqual([
      values.username,
      "",
    ]);
    expect(formlessUsername.events).toEqual([
      "input",
      "change",
    ]);

    // emailFirst keeps the password for a later step in the same form.
    const emailFirst = await run(
      '<input type=email autocomplete="email webauthn"><div aria-hidden=true style=display:none><input type=password autocomplete=current-password></div>',
    );
    expect(emailFirst.status).toBe("filled");
    expect(emailFirst.requests).toBe(1);
    expect(emailFirst.fields).toEqual([
      "username",
    ]);
    expect(emailFirst.current).toEqual([
      values.username,
      "",
    ]);
    expect(emailFirst.events).toEqual([
      "input",
      "change",
    ]);
    expect(emailFirst.eventTargets).toEqual([
      0,
      0,
    ]);

    // visibilityStep keeps the password box in the layout until the next step.
    const visibilityStep =
      "<input type=email autocomplete=username><input type=password autocomplete=current-password style=visibility:hidden>";
    // The fixture wraps these controls in a POST form without concealment attributes.
    for (const html of [
      visibilityStep,
      "<input type=email autocomplete=username><div style=visibility:hidden><input type=password></div>",
      '<input type=email autocomplete=username><div style="visibility:hidden;opacity:0"><input type=password autocomplete=current-password></div>',
      '<input type=text autocomplete=webauthn><input type=password style="display:none">',
      "<input autocomplete=username><input type=password style=display:none>",
      "<input autocomplete=username><input type=password style=display:none autocomplete=current-password>",
    ]) {
      const result = await run(html);
      expect(result.status, html).toBe("filled");
      expect(result.requests).toBe(1);
      expect(result.fields).toEqual([
        "username",
      ]);
      expect(result.current).toEqual([
        values.username,
        "",
      ]);
      expect(result.eventTargets).toEqual([
        0,
        0,
      ]);
    }

    // revealed must invalidate the original plan before either field is written.
    const revealed = await run(visibilityStep, {
      mutation: "reveal",
    });
    expect(revealed.fields).toEqual([
      "username",
    ]);
    expect(revealed.status).toBe("unsafe");
    expect(revealed.events).toEqual([]);
    expect(revealed.current).toEqual([
      "",
      "",
    ]);

    // auxiliaryLogin includes unrelated controls and a concealed password.
    const auxiliaryLogin =
      '<input type=text autocomplete="username webauthn"><input type=hidden value=metadata><input value=other><input type=password hidden>';
    for (const fullPage of [
      true,
      false,
    ]) {
      const result = await run(auxiliaryLogin, {
        fullPage,
      });
      expect(result.status).toBe("filled");
      expect(result.requests).toBe(1);
      expect(result.fields).toEqual([
        "username",
      ]);
      expect(result.current).toEqual([
        values.username,
        "metadata",
        "other",
        "",
      ]);
      expect(result.events).toEqual([
        "input",
        "change",
      ]);
    }

    for (const mutation of [
      "reveal",
      "purpose",
    ] as const) {
      const result = await run(auxiliaryLogin, {
        fullPage: true,
        mutation,
      });
      expect(result.fields).toEqual([
        "username",
      ]);
      expect(result.status).toBe("unsafe");
      expect(result.events).toEqual([]);
      expect(result.current).toEqual([
        "",
        "metadata",
        "other",
        "",
      ]);
    }
    for (const attr of [
      "inert style=visibility:hidden",
      "aria-hidden=true style=opacity:0",
    ]) {
      const result = await run(
        `<input autocomplete=username><div ${attr}><input type=password></div>`,
      );
      expect(result.status).toBe("filled");
      expect(result.fields).toEqual([
        "username",
      ]);
    }
    const alone = await run("<input type=password hidden>");
    expect(alone.status).toBe("unrecognized");
    expect(alone.requests).toBe(0);

    // passwordStep uses the existing POST form and positional username detection.
    const passwordStep = `<input type=email disabled value="${values.username}"><input type=password autocomplete=off>`;
    for (const attribute of [
      "disabled style=display:none",
      "disabled style=opacity:0",
      "disabled style=position:fixed;left:110vw",
      "aria-hidden=true",
      "disabled",
      "readonly",
    ]) {
      for (const fullPage of [
        false,
        true,
      ]) {
        const html = passwordStep.replace(
          "disabled",
          fullPage ? `autocomplete=username ${attribute}` : attribute,
        );
        const retained = await run(html, {
          fullPage,
        });
        expect(retained.status).toBe("filled");
        expect(retained.requests).toBe(1);
        expect(retained.fields).toEqual([
          "username",
          "password",
        ]);
        expect(retained.current).toEqual([
          values.username,
          values.password,
        ]);
        expect(retained.events).toEqual([
          "input",
          "change",
        ]);
        expect(retained.eventTargets).toEqual([
          1,
          1,
        ]);
      }
    }

    for (const usernameMutation of [
      "value",
      "replace",
      "owner",
    ] as const) {
      const changed = await run(passwordStep, {
        usernameMutation,
      });
      expect(changed.requests).toBe(1);
      expect(changed.status).toBe("unsafe");
      expect(changed.events).toEqual([]);
    }

    // concealed is still recognized by its explicit username hint.
    const concealed = await run(
      `<input autocomplete=username disabled hidden value="${values.username}"><input type=password>`,
    );
    expect(concealed.status).toBe("filled");
    expect(concealed.current).toEqual([
      values.username,
      values.password,
    ]);
    expect(concealed.eventTargets).toEqual([
      1,
      1,
    ]);

    // populatedWithOTP has two writable credentials after the existing username.
    const populatedWithOTP = `${populatedLogin}<input autocomplete="one-time-code">`;
    const matching = await run(populatedWithOTP);
    expect(matching.status).toBe("filled");
    expect(matching.requests).toBe(1);
    expect(matching.fields).toEqual(Object.keys(values));
    expect(matching.current).toEqual([
      values.username,
      "",
      values.password,
      values.totp,
    ]);
    expect(matching.events).toEqual([
      "input",
      "change",
      "input",
      "change",
    ]);

    for (const username of [
      undefined,
      "",
      values.username.toUpperCase(),
      ` ${values.username}`,
    ]) {
      const result = await run(populatedWithOTP, {
        partial: {
          password: values.password,
          totp: values.totp,
          ...(username === undefined
            ? {}
            : {
                username,
              }),
        },
      });
      expect(result.status).toBe(username === undefined ? "failed" : "unsafe");
      expect(result.requests).toBe(1);
      expect(result.original).toEqual([
        values.username,
        "",
        "",
        "",
      ]);
      expect(result.events).toEqual([]);
    }

    for (const usernameMutation of [
      "disabled",
      "hidden",
    ] as const) {
      // blocked starts with an empty username that must remain writable.
      const blocked = await run(login, {
        usernameMutation,
      });
      expect(blocked.status).toBe("unsafe");
      expect(blocked.requests).toBe(1);
      expect(blocked.events).toEqual([]);

      // retained checks the same change on a username used only for comparison.
      const retained = await run(populatedWithOTP, {
        usernameMutation,
      });
      expect(retained.status).toBe("filled");
      expect(retained.eventTargets).toEqual([
        2,
        2,
        3,
        3,
      ]);
    }

    for (const usernameMutation of [
      "value",
      "replace",
      "remove",
      "owner",
      "constraint",
    ] as const) {
      const result = await run(
        `<form id="other" method="post"></form><form method="post">${populatedWithOTP}</form>`,
        {
          fullPage: true,
          usernameMutation,
        },
      );
      expect(result.status, usernameMutation).toBe("unsafe");
      expect(result.requests).toBe(1);
      expect(result.original.slice(1)).toEqual([
        "",
        "",
        "",
      ]);
      expect(result.events).toEqual([]);
    }

    const duringWrite = await run(populatedWithOTP, {
      onInput: true,
      usernameMutation: "value",
    });
    expect(duringWrite.status).toBe("partial");
    expect(duringWrite.current).toEqual([
      "changed@example.org",
      "",
      values.password,
      "",
    ]);
    expect(duringWrite.events).toEqual([
      "input",
    ]);

    for (const html of [
      `<input type="email" autocomplete="username" value="${values.username}">`,
      populatedWithOTP.replace(
        'id="password"',
        'id="password" value="existing"',
      ),
      populatedWithOTP.replace(
        'autocomplete="one-time-code"',
        'autocomplete="one-time-code" value="123456"',
      ),
    ]) {
      const result = await run(html);
      expect(result.status).toBe("unsafe");
      expect(result.requests).toBe(0);
      expect(result.events).toEqual([]);
    }

    const focusedPopulatedUsername = await run(populatedLogin, {
      fullPage: true,
      field: "username",
      focus: "#email",
    });
    expect(focusedPopulatedUsername.status).toBe("unsafe");
    expect(focusedPopulatedUsername.requests).toBe(0);
    expect(focusedPopulatedUsername.current).toEqual([
      values.username,
      "",
      "",
    ]);
    expect(focusedPopulatedUsername.events).toEqual([]);

    for (const [html, fields] of [
      [
        "<input type=email><input type=password><input>",
        [
          "password",
        ],
      ],
      [
        "<input autocomplete=one-time-code>",
        [
          "totp",
        ],
      ],
      [
        "<input autocomplete=username><input type=password>",
        [
          "username",
          "password",
        ],
      ],
      [
        "<input autocomplete=username><input type=password><input autocomplete=one-time-code>",
        [
          "username",
          "password",
          "totp",
        ],
      ],
    ] satisfies [
      string,
      CredentialField[],
    ][]) {
      const result = await run(html, {
        fullPage: true,
      });
      expect(result.status, html).toBe("filled");
      expect(result.requests).toBe(1);
      expect(result.fields).toEqual(fields);
      expect(result.current).toEqual(
        fields.length === 1 && fields[0] === "password"
          ? [
              "",
              values.password,
              "",
            ]
          : fields.map((field) => values[field]),
      );
      expect(result.events).toEqual(
        fields.flatMap(() => [
          "input",
          "change",
        ]),
      );
    }

    for (const html of [
      "<input type=email><input>",
      "<input autocomplete=username><input autocomplete=username>",
      "<input type=password autocomplete=new-password>",
      "<input type=tel autocomplete=username>",
      '<input autocomplete="section-a username"><input autocomplete="section-b one-time-code">',
      "<input autocomplete=username><form><input type=password></form>",
      "<form><input autocomplete=username></form><input type=password>",
      ...[
        "hidden",
        "style=position:fixed;left:110vw",
        "disabled",
        "readonly",
        "value=user",
      ].map((attribute) => `<input autocomplete=username ${attribute}>`),
    ]) {
      const result = await run(html, {
        fullPage: true,
      });
      expect(
        [
          "unrecognized",
          "unsafe",
        ],
        html,
      ).toContain(result.status);
      expect(result.requests).toBe(0);
      expect(result.events).toEqual([]);
    }

    for (const mutation of [
      "duplicate",
      "replace",
      "remove",
      "owner",
    ] as const) {
      const result = await run(
        '<form id="other" method="post"></form><input autocomplete=username>',
        {
          fullPage: true,
          mutation,
        },
      );
      expect(result.status, mutation).toBe("unsafe");
      expect(result.requests).toBe(1);
      expect(result.original).toEqual([
        "",
      ]);
      expect(result.events).toEqual([]);
    }

    for (const [action, override, safe] of [
      [
        "/session",
        "/continue",
        true,
      ],
      [
        "https://sub.accounts.example/session",
        "/continue",
        true,
      ],
      [
        "https://auth.example.net/session",
        "/continue",
        true,
      ],
      [
        "/session",
        "https://auth.example.net/continue",
        true,
      ],
      [
        "http://accounts.example/session",
        "/continue",
        false,
      ],
      [
        "ftp://accounts.example/session",
        "/continue",
        false,
      ],
      [
        "/session",
        "http://auth.example.net/continue",
        false,
      ],
      [
        "/session",
        "javascript:void(0)",
        false,
      ],
    ] as const) {
      const html = `<form id="session" method="post" action="${action}"><input id="chosen" type="password"></form><button form="session" formaction="${override}">Continue</button>`;
      for (const options of [
        {},
        {
          field: "password",
          focus: "#chosen",
        },
      ] satisfies FillOptions[]) {
        const result = await run(html, {
          fullPage: true,
          ...options,
        });
        expect(result.status, html).toBe(safe ? "filled" : "unsafe");
        expect(result.requests).toBe(safe ? 1 : 0);
        expect(result.fields).toEqual(
          safe
            ? [
                "password",
              ]
            : [],
        );
        expect(result.current).toEqual([
          safe ? values.password : "",
        ]);
        expect(result.events).toEqual(
          safe
            ? [
                "input",
                "change",
              ]
            : [],
        );

        if (safe) {
          const changed = await run(html, {
            fullPage: true,
            ...options,
            mutation: "action",
          });
          expect(changed.status, html).toBe("unsafe");
          expect(changed.requests).toBe(1);
          expect(changed.current).toEqual([
            "",
          ]);
          expect(changed.events).toEqual([]);
        }
      }
    }

    // fixture reproduces a login with hidden metadata and unrelated hidden text.
    const fixture = readFileSync(
      new URL("./login.html", import.meta.url),
      "utf8",
    );
    const result = await run(fixture, {
      fullPage: true,
      unrelated: true,
    });
    expect(result.status).toBe("filled");
    expect(result.fields).toStrictEqual([
      "username",
      "password",
    ]);
    expect(result.original).toStrictEqual([
      "token",
      "/",
      values.username,
      values.password,
      "",
      "Sign in",
    ]);
    expect(result.events).toStrictEqual([
      "input",
      "change",
      "input",
      "change",
    ]);
    // replaced tests whether replacing the unique submitter invalidates the plan.
    const replaced = await run(fixture, {
      fullPage: true,
      replaceSubmit: true,
    });
    expect(replaced.requests).toBe(1);
    expect(replaced.status).toBe("unsafe");
    expect(replaced.events).toStrictEqual([]);
    for (const submit of [
      '<button form="login">Continue</button>',
      '<input type="image" form="login">',
    ]) {
      const html = `${login}</form>${submit}`;
      expect((await run(html)).status).toBe("filled");
      const result = await run(html, {
        replaceSubmit: true,
      });
      expect(result.status).toBe("unsafe");
    }
    for (const html of [
      "<input hidden><input type=password>",
      "<input type=password><input hidden>",
    ]) {
      const result = await run(html);
      expect(result.status, html).toBe("filled");
      expect(result.fields).toStrictEqual([
        "password",
      ]);
      expect(result.original).toStrictEqual(
        html.startsWith("<input hidden>")
          ? [
              "",
              values.password,
            ]
          : [
              values.password,
              "",
            ],
      );
    }
    for (const html of [
      `${login}<button></button><input type=submit>`,
      `${login}<button formaction="/first"></button></form><input type=image form=login formaction="/second">`,
    ]) {
      const result = await run(html, {
        replaceSubmit: true,
      });
      expect(result.status, html).toBe("filled");
      expect(result.fields).toStrictEqual([
        "username",
        "password",
      ]);
      expect(result.events).toStrictEqual([
        "input",
        "change",
        "input",
        "change",
      ]);
    }
    for (const [html, fields] of [
      [
        "<input type=password autocomplete=one-time-code>",
        [
          "totp",
        ],
      ],
      [
        login,
        [
          "username",
          "password",
        ],
      ],
      [
        '<input autocomplete="section-a USERNAME webauthn">',
        [
          "username",
        ],
      ],
      [
        "<input type=password>",
        [
          "password",
        ],
      ],
      [
        '<input type=password style="position:fixed;left:-5px">',
        [
          "password",
        ],
      ],
      [
        "<input type=tel autocomplete=one-time-code>",
        [
          "totp",
        ],
      ],
      [
        "<input autocomplete=username><input type=password autocomplete=current-password><input autocomplete=one-time-code>",
        [
          "username",
          "password",
          "totp",
        ],
      ],
      [
        "<input type=text autocomplete=true><input type=password autocomplete=off>",
        [
          "username",
          "password",
        ],
      ],
      [
        "<input type=email></form><input type=password form=login>",
        [
          "username",
          "password",
        ],
      ],
    ] satisfies [
      string,
      CredentialField[],
    ][]) {
      const result = await run(html);
      expect(result.status, html).toBe("filled");
      expect(result.requests).toBe(1);
      expect(result.fields).toStrictEqual(fields);
      expect(result.original).toStrictEqual(
        fields.map((field) => values[field]),
      );
      expect(result.events).toStrictEqual(
        fields.flatMap(() => [
          "input",
          "change",
        ]),
      );
    }
    for (const html of [
      "<input>",
      "<input type=email>",
      "<input name=email>",
      "<input type=text autocomplete=true>",
      "<input autocomplete=true><input><input type=password>",
      "<input type=tel autocomplete=email>",
      "<input type=tel autocomplete=webauthn>",
      '<input autocomplete="section-login webauthn">',
      '<input autocomplete="webauthn webauthn">',
      "<input autocomplete=webauthn><input type=password>",
      "<input autocomplete=webauthn style=opacity:0>",
      "<input type=email autocomplete=tel>",
      "<input type=number autocomplete=tel-national>",
      "<input type=tel autocomplete=tel-local>",
      '<input autocomplete="tel-national extra">',
      "<input autocomplete=tel><input type=tel autocomplete=tel-national>",
      "<input autocomplete=email><input autocomplete=tel-national>",
      "<input autocomplete=tel><input autocomplete=email hidden>",
      "<input autocomplete=tel-national hidden>",
      "<input type=tel autocomplete=tel disabled>",
      "<input autocomplete=tel-national readonly>",
      "<input autocomplete=tel style=opacity:0>",
      "<input autocomplete=tel-national value=existing>",
      '<input autocomplete="email extra">',
      "<input autocomplete=email><input type=email autocomplete=email>",
      "<input autocomplete=email><input autocomplete=email hidden>",
      "<input autocomplete=email><input autocomplete=username disabled>",
      "<input autocomplete=email><input autocomplete=username><input autocomplete=username>",
      '<input autocomplete=email><input autocomplete="username extra">',
      '<input autocomplete=email><button formaction="http://other.example/">Submit</button>',
      "<input autocomplete=email hidden>",
      "<input autocomplete=email disabled>",
      "<input autocomplete=email readonly>",
      "<input autocomplete=email style=opacity:0>",
      "<input autocomplete=email value=existing>",
      "<input type=hidden autocomplete=username><input type=password>",
      '<input autocomplete="section-a username"><input type=password autocomplete="section-b current-password">',
      "<input type=password><input>",
      "<input autocomplete=one-time-code><input autocomplete=one-time-code>",
      "<input type=password autocomplete=new-password>",
      "<input type=password><input type=password autocomplete=new-password>",
      '<input autocomplete="username current-password"><input type=password>',
      "<input type=password><input type=password>",
      ...[
        "disabled",
        "readonly",
        "style=position:fixed;left:110vw",
        "style=opacity:0",
        "style=opacity:0 autocomplete=current-password",
        "aria-hidden=true",
        "inert",
        "hidden style=display:block",
        "aria-hidden=true autocomplete=current-password",
        "style=display:none autocomplete=new-password",
        "style=visibility:hidden autocomplete=new-password",
        "style=display:none autocomplete=one-time-code",
        "style=display:none autocomplete=webauthn",
        'style=display:none autocomplete="current-password extra"',
        "hidden autocomplete=one-time-code",
        "hidden autocomplete=new-password",
        'hidden autocomplete="username current-password"',
      ].map(
        (attr) => `<input autocomplete=username><input type=password ${attr}>`,
      ),
      `${login}<button></button></form><input type=image form=login formaction="http://other.example/">`,
      `${login}<button formaction="http://other.example/"></button><input type=submit>`,
      '<input autocomplete="  section-a  username "><input type=password autocomplete="  section-b   current-password ">',
      `${login}</form><input type=image form=login formaction="http://other.example/">`,
      `<input>${login}`,
      `${login}</form><form method="post">${login}`,
      `${login}<button formaction="http://other.example/">Submit</button>`,
      `</form><form method="post" action="http://accounts.example/">${login}`,
      ...[
        "hidden autocomplete=username",
        "disabled",
        "readonly",
        "style=opacity:0",
        "style=display:none",
        "style=position:fixed;left:100vw",
        "style=position:fixed;right:100vw",
        "style=position:fixed;top:100vh",
        "style=position:fixed;bottom:100vh",
      ].map((attr) => `<input ${attr}><input type=password>`),
    ]) {
      const result = await run(html);
      expect(
        [
          "unrecognized",
          "unsafe",
        ],
        html,
      ).toContain(result.status);
      expect(result.requests, html).toBe(0);
      expect(result.events).toStrictEqual([]);
    }
    const differentFallback = await run(
      "<input value=user><input type=password>",
    );
    expect(differentFallback.status).toBe("unsafe");
    expect(differentFallback.requests).toBe(1);
    expect(differentFallback.original).toEqual([
      "user",
      "",
    ]);
    expect(differentFallback.events).toEqual([]);
    for (const html of [
      `${login}<button formmethod=post>Continue</button><button formmethod=GeT>Search</button>`,
      `${login}</form><input type=image form=login formmethod=get>`,
    ]) {
      const result = await run(html);
      expect(result.status, html).toBe("unsafe");
      expect(result.requests).toBe(0);
      expect(result.events).toEqual([]);
      expect(result.original.slice(0, 2)).toEqual([
        "",
        "",
      ]);
    }

    for (const html of [
      `${login}<input type=submit formmethod="">`,
      `${login}<button formmethod=put>Continue</button>`,
      `${login}<button formmethod=" get ">Continue</button>`,
    ]) {
      const result = await run(html);
      expect(result.status, html).toBe("filled");
      expect(result.fields).toEqual([
        "username",
        "password",
      ]);
    }

    // explicitGet applies to the form even when its button declares POST.
    const explicitGet = await run(
      `<form method=GET>${login}<button formmethod=post>Continue</button></form>`,
      {
        fullPage: true,
      },
    );
    expect(explicitGet.status).toBe("unsafe");
    expect(explicitGet.requests).toBe(0);

    const usernameOnly = await run(
      "<form method=get><input autocomplete=username><button formmethod=get>Continue</button></form>",
      {
        fullPage: true,
      },
    );
    expect(usernameOnly.status).toBe("filled");
    expect(usernameOnly.fields).toEqual([
      "username",
    ]);

    // implicitMethod models a password step managed by the page without a declared method.
    const implicitMethod = await run(
      `<form><input type=email disabled style=display:none value="${values.username}"><input type=password></form>`,
      {
        fullPage: true,
      },
    );
    expect(implicitMethod.status).toBe("filled");
    expect(implicitMethod.requests).toBe(1);
    expect(implicitMethod.fields).toEqual([
      "username",
      "password",
    ]);
    expect(implicitMethod.current).toEqual([
      values.username,
      values.password,
    ]);
    expect(implicitMethod.events).toEqual([
      "input",
      "change",
    ]);
    expect(implicitMethod.eventTargets).toEqual([
      1,
      1,
    ]);

    const dialog = await run(
      `<dialog open><form method=DiAlOg>${login}<button>Continue</button></form></dialog>`,
      {
        fullPage: true,
      },
    );
    expect(dialog.status).toBe("filled");
    expect(dialog.current).toEqual([
      values.username,
      values.password,
    ]);

    const namedControls = await run(
      `<form method=PoSt>${login}<input type=hidden name=method><input type=hidden name=getAttribute><input type=hidden name=ownerDocument><button type=button formmethod=get>Other</button><button formmethod=DiAlOg>Continue</button></form><form><button formmethod=get>Unrelated</button></form>`,
      {
        fullPage: true,
      },
    );
    expect(namedControls.status).toBe("filled");
    expect(namedControls.current.slice(0, 2)).toEqual([
      values.username,
      values.password,
    ]);

    for (const unsafeOn of [
      "credentials",
      "input",
      "change",
    ] as const) {
      const result = await run(`${login}<button>Continue</button>`, {
        unsafeOn,
      });
      expect(result.status, unsafeOn).toBe(
        unsafeOn === "credentials" ? "unsafe" : "partial",
      );
      expect(result.requests).toBe(1);
      expect(result.events).toEqual(
        unsafeOn === "credentials"
          ? []
          : unsafeOn === "input"
            ? [
                "input",
              ]
            : [
                "input",
                "change",
              ],
      );
      expect(result.current).toEqual([
        unsafeOn === "credentials" ? "" : values.username,
        "",
      ]);
    }

    for (const mutation of [
      "expire",
      "duplicate",
      "replace",
      "remove",
      "owner",
      "purpose",
      "action",
      "spa",
      "restore",
      "populated",
    ] as const) {
      const result = await run(login, {
        mutation,
      });
      expect(result.requests).toBe(1);
      expect(
        [
          "unsafe",
          "cancelled",
        ],
        mutation,
      ).toContain(result.status);
      expect(result.events).toStrictEqual([]);
      expect(result.original).toStrictEqual([
        "",
        mutation === "populated" ? "user" : "",
      ]);
      expect(result.current.every((value) => !value || value === "user")).toBe(
        true,
      );
    }
    for (const partial of [
      false,
      {},
      {
        username: "test",
      },
      {
        password: "test",
      },
      {
        username: "test",
        password: "",
      },
    ] satisfies FillOptions["partial"][]) {
      const result = await run(login, {
        partial,
      });
      expect([
        "denied",
        "failed",
        "unsafe",
      ]).toContain(result.status);
      expect(result.original).toStrictEqual([
        "",
        "",
      ]);
      expect(result.events).toStrictEqual([]);
    }
    for (const onInput of [
      false,
      true,
    ]) {
      for (const outside of [
        "password",
        "hint",
        undefined,
      ] as const) {
        const html = outside ? `${login}</form><form><input>` : login;
        const result = await run(html, {
          outside,
          offscreen: !outside,
          onInput,
        });
        expect(result.requests).toBe(1);
        expect(
          result.status,
          `${outside ?? "offscreen"} onInput=${onInput}`,
        ).toBe(onInput ? "partial" : "unsafe");
        expect(result.events).toStrictEqual(
          onInput
            ? [
                "input",
              ]
            : [],
        );
        const expected = outside
          ? [
              "",
              "",
              "",
            ]
          : [
              "",
              "",
            ];
        if (onInput) expected[0] = values.username;
        expect(result.original).toStrictEqual(expected);
        expect(result.current).toStrictEqual(expected);
      }
    }
    const rejected = await run(login, {
      rejectValue: true,
    });
    expect(rejected.status).toBe("write_failed");
    expect(rejected.events).toEqual([
      "input",
    ]);
    const reacted = await run(login, {
      react: true,
    });
    expect(reacted.status).toBe("partial");
    expect(reacted.events).toStrictEqual([
      "input",
    ]);
    expect(reacted.current).toStrictEqual([
      values.username,
      "",
    ]);
    expect(reacted.original).toStrictEqual(reacted.current);

    const unfocused = await run(login, {
      field: "password",
    });
    expect(unfocused.status).toBe("unsafe");
    expect(unfocused.requests).toBe(0);

    // Retain an unrelated input and focus only the credential target in each fixture.
    const focused = '<input id="other"><input id="chosen">';
    for (const [field, type] of [
      [
        "username",
        "text",
      ],
      [
        "username",
        "email",
      ],
      [
        "password",
        "password",
      ],
      [
        "password",
        "text",
      ],
      [
        "totp",
        "text",
      ],
      [
        "totp",
        "tel",
      ],
      [
        "totp",
        "number",
      ],
      [
        "totp",
        "password",
      ],
    ] as const) {
      const result = await run(
        `<input id="other"><input id="chosen" type="${type}">`,
        {
          fullPage: true,
          field,
          focus: "#chosen",
        },
      );
      expect(result.status, `${field} in ${type}`).toBe("filled");
      expect(result.requests).toBe(1);
      expect(result.fields).toEqual([
        field,
      ]);
      expect(result.current).toEqual([
        "",
        values[field],
      ]);
      expect(result.events).toEqual([
        "input",
        "change",
      ]);
    }

    const ambiguous =
      '<input type=password><input id="chosen" type=password autocomplete=new-password>';
    expect((await run(ambiguous)).requests).toBe(0);
    const manual = await run(ambiguous, {
      field: "password",
      focus: "#chosen",
    });
    expect(manual.status).toBe("filled");
    expect(manual.fields).toEqual([
      "password",
    ]);
    expect(manual.current).toEqual([
      "",
      values.password,
    ]);

    for (const field of [
      "password",
      "totp",
    ] as const) {
      for (const [attributes, override, allowed] of [
        [
          "",
          "",
          true,
        ],
        [
          'method=""',
          'formmethod=""',
          true,
        ],
        [
          "method=post",
          "",
          true,
        ],
        [
          "method=dialog",
          "formmethod=put",
          true,
        ],
        [
          "method=put",
          "formmethod=post",
          true,
        ],
        [
          "method=GeT",
          "formmethod=post",
          false,
        ],
        [
          "method=post",
          "formmethod=gEt",
          false,
        ],
      ] as const) {
        const result = await run(
          `<form ${attributes}><input id="chosen"><button ${override}>Continue</button></form>`,
          {
            fullPage: true,
            field,
            focus: "#chosen",
          },
        );
        expect(result.status, `${field} in ${attributes} ${override}`).toBe(
          allowed ? "filled" : "unsafe",
        );
        expect(result.requests).toBe(allowed ? 1 : 0);
        expect(result.current).toEqual([
          allowed ? values[field] : "",
        ]);
      }
    }
    const unsafeFocused = await run('<input id="chosen">', {
      field: "totp",
      focus: "#chosen",
      unsafeOn: "credentials",
    });
    expect(unsafeFocused.status).toBe("unsafe");
    expect(unsafeFocused.requests).toBe(1);
    expect(unsafeFocused.events).toEqual([]);
    expect(unsafeFocused.current).toEqual([
      "",
    ]);

    for (const html of [
      '<input id="other">',
      '<textarea id="chosen"></textarea><input id="other">',
      '<div id="chosen" contenteditable></div><input id="other">',
      '<input id="other"><input id="chosen" type=search>',
      ...[
        "disabled",
        "readonly",
        "hidden",
        "type=hidden",
        "style=opacity:0",
        "value=typed",
        "type=password",
      ].map(
        (attribute) => `<input id="other"><input id="chosen" ${attribute}>`,
      ),
      '<form action="http://other.example/"><input id="chosen"></form>',
      '<form id="login"><input id="chosen"></form><button form="login" formaction="http://other.example/">Submit</button>',
    ]) {
      const result = await run(html, {
        fullPage: true,
        field: "username",
        focus: "#chosen",
      });
      expect(result.status, html).toBe("unsafe");
      expect(result.requests).toBe(0);
      expect(result.events).toEqual([]);
    }

    for (const options of [
      {
        changeFocus: "other",
      },
      {
        changeFocus: "return",
      },
      {
        changeConstraint: true,
      },
      {
        mutation: "replace",
      },
      {
        mutation: "remove",
      },
      {
        mutation: "action",
      },
      {
        mutation: "owner",
      },
      {
        mutation: "spa",
      },
      {
        mutation: "restore",
      },
      {
        mutation: "populated",
      },
      {
        mutation: "expire",
      },
      {
        partial: false,
      },
      {
        partial: {
          username: "",
        },
      },
      {
        partial: {
          username: "test\nvalue",
        },
      },
      {
        partial: {
          password: "synthetic",
        },
      },
      {
        partial: {
          username: "test",
          password: "synthetic",
        },
      },
    ] satisfies FillOptions[]) {
      const result = await run(focused, {
        ...options,
        field: "username",
        focus: "#chosen",
      });
      expect(
        [
          "unsafe",
          "cancelled",
          "denied",
          "failed",
        ],
        JSON.stringify(options),
      ).toContain(result.status);
      expect(result.requests).toBe(1);
      expect(result.events).toEqual([]);
      expect(result.original).toEqual([
        "",
        options.mutation === "populated" ? "user" : "",
      ]);
    }
  });
}

test("only a live matching instance can consume a start once", async ({
  page,
}) => {
  const source = await productionScript("chrome");
  await page.route(url, (route) =>
    route.fulfill({
      contentType: "text/html",
      body: "<form method=post><input type=password></form>",
    }),
  );
  await page.goto(url);
  await page.clock.install();
  await page.evaluate(() => {
    const listeners = new Set<StartListener>();
    const requests: string[] = [];
    Object.assign(window, {
      browser: {
        runtime: {
          id: "paw",
          onMessage: {
            // addListener keeps old listeners so a new injection must distinguish itself.
            addListener(listener: StartListener) {
              listeners.add(listener);
            },
            // removeListener tracks cleanup independently of completion.
            removeListener(listener: StartListener) {
              listeners.delete(listener);
            },
          },
          // sendMessage counts credential requests without returning a secret.
          async sendMessage({ id }: { id: string }) {
            requests.push(id);
            return false;
          },
        },
      },
      listeners,
      requests,
    });
  });
  // inject runs the unchanged WXT file with the simulated runtime.
  async function inject() {
    const id = await page.evaluate(source);
    if (typeof id !== "string") throw Error("Expected an injection result");
    return id;
  }
  // counts reports subscriptions and credential requests in the fixture.
  async function counts() {
    return page.evaluate(() => [
      window.listeners.size,
      window.requests.length,
    ]);
  }
  const old = await inject();
  const fresh = await inject();
  expect(old).not.toBe(fresh);
  await page.evaluate((instanceId) => {
    const message: FillStart = {
      type: "fill.start",
      instanceId,
      id: crypto.randomUUID(),
      origin: location.origin,
      url: location.href,
      expires: Date.now() + 5000,
    };
    // ignore discards the simulated status reply.
    function ignore() {}
    for (const listener of window.listeners) {
      listener(
        message,
        {
          id: "other",
        },
        ignore,
      );
      listener(
        {
          ...message,
          instanceId: crypto.randomUUID(),
        },
        {
          id: "paw",
        },
        ignore,
      );
      const extra = {
        ...message,
        extra: true,
      };
      listener(
        extra,
        {
          id: "paw",
        },
        ignore,
      );
      const invalid = {
        ...message,
        field: "seed",
      };
      listener(
        invalid,
        {
          id: "paw",
        },
        ignore,
      );
    }
    if (window.listeners.size !== 2)
      throw Error("Unrelated message consumed a listener");
    for (const listener of window.listeners) {
      listener(
        message,
        {
          id: "paw",
        },
        ignore,
      );
      listener(
        message,
        {
          id: "paw",
        },
        ignore,
      );
    }
    if (window.requests.length !== 1 || window.requests[0] !== message.id)
      throw Error("Expected one redemption");
  }, fresh);
  expect(await counts()).toEqual([
    1,
    1,
  ]);
  await page.evaluate((instanceId) => {
    for (const listener of window.listeners) {
      listener(
        {
          type: "fill.start",
          instanceId,
          id: crypto.randomUUID(),
          origin: location.origin,
          url: location.href,
          expires: Date.now() - 1,
        },
        {
          id: "paw",
        },
        () => {},
      );
    }
  }, old);
  expect(await counts()).toEqual([
    0,
    1,
  ]);
  for (const event of [
    "pagehide",
    "visibilitychange",
    "popstate",
  ]) {
    await inject();
    await page.evaluate((type) => window.dispatchEvent(new Event(type)), event);
    expect(await counts()).toEqual([
      0,
      1,
    ]);
  }
  await inject();
  await page.clock.fastForward(11000);
  expect(await counts()).toEqual([
    0,
    1,
  ]);
});
