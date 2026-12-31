// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
)

// TestReadVaultPreservesObsoleteVersions verifies that read-only access does not run cleanup.
func TestReadVaultPreservesObsoleteVersions(t *testing.T) {
	store, vault := newItemStoreVault(t)
	id := vault.Accounts[0].ID
	dir := filepath.Join(vaultRootPath(store, id), itemsDirectoryName, filesystemID("AAAAAAAAAAAAAAAAAAAAAA"))
	require.NoError(t, os.MkdirAll(dir, 0o700))
	obsolete := filepath.Join(dir, strings.Repeat("a", 64)+".age")
	require.NoError(t, os.WriteFile(obsolete, []byte("obsolete"), 0o600))
	before, err := os.ReadFile(vaultPath(store, id))
	require.NoError(t, err)
	loaded, err := store.ReadVault(id, vault.Key())
	require.NoError(t, err)
	require.Equal(t, id, loaded.Accounts[0].ID)
	require.FileExists(t, obsolete)
	after, err := os.ReadFile(vaultPath(store, id))
	require.NoError(t, err)
	require.Equal(t, before, after)
	_, err = store.LoadVault(id, vault.Key())
	require.NoError(t, err)
	require.NoFileExists(t, obsolete)
}

func TestVaultBrowserIntegrationPersistsByID(t *testing.T) {
	store, vault := newItemStoreVault(t)
	id := vault.Accounts[0].ID
	name := vault.Metadata.VaultName
	appearance := model.VaultAppearance{
		Icon:  "folder",
		Color: "purple",
	}
	require.NoError(t, store.UpdateVaultIdentity(vault, name, appearance))
	// Match the display names in the catalog while keeping distinct canonical IDs.
	other := test.CreateVault(t, store, "Other", appearance)
	otherID := other.Accounts[0].ID
	require.NoError(t, store.RenameVault(other, name))
	require.False(t, listedVaultInfo(t, store, id).BrowserIntegrationEnabled)
	initial, err := os.ReadFile(vaultMetadataPath(store, id))
	require.NoError(t, err)
	require.NotContains(t, string(initial), "browser_integration_enabled")
	for _, enabled := range []bool{true, false} {
		require.NoError(t, store.SetVaultBrowserIntegration(id, enabled))
		reopened, err := NewFileStorage(store.Root())
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, reopened.Close()) })
		info := listedVaultInfo(t, reopened, id)
		require.Equal(t, enabled, info.BrowserIntegrationEnabled)
		require.Equal(t, name, info.Name)
		require.Equal(t, appearance, info.Appearance)
		otherInfo := listedVaultInfo(t, reopened, otherID)
		require.Equal(t, name, otherInfo.Name)
		require.False(t, otherInfo.BrowserIntegrationEnabled)
		data, err := os.ReadFile(vaultMetadataPath(store, id))
		require.NoError(t, err)
		if enabled {
			require.Contains(t, string(data), `"browser_integration_enabled":true`)
			decrypted, err := store.readVaultData(id, vault.Key())
			require.NoError(t, err)
			require.NotContains(t, string(decrypted), "browser_integration_enabled")
		} else {
			require.NotContains(t, string(data), "browser_integration_enabled")
		}
	}
}

func TestVaultBrowserIntegrationDoesNotRewriteUnchangedMetadata(t *testing.T) {
	store, vault := newItemStoreVault(t)
	id := vault.Accounts[0].ID
	path := vaultMetadataPath(store, id)
	for _, state := range []struct {
		data    string
		enabled bool
	}{
		{data: "{ \"name\": \"Older vault\" }\n"},
		{data: "{ \"name\": \"Older vault\", \"browser_integration_enabled\": true }\n", enabled: true},
	} {
		require.NoError(t, os.WriteFile(path, []byte(state.data), 0o600))
		require.NoError(t, store.SetVaultBrowserIntegration(id, state.enabled))
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, state.data, string(data))
	}
}

func TestVaultIdentityPreservesLatestBrowserIntegration(t *testing.T) {
	store, vault := newItemStoreVault(t)
	id := vault.Accounts[0].ID
	require.NoError(t, store.SetVaultBrowserIntegration(id, true))
	require.NoError(t, store.RenameVault(vault, "Renamed"))
	require.True(t, listedVaultInfo(t, store, id).BrowserIntegrationEnabled)

	appearance := model.VaultAppearance{
		Icon:  "laptop",
		Color: "green",
	}
	require.NoError(t, store.UpdateVaultIdentity(vault, "Renamed", appearance))
	info := listedVaultInfo(t, store, id)
	require.Equal(t, appearance, info.Appearance)
	require.True(t, info.BrowserIntegrationEnabled)

	require.NoError(t, store.SetVaultBrowserIntegration(id, false))
	require.NoError(t, store.RenameVault(vault, "Renamed again"))
	info = listedVaultInfo(t, store, id)
	require.Equal(t, appearance, info.Appearance)
	require.False(t, info.BrowserIntegrationEnabled)
}

func TestVaultBrowserIntegrationRejectsUnavailableMetadata(t *testing.T) {
	store, vault := newItemStoreVault(t)
	id := vault.Accounts[0].ID
	path := vaultMetadataPath(store, id)
	for _, invalidID := range []string{"Personal", "../outside"} {
		require.ErrorContains(t, store.SetVaultBrowserIntegration(invalidID, true), "invalid vault ID")
	}
	missingID := "AAAAAAAAAAAAAAAAAAAAAA"
	require.ErrorIs(t, store.SetVaultBrowserIntegration(missingID, true), os.ErrNotExist)
	require.NoDirExists(t, vaultRootPath(store, missingID))

	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	require.ErrorIs(t, store.SetVaultBrowserIntegration(id, true), ErrStorageBusy)
	require.NoError(t, lock.Close())
	require.False(t, listedVaultInfo(t, store, id).BrowserIntegrationEnabled)

	require.NoError(t, os.Remove(path))
	require.ErrorIs(t, store.SetVaultBrowserIntegration(id, true), os.ErrNotExist)
	require.NoFileExists(t, path)

	malformed := []byte(`{"name":"Personal","browser_integration_enabled":"true"}`)
	require.NoError(t, os.WriteFile(path, malformed, 0o600))
	encryptedPath := vaultPath(store, id)
	before, err := os.ReadFile(encryptedPath)
	require.NoError(t, err)
	require.ErrorContains(t, store.SetVaultBrowserIntegration(id, true), "could not decode vault metadata")
	require.ErrorContains(t, store.RenameVault(vault, "Renamed"), "could not decode vault metadata")
	after, err := os.ReadFile(encryptedPath)
	require.NoError(t, err)
	require.Equal(t, before, after)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, malformed, data)
}

func TestVaultBrowserIntegrationPropagatesWriteError(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires directory permissions enforced for the current user")
	}
	store, vault := newItemStoreVault(t)
	id := vault.Accounts[0].ID
	dir := vaultRootPath(store, id)
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { require.NoError(t, os.Chmod(dir, 0o700)) })
	require.ErrorIs(t, store.SetVaultBrowserIntegration(id, true), os.ErrPermission)
	require.False(t, listedVaultInfo(t, store, id).BrowserIntegrationEnabled)
}

func TestRestoreStartsWithBrowserIntegrationDisabled(t *testing.T) {
	ctx := context.Background()
	store, vault := newItemStoreVault(t)
	id := vault.Accounts[0].ID
	require.NoError(t, store.SetVaultBrowserIntegration(id, true))
	var data bytes.Buffer
	require.NoError(t, WritePawArchive(ctx, &data, store, vault, "archive-password"))
	backup, err := ReadPawArchive(ctx, &data, "archive-password")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, backup.Close()) })

	copied, err := store.Restore(ctx, backup, "Copied", "new-password")
	require.NoError(t, err)
	require.NotEqual(t, id, copied.Accounts[0].ID)
	require.False(t, listedVaultInfo(t, store, copied.Accounts[0].ID).BrowserIntegrationEnabled)
	require.True(t, listedVaultInfo(t, store, id).BrowserIntegrationEnabled)

	require.NoError(t, store.DeleteVault(id))
	restored, err := store.Restore(ctx, backup, "Restored", "new-password")
	require.NoError(t, err)
	require.Equal(t, id, restored.Accounts[0].ID)
	require.False(t, listedVaultInfo(t, store, id).BrowserIntegrationEnabled)
}

func listedVaultInfo(t *testing.T, store *FileStorage, id string) model.VaultInfo {
	t.Helper()
	infos, err := store.Vaults()
	require.NoError(t, err)
	info, err := model.FindVaultInfo(infos, id)
	require.NoError(t, err)
	return info
}
