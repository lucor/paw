// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
)

// passwordValue returns the password value when the credential has one.
func passwordValue(credential cxf.BasicAuth) string {
	if credential.Password == nil {
		return ""
	}
	return credential.Password.Value
}

// usernameValue returns the username value when the credential has one.
func usernameValue(credential cxf.BasicAuth) string {
	if credential.Username == nil {
		return ""
	}
	return credential.Username.Value
}

// editOptionalFieldValue reports whether the user changed or explicitly cleared a field.
func (cmd *EditCmd) editOptionalFieldValue(label string, field *cxf.EditableField, validator func(string) error, suggestions ...string) (string, bool, error) {
	old := ""
	if field != nil {
		old = field.Value
	}
	if validator != nil {
		validate := validator
		validator = func(value string) error {
			if value == ":clear" {
				return nil
			}
			return validate(value)
		}
	}
	value, err := cmd.prompter.askInput(label+" (:clear removes it)", old, validator, suggestions...)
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

// updateOptionalField applies an explicit field update,
// removing the field when the supplied value is empty.
func updateOptionalField(value string, previous *cxf.EditableField, fieldType string) *cxf.EditableField {
	if value == "" {
		return nil
	}
	return model.UpdateOptionalEditableField(value, previous, fieldType)
}
