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
		setAPIKeyField(&credential.Key, value, cxf.FieldTypeConcealedString, false)
	}
	if cmd.username != nil {
		setAPIKeyField(&credential.Username, *cmd.username, cxf.FieldTypeString, *cmd.username == "")
	}
	if cmd.apiKey.keyType != nil {
		setAPIKeyField(&credential.KeyType, *cmd.apiKey.keyType, cxf.FieldTypeString, *cmd.apiKey.keyType == "")
	}
	if cmd.apiKey.url != nil {
		setAPIKeyField(&credential.URL, *cmd.apiKey.url, cxf.FieldTypeString, *cmd.apiKey.url == "")
	}
	if cmd.apiKey.validFrom != nil {
		setAPIKeyField(&credential.ValidFrom, *cmd.apiKey.validFrom, cxf.FieldTypeDate, *cmd.apiKey.validFrom == "")
	}
	if cmd.apiKey.expiryDate != nil {
		setAPIKeyField(&credential.ExpiryDate, *cmd.apiKey.expiryDate, cxf.FieldTypeDate, *cmd.apiKey.expiryDate == "")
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
		setAPIKeyField(&credential.Key, value, cxf.FieldTypeConcealedString, value == "")
	}
	username, changed, err := cmd.editAPIKeyValue("Username", credential.Username)
	if err != nil {
		return err
	}
	if changed {
		setAPIKeyField(&credential.Username, username, cxf.FieldTypeString, username == "")
	}
	keyType, changed, err := cmd.editAPIKeyValue("Key type", credential.KeyType)
	if err != nil {
		return err
	}
	if changed {
		setAPIKeyField(&credential.KeyType, keyType, cxf.FieldTypeString, keyType == "")
	}
	url, changed, err := cmd.editAPIKeyValue("URL", credential.URL)
	if err != nil {
		return err
	}
	if changed {
		setAPIKeyField(&credential.URL, url, cxf.FieldTypeString, url == "")
	}
	validFrom, changed, err := cmd.editAPIKeyValue("Valid from", credential.ValidFrom)
	if err != nil {
		return err
	}
	if changed {
		setAPIKeyField(&credential.ValidFrom, validFrom, cxf.FieldTypeDate, validFrom == "")
	}
	expiryDate, changed, err := cmd.editAPIKeyValue("Expiry date", credential.ExpiryDate)
	if err != nil {
		return err
	}
	if changed {
		setAPIKeyField(&credential.ExpiryDate, expiryDate, cxf.FieldTypeDate, expiryDate == "")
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

// setAPIKeyField updates a field or clears it when the change is explicit.
func setAPIKeyField(field **cxf.EditableField, value, fieldType string, clear bool) {
	if clear {
		*field = nil
		return
	}
	if *field == nil {
		if value == "" {
			return
		}
		*field = &cxf.EditableField{FieldType: fieldType, Value: value}
		return
	}
	(*field).Value = value
}
