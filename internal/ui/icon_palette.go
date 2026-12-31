// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// uiColorPalette defines the light and dark background colors for one palette entry.
type uiColorPalette struct {
	id              string
	backgroundLight color.NRGBA
	backgroundDark  color.NRGBA
}

// uiColorPalettes defines the shared vault and Login palette. Keep its order stable
// because Login initial colors use the normalized title hash as an index.
var uiColorPalettes = [...]uiColorPalette{
	{id: "gray", backgroundLight: hexColor(0xE2E8F0), backgroundDark: hexColor(0x273342)},
	{id: "blue", backgroundLight: hexColor(0xDBEAFE), backgroundDark: hexColor(0x1E3A5F)},
	{id: "green", backgroundLight: hexColor(0xDCFCE7), backgroundDark: hexColor(0x173B2A)},
	{id: "purple", backgroundLight: hexColor(0xF3E8FF), backgroundDark: hexColor(0x3B2453)},
	{id: "orange", backgroundLight: hexColor(0xFFEDD5), backgroundDark: hexColor(0x4A2C16)},
	{id: "red", backgroundLight: hexColor(0xFEE2E2), backgroundDark: hexColor(0x4B2424)},
	{
		id:              "teal",
		backgroundLight: hexColor(0x99F6E4),
		backgroundDark:  hexColor(0x134E4A),
	},
	{
		id:              "pink",
		backgroundLight: hexColor(0xFBCFE8),
		backgroundDark:  hexColor(0x5B2144),
	},
	{
		id:              "yellow",
		backgroundLight: hexColor(0xFEF08A),
		backgroundDark:  hexColor(0x504317),
	},
	{
		id:              "indigo",
		backgroundLight: hexColor(0xC7D2FE),
		backgroundDark:  hexColor(0x312E69),
	},
	{
		id:              "cyan",
		backgroundLight: hexColor(0xA5F3FC),
		backgroundDark:  hexColor(0x16465D),
	},
	{
		id:              "lime",
		backgroundLight: hexColor(0xD9F99D),
		backgroundDark:  hexColor(0x384817),
	},
}

// uiColorPaletteByID returns the palette entry with the given identifier.
func uiColorPaletteByID(id string) (uiColorPalette, bool) {
	for _, palette := range uiColorPalettes {
		if palette.id == id {
			return palette, true
		}
	}
	return uiColorPalette{}, false
}

// uiPaletteColor returns a palette entry's background for the selected theme.
func uiPaletteColor(palette uiColorPalette, dark bool) color.NRGBA {
	if dark {
		return palette.backgroundDark
	}
	return palette.backgroundLight
}

// hexColor converts an RGB value into an opaque NRGBA color.
func hexColor(value uint32) color.NRGBA {
	return color.NRGBA{R: uint8(value >> 16), G: uint8(value >> 8), B: uint8(value), A: 255}
}

// isDarkTheme reports whether the effective foreground color indicates a dark theme.
// Foreground luminance reflects custom themes and pinned variants more reliably than
// the requested theme variant alone.
func isDarkTheme(activeTheme fyne.Theme, variant fyne.ThemeVariant) bool {
	red, green, blue, _ := activeTheme.Color(theme.ColorNameForeground, variant).RGBA()
	luminance := (299*uint64(red) + 587*uint64(green) + 114*uint64(blue)) / 1000
	return luminance > 32767
}
