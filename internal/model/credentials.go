// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"hash"
	"slices"
	"strings"

	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/otp"
	"go.lucor.dev/paw/internal/paw"
)

// NewTOTP returns a new authenticator with Paw's default settings and no secret.
func NewTOTP() cxf.TOTP {
	return cxf.TOTP{
		Type:      cxf.CredentialTypeTOTP,
		Algorithm: strings.ToLower(string(paw.TOTPHashDefault)),
		Digits:    paw.TOTPDigitsDefault,
		Period:    paw.TOTPIntervalDefault,
	}
}

// NormalizeTOTPSecret removes supported formatting characters from a Base32 authenticator secret and converts it to uppercase.
func NormalizeTOTPSecret(secret string) string {
	return strings.ToUpper(strings.NewReplacer(
		" ", "", "\t", "", "\n", "", "\r", "", "-", "",
	).Replace(secret))
}

// CustomFieldsGroup pairs a CXF custom-fields credential with its item position.
type CustomFieldsGroup struct {
	Index      int
	Credential cxf.CustomFields
}

// Credentials holds the first supported credential of each type and its position.
type Credentials struct {
	BasicAuth       *cxf.BasicAuth
	BasicAuthIndex  int
	Note            *cxf.Note
	NoteIndex       int
	TOTP            *cxf.TOTP
	TOTPIndex       int
	SSHKey          *cxf.SSHKey
	SSHKeyIndex     int
	APIKey          *cxf.APIKey
	APIKeyIndex     int
	CreditCard      *cxf.CreditCard
	CreditCardIndex int
	WiFi            *cxf.WiFi
	WiFiIndex       int
	CustomFields    []CustomFieldsGroup
}

// UpdateEditableField updates a CXF field while preserving existing metadata,
// including when the value is empty.
func UpdateEditableField(value string, previous *cxf.EditableField, fieldType string) *cxf.EditableField {
	if previous != nil && previous.Value == value {
		return previous
	}
	field := cxf.EditableField{
		FieldType: fieldType,
		Value:     value,
	}
	if previous != nil {
		field = *previous
		field.Value = value
	}
	return &field
}

// UpdateOptionalEditableField omits new or cleared empty fields while
// preserving existing fields whose value is unchanged. Use UpdateEditableField
// when an empty field must remain present.
func UpdateOptionalEditableField(value string, previous *cxf.EditableField, fieldType string) *cxf.EditableField {
	if value == "" && (previous == nil || previous.Value != "") {
		return nil
	}
	return UpdateEditableField(value, previous, fieldType)
}

// TOTPCredential decodes the first TOTP credential, if present.
func (item *Item) TOTPCredential() (*cxf.TOTP, error) {
	for _, raw := range item.Credentials {
		kind, err := cxf.CredentialTypeOf(raw)
		if err != nil {
			return nil, err
		}
		if kind == cxf.CredentialTypeTOTP {
			var credential cxf.TOTP
			if err := json.Unmarshal(raw, &credential); err != nil {
				return nil, err
			}
			return &credential, nil
		}
	}
	return nil, nil
}

// ValidateTOTP returns the hash and decoded key needed to generate a code.
func ValidateTOTP(credential cxf.TOTP) (func() hash.Hash, []byte, error) {
	if credential.Secret == "" {
		return nil, nil, errors.New("secret is empty")
	}
	if credential.Period == 0 {
		return nil, nil, errors.New("period must be greater than zero")
	}
	if credential.Digits < otp.MinDigits || credential.Digits > otp.MaxDigits {
		return nil, nil, fmt.Errorf("digit count must be between %d and %d", otp.MinDigits, otp.MaxDigits)
	}
	var algorithm paw.TOTPHash
	switch credential.Algorithm {
	case "sha1":
		algorithm = paw.SHA1
	case "sha256":
		algorithm = paw.SHA256
	case "sha512":
		algorithm = paw.SHA512
	default:
		return nil, nil, fmt.Errorf("unsupported algorithm %q", credential.Algorithm)
	}
	key, err := otp.DecodeBase32Secret(credential.Secret)
	if err != nil {
		return nil, nil, err
	}
	return algorithm.Hasher(), key, nil
}

// UsableTOTPPeriod returns zero if Paw cannot generate a code from the credential.
func UsableTOTPPeriod(credential cxf.TOTP) uint16 {
	if _, _, err := ValidateTOTP(credential); err != nil {
		return 0
	}
	return credential.Period
}

// DecodeCredentials reads supported credentials once, keeping their original positions.
func DecodeCredentials(raws []jsontext.Value) (Credentials, error) {
	decoded := Credentials{BasicAuthIndex: -1, NoteIndex: -1, TOTPIndex: -1, SSHKeyIndex: -1, APIKeyIndex: -1, CreditCardIndex: -1, WiFiIndex: -1}
	for index, raw := range raws {
		typeName, err := cxf.CredentialTypeOf(raw)
		if err != nil {
			return decoded, err
		}
		switch typeName {
		case cxf.CredentialTypeBasicAuth:
			if decoded.BasicAuth != nil {
				continue
			}
			var credential cxf.BasicAuth
			if err := json.Unmarshal(raw, &credential); err != nil {
				return decoded, err
			}
			decoded.BasicAuth = &credential
			decoded.BasicAuthIndex = index
		case cxf.CredentialTypeNote:
			if decoded.Note != nil {
				continue
			}
			var credential cxf.Note
			if err := json.Unmarshal(raw, &credential); err != nil {
				return decoded, err
			}
			decoded.Note = &credential
			decoded.NoteIndex = index
		case cxf.CredentialTypeTOTP:
			if decoded.TOTP != nil {
				continue
			}
			var credential cxf.TOTP
			if err := json.Unmarshal(raw, &credential); err != nil {
				return decoded, err
			}
			decoded.TOTP = &credential
			decoded.TOTPIndex = index
		case cxf.CredentialTypeSSHKey:
			if decoded.SSHKey != nil {
				continue
			}
			var credential cxf.SSHKey
			if err := json.Unmarshal(raw, &credential); err != nil {
				return decoded, err
			}
			decoded.SSHKey = &credential
			decoded.SSHKeyIndex = index
		case cxf.CredentialTypeAPIKey:
			if decoded.APIKey != nil {
				continue
			}
			var credential cxf.APIKey
			if err := json.Unmarshal(raw, &credential); err != nil {
				return decoded, err
			}
			decoded.APIKey = &credential
			decoded.APIKeyIndex = index
		case cxf.CredentialTypeCreditCard:
			if decoded.CreditCard != nil {
				continue
			}
			var credential cxf.CreditCard
			if err := json.Unmarshal(raw, &credential); err != nil {
				return decoded, err
			}
			decoded.CreditCard = &credential
			decoded.CreditCardIndex = index
		case cxf.CredentialTypeWiFi:
			if decoded.WiFi != nil {
				continue
			}
			var credential cxf.WiFi
			if err := json.Unmarshal(raw, &credential); err != nil {
				return decoded, err
			}
			decoded.WiFi = &credential
			decoded.WiFiIndex = index
		case cxf.CredentialTypeCustomFields:
			var credential cxf.CustomFields
			if err := json.Unmarshal(raw, &credential); err != nil {
				return decoded, err
			}
			decoded.CustomFields = append(decoded.CustomFields, CustomFieldsGroup{Index: index, Credential: credential})
		}
	}
	return decoded, nil
}

// APIKey reads the first API key credential and its position.
func (item *Item) APIKey() (cxf.APIKey, int, error) {
	decoded, err := DecodeCredentials(item.Credentials)
	if decoded.APIKey == nil {
		return cxf.APIKey{}, -1, err
	}
	return *decoded.APIKey, decoded.APIKeyIndex, err
}

// SetAPIKey replaces or appends an API key credential.
func (item *Item) SetAPIKey(index int, credential cxf.APIKey) error {
	if index < -1 || index >= len(item.Credentials) {
		return errors.New("credential index out of range")
	}
	if err := validateAPIKeyCredential(credential); err != nil {
		return fmt.Errorf("invalid API key credential: %w", err)
	}
	encoded, err := json.Marshal(credential, json.Deterministic(true))
	if err != nil {
		return errors.New("cannot encode API key credential")
	}
	if index < 0 {
		item.Credentials = append(item.Credentials, encoded)
		return nil
	}
	typeName, err := cxf.CredentialTypeOf(item.Credentials[index])
	if err != nil {
		return err
	}
	if typeName != cxf.CredentialTypeAPIKey {
		return errors.New("credential at index is not an API key")
	}
	var previous cxf.APIKey
	if err := json.Unmarshal(item.Credentials[index], &previous); err != nil {
		return err
	}
	previousEncoded, err := json.Marshal(previous, json.Deterministic(true))
	if err != nil {
		return errors.New("cannot encode existing API key credential")
	}
	if string(previousEncoded) == string(encoded) {
		return nil
	}
	encoded, err = preserveCredentialUnknown(item.Credentials[index], encoded, []string{
		"type", "key", "username", "keyType", "url", "validFrom", "expiryDate",
	})
	if err != nil {
		return fmt.Errorf("cannot preserve API key properties: %w", err)
	}
	item.Credentials[index] = encoded
	return nil
}

// CustomFields returns every custom-fields credential in item order.
func (item *Item) CustomFields() ([]CustomFieldsGroup, error) {
	decoded, err := DecodeCredentials(item.Credentials)
	return decoded.CustomFields, err
}

// AppendCustomFields appends a validated custom-fields credential.
func (item *Item) AppendCustomFields(credential cxf.CustomFields) error {
	if err := credential.Validate(); err != nil {
		return fmt.Errorf("invalid custom-fields credential: %w", err)
	}
	encoded, err := json.Marshal(credential, json.Deterministic(true))
	if err != nil {
		return errors.New("cannot encode custom-fields credential")
	}
	item.Credentials = append(item.Credentials, encoded)
	return nil
}

// ReplaceCustomFields replaces a group at its item index. originalFields gives
// the old position of each replacement field, or -1 for a new field.
func (item *Item) ReplaceCustomFields(index int, credential cxf.CustomFields, originalFields []int) error {
	if index < 0 || index >= len(item.Credentials) {
		return errors.New("credential index out of range")
	}
	if err := credential.Validate(); err != nil {
		return fmt.Errorf("invalid custom-fields credential: %w", err)
	}
	typeName, err := cxf.CredentialTypeOf(item.Credentials[index])
	if err != nil {
		return err
	}
	if typeName != cxf.CredentialTypeCustomFields {
		return errors.New("credential at index is not custom-fields")
	}
	encoded, err := json.Marshal(credential, json.Deterministic(true))
	if err != nil {
		return errors.New("cannot encode custom-fields credential")
	}
	var previousCredential cxf.CustomFields
	if err := json.Unmarshal(item.Credentials[index], &previousCredential); err != nil {
		return err
	}
	previousTyped, err := json.Marshal(previousCredential, json.Deterministic(true))
	if err != nil {
		return errors.New("cannot encode existing custom-fields credential")
	}
	if len(originalFields) != len(credential.Fields) {
		return errors.New("missing original field positions")
	}
	identity := true
	for index, original := range originalFields {
		identity = identity && index == original
	}
	if identity && string(previousTyped) == string(encoded) {
		return nil
	}
	encoded, err = preserveCustomFieldsUnknown(item.Credentials[index], encoded, originalFields)
	if err != nil {
		return fmt.Errorf("cannot preserve custom-fields properties: %w", err)
	}
	if string(item.Credentials[index]) != string(encoded) {
		item.Credentials[index] = encoded
	}
	return nil
}

// RemoveCustomFields removes the custom-fields credential at its item index.
func (item *Item) RemoveCustomFields(index int) error {
	if index < 0 || index >= len(item.Credentials) {
		return errors.New("credential index out of range")
	}
	typeName, err := cxf.CredentialTypeOf(item.Credentials[index])
	if err != nil {
		return err
	}
	if typeName != cxf.CredentialTypeCustomFields {
		return errors.New("credential at index is not custom-fields")
	}
	item.Credentials = append(item.Credentials[:index], item.Credentials[index+1:]...)
	return nil
}

// MoveCustomField moves one field between custom-fields groups without decoding its raw CXF members.
func (item *Item) MoveCustomField(sourceIndex, fieldIndex int, destinationSection string) error {
	groups, err := item.CustomFields()
	if err != nil {
		return err
	}
	var source *CustomFieldsGroup
	var destination *CustomFieldsGroup
	for index := range groups {
		if groups[index].Index == sourceIndex {
			source = &groups[index]
		}
		if groups[index].Credential.Label == destinationSection {
			if destination != nil && destinationSection != "" {
				return errors.New("destination section is ambiguous")
			}
			if destination == nil {
				destination = &groups[index]
			}
		}
	}
	if source == nil || fieldIndex < 0 || fieldIndex >= len(source.Credential.Fields) {
		return errors.New("custom field index out of range")
	}
	if source.Credential.Label == destinationSection {
		return nil
	}
	var sourceObject map[string]jsontext.Value
	if err := json.Unmarshal(item.Credentials[sourceIndex], &sourceObject); err != nil {
		return err
	}
	var sourceFields []jsontext.Value
	if err := json.Unmarshal(sourceObject["fields"], &sourceFields); err != nil {
		return err
	}
	moved := sourceFields[fieldIndex]
	sourceFields = append(sourceFields[:fieldIndex], sourceFields[fieldIndex+1:]...)
	encodedSourceFields, err := json.Marshal(sourceFields, json.Deterministic(true))
	if err != nil {
		return err
	}
	sourceObject["fields"] = encodedSourceFields
	encodedSource, err := json.Marshal(sourceObject, json.Deterministic(true))
	if err != nil {
		return err
	}
	var destinationIndex int
	var encodedDestination []byte
	if destination != nil {
		destinationIndex = destination.Index
		var destinationObject map[string]jsontext.Value
		if err := json.Unmarshal(item.Credentials[destinationIndex], &destinationObject); err != nil {
			return err
		}
		var destinationFields []jsontext.Value
		if err := json.Unmarshal(destinationObject["fields"], &destinationFields); err != nil {
			return err
		}
		destinationFields = append(destinationFields, moved)
		encodedDestinationFields, err := json.Marshal(destinationFields, json.Deterministic(true))
		if err != nil {
			return err
		}
		destinationObject["fields"] = encodedDestinationFields
		encodedDestination, err = json.Marshal(destinationObject, json.Deterministic(true))
		if err != nil {
			return err
		}
	} else {
		destinationObject := map[string]jsontext.Value{"type": jsontext.Value(`"custom-fields"`), "fields": jsontext.Value("[" + string(moved) + "]")}
		if destinationSection != "" {
			label, err := json.Marshal(destinationSection)
			if err != nil {
				return err
			}
			destinationObject["label"] = label
		}
		encodedDestination, err = json.Marshal(destinationObject, json.Deterministic(true))
		if err != nil {
			return err
		}
		destinationIndex = len(item.Credentials)
	}
	if destination != nil {
		item.Credentials[destinationIndex] = encodedDestination
	} else {
		item.Credentials = append(item.Credentials, encodedDestination)
	}
	item.Credentials[sourceIndex] = encodedSource
	return nil
}

// preserveCustomFieldsUnknown retains unmodeled properties for one replaced group.
func preserveCustomFieldsUnknown(previous, replacement []byte, originalFields []int) ([]byte, error) {
	var oldGroup, newGroup map[string]jsontext.Value
	if err := json.Unmarshal(previous, &oldGroup); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(replacement, &newGroup); err != nil {
		return nil, err
	}
	mergeUnknown(oldGroup, newGroup, []string{"type", "id", "label", "fields", "extensions"})
	var oldFields, newFields []map[string]jsontext.Value
	if err := json.Unmarshal(oldGroup["fields"], &oldFields); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(newGroup["fields"], &newFields); err != nil {
		return nil, err
	}
	used := make([]bool, len(oldFields))
	for newIndex, oldIndex := range originalFields {
		if oldIndex == -1 {
			continue
		}
		if oldIndex < 0 || oldIndex >= len(oldFields) || used[oldIndex] {
			return nil, errors.New("invalid original field position")
		}
		used[oldIndex] = true
		mergeUnknown(oldFields[oldIndex], newFields[newIndex], []string{"id", "fieldType", "value", "label", "extensions"})
	}
	fields, err := json.Marshal(newFields, json.Deterministic(true))
	if err != nil {
		return nil, err
	}
	newGroup["fields"] = fields
	return json.Marshal(newGroup, json.Deterministic(true))
}

func mergeUnknown(previous, replacement map[string]jsontext.Value, known []string) {
	for key, value := range previous {
		if !slices.Contains(known, key) {
			if _, exists := replacement[key]; !exists {
				replacement[key] = value
			}
		}
	}
}

// BasicAuth reads the first basic-auth credential and its position.
func (item *Item) BasicAuth() (cxf.BasicAuth, int, error) {
	decoded, err := DecodeCredentials(item.Credentials)
	if decoded.BasicAuth == nil {
		return cxf.BasicAuth{}, -1, err
	}
	return *decoded.BasicAuth, decoded.BasicAuthIndex, err
}

// Note reads the first note credential and its position.
func (item *Item) Note() (cxf.Note, int, error) {
	decoded, err := DecodeCredentials(item.Credentials)
	if decoded.Note == nil {
		return cxf.Note{}, -1, err
	}
	return *decoded.Note, decoded.NoteIndex, err
}

// SSHKey reads the first SSH-key credential.
func (item *Item) SSHKey() (cxf.SSHKey, error) {
	decoded, err := DecodeCredentials(item.Credentials)
	if err != nil {
		return cxf.SSHKey{}, err
	}
	if decoded.SSHKey == nil {
		return cxf.SSHKey{}, fmt.Errorf("SSH key credential is missing")
	}
	return *decoded.SSHKey, nil
}

// ReplaceSSHKey replaces or appends a complete SSH key credential. A replacement
// does not inherit properties from the previous credential.
func (item *Item) ReplaceSSHKey(index int, credential cxf.SSHKey) error {
	if index < -1 || index >= len(item.Credentials) {
		return errors.New("credential index out of range")
	}
	if err := ValidateSSHKeyComment(credential.KeyComment); err != nil {
		return err
	}
	if err := credential.Validate(); err != nil {
		return fmt.Errorf("invalid SSH key credential: %w", err)
	}
	encoded, err := json.Marshal(credential, json.Deterministic(true))
	if err != nil {
		return errors.New("cannot encode SSH key credential")
	}
	if index < 0 {
		item.Credentials = append(item.Credentials, encoded)
		return nil
	}
	typeName, err := cxf.CredentialTypeOf(item.Credentials[index])
	if err != nil {
		return err
	}
	if typeName != cxf.CredentialTypeSSHKey {
		return errors.New("credential at index is not an SSH key")
	}
	item.Credentials[index] = encoded
	return nil
}

// SetSSHKeyComment updates the comment on an existing SSH key credential.
func (item *Item) SetSSHKeyComment(index int, comment string) error {
	if err := ValidateSSHKeyComment(comment); err != nil {
		return err
	}
	if index < 0 || index >= len(item.Credentials) {
		return errors.New("credential index out of range")
	}
	raw := item.Credentials[index]
	typeName, err := cxf.CredentialTypeOf(raw)
	if err != nil {
		return err
	}
	if typeName != cxf.CredentialTypeSSHKey {
		return errors.New("credential at index is not an SSH key")
	}
	var object map[string]jsontext.Value
	if err := json.Unmarshal(raw, &object); err != nil {
		return err
	}
	var previous string
	if value, ok := object["keyComment"]; ok {
		if err := json.Unmarshal(value, &previous); err != nil {
			return err
		}
	}
	if previous == comment {
		return nil
	}
	encodedComment, err := json.Marshal(comment)
	if err != nil {
		return err
	}
	object["keyComment"] = encodedComment
	encoded, err := json.Marshal(object, json.Deterministic(true))
	if err != nil {
		return err
	}
	item.Credentials[index] = encoded
	return nil
}

// SetBasicAuth replaces or appends a basic-auth credential.
func (item *Item) SetBasicAuth(index int, credential cxf.BasicAuth) error {
	if index < -1 || index >= len(item.Credentials) {
		return errors.New("credential index out of range")
	}
	if err := credential.Validate(); err != nil {
		return fmt.Errorf("invalid basic-auth credential: %w", err)
	}
	encoded, err := json.Marshal(credential, json.Deterministic(true))
	if err != nil {
		return errors.New("cannot encode basic-auth credential")
	}
	if index < 0 {
		item.Credentials = append(item.Credentials, encoded)
	} else {
		typeName, err := cxf.CredentialTypeOf(item.Credentials[index])
		if err != nil {
			return err
		}
		if typeName != cxf.CredentialTypeBasicAuth {
			return errors.New("credential at index is not basic-auth")
		}
		encoded, err = preserveCredentialUnknown(item.Credentials[index], encoded, []string{"type", "username", "password"})
		if err != nil {
			return fmt.Errorf("cannot preserve basic-auth properties: %w", err)
		}
		item.Credentials[index] = encoded
	}
	return nil
}

// SetNote replaces or appends a note credential.
func (item *Item) SetNote(index int, note cxf.Note) error {
	if index < -1 || index >= len(item.Credentials) {
		return errors.New("credential index out of range")
	}
	if err := note.Validate(); err != nil {
		return fmt.Errorf("invalid note credential: %w", err)
	}
	encoded, err := json.Marshal(note, json.Deterministic(true))
	if err != nil {
		return errors.New("cannot encode note credential")
	}
	if index < 0 {
		item.Credentials = append(item.Credentials, encoded)
	} else {
		typeName, err := cxf.CredentialTypeOf(item.Credentials[index])
		if err != nil {
			return err
		}
		if typeName != cxf.CredentialTypeNote {
			return errors.New("credential at index is not a note")
		}
		encoded, err = preserveCredentialUnknown(item.Credentials[index], encoded, []string{"type", "content"})
		if err != nil {
			return fmt.Errorf("cannot preserve note properties: %w", err)
		}
		item.Credentials[index] = encoded
	}
	return nil
}

// SetTOTP appends or updates a TOTP credential. Settings changes preserve metadata; changing the decoded secret replaces the credential without inherited metadata.
func (item *Item) SetTOTP(index int, credential cxf.TOTP) error {
	if index < -1 || index >= len(item.Credentials) {
		return errors.New("credential index out of range")
	}
	if err := credential.Validate(); err != nil {
		return fmt.Errorf("invalid TOTP credential: %w", err)
	}
	if index < 0 {
		encoded, err := json.Marshal(credential, json.Deterministic(true))
		if err != nil {
			return errors.New("cannot encode TOTP credential")
		}
		item.Credentials = append(item.Credentials, encoded)
		return nil
	}
	typeName, err := cxf.CredentialTypeOf(item.Credentials[index])
	if err != nil {
		return err
	}
	if typeName != cxf.CredentialTypeTOTP {
		return errors.New("credential at index is not TOTP")
	}
	var previous cxf.TOTP
	if err := json.Unmarshal(item.Credentials[index], &previous); err != nil {
		return errors.New("cannot decode previous TOTP credential")
	}
	previousKey, previousErr := otp.DecodeBase32Secret(previous.Secret)
	newKey, newErr := otp.DecodeBase32Secret(credential.Secret)
	sameSecret := previousErr == nil && newErr == nil && bytes.Equal(previousKey, newKey)
	if sameSecret {
		credential.Secret = previous.Secret
		if credential == previous {
			return nil
		}
	} else {
		credential.Issuer = ""
		credential.Username = ""
	}
	encoded, err := json.Marshal(credential, json.Deterministic(true))
	if err != nil {
		return errors.New("cannot encode TOTP credential")
	}
	if !sameSecret {
		item.Credentials[index] = encoded
		return nil
	}
	encoded, err = preserveCredentialProperties(item.Credentials[index], encoded, []string{
		"type", "secret", "algorithm", "period", "digits", "issuer", "username",
	})
	if err != nil {
		return fmt.Errorf("cannot preserve TOTP properties: %w", err)
	}
	item.Credentials[index] = encoded
	return nil
}

func preserveCredentialUnknown(previous, replacement []byte, fields []string) ([]byte, error) {
	var oldObject, newObject map[string]jsontext.Value
	if err := json.Unmarshal(previous, &oldObject); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(replacement, &newObject); err != nil {
		return nil, err
	}
	mergeUnknown(oldObject, newObject, fields)
	for _, name := range fields[1:] {
		oldRaw, oldOK := oldObject[name]
		newRaw, newOK := newObject[name]
		if !oldOK || !newOK || string(oldRaw) == "null" || string(newRaw) == "null" {
			continue
		}
		var oldField, newField map[string]jsontext.Value
		if err := json.Unmarshal(oldRaw, &oldField); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(newRaw, &newField); err != nil {
			return nil, err
		}
		mergeUnknown(oldField, newField, []string{"id", "fieldType", "value", "label", "extensions"})
		encoded, err := json.Marshal(newField, json.Deterministic(true))
		if err != nil {
			return nil, err
		}
		newObject[name] = encoded
	}
	return json.Marshal(newObject, json.Deterministic(true))
}

func preserveCredentialProperties(previous, replacement []byte, known []string) ([]byte, error) {
	var oldObject, newObject map[string]jsontext.Value
	if err := json.Unmarshal(previous, &oldObject); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(replacement, &newObject); err != nil {
		return nil, err
	}
	mergeUnknown(oldObject, newObject, known)
	return json.Marshal(newObject, json.Deterministic(true))
}
