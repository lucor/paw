// SPDX-FileCopyrightText: 2022-2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"fmt"

	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
)

// newItemTemplate creates an empty CXF item for a supported category.
func newItemTemplate(itemType model.ItemType) (*model.Item, error) {
	settings := model.PasswordSettings{Mode: paw.CustomPassword}
	switch itemType {
	case model.NoteItemType:
		return model.NewNote("", "")
	case model.PasswordItemType:
		return model.NewPassword("", "", settings)
	case model.LoginItemType:
		return model.NewLogin("", "", "", settings)
	case model.SSHKeyItemType:
		credential, err := GenerateSSHKey()
		if err != nil {
			return nil, err
		}
		return model.NewSSHKey("", credential, "", settings)
	case model.APIKeyItemType:
		return model.NewAPIKey("", cxf.APIKey{Type: cxf.CredentialTypeAPIKey})
	case model.CreditCardItemType:
		return model.NewCreditCard("", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard})
	case model.WiFiItemType:
		return model.NewWiFi("", cxf.WiFi{Type: cxf.CredentialTypeWiFi})
	default:
		return nil, fmt.Errorf("unsupported item type %d", itemType)
	}
}
