// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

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
		{name: "absent username remains materialized empty", absent: true, submitted: "", wantUsername: "", wantSubtitle: nil},
		{name: "absent username is filled", absent: true, submitted: "new@example.com", wantUsername: "new@example.com", wantSubtitle: stringPointer("new@example.com")},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			item := loginEditorFixture(t)
			basicAuth, basicAuthIndex, err := item.BasicAuth()
			require.NoError(t, err)
			item.Credentials[basicAuthIndex] = test.BasicAuthCredentialFixture(t, testCase.initial, "synthetic-secret", testCase.absent)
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
			require.Equal(t, testCase.wantUsername, loadedAuth.Username.Value)
			require.Equal(t, originalPassword, loadedAuth.Password, "the unaffected password remains unchanged")
			require.Equal(t, testCase.wantSubtitle, loaded.Subtitle)
			require.JSONEq(t, string(originalNote), string(loaded.Credentials[1]), "the unaffected note credential remains unchanged")
			require.JSONEq(t, string(originalTOTP), string(loaded.Credentials[2]), "the unaffected TOTP credential remains unchanged")
			if testCase.absent {
				require.Equal(t, cxf.FieldTypeString, loadedAuth.Username.FieldType)
				require.Nil(t, loadedAuth.Username.ID)
				return
			}

			test.AssertUsernameMetadata(t, *loadedAuth.Username, loaded.Credentials[loadedAuthIndex])
			if testCase.wantUsername != "" {
				require.Contains(t, test.WindowText(t, window), testCase.wantUsername, "the saved item detail reflects the username subtitle")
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

	fyne.DoAndWait(func() { website.SetText("%") })
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	require.Contains(t, test.WindowText(t, window), "enter a valid website address")
	fyne.DoAndWait(func() { website.SetText("example.org/login") })
	require.NotContains(t, test.WindowText(t, window), "enter a valid website address")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	loaded := loadFunctionalItem(t, store, vault, item.ID)
	require.Equal(t, []string{"https://example.org/login"}, loaded.Scope.URLs)
}
