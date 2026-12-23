// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { CREDENTIAL_FIELDS, type CredentialField } from "./browser-protocol.ts";

// CredentialAction is an explicit choice to copy or fill one credential field.
export type CredentialAction = "Copy" | "Fill";

// credentialLetters keeps key recognition and menu labels in agreement.
const credentialLetters = {
  username: "U",
  password: "K",
  totp: "O",
};

// credentialShortcutLabel returns the shortcut with its standard modifier names.
export function credentialShortcutLabel(
  action: CredentialAction,
  field: CredentialField,
): string {
  return `Alt${action === "Fill" ? "+Shift" : ""}+${credentialLetters[field]}`;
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
    event.ctrlKey ||
    event.metaKey
  ) {
    return;
  }
  // Firefox reports AltGraph for the macOS Option key.
  if (!(mac && event.altKey) && event.getModifierState("AltGraph")) return;
  if (!event.altKey) {
    if (
      !event.shiftKey &&
      (event.key === "ArrowUp" || event.key === "ArrowDown")
    )
      return event.key;
    return;
  }

  // Option can produce a symbol or a dead key on macOS. Prefer the
  // logical letter when the layout supplies one and use the physical Key code
  // for Option and Option+Shift when it does not.
  const key =
    mac && !/^[a-z]$/i.test(event.key) && /^Key[A-Z]$/.test(event.code)
      ? event.code.slice(3)
      : event.key.toUpperCase();
  if (key === "G" && !event.shiftKey) return "website";
  for (const field of CREDENTIAL_FIELDS) {
    if (key === credentialLetters[field]) {
      return {
        action: event.shiftKey ? "Fill" : "Copy",
        field,
      };
    }
  }
}
