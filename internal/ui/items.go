// SPDX-FileCopyrightText: 2021-2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"fyne.io/fyne/v2"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// summaryIcon uses a stored login favicon or the entry type's icon.
func summaryIcon(item *cxf.Item) fyne.Resource {
	metadata, err := model.SummaryMetadata(item)
	if err != nil {
		return icons.Vault
	}
	kind := metadata.Type
	if kind == model.LoginItemType && metadata.Favicon.HasData() {
		return metadata.Favicon
	}
	switch kind {
	case model.NoteItemType:
		return icons.Note
	case model.LoginItemType:
		return icons.Login
	case model.PasswordItemType:
		return icons.Password
	case model.SSHKeyItemType:
		return icons.SSH
	case model.APIKeyItemType:
		return icons.APIKey
	case model.CreditCardItemType:
		return icons.CreditCard
	case model.WiFiItemType:
		return icons.WiFi
	}
	return icons.Vault
}
