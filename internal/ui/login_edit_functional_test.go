// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"testing"

	"fyne.io/fyne/v2"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

func TestLoginUsernameEditSavePersistsCredentialMetadata(t *testing.T) {
	for _, testCase := range []struct {
		name         string
		initial      string
		absent       bool
		submitted    string
		wantUsername string
		wantSubtitle *string
	}{
		{name: "updated", initial: "dev@example.com", submitted: "new@example.com", wantUsername: "new@example.com", wantSubtitle: stringPointer("new@example.com")},
		{name: "cleared", initial: "dev@example.com", submitted: "", wantSubtitle: nil},
		{name: "absent username remains absent", absent: true, submitted: "", wantUsername: "", wantSubtitle: nil},
		{name: "absent username is filled", absent: true, submitted: "new@example.com", wantUsername: "new@example.com", wantSubtitle: stringPointer("new@example.com")},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			item := loginEditorFixture(t)
			originalSubtitle := "Imported account"
			item.Subtitle = &originalSubtitle
			_, basicAuthIndex, err := item.BasicAuth()
			require.NoError(t, err)
			item.Credentials[basicAuthIndex] = test.BasicAuthCredentialFixture(t, testCase.initial, "synthetic-secret", testCase.absent)
			basicAuth, _, err := item.BasicAuth()
			require.NoError(t, err)
			originalPassword := basicAuth.Password
			originalNote := append(jsontext.Value(nil), item.Credentials[1]...)
			originalTOTP := append(jsontext.Value(nil), item.Credentials[2]...)
			_, store, vault, window := openFunctionalEditor(t, item)
			form := test.FindForm(t, test.WindowContent(t, window))
			test.SetFormEntry(t, form, "Username", testCase.submitted)
			test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))

			loaded := loadFunctionalItem(t, store, vault, item.ID)
			loadedAuth, loadedAuthIndex, err := loaded.BasicAuth()
			require.NoError(t, err)
			if testCase.absent && testCase.submitted == "" {
				require.Nil(t, loadedAuth.Username)
			} else {
				require.Equal(t, testCase.wantUsername, loadedAuth.Username.Value)
			}
			require.Equal(t, originalPassword, loadedAuth.Password, "the unaffected password remains unchanged")
			require.Equal(t, &originalSubtitle, loaded.Subtitle)
			loadedVault, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loadedVault.FindItem(item.Title, model.LoginItemType)
			require.NoError(t, err)
			require.Equal(t, testCase.wantSubtitle, summary.Subtitle)
			require.JSONEq(t, string(originalNote), string(loaded.Credentials[1]), "the unaffected note credential remains unchanged")
			require.JSONEq(t, string(originalTOTP), string(loaded.Credentials[2]), "the unaffected TOTP credential remains unchanged")
			if testCase.absent {
				if testCase.submitted != "" {
					require.Equal(t, cxf.FieldTypeString, loadedAuth.Username.FieldType)
					require.Nil(t, loadedAuth.Username.ID)
				}
				return
			}

			test.AssertUsernameMetadata(t, *loadedAuth.Username, loaded.Credentials[loadedAuthIndex])
			if testCase.wantUsername != "" {
				require.Contains(t, test.WindowText(t, window), testCase.wantUsername, "the saved item detail reflects the username")
			}
		})
	}
}

func TestLoginTOTPEditSavePersistsCredentialSemantics(t *testing.T) {
	for _, testCase := range []struct {
		name             string
		secret           string
		wantSecret       string
		updateParameters bool
		wantAlgorithm    string
		wantPeriod       uint16
		wantDigits       uint16
		preserveMetadata bool
		replaceTOTP      bool
		unchangedTOTP    bool
		title            string
	}{
		{name: "equivalent formatted secret preserves exact credential", secret: "jbsw-y3dp-ehpk3pxp", wantSecret: "JBSWY3DPEHPK3PXP", wantAlgorithm: "sha1", wantPeriod: 30, wantDigits: 6, preserveMetadata: true, unchangedTOTP: true, title: "GitHub updated"},
		{name: "settings action updates parameters and retains metadata", secret: "JBSWY3DPEHPK3PXP", wantSecret: "JBSWY3DPEHPK3PXP", updateParameters: true, wantAlgorithm: "sha512", wantPeriod: 35, wantDigits: 8, preserveMetadata: true},
		{name: "new secret retains parameters without old metadata", secret: "KRUGS4ZANFZSAYJA", wantSecret: "KRUGS4ZANFZSAYJA", wantAlgorithm: "sha256", wantPeriod: 45, wantDigits: 8, replaceTOTP: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			item := loginEditorFixture(t)
			if testCase.replaceTOTP {
				item.Credentials[2] = jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha256","period":45,"digits":8,"issuer":"Example","username":"alice","future":{"keep":true}}`)
			}
			originalRaw := append(jsontext.Value(nil), item.Credentials[2]...)
			originalBasicAuth := append(jsontext.Value(nil), item.Credentials[0]...)
			originalNote := append(jsontext.Value(nil), item.Credentials[1]...)
			_, store, vault, window := openFunctionalEditor(t, item)
			form := test.FindForm(t, test.WindowContent(t, window))
			if testCase.title != "" {
				test.SetFormEntry(t, form, "Title", testCase.title)
			}
			test.SetFormEntry(t, form, "Authenticator key", testCase.secret)
			if testCase.updateParameters {
				settings := uiIconButton(t, test.WindowContent(t, window), "Authenticator settings")
				test.TapUI(t, settings)
				dialogObject := test.TopOverlay(t, window)
				algorithm, digits := totpDialogSelects(t, dialogObject)
				setTOTPDialogSelections(algorithm, digits, "SHA512", "8")
				test.TapUI(t, totpDialogButton(t, dialogObject, icons.Plus))
				test.TapUI(t, totpDialogAction(t, dialogObject, "Apply"))
			}
			test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))

			loaded := loadFunctionalItem(t, store, vault, item.ID)
			wantTitle := "GitHub"
			if testCase.title != "" {
				wantTitle = testCase.title
			}
			require.Equal(t, wantTitle, loaded.Title)
			require.JSONEq(t, string(originalBasicAuth), string(loaded.Credentials[0]), "the unaffected basic-auth credential remains unchanged")
			require.JSONEq(t, string(originalNote), string(loaded.Credentials[1]), "the unaffected note credential remains unchanged")
			decoded, err := model.DecodeCredentials(loaded.Credentials)
			require.NoError(t, err)
			require.NotNil(t, decoded.TOTP)
			require.Equal(t, testCase.wantSecret, decoded.TOTP.Secret)
			require.Equal(t, testCase.wantAlgorithm, decoded.TOTP.Algorithm)
			require.Equal(t, testCase.wantPeriod, decoded.TOTP.Period)
			require.Equal(t, testCase.wantDigits, decoded.TOTP.Digits)
			reopened, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := reopened.FindItem(wantTitle, model.LoginItemType)
			require.NoError(t, err)
			period, indexed, err := model.LoginTOTPPeriod(summary)
			require.NoError(t, err)
			require.True(t, indexed)
			require.Equal(t, testCase.wantPeriod, period)
			if testCase.unchangedTOTP {
				require.JSONEq(t, string(originalRaw), string(loaded.Credentials[2]))
				return
			}
			var saved map[string]jsontext.Value
			require.NoError(t, json.Unmarshal(loaded.Credentials[2], &saved))
			if testCase.preserveMetadata {
				require.JSONEq(t, `"Example"`, string(saved["issuer"]))
				require.JSONEq(t, `"alice"`, string(saved["username"]))
				require.JSONEq(t, `{"keep":true}`, string(saved["future"]))
			} else {
				require.NotContains(t, saved, "issuer")
				require.NotContains(t, saved, "username")
				require.NotContains(t, saved, "future")
			}
		})
	}
}

func stringPointer(value string) *string { return &value }

// TestLoginWebsiteValidationAndPersistence checks editor feedback and the saved website.
func TestLoginWebsiteValidationAndPersistence(t *testing.T) {
	item := loginEditorFixture(t)
	_, store, vault, window := openFunctionalEditor(t, item)
	var website *LoginURLEntry
	fyne.DoAndWait(func() {
		for _, object := range test.LaidOutObjects(window.Content()) {
			if entry, ok := object.(*LoginURLEntry); ok {
				website = entry
			}
		}
	})
	require.NotNil(t, website)
	fyne.DoAndWait(func() { website.SetText("http://example.org") })
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	require.Contains(t, test.WindowText(t, window), "website must use HTTPS")
	require.Equal(t, item.Scope.URLs, loadFunctionalItem(t, store, vault, item.ID).Scope.URLs)

	fyne.DoAndWait(func() { website.SetText("https://url-user:synthetic-url-password@example.org") })
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	require.Contains(t, test.WindowText(t, window), "website must not contain a username or password")
	require.Equal(t, item.Scope.URLs, loadFunctionalItem(t, store, vault, item.ID).Scope.URLs)

	fyne.DoAndWait(func() { website.SetText("%") })
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	require.Contains(t, test.WindowText(t, window), "enter a valid website address")
	fyne.DoAndWait(func() { website.SetText("example.org/login") })
	require.NotContains(t, test.WindowText(t, window), "enter a valid website address")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	loaded := loadFunctionalItem(t, store, vault, item.ID)
	require.Equal(t, []string{"https://example.org/login"}, loaded.Scope.URLs)
}

func functionalWebsiteEntries(t *testing.T, window fyne.Window) []*LoginURLEntry {
	t.Helper()
	var entries []*LoginURLEntry
	fyne.DoAndWait(func() {
		for _, object := range test.LaidOutObjects(window.Content()) {
			if entry, ok := object.(*LoginURLEntry); ok {
				entries = append(entries, entry)
			}
		}
	})
	return entries
}

// TestLoginMultipleWebsitesEditAndReload checks occurrence validation and retention in the editor.
func TestLoginMultipleWebsitesEditAndReload(t *testing.T) {
	const imported = "HTTPS://url-user:url-password@IMPORTED.example:443/Login"
	item := loginEditorFixture(t)
	item.Scope.URLs = []string{"http://imported.example/path", "https://second.example", imported}
	originalCredentials := item.Credentials
	_, store, vault, window := openFunctionalEditor(t, item)
	entries := functionalWebsiteEntries(t, window)
	require.Len(t, entries, 3)
	var values []string
	fyne.DoAndWait(func() {
		for _, entry := range entries {
			values = append(values, entry.Text)
		}
	})
	require.Equal(t, item.Scope.URLs, values)
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Add website"))
	entries = functionalWebsiteEntries(t, window)
	require.Len(t, entries, 4)
	fyne.DoAndWait(func() { entries[3].SetText("https://second.example") })
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	require.Contains(t, test.WindowText(t, window), "duplicate website address")
	require.Equal(t, item.Scope.URLs, loadFunctionalItem(t, store, vault, item.ID).Scope.URLs)
	fyne.DoAndWait(func() { entries[3].SetText(imported) })
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	require.Contains(t, test.WindowText(t, window), "website must not contain a username or password")
	require.Equal(t, item.Scope.URLs, loadFunctionalItem(t, store, vault, item.ID).Scope.URLs)
	fyne.DoAndWait(func() {
		entries[1].SetText(imported)
		entries[2].SetText("changed.example/path")
		entries[3].SetText("third.example")
	})
	require.NotContains(t, test.WindowText(t, window), "duplicate website address")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	loaded := loadFunctionalItem(t, store, vault, item.ID)
	require.Equal(t, []string{"http://imported.example/path", imported, "https://changed.example/path", "https://third.example"}, loaded.Scope.URLs)
	require.Len(t, loaded.Credentials, len(originalCredentials))
	for index := range originalCredentials {
		require.JSONEq(t, string(originalCredentials[index]), string(loaded.Credentials[index]))
	}
	history, err := loaded.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 1)
}

// TestLoginUnusedWebsiteRowNoOpSave checks that saving retained websites leaves history intact.
func TestLoginUnusedWebsiteRowNoOpSave(t *testing.T) {
	item := loginEditorFixture(t)
	item.Scope.URLs = append(item.Scope.URLs, "https://user@imported.example")
	_, store, vault, window := openFunctionalEditor(t, item)
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Add website"))
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	loaded := loadFunctionalItem(t, store, vault, item.ID)
	require.Equal(t, item.Scope.URLs, loaded.Scope.URLs)
	history, err := loaded.History()
	require.NoError(t, err)
	require.Empty(t, history.Entries)
}

// TestLoginRemoveAllWebsitesAndReload checks that imported websites can be removed.
func TestLoginRemoveAllWebsitesAndReload(t *testing.T) {
	item := loginEditorFixture(t)
	item.Scope.URLs = []string{"http://first.example", "https://@second.example"}
	_, store, vault, window := openFunctionalEditor(t, item)
	for range 2 {
		var remove *iconButton
		fyne.DoAndWait(func() {
			for _, object := range test.LaidOutObjects(window.Content()) {
				if button, ok := object.(*iconButton); ok && button.AccessibilityLabel() == "Remove website" {
					remove = button
					break
				}
			}
		})
		require.NotNil(t, remove)
		test.TapUI(t, remove)
	}
	entries := functionalWebsiteEntries(t, window)
	require.Len(t, entries, 1)
	var value string
	fyne.DoAndWait(func() { value = entries[0].Text })
	require.Empty(t, value)
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	loaded := loadFunctionalItem(t, store, vault, item.ID)
	require.Empty(t, loaded.Scope.URLs)
	history, err := loaded.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 1)
}

func TestLoginWebsiteChangesDiscardWithoutPersistence(t *testing.T) {
	item := loginEditorFixture(t)
	before := cloneItem(item)
	_, store, vault, window := openFunctionalEditor(t, item)
	entries := functionalWebsiteEntries(t, window)
	fyne.DoAndWait(func() { entries[0].SetText("https://discarded.example") })
	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Back"))
	overlay := test.TopOverlay(t, window)
	test.TapUI(t, test.FindButton(t, overlay, "Discard"))
	loaded := loadFunctionalItem(t, store, vault, item.ID)
	require.Equal(t, before.Scope.URLs, loaded.Scope.URLs)
	history, err := loaded.History()
	require.NoError(t, err)
	require.Empty(t, history.Entries)
}

func TestLoginCreateEditAndRestoreThroughVault(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)
	var vaultView fyne.CanvasObject
	fyne.DoAndWait(func() { vaultView = application.main.Content })
	test.TapUI(t, uiIconButton(t, vaultView, "Add entry"))
	test.TapMenuItem(t, window, "Login")
	content := test.WindowContent(t, window)
	form := test.FindForm(t, content)
	test.SetFormEntry(t, form, "Title", "Multiple sites")
	test.SetFormEntry(t, form, "Username", "multiple-sites@example.com")
	entries := functionalWebsiteEntries(t, window)
	require.Len(t, entries, 1)
	fyne.DoAndWait(func() { entries[0].SetText("https://first.example") })
	test.TapUI(t, test.FindButton(t, content, "Add website"))
	entries = functionalWebsiteEntries(t, window)
	require.Len(t, entries, 2)
	fyne.DoAndWait(func() { entries[1].SetText("second.example/path") })
	test.TapUI(t, test.FindButton(t, content, "Save"))
	loadedVault, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loadedVault.FindItem("Multiple sites", model.LoginItemType)
	require.NoError(t, err)
	require.Equal(t, stringPointer("multiple-sites@example.com"), summary.Subtitle)
	loaded := loadFunctionalItem(t, store, vault, summary.ID)
	require.Nil(t, loaded.Subtitle)
	require.Equal(t, []string{"https://first.example", "https://second.example/path"}, loaded.Scope.URLs)
	require.Contains(t, test.WindowText(t, window), "Multiple sites")

	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Entry actions"))
	test.TapMenuItem(t, window, "Edit entry")
	form = test.FindForm(t, test.WindowContent(t, window))
	test.SetFormEntry(t, form, "Username", "")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	loadedVault, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	clearedSummary, err := loadedVault.FindItem("Multiple sites", model.LoginItemType)
	require.NoError(t, err)
	require.Nil(t, clearedSummary.Subtitle)

	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "History"))
	historyEntries := historyList(t, test.WindowContent(t, window))
	fyne.DoAndWait(func() { historyEntries.Select(0) })
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Restore"))
	test.TapUI(t, test.FindButton(t, test.TopOverlay(t, window), "Restore"))
	loadedVault, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	restoredSummary, err := loadedVault.FindItem("Multiple sites", model.LoginItemType)
	require.NoError(t, err)
	require.Equal(t, summary.Subtitle, restoredSummary.Subtitle)
	restored, err := store.LoadItem(loadedVault, restoredSummary.ID)
	require.NoError(t, err)
	require.Nil(t, restored.Subtitle)
	require.Contains(t, test.WindowText(t, window), "multiple-sites@example.com")
}
