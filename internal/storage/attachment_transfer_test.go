// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
)

func TestReceiveAttachmentPreservesIDAndCleansOnlyNewUnreferencedFiles(t *testing.T) {
	store, vault := newItemStoreVault(t)
	item, err := model.NewNote("Attachment", "content")
	require.NoError(t, err)
	fileID, err := model.NewFileID()
	require.NoError(t, err)
	content := []byte("attachment data")
	digest := sha256.Sum256(content)
	file := cxf.File{
		Type:          cxf.CredentialTypeFile,
		ID:            fileID,
		Name:          "attachment",
		DecryptedSize: uint64(len(content)),
		IntegrityHash: base64.RawURLEncoding.EncodeToString(digest[:]),
	}
	created, err := store.ReceiveAttachment(vault, item.ID, file, bytes.NewReader(content))
	require.NoError(t, err)
	require.True(t, created)
	created, err = store.ReceiveAttachment(vault, item.ID, file, bytes.NewReader(nil))
	require.NoError(t, err)
	require.False(t, created)
	wrong := file
	wrong.DecryptedSize++
	_, err = store.ReceiveAttachment(vault, item.ID, wrong, bytes.NewReader(content))
	require.Error(t, err)
	require.NoError(t, item.AddFile(file))
	require.NoError(t, store.StoreItem(vault, item))
	require.NoError(t, store.CleanupAttachments(vault, item.ID, []string{file.ID}))
	var output bytes.Buffer
	require.NoError(t, store.WriteAttachment(vault, item.ID, file, &output))
	require.Equal(t, content, output.Bytes())
}

func TestReceiveAttachmentStopsAtDeclaredSize(t *testing.T) {
	store, vault := newItemStoreVault(t)
	item, err := model.NewNote("Attachment", "content")
	require.NoError(t, err)
	fileID, err := model.NewFileID()
	require.NoError(t, err)
	content := []byte("12345")
	digest := sha256.Sum256(content)
	file := cxf.File{
		Type:          cxf.CredentialTypeFile,
		ID:            fileID,
		Name:          "attachment",
		DecryptedSize: uint64(len(content)),
		IntegrityHash: base64.RawURLEncoding.EncodeToString(digest[:]),
	}
	// The extra byte exceeds the declared size; the trailing reader must never be read.
	oversized := io.MultiReader(
		bytes.NewReader(append(append([]byte{}, content...), 'x')),
		iotest.ErrReader(errors.New("read past declared size")),
	)
	created, err := store.ReceiveAttachment(vault, item.ID, file, oversized)
	require.False(t, created)
	require.ErrorContains(t, err, "does not match metadata")
	require.NotContains(t, err.Error(), "read past declared size")
}

func TestReceiveAttachmentCleansUpAfterInterruptedRead(t *testing.T) {
	store, vault := newItemStoreVault(t)
	item, err := model.NewNote("Interrupted attachment", "content")
	require.NoError(t, err)
	fileID, err := model.NewFileID()
	require.NoError(t, err)
	content := []byte("expected attachment")
	digest := sha256.Sum256(content)
	file := cxf.File{
		Type:          cxf.CredentialTypeFile,
		ID:            fileID,
		Name:          "attachment",
		DecryptedSize: uint64(len(content)),
		IntegrityHash: base64.RawURLEncoding.EncodeToString(digest[:]),
	}
	interrupted := io.MultiReader(bytes.NewReader(content[:4]), iotest.ErrReader(errors.New("connection interrupted")))
	created, err := store.ReceiveAttachment(vault, item.ID, file, interrupted)
	require.False(t, created)
	require.ErrorContains(t, err, "connection interrupted")
	valid, err := store.VerifyAttachment(vault, item.ID, file)
	require.NoError(t, err)
	require.False(t, valid)
}

func TestSyncCleanupPreventsCommittingItemWithMissingAttachment(t *testing.T) {
	store, vault := newItemStoreVault(t)
	item, err := model.NewNote("Attachment", "content")
	require.NoError(t, err)
	fileID, err := model.NewFileID()
	require.NoError(t, err)
	content := []byte("attachment data")
	digest := sha256.Sum256(content)
	file := cxf.File{
		Type:          cxf.CredentialTypeFile,
		ID:            fileID,
		Name:          "attachment",
		DecryptedSize: uint64(len(content)),
		IntegrityHash: base64.RawURLEncoding.EncodeToString(digest[:]),
	}
	require.NoError(t, item.AddFile(file))
	created, err := store.ReceiveAttachment(vault, item.ID, file, bytes.NewReader(content))
	require.NoError(t, err)
	require.True(t, created)

	other, err := NewFileStorage(store.Root())
	require.NoError(t, err)
	defer other.Close()
	loadedVault, err := other.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	attachmentPath := filepath.Join(vaultRootPath(store, vault.Accounts[0].ID), itemsDirectoryName, filesystemID(item.ID), filesDirectoryName, attachmentFilename(file.ID))
	require.NoFileExists(t, attachmentPath)
	vaultFile := vaultPath(store, vault.Accounts[0].ID)
	beforeVault, err := os.ReadFile(vaultFile)
	require.NoError(t, err)
	beforeCaller := *loadedVault
	beforeCaller.Accounts = cloneVaultAccounts(loadedVault.Accounts)

	storeErr := other.StoreItem(loadedVault, item)
	require.Error(t, storeErr, "StoreItem must reject an Item that references a missing attachment")
	afterVault, err := os.ReadFile(vaultFile)
	require.NoError(t, err)
	require.Equal(t, beforeVault, afterVault)
	require.Equal(t, beforeCaller, *loadedVault)
	require.NoFileExists(t, attachmentPath)

	current, err := model.NewNote("Historical attachment", "updated content")
	require.NoError(t, err)
	historical, err := model.NewNote("Historical attachment", "content")
	require.NoError(t, err)
	historical.ID = current.ID
	historicalFileID, err := model.NewFileID()
	require.NoError(t, err)
	historicalFile := cxf.File{
		Type:          cxf.CredentialTypeFile,
		ID:            historicalFileID,
		Name:          "historical attachment",
		DecryptedSize: uint64(len(content)),
		IntegrityHash: base64.RawURLEncoding.EncodeToString(digest[:]),
	}
	require.NoError(t, historical.AddFile(historicalFile))
	history, err := current.History()
	require.NoError(t, err)
	require.NoError(t, history.AddSnapshot(historical, 1))
	require.NoError(t, current.SetHistory(history))

	historicalAttachmentPath := filepath.Join(vaultRootPath(store, vault.Accounts[0].ID), itemsDirectoryName, filesystemID(current.ID), filesDirectoryName, attachmentFilename(historicalFile.ID))
	beforeVault, err = os.ReadFile(vaultFile)
	require.NoError(t, err)
	storeErr = other.StoreItem(loadedVault, current)
	require.Error(t, storeErr, "StoreItem must reject an Item with a missing historical attachment")
	afterVault, err = os.ReadFile(vaultFile)
	require.NoError(t, err)
	require.Equal(t, beforeVault, afterVault)
	require.NoFileExists(t, historicalAttachmentPath)
}

func TestReceiveAttachmentRejectsStorageLockContentionWithoutCreatingFiles(t *testing.T) {
	store, vault := newItemStoreVault(t)
	content := []byte("attachment data")
	digest := sha256.Sum256(content)
	file := cxf.File{
		Type:          cxf.CredentialTypeFile,
		ID:            testAttachmentID(t),
		Name:          "attachment",
		DecryptedSize: uint64(len(content)),
		IntegrityHash: base64.RawURLEncoding.EncodeToString(digest[:]),
	}
	itemID := testAttachmentID(t)
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	defer lock.Close()

	created, err := store.ReceiveAttachment(vault, itemID, file, bytes.NewReader(content))
	require.ErrorIs(t, err, ErrStorageBusy)
	require.False(t, created)
	require.NoDirExists(t, filepath.Join(vaultRootPath(store, vault.Accounts[0].ID), itemsDirectoryName, filesystemID(itemID)))
}

func TestReceiveAttachmentRejectsStaleVaultWithoutCreatingFiles(t *testing.T) {
	store, vault := newItemStoreVault(t)
	other, err := NewFileStorage(store.Root())
	require.NoError(t, err)
	defer other.Close()
	stale, err := other.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	newerItem, err := model.NewNote("New item", "committed after the stale read")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, newerItem))
	content := []byte("attachment data")
	digest := sha256.Sum256(content)
	file := cxf.File{
		Type:          cxf.CredentialTypeFile,
		ID:            testAttachmentID(t),
		Name:          "attachment",
		DecryptedSize: uint64(len(content)),
		IntegrityHash: base64.RawURLEncoding.EncodeToString(digest[:]),
	}
	itemID := testAttachmentID(t)

	created, err := store.ReceiveAttachment(stale, itemID, file, bytes.NewReader(content))
	require.ErrorIs(t, err, ErrStaleVault)
	require.False(t, created)
	require.NoDirExists(t, filepath.Join(vaultRootPath(store, vault.Accounts[0].ID), itemsDirectoryName, filesystemID(itemID)))
}

func TestAttachmentTransferRequiresUnlockedVault(t *testing.T) {
	store := newTestFileStorage(t)
	itemID := testAttachmentID(t)
	file := cxf.File{Type: cxf.CredentialTypeFile, ID: testAttachmentID(t), Name: "attachment"}
	locked := &model.Vault{}
	t.Run("write", func(t *testing.T) {
		require.ErrorContains(t, store.WriteAttachment(locked, itemID, file, io.Discard), "unlocked vault")
	})
	t.Run("verify", func(t *testing.T) {
		_, err := store.VerifyAttachment(locked, itemID, file)
		require.ErrorContains(t, err, "unlocked vault")
	})
	t.Run("receive", func(t *testing.T) {
		_, err := store.ReceiveAttachment(locked, itemID, file, bytes.NewReader(nil))
		require.ErrorContains(t, err, "unlocked vault")
	})
	t.Run("cleanup", func(t *testing.T) {
		require.ErrorContains(t, store.CleanupAttachments(locked, itemID, nil), "unlocked vault")
	})
}

func TestCleanupAttachmentsRejectsStorageLockContention(t *testing.T) {
	store, vault := newItemStoreVault(t)
	item := newStorageTestItem(t, store, vault, "Attachment")
	content := []byte("uncommitted attachment")
	digest := sha256.Sum256(content)
	file := cxf.File{
		Type:          cxf.CredentialTypeFile,
		ID:            testAttachmentID(t),
		Name:          "attachment",
		DecryptedSize: uint64(len(content)),
		IntegrityHash: base64.RawURLEncoding.EncodeToString(digest[:]),
	}
	created, err := store.ReceiveAttachment(vault, item.ID, file, bytes.NewReader(content))
	require.NoError(t, err)
	require.True(t, created)
	path := filepath.Join(vaultRootPath(store, vault.Accounts[0].ID), itemsDirectoryName, filesystemID(item.ID), filesDirectoryName, attachmentFilename(file.ID))
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	defer lock.Close()

	require.ErrorIs(t, store.CleanupAttachments(vault, item.ID, []string{file.ID}), ErrStorageBusy)
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestCleanupAttachmentsRejectsStaleVault(t *testing.T) {
	store, vault := newItemStoreVault(t)
	item := newStorageTestItem(t, store, vault, "Attachment")
	other, err := NewFileStorage(store.Root())
	require.NoError(t, err)
	defer other.Close()
	stale, err := other.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	content := []byte("uncommitted attachment")
	digest := sha256.Sum256(content)
	file := cxf.File{
		Type:          cxf.CredentialTypeFile,
		ID:            testAttachmentID(t),
		Name:          "attachment",
		DecryptedSize: uint64(len(content)),
		IntegrityHash: base64.RawURLEncoding.EncodeToString(digest[:]),
	}
	created, err := store.ReceiveAttachment(vault, item.ID, file, bytes.NewReader(content))
	require.NoError(t, err)
	require.True(t, created)
	newerItem, err := model.NewNote("New item", "committed after the stale read")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, newerItem))
	path := filepath.Join(vaultRootPath(store, vault.Accounts[0].ID), itemsDirectoryName, filesystemID(item.ID), filesDirectoryName, attachmentFilename(file.ID))
	before, err := os.ReadFile(path)
	require.NoError(t, err)

	err = other.CleanupAttachments(stale, item.ID, []string{file.ID})
	require.ErrorIs(t, err, ErrStaleVault)
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, before, after)
}
