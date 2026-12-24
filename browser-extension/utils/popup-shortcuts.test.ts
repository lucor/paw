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
      "p",
      "password",
    ],
    [
      "o",
      "totp",
    ],
  ] as const) {
    const control = keydown({
      key,
      ctrlKey: true,
    });
    expect(popupShortcut(control, true)).toEqual({
      action: "Copy",
      field,
    });
    expect(popupShortcut(control, false)).toBeUndefined();
    expect(
      popupShortcut(
        keydown({
          key,
          altKey: true,
        }),
        true,
      ),
    ).toBeUndefined();
    expect(
      popupShortcut(
        keydown({
          ...control,
          shiftKey: true,
        }),
        true,
      ),
    ).toBeUndefined();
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

// checkModifiers keeps combined modifiers and obsolete aliases out of popup actions.
test("ignores Alt+Shift and unrelated Shift combinations", function checkModifiers() {
  for (const key of [
    "U",
    "P",
    "O",
    "K",
    "G",
  ]) {
    const combined = keydown({
      key,
      altKey: true,
      shiftKey: true,
    });
    expect(popupShortcut(combined, false)).toBeUndefined();
    expect(popupShortcut(combined, true)).toBeUndefined();
  }
  for (const key of [
    "G",
    "K",
    "Dead",
  ]) {
    const shifted = keydown({
      key,
      code: "KeyP",
      shiftKey: true,
    });
    expect(popupShortcut(shifted, true)).toBeUndefined();
  }
});

test("reserves macOS Option for websites and prefers logical letters", () => {
  for (const [key, code] of [
    [
      "Dead",
      "KeyU",
    ],
    [
      "π",
      "KeyP",
    ],
    [
      "ø",
      "KeyO",
    ],
  ] as const) {
    const event = keydown({
      key,
      code,
      altKey: true,
      // getModifierState reports Option as AltGraph in Firefox.
      getModifierState: (modifier) => modifier === "AltGraph",
    });
    expect(popupShortcut(event, true)).toBeUndefined();
    expect(popupShortcut(event, false)).toBeUndefined();
    expect(
      popupShortcut(
        keydown({
          ...event,
          shiftKey: true,
        }),
        true,
      ),
    ).toBeUndefined();
  }
  const website = keydown({
    key: "©",
    code: "KeyG",
    altKey: true,
    // getModifierState models Firefox reporting Option as AltGraph.
    getModifierState: (modifier) => modifier === "AltGraph",
  });
  expect(popupShortcut(website, true)).toBe("website");
  expect(popupShortcut(website, false)).toBeUndefined();
  const remapped = keydown({
    key: "p",
    code: "KeyU",
    ctrlKey: true,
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
      altKey: true,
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
      key: "k",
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
          ctrlKey: true,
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
