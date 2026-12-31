// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { CREDENTIAL_FIELDS, type CredentialField } from "./browser-protocol.ts";

// CredentialAction is an explicit choice to copy or fill one credential field.
export type CredentialAction = "Copy" | "Fill";

// credentialLetters keeps key recognition and menu labels in agreement.
const credentialLetters = {
  username: "U",
  password: "P",
  totp: "O",
};

// actionLetters pairs each non-field action with its menu or button shortcut.
const actionLetters = {
  website: "G",
  newLogin: "C",
  view: "V",
  addWebsite: "A",
};

// PopupAction identifies shortcuts that do not select a credential field.
type PopupAction = keyof typeof actionLetters;

// actionShortcutLabel uses the physical Control key on macOS.
export function actionShortcutLabel(action: PopupAction, mac: boolean): string {
  return `${mac ? "Control" : "Alt"}+${actionLetters[action]}`;
}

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
  | PopupAction
  | undefined {
  if (
    event.defaultPrevented ||
    event.repeat ||
    event.isComposing ||
    event.key === "Process" ||
    event.key === "Unidentified" ||
    event.metaKey ||
    event.getModifierState("AltGraph") ||
    (mac ? event.altKey : event.ctrlKey) ||
    (event.shiftKey && (event.ctrlKey || event.altKey))
  ) {
    return;
  }
  if (!event.ctrlKey && !event.altKey && !event.shiftKey) {
    if (event.key === "ArrowUp" || event.key === "ArrowDown") return event.key;
    return;
  }

  const key = event.key.toUpperCase();
  if (!event.shiftKey) {
    for (const action of Object.keys(actionLetters) as PopupAction[]) {
      if (key === actionLetters[action]) return action;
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
