// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"fmt"

	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
)

// editAPIKeyFlags applies explicitly supplied API key fields.
func (cmd *EditCmd) editAPIKeyFlags(item *model.Item) error {
	credential, index, err := item.APIKey()
	if err != nil {
		return err
	}
	if cmd.apiKey.stdin {
		value, err := readAddSecret(cmd.input)
		if err != nil {
			return fmt.Errorf("read API key from stdin: %w", err)
		}
		credential.Key = updateOptionalField(value, credential.Key, cxf.FieldTypeConcealedString)
	}
	if cmd.username != nil {
		credential.Username = updateOptionalField(*cmd.username, credential.Username, cxf.FieldTypeString)
	}
	if cmd.apiKey.keyType != nil {
		credential.KeyType = updateOptionalField(*cmd.apiKey.keyType, credential.KeyType, cxf.FieldTypeString)
	}
	if cmd.apiKey.url != nil {
		credential.URL = updateOptionalField(*cmd.apiKey.url, credential.URL, cxf.FieldTypeString)
	}
	if cmd.apiKey.validFrom != nil {
		credential.ValidFrom = updateOptionalField(*cmd.apiKey.validFrom, credential.ValidFrom, cxf.FieldTypeDate)
	}
	if cmd.apiKey.expiryDate != nil {
		credential.ExpiryDate = updateOptionalField(*cmd.apiKey.expiryDate, credential.ExpiryDate, cxf.FieldTypeDate)
	}
	return item.SetAPIKey(index, credential)
}

// editAPIKey prompts for changes to the six CXF API key fields.
func (cmd *EditCmd) editAPIKey(item *model.Item) error {
	credential, index, err := item.APIKey()
	if err != nil {
		return err
	}
	change, err := cmd.prompter.askYesNo("Change API key?", false)
	if err != nil {
		return err
	}
	if change {
		value, err := cmd.prompter.askPassword("New API key (empty clears it)")
		if err != nil {
			return err
		}
		credential.Key = updateOptionalField(value, credential.Key, cxf.FieldTypeConcealedString)
	}
	editAdditional, err := cmd.prompter.askYesNo("Edit additional fields?", false)
	if err != nil {
		return err
	}
	if !editAdditional {
		return item.SetAPIKey(index, credential)
	}
	username, changed, err := cmd.editOptionalFieldValue("Username", credential.Username, nil)
	if err != nil {
		return err
	}
	if changed {
		credential.Username = updateOptionalField(username, credential.Username, cxf.FieldTypeString)
	}
	keyType, changed, err := cmd.editOptionalFieldValue("Key type (e.g. Bearer, JWT)", credential.KeyType, nil)
	if err != nil {
		return err
	}
	if changed {
		credential.KeyType = updateOptionalField(keyType, credential.KeyType, cxf.FieldTypeString)
	}
	url, changed, err := cmd.editOptionalFieldValue("URL", credential.URL, nil)
	if err != nil {
		return err
	}
	if changed {
		credential.URL = updateOptionalField(url, credential.URL, cxf.FieldTypeString)
	}
	validFrom, changed, err := cmd.editOptionalFieldValue("Valid from (YYYY-MM-DD)", credential.ValidFrom, model.ValidateOptionalDate)
	if err != nil {
		return err
	}
	if changed {
		credential.ValidFrom = updateOptionalField(validFrom, credential.ValidFrom, cxf.FieldTypeDate)
	}
	expiryDate, changed, err := cmd.editOptionalFieldValue("Expiry date (YYYY-MM-DD)", credential.ExpiryDate, model.ValidateOptionalDate)
	if err != nil {
		return err
	}
	if changed {
		credential.ExpiryDate = updateOptionalField(expiryDate, credential.ExpiryDate, cxf.FieldTypeDate)
	}
	return item.SetAPIKey(index, credential)
}
