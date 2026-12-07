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
	editAdditional, err := cmd.prompter.askYesNo("Edit additional fields?", false)
	if err != nil {
		return err
	}
	if !editAdditional {
		return item.SetAPIKey(index, credential)
	}
	username, changed, err := cmd.editAPIKeyValue("Username", credential.Username, nil)
	if err != nil {
		return err
	}
	if changed {
		credential.Username = editAPIKeyField(username, credential.Username, cxf.FieldTypeString)
	}
	keyType, changed, err := cmd.editAPIKeyValue("Key type (e.g. Bearer, JWT)", credential.KeyType, nil)
	if err != nil {
		return err
	}
	if changed {
		credential.KeyType = editAPIKeyField(keyType, credential.KeyType, cxf.FieldTypeString)
	}
	url, changed, err := cmd.editAPIKeyValue("URL", credential.URL, nil)
	if err != nil {
		return err
	}
	if changed {
		credential.URL = editAPIKeyField(url, credential.URL, cxf.FieldTypeString)
	}
	validFrom, changed, err := cmd.editAPIKeyValue("Valid from (YYYY-MM-DD)", credential.ValidFrom, model.ValidateOptionalDate)
	if err != nil {
		return err
	}
	if changed {
		credential.ValidFrom = editAPIKeyField(validFrom, credential.ValidFrom, cxf.FieldTypeDate)
	}
	expiryDate, changed, err := cmd.editAPIKeyValue("Expiry date (YYYY-MM-DD)", credential.ExpiryDate, model.ValidateOptionalDate)
	if err != nil {
		return err
	}
	if changed {
		credential.ExpiryDate = editAPIKeyField(expiryDate, credential.ExpiryDate, cxf.FieldTypeDate)
	}
	return item.SetAPIKey(index, credential)
}

// editAPIKeyValue reports whether the user changed or explicitly cleared a field.
func (cmd *EditCmd) editAPIKeyValue(label string, field *cxf.EditableField, validator func(string) error) (string, bool, error) {
	old := ""
	if field != nil {
		old = field.Value
	}
	if validator != nil {
		validate := validator
		validator = func(value string) error {
			if value == old || value == ":clear" {
				return nil
			}
			return validate(value)
		}
	}
	value, err := cmd.prompter.askInput(label+" (:clear removes it)", old, validator)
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
