// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/test"
)

// TestAddPasswordItemOpensGenerator checks a new password item uses application settings.
func TestAddPasswordItemOpensGenerator(t *testing.T) {
	appDriver := fynetest.NewApp()
	t.Cleanup(appDriver.Quit)
	window := appDriver.NewWindow("Paw")
	t.Cleanup(window.Close)
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	vault, err := model.NewVault(key, "Personal")
	require.NoError(t, err)
	application := &app{
		win:      window,
		main:     nil,
		settings: model.NewDefaultSettings(),
		vault:    vault,
	}
	application.addItem(model.PasswordItemType)

	var generatePassword fyne.Tappable
	for _, object := range fynetest.LaidOutObjects(window.Canvas().Content()) {
		button, ok := object.(interface{ AccessibilityLabel() string })
		if ok && button.AccessibilityLabel() == "Generate password" {
			generatePassword, _ = object.(fyne.Tappable)
			break
		}
	}
	require.NotNil(t, generatePassword)
	fynetest.Tap(generatePassword)
	require.NotNil(t, window.Canvas().Overlays().Top())
}

func TestAddSSHItemSavesGeneratedKey(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)
	dir := test.TempDir(t)
	setFilePickerStartDirectory(t, dir)
	var vaultView fyne.CanvasObject
	fyne.DoAndWait(func() { vaultView = application.main.Content })
	test.TapUI(t, uiIconButton(t, vaultView, "Add entry"))
	test.TapMenuItem(t, window, "SSH key")
	content := test.WindowContent(t, window)
	require.NotNil(t, test.FindButton(t, content, "Generate"))
	require.NotNil(t, test.FindButton(t, content, "Import"))
	const title = "Deployment"
	test.SetFormEntry(t, test.FindForm(t, content), "Title", title)
	test.TapUI(t, test.FindButton(t, content, "Save"))

	summary, err := vault.FindItem(title, model.SSHKeyItemType)
	require.NoError(t, err)
	item := loadFunctionalItem(t, store, vault, summary.ID)
	credential, err := item.SSHKey()
	require.NoError(t, err)
	require.Empty(t, credential.KeyComment, "new SSH key comments must be independent of the item title")
	require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, credential.KeyType)
	private, public, err := model.ParseSSHKey(credential)
	require.NoError(t, err)
	composite, ok := private.(*ssh.CompositePrivateKey)
	require.True(t, ok)
	detail := test.WindowText(t, window)
	require.Contains(t, detail, ssh.KeyAlgoMLDSA44Ed25519)
	require.Contains(t, detail, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(public))))
	require.Contains(t, detail, ssh.FingerprintSHA256(public))

	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Download private key"))
	tapFilePickerButton(t, window, "Save")
	exported, err := os.ReadFile(filepath.Join(dir, title+".key"))
	require.NoError(t, err)
	exportedKey, err := ssh.ParseRawPrivateKey(exported)
	require.NoError(t, err)
	require.True(t, composite.Equal(exportedKey))
}

func TestLoginEditorSettingsActionOpensTOTPDialog(t *testing.T) {
	for _, isNew := range []bool{true, false} {
		t.Run(map[bool]string{true: "new", false: "edit"}[isNew], func(t *testing.T) {
			appDriver := fynetest.NewApp()
			t.Cleanup(appDriver.Quit)
			window := appDriver.NewWindow("Paw")
			t.Cleanup(window.Close)
			item := loginEditorFixture(t)
			if isNew {
				var err error
				item, err = model.NewLogin("New login", "", "", model.PasswordSettings{Mode: paw.CustomPassword})
				require.NoError(t, err)
			}
			application := &app{
				win:      window,
				settings: model.NewDefaultSettings(),
			}
			view := application.makeLoginEditView(item, isNew)
			window.SetContent(view)
			settings := uiIconButton(t, view, "Authenticator settings")
			require.NotNil(t, settings)
			fynetest.Tap(settings)
			popup := totpDialogOverlay(window)
			require.NotNil(t, popup)
			require.Contains(t, totpDialogTexts(popup), totpSettingsDialogTitle)
		})
	}
}
