// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"encoding/json/jsontext"
	"testing"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
)

func apiKeyEditorFixture(t *testing.T) *model.Item {
	t.Helper()
	item, err := model.NewAPIKey("Service", cxf.APIKey{
		Type:       cxf.CredentialTypeAPIKey,
		Key:        &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "  old-secret\n"},
		Username:   &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "alice"},
		KeyType:    &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Bearer"},
		URL:        &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "https://example.test"},
		ValidFrom:  &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2026-01-01"},
		ExpiryDate: &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2027-01-01"},
	})
	require.NoError(t, err)
	return item
}

func TestAPIKeyEditorFieldsAndMasking(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	editor, err := NewAPIKeyEditor(apiKeyEditorFixture(t), true)
	require.NoError(t, err)
	window.SetContent(editor.View)
	window.Resize(fyne.NewSize(430, 926))
	require.True(t, editor.APIKey.Password)
	require.Equal(t, "  old-secret\n", editor.APIKey.Text)
	labels := make([]string, len(editor.form.Items))
	for index, item := range editor.form.Items {
		labels[index] = item.Text
	}
	require.Equal(t, []string{"Title", "API key", "Username", "Key type", "URL", "Valid from", "Expiry date", ""}, labels)
	require.Contains(t, auditTexts(editor.View), "New API key")
}

func TestAPIKeyEditorCreatesAndEditsAllCXFFieldsWithoutMutatingOriginal(t *testing.T) {
	fynetest.NewTempApp(t)
	item := apiKeyEditorFixture(t)
	item.Credentials[0] = jsontext.Value(`{"type":"api-key","key":{"fieldType":"concealed-string","value":"  old-secret\n","label":"Token","extensions":[{"name":"example.test/field","data":{"keep":true}}],"futureField":{"keep":true}},"username":{"fieldType":"string","value":"alice"},"keyType":{"fieldType":"string","value":"Bearer"},"url":{"fieldType":"string","value":"https://example.test"},"validFrom":{"fieldType":"date","value":"2026-01-01"},"expiryDate":{"fieldType":"date","value":"2027-01-01"},"futureCredential":{"keep":true}}`)
	note := jsontext.Value(`{"type":"future","opaque":{"keep":true}}`)
	item.Credentials = append(item.Credentials, note)
	originalKey := append(jsontext.Value(nil), item.Credentials[0]...)
	originalOther := append(jsontext.Value(nil), item.Credentials[1]...)
	editor, err := NewAPIKeyEditor(item, false)
	require.NoError(t, err)
	editor.Title.SetText("Updated service")
	editor.APIKey.SetText("\tnew key  \n")
	editor.Username.SetText("bob")
	editor.KeyType.SetText("custom token")
	editor.URL.SetText("https://api.example.test/v2")
	editor.ValidFrom.SetText("2026-03-04")
	editor.ExpiryDate.SetText("2028-05-06")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, "Updated service", updated.Title)
	credential, index, err := updated.APIKey()
	require.NoError(t, err)
	require.Zero(t, index)
	require.Equal(t, "\tnew key  \n", credential.Key.Value)
	require.Equal(t, "bob", credential.Username.Value)
	require.Equal(t, "custom token", credential.KeyType.Value)
	require.Equal(t, "https://api.example.test/v2", credential.URL.Value)
	require.Equal(t, "2026-03-04", credential.ValidFrom.Value)
	require.Equal(t, "2028-05-06", credential.ExpiryDate.Value)
	require.Equal(t, originalKey, item.Credentials[0])
	require.Equal(t, originalOther, item.Credentials[1])
	require.Contains(t, string(updated.Credentials[0]), `"futureCredential":{"keep":true}`)
	require.Contains(t, string(updated.Credentials[0]), `"futureField":{"keep":true}`)
	require.Contains(t, string(updated.Credentials[0]), `"label":"Token"`)
	require.Contains(t, string(updated.Credentials[0]), `"extensions":[{"name":"example.test/field","data":{"keep":true}}]`)
	require.Equal(t, originalOther, updated.Credentials[1])
}

func TestAPIKeyEditorOptionalFieldsDateValidationAndDirtyTitleState(t *testing.T) {
	fynetest.NewTempApp(t)
	item, err := model.NewAPIKey("", cxf.APIKey{Type: cxf.CredentialTypeAPIKey})
	require.NoError(t, err)
	editor, err := NewAPIKeyEditor(item, true)
	require.NoError(t, err)
	require.False(t, editor.IsDirty())
	require.True(t, editor.SaveButton.Disabled())
	editor.Title.SetText(" ")
	_, err = editor.UpdatedItem()
	require.EqualError(t, err, "title is required")
	require.True(t, editor.HasValidationErrors())
	editor.Title.SetText("Service")
	require.False(t, editor.HasValidationErrors())
	require.True(t, editor.IsDirty())
	editor.ValidFrom.SetText("2026-02-30")
	_, err = editor.UpdatedItem()
	require.Error(t, err, "CXF rejects invalid date values")
	editor.ValidFrom.SetText("")
	editor.APIKey.SetText("\n ")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	credential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Nil(t, credential.Username)
	require.Nil(t, credential.KeyType)
	require.Nil(t, credential.URL)
	require.Nil(t, credential.ValidFrom)
	require.Nil(t, credential.ExpiryDate)
	require.Equal(t, "\n ", credential.Key.Value, "whitespace-only secrets are still values")
}

func TestAPIKeyEditorTitleOnlyEditKeepsCredentialJSON(t *testing.T) {
	fynetest.NewTempApp(t)
	item := apiKeyEditorFixture(t)
	item.Credentials[0] = jsontext.Value(`{"type":"api-key","key":{"fieldType":"concealed-string","value":"  old-secret\n","futureField":{"keep":true}},"futureCredential":{"keep":true}}`)
	original := append(jsontext.Value(nil), item.Credentials[0]...)
	editor, err := NewAPIKeyEditor(item, false)
	require.NoError(t, err)
	editor.Title.SetText("Renamed service")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, original, updated.Credentials[0])
	require.Equal(t, original, item.Credentials[0])
}

func TestAPIKeyEditorPastePreservesExactCredential(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	item := apiKeyEditorFixture(t)
	editor, err := NewAPIKeyEditor(item, false)
	require.NoError(t, err)
	window.SetContent(editor.View)

	want := "  aP1-key_β!€界  "
	clipboard := fyne.CurrentApp().Clipboard()
	clipboard.SetContent(want)
	editor.APIKey.TypedShortcut(&fyne.ShortcutSelectAll{})
	editor.APIKey.TypedShortcut(&fyne.ShortcutPaste{Clipboard: clipboard})

	require.True(t, editor.APIKey.Password)
	require.True(t, editor.IsDirty())
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	credential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Equal(t, want, credential.Key.Value)
}
