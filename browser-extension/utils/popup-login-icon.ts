// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

import type { LoginSummary } from "./browser-protocol.ts";
import { iconPalette } from "./icon-palette.ts";
import { faviconDataURL } from "./popup-search.ts";

const palette = Object.values(iconPalette);

/**
 * loginIconPresentation returns the stored favicon and its local fallback.
 */
export function loginIconPresentation(
  login: Pick<LoginSummary, "title" | "favicon">,
) {
  const favicon = faviconDataURL(login.favicon);
  const letter = login.title.match(/\p{Letter}/u)?.[0];
  if (!letter) {
    return {
      favicon,
      initial: undefined,
    };
  }

  // Go uses simple, per-rune casing. Lowercase each code point to avoid
  // contextual sigma and handle the full lowercase expansion of dotted I.
  const trimmed = login.title.replace(
    /^\p{White_Space}+|\p{White_Space}+$/gu,
    "",
  );
  const normalized = Array.from(trimmed, (value) =>
    value === "İ" ? "i" : value.toLowerCase(),
  ).join("");
  let hash = 0x811c9dc5;
  for (const byte of new TextEncoder().encode(normalized)) {
    hash = Math.imul(hash ^ byte, 0x01000193);
  }

  // JS exposes full uppercase mappings only. Keep the original letter for
  // expansions, which can differ from Go's simple uppercase for some Greek
  // letters. Unicode table versions may also differ between Go and browsers.
  const upper = letter.toUpperCase();
  return {
    favicon,
    initial: {
      letter: Array.from(upper).length === 1 ? upper : letter,
      colors: palette[(hash >>> 0) % palette.length] ?? iconPalette.gray,
    },
  };
}
