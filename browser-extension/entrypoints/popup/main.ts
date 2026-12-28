// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { browser } from "wxt/browser";
import {
  type FillCommand,
  type FillFailure,
  isFillFailure,
} from "../../utils/autofill-messages.ts";
import {
  ACTION_LOGIN_GET,
  type CopyRequest,
  CREDENTIAL_FIELDS,
  type CredentialField,
  decodeResponse,
  isObject,
  type LoginNewRequest,
  type LoginSummary,
  type NavigationRequest,
  type SearchRequest,
  type SearchResult,
  type SearchVault,
  validateOutgoingRequest,
} from "../../utils/browser-protocol.ts";
import { iconPalette } from "../../utils/icon-palette.ts";
import { finishCopy } from "../../utils/popup-copy.ts";
import { loginIconPresentation } from "../../utils/popup-login-icon.ts";
import {
  isPopupSessionState,
  type PopupSessionState,
  presentSessionState,
} from "../../utils/popup-presentation.ts";
import {
  extractPageOrigin,
  groupSearchResults,
  isPopupSearchOutcome,
  navigableWebsites,
  searchBadges,
  searchFailureMessage,
  searchStatusMessage,
  searchTheme,
  vaultPresentation,
} from "../../utils/popup-search.ts";
import { PopupSearchController } from "../../utils/popup-search-controller.ts";
import {
  actionShortcutLabel,
  type CredentialAction,
  credentialShortcutLabel,
  popupShortcut,
} from "../../utils/popup-shortcuts.ts";
import {
  isRequestFailure,
  type SessionMessage,
} from "../../utils/session-messages.ts";
import "./style.css";

// SessionCommand limits connection controls to session lifecycle messages.
type SessionCommand = Exclude<
  SessionMessage,
  {
    type:
      | "login.search"
      | "login.copy"
      | "vault.open"
      | "login.view"
      | "login.new"
      | "login.add_website";
  }
>;

// getElement requires a popup element of the expected type and fails fast on inconsistent markup.
function getElement<T extends HTMLElement>(
  id: string,
  elementType: {
    new (): T;
  },
): T {
  const element = document.getElementById(id);
  if (!(element instanceof elementType)) {
    throw new Error(`popup element ${id} is unavailable`);
  }
  return element;
}

const heading = getElement("connection-heading", HTMLElement);
const connectionView = getElement("connection-view", HTMLElement);
const detail = getElement("connection-detail", HTMLElement);
const connectionError = getElement("connection-error", HTMLElement);
const connectButton = getElement("connect-button", HTMLButtonElement);
const checkButton = getElement("check-button", HTMLButtonElement);
const disconnectButton = getElement("disconnect-button", HTMLButtonElement);
const authorizedView = getElement("authorized-view", HTMLElement);
const vaultTrigger = getElement("vault-trigger", HTMLButtonElement);
const vaultMenu = getElement("vault-menu", HTMLElement);
// unlockButton exposes navigation when a sole vault has no selector.
const unlockButton = getElement("unlock-vault", HTMLButtonElement);
const brand = getElement("brand", HTMLElement);
const vaultHeader = getElement("vault-header", HTMLElement);
const singleVault = getElement("single-vault", HTMLElement);
const searchInput = getElement("search-input", HTMLInputElement);
// newLogin opens the displayed vault directly or anchors the destination menu.
const newLogin = getElement("new-login", HTMLButtonElement);
// destinationMenu never changes the search filter.
const destinationMenu = getElement("destination-menu", HTMLElement);
const searchStatus = getElement("search-status", HTMLElement);
const searchError = getElement("search-error", HTMLElement);
const retryButton = getElement("retry-button", HTMLButtonElement);
const lockedNotice = getElement("locked-notice", HTMLElement);
const lockedCount = getElement("locked-count", HTMLElement);
const truncatedNotice = getElement("truncated-notice", HTMLElement);
const results = getElement("results", HTMLElement);
const credentialMenu = getElement("credential-menu", HTMLElement);
// mac selects Control for popup actions in both recognition and labels.
const mac = navigator.platform.startsWith("Mac");
let menu = credentialMenu;
const feedback = getElement("action-feedback", HTMLElement);
// rowLogins associates rendered rows with their login without storing selection.
const rowLogins = new WeakMap<Element, LoginSummary>();
let menuTrigger: HTMLButtonElement | undefined;
let feedbackTimer: number | undefined;
let lifecycle = 0;
let copying = false;

let commandInFlight = false;
// statusInvalidated prevents an older command reply from restoring a closed connection.
let statusInvalidated = false;
let authorizedViewActive = false;
// focusFirstMatch expires on interaction or the first search response.
let focusFirstMatch = false;
let currentQuery = "";
let currentVaults: SearchVault[] = [];
let pageOrigin: string | undefined;
// pageTitle stays separate because pageTarget is also sent with Fill requests.
let pageTitle: string | undefined;
let pageTarget:
  | {
      tabId: number;
      windowId: number;
      url: string;
    }
  | undefined;

const pageOriginPromise = Promise.resolve()
  .then(() =>
    browser.tabs.query({
      active: true,
      currentWindow: true,
    }),
  )
  .then((tabs) => {
    pageOrigin = extractPageOrigin(tabs[0]?.url);
    const tab = tabs[0];
    if (pageOrigin && tab?.id !== undefined && tab.url) {
      pageTitle = tab.title;
      pageTarget = {
        tabId: tab.id,
        windowId: tab.windowId,
        url: tab.url,
      };
    }
    return pageOrigin;
  })
  .catch(() => undefined);

// Only the extension background can report connection loss or query popup focus.
browser.runtime.onMessage.addListener((message, sender, respond) => {
  if (sender.id !== browser.runtime.id || sender.tab) return;
  if (message === "session.disconnected") {
    if (commandInFlight) {
      statusInvalidated = true;
    } else if (authorizedViewActive) {
      leaveAuthorizedView();
      void runCommand({
        type: "session.status",
      });
    }
  } else if (message === "fill.focus") {
    respond(document.hasFocus() ? pageTarget?.windowId : null);
  }
});

// clearSearchData removes actionable rows and their associated notices.
function clearSearchData(): void {
  closeMenu(false);
  results.replaceChildren();
  searchStatus.textContent = "";
  lockedNotice.hidden = true;
  truncatedNotice.hidden = true;
  searchError.hidden = true;
  searchError.textContent = "";
  retryButton.hidden = true;
}

function resetTheme(): void {
  document.documentElement.removeAttribute("data-theme");
}

function applyTheme(theme: string): void {
  const preference = searchTheme(theme);
  if (preference !== "system") {
    document.documentElement.dataset.theme = preference;
    return;
  }
  resetTheme();
}

function setCommandsDisabled(disabled: boolean): void {
  connectButton.disabled = disabled;
  checkButton.disabled = disabled;
  disconnectButton.disabled = disabled;
}

// renderCommunicationFailure leaves the popup ready to check connection status.
function renderCommunicationFailure(): void {
  leaveAuthorizedView();
  connectionView.hidden = false;
  heading.textContent = "Connection status unavailable";
  detail.textContent = "Select Check status to try again.";
  connectionError.className = "error";
  connectionError.textContent = "Could not communicate with the Paw extension.";
  connectionError.hidden = false;
  connectButton.hidden = true;
  checkButton.hidden = false;
  disconnectButton.hidden = true;
  setCommandsDisabled(commandInFlight);
}

// enterAuthorizedView places operation feedback alongside the search notices.
function enterAuthorizedView(): void {
  if (authorizedViewActive) {
    return;
  }
  authorizedViewActive = true;
  clearFeedback();
  retryButton.after(feedback);
  authorizedView.hidden = false;
  resetTheme();
  clearSearchData();
  searchInput.focus();
  focusFirstMatch = true;
  searchController.enter();
}

// leaveAuthorizedView resets popup state when browser access ends.
function leaveAuthorizedView(): void {
  if (!authorizedViewActive) {
    authorizedView.hidden = true;
    return;
  }
  authorizedViewActive = false;
  lifecycle++;
  copying = false;
  vaultTrigger.disabled = false;
  newLogin.disabled = false;
  unlockButton.disabled = false;
  clearFeedback();
  connectionError.after(feedback);
  searchController.leave();
  renderVaults([]);
  searchInput.value = "";
  currentQuery = "";
  clearSearchData();
  resetTheme();
  authorizedView.hidden = true;
}

// renderSessionState updates the visible connection controls and enters or leaves the authorized view.
function renderSessionState(
  state: PopupSessionState,
  localCommandInFlight: boolean,
): void {
  const view = presentSessionState(state, localCommandInFlight);
  connectionView.hidden = view.heading === undefined;
  heading.textContent = view.heading ?? "";
  detail.textContent = view.detail;
  connectionError.className =
    state.status === "disconnected"
      ? failureStyle(state.failure?.code)
      : "error";
  connectionError.textContent = view.error ?? "";
  connectionError.hidden = view.error === undefined;
  connectButton.hidden = !view.showConnect;
  checkButton.hidden = !view.showCheckStatus;
  disconnectButton.hidden = !view.showDisconnect;
  setCommandsDisabled(localCommandInFlight);
  if (state.status === "authorized") {
    enterAuthorizedView();
  } else {
    leaveAuthorizedView();
  }
}

async function sendCommand(
  message: SessionCommand,
): Promise<PopupSessionState> {
  const response: unknown = await browser.runtime.sendMessage(message);
  if (!isPopupSessionState(response)) {
    throw new Error("invalid session response");
  }
  return response;
}

// sendSearch submits the query and vault filter with the page origin when available and validates the reply.
async function sendSearch(query: string, vaultID: string) {
  const searchOrigin = await pageOriginPromise;
  const params: SearchRequest["params"] = {};
  if (vaultID) params.vault_id = vaultID;
  if (query.length > 0) {
    params.query = query;
  }
  if (searchOrigin) {
    params.url = searchOrigin;
  }
  const response: unknown = await browser.runtime.sendMessage({
    type: "login.search",
    params,
  });
  if (!isPopupSearchOutcome(response)) {
    throw new Error("invalid search response");
  }
  return response;
}

function createLoginIcon(login: LoginSummary): HTMLSpanElement {
  const iconFrame = document.createElement("span");
  iconFrame.className = "login-icon-frame";
  iconFrame.setAttribute("aria-hidden", "true");
  const { favicon: source, initial } = loginIconPresentation(login);
  const fallback = document.createElement("span");
  if (initial) {
    iconFrame.classList.add("login-initial");
    iconFrame.style.setProperty("--initial-light", initial.colors.light);
    iconFrame.style.setProperty("--initial-dark", initial.colors.dark);
    fallback.textContent = initial.letter;
  } else {
    fallback.append(createThemedIcon("globe"));
  }
  iconFrame.append(fallback);
  if (source) {
    const favicon = document.createElement("img");
    favicon.className = "login-icon login-favicon";
    favicon.alt = "";
    favicon.hidden = true;
    favicon.addEventListener(
      "load",
      () => {
        fallback.hidden = true;
        favicon.hidden = false;
        iconFrame.classList.add("has-favicon");
      },
      {
        once: true,
      },
    );
    iconFrame.append(favicon);
    favicon.src = source;
  }
  return iconFrame;
}

// vaultBadge renders the themed vault identity in headers, menus and login rows.
function vaultBadge(vault: SearchVault, compact = false): HTMLSpanElement {
  const badge = document.createElement("span");
  badge.className = "vault-badge";
  const icon = createThemedIcon(vault.icon);
  icon.classList.add("vault-icon");
  if (vault.color !== "none") {
    const colors = iconPalette[vault.color];
    icon.style.backgroundColor = `light-dark(${colors.light}, ${colors.dark})`;
  }
  const name = document.createElement("span");
  name.className = "vault-name";
  name.textContent = vault.name;
  badge.title = vault.name;
  if (compact) {
    badge.classList.add("compact");
    badge.tabIndex = 0;
    badge.setAttribute("role", "img");
    badge.setAttribute("aria-label", vault.name);
  }
  badge.append(icon, name);
  return badge;
}

// vaultMenuButton shares the badge and keyboard focus rules of both vault menus.
function vaultMenuButton(vault: SearchVault): HTMLButtonElement {
  const button = document.createElement("button");
  button.type = "button";
  button.tabIndex = -1;
  button.value = vault.id;
  button.append(vaultBadge(vault));
  return button;
}

// renderVaults separates locked actions from filters and creation destinations.
function renderVaults(vaults: SearchVault[]): Map<string, SearchVault> {
  const { header, options, rows } = vaultPresentation(
    vaults,
    searchController.selectedVault,
  );
  brand.hidden = !!header;
  vaultHeader.hidden = !header;
  currentVaults = vaults;
  newLogin.hidden = !vaults.some((vault) => !vault.locked);
  newLogin.value = header?.id ?? "";
  destinationMenu.replaceChildren();
  if (header && !header.id) {
    newLogin.setAttribute("aria-haspopup", "menu");
    newLogin.setAttribute("aria-expanded", "false");
    newLogin.setAttribute("aria-controls", destinationMenu.id);
  } else {
    newLogin.removeAttribute("aria-haspopup");
    newLogin.removeAttribute("aria-expanded");
    newLogin.removeAttribute("aria-controls");
  }
  vaultTrigger.hidden = options.length === 0;
  unlockButton.hidden = vaults.length !== 1 || !header?.locked;
  singleVault.replaceChildren();
  vaultTrigger.replaceChildren();
  vaultTrigger.removeAttribute("title");
  vaultTrigger.removeAttribute("value");
  vaultTrigger.removeAttribute("aria-label");
  vaultMenu.replaceChildren();
  if (!header) return rows;
  if (vaultTrigger.hidden) {
    singleVault.append(vaultBadge(header));
    return rows;
  }
  vaultTrigger.append(vaultBadge(header));
  vaultTrigger.title = header.name;
  vaultTrigger.value = header.id;
  vaultTrigger.setAttribute("aria-label", `Vault: ${header.name}`);
  const locked = document.createElement("div");
  locked.setAttribute("role", "group");
  locked.setAttribute("aria-labelledby", "locked-heading");
  const heading = document.createElement("h2");
  heading.id = "locked-heading";
  heading.textContent = "Locked vaults";
  locked.append(heading);
  for (const vault of options) {
    const button = vaultMenuButton(vault);
    if (vault.locked) {
      button.setAttribute("role", "menuitem");
      button.setAttribute("aria-label", `Unlock ${vault.name} in Paw`);
      const lock = document.createElement("span");
      lock.className = "vault-lock";
      lock.setAttribute("aria-hidden", "true");
      button.append(lock);
      locked.append(button);
    } else {
      button.setAttribute("role", "menuitemradio");
      button.setAttribute("aria-checked", String(vault.id === header.id));
      vaultMenu.append(button);
      if (!header.id && vault.id) {
        const destination = vaultMenuButton(vault);
        destination.setAttribute("role", "menuitem");
        destination.addEventListener("click", requestNewLogin);
        destinationMenu.append(destination);
      }
    }
    button.addEventListener("click", selectVault);
  }
  if (locked.childElementCount > 1) vaultMenu.append(locked);
  return rows;
}

// requestNewLogin keeps the explicit destination independent of search and results.
function requestNewLogin(event: MouseEvent | KeyboardEvent): void {
  if (
    !(event.currentTarget instanceof HTMLButtonElement) ||
    newLogin.hidden ||
    newLogin.disabled
  )
    return;
  const id = event.currentTarget.value;
  if (!id) {
    openVaultMenu(event);
    return;
  }
  if (event instanceof KeyboardEvent) return;
  closeMenu();
  const params: LoginNewRequest["params"] = {
    vault_id: id,
  };
  const request: LoginNewRequest = {
    action: "login.new",
    params,
  };
  if (pageTarget && pageOrigin) {
    params.url = pageOrigin;
    if (pageTitle?.trim()) {
      params.title = pageTitle;
      if (!validateOutgoingRequest(request)) delete params.title;
    }
  }
  void navigate(request);
}

// openVault requests navigation once without changing the query or vault filter.
async function openVault(id: string): Promise<void> {
  await navigate({
    action: "vault.open",
    params: {
      vault_id: id,
    },
  });
}

// navigate keeps navigation exclusive until the popup gets a reply.
async function navigate(request: NavigationRequest): Promise<void> {
  if (!authorizedViewActive || vaultTrigger.disabled) return;
  const generation = lifecycle;
  clearFeedback();
  vaultTrigger.disabled = true;
  newLogin.disabled = true;
  unlockButton.disabled = true;
  try {
    if (
      request.action === "login.add_website" ||
      (request.action === "login.new" && request.params.url)
    ) {
      const [tab] = await browser.tabs
        .query({
          active: true,
          currentWindow: true,
        })
        .catch(() => []);
      if (generation !== lifecycle || !authorizedViewActive) return;
      if (
        !pageTarget ||
        !tab ||
        tab.pendingUrl ||
        tab.id !== pageTarget.tabId ||
        tab.windowId !== pageTarget.windowId ||
        tab.url !== pageTarget.url ||
        extractPageOrigin(tab.url) !== request.params.url
      ) {
        notify("Page changed. Reopen the popup and try again.", "error");
        return;
      }
    }
    const outcome: unknown = await browser.runtime.sendMessage({
      type: request.action,
      params: request.params,
    });
    if (generation !== lifecycle) return;
    if (isObject(outcome)) {
      if (outcome.kind === "success" && Object.keys(outcome).length === 2) {
        const reply = decodeResponse(request, {
          result: outcome.result,
        });
        if ("result" in reply && "opened" in reply.result) {
          window.close();
          return;
        }
      }
      if (outcome.kind === "unavailable" || outcome.kind === "superseded") {
        leaveAuthorizedView();
        void runCommand({
          type: "session.status",
        });
        return;
      }
      if (
        request.action === "login.new" &&
        outcome.kind === "failure" &&
        outcome.code === "vault_unavailable"
      ) {
        refreshLogins();
        notify("Could not open vault in Paw.", "error");
        return;
      }
      if (
        request.action === "login.add_website" &&
        outcome.kind === "failure" &&
        outcome.code === "website_already_associated"
      ) {
        refreshLogins();
        notify("Website already associated with this login.", "error");
        return;
      }
      if (
        request.action !== "vault.open" &&
        outcome.kind === "failure" &&
        outcome.code === "login_unavailable"
      ) {
        refreshLogins();
        notify("Login unavailable.", "error");
        return;
      }
      if (
        outcome.kind === "failure" &&
        (outcome.code === "application_busy" ||
          outcome.code === "request_in_progress")
      ) {
        notify(
          outcome.code === "application_busy"
            ? "Paw is busy. Try again."
            : "Another action is in progress. Try again.",
          "warning",
        );
        return;
      }
    }
  } catch {
    // Keep the popup open if the channel closes or the reply is malformed.
  } finally {
    if (generation === lifecycle) {
      vaultTrigger.disabled = false;
      newLogin.disabled = false;
      unlockButton.disabled = false;
      if (document.activeElement === document.body)
        (request.action === "login.new"
          ? newLogin
          : vaultTrigger.hidden
            ? unlockButton
            : vaultTrigger
        ).focus();
    }
  }
  if (generation === lifecycle)
    notify(
      request.action === "login.add_website"
        ? "Could not add website in Paw."
        : request.action === "login.view" || request.action === "login.new"
          ? "Could not open login in Paw."
          : "Could not open vault in Paw.",
      "error",
    );
}

// failureStyle distinguishes temporary contention from other request failures.
function failureStyle(code?: string): "warning" | "error" {
  return code === "application_busy" || code === "request_in_progress"
    ? "warning"
    : "error";
}

// clearFeedback cancels any pending expiry before the next operation.
function clearFeedback(): void {
  window.clearTimeout(feedbackTimer);
  feedbackTimer = undefined;
  feedback.textContent = "";
  positionCredentialMenu();
}

// notify replaces operation feedback. Fill errors survive the automatic refresh.
function notify(
  message: string,
  style: "warning" | "error",
  persistent = false,
): void {
  clearFeedback();
  feedback.className = style;
  feedback.textContent = message;
  positionCredentialMenu();
  if (!persistent) feedbackTimer = window.setTimeout(clearFeedback, 5000);
}

// refreshLogins keeps keyboard navigation available when replacing login controls.
function refreshLogins(): void {
  const focus = document.activeElement;
  // Disabling the automatic Fill button can already have moved focus to the body.
  if (
    focus === document.body ||
    results.contains(focus) ||
    credentialMenu.contains(focus)
  ) {
    searchInput.focus();
  }
  clearSearchData();
  searchController.retry();
}

/**
 * copyField closes the popup after a successful clipboard write.
 * A missing login refreshes the list without retrying the copy.
 */
async function copyField(
  login: LoginSummary,
  field: CredentialField,
): Promise<void> {
  closeMenu();
  if (copying) {
    notify("Copy in progress", "warning");
    return;
  }
  copying = true;
  clearFeedback();
  const generation = lifecycle;
  const request: CopyRequest = {
    action: ACTION_LOGIN_GET,
    params: {
      vault_id: login.vault_id,
      item_id: login.item_id,
      mode: "copy",
      fields: [
        field,
      ],
    },
  };
  try {
    const response: unknown = await browser.runtime.sendMessage({
      type: "login.copy",
      params: request.params,
    } satisfies SessionMessage);
    if (generation !== lifecycle) return;
    const status = await finishCopy(request, response, navigator.clipboard);
    if (generation !== lifecycle) return;
    if (status === "disconnected") {
      leaveAuthorizedView();
      notify("Connection to Paw lost", "error");
      await runCommand({
        type: "session.status",
      });
      return;
    }
    if (status === "login_unavailable") {
      refreshLogins();
      notify("Credential unavailable", "error");
      return;
    }
    if (status === "copied") {
      window.close();
      return;
    }
    notify(
      status,
      isRequestFailure(response) ? failureStyle(response.code) : "error",
    );
  } catch {
    if (generation === lifecycle) renderCommunicationFailure();
  } finally {
    if (generation === lifecycle) copying = false;
  }
}

// closeMenu returns keyboard focus unless another control is taking it.
function closeMenu(restore = true): void {
  if (!menuTrigger) return;
  menuTrigger.setAttribute("aria-expanded", "false");
  if (restore)
    menuTrigger.focus({
      preventScroll: true,
    });
  menuTrigger = undefined;
  menu.hidden = true;
  credentialMenu.replaceChildren();
}

// toggleMenu keeps a single active trigger for dismissal and shortcut routing.
function toggleMenu(trigger: HTMLButtonElement, target: HTMLElement): boolean {
  if (menuTrigger === trigger) {
    closeMenu();
    return false;
  }
  closeMenu(false);
  // Expiring feedback would move the anchor after the menu is positioned.
  if (feedbackTimer !== undefined) clearFeedback();
  menu = target;
  menuTrigger = trigger;
  trigger.setAttribute("aria-expanded", "true");
  menu.hidden = false;
  return true;
}

// openVaultMenu keeps either vault list inside the measured toolbar popup.
function openVaultMenu(event: MouseEvent | KeyboardEvent): void {
  if (event instanceof KeyboardEvent) {
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") return;
    event.preventDefault();
  }
  const creating = event.currentTarget === newLogin;
  const trigger = creating ? newLogin : vaultTrigger;
  if (!toggleMenu(trigger, creating ? destinationMenu : vaultMenu)) return;
  const anchor = (creating ? newLogin : vaultHeader).getBoundingClientRect();
  const bottom = Math.min(window.innerHeight, document.body.clientHeight);
  menu.style.maxHeight = `${Math.max(0, bottom - anchor.bottom - 4)}px`;
  const width = creating
    ? anchor.right
    : Math.min(window.innerWidth, document.body.clientWidth) - anchor.left;
  menu.style.maxWidth = `${width - 4}px`;
  const buttons = menu.querySelectorAll("button");
  const last = event instanceof KeyboardEvent && event.key === "ArrowUp";
  buttons[last ? buttons.length - 1 : 0]?.focus();
}

// credentialActionAvailable controls menu visibility and shortcut activation.
function credentialActionAvailable(
  login: LoginSummary,
  action: CredentialAction,
  field: CredentialField,
): boolean {
  return (
    authorizedViewActive &&
    (field !== "totp" || login.has_totp) &&
    (action === "Copy" || (pageTarget !== undefined && login.matches_origin))
  );
}

// runCredentialAction executes the same guarded operation for clicks and shortcuts.
function runCredentialAction(
  login: LoginSummary,
  action: CredentialAction,
  field: CredentialField,
  event: MouseEvent | KeyboardEvent,
): void {
  if (!credentialActionAvailable(login, action, field)) return;
  if (event instanceof KeyboardEvent) event.preventDefault();
  if (action === "Copy") {
    void copyField(login, field);
  } else {
    closeMenu();
    void fillLogin(login, field);
  }
}

// setButtonShortcut exposes a toolbar or row shortcut without changing its accessible name.
function setButtonShortcut(button: HTMLButtonElement, shortcut: string): void {
  button.title += ` (${shortcut})`;
  button.setAttribute("aria-keyshortcuts", shortcut);
}

// appendShortcut keeps the visible hint out of the menu item's accessible name.
function appendShortcut(button: HTMLButtonElement, shortcut: string): void {
  const hint = document.createElement("span");
  hint.className = "credential-shortcut";
  hint.setAttribute("aria-hidden", "true");
  hint.textContent = shortcut;
  button.setAttribute("aria-keyshortcuts", shortcut);
  button.append(hint);
}

// addWebsiteOrigin limits both entry points to an unmatched, captured HTTPS origin.
function addWebsiteOrigin(login: LoginSummary): string | undefined {
  if (authorizedViewActive && pageTarget && !login.matches_origin)
    return pageOrigin;
}

// runLoginAction restores row focus before Paw can take foreground focus.
function runLoginAction(
  login: LoginSummary,
  action: "view" | "addWebsite",
  event: MouseEvent | KeyboardEvent,
): void {
  if (!authorizedViewActive || vaultTrigger.disabled) return;
  const params = {
    vault_id: login.vault_id,
    item_id: login.item_id,
  };
  let request: NavigationRequest;
  if (action === "addWebsite") {
    const url = addWebsiteOrigin(login);
    if (!url) return;
    request = {
      action: "login.add_website",
      params: {
        ...params,
        url,
      },
    };
  } else {
    request = {
      action: "login.view",
      params,
    };
  }
  if (event instanceof KeyboardEvent) event.preventDefault();
  closeMenu();
  void navigate(request);
}

// openCredentialMenu offers field actions and navigation for the selected login.
function openCredentialMenu(
  login: LoginSummary,
  trigger: HTMLButtonElement,
): void {
  if (!toggleMenu(trigger, credentialMenu)) return;
  for (const action of [
    "Copy",
    "Fill",
  ] as const) {
    for (const field of CREDENTIAL_FIELDS) {
      if (!credentialActionAvailable(login, action, field)) continue;
      const button = document.createElement("button");
      button.type = "button";
      button.tabIndex = -1;
      button.setAttribute("role", "menuitem");
      button.append(
        createThemedIcon(
          field === "username"
            ? "user"
            : field === "password"
              ? "key-round"
              : "otp",
        ),
        `${action} ${field === "totp" ? "OTP" : field}`,
      );
      appendShortcut(button, credentialShortcutLabel(action, field, mac));
      // activate runs the chosen credential action and closes the menu.
      function activate(event: MouseEvent) {
        runCredentialAction(login, action, field, event);
      }
      button.addEventListener("click", activate);
      menu.append(button);
    }
  }
  // View remains available even when the page cannot accept Fill.
  const view = document.createElement("button");
  view.type = "button";
  view.tabIndex = -1;
  view.setAttribute("role", "menuitem");
  view.append(createThemedIcon("paw"), "View in Paw");
  appendShortcut(view, actionShortcutLabel("view", mac));
  // viewLogin opens the login associated with this menu.
  function viewLogin(event: MouseEvent): void {
    runLoginAction(login, "view", event);
  }
  view.addEventListener("click", viewLogin);
  menu.append(document.createElement("hr"), view);
  if (addWebsiteOrigin(login)) {
    const add = document.createElement("button");
    add.type = "button";
    add.tabIndex = -1;
    add.setAttribute("role", "menuitem");
    add.append(createThemedIcon("globe"), "Add website");
    appendShortcut(add, actionShortcutLabel("addWebsite", mac));
    // addWebsite associates the captured origin with this menu's login.
    function addWebsite(event: MouseEvent): void {
      runLoginAction(login, "addWebsite", event);
    }
    add.addEventListener("click", addWebsite);
    menu.append(add);
  }
  positionCredentialMenu();
  menu.querySelector("button")?.focus({
    preventScroll: true,
  });
}

// positionCredentialMenu keeps an open menu anchored when inline feedback changes height.
function positionCredentialMenu(): void {
  if (!menuTrigger || menu !== credentialMenu) return;
  const anchor = menuTrigger.getBoundingClientRect();
  const bottom = Math.min(window.innerHeight, document.body.clientHeight);
  const top =
    anchor.bottom + menu.offsetHeight + 4 <= bottom
      ? anchor.bottom
      : anchor.top - menu.offsetHeight;
  menu.style.top = `${Math.max(4, Math.min(top, bottom - menu.offsetHeight - 4))}px`;
}

// navigateMenu moves focus within the active menu and leaves activation to buttons.
function navigateMenu(event: KeyboardEvent): void {
  const buttons = Array.from(menu.querySelectorAll("button"));
  if (!(event.target instanceof HTMLButtonElement)) return;
  const index = buttons.indexOf(event.target);
  let next: number;
  switch (event.key) {
    case "ArrowDown":
      next = (index + 1) % buttons.length;
      break;
    case "ArrowUp":
      next = (index + buttons.length - 1) % buttons.length;
      break;
    case "Home":
      next = 0;
      break;
    case "End":
      next = buttons.length - 1;
      break;
    case "Tab":
      closeMenu();
      return;
    case "Escape":
      event.preventDefault();
      closeMenu();
      return;
    default:
      return;
  }
  event.preventDefault();
  buttons[next]?.focus();
}

credentialMenu.addEventListener("keydown", navigateMenu);
vaultMenu.addEventListener("keydown", navigateMenu);
destinationMenu.addEventListener("keydown", navigateMenu);

document.addEventListener("pointerdown", (event) => {
  focusFirstMatch = false;
  if (
    event.target instanceof Node &&
    !menu.contains(event.target) &&
    !menuTrigger?.contains(event.target)
  )
    closeMenu(false);
});
results.addEventListener("scroll", () => closeMenu(false));

// showFillFailure keeps safety and credential failures separate from reportable page issues.
function showFillFailure(code: FillFailure, manual = false) {
  const partial =
    "Paw couldn't fill this form. Some fields may already be filled.";
  const messages = {
    unsafe: manual
      ? "Paw couldn't safely fill this field."
      : "Paw couldn't safely fill this form.",
    unrecognized: "Paw couldn't recognize this login form.",
    partial,
    write_failed: partial,
    credential_unavailable: "Credential unavailable",
    request_in_progress: "Another action is in progress. Try again.",
    application_busy: "Paw is busy. Try again.",
    failed: "Paw couldn't complete the fill.",
  };
  const busy = code === "application_busy" || code === "request_in_progress";
  notify(messages[code], busy ? "warning" : "error", !busy);
  console.debug("[Paw Fill] feedback_rendered", code);
  if (code !== "unrecognized" && code !== "write_failed") return;
  const text = document.createElement("span");
  const help = document.createElement("small");
  const report = document.createElement("a");
  report.textContent = "reporting a website issue";
  report.href =
    "https://github.com/lucor/paw/issues/new?template=website_autofill.yml";
  report.target = "_blank";
  report.rel = "noopener noreferrer";
  help.append("Help us improve autofill by ", report, ".");
  text.append(messages[code], help);
  feedback.replaceChildren(text);
  positionCredentialMenu();
}

// fillLogin requests an explicit fill and closes the popup only after success.
async function fillLogin(login: LoginSummary, field?: CredentialField) {
  if (!pageTarget || !login.matches_origin) {
    console.debug("[Paw Fill] popup_target_unavailable");
    return;
  }
  console.debug("[Paw Fill] popup_start", field ?? "login");
  clearFeedback();
  const generation = lifecycle;
  const outcome: unknown = await browser.runtime
    .sendMessage({
      type: "login.fill",
      ...pageTarget,
      vault_id: login.vault_id,
      item_id: login.item_id,
      ...(field !== undefined
        ? {
            field,
          }
        : {}),
    } satisfies FillCommand)
    .catch(() => undefined);
  if (generation !== lifecycle) {
    console.debug("[Paw Fill] feedback_lifecycle_changed");
    return;
  }
  if (outcome === "cancelled") {
    console.debug("[Paw Fill] feedback_cancelled");
    return;
  }
  if (outcome === "disconnected") {
    console.debug("[Paw Fill] popup_disconnected");
    leaveAuthorizedView();
    await runCommand({
      type: "session.status",
    });
    return;
  }
  if (outcome === "filled") {
    window.close();
    return;
  }
  if (!isFillFailure(outcome)) {
    console.debug("[Paw Fill] popup_communication_failure");
    renderCommunicationFailure();
    return;
  }
  refreshLogins();
  showFillFailure(outcome, field !== undefined);
}

// createLoginRow presents a login with its actions and a main Fill button for matching pages.
function createLoginRow(
  login: LoginSummary,
  vault?: SearchVault,
): HTMLLIElement {
  const row = document.createElement("li");
  row.className = "login-row";
  rowLogins.set(row, login);
  const copy = document.createElement("div");
  copy.className = "login-copy";
  const title = document.createElement("div");
  title.className = "login-title";
  title.textContent = login.title;
  title.title = login.title;
  const firstLine = document.createElement("div");
  firstLine.className = "login-heading";
  firstLine.append(title);
  if (vault)
    firstLine.append(vaultBadge(vault, !pageOrigin || !login.matches_origin));
  copy.append(firstLine);
  if (login.subtitle) {
    const subtitle = document.createElement("div");
    subtitle.className = "login-subtitle";
    subtitle.textContent = login.subtitle;
    subtitle.title = login.subtitle;
    copy.append(subtitle);
  }
  const icon = createLoginIcon(login);
  const trigger = document.createElement("button");
  trigger.type = "button";
  trigger.className = "login-actions";
  trigger.setAttribute("aria-label", `Actions for ${login.title}`);
  trigger.setAttribute("aria-haspopup", "menu");
  trigger.setAttribute("aria-expanded", "false");
  trigger.setAttribute("aria-controls", "credential-menu");
  trigger.append(createThemedIcon("ellipsis-vertical"));
  for (const target of [
    icon,
    copy,
    trigger,
  ]) {
    target.addEventListener("click", () => openCredentialMenu(login, trigger));
  }
  row.append(icon, copy);

  if (pageTarget && login.matches_origin) {
    const fill = document.createElement("button");
    fill.type = "button";
    fill.className = "login-fill";
    fill.textContent = "Fill";
    fill.setAttribute("aria-label", `Fill ${login.title}`);
    // fillPage prevents repeated clicks while the automatic fill is pending.
    async function fillPage() {
      fill.disabled = true;
      await fillLogin(login);
      fill.disabled = false;
    }
    fill.addEventListener("click", fillPage);
    row.append(fill);
  }
  const websites = navigableWebsites(login.urls);
  if (websites.length > 0) {
    const [website] = websites;
    if (websites.length === 1 && website !== undefined) {
      const button = createWebsiteButton(website, login.title, false);
      setButtonShortcut(button, actionShortcutLabel("website", mac));
      row.append(button);
    } else {
      const toggle = document.createElement("button");
      toggle.type = "button";
      toggle.className = "website-action";
      toggle.title = "Choose website";
      setButtonShortcut(toggle, actionShortcutLabel("website", mac));
      toggle.setAttribute("aria-label", `Open websites for ${login.title}`);
      toggle.setAttribute("aria-expanded", "false");
      toggle.append(createThemedIcon("external-link"));
      const destinations = document.createElement("div");
      destinations.className = "website-destinations";
      destinations.hidden = true;
      for (const website of websites) {
        destinations.append(createWebsiteButton(website, login.title, true));
      }
      toggle.addEventListener("click", () => {
        destinations.hidden = !destinations.hidden;
        toggle.setAttribute("aria-expanded", String(!destinations.hidden));
      });
      row.append(toggle, destinations);
    }
  }
  row.append(trigger);
  return row;
}

// handleShortcut uses live focus and the open menu to resolve popup actions.
function handleShortcut(event: KeyboardEvent): void {
  focusFirstMatch = false;
  const shortcut = popupShortcut(event, mac);
  const focus = document.activeElement;
  if (!shortcut || !focus || !authorizedViewActive) return;
  if (shortcut === "newLogin") {
    if (newLogin.hidden || newLogin.disabled) return;
    event.preventDefault();
    newLogin.click();
    return;
  }

  const row = (menuTrigger ?? focus).closest(".login-row");
  if (shortcut === "ArrowUp" || shortcut === "ArrowDown") {
    if (menuTrigger || (!row && focus !== searchInput)) return;
    const rows = Array.from(results.querySelectorAll(".login-row"));
    const index = row ? rows.indexOf(row) : -1;
    if (shortcut === "ArrowUp" && index < 0) return;
    const next = index + (shortcut === "ArrowUp" ? -1 : 1);
    if (next === -1) {
      event.preventDefault();
      searchInput.focus();
      return;
    }
    const target = rows[next];
    if (!target && !row) return;
    event.preventDefault();
    const action =
      target?.querySelector<HTMLButtonElement>(".login-fill:enabled") ??
      target?.querySelector<HTMLButtonElement>(".login-actions");
    action?.focus({
      preventScroll: true,
    });
    target?.scrollIntoView({
      block: "nearest",
    });
    return;
  }

  if (
    focus.matches("input, textarea, select") ||
    (focus instanceof HTMLElement && focus.isContentEditable)
  )
    return;
  const login = row && results.contains(row) ? rowLogins.get(row) : undefined;
  if (!row || !login) return;
  if (shortcut === "view" || shortcut === "addWebsite") {
    runLoginAction(login, shortcut, event);
    return;
  }
  if (shortcut === "website") {
    const website = row.querySelector<HTMLButtonElement>(
      ":scope > .website-action",
    );
    if (!website) return;
    event.preventDefault();
    const destinations = row.querySelector<HTMLElement>(
      ".website-destinations",
    );
    closeMenu(!destinations);
    if (destinations) {
      if (destinations.hidden) website.click();
      destinations.querySelector("button")?.focus();
    } else {
      website.click();
    }
    return;
  }
  runCredentialAction(login, shortcut.action, shortcut.field, event);
}

// createThemedIcon selects packaged artwork for both color schemes.
function createThemedIcon(
  name:
    | "plus"
    | "external-link"
    | "globe"
    | "ellipsis-vertical"
    | "user"
    | "otp"
    | SearchVault["icon"],
): HTMLSpanElement {
  const icon = document.createElement("img");
  icon.className = "themed-icon-light";
  icon.alt = "";
  icon.src = `/icons/ui/light/${name}.png`;
  const darkIcon = document.createElement("img");
  darkIcon.className = "themed-icon-dark";
  darkIcon.alt = "";
  darkIcon.src = `/icons/ui/dark/${name}.png`;
  const wrapper = document.createElement("span");
  wrapper.className = "themed-icon";
  wrapper.setAttribute("aria-hidden", "true");
  wrapper.append(icon, darkIcon);
  return wrapper;
}

// createWebsiteButton opens a validated destination and reports failures inline.
function createWebsiteButton(
  website: string,
  title: string,
  showDestination: boolean,
): HTMLButtonElement {
  const button = document.createElement("button");
  button.className = "website-action";
  button.type = "button";
  button.setAttribute("aria-label", `Open website for ${title}: ${website}`);
  button.title = website;
  button.append(createThemedIcon("external-link"));
  if (showDestination) {
    const label = document.createElement("span");
    label.textContent = website;
    button.append(label);
  }
  button.addEventListener("click", async () => {
    clearFeedback();
    try {
      await browser.tabs.create({
        url: website,
        active: true,
      });
    } catch {
      if (button.isConnected) notify("Could not open this website.", "error");
    }
  });
  return button;
}

// renderSearchResult presents the current search and its website and vault notices.
function renderSearchResult(
  result: SearchResult,
  pageOrigin: string | undefined,
): void {
  clearSearchData();
  applyTheme(result.theme);
  const rowVaults = renderVaults(result.vaults);
  const badges = searchBadges(result, searchController.selectedVault);
  if (badges.locked) {
    lockedCount.textContent = badges.locked.label;
    lockedNotice.title = badges.locked.title;
    lockedNotice.hidden = false;
  }
  if (badges.truncated) {
    truncatedNotice.textContent = badges.truncated.label;
    truncatedNotice.title = badges.truncated.title;
    truncatedNotice.hidden = false;
  }
  const groups = groupSearchResults(result, pageOrigin);
  for (const group of groups) {
    const section = document.createElement("section");
    section.className = "login-group";
    if (group.heading) {
      const groupHeading = document.createElement("h2");
      groupHeading.textContent = group.heading;
      section.append(groupHeading);
    }
    const list = document.createElement("ul");
    list.className = "login-list";
    for (const login of group.logins) {
      list.append(createLoginRow(login, rowVaults.get(login.vault_id)));
    }
    section.append(list);
    results.append(section);
  }
  searchStatus.className = unlockButton.hidden ? "info" : "warning";
  searchStatus.textContent =
    searchStatusMessage(
      currentQuery,
      result,
      pageOrigin,
      searchController.selectedVault,
    ) ?? "";
}

const searchController = new PopupSearchController(
  sendSearch,
  () => {
    if (
      !vaultTrigger.hidden &&
      vaultTrigger.value !== searchController.selectedVault
    )
      renderVaults(currentVaults);
    searchStatus.className = "";
    searchStatus.textContent = "Searching logins…";
    searchError.hidden = true;
    retryButton.hidden = true;
  },
  (outcome, current) => {
    const initial = focusFirstMatch;
    focusFirstMatch = false;
    if (outcome.kind === "unavailable") {
      clearSearchData();
      renderSessionState(outcome.state, false);
      return;
    }
    if (outcome.kind === "superseded") {
      clearSearchData();
      leaveAuthorizedView();
      void runCommand({
        type: "session.status",
      });
      return;
    }
    if (!current) {
      return;
    }
    if (outcome.kind === "success") {
      renderSearchResult(outcome.result, pageOrigin);
      // Only origin matches have a Fill button. Enter uses its native activation.
      if (initial && document.activeElement === searchInput) {
        results
          .querySelector<HTMLButtonElement>(".login-fill:enabled")
          ?.focus();
      }
      return;
    }
    clearSearchData();
    if (outcome.kind === "failure") {
      searchStatus.textContent = "Search unavailable";
      searchError.className = failureStyle(outcome.code);
      searchError.textContent = searchFailureMessage(outcome.code);
      searchError.hidden = false;
      retryButton.hidden = false;
      return;
    }
  },
  renderCommunicationFailure,
);

// runCommand serializes explicit commands and rechecks replies overtaken by a disconnect.
async function runCommand(
  message: SessionCommand,
  initialStatusRead = false,
): Promise<void> {
  if (commandInFlight) {
    return;
  }
  commandInFlight = true;
  setCommandsDisabled(true);
  if (message.type === "session.authorize") {
    renderSessionState(
      {
        status: "authorizing",
      },
      true,
    );
  } else if (message.type === "session.disconnect") {
    leaveAuthorizedView();
    connectionView.hidden = false;
    heading.textContent = "Disconnecting from Paw…";
    detail.textContent = "";
    connectionError.hidden = true;
    connectButton.hidden = true;
    checkButton.hidden = true;
    disconnectButton.hidden = true;
  } else if (!initialStatusRead) {
    connectionView.hidden = false;
    heading.textContent = "Checking connection status…";
    detail.textContent = "";
    connectionError.hidden = true;
    connectButton.hidden = true;
    checkButton.hidden = true;
    disconnectButton.hidden = true;
  }
  try {
    statusInvalidated = false;
    let state = await sendCommand(message);
    let failure: unknown;
    if (initialStatusRead) {
      await pageOriginPromise;
      failure = await browser.runtime
        .sendMessage({
          type: "fill.feedback",
          ...pageTarget,
        })
        .catch(() => undefined);
    }
    while (statusInvalidated && state.status === "authorized") {
      if (failure) console.debug("[Paw Fill] feedback_status_invalidated");
      failure = undefined;
      statusInvalidated = false;
      state = await sendCommand({
        type: "session.status",
      });
    }
    renderSessionState(state, false);
    if (state.status === "authorized" && isFillFailure(failure)) {
      focusFirstMatch = false;
      showFillFailure(failure);
    } else if (failure)
      console.debug("[Paw Fill] feedback_unauthorized_or_invalid");
  } catch {
    renderCommunicationFailure();
  } finally {
    commandInFlight = false;
    setCommandsDisabled(false);
  }
}

connectButton.addEventListener("click", () => {
  void runCommand({
    type: "session.authorize",
  });
});
checkButton.addEventListener("click", () => {
  void runCommand({
    type: "session.status",
  });
});
disconnectButton.addEventListener("click", () => {
  void runCommand({
    type: "session.disconnect",
  });
});
// selectVault leaves the active search intact when requesting an unlock.
function selectVault(event: MouseEvent): void {
  if (!(event.currentTarget instanceof HTMLButtonElement)) return;
  clearFeedback();
  const id = event.currentTarget.value;
  closeMenu();
  if (currentVaults.some((vault) => vault.id === id && vault.locked)) {
    void openVault(id);
    return;
  }
  clearSearchData();
  searchController.selectVault(id);
  renderVaults(currentVaults);
}

// unlockOnlyVault uses the same navigation path without a synthetic filter.
function unlockOnlyVault(): void {
  const [vault] = currentVaults;
  if (currentVaults.length === 1 && vault?.locked) void openVault(vault.id);
}

vaultTrigger.addEventListener("click", openVaultMenu);
newLogin.append(createThemedIcon("plus"));
setButtonShortcut(newLogin, actionShortcutLabel("newLogin", mac));
newLogin.addEventListener("click", requestNewLogin);
newLogin.addEventListener("keydown", requestNewLogin);
vaultTrigger.addEventListener("keydown", openVaultMenu);
unlockButton.addEventListener("click", unlockOnlyVault);
searchInput.addEventListener("input", () => {
  focusFirstMatch = false;
  clearFeedback();
  currentQuery = searchInput.value;
  clearSearchData();
  searchController.setQuery(currentQuery);
});
retryButton.addEventListener("click", () => {
  clearFeedback();
  currentQuery = searchInput.value;
  clearSearchData();
  searchController.retry();
});
document.addEventListener("keydown", handleShortcut);

void runCommand(
  {
    type: "session.status",
  },
  true,
);
