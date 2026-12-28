// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import {
  isObject,
  isSearchResult,
  type LoginNewRequest,
  type LoginSummary,
  type SearchResult,
  type SearchVault,
  validateOutgoingRequest,
} from "./browser-protocol.ts";
import { isPopupSessionState } from "./popup-presentation.ts";
import type { SearchOutcome } from "./session.ts";
import { isRequestFailure } from "./session-messages.ts";

/**
 * SearchGroup represents an ordered group of login summaries for display.
 */
export type SearchGroup = {
  heading?: string;
  logins: LoginSummary[];
};

// navigableWebsites checks that exported destinations parse as HTTPS URLs without credentials.
export function navigableWebsites(urls: readonly string[]): string[] {
  return urls.filter((value) => {
    try {
      const url = new URL(value);
      return (
        url.protocol === "https:" &&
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

// newLoginRequest keeps optional page defaults within the native request limits.
export function newLoginRequest(
  vaultID: string,
  origin?: string,
  title?: string,
): LoginNewRequest {
  const params: LoginNewRequest["params"] = {
    vault_id: vaultID,
  };
  const request: LoginNewRequest = {
    action: "login.new",
    params,
  };
  if (origin) {
    params.url = origin;
    if (title?.trim()) {
      params.title = title;
      if (!validateOutgoingRequest(request)) delete params.title;
    }
  }
  return request;
}

/**
 * isPopupSearchOutcome validates every search response before presentation.
 */
export function isPopupSearchOutcome(value: unknown): value is SearchOutcome {
  if (!isObject(value)) {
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
    return isRequestFailure(outcome);
  }
  return outcome.kind === "superseded" && Object.keys(outcome).length === 1;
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
 * originMatches checks whether the available matches are complete. Go's
 * searchBrowser sorts matches first and EncodeSearch keeps a prefix under
 * both limits. Any unrelated row proves that no match was cut off.
 */
export function originMatches({ logins, truncated }: SearchResult) {
  const matches = logins.filter((login) => login.matches_origin);
  return {
    matches,
    mayBeIncomplete: truncated && matches.length === logins.length,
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
  const { matches: matching } = originMatches(result);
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
 * searchBadges describes the returned catalog and result prefix. Paw does
 * not report a total, so a truncated count is only a lower bound.
 */
export function searchBadges(result: SearchResult, selectedVault: string) {
  const locked = result.vaults.filter((vault) => vault.locked).length;
  const count = result.logins.length;
  return {
    locked:
      result.vaults.length > 1 && !selectedVault && locked > 0
        ? {
            label: `${locked} locked`,
            title:
              locked === 1
                ? "1 vault is locked. Unlock it in Paw to access its logins."
                : `${locked} vaults are locked. Unlock them in Paw to access their logins.`,
          }
        : undefined,
    truncated: result.truncated
      ? {
          label: count ? `${count}+ results` : "More results",
          title: count
            ? `Showing the first ${count} ${count === 1 ? "login" : "logins"}. Refine your search.`
            : "More results are available. Refine your search.",
        }
      : undefined,
  };
}

/**
 * searchStatusMessage describes website matches for unfiltered searches and
 * preserves the dedicated guidance for a sole locked vault.
 */
export function searchStatusMessage(
  query: string,
  result: SearchResult,
  pageOrigin?: string,
  selectedVault = "",
): string | undefined {
  if (result.vaults.length === 1 && result.vaults[0]?.locked) {
    return "This vault is locked. Unlock it in Paw.";
  }
  if (pageOrigin && !query && !selectedVault) {
    const { matches, mayBeIncomplete } = originMatches(result);
    console.debug(
      "[Paw Fill] popup_matches_incomplete",
      matches.length,
      mayBeIncomplete,
    );
    if (matches.length >= 2) return "Multiple logins found. Choose one.";
    return matches.length === 0 && !mayBeIncomplete
      ? "No available login for this website."
      : undefined;
  }
  if (result.logins.length > 0) return undefined;
  return query.length > 0 ? "No matching logins." : "No logins available.";
}

/**
 * searchFailureMessage maps stable codes to concise, safe retry guidance.
 */
export function searchFailureMessage(code: string): string {
  switch (code) {
    case "request_in_progress":
      return "Another action is in progress. Try again.";
    case "application_busy":
      return "Paw is busy. Try again.";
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
