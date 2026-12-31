// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import {
  type CopyRequest,
  decodeResponse,
  isObject,
} from "./browser-protocol.ts";
import { isRequestFailure } from "./session-messages.ts";

/**
 * finishCopy validates the requested field again at the popup boundary and
 * returns only a status for presentation.
 */
export async function finishCopy(
  request: CopyRequest,
  response: unknown,
  clipboard: Pick<Clipboard, "writeText">,
) {
  if (isRequestFailure(response)) {
    switch (response.code) {
      case "login_unavailable":
        return "login_unavailable";
      case "credential_unavailable":
        return "Credential unavailable";
      case "request_in_progress":
        return "Another action is in progress. Try again.";
      case "application_busy":
        return "Paw is busy. Try again.";
      case "authorization_required":
      case "browser_integration_unavailable":
        return "disconnected";
      default:
        return "Could not copy credential";
    }
  }
  if (
    !isObject(response) ||
    Object.keys(response).length !== 2 ||
    !("kind" in response) ||
    response.kind !== "success" ||
    !("result" in response)
  ) {
    return "disconnected";
  }
  const field = request.params.fields[0];
  const decoded = decodeResponse(request, {
    result: response.result,
  });
  if (
    !("result" in decoded) ||
    "authorized" in decoded.result ||
    "opened" in decoded.result ||
    "logins" in decoded.result
  )
    return "disconnected";
  const value = decoded.result[field];
  if (!value) return "disconnected";
  try {
    await clipboard.writeText(value);
    return "copied";
  } catch {
    return "Clipboard write failed";
  }
}
