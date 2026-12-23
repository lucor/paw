// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { Browser } from "wxt/browser";
import {
  ACTION_LOGIN_GET,
  type CredentialField,
  type FillRequest,
  isCredentialField,
  validateRequest,
} from "./browser-protocol.ts";

// fillFailures lists the only failures that may be shown in the authorized popup.
const fillFailures = [
  "unrecognized",
  "unsafe",
  "partial",
  "write_failed",
  "credential_unavailable",
  "request_in_progress",
  "application_busy",
  "failed",
] as const;

// FillFailure carries no page content or native error detail.
export type FillFailure = (typeof fillFailures)[number];

// FillOutcome distinguishes presentation from cancellation and account selection.
export type FillOutcome =
  FillFailure | "filled" | "cancelled" | "selection" | "disconnected";

// DocumentOutcome leaves the reason for denied redemption with the background.
export type DocumentOutcome =
  | "filled"
  | "cancelled"
  | "denied"
  | "unrecognized"
  | "unsafe"
  | "partial"
  | "write_failed"
  | "failed";

// isFillFailure validates feedback received from the background.
export function isFillFailure(value: unknown): value is FillFailure {
  return fillFailures.some((code) => value === code);
}

// FillTarget identifies the original tab before account selection.
export type FillTarget = {
  tabId: number;
  windowId: number;
  url: string;
};

// FillCommand adds the selected login and optional manual field to the fill target.
export type FillCommand = FillTarget & {
  type: "login.fill";
  vault_id: string;
  item_id: string;
  field?: CredentialField;
};

// isFillCommand checks the popup message before the background verifies its sender and tab.
export function isFillCommand(
  message: Record<string, unknown>,
): message is FillCommand {
  return (
    message.type === "login.fill" &&
    hasOptionalFillField(message, 6) &&
    Number.isSafeInteger(message.tabId) &&
    Number.isSafeInteger(message.windowId) &&
    typeof message.url === "string" &&
    typeof message.vault_id === "string" &&
    message.vault_id.length > 0 &&
    typeof message.item_id === "string" &&
    message.item_id.length > 0
  );
}

// hasOptionalFillField permits one additional property containing a known credential field.
export function hasOptionalFillField(
  message: Record<string, unknown>,
  requiredKeys: number,
) {
  const manual = Object.hasOwn(message, "field");
  return (
    Object.keys(message).length === requiredKeys + Number(manual) &&
    (!manual || isCredentialField(message.field))
  );
}

/** isCredentialRequest checks which properties are present. Later checks verify the ID and field list. */
export function isCredentialRequest(message: Record<string, unknown>) {
  return (
    message.type === "fill.credentials" &&
    Object.keys(message).length === 3 &&
    Object.hasOwn(message, "fields") &&
    Object.hasOwn(message, "id")
  );
}

/**
 * isTargetDocument binds redemption to the top frame, active tab, window,
 * full tab URL and exact origin. During multi-step sign-in, sender.url can
 * report a different fragment even when the tab and document URLs match.
 */
export function isTargetDocument(
  sender: Browser.runtime.MessageSender,
  target: FillTarget,
  origin: string,
): boolean {
  const { tab } = sender;
  const checks = {
    frame_match: sender.frameId === 0,
    tab_id_match: tab?.id === target.tabId,
    tab_active: Boolean(tab?.active),
    window_id_match: tab?.windowId === target.windowId,
    tab_url_match: tab?.url === target.url,
    origin_match: sender.origin === origin,
    document_lifecycle_valid:
      sender.documentLifecycle === undefined ||
      sender.documentLifecycle === "active",
  };
  const valid = Object.values(checks).every(Boolean);
  const senderURLMatch = sender.url === target.url;
  if (!valid || !senderURLMatch) {
    console.debug(
      valid ? "[Paw Fill] sender_url_info" : "[Paw Fill] sender_mismatch",
      {
        ...checks,
        sender_url_match: senderURLMatch,
        ...(!senderURLMatch
          ? {
              urls: compareSenderURLs(target.url, sender.url, tab?.url),
            }
          : {}),
      },
    );
  }
  return valid;
}

// compareSenderURLs compares original components but returns only redacted summaries and flags.
function compareSenderURLs(
  targetURL: string,
  senderURL?: string,
  tabURL?: string,
) {
  // parse excludes opaque URLs whose pathname can contain arbitrary page data.
  function parse(value?: string) {
    if (!value) return null;
    try {
      const url = new URL(value);
      return url.protocol === "https:" || url.protocol === "http:" ? url : null;
    } catch {
      return null;
    }
  }

  // summary omits user information, query values and fragment contents.
  function summary(url: URL | null) {
    if (!url) return null;
    return {
      origin: url.origin,
      pathname: url.pathname,
      query_names: Array.from(url.searchParams.keys()),
      has_fragment: url.href.includes("#"),
    };
  }

  const target = parse(targetURL);
  const sender = parse(senderURL);
  return {
    target: summary(target),
    sender: summary(sender),
    tab: summary(parse(tabURL)),
    matches: target &&
      sender && {
        origin: target.origin === sender.origin,
        pathname: target.pathname === sender.pathname,
        search: target.search === sender.search,
        hash: target.hash === sender.hash,
      },
  };
}

/**
 * buildFillParams binds credential retrieval to the selected login and manual
 * field, if any. Paw checks the HTTPS origin. The full URL stays in the extension.
 */
export function buildFillParams(
  target: FillCommand,
  origin: string,
  fields: unknown,
): FillRequest["params"] | undefined {
  if (
    target.field !== undefined &&
    (!Array.isArray(fields) ||
      fields.length !== 1 ||
      fields[0] !== target.field)
  )
    return;
  const request = {
    action: ACTION_LOGIN_GET,
    params: {
      mode: "fill",
      vault_id: target.vault_id,
      item_id: target.item_id,
      url: origin,
      fields,
    },
  };
  if (validateRequest(request) && request.params.mode === "fill") {
    return request.params;
  }
}

// FillStart delivers the operation and optional manual field to the newly installed listener.
export type FillStart = {
  type: "fill.start";
  instanceId: string;
  id: string;
  url: string;
  origin: string;
  expires: number;
  field?: CredentialField;
};

// isFillId accepts only canonical version 4 UUIDs generated by randomUUID.
export function isFillId(value: unknown): value is string {
  return (
    typeof value === "string" &&
    /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(
      value,
    )
  );
}
