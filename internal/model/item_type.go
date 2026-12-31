// SPDX-FileCopyrightText: 2021-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"fmt"
)

// ItemType represents the Item type
type ItemType int

const (
	// Reserve the legacy metadata category without shifting saved item values.
	_ ItemType = 1 << iota
	// NoteItemType is the Note Item type
	NoteItemType
	// PasswordItemType is the Password Item type
	PasswordItemType
	// LoginItemType is the Website Item type
	LoginItemType
	// SSHKeyItemType is the SSH Key Item type
	SSHKeyItemType
	// APIKeyItemType is the API key Item type
	APIKeyItemType
	// CreditCardItemType is the credit card item type.
	CreditCardItemType
	// WiFiItemType is the Wi-Fi item type.
	WiFiItemType
)

// Label returns the item type label used in the UI
func (it ItemType) Label() string {
	switch it {
	case NoteItemType:
		return "Note"
	case PasswordItemType:
		return "Password"
	case LoginItemType:
		return "Login"
	case SSHKeyItemType:
		return "SSH key"
	case APIKeyItemType:
		return "API key"
	case CreditCardItemType:
		return "Credit card"
	case WiFiItemType:
		return "Wi-Fi"
	}
	return "Invalid item type"
}

// String returns the item type string representation
func (it ItemType) String() string {
	switch it {
	case NoteItemType:
		return "note"
	case PasswordItemType:
		return "password"
	case LoginItemType:
		return "login"
	case SSHKeyItemType:
		return "ssh_key"
	case APIKeyItemType:
		return "api_key"
	case CreditCardItemType:
		return "credit_card"
	case WiFiItemType:
		return "wifi"
	}
	return "invalid"
}

// IsZero reports whether the item type has no recognized value.
func (it ItemType) IsZero() bool {
	return !validItemType(it)
}

// ItemTypeFromString returns the item type from a string
func ItemTypeFromString(v string) (ItemType, error) {
	var itemType ItemType
	var err error
	switch v {
	case LoginItemType.String():
		itemType = LoginItemType
	case NoteItemType.String():
		itemType = NoteItemType
	case PasswordItemType.String():
		itemType = PasswordItemType
	case SSHKeyItemType.String():
		itemType = SSHKeyItemType
	case APIKeyItemType.String():
		itemType = APIKeyItemType
	case CreditCardItemType.String():
		itemType = CreditCardItemType
	case WiFiItemType.String():
		itemType = WiFiItemType
	default:
		err = fmt.Errorf("invalid item type %q", v)
	}
	return itemType, err
}
