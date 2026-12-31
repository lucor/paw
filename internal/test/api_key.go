// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package test

import "go.lucor.dev/cxf"

// APIKeyCredentialFixture returns a fully populated API key credential.
func APIKeyCredentialFixture() cxf.APIKey {
	fieldID := "a2V5LWZpZWxk"
	return cxf.APIKey{
		Type: cxf.CredentialTypeAPIKey,
		Key: &cxf.EditableField{
			ID:        &fieldID,
			FieldType: cxf.FieldTypeConcealedString,
			Value:     "  exact secret with whitespace\t ",
			Label:     "API secret",
		},
		Username: &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "synthetic-user", Label: "Account"},
		KeyType:  &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Bearer", Label: "Type"},
		URL:      &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "https://api.example.test", Label: "Endpoint"},
		ValidFrom: &cxf.EditableField{
			FieldType: cxf.FieldTypeDate,
			Value:     "2026-01-01",
			Label:     "Valid from",
		},
		ExpiryDate: &cxf.EditableField{
			FieldType: cxf.FieldTypeDate,
			Value:     "2027-01-01",
			Label:     "Expires",
		},
	}
}
