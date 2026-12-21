// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

import { expect, test } from "bun:test";
import { popupShortcut, type ShortcutEvent } from "./popup-shortcuts.ts";

// keydown builds a keyboard event with only the requested properties changed.
function keydown(overrides: Partial<ShortcutEvent>): ShortcutEvent {
  return {
    key: "",
    code: "",
    altKey: false,
    ctrlKey: false,
    metaKey: false,
    shiftKey: false,
    repeat: false,
    isComposing: false,
    defaultPrevented: false,
    // getModifierState reports no active modifier by default.
    getModifierState: () => false,
    ...overrides,
  };
}

test("recognizes plain arrows and Alt with each shortcut letter", () => {
  expect(
    popupShortcut(
      keydown({
        key: "ArrowUp",
      }),
      false,
    ),
  ).toBe("ArrowUp");
  expect(
    popupShortcut(
      keydown({
        key: "ArrowDown",
      }),
      false,
    ),
  ).toBe("ArrowDown");
  for (const [key, field] of [
    [
      "u",
      "username",
    ],
    [
      "k",
      "password",
    ],
    [
      "o",
      "totp",
    ],
    [
      "g",
      "website",
    ],
  ] as const) {
    expect(
      popupShortcut(
        keydown({
          key,
          altKey: true,
        }),
        false,
      ),
    ).toBe(field);
    expect(
      popupShortcut(
        keydown({
          key,
        }),
        false,
      ),
    ).toBeUndefined();
  }
});

test("recognizes macOS Option symbols and dead keys and prefers logical letters", () => {
  for (const [key, code, field] of [
    [
      "Dead",
      "KeyU",
      "username",
    ],
    [
      "˚",
      "KeyK",
      "password",
    ],
    [
      "ø",
      "KeyO",
      "totp",
    ],
    [
      "©",
      "KeyG",
      "website",
    ],
  ] as const) {
    const event = keydown({
      key,
      code,
      altKey: true,
    });
    expect(popupShortcut(event, true)).toBe(field);
    expect(popupShortcut(event, false)).toBeUndefined();
    expect(
      popupShortcut(
        keydown({
          ...event,
          // getModifierState reports Option as AltGraph in Firefox.
          getModifierState: (modifier) => modifier === "AltGraph",
        }),
        true,
      ),
    ).toBe(field);
  }
  const remapped = keydown({
    key: "k",
    code: "KeyU",
    altKey: true,
  });
  expect(popupShortcut(remapped, true)).toBe("password");
});

test("ignores repeats, composition, handled events and extra modifiers", () => {
  for (const init of [
    {
      repeat: true,
    },
    {
      isComposing: true,
    },
    {
      shiftKey: true,
    },
    {
      ctrlKey: true,
    },
    {
      metaKey: true,
    },
    {
      key: "ArrowDown",
    },
    {
      key: "Enter",
    },
  ]) {
    expect(
      popupShortcut(
        keydown({
          key: "u",
          altKey: true,
          ...init,
        }),
        true,
      ),
    ).toBeUndefined();
  }
  const handled = keydown({
    key: "ArrowDown",
    defaultPrevented: true,
  });
  expect(popupShortcut(handled, true)).toBeUndefined();
  const altGraph = keydown({
    key: "u",
    altKey: true,
    // getModifierState reports AltGr on non-Mac layouts.
    getModifierState: (modifier) => modifier === "AltGraph",
  });
  expect(popupShortcut(altGraph, false)).toBeUndefined();
});
