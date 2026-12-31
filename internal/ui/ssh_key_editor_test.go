// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"encoding/pem"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/test"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

func TestSSHKeyEditorControlsAndPrivateKeyDisclosure(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	item, _ := sshDetailFixture(t)
	editor, err := NewSSHKeyEditor(item, false)
	require.NoError(t, err)
	window.SetContent(editor.View)
	window.Resize(fyne.NewSize(430, 926))
	require.Equal(t, "Edit SSH key", editor.headerTitle.Text)
	require.True(t, editor.Passphrase.Password)
	require.Empty(t, editor.privateBox.Objects, "private key must be hidden initially")
	require.NotNil(t, icons.SSH)

	buttons := map[string]fyne.Tappable{}
	for _, object := range fynetest.LaidOutObjects(editor.View) {
		if button, ok := object.(interface{ AccessibilityLabel() string }); ok {
			if tappable, ok := object.(fyne.Tappable); ok {
				buttons[button.AccessibilityLabel()] = tappable
			}
		}
	}
	for _, label := range []string{"Back", "Show passphrase", "Copy passphrase", "Copy fingerprint", "Copy public key", "Export public key", "Reveal private key", "Copy private key", "Export private key"} {
		require.Contains(t, buttons, label)
	}
	labels := make([]string, len(editor.form.Items))
	for index, item := range editor.form.Items {
		labels[index] = item.Text
	}
	require.Equal(t, []string{"Title", "Comment", "Key passphrase"}, labels)
	require.NotContains(t, auditTexts(editor.View), "Tags")
	addField := findButtonByText(t, editor.customFields.View, "Add field")
	require.NotNil(t, addField)
	require.Equal(t, icons.ListPlus.Name(), addField.Icon.Name())
	for _, object := range fynetest.LaidOutObjects(editor.View) {
		_, isNavigation := object.(*Navigation)
		require.False(t, isNavigation)
	}
	fynetest.Tap(editor.RevealPassphraseButton)
	require.False(t, editor.Passphrase.Password, "the passphrase should be visible after Show")
	fynetest.Tap(editor.RevealPassphraseButton)
	require.True(t, editor.Passphrase.Password, "the passphrase should be masked again after Hide")

	scrollCountBefore := 0
	for _, object := range fynetest.LaidOutObjects(editor.View) {
		if _, ok := object.(*container.Scroll); ok {
			scrollCountBefore++
		}
	}
	fynetest.Tap(editor.RevealPrivateButton)
	require.NotNil(t, editor.privateLabel)
	require.True(t, strings.HasPrefix(editor.privateLabel.Text, "-----BEGIN OPENSSH PRIVATE KEY-----\n"))
	require.True(t, strings.HasSuffix(editor.privateLabel.Text, "-----END OPENSSH PRIVATE KEY-----\n"))
	require.True(t, editor.privateLabel.TextStyle.Monospace)
	require.True(t, editor.privateLabel.Selectable)
	require.Equal(t, fyne.TextWrapBreak, editor.privateLabel.Wrapping)
	scrollCount := 0
	for _, object := range fynetest.LaidOutObjects(editor.View) {
		if _, ok := object.(*container.Scroll); ok {
			scrollCount++
		}
	}
	require.Equal(t, scrollCountBefore, scrollCount, "revealing the key should not add a nested scroll container")
	fynetest.Tap(editor.RevealPrivateButton)
	require.Nil(t, editor.privateLabel)
	require.Empty(t, editor.privateBox.Objects)
}

func TestSSHKeyEditorLayoutAcrossWindowWidths(t *testing.T) {
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		t.Run(variantName(variant), func(t *testing.T) {
			app := fynetest.NewTempApp(t)
			app.Settings().SetTheme(variantTheme{Theme: theme.DefaultTheme(), variant: variant})
			window := fynetest.NewTempWindow(t, nil)
			item, _ := sshDetailFixture(t)
			editor, err := NewSSHKeyEditor(item, false)
			require.NoError(t, err)
			window.SetContent(editor.View)
			for _, size := range []fyne.Size{fyne.NewSize(440, 926), fyne.NewSize(320, 640)} {
				window.Resize(size)
				objects := fynetest.LaidOutObjects(editor.View)
				var keyHeading *widget.Label
				var replacementHint *widget.Label
				var keyHeadingRow *fyne.Container
				separators := 0
				for _, object := range objects {
					switch object := object.(type) {
					case *fyne.Container:
						for _, child := range object.Objects {
							if child == editor.keyType {
								keyHeadingRow = object
							}
						}
					case *widget.Label:
						if object.Text == "ED25519" {
							keyHeading = object
						}
						if strings.HasPrefix(object.Text, "Generate or import replaces the key") {
							replacementHint = object
						}
					case *widget.Separator:
						separators++
					}
				}
				require.NotNil(t, keyHeading)
				require.NotNil(t, replacementHint)
				require.NotNil(t, keyHeadingRow)
				require.Equal(t, fyne.TextWrapOff, keyHeading.Wrapping)
				require.Equal(t, fyne.TextWrapOff, replacementHint.Wrapping)
				require.Equal(t, "Generate or import replaces the key on save.", replacementHint.Text)
				require.Equal(t, fyne.TextWrapBreak, editor.publicPreview.Wrapping)
				require.Equal(t, 5, separators, "dividers should separate the key sections and custom fields from tags")

				driver := fyne.CurrentApp().Driver()
				keyHeadingRowPosition := driver.AbsolutePositionForObject(keyHeadingRow)
				keyHeadingPosition := driver.AbsolutePositionForObject(keyHeading)
				require.InDelta(t, keyHeadingRowPosition.X+keyHeadingRow.Size().Width,
					keyHeadingPosition.X+keyHeading.Size().Width, 1, "the algorithm should align to the right edge")
				generatePosition := driver.AbsolutePositionForObject(editor.GenerateButton)
				importPosition := driver.AbsolutePositionForObject(editor.ImportButton)
				require.InDelta(t, editor.GenerateButton.Size().Width, editor.ImportButton.Size().Width, 1)
				require.InDelta(t, editor.GenerateButton.Size().Height, editor.ImportButton.Size().Height, 1)
				require.InDelta(t, generatePosition.Y, importPosition.Y, 1)
				require.GreaterOrEqual(t, importPosition.X, generatePosition.X+editor.GenerateButton.Size().Width)
				require.LessOrEqual(t, importPosition.X+editor.ImportButton.Size().Width, size.Width)
				require.Equal(t, widget.MediumImportance, editor.GenerateButton.Importance)
				require.Equal(t, widget.MediumImportance, editor.ImportButton.Importance)
				require.Equal(t, icons.GenerateKey, editor.GenerateButton.Icon)
				require.Equal(t, icons.ImportKey, editor.ImportButton.Icon)
				hintPosition := driver.AbsolutePositionForObject(replacementHint)
				require.LessOrEqual(t, hintPosition.X+replacementHint.Size().Width, size.Width,
					"helper text should stay within the view width")
				require.LessOrEqual(t, fyne.MeasureText(replacementHint.Text, theme.Size(theme.SizeNameCaptionText), fyne.TextStyle{}).Width,
					replacementHint.Size().Width, "helper text should fit on one line")
			}
		})
	}
}

func TestSSHKeyEditorUpdatesCredentialsAndClearsSensitiveValues(t *testing.T) {
	fynetest.NewTempApp(t)
	item, originalKey := sshDetailFixture(t)
	item.Credentials[0] = test.SSHKeyCredentialFixture(t, originalKey)
	item.Tags = []string{"existing"}
	require.NoError(t, item.AppendCustomFields(cxf.CustomFields{
		Type: cxf.CredentialTypeCustomFields,
		Fields: []cxf.EditableField{{
			FieldType: cxf.FieldTypeString,
			Label:     "Environment",
			Value:     "Production",
		}},
	}))
	originalCredential := item.Credentials[0]
	original, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	editor, err := NewSSHKeyEditor(item, false)
	require.NoError(t, err)
	unchangedItem, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, originalCredential, unchangedItem.Credentials[0], "saving without edits must retain the original SSH credential JSON")
	editor.Title.SetText("Updated production key")
	editor.Passphrase.SetText("new passphrase")
	editor.AddToAgent.SetChecked(true)
	editor.tags.tags = append(editor.tags.tags, "deployment")
	editor.customFields.groups[0].fields[0].field.Value = "Staging"
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, item.ID, updated.ID)
	require.Equal(t, "Updated production key", updated.Title)
	require.True(t, updated.Metadata.AddToAgent)
	require.Equal(t, []string{"existing", "deployment"}, updated.Tags)
	updatedFields, err := updated.CustomFields()
	require.NoError(t, err)
	require.Equal(t, "Staging", updatedFields[0].Credential.Fields[0].Value)
	decoded, err := model.DecodeCredentials(updated.Credentials)
	require.NoError(t, err)
	require.Equal(t, originalKey.PrivateKey, decoded.SSHKey.PrivateKey)
	require.Equal(t, "new passphrase", decoded.BasicAuth.Password.Value)
	require.Equal(t, originalCredential, updated.Credentials[0], "editing other fields must retain the SSH credential JSON exactly")

	unchangedJSON, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	require.JSONEq(t, string(original), string(unchangedJSON), "the editor must not mutate its input item")
	require.True(t, editor.IsDirty())
	require.False(t, editor.HasValidationErrors())

	editor.ClearSensitive()
	require.Empty(t, editor.Passphrase.Text)
	require.Nil(t, editor.sshKey)
	require.False(t, editor.KeyReplaced())
	require.Empty(t, editor.initialPass)
	require.Empty(t, editor.KeyComment.Text)
	require.Empty(t, editor.initialComment)
	require.Nil(t, editor.KeyComment.OnChanged)
	require.False(t, editor.commentError.Visible())
	require.Empty(t, editor.publicText)
	require.Empty(t, editor.publicPreview.Text)
	require.Nil(t, editor.item)
	require.Nil(t, editor.CopyPrivateButton.OnTapped)
	afterClear, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	require.JSONEq(t, string(original), string(afterClear), "clearing the editor must not mutate its input item")
}

func TestSSHKeyEditorCommentValidationPreservationAndRepresentations(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	item, key := sshDetailFixture(t)
	item.Credentials[0] = test.SSHKeyCredentialFixture(t, key)
	original := append(jsontext.Value(nil), item.Credentials[0]...)
	editor, err := NewSSHKeyEditor(item, false)
	require.NoError(t, err)
	editor.ConnectWindow(window)
	require.Equal(t, "Deploy key", editor.KeyComment.Text)
	require.False(t, editor.IsDirty())
	unchanged, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, original, unchanged.Credentials[0])

	comment := "  Déploiement 雪  "
	editor.KeyComment.SetText(comment)
	require.True(t, editor.IsDirty())
	require.False(t, editor.KeyReplaced())
	require.Contains(t, editor.PublicKey(), " "+comment+"\n")
	privateText, err := editor.PrivateKeyText()
	require.NoError(t, err)
	originalCredential, err := item.SSHKey()
	require.NoError(t, err)
	originalPrivate, _, _, err := model.FormatSSHKey(originalCredential)
	require.NoError(t, err)
	require.NotEqual(t, originalPrivate, privateText, "the OpenSSH private-key encoding must include the current comment")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	decoded, err := model.DecodeCredentials(updated.Credentials)
	require.NoError(t, err)
	require.Equal(t, comment, decoded.SSHKey.KeyComment)
	require.Equal(t, key.PrivateKey, decoded.SSHKey.PrivateKey)
	require.Equal(t, original, item.Credentials[0], "comment edits must not mutate the source item")
	var originalProperties, updatedProperties map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(original, &originalProperties))
	require.NoError(t, json.Unmarshal(updated.Credentials[0], &updatedProperties))
	delete(originalProperties, "keyComment")
	delete(updatedProperties, "keyComment")
	require.Equal(t, originalProperties, updatedProperties, "comment edits must preserve every other credential property")

	editor.KeyComment.SetText("Deploy key")
	require.False(t, editor.IsDirty(), "reverting the comment should restore the unchanged state")
	unchanged, err = editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, original, unchanged.Credentials[0])

	editor.KeyComment.SetText("")
	require.True(t, editor.IsDirty(), "clearing a comment should mark the editor dirty")
	require.False(t, editor.KeyReplaced(), "clearing a comment must not stage a key replacement")
	require.NotContains(t, editor.PublicKey(), "Deploy key")
	cleared, err := editor.UpdatedItem()
	require.NoError(t, err)
	clearedCredential, err := cleared.SSHKey()
	require.NoError(t, err)
	require.Empty(t, clearedCredential.KeyComment)

	require.NoError(t, editor.RevealPrivateKey())
	require.NotNil(t, editor.privateLabel)
	editor.KeyComment.SetText("invalid\ncomment")
	require.Nil(t, editor.privateLabel, "changing a comment must hide a revealed private key")
	require.True(t, editor.HasValidationErrors())
	require.Empty(t, editor.PublicKey(), "invalid edited comments must not leave a stale public key")
	_, err = editor.PrivateKeyText()
	require.EqualError(t, err, "invalid SSH key comment")
	require.EqualError(t, editor.RevealPrivateKey(), "invalid SSH key comment")
	fyne.CurrentApp().Clipboard().SetContent("previous clipboard")
	fynetest.Tap(editor.CopyPublicButton)
	require.Equal(t, "previous clipboard", fyne.CurrentApp().Clipboard().Content())
	fynetest.Tap(editor.ExportPublicButton)
	require.Nil(t, window.Canvas().Overlays().Top(), "invalid comments must not export a stale public key")
	_, err = editor.UpdatedItem()
	require.EqualError(t, err, "invalid SSH key comment")
	require.True(t, editor.HasValidationErrors())
	editor.KeyComment.SetText("corrected")
	require.False(t, editor.HasValidationErrors())
	require.Contains(t, editor.PublicKey(), " corrected\n")
}

func TestSSHKeyEditorPreservesUnchangedInvalidLegacyComment(t *testing.T) {
	fynetest.NewTempApp(t)
	item, key := sshDetailFixture(t)
	key.KeyComment = "legacy\ncomment"
	raw, err := json.Marshal(key, json.Deterministic(true))
	require.NoError(t, err)
	item.Credentials[0] = raw
	original := append(jsontext.Value(nil), raw...)
	editor, err := NewSSHKeyEditor(item, false)
	require.NoError(t, err)
	require.Equal(t, "legacy\ncomment", editor.KeyComment.Text)
	unchanged, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, original, unchanged.Credentials[0])
	editor.Title.SetText("Renamed")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err, "unrelated edits must preserve an unchanged invalid legacy comment")
	require.Equal(t, original, updated.Credentials[0])
}

func TestSSHKeyEditorValidatesTitleAndTracksNewHeader(t *testing.T) {
	fynetest.NewTempApp(t)
	item, err := model.NewSSHKey("New SSH key", sshDetailFixtureKey(t), "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	editor, err := NewSSHKeyEditor(item, true)
	require.NoError(t, err)
	require.Equal(t, "New SSH key", editor.headerTitle.Text)
	require.Empty(t, editor.Title.Text)
	require.True(t, editor.SaveButton.Disabled())
	require.False(t, editor.IsDirty())
	editor.Title.SetText("  ")
	_, err = editor.UpdatedItem()
	require.EqualError(t, err, "title is required")
	require.True(t, editor.HasValidationErrors())
	editor.Title.SetText("Admin key")
	require.False(t, editor.SaveButton.Disabled())
	require.False(t, editor.HasValidationErrors())
	require.True(t, strings.HasPrefix(editor.PublicKey(), "ssh-ed25519 "))
}

func sshDetailFixtureKey(t *testing.T) cxf.SSHKey {
	t.Helper()
	_, key := sshDetailFixture(t)
	return key
}

func TestSSHKeyEditorGenerationUpdatesDisplayedAndSavedKey(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	item, originalKey := sshDetailFixture(t)
	item.Credentials[0] = test.SSHKeyCredentialFixture(t, originalKey)
	originalCredential := item.Credentials[0]
	editor, err := NewSSHKeyEditor(item, false)
	require.NoError(t, err)
	require.False(t, editor.KeyReplaced())
	editor.ConnectWindow(window)
	window.SetContent(editor.View)
	editor.Passphrase.SetText("keep this passphrase")
	editor.KeyComment.SetText("comment before generation")
	editor.PasswordSpec.Mode = paw.PassphrasePassword
	editor.PasswordSpec.Length = 5
	before := editor.Fingerprint()
	fynetest.Tap(editor.GenerateButton)
	require.True(t, editor.KeyReplaced())
	require.Equal(t, "comment before generation", editor.sshKey.KeyComment)
	editor.KeyComment.SetText("comment after generation")
	fynetest.Tap(editor.CopyPublicButton)
	require.Equal(t, editor.PublicKey(), fyne.CurrentApp().Clipboard().Content())
	privateOutput, err := editor.PrivateKeyText()
	require.NoError(t, err)
	fynetest.Tap(editor.CopyPrivateButton)
	clipboardPrivate := fyne.CurrentApp().Clipboard().Content()
	privateBlock, rest := pem.Decode([]byte(clipboardPrivate))
	require.NotNil(t, privateBlock)
	require.Empty(t, rest)
	require.True(t, bytes.Contains(privateBlock.Bytes, []byte("comment after generation")), "copied private key must use the current comment")
	require.True(t, bytes.Contains([]byte(privateOutput), []byte("BEGIN OPENSSH PRIVATE KEY")))
	require.NotEqual(t, before, editor.Fingerprint())
	require.Equal(t, editor.Fingerprint(), editor.fingerprintLabel.Text)
	fynetest.Tap(editor.CopyFingerprintButton)
	require.Equal(t, editor.Fingerprint(), fyne.CurrentApp().Clipboard().Content())
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	decoded, err := model.DecodeCredentials(updated.Credentials)
	require.NoError(t, err)
	_, public, fingerprint, err := model.FormatSSHKey(*decoded.SSHKey)
	require.NoError(t, err)
	require.Equal(t, editor.PublicKey(), public)
	require.Equal(t, editor.Fingerprint(), fingerprint)
	require.Equal(t, "keep this passphrase", decoded.BasicAuth.Password.Value)
	require.Equal(t, "comment after generation", decoded.SSHKey.KeyComment)
	settings := passwordSpecFromField(decoded.BasicAuth.Password)
	require.Equal(t, paw.PassphrasePassword, settings.Mode)
	require.Equal(t, 5, settings.Length)
	var saved map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(updated.Credentials[0], &saved))
	require.NotContains(t, saved, "futureCredential")
	require.NotContains(t, saved, "creationDate")
	require.NotContains(t, saved, "expiryDate")
	require.NotContains(t, saved, "keyGenerationSource")
	require.NotEqual(t, originalCredential, updated.Credentials[0])
}

func TestSSHKeyEditorTracksExplicitSameKeyReplacementAndFailure(t *testing.T) {
	fynetest.NewTempApp(t)
	item, key := sshDetailFixture(t)
	item.Credentials[0] = test.SSHKeyCredentialFixture(t, key)
	originalCredential := item.Credentials[0]
	editor, err := NewSSHKeyEditor(item, false)
	require.NoError(t, err)
	require.False(t, editor.KeyReplaced())
	require.Error(t, editor.SetCredential(cxf.SSHKey{}, ""))
	require.False(t, editor.KeyReplaced())
	require.Equal(t, originalCredential, item.Credentials[0])
	require.NoError(t, editor.SetCredential(key, ""))
	require.True(t, editor.KeyReplaced(), "explicitly importing the same key is still a replacement")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	var saved map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(updated.Credentials[0], &saved))
	require.NotContains(t, saved, "futureCredential", "same-key replacement must discard old unknown properties")
	require.NotContains(t, saved, "creationDate", "same-key replacement must discard old creation metadata")
	require.NotContains(t, saved, "expiryDate", "same-key replacement must discard old expiry metadata")
	require.NotContains(t, saved, "keyGenerationSource", "same-key replacement must discard old source metadata")
	require.NotEqual(t, originalCredential, updated.Credentials[0], "replacement serializes the supplied credential")
	require.Equal(t, originalCredential, item.Credentials[0], "replacement must not mutate the source item")
}

func TestSSHKeyImportPickerUsesSharedDesktopDefaults(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	item, _ := sshDetailFixture(t)
	editor, err := NewSSHKeyEditor(item, false)
	require.NoError(t, err)
	editor.ConnectWindow(window)
	window.Resize(fyne.NewSize(DefaultWindowWidth, DefaultWindowHeight))
	window.SetContent(editor.View)
	fynetest.Tap(editor.ImportButton)

	picker := window.Canvas().Overlays().Top()
	require.NotNil(t, picker)
	require.Equal(t, fyne.NewSize(DefaultWindowWidth, DefaultWindowHeight), picker.Size())
	var lists int
	for _, object := range fynetest.LaidOutObjects(picker) {
		if _, ok := object.(*widget.List); ok {
			lists++
		}
	}
	require.GreaterOrEqual(t, lists, 2)
	window.Canvas().Overlays().Remove(picker)
}
