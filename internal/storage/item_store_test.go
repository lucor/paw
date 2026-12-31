// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"

	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
)

// TestStoreCXFItem checks creation and editing preserve full items and derived summaries.
func TestStoreCXFItem(t *testing.T) {
	storage, vault := newItemStoreVault(t)
	key := vault.Key()
	vaultExtension := jsontext.Value(`{"name":"example.com/vault","value":"Preserved vault data"}`)
	vault.Accounts[0].Extensions = append(vault.Accounts[0].Extensions, vaultExtension)
	vault.Timestamp = 1
	root, err := storage.openVaultRoot(vault.Accounts[0].ID)
	require.NoError(t, err)
	require.NoError(t, storage.storeEncryptedInRoot(root, vaultFileName, key, vault))
	require.NoError(t, root.Close())
	item, err := model.NewNote("Original title", "Synthetic note secret")
	require.NoError(t, err)
	item.Tags = []string{"work", "Personal"}
	created := uint64(1700000000)
	item.CreationAt, item.ModifiedAt = &created, &created
	item.Extensions = append(item.Extensions, jsontext.Value(`{"name":"example.com/item","secret":"Private extension value"}`))
	item.Credentials = append(item.Credentials, jsontext.Value(`{"type":"example-credential","value":"Private credential value"}`))
	start := uint64(time.Now().Unix())
	require.NoError(t, storage.StoreItem(vault, item))
	require.GreaterOrEqual(t, vault.Timestamp, start)
	require.LessOrEqual(t, vault.Timestamp, uint64(time.Now().Unix()))
	require.Same(t, key, vault.Key())
	assertStoredCXFItem(t, storage, vault, item)

	other, err := model.NewNote("Other note", "Other content")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, other))
	otherSummary := vault.Accounts[0].Items[1]
	item.Title = "Renamed title"
	item.Tags = []string{"work", "Personal", "edited"}
	modified := created + 60
	item.ModifiedAt = &modified
	replacement, err := model.NewNote("Unused title", "Edited note secret")
	require.NoError(t, err)
	item.Credentials[0] = replacement.Credentials[0]
	require.NoError(t, storage.StoreItem(vault, item))
	require.Len(t, vault.Accounts[0].Items, 2)
	require.Equal(t, otherSummary, vault.Accounts[0].Items[1])
	require.Equal(t, created, *item.CreationAt)
	history, err := item.History()
	require.NoError(t, err)
	require.Empty(t, history.Entries, "StoreItem must not create user-edit history")
	assertStoredCXFItem(t, storage, vault, item)
	require.Equal(t, item.Tags, vault.Accounts[0].Items[0].Tags)
	item.Tags = []string{"Personal"}
	require.NoError(t, storage.StoreItem(vault, item))
	require.Equal(t, []string{"Personal"}, vault.Accounts[0].Items[0].Tags)
	item.Tags = nil
	require.NoError(t, storage.StoreItem(vault, item))
	require.Nil(t, vault.Accounts[0].Items[0].Tags)
	decoded := readStoredCXFVault(t, storage, vault)
	require.Contains(t, decoded.Accounts[0].Extensions, vaultExtension)
	require.Equal(t, vault.Header, decoded.Header)
}

func TestStoreItemRequiresValidTitleWithoutChangingStorage(t *testing.T) {
	for _, title := range []string{"", " \t\n"} {
		t.Run(fmt.Sprintf("create_%q", title), func(t *testing.T) {
			storage, vault := newItemStoreVault(t)
			item, err := model.NewNote("temporary", "content")
			require.NoError(t, err)
			item.Title = title
			beforeVaultFile, err := os.ReadFile(vaultPath(storage, vault.Accounts[0].ID))
			require.NoError(t, err)

			err = storage.StoreItem(vault, item)
			require.ErrorContains(t, err, "could not prepare item")
			require.Empty(t, vault.Accounts[0].Items)
			afterVaultFile, err := os.ReadFile(vaultPath(storage, vault.Accounts[0].ID))
			require.NoError(t, err)
			require.Equal(t, beforeVaultFile, afterVaultFile)
			require.NoDirExists(t, filepath.Join(vaultRootPath(storage, vault.Accounts[0].ID), itemsDirectoryName, filesystemID(item.ID)))
		})

		t.Run(fmt.Sprintf("update_%q", title), func(t *testing.T) {
			storage, vault := newItemStoreVault(t)
			item, err := model.NewNote("valid title", "content")
			require.NoError(t, err)
			require.NoError(t, storage.StoreItem(vault, item))
			persisted, err := storage.LoadItem(vault, item.ID)
			require.NoError(t, err)
			beforeHash, err := persisted.StateHash()
			require.NoError(t, err)
			beforeVaultFile, err := os.ReadFile(vaultPath(storage, vault.Accounts[0].ID))
			require.NoError(t, err)
			beforeSummary := vault.Accounts[0].Items[0]
			beforeItemFile, err := os.ReadFile(itemPath(storage, vault.Accounts[0].ID, item.ID, beforeHash))
			require.NoError(t, err)

			item.Title = title
			err = storage.StoreItem(vault, item)
			require.ErrorContains(t, err, "could not prepare item")
			require.Equal(t, beforeSummary, vault.Accounts[0].Items[0])
			afterVaultFile, err := os.ReadFile(vaultPath(storage, vault.Accounts[0].ID))
			require.NoError(t, err)
			require.Equal(t, beforeVaultFile, afterVaultFile)
			afterItemFile, err := os.ReadFile(itemPath(storage, vault.Accounts[0].ID, item.ID, beforeHash))
			require.NoError(t, err)
			require.Equal(t, beforeItemFile, afterItemFile)
			after, err := storage.LoadItem(vault, item.ID)
			require.NoError(t, err)
			afterHash, err := after.StateHash()
			require.NoError(t, err)
			require.Equal(t, beforeHash, afterHash)
			require.Equal(t, "valid title", after.Title)
		})
	}

	storage, vault := newItemStoreVault(t)
	item, err := model.NewNote("  valid title \t", "content")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, item))
	persisted, err := storage.LoadItem(vault, item.ID)
	require.NoError(t, err)
	require.Equal(t, "  valid title \t", persisted.Title)
}

func TestAddAttachmentCommitsBlobAndHistory(t *testing.T) {
	storage, vault := newItemStoreVault(t)
	item, err := model.NewNote("Attachment note", "content")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, item))
	file, err := storage.AddAttachment(vault, item.ID, "same name.bin", bytes.NewReader([]byte{0, 255, 1}))
	require.NoError(t, err)
	loaded, err := storage.LoadItem(vault, item.ID)
	require.NoError(t, err)
	files, err := loaded.Files()
	require.NoError(t, err)
	require.Equal(t, []cxf.File{file}, files)
	listed, err := storage.ListAttachments(vault, item.ID)
	require.NoError(t, err)
	require.Equal(t, []cxf.File{file}, listed)
	directory := test.TempDir(t)
	destination := filepath.Join(directory, "attachment.bin")
	beforeHash, err := loaded.StateHash()
	require.NoError(t, err)
	err = storage.SaveAttachment(vault, item.ID, file.ID, destination)
	require.NoError(t, err)
	content, err := os.ReadFile(destination)
	require.NoError(t, err)
	require.Equal(t, []byte{0, 255, 1}, content)
	after, err := storage.LoadItem(vault, item.ID)
	require.NoError(t, err)
	afterHash, err := after.StateHash()
	require.NoError(t, err)
	require.Equal(t, beforeHash, afterHash)
	history, err := loaded.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 1)
	require.Equal(t, item.ID, history.Entries[0].Item.ID)
	require.NoError(t, storage.RemoveAttachment(vault, item.ID, file.ID))
	removed, err := storage.LoadItem(vault, item.ID)
	require.NoError(t, err)
	files, err = removed.Files()
	require.NoError(t, err)
	require.Empty(t, files)
	history, err = removed.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 2)
	root, err := storage.openVaultRoot(vault.Accounts[0].ID)
	require.NoError(t, err)
	attachmentPath := filepath.Join(itemsDirectoryName, filesystemID(item.ID), filesDirectoryName, attachmentFilename(file.ID))
	_, err = root.Stat(attachmentPath)
	require.NoError(t, err, "history still references the encrypted blob")
	require.NoError(t, root.Close())
	for i := range 10 {
		previous, err := storage.LoadItem(vault, item.ID)
		require.NoError(t, err)
		proposed := *previous
		proposed.Title = fmt.Sprintf("Attachment note %d", i)
		now := uint64(time.Now().Unix())
		updated, changed, err := model.PrepareItemEdit(previous, &proposed, now, now)
		require.NoError(t, err)
		require.True(t, changed)
		require.NoError(t, storage.StoreItem(vault, updated))
	}
	root, err = storage.openVaultRoot(vault.Accounts[0].ID)
	require.NoError(t, err)
	_, err = root.Stat(attachmentPath)
	require.ErrorIs(t, err, os.ErrNotExist, "blob is removed after its last history reference expires")
	require.NoError(t, root.Close())
}

func TestAddAttachmentRejectsStorageLockContention(t *testing.T) {
	storage, vault := newItemStoreVault(t)
	item, err := model.NewNote("Locked", "original content")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, item))
	vaultFile := vaultPath(storage, vault.Accounts[0].ID)
	beforeVault, err := os.ReadFile(vaultFile)
	require.NoError(t, err)
	itemFile := itemPath(storage, vault.Accounts[0].ID, item.ID, testItemStateHash(t, item))
	beforeItem, err := os.ReadFile(itemFile)
	require.NoError(t, err)
	filesDir := filepath.Join(filepath.Dir(itemFile), filesDirectoryName)

	lock, err := storage.acquireStorageLock()
	require.NoError(t, err)
	_, err = storage.AddAttachment(vault, item.ID, "blocked.bin", bytes.NewReader([]byte("blocked")))
	require.ErrorIs(t, err, ErrStorageBusy)
	require.NoError(t, lock.Close())
	afterVault, err := os.ReadFile(vaultFile)
	require.NoError(t, err)
	require.Equal(t, beforeVault, afterVault)
	afterItem, err := os.ReadFile(itemFile)
	require.NoError(t, err)
	require.Equal(t, beforeItem, afterItem)
	require.NoDirExists(t, filesDir)
}

func TestAddAttachmentRejectsStaleVault(t *testing.T) {
	storage, vault := newItemStoreVault(t)
	item, err := model.NewNote("Stale", "original content")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, item))
	other, err := NewFileStorage(storage.Root())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, other.Close()) })
	stale, err := other.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	newer, err := model.NewNote("Newer", "committed content")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, newer))
	vaultFile := vaultPath(storage, vault.Accounts[0].ID)
	beforeVault, err := os.ReadFile(vaultFile)
	require.NoError(t, err)
	itemFile := itemPath(storage, vault.Accounts[0].ID, item.ID, testItemStateHash(t, item))
	beforeItem, err := os.ReadFile(itemFile)
	require.NoError(t, err)
	filesDir := filepath.Join(filepath.Dir(itemFile), filesDirectoryName)

	_, err = other.AddAttachment(stale, item.ID, "stale.bin", bytes.NewReader([]byte("stale")))
	require.ErrorIs(t, err, ErrStaleVault)
	afterVault, err := os.ReadFile(vaultFile)
	require.NoError(t, err)
	require.Equal(t, beforeVault, afterVault)
	afterItem, err := os.ReadFile(itemFile)
	require.NoError(t, err)
	require.Equal(t, beforeItem, afterItem)
	require.NoDirExists(t, filesDir)
}

func TestAddAttachmentUnreadableVaultKeepsPreviousItemUsable(t *testing.T) {
	storage, vault := newItemStoreVault(t)
	item, err := model.NewNote("commit failure", "old content")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, item))
	before, err := storage.LoadItem(vault, item.ID)
	require.NoError(t, err)
	beforeHash, err := before.StateHash()
	require.NoError(t, err)
	vaultFile := vaultPath(storage, vault.Accounts[0].ID)
	blocked := vaultFile + ".blocked"
	require.NoError(t, os.Rename(vaultFile, blocked))
	require.NoError(t, os.Mkdir(vaultFile, 0700))
	_, addErr := storage.AddAttachment(vault, item.ID, "orphan.bin", bytes.NewReader([]byte("payload")))
	require.Error(t, addErr)
	require.NoError(t, os.Remove(vaultFile))
	require.NoError(t, os.Rename(blocked, vaultFile))
	after, err := storage.LoadItem(vault, item.ID)
	require.NoError(t, err)
	afterHash, err := after.StateHash()
	require.NoError(t, err)
	require.Equal(t, beforeHash, afterHash)
	files, err := after.Files()
	require.NoError(t, err)
	require.Empty(t, files)
	filesDir := filepath.Join(vaultRootPath(storage, vault.Accounts[0].ID), itemsDirectoryName, filesystemID(item.ID), filesDirectoryName)
	require.NoDirExists(t, filesDir)
}

func TestRemoveAttachmentCommitFailureKeepsReferenceAndBlob(t *testing.T) {
	storage, vault := newItemStoreVault(t)
	item, err := model.NewNote("remove failure", "note")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, item))
	file, err := storage.AddAttachment(vault, item.ID, "file.bin", bytes.NewReader([]byte("payload")))
	require.NoError(t, err)
	vaultFile := vaultPath(storage, vault.Accounts[0].ID)
	blocked := vaultFile + ".blocked"
	require.NoError(t, os.Rename(vaultFile, blocked))
	require.NoError(t, os.Mkdir(vaultFile, 0700))
	require.Error(t, storage.RemoveAttachment(vault, item.ID, file.ID))
	require.NoError(t, os.Remove(vaultFile))
	require.NoError(t, os.Rename(blocked, vaultFile))
	current, err := storage.LoadItem(vault, item.ID)
	require.NoError(t, err)
	files, err := current.Files()
	require.NoError(t, err)
	require.Equal(t, []cxf.File{file}, files)
	root, err := storage.openVaultRoot(vault.Accounts[0].ID)
	require.NoError(t, err)
	path := filepath.Join(itemsDirectoryName, filesystemID(item.ID), filesDirectoryName, attachmentFilename(file.ID))
	info, err := root.Stat(path)
	require.NoError(t, err)
	require.True(t, info.Mode().IsRegular())
	require.NoError(t, root.Close())
}

func TestRemoveAttachmentRejectsStorageLockContention(t *testing.T) {
	storage, vault := newItemStoreVault(t)
	item, err := model.NewNote("Locked", "original content")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, item))
	file, err := storage.AddAttachment(vault, item.ID, "file.bin", bytes.NewReader([]byte("payload")))
	require.NoError(t, err)
	current, err := storage.LoadItem(vault, item.ID)
	require.NoError(t, err)
	vaultFile := vaultPath(storage, vault.Accounts[0].ID)
	beforeVault, err := os.ReadFile(vaultFile)
	require.NoError(t, err)
	itemFile := itemPath(storage, vault.Accounts[0].ID, item.ID, testItemStateHash(t, current))
	beforeItem, err := os.ReadFile(itemFile)
	require.NoError(t, err)
	blobFile := filepath.Join(filepath.Dir(itemFile), filesDirectoryName, attachmentFilename(file.ID))
	beforeBlob, err := os.ReadFile(blobFile)
	require.NoError(t, err)

	lock, err := storage.acquireStorageLock()
	require.NoError(t, err)
	require.ErrorIs(t, storage.RemoveAttachment(vault, item.ID, file.ID), ErrStorageBusy)
	require.NoError(t, lock.Close())
	afterVault, err := os.ReadFile(vaultFile)
	require.NoError(t, err)
	require.Equal(t, beforeVault, afterVault)
	afterItem, err := os.ReadFile(itemFile)
	require.NoError(t, err)
	require.Equal(t, beforeItem, afterItem)
	afterBlob, err := os.ReadFile(blobFile)
	require.NoError(t, err)
	require.Equal(t, beforeBlob, afterBlob)
	current, err = storage.LoadItem(vault, item.ID)
	require.NoError(t, err)
	files, err := current.Files()
	require.NoError(t, err)
	require.Equal(t, []cxf.File{file}, files)
}

func TestRemoveAttachmentRejectsStaleVault(t *testing.T) {
	storage, vault := newItemStoreVault(t)
	item, err := model.NewNote("Stale", "original content")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, item))
	file, err := storage.AddAttachment(vault, item.ID, "file.bin", bytes.NewReader([]byte("payload")))
	require.NoError(t, err)
	other, err := NewFileStorage(storage.Root())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, other.Close()) })
	stale, err := other.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	newer, err := model.NewNote("Newer", "committed content")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, newer))
	current, err := storage.LoadItem(vault, item.ID)
	require.NoError(t, err)
	vaultFile := vaultPath(storage, vault.Accounts[0].ID)
	beforeVault, err := os.ReadFile(vaultFile)
	require.NoError(t, err)
	itemFile := itemPath(storage, vault.Accounts[0].ID, item.ID, testItemStateHash(t, current))
	beforeItem, err := os.ReadFile(itemFile)
	require.NoError(t, err)
	blobFile := filepath.Join(filepath.Dir(itemFile), filesDirectoryName, attachmentFilename(file.ID))
	beforeBlob, err := os.ReadFile(blobFile)
	require.NoError(t, err)

	require.ErrorIs(t, other.RemoveAttachment(stale, item.ID, file.ID), ErrStaleVault)
	afterVault, err := os.ReadFile(vaultFile)
	require.NoError(t, err)
	require.Equal(t, beforeVault, afterVault)
	afterItem, err := os.ReadFile(itemFile)
	require.NoError(t, err)
	require.Equal(t, beforeItem, afterItem)
	afterBlob, err := os.ReadFile(blobFile)
	require.NoError(t, err)
	require.Equal(t, beforeBlob, afterBlob)
	current, err = storage.LoadItem(vault, item.ID)
	require.NoError(t, err)
	files, err := current.Files()
	require.NoError(t, err)
	require.Equal(t, []cxf.File{file}, files)
}

func TestStoreItemHashNeverEntersCompleteItem(t *testing.T) {
	storage, vault := newItemStoreVault(t)
	item, err := model.NewNote("Hashed summary", "synthetic content")
	require.NoError(t, err)
	item.Extensions = append(item.Extensions, jsontext.Value(`{"name":"paw.pm/item-hash","algorithm":"sha256","hash":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`))
	require.NoError(t, storage.StoreItem(vault, item))

	fullItem := readStoredCXFItem(t, storage, vault, item.ID)
	fullItemJSON, err := json.Marshal(fullItem, json.Deterministic(true))
	require.NoError(t, err)
	require.NotContains(t, string(fullItemJSON), "paw.pm/item-hash")
	history, err := fullItem.History()
	require.NoError(t, err)
	require.Empty(t, history.Entries)

	storedVault := readStoredCXFVault(t, storage, vault)
	var hashFound bool
	for _, extension := range storedVault.Accounts[0].Items[0].Extensions {
		var decoded struct {
			Name string `json:"name"`
			Hash string `json:"hash"`
		}
		require.NoError(t, json.Unmarshal(extension, &decoded))
		if decoded.Name == "paw.pm/item-hash" {
			hashFound = true
			want, err := fullItem.StateHash()
			require.NoError(t, err)
			require.Equal(t, want, decoded.Hash)
		}
	}
	require.True(t, hashFound)
}

func TestStoreItemEditsPreserveHistoryOrderAndStateHash(t *testing.T) {
	storage, vault := newItemStoreVault(t)
	item, err := model.NewNote("Original", "synthetic content")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, item))

	edits := []struct {
		title      string
		capturedAt uint64
	}{
		{
			title:      "First edit",
			capturedAt: 30,
		},
		{
			title:      "Second edit",
			capturedAt: 20,
		},
	}
	for i, edit := range edits {
		previous, err := storage.LoadItem(vault, item.ID)
		require.NoError(t, err)
		proposed := *previous
		proposed.Title = edit.title
		modifiedAt := uint64(40 + i)
		updated, changed, err := model.PrepareItemEdit(previous, &proposed, edit.capturedAt, modifiedAt)
		require.NoError(t, err)
		require.True(t, changed)
		require.NoError(t, storage.StoreItem(vault, updated))
	}

	reopened, err := storage.LoadItem(vault, item.ID)
	require.NoError(t, err)
	history, err := reopened.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 2)
	require.Equal(t, "Original", history.Entries[0].Item.Title)
	require.Equal(t, "First edit", history.Entries[1].Item.Title)
	require.Equal(t, uint64(30), history.Entries[0].CapturedAt)
	require.Equal(t, uint64(20), history.Entries[1].CapturedAt)

	stateHash, err := reopened.StateHash()
	require.NoError(t, err)
	unchangedProposal := *reopened
	_, changed, err := model.PrepareItemEdit(reopened, &unchangedProposal, 99, 99)
	require.NoError(t, err)
	require.False(t, changed)
	require.NoError(t, storage.StoreItem(vault, reopened))
	reopened, err = storage.LoadItem(vault, item.ID)
	require.NoError(t, err)
	reopenedHash, err := reopened.StateHash()
	require.NoError(t, err)
	require.Equal(t, stateHash, reopenedHash)
	reopenedHistory, err := reopened.History()
	require.NoError(t, err)
	require.Equal(t, history, reopenedHistory)
	assertStoredCXFItem(t, storage, vault, reopened)
}

// TestStoreCXFItemFailures checks storage failures preserve vault state and caller memory.
func TestStoreCXFItemFailures(t *testing.T) {
	for _, phase := range []string{"item", "vault"} {
		t.Run(phase, func(t *testing.T) {
			if phase == "vault" && (runtime.GOOS == "windows" || os.Geteuid() == 0) {
				t.Skip("vault commit permission failure requires a non-root Unix process")
			}

			storage, vault := newItemStoreVault(t)
			item, err := model.NewNote("Original", "Original content")
			require.NoError(t, err)
			require.NoError(t, storage.StoreItem(vault, item))
			require.NoError(t, storage.RenameVault(vault, "Unsaved name"))
			before, err := json.Marshal(&vault.Header, json.Deterministic(true))
			require.NoError(t, err)
			vaultFile := vaultPath(storage, vault.Accounts[0].ID)
			beforeFile, err := os.ReadFile(vaultFile)
			require.NoError(t, err)
			oldItemPath := itemPath(storage, vault.Accounts[0].ID, item.ID, testItemStateHash(t, item))
			beforeItemFile, err := os.ReadFile(oldItemPath)
			require.NoError(t, err)
			item.Title = "Edited title"
			beforeCallerItem, err := json.Marshal(item, json.Deterministic(true))
			require.NoError(t, err)
			failingPath := itemPath(storage, vault.Accounts[0].ID, item.ID, testItemStateHash(t, item))
			if phase == "vault" {
				// renameio stages item files in the vault root, so read-only permissions block StoreItem before the vault commit.
				root, err := storage.openVaultRoot(vault.Accounts[0].ID)
				require.NoError(t, err)
				require.NoError(t, storage.storeEncryptedInRoot(root, itemRelativePath(item.ID, testItemStateHash(t, item)), vault.Key(), item))
				require.NoError(t, root.Close())
				vaultDirectory := filepath.Dir(vaultFile)
				require.NoError(t, os.Chmod(filepath.Join(vaultDirectory, itemsDirectoryName), 0o700))
				require.NoError(t, os.Chmod(filepath.Dir(oldItemPath), 0o700))
				require.NoError(t, os.Chmod(vaultDirectory, 0o500))
				t.Cleanup(func() { _ = os.Chmod(vaultDirectory, 0o700) })
			} else {
				require.NoError(t, os.Mkdir(failingPath, 0700))
			}
			err = storage.StoreItem(vault, item)
			if phase == "vault" {
				require.NoError(t, os.Chmod(filepath.Dir(vaultFile), 0o700))
			}
			require.Error(t, err)
			if phase == "item" {
				require.ErrorContains(t, err, "collision")
				actual, err := os.ReadFile(vaultFile)
				require.NoError(t, err)
				require.Equal(t, beforeFile, actual)
				actual, err = os.ReadFile(oldItemPath)
				require.NoError(t, err)
				require.Equal(t, beforeItemFile, actual)
			} else {
				require.ErrorContains(t, err, "after item was saved")
				actual, err := os.ReadFile(vaultFile)
				require.NoError(t, err)
				require.Equal(t, beforeFile, actual)
				actual, err = os.ReadFile(oldItemPath)
				require.NoError(t, err)
				require.Equal(t, beforeItemFile, actual)
				newItemFile := itemPath(storage, vault.Accounts[0].ID, item.ID, testItemStateHash(t, item))
				newItemData, err := os.ReadFile(newItemFile)
				require.NoError(t, err)
				newItem, err := decryptItem(vault.Key(), bytes.NewReader(newItemData), item.ID)
				require.NoError(t, err)
				require.Equal(t, item.Item, newItem.Item)
				require.Equal(t, item.Metadata, newItem.Metadata)
			}
			after, err := json.Marshal(&vault.Header, json.Deterministic(true))
			require.NoError(t, err)
			require.Equal(t, before, after)
			require.Equal(t, "Unsaved name", vault.Metadata.VaultName)
			afterCallerItem, err := json.Marshal(item, json.Deterministic(true))
			require.NoError(t, err)
			require.Equal(t, beforeCallerItem, afterCallerItem)
		})
	}
}

// TestStoreCXFItemValidatesBeforeWriting checks invalid inputs never open files.
func TestStoreCXFItemValidatesBeforeWriting(t *testing.T) {
	for _, invalid := range []string{"item", "vault", "key"} {
		t.Run(invalid, func(t *testing.T) {
			storage, vault := newItemStoreVault(t)
			vaultFile := vaultPath(storage, vault.Accounts[0].ID)
			before, err := os.ReadFile(vaultFile)
			require.NoError(t, err)
			filesBefore, err := os.ReadDir(filepath.Dir(vaultFile))
			require.NoError(t, err)
			item, err := model.NewNote("Title", "Content")
			require.NoError(t, err)
			switch invalid {
			case "item":
				item.ID = "invalid ID"
			case "vault":
				vault.Accounts = nil
			case "key":
				vault = &model.Vault{Header: vault.Header, Metadata: vault.Metadata}
			}
			err = storage.StoreItem(vault, item)
			require.Error(t, err)
			after, err := os.ReadFile(vaultFile)
			require.NoError(t, err)
			require.Equal(t, before, after)
			files, err := os.ReadDir(filepath.Dir(vaultFile))
			require.NoError(t, err)
			require.Len(t, files, len(filesBefore))
		})
	}
}

// TestDeleteCXFItem checks both backends remove an item and its vault summary.
func TestDeleteCXFItem(t *testing.T) {
	storage, vault := newItemStoreVault(t)
	first, err := model.NewNote("First", "First content")
	require.NoError(t, err)
	second, err := model.NewNote("Second", "Second content")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, first))
	require.NoError(t, storage.StoreItem(vault, second))
	key := vault.Key()
	start := uint64(time.Now().Unix())

	require.NoError(t, storage.DeleteItem(vault, first.ID))
	require.Same(t, key, vault.Key())
	require.GreaterOrEqual(t, vault.Timestamp, start)
	require.Len(t, vault.Accounts[0].Items, 1)
	require.Equal(t, second.ID, vault.Accounts[0].Items[0].ID)
	require.NoFileExists(t, itemPath(storage, vault.Accounts[0].ID, first.ID, testItemStateHash(t, first)))
	require.FileExists(t, itemPath(storage, vault.Accounts[0].ID, second.ID, testItemStateHash(t, second)))
	decoded := readStoredCXFVault(t, storage, vault)
	require.Len(t, decoded.Accounts[0].Items, 1)
	require.Equal(t, second.ID, decoded.Accounts[0].Items[0].ID)
}

// TestDeleteCXFItemFailures checks item-first deletion and memory update behavior.
func TestDeleteCXFItemFailures(t *testing.T) {
	for _, phase := range []string{"item", "vault"} {
		t.Run(phase, func(t *testing.T) {
			if phase == "vault" && (runtime.GOOS == "windows" || os.Geteuid() == 0) {
				t.Skip("vault commit permission failure requires a non-root Unix process")
			}

			storage, vault := newItemStoreVault(t)
			item, err := model.NewNote("Title", "Content")
			require.NoError(t, err)
			require.NoError(t, storage.StoreItem(vault, item))
			before, err := json.Marshal(&vault.Header, json.Deterministic(true))
			require.NoError(t, err)
			vaultFile := vaultPath(storage, vault.Accounts[0].ID)
			beforeFile, err := os.ReadFile(vaultFile)
			require.NoError(t, err)
			itemFile := itemPath(storage, vault.Accounts[0].ID, item.ID, testItemStateHash(t, item))
			failingPath := itemFile
			if phase == "vault" {
				vaultDirectory := filepath.Dir(vaultFile)
				require.NoError(t, os.Chmod(filepath.Join(vaultDirectory, itemsDirectoryName), 0o700))
				require.NoError(t, os.Chmod(filepath.Dir(itemFile), 0o700))
				require.NoError(t, os.Chmod(vaultDirectory, 0o500))
				t.Cleanup(func() { _ = os.Chmod(vaultDirectory, 0o700) })
			} else {
				require.NoError(t, os.Remove(failingPath))
				require.NoError(t, os.Mkdir(failingPath, 0700))
				require.NoError(t, os.WriteFile(filepath.Join(failingPath, "blocker"), nil, 0600))
			}

			err = storage.DeleteItem(vault, item.ID)
			if phase == "vault" {
				require.NoError(t, os.Chmod(filepath.Dir(vaultFile), 0o700))
			}
			if phase == "item" {
				require.NoError(t, err)
				require.Empty(t, vault.Accounts[0].Items)
				require.FileExists(t, filepath.Join(failingPath, "blocker"))
				return
			} else {
				require.ErrorContains(t, err, "after item was deleted")
				actual, err := os.ReadFile(vaultFile)
				require.NoError(t, err)
				require.Equal(t, beforeFile, actual)
				require.FileExists(t, itemFile)
			}
			after, marshalErr := json.Marshal(&vault.Header, json.Deterministic(true))
			require.NoError(t, marshalErr)
			require.Equal(t, before, after)
		})
	}
}

// TestDeleteCXFItemMissingSummary checks unknown items are rejected before file changes.
func TestDeleteCXFItemMissingSummary(t *testing.T) {
	storage, vault := newItemStoreVault(t)
	err := storage.DeleteItem(vault, "AAAAAAAAAAAAAAAAAAAAAA")
	require.ErrorContains(t, err, "is not in the vault")
	require.Empty(t, vault.Accounts[0].Items)
}

// TestPrepareItemVaultIsolated checks summary updates and serialization cannot mutate the source.
func TestPrepareItemVaultIsolated(t *testing.T) {
	storage, vault := newItemStoreVault(t)
	item, err := model.NewNote("Original", "Content")
	require.NoError(t, err)
	require.NoError(t, storage.StoreItem(vault, item))
	vault.Metadata.VaultName = "Updated name"
	item.Title = "Updated title"
	before, err := json.Marshal(&vault.Header, json.Deterministic(true))
	require.NoError(t, err)
	updated, _, err := prepareItemVault(vault, item)
	require.NoError(t, err)
	_, err = json.Marshal(updated, json.Deterministic(true))
	require.NoError(t, err)
	after, err := json.Marshal(&vault.Header, json.Deterministic(true))
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Equal(t, "Updated title", updated.Accounts[0].Items[0].Title)
	require.Equal(t, "Original", vault.Accounts[0].Items[0].Title)
	require.Same(t, vault.Key(), updated.Key())
}

// newItemStoreVault creates an encrypted vault without password generation overhead.
func newItemStoreVault(t *testing.T) (*FileStorage, *model.Vault) {
	t.Helper()
	storage := newTestFileStorage(t)
	vault := test.CreateVault(t, storage, "Personal")
	return storage, vault
}

// assertStoredCXFItem checks full credentials stay in the item and out of its summary.
func assertStoredCXFItem(t *testing.T, storage *FileStorage, vault *model.Vault, item *model.Item) {
	t.Helper()
	actual := readStoredCXFItem(t, storage, vault, item.ID)
	require.Equal(t, item.Item, actual.Item)
	require.Equal(t, item.Metadata, actual.Metadata)
	decoded := readStoredCXFVault(t, storage, vault)
	summary, err := item.Summary()
	require.NoError(t, err)
	storedSummary := decoded.Accounts[0].Items[0]
	require.Equal(t, *summary, cxfItemWithoutHash(t, storedSummary))
	require.Empty(t, storedSummary.Credentials)
	var storedHash string
	for _, extension := range storedSummary.Extensions {
		var metadata struct {
			Name      string `json:"name"`
			Algorithm string `json:"algorithm"`
			Hash      string `json:"hash"`
		}
		require.NoError(t, json.Unmarshal(extension, &metadata))
		if metadata.Name == "paw.pm/item-hash" {
			require.Equal(t, "sha256", metadata.Algorithm)
			storedHash = metadata.Hash
		}
	}
	wantHash, err := item.StateHash()
	require.NoError(t, err)
	require.Equal(t, wantHash, storedHash)
	require.Len(t, storedHash, 64)
	persistedItem := readStoredCXFItem(t, storage, vault, item.ID)
	persistedHash, err := persistedItem.StateHash()
	require.NoError(t, err)
	require.Equal(t, storedHash, persistedHash)
	fullItemData, err := json.Marshal(persistedItem, json.Deterministic(true))
	require.NoError(t, err)
	require.NotContains(t, string(fullItemData), "paw.pm/item-hash")
	data, err := json.Marshal(&decoded.Header, json.Deterministic(true))
	require.NoError(t, err)
	require.NotContains(t, string(data), "Synthetic note secret")
	require.NotContains(t, string(data), "Private extension value")
	require.NotContains(t, string(data), "Private credential value")
}

func cxfItemWithoutHash(t *testing.T, item cxf.Item) cxf.Item {
	t.Helper()
	filtered := item
	filtered.Extensions = make([]jsontext.Value, 0, len(item.Extensions))
	for _, extension := range item.Extensions {
		var header struct {
			Name string `json:"name"`
		}
		require.NoError(t, json.Unmarshal(extension, &header))
		if header.Name != "paw.pm/item-hash" {
			filtered.Extensions = append(filtered.Extensions, extension)
		}
	}
	return filtered
}

// readStoredCXFItem decrypts an item file using the same full-stream reader as storage.
func readStoredCXFItem(t *testing.T, storage *FileStorage, vault *model.Vault, id string) *model.Item {
	t.Helper()
	data, err := os.ReadFile(itemPath(storage, vault.Accounts[0].ID, id, testSummaryStateHash(t, vault, id)))
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(data, []byte("age-encryption.org/v1")))
	item, err := decryptItem(vault.Key(), bytes.NewReader(data), id)
	require.NoError(t, err)
	return item
}

// readStoredCXFVault decrypts the saved vault without reading its item files.
func readStoredCXFVault(t *testing.T, storage *FileStorage, vault *model.Vault) *model.Vault {
	t.Helper()
	data, err := os.ReadFile(vaultPath(storage, vault.Accounts[0].ID))
	require.NoError(t, err)
	require.True(t, bytes.HasPrefix(data, []byte("age-encryption.org/v1")))
	decoded, err := decryptVault(vault.Key(), bytes.NewReader(data))
	require.NoError(t, err)
	return decoded
}
