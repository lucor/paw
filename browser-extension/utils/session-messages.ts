// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import type { Browser } from "wxt/browser";
import {
  ACTION_LOGIN_GET,
  type CopyRequest,
  isObject,
  type LoginAddWebsiteRequest,
  type LoginNewRequest,
  type LoginViewRequest,
  PROTOCOL_ERROR_CODES,
  type SearchRequest,
  type VaultOpenRequest,
  validateRequest,
} from "./browser-protocol.ts";
import type { NativeMessagingErrorCode } from "./native-messaging.ts";
import type {
  AuthorizationSession,
  CopyOutcome,
  NavigationOutcome,
  SearchOutcome,
  SessionState,
} from "./session.ts";

/**
 * SessionMessage defines the popup's limited internal session commands.
 */
export type SessionMessage =
  | {
      type: "login.new";
      params: LoginNewRequest["params"];
    }
  | {
      type: "login.add_website";
      params: LoginAddWebsiteRequest["params"];
    }
  | {
      type: "login.view";
      params: LoginViewRequest["params"];
    }
  | {
      type: "vault.open";
      params: VaultOpenRequest["params"];
    }
  | {
      type: "session.status";
    }
  | {
      type: "session.authorize";
    }
  | {
      type: "session.disconnect";
    }
  | {
      type: "login.copy";
      params: CopyRequest["params"];
    }
  | {
      type: "login.search";
      params: SearchRequest["params"];
    };

// isRequestFailure validates a request failure at the popup boundary.
export function isRequestFailure(value: unknown): value is Extract<
  SearchOutcome,
  {
    kind: "failure";
  }
> {
  return (
    isObject(value) &&
    Object.keys(value).length === 2 &&
    Object.hasOwn(value, "kind") &&
    value.kind === "failure" &&
    Object.hasOwn(value, "code") &&
    (PROTOCOL_ERROR_CODES.some((code) => code === value.code) ||
      isNativeMessagingErrorCode(value.code))
  );
}

// isNativeMessagingErrorCode recognizes local request failure codes.
function isNativeMessagingErrorCode(
  value: unknown,
): value is NativeMessagingErrorCode {
  return (
    value === "invalid_request" ||
    value === "request_in_progress" ||
    value === "disconnected" ||
    value === "timeout" ||
    value === "send_failed" ||
    value === "invalid_response"
  );
}

/**
 * isSessionMessage validates the exact shape of a popup session command.
 */
export function isSessionMessage(value: unknown): value is SessionMessage {
  if (!isObject(value)) {
    return false;
  }
  if (!Object.hasOwn(value, "type")) {
    return false;
  }
  const type = value.type;
  if (type === "login.copy") {
    return (
      Object.keys(value).length === 2 &&
      Object.hasOwn(value, "params") &&
      isObject(value.params) &&
      value.params.mode === "copy" &&
      validateRequest({
        action: ACTION_LOGIN_GET,
        params: value.params,
      })
    );
  }
  if (
    type === "login.search" ||
    type === "vault.open" ||
    type === "login.view" ||
    type === "login.new" ||
    type === "login.add_website"
  ) {
    return (
      Object.keys(value).length === 2 &&
      Object.hasOwn(value, "params") &&
      validateRequest({
        action: type,
        params: value.params,
      })
    );
  }
  const keys = Object.keys(value);
  if (keys.length !== 1 || keys[0] !== "type") {
    return false;
  }
  return (
    type === "session.status" ||
    type === "session.authorize" ||
    type === "session.disconnect"
  );
}

/**
 * createSessionMessageHandler returns a synchronous listener for popup session
 * commands. Authorization and search completion are owned by the session, not
 * this channel.
 */
export function createSessionMessageHandler(
  session: AuthorizationSession,
  extensionID: string,
  popupURL: string,
): (
  message: unknown,
  sender: Browser.runtime.MessageSender,
  sendResponse: (
    response: SessionState | SearchOutcome | CopyOutcome | NavigationOutcome,
  ) => void,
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

    const operation =
      message.type === "session.authorize"
        ? session.authorize()
        : message.type === "vault.open"
          ? session.openVault(message.params)
          : message.type === "login.view"
            ? session.viewLogin(message.params)
            : message.type === "login.add_website"
              ? session.addLoginWebsite(message.params)
              : message.type === "login.new"
                ? session.newLogin(message.params)
                : message.type === "login.copy"
                  ? session.copy(message.params)
                  : session.search(message.params);
    void operation.then(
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
