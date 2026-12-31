// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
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
	require.Empty(t, client.updatedComments)
	var overlay fyne.CanvasObject
	fyne.DoAndWait(func() { overlay = window.Canvas().Overlays().Top() })
	require.Nil(t, overlay, "passphrase-only edits must not ask for replacement confirmation")
	require.Contains(t, test.WindowText(t, window), loaded.Title, "the saved item detail should be shown")
	require.NotNil(t, uiIconButton(t, test.WindowContent(t, window), "Entry actions"), "the saved item detail should be accessible")
}

func TestSSHKeyCommentEditSavesWithoutReplacementConfirmation(t *testing.T) {
	item, key := sshDetailFixture(t)
	item.Metadata.AddToAgent = true
	credentialAuth, authIndex, err := item.BasicAuth()
	require.NoError(t, err)
	credentialAuth.Password, err = model.PasswordField("saved passphrase", model.PasswordSettings{Mode: paw.CustomPassword}, credentialAuth.Password)
	require.NoError(t, err)
	require.NoError(t, item.SetBasicAuth(authIndex, credentialAuth))
	item.Credentials[0] = test.SSHKeyCredentialFixture(t, key)
	unrelated, err := model.NewNote("Unrelated", "Preserve this credential")
	require.NoError(t, err)
	item.Credentials = append(item.Credentials, unrelated.Credentials[0])
	original := append(jsontext.Value(nil), item.Credentials[0]...)
	originalUnrelated := append([]jsontext.Value(nil), item.Credentials[2:]...)
	fingerprint := fingerprintSSHItem(t, item)
	a, store, vault, window := openFunctionalEditor(t, item)
	client := &lifecycleAgent{}
	configureFunctionalSSHAgent(a, client)
	dir := test.TempDir(t)
	setFilePickerStartDirectory(t, dir)
	form := test.FindForm(t, test.WindowContent(t, window))
	test.SetFormEntry(t, form, "Comment", "  Déploiement 雪  ")
	test.TapUI(t, a.sshEditor.ExportPublicButton)
	tapFilePickerButton(t, window, "Save")
	publicExport, err := os.ReadFile(filepath.Join(dir, sshKeyFilename(item.Title)+".pub"))
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(string(publicExport), "  Déploiement 雪  \n"))
	test.TapUI(t, a.sshEditor.ExportPrivateButton)
	tapFilePickerButton(t, window, "Save")
	privateExport, err := os.ReadFile(filepath.Join(dir, sshKeyFilename(item.Title)+".key"))
	require.NoError(t, err)
	privateBlock, rest := pem.Decode(privateExport)
	require.NotNil(t, privateBlock)
	require.Empty(t, rest)
	require.True(t, bytes.Contains(privateBlock.Bytes, []byte("  Déploiement 雪  ")))
	test.TapUI(t, a.sshEditor.SaveButton)

	persisted := loadFunctionalItem(t, store, vault, item.ID)
	credential, err := persisted.SSHKey()
	require.NoError(t, err)
	require.Equal(t, "  Déploiement 雪  ", credential.KeyComment)
	require.Equal(t, key.PrivateKey, credential.PrivateKey)
	require.Equal(t, key.KeyType, credential.KeyType)
	require.Equal(t, "saved passphrase", credentialPassphrase(t, persisted), "the existing passphrase must survive encrypted-storage reload")
	require.True(t, persisted.Metadata.AddToAgent)
	require.Equal(t, originalUnrelated, persisted.Credentials[2:], "unrelated credentials must remain unchanged")
	require.Equal(t, fingerprint, fingerprintSSHItem(t, persisted))
	require.NotEqual(t, original, persisted.Credentials[0])
	var originalProperties, updatedProperties map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(original, &originalProperties))
	require.NoError(t, json.Unmarshal(persisted.Credentials[0], &updatedProperties))
	delete(originalProperties, "keyComment")
	delete(updatedProperties, "keyComment")
	require.Equal(t, originalProperties, updatedProperties, "the comment edit must preserve every other SSH credential property")
	history, err := persisted.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 1)
	previousItem := &model.Item{Item: history.Entries[0].Item}
	previous, err := previousItem.SSHKey()
	require.NoError(t, err)
	require.Equal(t, key.KeyComment, previous.KeyComment)
	var overlay fyne.CanvasObject
	fyne.DoAndWait(func() { overlay = window.Canvas().Overlays().Top() })
	require.Nil(t, overlay, "comment-only edits must not ask for key replacement confirmation")
	require.Empty(t, client.removed)
	require.Empty(t, client.added)
	require.Equal(t, []string{vault.Accounts[0].ID + ":" + fingerprint + ":  Déploiement 雪  "}, client.updatedComments)
	require.Empty(t, client.opened)
	require.Empty(t, client.revoked)
	require.Empty(t, client.locked)

	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Entry actions"))
	test.TapMenuItem(t, window, "Edit entry")
	editor := a.sshEditor
	test.SetFormEntry(t, test.FindForm(t, test.WindowContent(t, window)), "Comment", "")
	var dirty, replaced bool
	var clearedPublic string
	fyne.DoAndWait(func() {
		dirty = editor.IsDirty()
		replaced = editor.KeyReplaced()
		clearedPublic = editor.PublicKey()
	})
	require.True(t, dirty, "clearing a comment should mark the editor dirty")
	require.False(t, replaced, "clearing a comment must not stage key replacement")
	require.NotContains(t, clearedPublic, "  Déploiement 雪  ")
	test.TapUI(t, editor.SaveButton)
	persisted = loadFunctionalItem(t, store, vault, item.ID)
	credential, err = persisted.SSHKey()
	require.NoError(t, err)
	require.Empty(t, credential.KeyComment)
	require.Equal(t, []string{
		vault.Accounts[0].ID + ":" + fingerprint + ":  Déploiement 雪  ",
		vault.Accounts[0].ID + ":" + fingerprint + ":",
	}, client.updatedComments)
	require.Empty(t, client.added)
	require.Empty(t, client.removed)
	require.Empty(t, client.opened)
	require.Empty(t, client.revoked)
	require.Empty(t, client.locked)
	require.NotContains(t, test.WindowText(t, window), "Comment", "empty comments must be omitted from item detail")
	history, err = persisted.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 2)
	var historicalComments []string
	for _, entry := range history.Entries {
		previousItem = &model.Item{Item: entry.Item}
		previous, err = previousItem.SSHKey()
		require.NoError(t, err)
		historicalComments = append(historicalComments, previous.KeyComment)
	}
	require.Contains(t, historicalComments, "  Déploiement 雪  ", "the cleared comment must remain available in history")
}

func TestSSHKeyCommentEditCanBeDiscarded(t *testing.T) {
	item, key := sshDetailFixture(t)
	item.Credentials[0] = test.SSHKeyCredentialFixture(t, key)
	a, store, vault, window := openFunctionalEditor(t, item)
	original := loadFunctionalItem(t, store, vault, item.ID)
	test.SetFormEntry(t, test.FindForm(t, test.WindowContent(t, window)), "Comment", "discard this")
	test.TapUI(t, a.sshEditor.BackButton)
	confirmation := test.TopOverlay(t, window)
	require.Contains(t, test.ObjectText(t, confirmation), "Discard changes?")
	test.TapUI(t, test.FindButton(t, confirmation, "Discard"))
	persisted := loadFunctionalItem(t, store, vault, item.ID)
	require.Equal(t, original.Credentials[0], persisted.Credentials[0])
	require.Equal(t, key.KeyComment, credentialComment(t, persisted))
}

func TestSSHKeyUnchangedCommentSaveDoesNotCreateHistory(t *testing.T) {
	item, key := sshDetailFixture(t)
	item.Metadata.AddToAgent = true
	item.Credentials[0] = test.SSHKeyCredentialFixture(t, key)
	a, store, vault, window := openFunctionalEditor(t, item)
	client := &lifecycleAgent{}
	configureFunctionalSSHAgent(a, client)
	test.TapUI(t, a.sshEditor.SaveButton)
	persisted := loadFunctionalItem(t, store, vault, item.ID)
	require.Equal(t, item.Credentials[0], persisted.Credentials[0])
	history, err := persisted.History()
	require.NoError(t, err)
	require.Empty(t, history.Entries, "an unchanged comment must not create a history revision")
	require.Contains(t, test.WindowText(t, window), "Comment")
	require.Empty(t, client.updatedComments)
	require.Empty(t, client.added)
	require.Empty(t, client.removed)
}

func TestSSHKeyCommentEditPersistsWhenAgentUpdateFails(t *testing.T) {
	item, key := sshDetailFixture(t)
	item.Metadata.AddToAgent = true
	item.Credentials[0] = test.SSHKeyCredentialFixture(t, key)
	a, store, vault, window := openFunctionalEditor(t, item)
	client := &lifecycleAgent{updateErr: errors.New("agent unavailable")}
	configureFunctionalSSHAgent(a, client)

	test.SetFormEntry(t, test.FindForm(t, test.WindowContent(t, window)), "Comment", "persist despite agent failure")
	test.TapUI(t, a.sshEditor.SaveButton)

	persisted := loadFunctionalItem(t, store, vault, item.ID)
	credential, err := persisted.SSHKey()
	require.NoError(t, err)
	require.Equal(t, "persist despite agent failure", credential.KeyComment)
	_, publicKey, err := model.ParseSSHKey(credential)
	require.NoError(t, err)
	require.Equal(t, []string{vault.Accounts[0].ID + ":" + ssh.FingerprintSHA256(publicKey) + ":persist despite agent failure"}, client.updatedComments)
	require.Empty(t, client.added)
	require.Empty(t, client.removed)
}

func credentialComment(t *testing.T, item *model.Item) string {
	t.Helper()
	credential, err := item.SSHKey()
	require.NoError(t, err)
	return credential.KeyComment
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
