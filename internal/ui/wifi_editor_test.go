// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"encoding/json/jsontext"
	"testing"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	pawtest "go.lucor.dev/paw/internal/test"
)

func TestWiFiEditorFieldsHiddenStatesAndExactValues(t *testing.T) {
	fynetest.NewTempApp(t)
	item, err := model.NewWiFi("Network", cxf.WiFi{
		Type:                cxf.CredentialTypeWiFi,
		SSID:                &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "  Guest\tnetwork "},
		Passphrase:          &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "  secret\n"},
		NetworkSecurityType: &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "vendor-mode"},
		Hidden:              &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "false"},
	})
	require.NoError(t, err)
	editor, err := NewWiFiEditor(item, false)
	require.NoError(t, err)
	window := fynetest.NewTempWindow(t, editor.View)
	require.True(t, editor.Passphrase.Password)
	require.Equal(t, "  Guest\tnetwork ", editor.SSID.Text)
	require.Equal(t, "  secret\n", editor.Passphrase.Text)
	require.Equal(t, wifiHiddenNo, editor.Hidden.Selected)
	require.True(t, editor.additional.expanded, "explicit false expands additional fields")
	require.Equal(t, "Edit Wi-Fi", auditTexts(editor.View)[0])
	fynetest.Tap(editor.Security.ActionItem.(fyne.Tappable))
	pawtest.TapMenuItem(t, window, cxf.WiFiNetworkSecurityTypeWPA3Personal)
	require.Equal(t, cxf.WiFiNetworkSecurityTypeWPA3Personal, editor.Security.Text)
	editor.Security.SetText("vendor-mode")
	require.False(t, editor.IsDirty())
	editor.Title.SetText("Renamed network")
	require.True(t, editor.IsDirty())

	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	credential, _, err := updated.WiFi()
	require.NoError(t, err)
	require.Equal(t, item.Credentials, updated.Credentials, "no-op update preserves credential encoding")
	require.Equal(t, "Network", item.Title, "editing must not mutate the source item")
	require.Equal(t, cxf.FieldTypeString, credential.SSID.FieldType)
	require.Equal(t, cxf.FieldTypeString, credential.Passphrase.FieldType)
	require.Equal(t, cxf.FieldTypeString, credential.NetworkSecurityType.FieldType)
	require.Equal(t, cxf.FieldTypeString, credential.Hidden.FieldType)

	for _, state := range []struct{ selection, value string }{
		{wifiHiddenUnspecified, ""}, {wifiHiddenYes, "true"}, {wifiHiddenNo, "false"},
	} {
		editor.Hidden.SetSelected(state.selection)
		updated, err = editor.UpdatedItem()
		require.NoError(t, err)
		credential, _, err = updated.WiFi()
		require.NoError(t, err)
		if state.value == "" {
			require.Nil(t, credential.Hidden)
		} else {
			require.Equal(t, state.value, credential.Hidden.Value)
			require.Equal(t, cxf.FieldTypeString, credential.Hidden.FieldType)
		}
	}

	item, err = model.NewWiFi("Unspecified", cxf.WiFi{Type: cxf.CredentialTypeWiFi})
	require.NoError(t, err)
	emptyEditor, err := NewWiFiEditor(item, true)
	require.NoError(t, err)
	require.Equal(t, wifiHiddenUnspecified, emptyEditor.Hidden.Selected)
	require.False(t, emptyEditor.additional.expanded)
	require.Equal(t, []string{"Title", "SSID", "Passphrase", "", ""}, formItemLabels(emptyEditor.form))
}

func TestWiFiEditorPreservesPassphraseAndClearsOptionalFields(t *testing.T) {
	fynetest.NewTempApp(t)
	item, err := model.NewWiFi("Network", cxf.WiFi{
		Type:                cxf.CredentialTypeWiFi,
		SSID:                &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "SSID"},
		Passphrase:          &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "unchanged secret"},
		NetworkSecurityType: &cxf.EditableField{FieldType: cxf.FieldTypeWiFiNetworkSecurityType, Value: cxf.WiFiNetworkSecurityTypeWPA2Personal},
	})
	require.NoError(t, err)
	editor, err := NewWiFiEditor(item, false)
	require.NoError(t, err)
	editor.Security.SetText(cxf.WiFiNetworkSecurityTypeUnsecured)
	require.True(t, editor.IsDirty())
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	credential, _, err := updated.WiFi()
	require.NoError(t, err)
	require.Equal(t, "unchanged secret", credential.Passphrase.Value)
	require.Equal(t, cxf.FieldTypeConcealedString, credential.Passphrase.FieldType)
	require.Equal(t, cxf.WiFiNetworkSecurityTypeUnsecured, credential.NetworkSecurityType.Value)

	clearEditor, err := NewWiFiEditor(updated, false)
	require.NoError(t, err)
	clearEditor.SSID.SetText("")
	clearEditor.Passphrase.SetText("")
	clearEditor.Security.SetText("")
	cleared, err := clearEditor.UpdatedItem()
	require.NoError(t, err)
	credential, _, err = cleared.WiFi()
	require.NoError(t, err)
	require.Nil(t, credential.SSID)
	require.Nil(t, credential.Passphrase)
	require.Nil(t, credential.NetworkSecurityType)
}

func TestWiFiEditorPreservesMetadataExtensionsUnknownPropertiesAndOtherCredentials(t *testing.T) {
	fynetest.NewTempApp(t)
	for _, tc := range []struct {
		name      string
		value     string
		wantDirty bool
	}{
		{name: "unchanged", value: "  original SSID  ", wantDirty: false},
		{name: "changed", value: "  changed SSID  ", wantDirty: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item, err := model.NewWiFi("Network", cxf.WiFi{Type: cxf.CredentialTypeWiFi})
			require.NoError(t, err)
			item.Credentials[0] = jsontext.Value(`{"type":"wifi","ssid":{"id":"ZmllbGQ","fieldType":"string","value":"  original SSID  ","label":"Network name","extensions":[{"name":"example.com/field","retained":true}],"futureField":{"keep":true}},"passphrase":{"fieldType":"concealed-string","value":"original secret"},"networkSecurityType":{"fieldType":"string","value":"custom-security"},"futureCredential":{"keep":true}}`)
			apiKey, err := model.NewAPIKey("", cxf.APIKey{
				Type: cxf.CredentialTypeAPIKey,
				Key:  &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "other credential"},
			})
			require.NoError(t, err)
			apiCredentials, _, err := apiKey.APIKey()
			require.NoError(t, err)
			require.NoError(t, item.SetAPIKey(-1, apiCredentials))
			item.Extensions = append(item.Extensions, jsontext.Value(`{"name":"example.com/vendor","retained":true}`))
			metadata := item.Metadata
			extensions := append([]jsontext.Value(nil), item.Extensions...)
			originalCredential := append(jsontext.Value(nil), item.Credentials[0]...)
			otherCredential := append(jsontext.Value(nil), item.Credentials[1]...)
			editor, err := NewWiFiEditor(item, false)
			require.NoError(t, err)
			require.Equal(t, "  original SSID  ", editor.SSID.Text)
			require.False(t, editor.IsDirty())
			editor.SSID.SetText(tc.value)
			require.Equal(t, tc.wantDirty, editor.IsDirty())
			updated, err := editor.UpdatedItem()
			require.NoError(t, err)
			require.Equal(t, metadata, updated.Metadata)
			require.Equal(t, extensions, updated.Extensions)
			require.Equal(t, otherCredential, updated.Credentials[1])
			require.Equal(t, originalCredential, item.Credentials[0], "editing must not mutate the source item")
			require.Contains(t, string(updated.Credentials[0]), `"futureField":{"keep":true}`)
			require.Contains(t, string(updated.Credentials[0]), `"futureCredential":{"keep":true}`)
			require.Contains(t, string(updated.Credentials[0]), `"extensions":[{"name":"example.com/field","retained":true}]`)
			credential, _, err := updated.WiFi()
			require.NoError(t, err)
			require.Equal(t, tc.value, credential.SSID.Value)
			require.Equal(t, cxf.FieldTypeString, credential.SSID.FieldType)
			require.Equal(t, "ZmllbGQ", *credential.SSID.ID)
			require.Equal(t, "Network name", credential.SSID.Label)
		})
	}
}
