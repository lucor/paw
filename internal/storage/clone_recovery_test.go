// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"os"
	"path/filepath"
	"testing"

	"filippo.io/age"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/paw"
)

func TestOpeningStoragePreservesActiveClone(t *testing.T) {
	store := newTestFileStorage(t)
	clone, markerFile, err := store.CreateCloneVault("Clone", "password")
	require.NoError(t, err)
	defer markerFile.Close()
	cloneDir := vaultRootPath(store, clone.Accounts[0].ID)
	markerPath := filepath.Join(cloneDir, clonePendingFileName)
	require.DirExists(t, cloneDir)
	require.FileExists(t, markerPath)

	other, err := NewFileStorage(store.Root())
	require.NoError(t, err)
	defer func() { require.NoError(t, other.Close()) }()

	if _, err := os.Stat(cloneDir); err != nil {
		t.Errorf("active clone directory was removed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cloneDir, clonePendingFileName)); err != nil {
		t.Errorf("active clone marker was removed: %v", err)
	}
	vaults, err := other.Vaults()
	require.NoError(t, err)
	require.Empty(t, vaults)
	require.ErrorIs(t, store.DeleteVault(clone.Accounts[0].ID), ErrStorageBusy)
}

func TestRecoverIncompleteCloneAfterMarkerRelease(t *testing.T) {
	store := newTestFileStorage(t)
	clone, marker, err := store.CreateCloneVault("Interrupted clone", "password")
	require.NoError(t, err)
	cloneDir := vaultRootPath(store, clone.Accounts[0].ID)
	require.DirExists(t, cloneDir)
	require.NoError(t, marker.Close())

	other, err := NewFileStorage(store.Root())
	require.NoError(t, err)
	defer func() { require.NoError(t, other.Close()) }()
	require.NoDirExists(t, cloneDir)
}

func TestCompleteCloneReleasesMarkerAndStorageLock(t *testing.T) {
	store := newTestFileStorage(t)
	clone, marker, err := store.CreateCloneVault("Clone", "password")
	require.NoError(t, err)
	cloneDir := vaultRootPath(store, clone.Accounts[0].ID)
	require.ErrorContains(t, store.SetVaultBrowserIntegration(clone.Accounts[0].ID, true), "clone is incomplete")
	require.NoError(t, store.CompleteClone(clone.Accounts[0].ID, marker))
	require.NoFileExists(t, filepath.Join(cloneDir, clonePendingFileName))
	require.Error(t, marker.Close())
	vaults, err := store.Vaults()
	require.NoError(t, err)
	require.Len(t, vaults, 1)
	require.False(t, vaults[0].BrowserIntegrationEnabled)
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	require.NoError(t, lock.Close())
}

func TestDeleteCloneReleasesMarkerAndStorageLock(t *testing.T) {
	store := newTestFileStorage(t)
	clone, marker, err := store.CreateCloneVault("Cancelled clone", "password")
	require.NoError(t, err)
	cloneDir := vaultRootPath(store, clone.Accounts[0].ID)
	require.NoError(t, store.DeleteCloneVault(clone.Accounts[0].ID, marker))
	require.NoDirExists(t, cloneDir)
	require.Error(t, marker.Close())
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	require.NoError(t, lock.Close())
}

func TestCloneOperationsReleaseMarkerWhenStorageLockIsBusy(t *testing.T) {
	store := newTestFileStorage(t)
	completed, completionMarker, err := store.CreateCloneVault("Completing clone", "password")
	require.NoError(t, err)
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	require.ErrorIs(t, store.CompleteClone(completed.Accounts[0].ID, completionMarker), ErrStorageBusy)
	require.Error(t, completionMarker.Close())
	require.NoError(t, lock.Close())

	cancelled, cancellationMarker, err := store.CreateCloneVault("Cancelled clone", "password")
	require.NoError(t, err)
	lock, err = store.acquireStorageLock()
	require.NoError(t, err)
	require.ErrorIs(t, store.DeleteCloneVault(cancelled.Accounts[0].ID, cancellationMarker), ErrStorageBusy)
	require.Error(t, cancellationMarker.Close())
	require.NoError(t, lock.Close())

	other, err := NewFileStorage(store.Root())
	require.NoError(t, err)
	defer func() { require.NoError(t, other.Close()) }()
	require.NoDirExists(t, vaultRootPath(store, completed.Accounts[0].ID))
	require.NoDirExists(t, vaultRootPath(store, cancelled.Accounts[0].ID))
}

func TestCreateCloneVaultFailureClosesMarkerBeforeRollback(t *testing.T) {
	store := newTestFileStorage(t)
	key, err := paw.GenerateKey()
	require.NoError(t, err)
	clone, marker, err := store.createVaultWithKey("Failed clone", key, &age.ScryptRecipient{}, true)
	require.Error(t, err)
	require.Nil(t, clone)
	require.Nil(t, marker)
	entries, err := os.ReadDir(storageRootPath(store))
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, storageLockFileName, entries[0].Name())
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	require.NoError(t, lock.Close())
}
