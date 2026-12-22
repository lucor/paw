// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import {
  isSearchResult,
  type LoginSummary,
  PROTOCOL_ERROR_CODES,
  type SearchResult,
  type SearchVault,
} from "./browser-protocol.ts";
import type { NativeMessagingErrorCode } from "./native-messaging.ts";
import { isPopupSessionState } from "./popup-presentation.ts";
import type { SearchOutcome } from "./session.ts";

/**
 * SearchGroup represents an ordered group of login summaries for display.
 */
export type SearchGroup = {
  heading?: string;
  logins: LoginSummary[];
};

/**
 * navigableWebsites filters stored destinations to absolute HTTP(S) URLs.
 */
export function navigableWebsites(urls: readonly string[]): string[] {
  return urls.filter((value) => {
    try {
      const url = new URL(value);
      return (
        (url.protocol === "https:" || url.protocol === "http:") &&
        url.hostname.length > 0 &&
        url.username.length === 0 &&
        url.password.length === 0
      );
    } catch {
      return false;
    }
  });
}

/**
 * extractPageOrigin returns only a valid HTTPS origin from an active tab URL.
 */
export function extractPageOrigin(value: unknown): string | undefined {
  if (typeof value !== "string") {
    return undefined;
  }
  try {
    const url = new URL(value);
    if (url.protocol !== "https:" || !url.hostname) {
      return undefined;
    }
    return url.origin;
  } catch {
    return undefined;
  }
}

/**
 * isPopupSearchOutcome validates every search response before presentation.
 */
export function isPopupSearchOutcome(value: unknown): value is SearchOutcome {
  if (!isRecord(value)) {
    return false;
  }
  const outcome = value;
  if (outcome.kind === "success") {
    return (
      Object.keys(outcome).length === 2 &&
      Object.hasOwn(outcome, "result") &&
      isSearchResult(outcome.result)
    );
  }
  if (outcome.kind === "unavailable") {
    return (
      Object.keys(outcome).length === 2 &&
      Object.hasOwn(outcome, "state") &&
      isPopupSessionState(outcome.state)
    );
  }
  if (outcome.kind === "failure") {
    return (
      Object.keys(outcome).length === 2 &&
      Object.hasOwn(outcome, "code") &&
      (PROTOCOL_ERROR_CODES.some((code) => code === outcome.code) ||
        isNativeMessagingErrorCode(outcome.code))
    );
  }
  return outcome.kind === "superseded" && Object.keys(outcome).length === 1;
}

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
 * isRecord reports whether a value has an object shape suitable for checks.
 */
function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

// allVaults represents the aggregate option in the vault selector.
const allVaults: SearchVault = {
  id: "",
  name: "All vaults",
  icon: "vault",
  color: "none",
  locked: false,
};

/**
 * vaultPresentation orders selector options by lock state and resolves the
 * header for the active filter. Only unlocked vaults can label login rows.
 */
export function vaultPresentation(catalog: SearchVault[], selected: string) {
  const vaults = catalog.filter((vault) => !vault.locked);
  const showAllVaults = catalog.length > 1;
  const options = showAllVaults
    ? [
        allVaults,
        ...vaults,
        ...catalog.filter((vault) => vault.locked),
      ]
    : [];
  const header = showAllVaults
    ? (vaults.find((vault) => vault.id === selected) ?? allVaults)
    : catalog[0];
  const rows = new Map<string, SearchVault>();
  if (header === allVaults && vaults.length > 1) {
    for (const vault of vaults) rows.set(vault.id, vault);
  }
  return {
    header,
    options,
    rows,
  };
}

/**
 * groupSearchResults groups contextual matches without changing Paw order.
 */
export function groupSearchResults(
  result: SearchResult,
  pageOrigin: string | undefined,
): SearchGroup[] {
  if (!pageOrigin) {
    return result.logins.length === 0
      ? []
      : [
          {
            logins: result.logins,
          },
        ];
  }
  const matching = result.logins.filter((login) => login.matches_origin);
  const other = result.logins.filter((login) => !login.matches_origin);
  const groups: SearchGroup[] = [];
  if (matching.length > 0) {
    groups.push({
      heading: "For this website",
      logins: matching,
    });
  }
  if (other.length > 0) {
    groups.push({
      ...(matching.length > 0
        ? {
            heading: "Other logins",
          }
        : {}),
      logins: other,
    });
  }
  return groups;
}

/**
 * faviconDataURL returns a safe image data URL for a validated favicon.
 */
export function faviconDataURL(
  favicon: LoginSummary["favicon"],
): string | undefined {
  if (!favicon) {
    return undefined;
  }
  const mimeType = favicon.format === "png" ? "image/png" : "image/svg+xml";
  return `data:${mimeType};base64,${favicon.data}`;
}

/**
 * searchEmptyMessage returns empty-result guidance, including how to access a
 * sole locked vault.
 */
export function searchEmptyMessage(
  query: string,
  result: SearchResult,
): string | undefined {
  if (result.logins.length > 0) {
    return undefined;
  }
  if (result.vaults.length === 1 && result.vaults[0]?.locked) {
    return "This vault is locked. Unlock it in Paw.";
  }
  return query.length > 0 ? "No matching logins." : "No logins available.";
}

/**
 * searchFailureMessage maps stable codes to concise, safe retry guidance.
 */
export function searchFailureMessage(code: string): string {
  switch (code) {
    case "request_in_progress":
      return "Paw is busy with another request. Try again in a moment.";
    case "timeout":
    case "request_timeout":
      return "Paw did not respond in time. Try the search again.";
    case "invalid_request":
      return "Paw could not process this search. Try again.";
    case "response_too_large":
      return "Too many results to display. Refine your search and try again.";
    default:
      return "Could not search logins. Try again.";
  }
}

/**
 * searchTheme returns an explicit preference or the system fallback.
 */
export function searchTheme(theme: string): "light" | "dark" | "system" {
  return theme === "light" || theme === "dark" ? theme : "system";
}
