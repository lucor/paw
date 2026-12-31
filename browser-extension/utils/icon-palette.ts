// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

// Keep the order and colors aligned with internal/ui/icon_palette.go.
/**
 * iconPalette maps Paw color identifiers to themed backgrounds.
 */
export const iconPalette = {
  gray: {
    light: "#e2e8f0",
    dark: "#273342",
  },
  blue: {
    light: "#dbeafe",
    dark: "#1e3a5f",
  },
  green: {
    light: "#dcfce7",
    dark: "#173b2a",
  },
  purple: {
    light: "#f3e8ff",
    dark: "#3b2453",
  },
  orange: {
    light: "#ffedd5",
    dark: "#4a2c16",
  },
  red: {
    light: "#fee2e2",
    dark: "#4b2424",
  },
  teal: {
    light: "#99f6e4",
    dark: "#134e4a",
  },
  pink: {
    light: "#fbcfe8",
    dark: "#5b2144",
  },
  yellow: {
    light: "#fef08a",
    dark: "#504317",
  },
  indigo: {
    light: "#c7d2fe",
    dark: "#312e69",
  },
  cyan: {
    light: "#a5f3fc",
    dark: "#16465d",
  },
  lime: {
    light: "#d9f99d",
    dark: "#384817",
  },
} as const;
