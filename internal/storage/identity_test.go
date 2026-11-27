// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package storage

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"filippo.io/age"
	"filippo.io/age/armor"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
)

// TestCreateVaultStoresPostQuantumIdentityAndEncryptedData checks the current identity format and vault contents.
func TestCreateVaultStoresPostQuantumIdentityAndEncryptedData(t *testing.T) {
	store := newTestFileStorage(t)
	vault := test.CreateVaultWithPassword(t, store, "Personal", "password")
	id := vault.Accounts[0].ID
	require.FileExists(t, keyPath(store, id))
	key, err := store.LoadVaultKey(id, "password")
	require.NoError(t, err)
	_, err = age.ParseHybridIdentity(key.String())
	require.NoError(t, err)

	item, err := model.NewNote("Encrypted note", "private content")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, item))
	history, err := item.History()
	require.NoError(t, err)
	require.NoError(t, history.AddSnapshot(item, 123))
	require.NoError(t, item.SetHistory(history))
	require.NoError(t, store.StoreItem(vault, item))
	file, err := store.AddAttachment(vault, item.ID, "document.txt", strings.NewReader("private attachment"))
	require.NoError(t, err)
	item, err = store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	history, err = item.History()
	require.NoError(t, err)

	loadedVault, err := store.LoadVault(id, key)
	require.NoError(t, err)
	loadedItem, err := store.LoadItem(loadedVault, item.ID)
	require.NoError(t, err)
	require.Equal(t, item.Title, loadedItem.Title)
	loadedHistory, err := loadedItem.History()
	require.NoError(t, err)
	require.Equal(t, history, loadedHistory)
	require.NoError(t, store.SaveAttachment(loadedVault, item.ID, file.ID, attachmentDestination(t)))
}

// TestLoadVaultKeyWithStorageLockAndMigrationDirectories verifies loading leaves locked storage untouched.
func TestLoadVaultKeyWithStorageLockAndMigrationDirectories(t *testing.T) {
	store := newTestFileStorage(t)
	vault := test.CreateVaultWithPassword(t, store, "Personal", "password")
	active := vaultRootPath(store, vault.Accounts[0].ID)
	stage := active + ".pq-stage"
	backup := active + ".pq-backup"
	for _, dir := range []string{stage, backup} {
		require.NoError(t, os.Mkdir(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "preserved"), []byte("migration data"), 0o600))
	}
	beforeVault := snapshotVaultFiles(t, active)
	beforeStage := snapshotVaultFiles(t, stage)
	beforeBackup := snapshotVaultFiles(t, backup)
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	defer lock.Close()

	key, err := store.LoadVaultKey(vault.Accounts[0].ID, "password")
	require.NoError(t, err)
	require.Equal(t, vault.Key().String(), key.String())
	require.Equal(t, beforeVault, snapshotVaultFiles(t, active))
	require.Equal(t, beforeStage, snapshotVaultFiles(t, stage))
	require.Equal(t, beforeBackup, snapshotVaultFiles(t, backup))
}

// TestLoadVaultKeyRejectsLegacyIdentityWithoutChangingVaultData checks legacy data is preserved on rejection.
func TestLoadVaultKeyRejectsLegacyIdentityWithoutChangingVaultData(t *testing.T) {
	store := newTestFileStorage(t)
	vault := test.CreateVaultWithPassword(t, store, "Personal", "password")
	id := vault.Accounts[0].ID
	require.NoError(t, os.Remove(keyPath(store, id)))

	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	var wrapped bytes.Buffer
	recipient, err := age.NewScryptRecipient("password")
	require.NoError(t, err)
	armored := armor.NewWriter(&wrapped)
	encrypted, err := age.Encrypt(armored, recipient)
	require.NoError(t, err)
	_, err = io.WriteString(encrypted, identity.String()+"\n")
	require.NoError(t, err)
	require.NoError(t, encrypted.Close())
	require.NoError(t, armored.Close())
	legacyPath := filepath.Join(vaultRootPath(store, id), legacyIdentityFileName)
	require.NoError(t, os.WriteFile(legacyPath, wrapped.Bytes(), 0o600))

	stage := vaultRootPath(store, id) + ".pq-stage"
	backup := vaultRootPath(store, id) + ".pq-backup"
	for _, dir := range []string{stage, backup} {
		require.NoError(t, os.Mkdir(dir, 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "preserved"), []byte("migration data"), 0o600))
	}
	beforeVault := snapshotVaultFiles(t, vaultRootPath(store, id))
	beforeStage := snapshotVaultFiles(t, stage)
	beforeBackup := snapshotVaultFiles(t, backup)

	_, err = store.LoadVaultKey(id, "password")
	require.ErrorContains(t, err, "legacy X25519 vault identity is unsupported")
	require.ErrorContains(t, err, "Paw v0.34.0")
	require.Equal(t, beforeVault, snapshotVaultFiles(t, vaultRootPath(store, id)))
	require.Equal(t, beforeStage, snapshotVaultFiles(t, stage))
	require.Equal(t, beforeBackup, snapshotVaultFiles(t, backup))
	require.FileExists(t, legacyPath)
	require.DirExists(t, stage)
	require.DirExists(t, backup)
}

// TestLoadVaultKeyWrongPasswordPreservesPostQuantumIdentity checks authentication failures do not alter the key.
func TestLoadVaultKeyWrongPasswordPreservesPostQuantumIdentity(t *testing.T) {
	store := newTestFileStorage(t)
	vault := test.CreateVaultWithPassword(t, store, "Personal", "correct password")
	before := snapshotVaultFiles(t, vaultRootPath(store, vault.Accounts[0].ID))
	_, err := store.LoadVaultKey(vault.Accounts[0].ID, "wrong password")
	require.Error(t, err)
	require.Equal(t, before, snapshotVaultFiles(t, vaultRootPath(store, vault.Accounts[0].ID)))
}

// snapshotVaultFiles records file contents under a vault or migration directory.
func snapshotVaultFiles(t *testing.T, root string) map[string][]byte {
	t.Helper()
	files := make(map[string][]byte)
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files[relative], err = os.ReadFile(path)
		return err
	})
	require.NoError(t, err)
	return files
}

// attachmentDestination returns a temporary path for restoring a test attachment.
func attachmentDestination(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	return filepath.Join(dir, "attachment.txt")
}
