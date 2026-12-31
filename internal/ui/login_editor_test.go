// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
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

func loginEditorFixture(t *testing.T) *model.Item {
	t.Helper()
	item := detailFixture(t)
	totp := jsontext.Value(`{ "type":"totp", "secret":"JBSWY3DPEHPK3PXP", "algorithm":"sha1", "period":30, "digits":6, "issuer":"Example", "username":"alice", "future":{"keep":true} }`)
	item.Credentials = append(item.Credentials, totp)
	return item
}

func newTestLoginEditor(t *testing.T, item *model.Item, isNew bool) *LoginEditor {
	t.Helper()
	settings := model.NewDefaultSettings()
	settings.FaviconDownloader.Disabled = true
	editor, err := NewLoginEditor(context.Background(), item, LoginEditorOptions{
		IsNew:             isNew,
		FaviconDownloader: settings.FaviconDownloader,
	})
	require.NoError(t, err)
	return editor
}

// TestLoginEditorWebsiteProposal checks draft-only changes and exact imported duplicates.
func TestLoginEditorWebsiteProposal(t *testing.T) {
	fynetest.NewTempApp(t)
	// origin is the explicit HTTPS destination selected in the popup.
	const origin = "https://example.com"
	for _, websites := range [][]string{
		{},
		{"example.com"},
		{"other.example", "example.com", "example.com/path"},
		{"https://github.com/original", "example.com/path", "other.example"},
	} {
		item := loginEditorFixture(t)
		item.Scope.URLs = websites
		item.Metadata.Favicon = model.NewFavicon("github.com", []byte("icon"), "png")
		original := cloneItem(item)
		editor := newTestLoginEditor(t, item, false)
		first := editor.Websites[0]
		field := editor.proposeWebsite(origin)
		require.True(t, editor.IsDirty())
		require.Equal(t, origin, field.Text)
		require.Equal(t, original.Scope.URLs, item.Scope.URLs)
		updated, err := editor.UpdatedItem()
		require.NoError(t, err)
		require.Same(t, first, editor.Websites[0])
		switch len(websites) {
		case 0, 1:
			require.Len(t, editor.Websites, 1)
			require.Same(t, first, field)
			require.Equal(t, []string{origin}, updated.Scope.URLs)
		default:
			if websites[1] == "example.com" {
				require.Equal(t, []string{"other.example", origin, "example.com/path"}, updated.Scope.URLs)
			} else {
				require.Equal(t, []string{"https://github.com/original", "example.com/path", "other.example", origin}, updated.Scope.URLs)
				require.Equal(t, original.Metadata.Favicon, updated.Metadata.Favicon)
			}
		}
		require.Equal(t, original.Credentials, updated.Credentials)
	}
	item := loginEditorFixture(t)
	item.Scope.URLs = []string{"example.com", "example.com"}
	editor := newTestLoginEditor(t, item, false)
	editor.proposeWebsite(origin)
	_, err := editor.UpdatedItem()
	require.ErrorContains(t, err, "duplicate website")
	require.True(t, editor.HasValidationErrors())
	require.Equal(t, []string{origin, "example.com"}, editor.websiteValues())
}

// TestLoginEditorWebsiteProposalFocus checks that an appended field is visible in a short window.
func TestLoginEditorWebsiteProposalFocus(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	item := loginEditorFixture(t)
	for index := range 12 {
		item.Scope.URLs = append(item.Scope.URLs, "https://example.org/"+strconv.Itoa(index))
	}
	editor := newTestLoginEditor(t, item, false)
	field := editor.proposeWebsite("https://accounts.example.org")
	window.SetContent(editor.View)
	window.Resize(fyne.NewSize(400, 350))
	editor.focusWebsite(window.Canvas(), field)
	require.Same(t, field, window.Canvas().Focused())
	driver := fyne.CurrentApp().Driver()
	top := driver.AbsolutePositionForObject(field).Y - driver.AbsolutePositionForObject(editor.scroll).Y
	require.GreaterOrEqual(t, top, float32(0))
	require.LessOrEqual(t, top+field.Size().Height, editor.scroll.Size().Height)
}

func TestLoginEditorControlsAndInteractions(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	editor := newTestLoginEditor(t, loginEditorFixture(t), false)
	window.SetContent(editor.View)
	window.Resize(fyne.NewSize(430, 926))
	require.True(t, editor.Password.strength.Visible())
	require.Equal(t, "Edit login", editor.headerTitle.Text)
	require.Nil(t, editor.Title.Validator)
	require.Nil(t, editor.Websites[0].Validator)

	buttons := map[string]*iconButton{}
	for _, object := range fynetest.LaidOutObjects(editor.View) {
		if button, ok := object.(*iconButton); ok {
			buttons[button.AccessibilityLabel()] = button
		}
	}
	require.Contains(t, buttons, "Back")
	require.Contains(t, buttons, "Generate password")
	require.Contains(t, buttons, "Authenticator settings")
	require.NotContains(t, buttons, "Show TOTP secret", "the password entry supplies its native reveal control")
	var settingsIcon string
	fyne.DoAndWait(func() { settingsIcon = buttons["Authenticator settings"].Icon.Name() })
	require.Equal(t, icons.Settings2.Name(), settingsIcon)
	require.True(t, editor.Password.Entry.Password, "password should use Fyne's native masked entry")
	notesHeight := editor.Notes.MinSize().Height
	threeRows := widget.NewMultiLineEntry()
	threeRows.SetMinRowsVisible(3)
	require.Equal(t, threeRows.MinSize().Height, notesHeight, "optional login notes should start with three visible rows")
	editor.Notes.SetText(strings.Repeat("long optional note\n", 40))
	require.Equal(t, notesHeight, editor.Notes.MinSize().Height, "long optional notes should scroll inside the entry")
	require.NotNil(t, editor.TOTPSecret.Validator, "TOTP secret uses native focus-loss validation")
	require.NotNil(t, editor.TOTPSecret.ActionItem, "TOTP secret uses the native password reveal control")
	require.Less(t, editor.GenerateButton.Size().Height, editor.Password.Size().Height,
		"generator action should align with the entry instead of the strength row")
	generated := false
	editor.GenerateButton.OnTapped = func() { generated = true }
	fynetest.Tap(editor.GenerateButton)
	require.True(t, generated)

	require.Equal(t, "Save", editor.SaveButton.Text)
	formLabels := make([]string, len(editor.form.Items))
	for index, item := range editor.form.Items {
		formLabels[index] = item.Text
	}
	require.Equal(t, []string{"Title", "Username", "Password", "Websites", "Authenticator key", "Notes", ""}, formLabels)
	require.NotContains(t, auditTexts(editor.View), "Tags")
	addField := findButtonByText(t, editor.customFields.View, "Add field")
	require.NotNil(t, addField)
	require.Equal(t, icons.ListPlus.Name(), addField.Icon.Name())
	for _, object := range fynetest.LaidOutObjects(editor.View) {
		_, isNavigation := object.(*Navigation)
		require.False(t, isNavigation, "entry editor should hide bottom navigation")
	}
}

func TestLoginEditorPreviewUpdatesInitialAndUsesGenericIconWithoutLetters(t *testing.T) {
	fynetest.NewTempApp(t)
	editor := newTestLoginEditor(t, loginEditorFixture(t), false)
	require.NotNil(t, editor.favicon.initial)
	require.Equal(t, "G", editor.favicon.initial.Text)
	editor.Title.SetText("Example")
	require.Equal(t, "E", editor.favicon.initial.Text)
	editor.Title.SetText("123")
	require.Nil(t, editor.favicon.initial)
	require.Equal(t, icons.Login.Name(), editor.favicon.icon.Resource.Name())
	editor.Websites[0].SetText("")
	require.Equal(t, icons.Login.Name(), editor.favicon.icon.Resource.Name())
}

func TestLoginEditorKeepsStoredFaviconWhenDownloaderIsDisabled(t *testing.T) {
	fynetest.NewTempApp(t)
	installPawTheme(model.ThemeSystem)
	item := loginEditorFixture(t)
	favicon := darkFaviconFixture()
	item.Metadata.Favicon = favicon
	editor := newTestLoginEditor(t, item, false)
	require.Nil(t, editor.favicon.initial)
	require.Same(t, favicon, editor.favicon.icon.Resource)
	editor.Title.SetText("Example")
	require.Same(t, favicon, editor.favicon.icon.Resource)
	require.Nil(t, editor.favicon.initial)
}

func TestNewLoginEditorHeaderAndDirtyState(t *testing.T) {
	fynetest.NewTempApp(t)
	item, err := model.NewLogin("Untitled login", "", "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	editor := newTestLoginEditor(t, item, true)
	require.Equal(t, "New login", editor.headerTitle.Text)
	require.False(t, editor.IsDirty())
	editor.Title.SetText("Personal email")
	require.True(t, editor.IsDirty())
}

func TestLoginEditorUpdatesCredentialsAndPreservesTOTP(t *testing.T) {
	fynetest.NewTempApp(t)
	item := loginEditorFixture(t)
	originalTOTP := append(jsontext.Value(nil), item.Credentials[2]...)
	before, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	editor := newTestLoginEditor(t, item, false)
	editor.Title.SetText("GitHub work")
	editor.Username.SetText("work@example.com")
	editor.Password.Entry.SetText("new-synthetic-secret")
	editor.Websites[0].SetText("https://example.org")
	editor.Notes.SetText("Updated private note")

	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, item.ID, updated.ID)
	require.Equal(t, "GitHub work", updated.Title)
	require.Nil(t, updated.Subtitle)
	summary, err := updated.Summary()
	require.NoError(t, err)
	require.Equal(t, stringPointer("work@example.com"), summary.Subtitle)
	require.Equal(t, []string{"https://example.org"}, updated.Scope.URLs)
	decoded, err := model.DecodeCredentials(updated.Credentials)
	require.NoError(t, err)
	require.Equal(t, "work@example.com", decoded.BasicAuth.Username.Value)
	require.Equal(t, "new-synthetic-secret", decoded.BasicAuth.Password.Value)
	require.Equal(t, "Updated private note", decoded.Note.Content.Value)
	require.Equal(t, "JBSWY3DPEHPK3PXP", decoded.TOTP.Secret)
	var oldTOTP cxf.TOTP
	var newTOTP cxf.TOTP
	require.NoError(t, json.Unmarshal(item.Credentials[2], &oldTOTP))
	require.NoError(t, json.Unmarshal(updated.Credentials[2], &newTOTP))
	require.Equal(t, oldTOTP, newTOTP)
	require.Equal(t, originalTOTP, updated.Credentials[2], "unrelated edits preserve exact TOTP JSON")
	after, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	require.JSONEq(t, string(before), string(after))
}

func TestLoginEditorEquivalentTOTPSecretPreservesMetadata(t *testing.T) {
	fynetest.NewTempApp(t)
	item := loginEditorFixture(t)
	original := append(jsontext.Value(nil), item.Credentials[2]...)
	editor := newTestLoginEditor(t, item, false)
	editor.TOTPSecret.SetText("jbsw-y3dp-ehpk3pxp")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, original, updated.Credentials[2])
}

// TestLoginEditorTOTPSettingsUpdatePreservesMetadata checks that only the first authenticator's settings change.
func TestLoginEditorTOTPSettingsUpdatePreservesMetadata(t *testing.T) {
	fynetest.NewTempApp(t)
	item := loginEditorFixture(t)
	second := `{"type":"totp","secret":"MZXW6YTBOI======","algorithm":"sha256","period":45,"digits":8,"future":{"keep":true}}`
	item.Credentials = append(item.Credentials, jsontext.Value(second))
	editor := newTestLoginEditor(t, item, false)
	editor.totpSettings.Algorithm = "sha512"
	editor.totpSettings.Period = 47
	editor.totpSettings.Digits = 9
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Len(t, updated.Credentials, 4)
	require.Equal(t, second, string(updated.Credentials[3]))
	var saved map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(updated.Credentials[2], &saved))
	require.Contains(t, string(saved["issuer"]), "Example")
	require.Contains(t, string(saved["username"]), "alice")
	require.Contains(t, string(saved["future"]), `"keep":true`)
	credentials, err := model.DecodeCredentials(updated.Credentials)
	require.NoError(t, err)
	require.Equal(t, "sha512", credentials.TOTP.Algorithm)
	require.Equal(t, uint16(47), credentials.TOTP.Period)
	require.Equal(t, uint16(9), credentials.TOTP.Digits)
	require.Equal(t, "JBSWY3DPEHPK3PXP", credentials.TOTP.Secret)
}

func TestLoginEditorPreservesUsernameMetadata(t *testing.T) {
	for _, testCase := range []struct {
		name          string
		title         string
		username      string
		absent        bool
		wantUsername  string
		wantFieldType string
	}{
		{name: "title only", title: "Updated title", username: "dev@example.com", wantUsername: "dev@example.com", wantFieldType: "opaque-login-name"},
		{name: "changed username", title: "GitHub", username: "new@example.com", wantUsername: "new@example.com", wantFieldType: "opaque-login-name"},
		{name: "cleared username", title: "GitHub", username: "", wantUsername: "", wantFieldType: "opaque-login-name"},
		{name: "absent username filled", title: "GitHub", username: "new@example.com", absent: true, wantUsername: "new@example.com", wantFieldType: cxf.FieldTypeString},
		{name: "absent username stays absent", title: "GitHub", username: "", absent: true, wantUsername: "", wantFieldType: cxf.FieldTypeString},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fynetest.NewTempApp(t)
			item := loginEditorFixture(t)
			_, index, err := item.BasicAuth()
			require.NoError(t, err)
			item.Credentials[index] = test.BasicAuthCredentialFixture(t, "dev@example.com", "synthetic-secret", testCase.absent)
			beforeItem := cloneItem(item)
			editor := newTestLoginEditor(t, item, false)
			var beforeDecodedUsername *cxf.EditableField
			if editor.basicAuth.Username != nil {
				copy := *editor.basicAuth.Username
				beforeDecodedUsername = &copy
			}
			editor.Title.SetText(testCase.title)
			editor.Username.SetText(testCase.username)

			updated, err := editor.UpdatedItem()
			require.NoError(t, err)
			got, err := model.DecodeCredentials(updated.Credentials)
			require.NoError(t, err)
			if testCase.absent && testCase.username == "" {
				require.Nil(t, got.BasicAuth.Username)
			} else {
				require.NotNil(t, got.BasicAuth.Username)
				require.Equal(t, testCase.wantUsername, got.BasicAuth.Username.Value)
				require.Equal(t, testCase.wantFieldType, got.BasicAuth.Username.FieldType)
			}
			require.Equal(t, "synthetic-secret", got.BasicAuth.Password.Value)
			require.NotNil(t, got.Note, "unrelated credentials should remain present")
			require.NotNil(t, got.TOTP, "unrelated credentials should remain present")
			if !testCase.absent {
				test.AssertUsernameMetadata(t, *got.BasicAuth.Username, updated.Credentials[index])
			}
			require.Equal(t, beforeDecodedUsername, editor.basicAuth.Username, "the editor's decoded username must not be mutated")
			before, err := json.Marshal(beforeItem, json.Deterministic(true))
			require.NoError(t, err)
			after, err := json.Marshal(item, json.Deterministic(true))
			require.NoError(t, err)
			require.Equal(t, before, after, "the original item must not be mutated")
		})
	}
}

// TestLoginEditorPreservesRawNoteCredentialWhenContentIsUnchanged checks the component no-op path.
func TestLoginEditorPasswordOnlyEditPreservesAbsentUsername(t *testing.T) {
	fynetest.NewTempApp(t)
	item := loginEditorFixture(t)
	_, index, err := item.BasicAuth()
	require.NoError(t, err)
	item.Credentials[index] = test.BasicAuthCredentialFixture(t, "", "synthetic-secret", true)
	editor := newTestLoginEditor(t, item, false)
	editor.Password.Entry.SetText("updated-secret")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	credentials, err := model.DecodeCredentials(updated.Credentials)
	require.NoError(t, err)
	require.Nil(t, credentials.BasicAuth.Username)
	require.Equal(t, "updated-secret", credentials.BasicAuth.Password.Value)
}

func TestLoginEditorPreservesRawNoteCredentialWhenContentIsUnchanged(t *testing.T) {
	fynetest.NewTempApp(t)
	item := loginEditorFixture(t)
	raw := jsontext.Value(`{"type":"note","content":{"id":"YWJj","fieldType":"concealed-string","value":"Personal account for development.","label":"Original label","futureContent":{"keep":true}},"futureCredential":{"keep":true}}`)
	item.Credentials[1] = raw
	editor := newTestLoginEditor(t, item, false)
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, raw, updated.Credentials[1])
}

func TestLoginEditorAddsTOTPUsingStandardDefaults(t *testing.T) {
	fynetest.NewTempApp(t)
	item, err := model.NewLogin("GitHub", "dev@example.com", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	settings := model.NewDefaultSettings()
	settings.FaviconDownloader.Disabled = true
	editor, err := NewLoginEditor(context.Background(), item, LoginEditorOptions{
		IsNew:             true,
		FaviconDownloader: settings.FaviconDownloader,
	})
	require.NoError(t, err)
	const enteredSecret = "jbsw \ty3dp-\nehpk3pxp"
	editor.TOTPSecret.SetText(enteredSecret)
	require.Equal(t, enteredSecret, editor.TOTPSecret.Text, "editing preserves the user's input")
	editor.Title.SetText("GitHub")
	require.True(t, editor.IsDirty())
	require.True(t, editor.TOTPSecret.Password, "TOTP secret should be masked by default")
	reveal, ok := editor.TOTPSecret.ActionItem.(fyne.Tappable)
	require.True(t, ok, "password entry reveal control should be tappable")
	fynetest.Tap(reveal)
	require.False(t, editor.TOTPSecret.Password)
	fynetest.Tap(reveal)
	require.True(t, editor.TOTPSecret.Password)

	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	decoded, err := model.DecodeCredentials(updated.Credentials)
	require.NoError(t, err)
	require.Equal(t, "JBSWY3DPEHPK3PXP", decoded.TOTP.Secret)
	require.Equal(t, cxf.CredentialTypeTOTP, decoded.TOTP.Type)
	require.Equal(t, strings.ToLower(string(paw.TOTPHashDefault)), decoded.TOTP.Algorithm)
	require.Equal(t, uint16(paw.TOTPIntervalDefault), decoded.TOTP.Period)
	require.Equal(t, uint16(paw.TOTPDigitsDefault), decoded.TOTP.Digits)
}

func TestLegacyTOTPPreferencesDoNotAffectNewAuthenticatorDefaults(t *testing.T) {
	fynetest.NewTempApp(t)
	var persisted struct {
		Settings *model.Settings `json:"settings"`
	}
	require.NoError(t, json.Unmarshal([]byte(`{"settings":{"totp":{"hash":"SHA256","digits":8,"interval":45}}}`), &persisted))
	require.NotNil(t, persisted.Settings)
	item, err := model.NewLogin("GitHub", "dev@example.com", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	editor, err := NewLoginEditor(context.Background(), item, LoginEditorOptions{
		IsNew:             true,
		FaviconDownloader: persisted.Settings.FaviconDownloader,
	})
	require.NoError(t, err)
	editor.Title.SetText("GitHub")
	editor.TOTPSecret.SetText("JBSWY3DPEHPK3PXP")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	decoded, err := model.DecodeCredentials(updated.Credentials)
	require.NoError(t, err)
	require.Equal(t, strings.ToLower(string(paw.TOTPHashDefault)), decoded.TOTP.Algorithm)
	require.Equal(t, uint16(paw.TOTPDigitsDefault), decoded.TOTP.Digits)
	require.Equal(t, uint16(paw.TOTPIntervalDefault), decoded.TOTP.Period)
}

func TestTOTPSecretNormalizationPreservesInvalidCharacters(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		input string
		want  string
	}{
		{name: "canonical", input: "JBSWY3DPEHPK3PXP", want: "JBSWY3DPEHPK3PXP"},
		{name: "whitespace-and-case", input: "jbsw \ty3dp\r\nehpk3pxp", want: "JBSWY3DPEHPK3PXP"},
		{name: "mixed-case", input: "JbswY3dpehpk3pxp", want: "JBSWY3DPEHPK3PXP"},
		{name: "hyphen-separated", input: "jbsw-y3dpehpk3pxp", want: "JBSWY3DPEHPK3PXP"},
		{name: "ambiguous-digit-preserved", input: "JBSW0Y3DPEHPK3PXP", want: "JBSW0Y3DPEHPK3PXP"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			require.Equal(t, testCase.want, model.NormalizeTOTPSecret(testCase.input))
		})
	}

	fynetest.NewTempApp(t)
	editor := newTestLoginEditor(t, loginEditorFixture(t), false)
	require.Error(t, editor.validateTOTPSecret("JBSW!Y3DPEHPK3PXP"), "invalid characters must remain invalid")
	require.NoError(t, editor.validateTOTPSecret("JBSW-Y3DPEHPK3PXP"), "hyphens are removed as formatting separators")
}

func TestLoginEditorValidatesTOTPSecretInput(t *testing.T) {
	fynetest.NewTempApp(t)
	editor := newTestLoginEditor(t, loginEditorFixture(t), false)
	for _, testCase := range []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "explicitly empty", input: "", wantErr: false},
		{name: "hyphens only", input: "---", wantErr: true},
		{name: "whitespace only", input: " \t\n", wantErr: true},
		{name: "removable separators only", input: "- \t-\n", wantErr: true},
		{name: "valid secret with hyphens", input: "jbsw-y3dp-ehpk3pxp", wantErr: false},
		{name: "valid secret with whitespace", input: "jbsw y3dp\tehpk3pxp", wantErr: false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			err := editor.validateTOTPSecret(testCase.input)
			if testCase.wantErr {
				require.EqualError(t, err, "enter a valid secret")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestTOTPSettingsDialogUsesStandardDefaultsAndAppliesOnlyOnApply(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	item, err := model.NewLogin("GitHub", "dev@example.com", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	editor, err := NewLoginEditor(context.Background(), item, LoginEditorOptions{
		IsNew:             true,
		FaviconDownloader: model.NewDefaultSettings().FaviconDownloader,
	})
	require.NoError(t, err)
	require.Equal(t, strings.ToLower(string(paw.TOTPHashDefault)), editor.totpSettings.Algorithm)
	require.Equal(t, uint16(paw.TOTPDigitsDefault), editor.totpSettings.Digits)
	require.Equal(t, uint16(paw.TOTPIntervalDefault), editor.totpSettings.Period)

	showTOTPSettingsDialog(editor, window)
	popup := totpDialogOverlay(window)
	require.NotNil(t, popup)
	require.Contains(t, totpDialogTexts(popup), totpSettingsDialogTitle)
	algorithm, digits := totpDialogSelects(t, popup)
	algorithmValue, digitsValue := totpDialogSelections(algorithm, digits)
	require.Equal(t, string(paw.TOTPHashDefault), algorithmValue)
	require.Equal(t, strconv.Itoa(paw.TOTPDigitsDefault), digitsValue)
	require.Equal(t, paw.TOTPIntervalDefault, totpDialogInterval(t, popup))
	require.Contains(t, totpDialogTexts(popup), "Interval")
	var intervalLabelWidth, intervalLabelMinimum float32
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(popup) {
			if label, ok := object.(*widget.Label); ok && label.Text == "Interval" {
				intervalLabelWidth = label.Size().Width
				intervalLabelMinimum = label.MinSize().Width
			}
		}
	})
	require.GreaterOrEqual(t, intervalLabelWidth, intervalLabelMinimum)
	setTOTPDialogSelections(algorithm, digits, "SHA512", "9")
	fynetest.Tap(totpDialogButton(t, popup, icons.Plus))
	require.Equal(t, uint16(paw.TOTPIntervalDefault), editor.totpSettings.Period, "dialog edits remain isolated until Apply")
	fynetest.Tap(totpDialogAction(t, popup, "Apply"))
	require.Nil(t, totpDialogOverlay(window))
	require.Equal(t, "sha512", editor.totpSettings.Algorithm)
	require.Equal(t, uint16(9), editor.totpSettings.Digits)
	require.Equal(t, uint16(paw.TOTPIntervalDefault+totpIntervalStep), editor.totpSettings.Period)
	require.True(t, editor.IsDirty())

	showTOTPSettingsDialog(editor, window)
	popup = totpDialogOverlay(window)
	algorithm, digits = totpDialogSelects(t, popup)
	algorithmValue, digitsValue = totpDialogSelections(algorithm, digits)
	require.Equal(t, "SHA512", algorithmValue)
	require.Equal(t, "9", digitsValue)
	require.Equal(t, paw.TOTPIntervalDefault+totpIntervalStep, totpDialogInterval(t, popup))
	setTOTPDialogSelections(algorithm, digits, "SHA1", digitsValue)
	fynetest.Tap(totpDialogAction(t, popup, "Cancel"))
	require.Nil(t, totpDialogOverlay(window))
	require.Equal(t, "sha512", editor.totpSettings.Algorithm, "Cancel discards changes since opening")
}

func TestTOTPSettingsDialogLoadsStoredParametersAndPreservesNonFiveInterval(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	item := loginEditorFixture(t)
	var stored cxf.TOTP
	require.NoError(t, json.Unmarshal(item.Credentials[2], &stored))
	stored.Algorithm, stored.Digits, stored.Period = "sha512", 9, 47
	item.Credentials[2], _ = json.Marshal(stored, json.Deterministic(true))
	editor, err := NewLoginEditor(context.Background(), item, LoginEditorOptions{
		FaviconDownloader: model.NewDefaultSettings().FaviconDownloader,
	})
	require.NoError(t, err)
	require.Equal(t, stored, editor.totpSettings, "editing uses the stored parameters, not current defaults")
	updatedItem, err := editor.UpdatedItem()
	require.NoError(t, err)
	updatedCredentials, err := model.DecodeCredentials(updatedItem.Credentials)
	require.NoError(t, err)
	require.Equal(t, stored, *updatedCredentials.TOTP, "saving without changes preserves imported per-item parameters")

	showTOTPSettingsDialog(editor, window)
	popup := totpDialogOverlay(window)
	algorithm, digits := totpDialogSelects(t, popup)
	algorithmValue, digitsValue := totpDialogSelections(algorithm, digits)
	require.Equal(t, "SHA512", algorithmValue)
	require.Equal(t, "9", digitsValue)
	require.Equal(t, 47, totpDialogInterval(t, popup))
	fynetest.Tap(totpDialogButton(t, popup, icons.Plus))
	require.Equal(t, 52, totpDialogInterval(t, popup))
	fynetest.Tap(totpDialogAction(t, popup, "Cancel"))
	require.Equal(t, stored, editor.totpSettings)

	showTOTPSettingsDialog(editor, window)
	popup = totpDialogOverlay(window)
	algorithm, digits = totpDialogSelects(t, popup)
	setTOTPDialogSelections(algorithm, digits, "SHA1", "7")
	fynetest.Tap(totpDialogAction(t, popup, "Apply"))
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	decoded, err := model.DecodeCredentials(updated.Credentials)
	require.NoError(t, err)
	require.Equal(t, "sha1", decoded.TOTP.Algorithm)
	require.Equal(t, uint16(7), decoded.TOTP.Digits)
	require.Equal(t, uint16(47), decoded.TOTP.Period, "Apply preserves valid intervals that are not a multiple of five")
}

// TestTOTPSettingsDialogRejectsUnsupportedParameters checks visible OTP validation.
func TestTOTPSettingsDialogRejectsUnsupportedParameters(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	editor := newTestLoginEditor(t, loginEditorFixture(t), false)
	editor.totpSettings.Algorithm = "unsupported"
	showTOTPSettingsDialog(editor, window)
	popup := totpDialogOverlay(window)
	fynetest.Tap(totpDialogAction(t, popup, "Apply"))
	require.NotNil(t, totpDialogOverlay(window), "invalid settings keep the dialog open")
	require.Contains(t, totpDialogTexts(popup), "select a supported OTP algorithm")
	require.Equal(t, "unsupported", editor.totpSettings.Algorithm, "Cancel preserves the editor's current value")
	fynetest.Tap(totpDialogAction(t, popup, "Cancel"))

	editor.totpSettings.Algorithm = "sha1"
	editor.totpSettings.Digits = 11
	showTOTPSettingsDialog(editor, window)
	popup = totpDialogOverlay(window)
	fynetest.Tap(totpDialogAction(t, popup, "Apply"))
	require.Contains(t, totpDialogTexts(popup), "select a supported number of OTP digits")
	fynetest.Tap(totpDialogAction(t, popup, "Cancel"))
}

// TestLoginEditorReportsOTPSaveFailure checks the error surfaced by the editor.
func TestLoginEditorReportsOTPSaveFailure(t *testing.T) {
	fynetest.NewTempApp(t)
	editor := newTestLoginEditor(t, loginEditorFixture(t), false)
	editor.TOTPSecret.SetText("MZXW6YTBOI======")
	editor.totpIndex = len(editor.item.Credentials)
	_, err := editor.UpdatedItem()
	require.EqualError(t, err, "cannot save OTP credential")
}

func TestTOTPSettingsUseSharedParameterRanges(t *testing.T) {
	require.Equal(t, []string{"5", "6", "7", "8", "9", "10"}, totpDigitOptions)
	current := cxf.TOTP{Type: cxf.CredentialTypeTOTP, Algorithm: "sha1", Digits: 6, Period: 30}
	for _, algorithm := range []string{"SHA1", "SHA256", "SHA512"} {
		updated, err := validatedTOTPSettings(current, algorithm, "6", 30)
		require.NoError(t, err)
		require.Equal(t, strings.ToLower(algorithm), updated.Algorithm)
	}
	for _, digits := range []int{paw.TOTPDigitsMinimum, paw.TOTPDigitsMaximum} {
		for _, interval := range []int{paw.TOTPIntervalMinimum, paw.TOTPIntervalMaximum} {
			updated, err := validatedTOTPSettings(current, string(paw.SHA1), strconv.Itoa(digits), interval)
			require.NoError(t, err)
			require.Equal(t, uint16(digits), updated.Digits)
			require.Equal(t, uint16(interval), updated.Period)
		}
	}
	for _, digits := range []int{paw.TOTPDigitsMinimum - 1, paw.TOTPDigitsMaximum + 1} {
		_, err := validatedTOTPSettings(current, string(paw.SHA1), strconv.Itoa(digits), paw.TOTPIntervalMinimum)
		require.Error(t, err)
	}
	for _, interval := range []int{paw.TOTPIntervalMinimum - 1, paw.TOTPIntervalMaximum + 1} {
		_, err := validatedTOTPSettings(current, string(paw.SHA1), "6", interval)
		require.Error(t, err)
	}
	_, err := validatedTOTPSettings(current, "sha1", "6", 30)
	require.Error(t, err, "algorithm validation remains case-sensitive")
}

func totpDialogSelects(t *testing.T, dialogObject fyne.CanvasObject) (*widget.Select, *widget.Select) {
	t.Helper()
	var algorithm, digits *widget.Select
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(dialogObject) {
			selectWidget, ok := object.(*widget.Select)
			if !ok {
				continue
			}
			if len(selectWidget.Options) == len(totpHashOptions) {
				algorithm = selectWidget
			} else if len(selectWidget.Options) == len(totpDigitOptions) {
				digits = selectWidget
			}
		}
	})
	require.NotNil(t, algorithm)
	require.NotNil(t, digits)
	return algorithm, digits
}

func totpDialogInterval(t *testing.T, dialogObject fyne.CanvasObject) int {
	t.Helper()
	var interval int
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(dialogObject) {
			if label, ok := object.(*widget.Label); ok && label.TextStyle.Monospace {
				interval, _ = strconv.Atoi(label.Text)
			}
		}
	})
	if interval != 0 {
		return interval
	}
	t.Fatal("TOTP interval stepper is missing")
	return 0
}

func totpDialogButton(t *testing.T, dialogObject fyne.CanvasObject, resource fyne.Resource) *widget.Button {
	t.Helper()
	var found *widget.Button
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(dialogObject) {
			if button, ok := object.(*widget.Button); ok && button.Icon != nil && button.Icon.Name() == resource.Name() {
				found = button
			}
		}
	})
	if found != nil {
		return found
	}
	t.Fatalf("TOTP dialog button %q is missing", resource.Name())
	return nil
}

func totpDialogAction(t *testing.T, dialogObject fyne.CanvasObject, title string) *widget.Button {
	t.Helper()
	var found *widget.Button
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(dialogObject) {
			if button, ok := object.(*widget.Button); ok && button.Text == title {
				found = button
			}
		}
	})
	if found != nil {
		return found
	}
	t.Fatalf("TOTP dialog action %q is missing", title)
	return nil
}

func totpDialogOverlay(window fyne.Window) fyne.CanvasObject {
	var overlay fyne.CanvasObject
	fyne.DoAndWait(func() { overlay = window.Canvas().Overlays().Top() })
	return overlay
}

func totpDialogTexts(view fyne.CanvasObject) []string {
	var texts []string
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(view) {
			if label, ok := object.(*widget.Label); ok && label.Visible() {
				texts = append(texts, label.Text)
			}
		}
	})
	return texts
}

func totpDialogSelections(algorithm, digits *widget.Select) (string, string) {
	var algorithmValue, digitsValue string
	fyne.DoAndWait(func() {
		algorithmValue = algorithm.Selected
		digitsValue = digits.Selected
	})
	return algorithmValue, digitsValue
}

func setTOTPDialogSelections(algorithm, digits *widget.Select, algorithmValue, digitsValue string) {
	fyne.DoAndWait(func() {
		algorithm.SetSelected(algorithmValue)
		digits.SetSelected(digitsValue)
	})
}

func TestLoginEditorUpdatesAndRemovesTOTP(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	item := loginEditorFixture(t)
	editor := newTestLoginEditor(t, item, false)
	window.SetContent(editor.View)
	window.Canvas().Focus(editor.TOTPSecret)
	editor.TOTPSecret.SetText("not base32!")
	require.False(t, editor.totpError.Visible(), "invalid text is not reported while the user is typing")
	window.Canvas().Focus(editor.Title)
	require.True(t, editor.totpError.Visible(), "invalid text is reported when the field loses focus")
	var errorSize fyne.Size
	fyne.DoAndWait(func() {
		errorSize = editor.totpError.Size()
	})
	require.Greater(t, errorSize.Height, float32(0), "validation error should occupy visible form layout space")
	if _, err := editor.UpdatedItem(); err == nil {
		t.Fatal("expected invalid TOTP secret to be rejected")
	}
	require.True(t, editor.totpError.Visible())
	require.Equal(t, "enter a valid secret", editor.totpError.Text)

	editor.TOTPSecret.SetText("MZXW6YTBOI======")
	editor.totpSettings.Algorithm = "sha512"
	editor.totpSettings.Period = 47
	editor.totpSettings.Digits = 9
	require.False(t, editor.totpError.Visible(), "a corrected secret clears the error immediately")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	decoded, err := model.DecodeCredentials(updated.Credentials)
	require.NoError(t, err)
	require.Equal(t, "MZXW6YTBOI======", decoded.TOTP.Secret)
	require.Equal(t, "sha512", decoded.TOTP.Algorithm)
	require.Equal(t, uint16(47), decoded.TOTP.Period)
	require.Equal(t, uint16(9), decoded.TOTP.Digits)
	var replacement map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(updated.Credentials[2], &replacement))
	require.NotContains(t, replacement, "issuer")
	require.NotContains(t, replacement, "username")
	require.NotContains(t, replacement, "future")

	editor.TOTPSecret.SetText("")
	updated, err = editor.UpdatedItem()
	require.NoError(t, err)
	decoded, err = model.DecodeCredentials(updated.Credentials)
	require.NoError(t, err)
	require.Nil(t, decoded.TOTP, "clearing the optional secret removes the TOTP credential")
}

func TestLoginEditorPutTOTPInputOutcomes(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		input      string
		withTOTP   bool
		wantErr    bool
		wantTOTP   bool
		wantSecret string
	}{
		{name: "empty removes existing credential", input: "", withTOTP: true, wantTOTP: false},
		{name: "empty leaves absent credential absent", input: "", withTOTP: false, wantTOTP: false},
		{name: "hyphens only rejected", input: "---", withTOTP: true, wantErr: true, wantTOTP: true},
		{name: "whitespace only rejected", input: " \t\n", withTOTP: true, wantErr: true, wantTOTP: true},
		{name: "combined separators rejected", input: "- \t-\n", withTOTP: true, wantErr: true, wantTOTP: true},
		{name: "invalid input leaves absent credential absent", input: "---", withTOTP: false, wantErr: true, wantTOTP: false},
		{name: "valid separated secret is normalized", input: "jbsw-y3dp ehpk3pxp", withTOTP: true, wantTOTP: true, wantSecret: "JBSWY3DPEHPK3PXP"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fynetest.NewTempApp(t)
			item := loginEditorFixture(t)
			if !testCase.withTOTP {
				item.Credentials = item.Credentials[:2]
			}
			original := cloneItem(item)
			editor := newTestLoginEditor(t, item, false)
			editor.TOTPSecret.SetText(testCase.input)

			err := editor.putTOTP(item)
			if testCase.wantErr {
				require.EqualError(t, err, "enter a valid secret")
				require.Equal(t, original, item, "invalid input leaves the item and TOTP credential unchanged")
				return
			}
			require.NoError(t, err)
			decoded, err := model.DecodeCredentials(item.Credentials)
			require.NoError(t, err)
			if testCase.wantTOTP {
				require.NotNil(t, decoded.TOTP)
				require.Equal(t, testCase.wantSecret, decoded.TOTP.Secret)
			} else {
				require.Nil(t, decoded.TOTP)
			}
		})
	}
}

func TestLoginEditorValidatesTitleAndWebsite(t *testing.T) {
	fynetest.NewTempApp(t)
	editor := newTestLoginEditor(t, loginEditorFixture(t), false)
	editor.Title.SetText(" ")
	editor.Websites[0].SetText("http://example.org")
	_, err := editor.UpdatedItem()
	require.EqualError(t, err, "title is required")
	require.True(t, editor.titleError.Visible())
	require.True(t, editor.websiteError.Visible())
	editor.Title.SetText("GitHub")
	require.False(t, editor.titleError.Visible())
	editor.Websites[0].SetText("http://example.org")
	_, err = editor.UpdatedItem()
	require.EqualError(t, err, "website must use HTTPS")
	require.True(t, editor.websiteError.Visible())
	editor.Websites[0].SetText("https://example.org")
	require.False(t, editor.websiteError.Visible())
	_, err = editor.UpdatedItem()
	require.NoError(t, err)
}

func TestLoginEditorGolden(t *testing.T) {
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		t.Run(variantName(variant), func(t *testing.T) {
			app := fynetest.NewTempApp(t)
			app.Settings().SetTheme(variantTheme{Theme: theme.DefaultTheme(), variant: variant})
			window := fynetest.NewTempWindow(t, nil)
			editor := newTestLoginEditor(t, loginEditorFixture(t), false)
			window.SetContent(editor.View)
			window.Resize(fyne.NewSize(430, 926))
			fynetest.LaidOutObjects(editor.View)
			fynetest.AssertImageMatches(t, "login-editor-"+variantName(variant)+".png", window.Canvas().Capture())
		})
	}
}

func TestLoginEditorWebsiteIsOptional(t *testing.T) {
	fynetest.NewTempApp(t)
	editor := newTestLoginEditor(t, loginEditorFixture(t), false)
	editor.Websites[0].SetText("")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Empty(t, updated.Scope.URLs)
	require.True(t, strings.TrimSpace(updated.Title) != "")
}

func TestLoginEditorMultipleWebsites(t *testing.T) {
	fynetest.NewTempApp(t)
	item := loginEditorFixture(t)
	item.Scope.URLs = []string{"http://imported.example/path", "https://second.example"}
	original := cloneItem(item)
	editor := newTestLoginEditor(t, item, false)
	require.Equal(t, []string{"http://imported.example/path", "https://second.example"}, editor.websiteValues())
	require.False(t, editor.IsDirty())
	fynetest.Tap(findButtonByText(t, editor.websiteRows, "Add website"))
	require.False(t, editor.IsDirty())
	editor.Websites[2].SetText("third.example")
	require.True(t, editor.IsDirty())
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, []string{"http://imported.example/path", "https://second.example", "https://third.example"}, updated.Scope.URLs)
	require.Equal(t, original, item)
	editor.Websites[2].SetText("https://second.example")
	_, err = editor.UpdatedItem()
	require.ErrorContains(t, err, "duplicate")
	require.True(t, editor.websiteError.Visible())
	editor.Websites[2].SetText("")
	require.False(t, editor.websiteError.Visible())
	require.False(t, editor.IsDirty())
}

func TestLoginEditorWebsiteRemovalAndFavicon(t *testing.T) {
	fynetest.NewTempApp(t)
	item := loginEditorFixture(t)
	item.Scope.URLs = []string{"https://github.com/original", "https://second.example"}
	item.Metadata.Favicon = model.NewFavicon("GITHUB.COM", []byte("icon"), "png")
	editor := newTestLoginEditor(t, item, false)
	original := item.Metadata.Favicon
	editor.Websites[1].SetText("https://other.example")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, original, updated.Metadata.Favicon)
	editor.Websites[0].SetText("https://GITHUB.COM/changed")
	updated, err = editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, original, updated.Metadata.Favicon)
	remove := func(index int) {
		row := editor.websiteRows.Objects[index].(*fyne.Container)
		for _, object := range row.Objects {
			if button, ok := object.(*iconButton); ok {
				fynetest.Tap(button)
				return
			}
		}
		t.Fatal("website remove button missing")
	}
	remove(0)
	updated, err = editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, []string{"https://other.example"}, updated.Scope.URLs)
	require.Nil(t, updated.Metadata.Favicon)
	remove(0)
	require.Len(t, editor.Websites, 1)
	require.Empty(t, editor.Websites[0].Text)
	updated, err = editor.UpdatedItem()
	require.NoError(t, err)
	require.Empty(t, updated.Scope.URLs)
	require.Nil(t, updated.Metadata.Favicon)
	require.NotNil(t, editor.favicon.initial)
	require.Equal(t, "G", editor.favicon.initial.Text)
}

// TestLoginEditorRetriesTransparentFavicon checks that returning to the original
// website can repair a blank icon without changing the saved URL.
func TestLoginEditorRetriesTransparentFavicon(t *testing.T) {
	item := detailFixture(t)
	item.Metadata.Favicon = transparentFaviconFixture(t)
	application, window, store, vault := newAttachmentApplication(t, item)
	installPawTheme(model.ThemeSystem)
	editor, err := NewLoginEditor(t.Context(), item, LoginEditorOptions{})
	require.NoError(t, err)
	window.SetContent(editor.View)
	logo := darkFaviconFixture()
	// downloadFavicon supplies the replacement only for the original host.
	editor.downloadFavicon = func(_ context.Context, address *url.URL) ([]byte, string, error) {
		if address.Hostname() != logo.Host {
			return nil, "", errors.New("no icon")
		}
		return logo.Data, logo.Format, nil
	}
	// changeWebsite simulates editing the primary field and leaving it.
	changeWebsite := func() {
		editor.Websites[0].SetText("https://other.example")
		editor.Websites[0].FocusLost()
		editor.Websites[0].SetText(item.Scope.URLs[0])
		editor.Websites[0].FocusLost()
	}
	fyne.DoAndWait(changeWebsite)
	var visible bool
	// readPreview captures the displayed icon on the UI thread.
	readPreview := func() {
		visible = editor.favicon.initial == nil && editor.favicon.icon.Resource == editor.faviconValue && editor.faviconValue != nil
	}
	// hasLogo waits for the asynchronous download to replace the initial.
	hasLogo := func() bool {
		fyne.DoAndWait(readPreview)
		return visible
	}
	require.Eventually(t, hasLogo, time.Second, 10*time.Millisecond)
	// saveLogin uses the application's normal persistence and detail view.
	saveLogin := func() {
		var updated *model.Item
		updated, err = editor.UpdatedItem()
		if err == nil {
			application.saveEditedItem(updated, false)
		}
	}
	fyne.DoAndWait(saveLogin)
	require.NoError(t, err)
	saved, err := store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	require.Equal(t, item.Scope.URLs, saved.Scope.URLs)
	require.Equal(t, logo, saved.Metadata.Favicon)
}

// TestLoginEditorRejectsStaleFaviconAfterReturningToHost keeps the latest favicon when requests finish out of order.
func TestLoginEditorRejectsStaleFaviconAfterReturningToHost(t *testing.T) {
	fynetest.NewTempApp(t)
	item, err := model.NewLogin("Test", "", "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	editor, err := NewLoginEditor(context.Background(), item, LoginEditorOptions{})
	require.NoError(t, err)
	type request struct {
		host   string
		result chan []byte
	}
	requests := make(chan request, 3)
	// downloadFavicon suspends each request until the test supplies its response.
	editor.downloadFavicon = func(_ context.Context, address *url.URL) ([]byte, string, error) {
		result := make(chan []byte, 1)
		requests <- request{host: address.Hostname(), result: result}
		return <-result, "svg", nil
	}
	fyne.DoAndWait(func() {
		editor.Websites[0].SetText("https://a.example")
		editor.Websites[0].FocusLost()
	})
	first := <-requests
	fyne.DoAndWait(func() {
		editor.Websites[0].SetText("https://b.example")
		editor.Websites[0].FocusLost()
	})
	second := <-requests
	fyne.DoAndWait(func() {
		editor.Websites[0].SetText("https://a.example")
		editor.Websites[0].FocusLost()
	})
	third := <-requests
	require.Equal(t, []string{"a.example", "b.example", "a.example"}, []string{first.host, second.host, third.host})
	requestGeneration, requestPending := loginEditorFaviconRequestState(editor)
	require.True(t, requestPending)
	fyne.DoAndWait(func() {
		editor.addWebsite("https://secondary.example")
		row := editor.websiteRows.Objects[1].(*fyne.Container)
		for _, object := range row.Objects {
			if button, ok := object.(*iconButton); ok {
				fynetest.Tap(button)
				break
			}
		}
	})
	gotGeneration, gotPending := loginEditorFaviconRequestState(editor)
	require.Equal(t, requestGeneration, gotGeneration, "secondary removal must not replace the primary request")
	require.Equal(t, requestPending, gotPending, "the applicable primary request remains in flight")
	latestSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="1" height="1"></svg>`)
	third.result <- latestSVG
	require.Eventually(t, func() bool {
		var value *model.Favicon
		fyne.DoAndWait(func() { value = editor.faviconValue })
		return value != nil && string(value.Data) == string(latestSVG)
	}, time.Second, 10*time.Millisecond)
	first.result <- []byte("stale-a")
	second.result <- []byte("stale-b")
	require.Never(t, func() bool {
		var value *model.Favicon
		fyne.DoAndWait(func() { value = editor.faviconValue })
		return value == nil || string(value.Data) != string(latestSVG)
	}, 200*time.Millisecond, 10*time.Millisecond)
	var updated *model.Item
	fyne.DoAndWait(func() { updated, err = editor.UpdatedItem() })
	require.NoError(t, err)
	require.Equal(t, latestSVG, updated.Metadata.Favicon.Data)
}

// TestLoginEditorDownloadsOnlyChangedPrimaryWhenEnabled verifies when the editor starts a download.
func TestLoginEditorDownloadsOnlyChangedPrimaryWhenEnabled(t *testing.T) {
	fynetest.NewTempApp(t)
	item := loginEditorFixture(t)
	item.Scope.URLs = []string{"https://primary.example", "https://secondary.example"}
	settings := model.FaviconDownloaderSettings{}
	editor, err := NewLoginEditor(context.Background(), item, LoginEditorOptions{FaviconDownloader: settings})
	require.NoError(t, err)
	calls := make(chan string, 2)
	// downloadFavicon records the requested host and simulates a failed request.
	editor.downloadFavicon = func(_ context.Context, address *url.URL) ([]byte, string, error) {
		calls <- address.Hostname()
		return nil, "", errors.New("synthetic download failure")
	}
	initialGeneration, initialPending := loginEditorFaviconRequestState(editor)
	fyne.DoAndWait(func() {
		editor.Websites[0].FocusLost()
		editor.Websites[1].SetText("https://secondary-changed.example")
		editor.Websites[1].FocusLost()
	})
	gotGeneration, gotPending := loginEditorFaviconRequestState(editor)
	require.Equal(t, initialGeneration, gotGeneration, "unchanged primary focus and secondary focus must not replace a request")
	require.Equal(t, initialPending, gotPending)
	select {
	case host := <-calls:
		t.Fatalf("unchanged primary or secondary entry initiated download for %q", host)
	default:
	}
	fyne.DoAndWait(func() {
		editor.Websites[0].SetText("https://new-primary.example")
		editor.Websites[0].FocusLost()
	})
	require.Equal(t, "new-primary.example", <-calls)
	updated, err := editor.UpdatedItem()
	require.NoError(t, err, "favicon download failure must not prevent saving the Login")
	require.Equal(t, []string{"https://new-primary.example", "https://secondary-changed.example"}, updated.Scope.URLs)

	disabled, err := NewLoginEditor(context.Background(), item, LoginEditorOptions{
		FaviconDownloader: model.FaviconDownloaderSettings{Disabled: true},
	})
	require.NoError(t, err)
	// downloadFavicon records any unexpected call while downloads are disabled.
	disabled.downloadFavicon = func(_ context.Context, address *url.URL) ([]byte, string, error) {
		calls <- address.Hostname()
		return nil, "", nil
	}
	_, disabledPending := loginEditorFaviconRequestState(disabled)
	fyne.DoAndWait(func() {
		disabled.Websites[0].SetText("https://new-primary.example")
		disabled.Websites[0].FocusLost()
	})
	_, gotPending = loginEditorFaviconRequestState(disabled)
	require.False(t, disabledPending)
	require.False(t, gotPending)
	select {
	case host := <-calls:
		t.Fatalf("disabled downloader initiated request for %q", host)
	default:
	}
}

// TestLoginEditorDownloadsWhenMatchingStoredFaviconIsEmpty verifies that missing image data can be replaced.
func TestLoginEditorDownloadsWhenMatchingStoredFaviconIsEmpty(t *testing.T) {
	fynetest.NewTempApp(t)
	item := loginEditorFixture(t)
	item.Scope.URLs = []string{"https://initial.example"}
	item.Metadata.Favicon = &model.Favicon{Host: "changed.example"}
	editor, err := NewLoginEditor(context.Background(), item, LoginEditorOptions{})
	require.NoError(t, err)
	requested := make(chan string, 1)
	// downloadFavicon captures the request started for the empty stored image.
	editor.downloadFavicon = func(_ context.Context, address *url.URL) ([]byte, string, error) {
		requested <- address.Hostname()
		return nil, "", errors.New("synthetic download failure")
	}

	fyne.DoAndWait(func() {
		editor.Websites[0].SetText("https://changed.example")
		editor.Websites[0].FocusLost()
	})
	select {
	case host := <-requested:
		require.Equal(t, "changed.example", host)
	case <-time.After(time.Second):
		t.Fatal("empty stored favicon blocked the download")
	}
}

// TestLoginEditorKeepsInitialWhenFaviconDownloadFails verifies the visible fallback after a failed request.
func TestLoginEditorKeepsInitialWhenFaviconDownloadFails(t *testing.T) {
	fynetest.NewTempApp(t)
	installPawTheme(model.ThemeSystem)
	item, err := model.NewLogin("GitHub", "", "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Scope = &cxf.CredentialScope{URLs: []string{"https://original.example"}, AndroidApps: []cxf.AndroidAppID{}}
	editor, err := NewLoginEditor(context.Background(), item, LoginEditorOptions{})
	require.NoError(t, err)
	requested := make(chan string, 1)
	// downloadFavicon reports a failure after recording the requested host.
	editor.downloadFavicon = func(_ context.Context, address *url.URL) ([]byte, string, error) {
		requested <- address.Hostname()
		return nil, "", errors.New("synthetic download failure")
	}

	fyne.DoAndWait(func() {
		editor.Websites[0].SetText("https://changed.example")
		editor.Websites[0].FocusLost()
	})
	require.Equal(t, "changed.example", <-requested)
	require.Eventually(t, func() bool {
		_, pending := loginEditorFaviconRequestState(editor)
		return !pending
	}, time.Second, 10*time.Millisecond, "the failed favicon request must finish before checking the fallback")
	var letter string
	fyne.DoAndWait(func() {
		if editor.favicon.initial != nil {
			letter = editor.favicon.initial.Text
		}
	})
	require.Equal(t, "G", letter, "a failed download leaves the title fallback visible")
}

// TestLoginEditorFaviconGuards checks skipped requests and a late success after cancellation.
func TestLoginEditorFaviconGuards(t *testing.T) {
	fynetest.NewTempApp(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	item := loginEditorFixture(t)
	item.Scope.URLs = []string{"https://github.com"}
	item.Metadata.Favicon = darkFaviconFixture()
	var editor *LoginEditor
	var err error
	// lateDownload simulates a successful response racing with editor cleanup.
	lateDownload := func(ctx context.Context, _ *url.URL) ([]byte, string, error) {
		<-ctx.Done()
		return item.Metadata.Favicon.Data, "png", nil
	}
	fyne.DoAndWait(func() {
		editor, err = NewLoginEditor(ctx, item, LoginEditorOptions{})
		if err == nil {
			editor.downloadFavicon = lateDownload
		}
	})
	require.NoError(t, err)
	for _, value := range []string{"", "http://example.org", "https://github.com/login"} {
		fyne.DoAndWait(func() {
			editor.Websites[0].SetText(value)
			editor.Websites[0].FocusLost()
		})
		_, pending := loginEditorFaviconRequestState(editor)
		require.False(t, pending, value)
	}
	var icon *model.Favicon
	fyne.DoAndWait(func() {
		icon = editor.faviconValue
		editor.Websites[0].SetText("https://example.org")
		editor.Websites[0].FocusLost()
	})
	require.Same(t, item.Metadata.Favicon, icon)
	_, pending := loginEditorFaviconRequestState(editor)
	require.True(t, pending)
	cancel()
	// finished waits until the UI has handled the late response.
	finished := func() bool {
		_, pending := loginEditorFaviconRequestState(editor)
		return !pending
	}
	require.Eventually(t, finished, time.Second, 10*time.Millisecond)
	fyne.DoAndWait(func() { icon = editor.faviconValue })
	require.Nil(t, icon)
}

func loginEditorFaviconRequestState(editor *LoginEditor) (uint64, bool) {
	var generation uint64
	var pending bool
	fyne.DoAndWait(func() {
		generation = editor.faviconGeneration
		pending = editor.faviconPending
	})
	return generation, pending
}

func TestLoginEditorSaveButtonIsNative(t *testing.T) {
	fynetest.NewTempApp(t)
	editor := newTestLoginEditor(t, loginEditorFixture(t), false)
	require.NotNil(t, editor.SaveButton)
	require.Equal(t, "Save", editor.SaveButton.Text)
	require.Equal(t, widget.HighImportance, editor.SaveButton.Importance)
}
