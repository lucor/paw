// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	test "go.lucor.dev/paw/internal/test"
	"golang.org/x/crypto/ssh"
)

func TestDeleteItemUsesSharedDestructiveConfirmation(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	item, err := model.NewPassword("GitHub", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)

	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	vault := test.CreateVault(t, store, "Personal", model.DefaultVaultAppearance())
	require.NoError(t, store.StoreItem(vault, item))
	a := &app{win: window, vault: vault, storage: store}

	a.deleteItem(item)
	objects := test.LaidOutObjects(window.Canvas().Overlays().Top())
	labels := make([]string, 0)
	buttons := make(map[string]*widget.Button)
	for _, object := range objects {
		if label, ok := object.(*widget.Label); ok {
			labels = append(labels, label.Text)
		}
		if button, ok := object.(*widget.Button); ok {
			buttons[button.Text] = button
		}
	}
	require.Contains(t, labels, "Delete item?")
	require.Contains(t, labels, "Permanently delete \"GitHub\" from this vault? This action cannot be undone.")
	require.Contains(t, buttons, "Cancel")
	require.Contains(t, buttons, "Delete item")
	require.Nil(t, buttons["Cancel"].Icon)
	require.Nil(t, buttons["Delete item"].Icon)
	require.Equal(t, widget.DangerImportance, buttons["Delete item"].Importance)
	_, err = store.LoadItem(vault, item.ID)
	require.NoError(t, err, "opening the dialog must not delete the item")

	test.Tap(buttons["Cancel"])
	_, err = store.LoadItem(vault, item.ID)
	require.NoError(t, err, "cancel must preserve the item")
	require.NoError(t, store.Close())

	a.deleteItem(item)
	for _, object := range test.LaidOutObjects(window.Canvas().Overlays().Top()) {
		if button, ok := object.(*widget.Button); ok && button.Text == "Delete item" {
			test.Tap(button)
			break
		}
	}
	require.Len(t, vault.Accounts[0].Items, 1, "failed deletion must preserve the item summary")
	require.NotNil(t, window.Canvas().Overlays().Top(), "the storage error should be reported")
}

func TestSaveEditedSSHKeyReconcilesAgentAfterStore(t *testing.T) {
	newApp := func(t *testing.T, client *lifecycleAgent) (*app, *model.Vault, *storage.FileStorage) {
		t.Helper()
		fynetest.NewTempApp(t)
		window := fynetest.NewTempWindow(t, nil)
		store, err := storage.NewFileStorage(t.TempDir())
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, store.Close()) })
		vault := test.CreateVault(t, store, "Personal")
		vaultID := vault.Accounts[0].ID
		main := container.NewVScroll(widget.NewLabel("Vault"))
		a := &app{
			win:           window,
			main:          main,
			state:         &model.AppState{Settings: model.NewDefaultSettings()},
			storage:       store,
			unlockedVault: map[string]*model.Vault{vaultID: vault},
			vault:         vault,
			vaultID:       vaultID,
			filter:        make(map[string]*vaultFilterOptions),
			agentSessions: map[string]string{vaultID: "gui-session"},
			client:        client,
		}
		window.SetContent(main)
		t.Cleanup(func() {
			a.closeItemDetail()
			a.closeCodesView()
		})
		return a, vault, store
	}
	newSSHItem := func(t *testing.T, title string, enabled bool) *model.Item {
		t.Helper()
		key, err := GenerateSSHKey()
		require.NoError(t, err)
		key.KeyComment = title
		item, err := model.NewSSHKey(title, key, "", model.PasswordSettings{Mode: paw.CustomPassword})
		require.NoError(t, err)
		item.Metadata.AddToAgent = enabled
		return item
	}
	agentRecord := func(t *testing.T, vaultID, sessionID string, item *model.Item) string {
		t.Helper()
		credential, err := item.SSHKey()
		require.NoError(t, err)
		_, publicKey, err := model.ParseSSHKey(credential)
		require.NoError(t, err)
		return vaultID + ":" + sessionID + ":" + credential.KeyComment + ":" + ssh.FingerprintSHA256(publicKey)
	}
	for _, testCase := range []struct {
		name            string
		previousEnabled bool
		updatedEnabled  bool
		createNew       bool
		replaceKey      bool
		wantAdded       bool
		wantRemoved     bool
		commentOnly     bool
		wantUpdate      bool
	}{
		{name: "unchanged enabled key", previousEnabled: true, updatedEnabled: true},
		{name: "comment only update", previousEnabled: true, updatedEnabled: true, commentOnly: true, wantUpdate: true},
		{name: "unchanged disabled key"},
		{name: "comment change while disabled", commentOnly: true},
		{name: "replaced enabled key", previousEnabled: true, updatedEnabled: true, replaceKey: true, wantAdded: true, wantRemoved: true},
		{name: "changed disabled key", replaceKey: true, wantRemoved: true},
		{name: "disabled key", previousEnabled: true, wantRemoved: true},
		{name: "newly enabled key", updatedEnabled: true, wantAdded: true},
		{name: "new enabled key", updatedEnabled: true, createNew: true, wantAdded: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			client := &lifecycleAgent{}
			a, vault, store := newApp(t, client)
			var original *model.Item
			var updated *model.Item
			if testCase.createNew {
				updated = newSSHItem(t, "New key", testCase.updatedEnabled)
			} else {
				original = newSSHItem(t, "Existing key", testCase.previousEnabled)
				require.NoError(t, store.StoreItem(vault, original))
				loaded, err := store.LoadItem(vault, original.ID)
				require.NoError(t, err)
				updated = loaded
				if testCase.replaceKey {
					updated = newSSHItem(t, "Replacement key", testCase.updatedEnabled)
					updated.ID = original.ID
				} else {
					updated.Title = "Edited title"
					updated.Metadata.AddToAgent = testCase.updatedEnabled
					if testCase.commentOnly {
						require.NoError(t, updated.SetSSHKeyComment(0, "updated comment 🔑"))
					}
				}
			}

			a.saveEditedItem(updated, testCase.createNew)

			if testCase.wantAdded {
				require.Equal(t, []string{agentRecord(t, a.vaultID, "gui-session", updated)}, client.added)
			} else {
				require.Empty(t, client.added)
			}
			if testCase.wantRemoved {
				require.Equal(t, []string{a.vaultID + ":" + fingerprintSSHItem(t, original)}, client.removed)
			} else {
				require.Empty(t, client.removed)
			}
			if testCase.wantUpdate {
				require.Empty(t, client.added)
				require.Empty(t, client.removed)
				credential, err := updated.SSHKey()
				require.NoError(t, err)
				_, publicKey, err := model.ParseSSHKey(credential)
				require.NoError(t, err)
				require.Equal(t, []string{a.vaultID + ":" + ssh.FingerprintSHA256(publicKey) + ":" + credential.KeyComment}, client.updatedComments)
			} else {
				require.Empty(t, client.updatedComments)
			}
		})
	}
}

func TestSSHKeyAgentReconciliationRegistersUpdatedKeyWhenPreviousCredentialIsMissing(t *testing.T) {
	fynetest.NewTempApp(t)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	key, err := GenerateSSHKey()
	require.NoError(t, err)
	credential := key
	credential.KeyComment = "updated"
	updated, err := model.NewSSHKey("Key", credential, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	updated.Metadata.AddToAgent = true
	previous := *updated
	previous.Credentials = nil
	client := &lifecycleAgent{}
	a := &app{
		storage:       store,
		vault:         vault,
		vaultID:       vault.Accounts[0].ID,
		agentSessions: map[string]string{vault.Accounts[0].ID: "gui-session"},
		client:        client,
	}

	err = a.reconcileSSHKeyAgent(&previous, updated)

	require.Error(t, err, "the malformed previous item should remain observable")
	require.Len(t, client.added, 1, "a valid updated identity should still be registered")
	require.Empty(t, client.removed, "an invalid old credential cannot produce a removal request")
	require.Empty(t, client.updatedComments)
}

func TestSSHKeyReplacementConfirmationIncludesSameKey(t *testing.T) {
	item, key := sshDetailFixture(t)
	item.Metadata.AddToAgent = true
	item.Credentials[0] = test.SSHKeyCredentialFixture(t, key)
	a, store, vault, window := openFunctionalEditor(t, item)
	originalPersisted := loadFunctionalItem(t, store, vault, item.ID)
	originalStateHash, err := originalPersisted.StateHash()
	require.NoError(t, err)
	client := &lifecycleAgent{}
	configureFunctionalSSHAgent(a, client)
	originalFingerprint := fingerprintSSHItem(t, item)
	require.NoError(t, a.sshEditor.SetCredential(key, ""))
	require.True(t, a.sshEditor.KeyReplaced())
	expected, err := a.sshEditor.UpdatedItem()
	require.NoError(t, err)
	expectedCredential := expected.Credentials[0]
	test.TapUI(t, a.sshEditor.SaveButton)

	overlay := test.TopOverlay(t, window)
	confirmationText := test.ObjectText(t, overlay)
	require.Contains(t, confirmationText, "Replace SSH key?")
	require.Contains(t, confirmationText, "The existing key will be replaced when you save.")
	test.TapUI(t, test.FindButton(t, overlay, "Cancel"))
	var overlayAfterCancel fyne.CanvasObject
	fyne.DoAndWait(func() { overlayAfterCancel = window.Canvas().Overlays().Top() })
	require.Nil(t, overlayAfterCancel, "cancelling replacement must close the confirmation")
	require.Same(t, a.sshEditor.SaveButton, test.FindButton(t, test.WindowContent(t, window), "Save"), "cancelling must leave the editor accessible")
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
	require.Equal(t, originalFingerprint, fingerprintSSHItem(t, persisted))
	require.JSONEq(t, string(expectedCredential), string(persisted.Credentials[0]), "the confirmed same-key replacement must match the editor output")
	require.Equal(t, item.ID, persisted.ID)
	require.True(t, persisted.Metadata.AddToAgent)
	var saved map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(persisted.Credentials[0], &saved))
	require.NotContains(t, saved, "futureCredential", "explicit same-key replacement discards previous unknown metadata")
	require.NotContains(t, saved, "creationDate", "explicit same-key replacement discards previous creation metadata")
	require.NotContains(t, saved, "expiryDate", "explicit same-key replacement discards previous expiry metadata")
	require.NotContains(t, saved, "keyGenerationSource", "explicit same-key replacement discards previous source metadata")
	require.Empty(t, client.removed, "the same enabled key should not be removed from the agent")
	require.Empty(t, client.added, "the same enabled key should not be added again")
	require.NotNil(t, uiIconButton(t, test.WindowContent(t, window), "Entry actions"), "the saved item detail should be accessible")
}

func TestSaveEditedSSHKeyDoesNotChangeAgentWhenStoreFails(t *testing.T) {
	client := &lifecycleAgent{}
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	vaultID := vault.Accounts[0].ID
	originalKey, err := GenerateSSHKey()
	require.NoError(t, err)
	originalKey.KeyComment = "Existing key"
	original, err := model.NewSSHKey("Existing key", originalKey, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	original.Metadata.AddToAgent = true
	require.NoError(t, store.StoreItem(vault, original))
	updatedKey, err := GenerateSSHKey()
	require.NoError(t, err)
	updatedKey.KeyComment = "Replacement key"
	updated, err := model.NewSSHKey("Replacement key", updatedKey, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	updated.ID = original.ID
	updated.Metadata.AddToAgent = true
	a := &app{
		win:           window,
		main:          container.NewVScroll(widget.NewLabel("Vault")),
		state:         &model.AppState{Settings: model.NewDefaultSettings()},
		storage:       store,
		vault:         vault,
		vaultID:       vaultID,
		filter:        make(map[string]*vaultFilterOptions),
		agentSessions: map[string]string{vaultID: "gui-session"},
		client:        client,
	}
	persistedBefore, err := store.LoadItem(vault, original.ID)
	require.NoError(t, err)
	stateHashBefore, err := persistedBefore.StateHash()
	require.NoError(t, err)
	vaultFile := filepath.Join(store.Root(), "storage", storage.FormatVaultID(vaultID), "vault.age")
	require.NoError(t, os.Remove(vaultFile))
	require.NoError(t, os.Mkdir(vaultFile, 0o700))
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(vaultFile)) })

	a.saveEditedItem(updated, false)

	require.Empty(t, client.added)
	require.Empty(t, client.removed)
	persistedAfter, err := store.LoadItem(vault, original.ID)
	require.NoError(t, err)
	stateHashAfter, err := persistedAfter.StateHash()
	require.NoError(t, err)
	require.Equal(t, stateHashBefore, stateHashAfter, "failed edits must preserve the original persisted item")
	require.NotNil(t, window.Canvas().Overlays().Top(), "storage errors should retain the existing error presentation")
}

func TestSaveEditedUnrelatedItemDoesNotChangeSSHAgent(t *testing.T) {
	client := &lifecycleAgent{}
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	vaultID := vault.Accounts[0].ID
	original, err := model.NewPassword("Login", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, original))
	updated, err := store.LoadItem(vault, original.ID)
	require.NoError(t, err)
	updated.Title = "Updated password"
	a := &app{
		win:           window,
		main:          container.NewVScroll(widget.NewLabel("Vault")),
		state:         &model.AppState{Settings: model.NewDefaultSettings()},
		storage:       store,
		vault:         vault,
		vaultID:       vaultID,
		filter:        make(map[string]*vaultFilterOptions),
		agentSessions: map[string]string{vaultID: "gui-session"},
		client:        client,
	}

	a.saveEditedItem(updated, false)

	require.Empty(t, client.added)
	require.Empty(t, client.removed)
}

func fingerprintSSHItem(t *testing.T, item *model.Item) string {
	t.Helper()
	credential, err := item.SSHKey()
	require.NoError(t, err)
	_, publicKey, err := model.ParseSSHKey(credential)
	require.NoError(t, err)
	return ssh.FingerprintSHA256(publicKey)
}
