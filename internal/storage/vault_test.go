// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"bytes"
	json "encoding/json/v2"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/test"
)

func TestCreateVaultWithKeyStoresTheProvidedKey(t *testing.T) {
	store := newTestFileStorage(t)
	key, err := paw.GenerateKey()
	require.NoError(t, err)
	recipient, err := test.NewPasswordRecipient("fixture-password")
	require.NoError(t, err)
	vault, err := store.CreateVaultWithKey("Personal", key)
	require.NoError(t, err)
	require.Same(t, key, vault.Key())
	require.NoFileExists(t, keyPath(store, vault.Accounts[0].ID))
	loadedVault, err := store.LoadVault(vault.Accounts[0].ID, key)
	require.NoError(t, err)
	require.Equal(t, "Personal", loadedVault.Metadata.VaultName)
	require.NoError(t, store.SaveVaultKey(vault.Accounts[0].ID, key, recipient))

	loadedKey, err := store.LoadVaultKey(vault.Accounts[0].ID, "fixture-password")
	require.NoError(t, err)
	require.Equal(t, key.String(), loadedKey.String())
	loadedVault, err = store.LoadVault(vault.Accounts[0].ID, loadedKey)
	require.NoError(t, err)
	require.Equal(t, "Personal", loadedVault.Metadata.VaultName)
}

func TestCreateVaultWithWorkFactorRejectsInvalidWorkFactorWithoutPublishingVault(t *testing.T) {
	store := newTestFileStorage(t)
	before, err := os.ReadDir(storageRootPath(store))
	require.NoError(t, err)

	vault, err := store.CreateVaultWithWorkFactor("Personal", "password", paw.ScryptWorkFactorMax+1)
	require.Error(t, err)
	require.Nil(t, vault)

	after, err := os.ReadDir(storageRootPath(store))
	require.NoError(t, err)
	require.Equal(t, before, after)
	vaults, err := store.Vaults()
	require.NoError(t, err)
	require.Empty(t, vaults)
}

func TestCreateVaultWithWorkFactorPersistsRequestedScryptWorkFactor(t *testing.T) {
	store := newTestFileStorage(t)
	vault, err := store.CreateVaultWithWorkFactor("Personal", "password", 19)
	require.NoError(t, err)

	identity, err := os.Open(keyPath(store, vault.Accounts[0].ID))
	require.NoError(t, err)
	defer identity.Close()

	workFactor, err := paw.ReadScryptWorkFactor(identity)
	require.NoError(t, err)
	require.Equal(t, 19, workFactor)
}

func TestCreateVaultWithKeyRejectsStorageLockContention(t *testing.T) {
	store := newTestFileStorage(t)
	key, err := paw.GenerateKey()
	require.NoError(t, err)
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	defer lock.Close()
	before, err := os.ReadDir(storageRootPath(store))
	require.NoError(t, err)
	vault, createErr := store.CreateVaultWithKey("Personal", key)
	require.ErrorIs(t, createErr, ErrStorageBusy)
	require.Nil(t, vault)
	after, err := os.ReadDir(storageRootPath(store))
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestSaveVaultKeyRejectsStorageLockContention(t *testing.T) {
	store := newTestFileStorage(t)
	vault := test.CreateVaultWithPassword(t, store, "Personal", "current-password")
	key, err := paw.GenerateKey()
	require.NoError(t, err)
	recipient, err := test.NewPasswordRecipient("next-password")
	require.NoError(t, err)
	protectedKey := keyPath(store, vault.Accounts[0].ID)
	before, err := os.ReadFile(protectedKey)
	require.NoError(t, err)
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	defer lock.Close()
	err = store.SaveVaultKey(vault.Accounts[0].ID, key, recipient)
	require.ErrorIs(t, err, ErrStorageBusy)
	after, err := os.ReadFile(protectedKey)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

// TestDecryptVault checks encrypted files decode as complete CXF vaults.
func TestDecryptVault(t *testing.T) {
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	vault, err := model.NewVault(key, "Personal")
	require.NoError(t, err)

	var encrypted bytes.Buffer
	require.NoError(t, encrypt(key, &encrypted, vault))
	require.NotContains(t, encrypted.String(), "Personal")

	decoded, err := decryptVault(key, bytes.NewReader(encrypted.Bytes()))
	require.NoError(t, err)
	require.Equal(t, vault.Header, decoded.Header)
	require.Same(t, key, decoded.Key())
}

// TestDecryptVaultRejectsTrailingJSON checks the reader accepts only one document.
func TestDecryptVaultRejectsTrailingJSON(t *testing.T) {
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	vault, err := model.NewVault(key, "Personal")
	require.NoError(t, err)
	data, err := json.Marshal(vault, json.Deterministic(true))
	require.NoError(t, err)
	data = append(data, []byte(` {}`)...)

	var encrypted bytes.Buffer
	writeEncrypted(t, key, &encrypted, data)

	_, err = decryptVault(key, bytes.NewReader(encrypted.Bytes()))
	require.ErrorContains(t, err, "could not decode vault")
}

// TestDecryptVaultRejectsTruncatedAge checks age authentication errors are returned.
func TestDecryptVaultRejectsTruncatedAge(t *testing.T) {
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	vault, err := model.NewVault(key, "Personal")
	require.NoError(t, err)
	var encrypted bytes.Buffer
	require.NoError(t, encrypt(key, &encrypted, vault))
	truncated := encrypted.Bytes()[:encrypted.Len()-1]

	_, err = decryptVault(key, bytes.NewReader(truncated))
	require.Error(t, err)
}

// TestDecryptItem checks encrypted CXF items round-trip and match their file ID.
func TestDecryptItem(t *testing.T) {
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	item, err := model.NewNote("Title", "Content")
	require.NoError(t, err)
	var encrypted bytes.Buffer
	require.NoError(t, encrypt(key, &encrypted, item))
	require.NotContains(t, encrypted.String(), "Content")

	decoded, err := decryptItem(key, bytes.NewReader(encrypted.Bytes()), item.ID)
	require.NoError(t, err)
	require.Equal(t, item.ID, decoded.ID)
	require.Equal(t, item.Title, decoded.Title)
	require.Equal(t, item.Credentials, decoded.Credentials)
	require.Equal(t, item.Metadata, decoded.Metadata)
}

// TestDecryptItemRejectsWrongID checks the item ID matches the filename ID.
func TestDecryptItemRejectsWrongID(t *testing.T) {
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	item, err := model.NewNote("Title", "Content")
	require.NoError(t, err)
	var encrypted bytes.Buffer
	require.NoError(t, encrypt(key, &encrypted, item))

	_, err = decryptItem(key, bytes.NewReader(encrypted.Bytes()), "another-id")
	require.ErrorContains(t, err, "does not match expected ID")
}

// TestDecryptItemRejectsTrailingJSON checks the item reader rejects extra documents.
func TestDecryptItemRejectsTrailingJSON(t *testing.T) {
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	item, err := model.NewNote("Title", "Content")
	require.NoError(t, err)
	data, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	data = append(data, []byte(` {}`)...)
	var encrypted bytes.Buffer
	writeEncrypted(t, key, &encrypted, data)

	_, err = decryptItem(key, bytes.NewReader(encrypted.Bytes()), item.ID)
	require.ErrorContains(t, err, "could not decode item")
}

// writeEncrypted encrypts raw JSON for reader failure tests.
func writeEncrypted(t *testing.T, key *paw.Key, dst *bytes.Buffer, data []byte) {
	t.Helper()
	writer, err := key.Encrypt(dst)
	require.NoError(t, err)
	_, writeErr := writer.Write(data)
	closeErr := writer.Close()
	require.NoError(t, writeErr)
	require.NoError(t, closeErr)
}
