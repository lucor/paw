// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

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
  heading: string;
  detail: string;
  error?: string;
  showConnect: boolean;
  showCheckStatus: boolean;
  showDisconnect: boolean;
};

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/**
 * isPopupSessionState validates a response from the extension background.
 */
export function isPopupSessionState(
  value: unknown,
): value is PopupSessionState {
  if (!isRecord(value) || typeof value.status !== "string") {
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
  if (!isRecord(value.failure)) {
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
        return "Paw’s browser integration is unavailable. Check the integration setting in Paw, then try again.";
      case "no_eligible_unlocked_vault":
        return "Unlock an eligible vault in Paw, then try connecting again.";
      case "authorization_denied":
        return "Access was denied. Connect again and approve the request in Paw.";
      case "authorization_cancelled":
        return "The authorization request was cancelled. Connect again when you’re ready.";
      case "authorization_timeout":
      case "request_timeout":
        return "Paw did not respond in time. Try connecting again.";
      case "authorization_required":
        return "Paw needs you to connect again before searching logins.";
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
      return "The native connection to Paw failed. Check Paw’s browser integration, then try again.";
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
        detail: "Respond to the consent dialog in Paw to finish connecting.",
        showConnect: false,
        showCheckStatus: !localCommandInFlight,
        showDisconnect: false,
      };
    case "authorized":
      return {
        heading: "Connected to Paw",
        detail: "",
        showConnect: false,
        showCheckStatus: false,
        showDisconnect: true,
      };
  }
}
