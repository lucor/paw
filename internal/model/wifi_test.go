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

func TestWiFiItemRoundTripAndCredentialAccess(t *testing.T) {
	credential := cxf.WiFi{
		Type:                cxf.CredentialTypeWiFi,
		SSID:                &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "  Guest network\t"},
		Passphrase:          &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "  p a s s  "},
		NetworkSecurityType: &cxf.EditableField{FieldType: cxf.FieldTypeWiFiNetworkSecurityType, Value: cxf.WiFiNetworkSecurityTypeWPA3Personal},
		Hidden:              &cxf.EditableField{FieldType: cxf.FieldTypeBoolean, Value: "false"},
	}
	item, err := NewWiFi("Guest", credential)
	require.NoError(t, err)
	require.Equal(t, WiFiItemType, item.Metadata.Type)
	require.Equal(t, "Wi-Fi", WiFiItemType.Label())
	require.Equal(t, "wifi", WiFiItemType.String())
	require.NoError(t, item.Validate())

	item.Credentials = append([]jsontext.Value{jsontext.Value(`{"type":"note","content":{"fieldType":"string","value":"keep"}}`)}, item.Credentials...)
	decoded, err := DecodeCredentials(item.Credentials)
	require.NoError(t, err)
	require.Equal(t, 1, decoded.WiFiIndex)
	require.Equal(t, credential, *decoded.WiFi)
	accessed, index, err := item.WiFi()
	require.NoError(t, err)
	require.Equal(t, 1, index)
	require.Equal(t, credential, accessed)

	encoded, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	var restored Item
	require.NoError(t, json.Unmarshal(encoded, &restored))
	require.Equal(t, WiFiItemType, restored.Metadata.Type)
	got, _, err := restored.WiFi()
	require.NoError(t, err)
	require.Equal(t, credential, got)
	require.JSONEq(t, `{"type":"wifi","ssid":{"fieldType":"string","value":"  Guest network\t"},"networkSecurityType":{"fieldType":"wifi-network-security-type","value":"wpa3-personal"},"passphrase":{"fieldType":"concealed-string","value":"  p a s s  "},"hidden":{"fieldType":"boolean","value":"false"}}`, string(restored.Credentials[1]))
}

func TestWiFiNetworkSecurityTypeSuggestions(t *testing.T) {
	want := []string{
		cxf.WiFiNetworkSecurityTypeUnsecured,
		cxf.WiFiNetworkSecurityTypeWPAPersonal,
		cxf.WiFiNetworkSecurityTypeWPA2Personal,
		cxf.WiFiNetworkSecurityTypeWPA3Personal,
		cxf.WiFiNetworkSecurityTypeWEP,
	}
	suggestions := WiFiNetworkSecurityTypeSuggestions()
	require.Equal(t, want, suggestions)
	suggestions[0] = "changed"
	require.Equal(t, want, WiFiNetworkSecurityTypeSuggestions())
}

func TestSetWiFiPreservesUnknownPropertiesAndUnrelatedCredentials(t *testing.T) {
	original := jsontext.Value(`{
  "futureCredential" : { "keep": true },
  "hidden" : { "value" : "true", "fieldType" : "boolean" },
  "passphrase" : { "value" : "old secret", "fieldType" : "concealed-string" },
  "ssid" : { "value" : "old", "fieldType" : "string", "label" : "Network", "extensions" : [ { "name" : "example.test/field", "future" : "keep" } ], "futureField" : true },
  "type" : "wifi"
}`)
	item := &Item{Credentials: []jsontext.Value{
		jsontext.Value(`{"type":"note","content":{"fieldType":"string","value":"keep"}}`),
		original,
	}}
	credential, index, err := item.WiFi()
	require.NoError(t, err)
	require.Equal(t, 1, index)
	require.NoError(t, item.SetWiFi(index, credential))
	require.Equal(t, original, item.Credentials[index], "no-op updates preserve original JSON bytes")

	credential.SSID = UpdateOptionalEditableField(" New ", credential.SSID, cxf.FieldTypeString)
	credential.Passphrase = UpdateOptionalEditableField("new secret", credential.Passphrase, cxf.FieldTypeConcealedString)
	require.NoError(t, item.SetWiFi(index, credential))
	require.Contains(t, string(item.Credentials[1]), `"futureCredential":{"keep":true}`)
	require.Contains(t, string(item.Credentials[1]), `"futureField":true`)
	require.Contains(t, string(item.Credentials[1]), `"label":"Network"`)
	require.Contains(t, string(item.Credentials[1]), `"extensions":[{"name":"example.test/field","future":"keep"}]`)
	require.JSONEq(t, `{"type":"note","content":{"fieldType":"string","value":"keep"}}`, string(item.Credentials[0]))

	unchanged := append(jsontext.Value(nil), item.Credentials[1]...)
	require.NoError(t, item.SetWiFi(index, credential))
	require.Equal(t, unchanged, item.Credentials[1], "unchanged values retain their original JSON")
}

func TestWiFiOptionalFieldsAndHiddenValues(t *testing.T) {
	item, err := NewWiFi("Network", cxf.WiFi{Type: cxf.CredentialTypeWiFi})
	require.NoError(t, err)
	credential, index, err := item.WiFi()
	require.NoError(t, err)
	require.Equal(t, 0, index)
	require.Nil(t, credential.SSID)
	require.Nil(t, credential.Passphrase)
	require.Nil(t, credential.NetworkSecurityType)
	require.Nil(t, credential.Hidden)

	credential.SSID = UpdateOptionalEditableField("SSID", credential.SSID, cxf.FieldTypeString)
	credential.Passphrase = UpdateOptionalEditableField("x", credential.Passphrase, cxf.FieldTypeConcealedString)
	credential.NetworkSecurityType = UpdateOptionalEditableField("vendor-security", credential.NetworkSecurityType, cxf.FieldTypeWiFiNetworkSecurityType)
	credential.Hidden = UpdateOptionalEditableField("true", credential.Hidden, cxf.FieldTypeBoolean)
	require.NoError(t, item.SetWiFi(index, credential))
	credential, index, err = item.WiFi()
	require.NoError(t, err)
	require.Equal(t, 0, index)
	require.Equal(t, cxf.FieldTypeString, credential.SSID.FieldType)
	require.Equal(t, "SSID", credential.SSID.Value)
	require.Equal(t, cxf.FieldTypeConcealedString, credential.Passphrase.FieldType)
	require.Equal(t, cxf.FieldTypeWiFiNetworkSecurityType, credential.NetworkSecurityType.FieldType)
	require.Equal(t, "vendor-security", credential.NetworkSecurityType.Value)
	require.Equal(t, "true", credential.Hidden.Value)
	require.Equal(t, "x", credential.Passphrase.Value)

	credential.NetworkSecurityType = UpdateOptionalEditableField(cxf.WiFiNetworkSecurityTypeUnsecured, credential.NetworkSecurityType, cxf.FieldTypeWiFiNetworkSecurityType)
	require.NoError(t, item.SetWiFi(index, credential))
	credential, _, err = item.WiFi()
	require.NoError(t, err)
	require.Equal(t, cxf.WiFiNetworkSecurityTypeUnsecured, credential.NetworkSecurityType.Value)
	require.Equal(t, "x", credential.Passphrase.Value, "changing security type does not clear or modify the passphrase")

	credential.Hidden = UpdateOptionalEditableField("false", credential.Hidden, cxf.FieldTypeBoolean)
	require.NoError(t, item.SetWiFi(index, credential))
	credential, _, err = item.WiFi()
	require.NoError(t, err)
	require.Equal(t, "false", credential.Hidden.Value)
	credential.Hidden = UpdateOptionalEditableField("", credential.Hidden, cxf.FieldTypeBoolean)
	require.NoError(t, item.SetWiFi(index, credential))
	credential, _, err = item.WiFi()
	require.NoError(t, err)
	require.Nil(t, credential.Hidden)
	credential.Passphrase = UpdateOptionalEditableField("", credential.Passphrase, cxf.FieldTypeConcealedString)
	credential.SSID = UpdateOptionalEditableField("", credential.SSID, cxf.FieldTypeString)
	credential.NetworkSecurityType = UpdateOptionalEditableField("", credential.NetworkSecurityType, cxf.FieldTypeWiFiNetworkSecurityType)
	require.NoError(t, item.SetWiFi(index, credential))
	credential, _, err = item.WiFi()
	require.NoError(t, err)
	require.Nil(t, credential.SSID)
	require.Nil(t, credential.Passphrase)
	require.Nil(t, credential.NetworkSecurityType)
}

func TestSetWiFiRejectsInvalidUpdatesWithoutMutation(t *testing.T) {
	item, err := NewWiFi("Network", cxf.WiFi{Type: cxf.CredentialTypeWiFi})
	require.NoError(t, err)
	before := append(jsontext.Value(nil), item.Credentials[0]...)
	credential, index, err := item.WiFi()
	require.NoError(t, err)
	credential.Hidden = &cxf.EditableField{FieldType: cxf.FieldTypeBoolean, Value: "sometimes"}
	require.Error(t, item.SetWiFi(index, credential))
	require.Equal(t, before, item.Credentials[0])
	require.Error(t, item.SetWiFi(-2, cxf.WiFi{Type: cxf.CredentialTypeWiFi}))
	require.Equal(t, before, item.Credentials[0])
	require.Error(t, item.SetWiFi(1, cxf.WiFi{Type: cxf.CredentialTypeWiFi}))
	require.Equal(t, before, item.Credentials[0])

	unrelated := &Item{Credentials: []jsontext.Value{
		jsontext.Value(`{"type":"note","content":{"fieldType":"string","value":"keep"}}`),
	}}
	original := append(jsontext.Value(nil), unrelated.Credentials[0]...)
	require.ErrorContains(t, unrelated.SetWiFi(0, cxf.WiFi{Type: cxf.CredentialTypeWiFi}), "not Wi-Fi")
	require.Equal(t, original, unrelated.Credentials[0], "rejected replacement leaves original credential unchanged")
	require.NoError(t, unrelated.SetWiFi(-1, cxf.WiFi{Type: cxf.CredentialTypeWiFi}))
	_, appendedIndex, err := unrelated.WiFi()
	require.NoError(t, err)
	require.Equal(t, 1, appendedIndex)
	require.Equal(t, original, unrelated.Credentials[0])
}
