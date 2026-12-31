// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
)

func TestSharedPaletteKeepsVaultColorsAndStableOrder(t *testing.T) {
	want := []struct {
		id    string
		light uint32
		dark  uint32
	}{
		{id: "gray", light: 0xE2E8F0, dark: 0x273342},
		{id: "blue", light: 0xDBEAFE, dark: 0x1E3A5F},
		{id: "green", light: 0xDCFCE7, dark: 0x173B2A},
		{id: "purple", light: 0xF3E8FF, dark: 0x3B2453},
		{id: "orange", light: 0xFFEDD5, dark: 0x4A2C16},
		{id: "red", light: 0xFEE2E2, dark: 0x4B2424},
	}
	require.Len(t, uiColorPalettes, 12)
	for index, expected := range want {
		palette := uiColorPalettes[index]
		require.Equal(t, expected.id, palette.id)
		require.Equal(t, hexColor(expected.light), palette.backgroundLight)
		require.Equal(t, hexColor(expected.dark), palette.backgroundDark)
	}
	options := vaultColorOptions()
	require.Len(t, options, len(uiColorPalettes)+1)
	require.Equal(t, "none", options[0].id)
	for index, expected := range want {
		require.Equal(t, expected.id, options[index+1].id)
	}
	for _, option := range options {
		appearance := model.VaultAppearance{
			Icon:  "paw",
			Color: option.id,
		}
		require.Equal(t, appearance, model.NormalizeVaultAppearance(appearance))
	}
}
