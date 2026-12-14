// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { Browser } from "wxt/browser";
import type { AuthorizationSession, SessionState } from "./session.ts";

/**
 * SessionMessage defines the popup's limited internal session commands.
 */
export type SessionMessage =
  | {
      type: "session.status";
    }
  | {
      type: "session.authorize";
    }
  | {
      type: "session.disconnect";
    };

/**
 * isSessionMessage validates the exact shape of a popup session command.
 */
export function isSessionMessage(value: unknown): value is SessionMessage {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return false;
  }
  const keys = Object.keys(value);
  if (keys.length !== 1 || keys[0] !== "type") {
    return false;
  }
  if (!("type" in value)) {
    return false;
  }
  const type = value.type;
  return (
    type === "session.status" ||
    type === "session.authorize" ||
    type === "session.disconnect"
  );
}

/**
 * createSessionMessageHandler returns a synchronous listener for popup session
 * commands. Authorization completion is owned by the session, not this channel.
 */
export function createSessionMessageHandler(
  session: AuthorizationSession,
  extensionID: string,
  popupURL: string,
): (
  message: unknown,
  sender: Browser.runtime.MessageSender,
  sendResponse: (response: SessionState) => void,
) => boolean | undefined {
  return (message, sender, sendResponse) => {
    if (
      sender.id !== extensionID ||
      sender.url !== popupURL ||
      !isSessionMessage(message)
    ) {
      return;
    }

    if (message.type === "session.status") {
      sendResponse(session.getState());
      return;
    }
    if (message.type === "session.disconnect") {
      sendResponse(session.disconnect());
      return;
    }

    void session.authorize().then(
      (state) => {
        try {
          sendResponse(state);
        } catch {
          // A missing response recipient does not change the completed session.
        }
      },
      () => {
        // Authorization state and cleanup do not depend on this response channel.
      },
    );
    return true;
  };
}
