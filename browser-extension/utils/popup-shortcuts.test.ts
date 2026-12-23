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

test("recognizes plain arrows and the exact Copy, Fill and website modifiers", () => {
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
  ] as const) {
    expect(
      popupShortcut(
        keydown({
          key,
          altKey: true,
        }),
        false,
      ),
    ).toEqual({
      action: "Copy",
      field,
    });
    expect(
      popupShortcut(
        keydown({
          key: key.toUpperCase(),
          altKey: true,
          shiftKey: true,
        }),
        false,
      ),
    ).toEqual({
      action: "Fill",
      field,
    });
    expect(
      popupShortcut(
        keydown({
          key,
        }),
        false,
      ),
    ).toBeUndefined();
  }
  const website = keydown({
    key: "g",
    altKey: true,
  });
  expect(popupShortcut(website, false)).toBe("website");
  expect(
    popupShortcut(
      keydown({
        ...website,
        shiftKey: true,
      }),
      false,
    ),
  ).toBeUndefined();
});

test("recognizes macOS Option and Option+Shift symbols and prefers logical letters", () => {
  for (const [key, shiftedKey, code, field] of [
    [
      "Dead",
      "¨",
      "KeyU",
      "username",
    ],
    [
      "˚",
      "",
      "KeyK",
      "password",
    ],
    [
      "ø",
      "Ø",
      "KeyO",
      "totp",
    ],
  ] as const) {
    const event = keydown({
      key,
      code,
      altKey: true,
      // getModifierState reports Option as AltGraph in Firefox.
      getModifierState: (modifier) => modifier === "AltGraph",
    });
    expect(popupShortcut(event, true)).toEqual({
      action: "Copy",
      field,
    });
    expect(popupShortcut(event, false)).toBeUndefined();
    expect(
      popupShortcut(
        keydown({
          ...event,
          key: shiftedKey,
          shiftKey: true,
        }),
        true,
      ),
    ).toEqual({
      action: "Fill",
      field,
    });
  }
  const website = keydown({
    key: "©",
    code: "KeyG",
    altKey: true,
  });
  expect(popupShortcut(website, true)).toBe("website");
  expect(popupShortcut(website, false)).toBeUndefined();
  const remapped = keydown({
    key: "k",
    code: "KeyU",
    altKey: true,
  });
  expect(popupShortcut(remapped, true)).toEqual({
    action: "Copy",
    field: "password",
  });
});

test("ignores repeats, composition, handled events and unrelated modifiers or keys", () => {
  for (const init of [
    {
      repeat: true,
    },
    {
      isComposing: true,
    },
    {
      defaultPrevented: true,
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
    {
      key: "Process",
      code: "KeyU",
    },
    {
      key: "Unidentified",
      code: "KeyU",
    },
    {
      key: "p",
    },
    {
      key: "Dead",
      code: "KeyE",
    },
    {
      key: "Dead",
      code: "KeyU",
      isComposing: true,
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
    shiftKey: true,
  });
  expect(popupShortcut(handled, true)).toBeUndefined();
  const altGraph = keydown({
    key: "u",
    altKey: true,
    // getModifierState reports AltGr on non-Mac layouts.
    getModifierState: (modifier) => modifier === "AltGraph",
  });
  expect(popupShortcut(altGraph, false)).toBeUndefined();
  expect(
    popupShortcut(
      keydown({
        ...altGraph,
        shiftKey: true,
      }),
      false,
    ),
  ).toBeUndefined();
  expect(
    popupShortcut(
      keydown({
        key: "Dead",
        code: "KeyU",
        altKey: true,
        shiftKey: true,
      }),
      false,
    ),
  ).toBeUndefined();
});
