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
	require.Equal(t, "2026-01-01", editor.ValidFrom.Text)
	require.Equal(t, "2027-01-01", editor.ExpiryDate.Text)
	require.Equal(t, "YYYY-MM-DD", editor.ValidFrom.PlaceHolder)
	require.Equal(t, "YYYY-MM-DD", editor.ExpiryDate.PlaceHolder)
	require.Equal(t, "https://api.example.com", editor.URL.PlaceHolder)
	require.Equal(t, "e.g. Bearer, JWT", editor.KeyType.PlaceHolder)
	require.Empty(t, editor.Title.PlaceHolder)
	require.Empty(t, editor.APIKey.PlaceHolder)
	require.Empty(t, editor.Username.PlaceHolder)
	require.False(t, editor.IsDirty())
	require.Equal(t, "  old-secret\n", editor.APIKey.Text)
	editor.Title.SetText("Existing dates")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	credential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Equal(t, "2026-01-01", credential.ValidFrom.Value, "locale display must preserve the calendar date")
	require.Equal(t, "2027-01-01", credential.ExpiryDate.Value, "locale display must preserve the calendar date")
	labels := make([]string, len(editor.form.Items))
	for index, item := range editor.form.Items {
		labels[index] = item.Text
	}
	require.Equal(t, []string{"Title", "API key", "", ""}, labels)
	require.True(t, editor.additional.expanded)
	require.Contains(t, auditTexts(editor.View), "New API key")
}

func TestAPIKeyEditorAdditionalFieldsDisclosureStateAndDirtyState(t *testing.T) {
	fynetest.NewTempApp(t)
	empty, err := model.NewAPIKey("", cxf.APIKey{Type: cxf.CredentialTypeAPIKey})
	require.NoError(t, err)
	editor, err := NewAPIKeyEditor(empty, true)
	require.NoError(t, err)
	require.False(t, editor.additional.expanded)
	require.False(t, editor.IsDirty())
	require.Empty(t, editor.KeyType.Text)
	require.Empty(t, editor.ValidFrom.Text)
	require.Empty(t, editor.ExpiryDate.Text)
	editor.additional.toggle()
	require.True(t, editor.additional.expanded)
	require.False(t, editor.IsDirty())
	editor.Username.SetText("entered while expanded")
	values := []string{editor.Username.Text, editor.KeyType.Text, editor.URL.Text, editor.ValidFrom.Text, editor.ExpiryDate.Text}
	editor.additional.toggle()
	require.False(t, editor.additional.expanded)
	require.True(t, editor.IsDirty())
	require.Equal(t, values, []string{editor.Username.Text, editor.KeyType.Text, editor.URL.Text, editor.ValidFrom.Text, editor.ExpiryDate.Text})
	editor.additional.toggle()
	require.True(t, editor.additional.expanded)
	require.Equal(t, values, []string{editor.Username.Text, editor.KeyType.Text, editor.URL.Text, editor.ValidFrom.Text, editor.ExpiryDate.Text})

	populated, err := model.NewAPIKey("Populated", cxf.APIKey{
		Type:      cxf.CredentialTypeAPIKey,
		URL:       &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "https://example.test"},
		ValidFrom: &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2026-01-01"},
	})
	require.NoError(t, err)
	populatedEditor, err := NewAPIKeyEditor(populated, false)
	require.NoError(t, err)
	require.True(t, populatedEditor.additional.expanded)
	require.False(t, populatedEditor.IsDirty())
	require.Equal(t, "2026-01-01", populatedEditor.ValidFrom.Text)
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
	window := fynetest.NewTempWindow(t, editor.View)
	window.Resize(fyne.NewSize(430, 926))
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

	clearEditor, err := NewAPIKeyEditor(updated, false)
	require.NoError(t, err)
	clearEditor.KeyType.SetText("")
	cleared, err := clearEditor.UpdatedItem()
	require.NoError(t, err)
	clearedCredential, _, err := cleared.APIKey()
	require.NoError(t, err)
	require.Nil(t, clearedCredential.KeyType)
}

func TestAPIKeyEditorOptionalFieldsDateValidationAndDirtyTitleState(t *testing.T) {
	fynetest.NewTempApp(t)
	item, err := model.NewAPIKey("", cxf.APIKey{Type: cxf.CredentialTypeAPIKey})
	require.NoError(t, err)
	editor, err := NewAPIKeyEditor(item, true)
	require.NoError(t, err)
	window := fynetest.NewTempWindow(t, editor.View)
	window.Resize(fyne.NewSize(430, 926))
	require.False(t, editor.IsDirty())
	require.True(t, editor.SaveButton.Disabled())
	editor.Title.SetText(" ")
	_, err = editor.UpdatedItem()
	require.EqualError(t, err, "title is required")
	require.True(t, editor.HasValidationErrors())
	editor.Title.SetText("Service")
	require.False(t, editor.HasValidationErrors())
	require.True(t, editor.IsDirty())
	validDate := "2026-02-28"
	editor.ValidFrom.SetText(validDate)
	_, err = editor.UpdatedItem()
	require.NoError(t, err)
	require.NoError(t, editor.ValidFrom.Validate())
	require.NoError(t, editor.ExpiryDate.Validate(), "empty optional date is valid")
	editor.ValidFrom.SetText("not a date")
	require.Error(t, editor.ValidFrom.Validate())
	_, err = editor.UpdatedItem()
	require.ErrorContains(t, err, "invalid date")
	require.False(t, editor.HasValidationErrors(), "date validation uses the existing error dialog path")
	editor.ValidFrom.SetText("")
	require.NoError(t, editor.ValidFrom.Validate(), "clearing a date clears its validation error")
	editor.ExpiryDate.SetText("2026-02-30")
	require.Error(t, editor.ExpiryDate.Validate(), "impossible calendar dates are invalid")
	editor.ExpiryDate.SetText("2026-03-01")
	require.NoError(t, editor.ExpiryDate.Validate(), "correcting an invalid date clears its validation error")
	editor.ExpiryDate.SetText("")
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
	item.Credentials[0] = jsontext.Value(`{"type":"api-key","key":{"fieldType":"concealed-string","value":"  old-secret\n","futureField":{"keep":true}},"validFrom":{"fieldType":"custom-date","value":"","label":"Empty date","futureDateMember":{"keep":true}},"expiryDate":{"fieldType":"date","value":"2027-01-01","label":"Expiry","futureDateMember":{"keep":true}},"url":{"fieldType":"string","value":"","label":"Empty URL","futureField":{"keep":true}},"keyType":{"fieldType":"custom-kind","value":"Private scheme","label":"Kind"},"futureCredential":{"keep":true}}`)
	original := append(jsontext.Value(nil), item.Credentials[0]...)
	editor, err := NewAPIKeyEditor(item, false)
	require.NoError(t, err)
	editor.Title.SetText("Renamed service")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, original, updated.Credentials[0])
	require.Equal(t, original, item.Credentials[0])
}

func TestAPIKeyEditorValidatesUnchangedDatesAndPreservesValidMetadata(t *testing.T) {
	fynetest.NewTempApp(t)
	item := apiKeyEditorFixture(t)
	item.Credentials[0] = jsontext.Value(`{"type":"api-key","validFrom":{"fieldType":"custom-date","value":"2026-03-01","label":"Start","futureField":{"keep":true}}}`)
	editor, err := NewAPIKeyEditor(item, false)
	require.NoError(t, err)
	require.NoError(t, editor.ValidFrom.Validate())
	editor.Title.SetText("Renamed service")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	updatedCredential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Equal(t, "2026-03-01", updatedCredential.ValidFrom.Value)
	require.Equal(t, "custom-date", updatedCredential.ValidFrom.FieldType)
	require.Equal(t, "Start", updatedCredential.ValidFrom.Label)
	require.Contains(t, string(updated.Credentials[0]), `"futureField":{"keep":true}`)

	item.Credentials[0] = jsontext.Value(`{"type":"api-key","validFrom":{"fieldType":"string","value":"spring 2026","label":"Start"}}`)
	editor, err = NewAPIKeyEditor(item, false)
	require.NoError(t, err)
	require.ErrorContains(t, editor.ValidFrom.Validate(), "invalid date")
	updated, err = editor.UpdatedItem()
	require.Nil(t, updated)
	require.ErrorContains(t, err, "invalid date")
	editor.ValidFrom.SetText("2026-02-30")
	require.ErrorContains(t, editor.ValidFrom.Validate(), "invalid date")
	editor.ValidFrom.SetText("2026-03-01")
	require.NoError(t, editor.ValidFrom.Validate())
	updated, err = editor.UpdatedItem()
	require.NoError(t, err)
	updatedCredential, _, err = updated.APIKey()
	require.NoError(t, err)
	require.Equal(t, cxf.FieldTypeString, updatedCredential.ValidFrom.FieldType)
	require.Equal(t, "Start", updatedCredential.ValidFrom.Label)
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
