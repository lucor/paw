// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { CREDENTIAL_FIELDS, type CredentialField } from "./browser-protocol.ts";

// CredentialAction is an explicit choice to copy or fill one credential field.
export type CredentialAction = "Copy" | "Fill";

// credentialLetters keeps key recognition and menu labels in agreement.
const credentialLetters = {
  username: "U",
  password: "P",
  totp: "O",
};

// credentialShortcutLabel returns the shortcut with its standard modifier names.
export function credentialShortcutLabel(
  action: CredentialAction,
  field: CredentialField,
  mac: boolean,
): string {
  const modifier = action === "Fill" ? "Shift" : mac ? "Control" : "Alt";
  return `${modifier}+${credentialLetters[field]}`;
}

// ShortcutEvent contains the keyboard properties needed to recognize a shortcut.
export type ShortcutEvent = Pick<
  KeyboardEvent,
  | "altKey"
  | "code"
  | "ctrlKey"
  | "defaultPrevented"
  | "getModifierState"
  | "isComposing"
  | "key"
  | "metaKey"
  | "repeat"
  | "shiftKey"
>;

// popupShortcut returns the action for an unambiguous popup shortcut.
export function popupShortcut(
  event: ShortcutEvent,
  mac: boolean,
):
  | {
      action: CredentialAction;
      field: CredentialField;
    }
  | "ArrowUp"
  | "ArrowDown"
  | "website"
  | undefined {
  if (
    event.defaultPrevented ||
    event.repeat ||
    event.isComposing ||
    event.key === "Process" ||
    event.key === "Unidentified" ||
    event.metaKey ||
    (event.ctrlKey && (!mac || event.altKey || event.shiftKey)) ||
    (event.altKey && event.shiftKey)
  ) {
    return;
  }
  // Firefox reports AltGraph for the macOS Option key.
  if (!(mac && event.altKey) && event.getModifierState("AltGraph")) return;
  if (!event.ctrlKey && !event.altKey && !event.shiftKey) {
    if (event.key === "ArrowUp" || event.key === "ArrowDown") return event.key;
    return;
  }

  const key = event.key.toUpperCase();
  if (event.altKey) {
    if (key === "G") return "website";
    // Option+G can produce a symbol. Respect remapped letters on other layouts.
    if (mac) {
      if (event.code === "KeyG" && !/^[a-z]$/i.test(event.key))
        return "website";
      return;
    }
  }
  for (const field of CREDENTIAL_FIELDS) {
    if (key === credentialLetters[field]) {
      return {
        action: event.shiftKey ? "Fill" : "Copy",
        field,
      };
    }
  }
}
