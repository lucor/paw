// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
)

func TestCreateVaultCreatesItemStorageDirectory(t *testing.T) {
	store := newTestFileStorage(t)
	vault := test.CreateVault(t, store, "Personal")
	require.DirExists(t, filepath.Join(vaultRootPath(store, vault.Accounts[0].ID), itemsDirectoryName))
	loaded, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	require.Empty(t, loaded.Accounts[0].Items)
}

func TestLoadVaultRejectsLegacyFlatItemLayoutWithoutCleanup(t *testing.T) {
	store, vault := newItemStoreVault(t)
	item := newStorageTestItem(t, store, vault, "Legacy layout")
	currentPath := itemPath(store, vault.Accounts[0].ID, item.ID, testItemStateHash(t, item))
	flatPath := filepath.Join(vaultRootPath(store, vault.Accounts[0].ID), filesystemID(item.ID)+".age")
	require.NoError(t, os.Rename(currentPath, flatPath))

	uncommitted, err := model.NewNote("Uncommitted", "cleanup candidate")
	require.NoError(t, err)
	uncommittedPath := itemRelativePath(uncommitted.ID, testItemStateHash(t, uncommitted))
	root, err := store.openVaultRoot(vault.Accounts[0].ID)
	require.NoError(t, err)
	require.NoError(t, root.MkdirAll(filepath.Dir(uncommittedPath), 0o700))
	require.NoError(t, store.storeEncryptedInRoot(root, uncommittedPath, vault.Key(), uncommitted))
	require.NoError(t, root.Close())
	before := snapshotVaultFiles(t, vaultRootPath(store, vault.Accounts[0].ID))

	_, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.ErrorContains(t, err, "legacy flat layout")
	require.ErrorContains(t, err, "Paw v0.34.0")
	require.Equal(t, before, snapshotVaultFiles(t, vaultRootPath(store, vault.Accounts[0].ID)))
	require.FileExists(t, flatPath)
	require.FileExists(t, filepath.Join(vaultRootPath(store, vault.Accounts[0].ID), uncommittedPath))
	require.NoFileExists(t, currentPath)
}

func TestLoadVaultRejectsIncompleteItemLayoutWithoutChangingFiles(t *testing.T) {
	store, vault := newItemStoreVault(t)
	item := newStorageTestItem(t, store, vault, "Incomplete layout")
	currentPath := itemPath(store, vault.Accounts[0].ID, item.ID, testItemStateHash(t, item))
	intermediatePath := filepath.Join(filepath.Dir(currentPath), "item.age")
	committedBytes, err := os.ReadFile(currentPath)
	require.NoError(t, err)
	require.NoError(t, os.Rename(currentPath, intermediatePath))
	before := snapshotVaultFiles(t, vaultRootPath(store, vault.Accounts[0].ID))

	_, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.ErrorContains(t, err, "no committed storage file")
	require.ErrorContains(t, err, "Paw v0.34.0")
	require.Equal(t, before, snapshotVaultFiles(t, vaultRootPath(store, vault.Accounts[0].ID)))
	intermediateAfter, err := os.ReadFile(intermediatePath)
	require.NoError(t, err)
	require.Equal(t, committedBytes, intermediateAfter)
	require.NoFileExists(t, currentPath)
}

func TestLoadVaultRejectsMissingItemStateHashWithoutCleanup(t *testing.T) {
	store, vault := newItemStoreVault(t)
	item := newStorageTestItem(t, store, vault, "Missing StateHash")
	currentPath := itemPath(store, vault.Accounts[0].ID, item.ID, testItemStateHash(t, item))
	candidate := *item
	candidate.Title = "Interrupted migration candidate"
	candidateHash := testItemStateHash(t, &candidate)
	candidatePath := itemPath(store, vault.Accounts[0].ID, item.ID, candidateHash)
	vault.Accounts[0].Items[0].Extensions = nil
	root, err := store.openVaultRoot(vault.Accounts[0].ID)
	require.NoError(t, err)
	require.NoError(t, store.storeEncryptedInRoot(root, itemRelativePath(item.ID, candidateHash), vault.Key(), &candidate))
	require.NoError(t, root.Remove(itemRelativePath(item.ID, testItemStateHash(t, item))))
	require.NoError(t, store.storeEncryptedInRoot(root, vaultFileName, vault.Key(), vault))
	require.NoError(t, root.Close())
	candidateBytes, err := os.ReadFile(candidatePath)
	require.NoError(t, err)
	before := snapshotVaultFiles(t, vaultRootPath(store, vault.Accounts[0].ID))

	_, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.ErrorContains(t, err, "missing its StateHash")
	require.ErrorContains(t, err, "Paw v0.34.0")
	require.Equal(t, before, snapshotVaultFiles(t, vaultRootPath(store, vault.Accounts[0].ID)))
	require.FileExists(t, candidatePath)
	require.NoFileExists(t, currentPath)
	candidateAfter, err := os.ReadFile(candidatePath)
	require.NoError(t, err)
	require.Equal(t, candidateBytes, candidateAfter)
}

func TestLoadVaultRejectsItemPathCollisionWithoutChangingFiles(t *testing.T) {
	store, vault := newItemStoreVault(t)
	item := newStorageTestItem(t, store, vault, "Item path collision")
	currentPath := itemPath(store, vault.Accounts[0].ID, item.ID, testItemStateHash(t, item))
	flatPath := filepath.Join(vaultRootPath(store, vault.Accounts[0].ID), filesystemID(item.ID)+".age")
	currentBytes, err := os.ReadFile(currentPath)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(flatPath, []byte("legacy item data"), 0o600))
	before := snapshotVaultFiles(t, vaultRootPath(store, vault.Accounts[0].ID))

	_, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.ErrorContains(t, err, "legacy flat layout")
	require.ErrorContains(t, err, "Paw v0.34.0")
	require.Equal(t, before, snapshotVaultFiles(t, vaultRootPath(store, vault.Accounts[0].ID)))
	require.FileExists(t, flatPath)
	currentAfter, err := os.ReadFile(currentPath)
	require.NoError(t, err)
	require.Equal(t, currentBytes, currentAfter)
}

// newStorageTestItem creates and stores a note for storage tests.
func newStorageTestItem(t *testing.T, store *FileStorage, vault *model.Vault, title string) *model.Item {
	t.Helper()
	item, err := model.NewNote(title, "synthetic storage test content")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, item))
	return item
}
