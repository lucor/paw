// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"testing"

	"fyne.io/fyne/v2"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
	"golang.org/x/crypto/ssh"
)

func TestSSHKeyPassphraseEditSavePreservesCredentialAndAgent(t *testing.T) {
	item, key := sshDetailFixture(t)
	item.Metadata.AddToAgent = true
	item.Credentials[0] = test.SSHKeyCredentialFixture(t, key)
	originalCredential := append(jsontext.Value(nil), item.Credentials[0]...)
	originalFingerprint := fingerprintSSHItem(t, item)
	a, store, vault, window := openFunctionalEditor(t, item)
	client := &lifecycleAgent{}
	configureFunctionalSSHAgent(a, client)

	form := test.FindForm(t, test.WindowContent(t, window))
	test.SetFormEntry(t, form, "Key passphrase", "updated passphrase exactly")
	test.TapUI(t, a.sshEditor.SaveButton)

	loaded := loadFunctionalItem(t, store, vault, item.ID)
	require.Equal(t, "updated passphrase exactly", credentialPassphrase(t, loaded))
	require.JSONEq(t, string(originalCredential), string(loaded.Credentials[0]), "passphrase edits must preserve known and unknown SSH credential metadata")
	require.Equal(t, originalFingerprint, fingerprintSSHItem(t, loaded))
	require.Empty(t, client.removed)
	require.Empty(t, client.added)
	var overlay fyne.CanvasObject
	fyne.DoAndWait(func() { overlay = window.Canvas().Overlays().Top() })
	require.Nil(t, overlay, "passphrase-only edits must not ask for replacement confirmation")
	require.Contains(t, test.WindowText(t, window), loaded.Title, "the saved item detail should be shown")
	require.NotNil(t, uiIconButton(t, test.WindowContent(t, window), "Entry actions"), "the saved item detail should be accessible")
}

func TestSSHKeyGenerateSaveConfirmsAndReconcilesAgent(t *testing.T) {
	item, key := sshDetailFixture(t)
	require.Equal(t, ssh.KeyAlgoED25519, key.KeyType)
	item.Metadata.AddToAgent = true
	item.Credentials[0] = test.SSHKeyCredentialFixture(t, key)
	originalFingerprint := fingerprintSSHItem(t, item)
	a, store, vault, window := openFunctionalEditor(t, item)
	originalPersisted := loadFunctionalItem(t, store, vault, item.ID)
	originalStateHash, err := originalPersisted.StateHash()
	require.NoError(t, err)
	client := &lifecycleAgent{}
	configureFunctionalSSHAgent(a, client)

	form := test.FindForm(t, test.WindowContent(t, window))
	test.SetFormEntry(t, form, "Key passphrase", "configured passphrase")
	test.TapUI(t, a.sshEditor.GenerateButton)
	var expected *model.Item
	fyne.DoAndWait(func() { expected, err = a.sshEditor.UpdatedItem() })
	require.NoError(t, err)
	generatedFingerprint := fingerprintSSHItem(t, expected)
	expectedCredential := expected.Credentials[0]
	require.NotEqual(t, originalFingerprint, generatedFingerprint)
	test.TapUI(t, a.sshEditor.SaveButton)
	require.Contains(t, test.ObjectText(t, test.TopOverlay(t, window)), "Replace SSH key?")
	test.TapUI(t, test.FindButton(t, test.TopOverlay(t, window), "Cancel"))
	var overlay fyne.CanvasObject
	fyne.DoAndWait(func() { overlay = window.Canvas().Overlays().Top() })
	require.Nil(t, overlay, "cancelling replacement must close the confirmation")
	require.Same(t, a.sshEditor.SaveButton, test.FindButton(t, test.WindowContent(t, window), "Save"), "cancelling replacement must leave the editor accessible")
	persisted := loadFunctionalItem(t, store, vault, item.ID)
	persistedStateHash, err := persisted.StateHash()
	require.NoError(t, err)
	require.Equal(t, originalStateHash, persistedStateHash, "cancelling replacement must preserve the complete persisted item")
	require.Equal(t, originalFingerprint, fingerprintSSHItem(t, persisted))
	require.Empty(t, client.removed)
	require.Empty(t, client.added)

	test.TapUI(t, a.sshEditor.SaveButton)
	test.TapUI(t, test.FindButton(t, test.TopOverlay(t, window), "Replace"))
	persisted = loadFunctionalItem(t, store, vault, item.ID)
	require.Equal(t, generatedFingerprint, fingerprintSSHItem(t, persisted))
	require.Equal(t, "configured passphrase", credentialPassphrase(t, persisted))
	require.JSONEq(t, string(expectedCredential), string(persisted.Credentials[0]), "the confirmed replacement credential must match the editor output")
	var saved map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(persisted.Credentials[0], &saved))
	require.NotContains(t, saved, "futureCredential")
	require.NotContains(t, saved, "creationDate")
	require.NotContains(t, saved, "expiryDate")
	require.NotContains(t, saved, "keyGenerationSource")
	require.Equal(t, item.ID, persisted.ID)
	require.True(t, persisted.Metadata.AddToAgent)
	replacement, err := persisted.SSHKey()
	require.NoError(t, err)
	require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, replacement.KeyType)
	_, public, err := model.ParseSSHKey(replacement)
	require.NoError(t, err)
	require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, public.Type())
	history, err := persisted.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 1)
	require.Equal(t, originalPersisted.Credentials, history.Entries[0].Item.Credentials)
	require.Equal(t, []string{vault.Accounts[0].ID + ":gui-session:" + replacement.KeyComment + ":" + generatedFingerprint}, client.added)
	require.Equal(t, []string{vault.Accounts[0].ID + ":" + originalFingerprint}, client.removed)
	require.Contains(t, test.WindowText(t, window), persisted.Title, "the saved item detail should be shown")
	require.NotNil(t, uiIconButton(t, test.WindowContent(t, window), "Entry actions"), "the saved item detail should be accessible")
}

func credentialPassphrase(t *testing.T, item *model.Item) string {
	t.Helper()
	credential, _, err := item.BasicAuth()
	require.NoError(t, err)
	if credential.Password == nil {
		return ""
	}
	return credential.Password.Value
}

func configureFunctionalSSHAgent(a *app, client *lifecycleAgent) {
	vaultID := a.vault.Accounts[0].ID
	a.client = client
	a.agentSessions = map[string]string{vaultID: "gui-session"}
	a.unlockedVault = map[string]*model.Vault{vaultID: a.vault}
}
