// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
)

func TestCompositeSSHKeyGUIImportAndReplacement(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)
	dir := test.TempDir(t)
	const filename = "input.key"
	const title = "Deployment"
	path := filepath.Join(dir, filename)
	private, public := test.NewCompositeSSHKey(t)
	block, err := ssh.MarshalPrivateKey(private, "initial key")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(block), 0o600))
	setFilePickerStartDirectory(t, dir)

	var vaultView fyne.CanvasObject
	fyne.DoAndWait(func() { vaultView = application.main.Content })
	test.TapUI(t, uiIconButton(t, vaultView, "Add entry"))
	test.TapMenuItem(t, window, "SSH key")
	form := test.FindForm(t, test.WindowContent(t, window))
	test.SetFormEntry(t, form, "Title", title)
	openSSHKeyInEditor(t, window, filename)
	require.Contains(t, test.WindowText(t, window), ssh.FingerprintSHA256(public))
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	summary, err := vault.FindItem(title, model.SSHKeyItemType)
	require.NoError(t, err)
	item := loadFunctionalItem(t, store, vault, summary.ID)
	require.Equal(t, ssh.FingerprintSHA256(public), fingerprintSSHItem(t, item))
	originalStateHash, err := item.StateHash()
	require.NoError(t, err)

	const passphrase = "replacement passphrase"
	replacement, replacementPublic := test.NewCompositeSSHKey(t)
	block, err = ssh.MarshalPrivateKeyWithPassphrase(replacement, "replacement key", []byte(passphrase))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, pem.EncodeToMemory(block), 0o600))
	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Entry actions"))
	test.TapMenuItem(t, window, "Edit entry")
	test.SetFormEntry(t, test.FindForm(t, test.WindowContent(t, window)), "Comment", "replacement comment 雪")
	openSSHKeyInEditor(t, window, filename)
	prompt := test.TopOverlay(t, window)
	require.Contains(t, test.ObjectText(t, prompt), "Private key is password protected")
	test.SetFormEntry(t, test.FindForm(t, prompt), "Passphrase", passphrase)
	test.TapUI(t, test.FindButton(t, prompt, "Import"))

	save := test.FindButton(t, test.WindowContent(t, window), "Save")
	test.TapUI(t, save)
	confirmation := test.TopOverlay(t, window)
	require.Contains(t, test.ObjectText(t, confirmation), "Replace SSH key?")
	test.TapUI(t, test.FindButton(t, confirmation, "Cancel"))
	item = loadFunctionalItem(t, store, vault, summary.ID)
	persistedStateHash, err := item.StateHash()
	require.NoError(t, err)
	require.Equal(t, originalStateHash, persistedStateHash, "cancelling replacement must preserve the complete persisted item")
	require.Equal(t, ssh.FingerprintSHA256(public), fingerprintSSHItem(t, item))
	require.Empty(t, credentialPassphrase(t, item))

	test.TapUI(t, save)
	test.TapUI(t, test.FindButton(t, test.TopOverlay(t, window), "Replace"))
	item = loadFunctionalItem(t, store, vault, summary.ID)
	require.Equal(t, ssh.FingerprintSHA256(replacementPublic), fingerprintSSHItem(t, item))
	replacementCredential, err := item.SSHKey()
	require.NoError(t, err)
	require.Equal(t, "replacement comment 雪", replacementCredential.KeyComment, "import must preserve the editor comment instead of extracting the private key comment")
	require.Equal(t, passphrase, credentialPassphrase(t, item))
	detailText := test.WindowText(t, window)
	require.Contains(t, detailText, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(replacementPublic))))
	require.Contains(t, detailText, ssh.FingerprintSHA256(replacementPublic))

	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Download private key"))
	tapFilePickerButton(t, window, "Save")
	exported, err := os.ReadFile(filepath.Join(dir, title+".key"))
	require.NoError(t, err)
	key, err := ssh.ParseRawPrivateKey(exported)
	require.NoError(t, err)
	require.True(t, replacement.Equal(key))

	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Entry actions"))
	test.TapMenuItem(t, window, "Edit entry")
	form = test.FindForm(t, test.WindowContent(t, window))
	test.SetFormEntry(t, form, "Key passphrase", "edited passphrase")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	var overlay fyne.CanvasObject
	fyne.DoAndWait(func() { overlay = window.Canvas().Overlays().Top() })
	require.Nil(t, overlay, "passphrase-only edits must not ask for replacement confirmation")
	edited := loadFunctionalItem(t, store, vault, summary.ID)
	require.Equal(t, "edited passphrase", credentialPassphrase(t, edited))
	require.Equal(t, item.Credentials[0], edited.Credentials[0])
	require.NotNil(t, uiIconButton(t, test.WindowContent(t, window), "Entry actions"))
}

// openSSHKeyInEditor opens the named file through the editor's import dialog.
func openSSHKeyInEditor(t *testing.T, window fyne.Window, filename string) {
	t.Helper()
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Import"))
	selectFilePickerItem(t, window, filename)
	tapFilePickerButton(t, window, "Open")
}
