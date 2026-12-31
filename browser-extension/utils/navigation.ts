// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import type { Browser, browser } from "wxt/browser";
import type {
  LoginNewRequest,
  LoginViewRequest,
  SearchResult,
} from "./browser-protocol.ts";
import {
  extractPageOrigin,
  newLoginRequest,
  originMatches,
} from "./popup-search.ts";
import type { AuthorizationSession } from "./session.ts";

// navigationRequest leaves ambiguous destinations to a fresh popup search.
function navigationRequest(
  command: "new-login" | "view-login",
  result: SearchResult,
  origin?: string,
  title?: string,
): LoginNewRequest | LoginViewRequest | undefined {
  if (command === "new-login") {
    const [vault] = result.vaults;
    if (result.vaults.length === 1 && vault && !vault.locked)
      return newLoginRequest(vault.id, origin, title);
    return;
  }
  const { matches, mayBeIncomplete } = originMatches(result);
  const [login] = matches;
  if (
    origin &&
    matches.length === 1 &&
    !mayBeIncomplete &&
    login?.urls.some((url) => extractPageOrigin(url) === origin)
  ) {
    return {
      action: "login.view",
      params: {
        vault_id: login.vault_id,
        item_id: login.item_id,
      },
    };
  }
}

// createNavigationHandler admits one browser navigation at a time across both commands.
export function createNavigationHandler(
  api: typeof browser,
  session: AuthorizationSession,
) {
  let busy = false;
  const { tabs, windows } = api;

  // onCommand snapshots the event tab before any asynchronous work.
  return async function onCommand(command: string, tab?: Browser.tabs.Tab) {
    if (
      busy ||
      (command !== "new-login" && command !== "view-login") ||
      !tab?.active ||
      tab.id === undefined ||
      tab.pendingUrl ||
      tab.status !== "complete"
    )
      return;

    const { id, windowId, url, title } = tab;
    const origin = extractPageOrigin(url);
    const connection = session.connection;
    // Cancellation survives a switch back to the same tab or a same-URL reload.
    let cancelled = false;
    // onActivated rejects a different selection in the original window.
    function onActivated(info: Browser.tabs.OnActivatedInfo) {
      if (info.windowId === windowId && info.tabId !== id) cancelled = true;
    }
    // onFocusChanged rejects a switch away from the invoking window.
    function onFocusChanged(focused: number) {
      if (focused !== windowId) cancelled = true;
    }
    // onRemoved covers both closure and movement to another window.
    function onRemoved(tabId: number) {
      if (tabId === id) cancelled = true;
    }
    // onUpdated invalidates both document loads and same-document URL changes.
    function onUpdated(tabId: number, change: Browser.tabs.OnUpdatedInfo) {
      if (
        tabId === id &&
        (change.status === "loading" || change.url !== undefined)
      )
        cancelled = true;
    }
    // current checks the exact authorization lifetime even after browser queries.
    function current() {
      return (
        !cancelled && !connection?.aborted && session.connection === connection
      );
    }
    // verifyPage checks the original target without querying for a replacement tab.
    async function verifyPage() {
      const [active, win] = await Promise.all([
        tabs.get(id),
        windows.get(windowId),
      ]);
      return (
        win.focused &&
        win.id === windowId &&
        active.active &&
        active.id === id &&
        active.windowId === windowId &&
        active.url === url &&
        active.status === "complete" &&
        !active.pendingUrl
      );
    }

    busy = true;
    tabs.onActivated.addListener(onActivated);
    windows.onFocusChanged.addListener(onFocusChanged);
    tabs.onRemoved.addListener(onRemoved);
    tabs.onDetached.addListener(onRemoved);
    tabs.onUpdated.addListener(onUpdated);
    try {
      if (connection && (origin || command === "new-login")) {
        const search = await session.search(
          origin
            ? {
                url: origin,
              }
            : {},
        );
        if (!current() || search.kind === "superseded") return;
        if (search.kind === "success") {
          const request = navigationRequest(
            command,
            search.result,
            origin,
            title,
          );
          if (request) {
            if (!(await verifyPage()) || !current()) return;
            const outcome = await (request.action === "login.new"
              ? session.newLogin(request.params)
              : session.viewLogin(request.params));
            if (outcome.kind !== "failure") return;
          }
        }
      }
      if (current() && (await verifyPage()) && current())
        await api.action.openPopup({
          windowId,
        });
    } catch {
      // A closed window or rejected popup cannot be recovered by retargeting.
    } finally {
      tabs.onActivated.removeListener(onActivated);
      windows.onFocusChanged.removeListener(onFocusChanged);
      tabs.onRemoved.removeListener(onRemoved);
      tabs.onDetached.removeListener(onRemoved);
      tabs.onUpdated.removeListener(onUpdated);
      busy = false;
    }
  };
}
