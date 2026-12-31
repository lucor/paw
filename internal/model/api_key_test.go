// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
)

func TestAPIKeyItemRoundTripAndCredentialAccess(t *testing.T) {
	credential := cxf.APIKey{
		Type:       cxf.CredentialTypeAPIKey,
		Key:        &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "secret"},
		Username:   &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "alice"},
		KeyType:    &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Bearer"},
		URL:        &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "https://example.test"},
		ValidFrom:  &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2026-01-01"},
		ExpiryDate: &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2027-01-01"},
	}
	item, err := NewAPIKey("Example", credential)
	require.NoError(t, err)
	require.Equal(t, APIKeyItemType, item.Metadata.Type)
	require.Equal(t, "API key", APIKeyItemType.Label())
	require.Equal(t, "api_key", APIKeyItemType.String())
	require.NoError(t, item.Validate())

	item.Credentials = append([]jsontext.Value{jsontext.Value(`{"type":"future","opaque":true}`)}, item.Credentials...)
	decoded, err := DecodeCredentials(item.Credentials)
	require.NoError(t, err)
	require.Equal(t, 1, decoded.APIKeyIndex)
	require.Equal(t, credential, *decoded.APIKey)
	accessed, index, err := item.APIKey()
	require.NoError(t, err)
	require.Equal(t, 1, index)
	require.Equal(t, credential, accessed)

	encoded, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	var restored Item
	require.NoError(t, json.Unmarshal(encoded, &restored))
	require.Equal(t, APIKeyItemType, restored.Metadata.Type)
	got, _, err := restored.APIKey()
	require.NoError(t, err)
	require.Equal(t, credential, got)
	require.JSONEq(t, `{"type":"api-key","key":{"fieldType":"concealed-string","value":"secret"},"username":{"fieldType":"string","value":"alice"},"keyType":{"fieldType":"string","value":"Bearer"},"url":{"fieldType":"string","value":"https://example.test"},"validFrom":{"fieldType":"date","value":"2026-01-01"},"expiryDate":{"fieldType":"date","value":"2027-01-01"}}`, string(restored.Credentials[1]))
}

func TestSetAPIKeyPreservesUnknownPropertiesAndUnrelatedCredentials(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{
		jsontext.Value(`{"type":"note","content":{"fieldType":"string","value":"keep"}}`),
		jsontext.Value(`{"type":"api-key","key":{"fieldType":"concealed-string","value":"old","futureField":{"keep":true},"extensions":[{"name":"example.test/field","future":"keep"}]},"username":{"fieldType":"string","value":"alice"},"futureCredential":{"keep":true}}`),
	}}
	credential, index, err := item.APIKey()
	require.NoError(t, err)
	require.Equal(t, 1, index)
	credential.Key.Value = "new"
	require.NoError(t, item.SetAPIKey(index, credential))
	require.Contains(t, string(item.Credentials[1]), `"futureCredential":{"keep":true}`)
	require.Contains(t, string(item.Credentials[1]), `"futureField":{"keep":true}`)
	require.Contains(t, string(item.Credentials[1]), `"extensions":[{"name":"example.test/field","future":"keep"}]`)
	require.JSONEq(t, `{"type":"note","content":{"fieldType":"string","value":"keep"}}`, string(item.Credentials[0]))

	unchanged := append(jsontext.Value(nil), item.Credentials[1]...)
	require.NoError(t, item.SetAPIKey(index, credential))
	require.Equal(t, unchanged, item.Credentials[1], "unchanged values retain their original JSON")
}

func TestAPIKeyCredentialUpdateIndexesAndValidation(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{jsontext.Value(`{"type":"note","content":{"fieldType":"string","value":"body"}}`)}}
	credential := cxf.APIKey{Type: cxf.CredentialTypeAPIKey}
	require.NoError(t, item.SetAPIKey(-1, credential))
	require.Error(t, item.SetAPIKey(-2, credential))
	require.Error(t, item.SetAPIKey(2, credential))
	require.ErrorContains(t, item.SetAPIKey(0, credential), "not an API key")
	require.Error(t, item.SetAPIKey(0, cxf.APIKey{}))
	added, index, err := item.APIKey()
	require.NoError(t, err)
	require.Equal(t, 1, index)
	require.Equal(t, credential, added)

	empty := &Item{}
	_, index, err = empty.APIKey()
	require.NoError(t, err)
	require.Equal(t, -1, index)
}

func TestNewAPIKeyValidatesOptionalDates(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		validFrom  *cxf.EditableField
		expiryDate *cxf.EditableField
		wantError  bool
	}{
		{name: "absent"},
		{name: "valid dates", validFrom: &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2026-03-01"}, expiryDate: &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "2027-12-31"}},
		{name: "invalid valid from", validFrom: &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "2026-02-30"}, wantError: true},
		{name: "invalid expiry format", expiryDate: &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "2026-3-1"}, wantError: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := NewAPIKey("Service", cxf.APIKey{
				Type:       cxf.CredentialTypeAPIKey,
				ValidFrom:  testCase.validFrom,
				ExpiryDate: testCase.expiryDate,
			})
			if testCase.wantError {
				require.ErrorContains(t, err, "invalid date")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestSetAPIKeyValidatesOptionalDatesAtomically(t *testing.T) {
	for _, testCase := range []struct {
		name          string
		field         string
		value         string
		fieldType     string
		wantError     bool
		clear         bool
		wantUnchanged bool
	}{
		{name: "valid unchanged calendar date", field: "validFrom", value: "2026-03-01", fieldType: cxf.FieldTypeDate, wantUnchanged: true},
		{name: "invalid unchanged string date", field: "validFrom", value: "spring 2026", fieldType: cxf.FieldTypeString, wantError: true},
		{name: "incorrect date format", field: "expiryDate", value: "2026-3-1", fieldType: cxf.FieldTypeString, wantError: true},
		{name: "clear optional date", field: "expiryDate", value: "2027-12-31", fieldType: cxf.FieldTypeDate, clear: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			item, err := NewAPIKey("Service", cxf.APIKey{Type: cxf.CredentialTypeAPIKey})
			require.NoError(t, err)
			item.Credentials[0] = jsontext.Value(`{"type":"api-key","` + testCase.field + `":{"fieldType":"` + testCase.fieldType + `","value":"` + testCase.value + `"}}`)
			before := append(jsontext.Value(nil), item.Credentials[0]...)
			credential, index, err := item.APIKey()
			require.NoError(t, err)
			if testCase.clear {
				credential.ExpiryDate = nil
			}
			err = item.SetAPIKey(index, credential)
			if testCase.wantError {
				require.ErrorContains(t, err, "invalid date")
				require.Equal(t, before, item.Credentials[0], "rejected updates leave the item unchanged")
				return
			}
			require.NoError(t, err)
			if testCase.clear {
				updated, _, err := item.APIKey()
				require.NoError(t, err)
				require.Nil(t, updated.ExpiryDate)
				require.NotContains(t, string(item.Credentials[0]), `"expiryDate"`)
			}
			if testCase.wantUnchanged {
				require.Equal(t, before, item.Credentials[0], "valid unchanged credentials retain their original JSON")
			}
		})
	}
}
