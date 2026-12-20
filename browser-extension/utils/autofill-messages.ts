// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { Browser } from "wxt/browser";
import {
  ACTION_LOGIN_GET,
  type FillRequest,
  validateRequest,
} from "./browser-protocol.ts";

/** FillCommand contains the login the user chose and the tab details the popup saved. */
export type FillCommand = {
  type: "login.fill";
  tabId: number;
  windowId: number;
  url: string;
  vault_id: string;
  item_id: string;
};

/** isFillCommand checks the popup message. The background also checks who sent it and which tab it names. */
export function isFillCommand(
  message: Record<string, unknown>,
): message is FillCommand {
  return (
    message.type === "login.fill" &&
    Object.keys(message).length === 6 &&
    Number.isSafeInteger(message.tabId) &&
    Number.isSafeInteger(message.windowId) &&
    typeof message.url === "string" &&
    typeof message.vault_id === "string" &&
    message.vault_id.length > 0 &&
    typeof message.item_id === "string" &&
    message.item_id.length > 0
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

/** isTargetDocument checks the browser's sender details against the tab, frame, URL and origin. */
export function isTargetDocument(
  sender: Browser.runtime.MessageSender,
  target: FillCommand,
  origin: string,
): boolean {
  const { tab } = sender;
  return (
    sender.frameId === 0 &&
    tab?.id === target.tabId &&
    tab.active &&
    tab.windowId === target.windowId &&
    tab.url === target.url &&
    sender.url === target.url &&
    sender.origin === origin &&
    (sender.documentLifecycle === undefined ||
      sender.documentLifecycle === "active")
  );
}

/**
 * buildFillParams joins the requested fields with the login the user chose.
 * Paw checks the HTTPS origin. The full URL stays in the extension.
 */
export function buildFillParams(
  target: FillCommand,
  origin: string,
  fields: unknown,
): FillRequest["params"] | undefined {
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
