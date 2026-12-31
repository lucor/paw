// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	test "go.lucor.dev/paw/internal/test"
)

// TestSeedCreatesSyntheticData checks the persisted browser integration fixtures.
func TestSeedCreatesSyntheticData(t *testing.T) {
	home := filepath.Join(test.TempDir(t), "paw-e2e")
	require.NoError(t, seed(home))

	store, err := storage.NewFileStorage(filepath.Join(home, ".paw"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	vaults, err := store.Vaults()
	require.NoError(t, err)
	require.Len(t, vaults, 2)
	require.Equal(t, "Work", vaults[1].Name)
	require.True(t, vaults[1].BrowserIntegrationEnabled)
	require.Equal(t, "briefcase-business", vaults[1].Appearance.Icon)
	require.Equal(t, "green", vaults[1].Appearance.Color)
	workKey, err := store.LoadVaultKey(vaults[1].ID, masterPassword)
	require.NoError(t, err)
	work, err := store.ReadVault(vaults[1].ID, workKey)
	require.NoError(t, err)
	require.Len(t, work.Accounts[0].Items, 2)
	require.Equal(t, "E2E", vaults[0].Name)
	require.True(t, vaults[0].BrowserIntegrationEnabled)

	key, err := store.LoadVaultKey(vaults[0].ID, masterPassword)
	require.NoError(t, err)
	vault, err := store.ReadVault(vaults[0].ID, key)
	require.NoError(t, err)
	require.Equal(t, "E2E", vault.Metadata.VaultName)
	require.Len(t, vault.Accounts[0].Items, 1)

	item, err := store.LoadItem(vault, vault.Accounts[0].Items[0].ID)
	require.NoError(t, err)
	require.Equal(t, "Synthetic login", item.Title)
	require.Equal(t, []string{
		"https://example.invalid/login",
		"https://127.0.0.1:8787/login?source=paw#form",
		"http://127.0.0.1:8787/login",
	}, item.Scope.URLs)
	auth, _, err := item.BasicAuth()
	require.NoError(t, err)
	require.Equal(t, "synthetic@example.invalid", auth.Username.Value)
	require.Equal(t, "synthetic-login-password", auth.Password.Value)
	credential, err := item.TOTPCredential()
	require.NoError(t, err)
	require.NotNil(t, credential)
	require.Positive(t, model.UsableTOTPPeriod(*credential))

	settings, err := store.ReadSettings()
	require.NoError(t, err)
	defaults := model.NewDefaultSettings()
	require.Equal(t, model.AutoLockNever, settings.AutoLock)
	require.True(t, settings.FaviconDownloader.Disabled)
	require.Equal(t, defaults.Theme, settings.Theme)
	require.Equal(t, defaults.StartupVault, settings.StartupVault)
	require.Equal(t, vaults[0].ID, settings.LastVaultID)
	require.Equal(t, defaults.Password, settings.Password)
}

func TestSeedRejectsExistingStorageHomeWithoutModifyingIt(t *testing.T) {
	home := filepath.Join(test.TempDir(t), "paw-e2e")
	require.NoError(t, os.Mkdir(home, 0o700))
	marker := filepath.Join(home, "keep.txt")
	require.NoError(t, os.WriteFile(marker, []byte("keep"), 0o600))

	err := seed(home)
	require.ErrorIs(t, err, os.ErrExist)
	contents, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.Equal(t, "keep", string(contents))
	entries, err := os.ReadDir(home)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "keep.txt", entries[0].Name())
}
