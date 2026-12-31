// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { isObject } from "./browser-protocol.ts";
import type { SessionState } from "./session.ts";

type PopupDisconnectedState = Extract<
  SessionState,
  {
    status: "disconnected";
  }
>;

/**
 * PopupSessionState accepts future failure codes so the popup can show a safe
 * fallback while preserving the existing session state contract.
 */
export type PopupSessionState =
  | Exclude<SessionState, PopupDisconnectedState>
  | {
      status: "disconnected";
      failure?: {
        kind: "backend" | "transport";
        code: string;
      };
    };

/**
 * PopupPresentation defines the visible copy and actions for a session state.
 */
export type PopupPresentation = {
  heading?: string;
  detail: string;
  error?: string;
  showConnect: boolean;
  showCheckStatus: boolean;
  showDisconnect: boolean;
};

/**
 * isPopupSessionState validates a response from the extension background.
 */
export function isPopupSessionState(
  value: unknown,
): value is PopupSessionState {
  if (!isObject(value) || typeof value.status !== "string") {
    return false;
  }
  if (value.status === "authorizing" || value.status === "authorized") {
    return Object.keys(value).length === 1;
  }
  if (value.status !== "disconnected") {
    return false;
  }
  const keys = Object.keys(value);
  if (keys.some((key) => key !== "status" && key !== "failure")) {
    return false;
  }
  if (!("failure" in value)) {
    return true;
  }
  if (!isObject(value.failure)) {
    return false;
  }
  const failureKeys = Object.keys(value.failure);
  return (
    failureKeys.length === 2 &&
    failureKeys.includes("kind") &&
    failureKeys.includes("code") &&
    (value.failure.kind === "backend" || value.failure.kind === "transport") &&
    typeof value.failure.code === "string"
  );
}

// failureMessage maps session failure codes to safe recovery guidance.
function failureMessage(
  failure:
    | NonNullable<PopupDisconnectedState["failure"]>
    | {
        kind: "backend" | "transport";
        code: string;
      },
): string {
  if (failure.kind === "backend") {
    switch (failure.code) {
      case "browser_integration_unavailable":
        return "Open Paw and try again. If it’s already open, check Browser integration in your vault settings.";
      case "no_eligible_unlocked_vault":
        return "In Paw, unlock a vault with Browser integration enabled, then select Connect.";
      case "authorization_denied":
        return "Access denied. Select Connect to request access again.";
      case "authorization_cancelled":
        return "The authorization request was cancelled. Connect again when you’re ready.";
      case "authorization_timeout":
      case "request_timeout":
        return "Paw did not respond in time. Try connecting again.";
      case "authorization_required":
        return "Your connection to Paw ended. Select Connect to continue.";
      case "application_busy":
        return "Paw is busy. Wait a moment, then try again.";
      default:
        return "Paw could not complete the request. Try connecting again.";
    }
  }

  switch (failure.code) {
    case "timeout":
      return "The connection to Paw timed out. Try connecting again.";
    case "disconnected":
      return "The connection to Paw closed. Connect again to retry.";
    case "connection_failed":
    case "send_failed":
      return "Could not communicate with Paw. Make sure it’s open, then try again.";
    default:
      return "Paw could not complete the request. Try connecting again.";
  }
}

/**
 * presentSessionState returns concise popup content for the current state.
 */
export function presentSessionState(
  state: PopupSessionState,
  localCommandInFlight: boolean,
): PopupPresentation {
  switch (state.status) {
    case "disconnected":
      return {
        heading: "Not connected to Paw",
        detail: "",
        ...(state.failure
          ? {
              error: failureMessage(state.failure),
            }
          : {}),
        showConnect: true,
        showCheckStatus: false,
        showDisconnect: false,
      };
    case "authorizing":
      return {
        heading: "Confirm access in Paw",
        detail: "Choose Allow or Deny in Paw.",
        showConnect: false,
        showCheckStatus: !localCommandInFlight,
        showDisconnect: false,
      };
    case "authorized":
      return {
        detail: "",
        showConnect: false,
        showCheckStatus: false,
        showDisconnect: true,
      };
  }
}
