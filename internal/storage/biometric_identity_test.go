// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/test"
)

// TestBiometricIdentityStorage verifies isolation and preserves all other vault files.
func TestBiometricIdentityStorage(t *testing.T) {
	store := newTestFileStorage(t)
	vault := test.CreateVaultWithPassword(t, store, "First", "password")
	first := vault.Accounts[0].ID
	root := vaultRootPath(store, first)
	before := snapshotVaultFiles(t, root)
	require.Contains(t, before, scryptIdentityPath())
	_, err := store.LoadBiometricIdentity(first)
	require.ErrorIs(t, err, ErrBiometricIdentityNotFound)
	require.NoError(t, store.RemoveBiometricIdentity(first))
	one := paw.BiometricIdentity{
		KeyID:      "one",
		Ciphertext: []byte("first"),
	}
	two := paw.BiometricIdentity{
		KeyID:      "two",
		Comment:    "second device",
		Ciphertext: []byte("second"),
	}
	require.NoError(t, store.SaveBiometricIdentity(first, one))
	path := filepath.Join(root, "identities", "biometrics.pem")
	info, err := os.Stat(path)
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	}
	second := test.CreateVault(t, store, "Second").Accounts[0].ID
	_, err = store.LoadBiometricIdentity(second)
	require.ErrorIs(t, err, ErrBiometricIdentityNotFound)
	require.NoError(t, store.SaveBiometricIdentity(second, two))

	reopened, err := NewFileStorage(store.Root())
	require.NoError(t, err)
	defer reopened.Close()
	require.ErrorIs(t, reopened.SaveBiometricIdentity(first, two), os.ErrExist)
	got, err := reopened.LoadBiometricIdentity(first)
	require.NoError(t, err)
	require.Equal(t, one, got)
	key, err := reopened.LoadVaultKey(first, "password")
	require.NoError(t, err)
	loaded, err := reopened.LoadVault(first, key)
	require.NoError(t, err)
	require.Equal(t, first, loaded.Accounts[0].ID)
	require.NoError(t, reopened.RemoveBiometricIdentity(first))
	require.NoError(t, reopened.RemoveBiometricIdentity(first))
	require.Equal(t, before, snapshotVaultFiles(t, root))
	got, err = reopened.LoadBiometricIdentity(second)
	require.NoError(t, err)
	require.Equal(t, two, got)
}

// TestBiometricIdentityErrors checks invalid records, missing vaults and unsafe paths.
func TestBiometricIdentityErrors(t *testing.T) {
	store := newTestFileStorage(t)
	id := test.CreateVault(t, store, "Vault").Accounts[0].ID
	record := paw.BiometricIdentity{
		KeyID:      "local",
		Ciphertext: []byte{1},
	}
	for _, invalid := range []string{"", "../vault", filesystemID(id), "AAAAAAAAAAAAAAAAAAAAAA"} {
		_, err := store.LoadBiometricIdentity(invalid)
		require.Error(t, err)
		require.NotErrorIs(t, err, ErrBiometricIdentityNotFound)
		require.Error(t, store.SaveBiometricIdentity(invalid, record))
		require.Error(t, store.RemoveBiometricIdentity(invalid))
	}
	require.NoDirExists(t, vaultRootPath(store, "AAAAAAAAAAAAAAAAAAAAAA"))
	require.Error(t, store.SaveBiometricIdentity(id, paw.BiometricIdentity{KeyID: "local"}))
	path := filepath.Join(vaultRootPath(store, id), "identities", "biometrics.pem")
	require.NoFileExists(t, path)
	require.NoError(t, os.WriteFile(path, []byte("broken"), 0600))
	_, err := store.LoadBiometricIdentity(id)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrBiometricIdentityNotFound)
	require.ErrorIs(t, store.SaveBiometricIdentity(id, record), os.ErrExist)
	require.NoError(t, store.RemoveBiometricIdentity(id))
	require.NoError(t, os.Mkdir(path, 0700))
	_, err = store.LoadBiometricIdentity(id)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrBiometricIdentityNotFound)
	require.Error(t, store.RemoveBiometricIdentity(id))
	require.DirExists(t, path)
}

// TestBiometricIdentityStorageLock checks that only mutations require the writer lock.
func TestBiometricIdentityStorageLock(t *testing.T) {
	store := newTestFileStorage(t)
	id := test.CreateVault(t, store, "Vault").Accounts[0].ID
	record := paw.BiometricIdentity{
		KeyID:      "local",
		Ciphertext: []byte{1},
	}
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	require.ErrorIs(t, store.SaveBiometricIdentity(id, record), ErrStorageBusy)
	require.NoError(t, lock.Close())
	require.NoError(t, store.SaveBiometricIdentity(id, record))
	lock, err = store.acquireStorageLock()
	require.NoError(t, err)
	defer lock.Close()
	require.ErrorIs(t, store.RemoveBiometricIdentity(id), ErrStorageBusy)
	got, err := store.LoadBiometricIdentity(id)
	require.NoError(t, err)
	require.Equal(t, record, got)
}
