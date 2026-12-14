// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { browser } from "wxt/browser";
import {
  isPopupSessionState,
  type PopupSessionState,
  presentSessionState,
} from "../../utils/popup-presentation.ts";
import type { SessionMessage } from "../../utils/session-messages.ts";
import "./style.css";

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
const error = getElement("connection-error", HTMLElement);
const connectButton = getElement("connect-button", HTMLButtonElement);
const checkButton = getElement("check-button", HTMLButtonElement);
const disconnectButton = getElement("disconnect-button", HTMLButtonElement);

let commandInFlight = false;

function render(state: PopupSessionState, localCommandInFlight: boolean): void {
  const view = presentSessionState(state, localCommandInFlight);
  heading.textContent = view.heading;
  detail.textContent = view.detail;
  error.textContent = view.error ?? "";
  error.hidden = view.error === undefined;
  connectButton.hidden = !view.showConnect;
  checkButton.hidden = !view.showCheckStatus;
  disconnectButton.hidden = !view.showDisconnect;
  setCommandsDisabled(localCommandInFlight);
}

function renderCommunicationFailure(): void {
  heading.textContent = "Connection status unavailable";
  detail.textContent =
    "Check your connection to Paw, then check the status again.";
  error.textContent =
    "Could not communicate with the Paw extension background.";
  error.hidden = false;
  connectButton.hidden = true;
  checkButton.hidden = false;
  disconnectButton.hidden = true;
  setCommandsDisabled(commandInFlight);
}

function setCommandsDisabled(disabled: boolean): void {
  connectButton.disabled = disabled;
  checkButton.disabled = disabled;
  disconnectButton.disabled = disabled;
}

async function send(message: SessionMessage): Promise<PopupSessionState> {
  const response: unknown = await browser.runtime.sendMessage(message);
  if (!isPopupSessionState(response)) {
    throw new Error("invalid session response");
  }
  return response;
}

async function runCommand(
  message: SessionMessage,
  initialStatusRead = false,
): Promise<void> {
  if (commandInFlight) {
    return;
  }
  commandInFlight = true;
  setCommandsDisabled(true);
  if (message.type === "session.authorize") {
    render(
      {
        status: "authorizing",
      },
      true,
    );
  } else if (message.type === "session.disconnect") {
    heading.textContent = "Disconnecting from Paw…";
    detail.textContent = "";
    error.hidden = true;
    connectButton.hidden = true;
    checkButton.hidden = true;
    disconnectButton.hidden = true;
  } else if (!initialStatusRead) {
    heading.textContent = "Checking connection status…";
    detail.textContent = "";
    error.hidden = true;
    connectButton.hidden = true;
    checkButton.hidden = true;
    disconnectButton.hidden = true;
  }

  try {
    render(await send(message), false);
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

void runCommand(
  {
    type: "session.status",
  },
  true,
);
