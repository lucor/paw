// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import { expect, test } from "bun:test";
import { loginIconPresentation } from "./popup-login-icon.ts";

test("prefers the stored favicon and prepares the title fallback", () => {
  expect(
    loginIconPresentation({
      title: "Synthetic login",
      favicon: {
        format: "png",
        data: "AA==",
      },
    }),
  ).toEqual({
    favicon: "data:image/png;base64,AA==",
    initial: {
      letter: "S",
      colors: {
        light: "#dbeafe",
        dark: "#1e3a5f",
      },
    },
  });
});

test("uses the generic Login icon when there is no favicon or Unicode letter", () => {
  expect(
    loginIconPresentation({
      title: " 123 — 🐾 ",
    }),
  ).toEqual({
    favicon: undefined,
    initial: undefined,
  });
});

test("hashes the complete normalized title as UTF-8 against Paw's palette", () => {
  const cases = [
    [
      "\u0085gItHuB\u0085",
      "G",
      "#dcfce7",
      "#173b2a",
    ],
    [
      "Google",
      "G",
      "#99f6e4",
      "#134e4a",
    ],
    [
      "Éclair",
      "É",
      "#a5f3fc",
      "#16465d",
    ],
    [
      "𐐨",
      "𐐀",
      "#dbeafe",
      "#1e3a5f",
    ],
    [
      "İ",
      "İ",
      "#fef08a",
      "#504317",
    ],
    [
      "Σ",
      "Σ",
      "#fbcfe8",
      "#5b2144",
    ],
  ] as const;
  for (const [title, letter, light, dark] of cases) {
    expect<
      | {
          letter: string;
          colors: {
            light: string;
            dark: string;
          };
        }
      | undefined
    >(
      loginIconPresentation({
        title,
      }).initial,
    ).toEqual({
      letter,
      colors: {
        light,
        dark,
      },
    });
  }
});

test("uses the first letter and keeps an expanding uppercase mapping to one letter", () => {
  expect(
    loginIconPresentation({
      title: "123 🐾 ßeta",
    }).initial?.letter,
  ).toBe("ß");
});
