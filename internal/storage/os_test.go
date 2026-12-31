// SPDX-FileCopyrightText: 2022-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"context"
	json "encoding/json/v2"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"

	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
)

// TestFileStorageRoundTrip checks the filesystem backend preserves encrypted vault data.
func TestFileStorageRoundTrip(t *testing.T) {
	name := "test"
	password := "caf\u00e9 \U0001f600"
	storage := newTestFileStorage(t)
	appearance := model.VaultAppearance{Icon: "laptop", Color: "purple"}
	vault := test.CreateVaultWithPassword(t, storage, name, password, appearance)
	require.Equal(t, name, vault.Metadata.VaultName)
	id := vault.Accounts[0].ID
	_, err := storage.LoadVaultKey(id, "cafe\u0301 \U0001f600")
	require.Error(t, err, "NFD must not unlock a vault created with the NFC password")
	reopened, err := NewFileStorage(storage.Root())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.Close()) })

	require.FileExists(t, vaultPath(storage, id))
	require.FileExists(t, keyPath(storage, id))
	require.FileExists(t, vaultMetadataPath(storage, id))
	directoryID := filepath.Base(vaultRootPath(storage, id))
	require.NotContains(t, directoryID, "-")
	require.Equal(t, strings.ToLower(directoryID), directoryID)
	require.True(t, isFilesystemVaultID(directoryID))

	note, err := model.NewNote("test note", "a secret note")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, note))
	require.FileExists(t, itemPath(storage, id, note.ID, testItemStateHash(t, note)))

	item, err := reopened.LoadItem(vault, note.ID)
	require.NoError(t, err)
	require.Equal(t, note.Title, item.Title)

	loginPassword := "  caf\u00e9 \u0645\u0631\u062d\u0628\u0627 \U0001f600  "
	login, err := model.NewLogin("test login", "test-user", loginPassword, model.PasswordSettings{})
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, login))
	settings := model.NewDefaultSettings()
	settings.DeviceName = "Test device"
	settings.FaviconDownloader.Disabled = true
	settings.Password.Random.DefaultLength = 24
	require.NoError(t, storage.UpdateSettings(func(current *model.Settings) error {
		current.DeviceName = settings.DeviceName
		current.FaviconDownloader.Disabled = settings.FaviconDownloader.Disabled
		current.Password.Random.DefaultLength = settings.Password.Random.DefaultLength
		return nil
	}))
	loadedSettings, err := reopened.LoadSettings()
	require.NoError(t, err)
	require.Equal(t, settings, loadedSettings)
	vaults, err := reopened.Vaults()
	require.NoError(t, err)
	require.Contains(t, vaults, model.VaultInfo{ID: id, Name: name, Appearance: appearance})

	loadedVault, err := reopened.LoadVault(id, vault.Key())
	require.NoError(t, err)
	require.Equal(t, name, loadedVault.Metadata.VaultName)
	require.Len(t, loadedVault.Accounts[0].Items, 2)
	keyString := vault.Key().String()
	nextPassword := "e\u0301 new\tsecret "
	require.NoError(t, reopened.ChangeMasterPassword(context.Background(), id, password, nextPassword, nil))
	workFactor, err := reopened.VaultScryptWorkFactor(id)
	require.NoError(t, err)
	require.Equal(t, 10, workFactor)
	_, err = reopened.LoadVaultKey(id, password)
	require.Error(t, err, "the previous master password must stop unlocking after rotation")
	newKey, err := reopened.LoadVaultKey(id, nextPassword)
	require.NoError(t, err)
	require.Equal(t, keyString, newKey.String())
	loadedVault, err = reopened.LoadVault(id, newKey)
	require.NoError(t, err)

	itemWebsite, err := reopened.LoadItem(loadedVault, login.ID)
	require.NoError(t, err)
	require.Equal(t, login.Title, itemWebsite.Title)
	var loadedCredential cxf.BasicAuth
	require.NoError(t, json.Unmarshal(itemWebsite.Credentials[0], &loadedCredential))
	require.Equal(t, []byte(loginPassword), []byte(loadedCredential.Password.Value))
	require.NoError(t, reopened.DeleteItem(loadedVault, note.ID))
	require.Len(t, loadedVault.Accounts[0].Items, 1)
	require.NoFileExists(t, itemPath(storage, id, note.ID, testItemStateHash(t, note)))
	require.NoError(t, reopened.DeleteVault(id))
	require.NoDirExists(t, vaultRootPath(storage, id))
}
