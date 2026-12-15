// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { browser } from "wxt/browser";
import type {
  LoginSummary,
  SearchRequest,
  SearchResult,
} from "../../utils/browser-protocol.ts";
import {
  isPopupSessionState,
  type PopupSessionState,
  presentSessionState,
} from "../../utils/popup-presentation.ts";
import {
  extractPageOrigin,
  faviconDataURL,
  groupSearchResults,
  isPopupSearchOutcome,
  navigableWebsites,
  searchEmptyMessage,
  searchFailureMessage,
  searchTheme,
} from "../../utils/popup-search.ts";
import { PopupSearchController } from "../../utils/popup-search-controller.ts";
import type { SessionMessage } from "../../utils/session-messages.ts";
import "./style.css";

type SessionCommand = Exclude<
  SessionMessage,
  {
    type: "login.search";
  }
>;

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
const detail = getElement("connection-detail", HTMLElement);
const connectionError = getElement("connection-error", HTMLElement);
const connectButton = getElement("connect-button", HTMLButtonElement);
const checkButton = getElement("check-button", HTMLButtonElement);
const disconnectButton = getElement("disconnect-button", HTMLButtonElement);
const authorizedView = getElement("authorized-view", HTMLElement);
const searchInput = getElement("search-input", HTMLInputElement);
const searchStatus = getElement("search-status", HTMLElement);
const searchError = getElement("search-error", HTMLElement);
const retryButton = getElement("retry-button", HTMLButtonElement);
const lockedNotice = getElement("locked-notice", HTMLElement);
const truncatedNotice = getElement("truncated-notice", HTMLElement);
const results = getElement("results", HTMLElement);

let commandInFlight = false;
let authorizedViewActive = false;
let currentQuery = "";
let pageOrigin: string | undefined;

const pageOriginPromise = Promise.resolve()
  .then(() =>
    browser.tabs.query({
      active: true,
      currentWindow: true,
    }),
  )
  .then((tabs) => {
    pageOrigin = extractPageOrigin(tabs[0]?.url);
    return pageOrigin;
  })
  .catch(() => undefined);

function clearSearchData(): void {
  results.replaceChildren();
  lockedNotice.hidden = true;
  truncatedNotice.hidden = true;
  searchError.hidden = true;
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

function renderCommunicationFailure(): void {
  leaveAuthorizedView();
  heading.textContent = "Connection status unavailable";
  detail.textContent =
    "Check your connection to Paw, then check the status again.";
  connectionError.textContent =
    "Could not communicate with the Paw extension background.";
  connectionError.hidden = false;
  connectButton.hidden = true;
  checkButton.hidden = false;
  disconnectButton.hidden = true;
  setCommandsDisabled(commandInFlight);
}

function enterAuthorizedView(): void {
  if (authorizedViewActive) {
    return;
  }
  authorizedViewActive = true;
  authorizedView.hidden = false;
  connectionError.hidden = true;
  connectionError.textContent = "";
  resetTheme();
  clearSearchData();
  searchInput.focus();
  searchController.enter();
}

function leaveAuthorizedView(): void {
  if (!authorizedViewActive) {
    authorizedView.hidden = true;
    return;
  }
  authorizedViewActive = false;
  searchController.leave();
  searchInput.value = "";
  currentQuery = "";
  searchStatus.textContent = "";
  clearSearchData();
  resetTheme();
  authorizedView.hidden = true;
}

function renderSessionState(
  state: PopupSessionState,
  localCommandInFlight: boolean,
): void {
  const view = presentSessionState(state, localCommandInFlight);
  heading.textContent = view.heading;
  detail.textContent = view.detail;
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

async function sendSearch(query: string) {
  const searchOrigin = await pageOriginPromise;
  const params: SearchRequest["params"] = {};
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

function createLoginRow(login: LoginSummary): HTMLLIElement {
  const row = document.createElement("li");
  row.className = "login-row";
  const iconFrame = document.createElement("span");
  iconFrame.className = "login-icon-frame fallback-visible";
  const lightIcon = document.createElement("img");
  lightIcon.className = "login-icon login-icon-fallback login-icon-light";
  lightIcon.alt = "";
  lightIcon.src = "/icons/lucide/light/globe.png";
  const darkIcon = document.createElement("img");
  darkIcon.className = "login-icon login-icon-fallback login-icon-dark";
  darkIcon.alt = "";
  darkIcon.src = "/icons/lucide/dark/globe.png";
  iconFrame.append(lightIcon, darkIcon);
  if (login.favicon) {
    const favicon = document.createElement("img");
    favicon.className = "login-icon login-favicon";
    favicon.alt = "";
    favicon.addEventListener(
      "load",
      () => iconFrame.classList.remove("fallback-visible"),
      {
        once: true,
      },
    );
    favicon.addEventListener(
      "error",
      () => iconFrame.classList.add("fallback-visible"),
      {
        once: true,
      },
    );
    iconFrame.append(favicon);
    favicon.src = faviconDataURL(login.favicon) ?? "";
  }

  const copy = document.createElement("div");
  copy.className = "login-copy";
  const title = document.createElement("div");
  title.className = "login-title";
  title.textContent = login.title;
  copy.append(title);
  if (login.subtitle) {
    const subtitle = document.createElement("div");
    subtitle.className = "login-subtitle";
    subtitle.textContent = login.subtitle;
    copy.append(subtitle);
  }
  const vault = document.createElement("div");
  vault.className = "login-vault";
  vault.textContent = login.vault_name;
  copy.append(vault);
  row.append(iconFrame, copy);

  const websites = navigableWebsites(login.urls);
  if (websites.length > 0) {
    const actions = document.createElement("div");
    actions.className = "login-website-actions";
    const status = document.createElement("span");
    status.className = "website-action-error";
    status.setAttribute("role", "status");
    status.hidden = true;
    const [website] = websites;
    if (websites.length === 1 && website !== undefined) {
      actions.append(createWebsiteButton(website, login.title, false, status));
    } else {
      const choices = document.createElement("details");
      choices.className = "website-choices";
      const summary = document.createElement("summary");
      summary.setAttribute("aria-label", `Open websites for ${login.title}`);
      summary.append(createExternalLinkIcon());
      choices.append(summary);
      const destinations = document.createElement("div");
      destinations.className = "website-destinations";
      for (const website of websites) {
        destinations.append(
          createWebsiteButton(website, login.title, true, status),
        );
      }
      choices.append(destinations);
      actions.append(choices);
    }
    actions.append(status);
    row.append(actions);
  }
  return row;
}

function createExternalLinkIcon(): HTMLSpanElement {
  const icon = document.createElement("img");
  icon.className = "website-action-icon website-icon-light";
  icon.alt = "";
  icon.src = "/icons/lucide/light/external-link.png";
  const darkIcon = document.createElement("img");
  darkIcon.className = "website-action-icon website-icon-dark";
  darkIcon.alt = "";
  darkIcon.src = "/icons/lucide/dark/external-link.png";
  const wrapper = document.createElement("span");
  wrapper.className = "website-action-icons";
  wrapper.setAttribute("aria-hidden", "true");
  wrapper.append(icon, darkIcon);
  return wrapper;
}

function createWebsiteButton(
  website: string,
  title: string,
  showDestination: boolean,
  status: HTMLSpanElement,
): HTMLButtonElement {
  const button = document.createElement("button");
  button.className = "website-action";
  button.type = "button";
  button.setAttribute("aria-label", `Open website for ${title}: ${website}`);
  button.append(createExternalLinkIcon());
  if (showDestination) {
    const label = document.createElement("span");
    label.textContent = website;
    button.append(label);
  }
  button.addEventListener("click", async () => {
    status.textContent = "";
    status.hidden = true;
    try {
      await browser.tabs.create({
        url: website,
        active: true,
      });
    } catch {
      status.textContent = "Could not open this website.";
      status.hidden = false;
    }
  });
  return button;
}

function renderSearchResult(
  result: SearchResult,
  pageOrigin: string | undefined,
): void {
  clearSearchData();
  applyTheme(result.theme);
  lockedNotice.hidden = !result.has_locked_vaults;
  truncatedNotice.hidden = !result.truncated;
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
      list.append(createLoginRow(login));
    }
    section.append(list);
    results.append(section);
  }
  searchStatus.textContent = searchEmptyMessage(currentQuery, result) ?? "";
}

const searchController = new PopupSearchController(
  sendSearch,
  () => {
    searchStatus.textContent = "Searching logins…";
    searchError.hidden = true;
    retryButton.hidden = true;
  },
  (outcome, current) => {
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
      searchStatus.textContent = "";
      renderSearchResult(outcome.result, pageOrigin);
      return;
    }
    clearSearchData();
    if (outcome.kind === "failure") {
      searchStatus.textContent = "Search unavailable";
      searchError.textContent = searchFailureMessage(outcome.code);
      searchError.hidden = false;
      retryButton.hidden = false;
      return;
    }
  },
  renderCommunicationFailure,
);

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
    heading.textContent = "Disconnecting from Paw…";
    detail.textContent = "";
    connectionError.hidden = true;
    connectButton.hidden = true;
    checkButton.hidden = true;
    disconnectButton.hidden = true;
  } else if (!initialStatusRead) {
    heading.textContent = "Checking connection status…";
    detail.textContent = "";
    connectionError.hidden = true;
    connectButton.hidden = true;
    checkButton.hidden = true;
    disconnectButton.hidden = true;
  }
  try {
    renderSessionState(await sendCommand(message), false);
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
searchInput.addEventListener("input", () => {
  currentQuery = searchInput.value;
  clearSearchData();
  searchController.setQuery(currentQuery);
});
retryButton.addEventListener("click", () => {
  currentQuery = searchInput.value;
  clearSearchData();
  searchController.retry();
});

void runCommand(
  {
    type: "session.status",
  },
  true,
);
