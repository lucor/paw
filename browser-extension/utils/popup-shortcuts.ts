// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { CredentialField } from "./browser-protocol.ts";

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
): CredentialField | "ArrowUp" | "ArrowDown" | "website" | undefined {
  if (
    event.defaultPrevented ||
    event.repeat ||
    event.isComposing ||
    event.key === "Process" ||
    event.key === "Unidentified" ||
    event.ctrlKey ||
    event.metaKey ||
    event.shiftKey
  ) {
    return;
  }
  // Firefox reports AltGraph for the macOS Option key.
  if (!(mac && event.altKey) && event.getModifierState("AltGraph")) return;
  if (!event.altKey) {
    if (event.key === "ArrowUp" || event.key === "ArrowDown") return event.key;
    return;
  }

  // Option can produce a symbol or a dead key on macOS. Prefer the
  // logical letter when the keyboard layout supplies one.
  const key =
    mac && !/^[a-z]$/i.test(event.key) ? event.code : event.key.toLowerCase();
  switch (key) {
    case "u":
    case "KeyU":
      return "username";
    case "k":
    case "KeyK":
      return "password";
    case "o":
    case "KeyO":
      return "totp";
    case "g":
    case "KeyG":
      return "website";
  }
}
