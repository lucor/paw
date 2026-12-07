// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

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
		credential.Key = editAPIKeyField(value, credential.Key, cxf.FieldTypeConcealedString)
	}
	if cmd.username != nil {
		credential.Username = editAPIKeyField(*cmd.username, credential.Username, cxf.FieldTypeString)
	}
	if cmd.apiKey.keyType != nil {
		credential.KeyType = editAPIKeyField(*cmd.apiKey.keyType, credential.KeyType, cxf.FieldTypeString)
	}
	if cmd.apiKey.url != nil {
		credential.URL = editAPIKeyField(*cmd.apiKey.url, credential.URL, cxf.FieldTypeString)
	}
	if cmd.apiKey.validFrom != nil {
		credential.ValidFrom = editAPIKeyField(*cmd.apiKey.validFrom, credential.ValidFrom, cxf.FieldTypeDate)
	}
	if cmd.apiKey.expiryDate != nil {
		credential.ExpiryDate = editAPIKeyField(*cmd.apiKey.expiryDate, credential.ExpiryDate, cxf.FieldTypeDate)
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
		credential.Key = editAPIKeyField(value, credential.Key, cxf.FieldTypeConcealedString)
	}
	username, changed, err := cmd.editAPIKeyValue("Username", credential.Username)
	if err != nil {
		return err
	}
	if changed {
		credential.Username = editAPIKeyField(username, credential.Username, cxf.FieldTypeString)
	}
	keyType, changed, err := cmd.editAPIKeyValue("Key type", credential.KeyType)
	if err != nil {
		return err
	}
	if changed {
		credential.KeyType = editAPIKeyField(keyType, credential.KeyType, cxf.FieldTypeString)
	}
	url, changed, err := cmd.editAPIKeyValue("URL", credential.URL)
	if err != nil {
		return err
	}
	if changed {
		credential.URL = editAPIKeyField(url, credential.URL, cxf.FieldTypeString)
	}
	validFrom, changed, err := cmd.editAPIKeyValue("Valid from", credential.ValidFrom)
	if err != nil {
		return err
	}
	if changed {
		credential.ValidFrom = editAPIKeyField(validFrom, credential.ValidFrom, cxf.FieldTypeDate)
	}
	expiryDate, changed, err := cmd.editAPIKeyValue("Expiry date", credential.ExpiryDate)
	if err != nil {
		return err
	}
	if changed {
		credential.ExpiryDate = editAPIKeyField(expiryDate, credential.ExpiryDate, cxf.FieldTypeDate)
	}
	return item.SetAPIKey(index, credential)
}

// editAPIKeyValue reports whether the user changed or explicitly cleared a field.
func (cmd *EditCmd) editAPIKeyValue(label string, field *cxf.EditableField) (string, bool, error) {
	old := ""
	if field != nil {
		old = field.Value
	}
	value, err := cmd.prompter.askWithDefault(label+" (:clear removes it)", old)
	if err != nil {
		return "", false, err
	}
	if value == old {
		return old, false, nil
	}
	if value == ":clear" {
		return "", true, nil
	}
	return value, true, nil
}

// editAPIKeyField applies an explicit field update,
// removing the field when the supplied value is empty.
func editAPIKeyField(value string, previous *cxf.EditableField, fieldType string) *cxf.EditableField {
	if value == "" {
		return nil
	}
	return model.UpdateOptionalEditableField(value, previous, fieldType)
}
