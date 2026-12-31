// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"filippo.io/age"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/test"
)

func exportFixture(t *testing.T) (*model.Vault, *FileStorage, *model.Item) {
	t.Helper()
	store, vault := newItemStoreVault(t)
	item, err := model.NewLogin("Example", "me@example.com", "export-secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, item))
	return vault, store, item
}

func TestWritePawArchiveIncludesCurrentAndHistoryAttachments(t *testing.T) {
	vault, store, item := exportFixture(t)
	current, err := store.AddAttachment(vault, item.ID, "same.bin", bytes.NewReader([]byte{0, 255, 1}))
	require.NoError(t, err)
	archived, err := store.AddAttachment(vault, item.ID, "same.bin", bytes.NewReader([]byte("older")))
	require.NoError(t, err)
	require.NoError(t, store.RemoveAttachment(vault, item.ID, current.ID))

	var archive bytes.Buffer
	require.NoError(t, WritePawArchive(context.Background(), &archive, store, vault, "archive-password"))
	identity, err := age.NewScryptIdentity("archive-password")
	require.NoError(t, err)
	identity.SetMaxWorkFactor(18)
	decrypted, err := age.Decrypt(bytes.NewReader(archive.Bytes()), identity)
	require.NoError(t, err)
	tr := tar.NewReader(decrypted)
	header, err := tr.Next()
	require.NoError(t, err)
	require.Equal(t, "export.cxf", header.Name)
	_, err = io.Copy(io.Discard, tr)
	require.NoError(t, err)
	entries := map[string][]byte{}
	for {
		header, err = tr.Next()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		data, err := io.ReadAll(tr)
		require.NoError(t, err)
		entries[header.Name] = data
	}
	require.Equal(t, []byte("older"), entries["files/"+item.ID+"/"+archived.ID])
	require.Equal(t, []byte{0, 255, 1}, entries["files/"+item.ID+"/"+current.ID])
	backup, err := ReadPawArchive(context.Background(), bytes.NewReader(archive.Bytes()), "archive-password")
	require.NoError(t, err)
	require.Equal(t, vault.Metadata.VaultName, backup.Name)
	require.Len(t, backup.attachments, 2)
	destination := newTestFileStorage(t)
	restored, err := destination.Restore(context.Background(), backup, "Imported", "master-password")
	require.NoError(t, err)
	imported, err := destination.LoadItem(restored, item.ID)
	require.NoError(t, err)
	importedFiles, err := imported.Files()
	require.NoError(t, err)
	require.Equal(t, []cxf.File{archived}, importedFiles)
	savedDirectory := test.TempDir(t)
	savedPath := filepath.Join(savedDirectory, "restored.bin")
	require.NoError(t, destination.SaveAttachment(restored, item.ID, archived.ID, savedPath))
	savedContent, err := os.ReadFile(savedPath)
	require.NoError(t, err)
	require.Equal(t, []byte("older"), savedContent)
	require.NoError(t, backup.Close())
	_, err = ReadPawArchive(context.Background(), bytes.NewReader(archive.Bytes()), "wrong-password")
	require.Error(t, err)
}

func TestAPIKeyExportRestorePreservesStateAcrossFormats(t *testing.T) {
	ctx := context.Background()
	sourceStorage, sourceVault := newItemStoreVault(t)
	require.NoError(t, sourceStorage.SetVaultBrowserIntegration(sourceVault.Accounts[0].ID, true))
	credential := test.APIKeyCredentialFixture()
	item, err := model.NewAPIKey("Synthetic API key", credential)
	require.NoError(t, err)
	item.Tags = []string{"synthetic", "backup"}
	item.Extensions = append(item.Extensions, jsontext.Value(`{"name":"example.test/metadata","source":"fixture"}`))
	previous := credential
	previous.Key = &cxf.EditableField{
		FieldType: cxf.FieldTypeConcealedString,
		Value:     "previous secret",
		Label:     "API secret",
	}
	require.NoError(t, item.SetAPIKey(0, previous))
	history, err := item.History()
	require.NoError(t, err)
	require.NoError(t, history.AddSnapshot(item, 100))
	require.NoError(t, item.SetAPIKey(0, credential))
	require.NoError(t, item.SetHistory(history))
	require.NoError(t, sourceStorage.StoreItem(sourceVault, item))
	sourceVault, err = sourceStorage.LoadVault(sourceVault.Accounts[0].ID, sourceVault.Key())
	require.NoError(t, err)
	sourceItem, err := sourceStorage.LoadItem(sourceVault, item.ID)
	require.NoError(t, err)
	sourceHash := testItemStateHash(t, sourceItem)
	sourceCredential, _, err := sourceItem.APIKey()
	require.NoError(t, err)
	require.Equal(t, credential, sourceCredential)
	require.Equal(t, []string{"synthetic", "backup"}, sourceItem.Tags)
	require.Contains(t, sourceItem.Extensions, jsontext.Value(`{"name":"example.test/metadata","source":"fixture"}`))
	sourceHistory, err := sourceItem.History()
	require.NoError(t, err)
	require.Len(t, sourceHistory.Entries, 1)
	historicalItem := model.Item{Item: sourceHistory.Entries[0].Item}
	historicalCredential, _, err := historicalItem.APIKey()
	require.NoError(t, err)
	require.NotNil(t, historicalCredential.Key)
	require.Equal(t, "previous secret", historicalCredential.Key.Value)

	for _, format := range []struct {
		name  string
		write func(*bytes.Buffer) error
		read  func(*bytes.Buffer) (*PawBackup, error)
	}{
		{
			name: "plaintext CXF",
			write: func(dst *bytes.Buffer) error {
				return WriteCXF(ctx, dst, sourceStorage, sourceVault)
			},
			read: func(src *bytes.Buffer) (*PawBackup, error) {
				return ReadPawBackup(ctx, src, "")
			},
		},
		{
			name: "age-encrypted CXF",
			write: func(dst *bytes.Buffer) error {
				return WriteEncryptedCXF(ctx, dst, sourceStorage, sourceVault, "synthetic-export-password")
			},
			read: func(src *bytes.Buffer) (*PawBackup, error) {
				return ReadPawBackup(ctx, src, "synthetic-export-password")
			},
		},
		{
			name: "Paw archive",
			write: func(dst *bytes.Buffer) error {
				return WritePawArchive(ctx, dst, sourceStorage, sourceVault, "synthetic-archive-password")
			},
			read: func(src *bytes.Buffer) (*PawBackup, error) {
				return ReadPawArchive(ctx, src, "synthetic-archive-password")
			},
		},
	} {
		t.Run(format.name, func(t *testing.T) {
			var exported bytes.Buffer
			require.NoError(t, format.write(&exported))
			require.NotContains(t, exported.String(), "browser_integration_enabled")
			backup, err := format.read(&exported)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, backup.Close()) })
			require.NotContains(t, string(backup.data), "browser_integration_enabled")

			destination := newTestFileStorage(t)
			restoredVault, err := destination.Restore(ctx, backup, "Imported API keys", "synthetic-master-password")
			require.NoError(t, err)
			require.False(t, listedVaultInfo(t, destination, restoredVault.Accounts[0].ID).BrowserIntegrationEnabled)
			restoredVault, err = destination.LoadVault(restoredVault.Accounts[0].ID, restoredVault.Key())
			require.NoError(t, err)
			restoredItem, err := destination.LoadItem(restoredVault, item.ID)
			require.NoError(t, err)
			require.Equal(t, sourceHash, testItemStateHash(t, restoredItem))

			reloadedSourceVault, err := sourceStorage.LoadVault(sourceVault.Accounts[0].ID, sourceVault.Key())
			require.NoError(t, err)
			reloadedSourceItem, err := sourceStorage.LoadItem(reloadedSourceVault, item.ID)
			require.NoError(t, err)
			require.Equal(t, sourceHash, testItemStateHash(t, reloadedSourceItem), "export must not change the source item")
		})
	}
}

func TestReadPawArchiveRejectsDataAfterTAREndMarker(t *testing.T) {
	vault, store, _ := exportFixture(t)
	var archive bytes.Buffer
	require.NoError(t, WritePawArchive(context.Background(), &archive, store, vault, "archive-password"))
	identity, err := age.NewScryptIdentity("archive-password")
	require.NoError(t, err)
	identity.SetMaxWorkFactor(18)
	decrypted, err := age.Decrypt(bytes.NewReader(archive.Bytes()), identity)
	require.NoError(t, err)
	plain, err := io.ReadAll(decrypted)
	require.NoError(t, err)
	plain = append(plain, []byte("unexpected TAR data")...)

	recipient, err := test.NewPasswordRecipient("archive-password")
	require.NoError(t, err)
	var malformed bytes.Buffer
	encrypted, err := age.Encrypt(&malformed, recipient)
	require.NoError(t, err)
	_, err = encrypted.Write(plain)
	require.NoError(t, err)
	require.NoError(t, encrypted.Close())

	_, err = ReadPawArchive(context.Background(), bytes.NewReader(malformed.Bytes()), "archive-password")
	require.ErrorIs(t, err, ErrUnsupportedBackup)
}

func TestExportPawFilePublishesWithoutReplacingExistingDestination(t *testing.T) {
	vault, store, _ := exportFixture(t)
	directory := t.TempDir()
	path := filepath.Join(directory, "vault.paw")
	require.NoError(t, ExportPawFile(context.Background(), store, vault, path, "archive-password"))
	info, err := os.Stat(path)
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	}
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	require.ErrorContains(t, ExportPawFile(context.Background(), store, vault, path, "archive-password"), "already exists")
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestExportCXFAndAgeDoNotExposeCredentials(t *testing.T) {
	vault, store, item := exportFixture(t)
	vault.Accounts[0].Collections = []cxf.Collection{{ID: "Y29sbGVjdGlvbg", Title: "Personal", Items: []cxf.LinkedItem{}, Extensions: []jsontext.Value{jsontext.Value(`{"name":"example.com/export","custom":"preserved"}`)}}}
	before, err := json.Marshal(vault.Header, json.Deterministic(true))
	require.NoError(t, err)
	var plain, encrypted bytes.Buffer
	require.NoError(t, WriteCXF(context.Background(), &plain, store, vault))
	document, err := cxf.Decode(bytes.NewReader(plain.Bytes()))
	require.NoError(t, err)
	require.Equal(t, vault.Accounts[0].ID, document.Accounts[0].ID)
	require.Equal(t, vault.Accounts[0].Collections, document.Accounts[0].Collections)
	require.Len(t, document.Accounts[0].Extensions, len(vault.Accounts[0].Extensions))
	for i, extension := range vault.Accounts[0].Extensions {
		require.JSONEq(t, string(extension), string(document.Accounts[0].Extensions[i]))
	}
	require.Equal(t, item.ID, document.Accounts[0].Items[0].ID)
	encodedItem, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	actualItem, err := json.Marshal(document.Accounts[0].Items[0], json.Deterministic(true))
	require.NoError(t, err)
	require.JSONEq(t, string(encodedItem), string(actualItem))
	require.NotContains(t, string(actualItem), "paw.pm/item-hash")
	require.NoError(t, WriteEncryptedCXF(context.Background(), &encrypted, store, vault, "dedicated-export-password"))
	require.True(t, bytes.HasPrefix(encrypted.Bytes(), []byte("age-encryption.org/v1\n")))
	require.NotContains(t, encrypted.String(), "export-secret")
	require.NotContains(t, encrypted.String(), "me@example.com")
	after, err := json.Marshal(vault.Header, json.Deterministic(true))
	require.NoError(t, err)
	require.Equal(t, before, after)
	vault.Accounts[0].Items = []cxf.Item{}
	plain.Reset()
	require.NoError(t, WriteCXF(context.Background(), &plain, store, vault))
	empty, err := cxf.Decode(&plain)
	require.NoError(t, err)
	require.Empty(t, empty.Accounts[0].Items)
}

func TestExportRejectsCurrentAndHistoricalAttachmentsBeforeWriting(t *testing.T) {
	for _, historical := range []bool{false, true} {
		t.Run(map[bool]string{false: "current reference", true: "history reference"}[historical], func(t *testing.T) {
			vault, store, item := exportFixture(t)
			_, err := store.AddAttachment(vault, item.ID, "file.bin", bytes.NewReader([]byte("payload")))
			require.NoError(t, err)
			if historical {
				files, err := store.ListAttachments(vault, item.ID)
				require.NoError(t, err)
				require.Len(t, files, 1)
				require.NoError(t, store.RemoveAttachment(vault, item.ID, files[0].ID))
			}
			var plaintext, encrypted bytes.Buffer
			require.ErrorContains(t, WriteCXF(context.Background(), &plaintext, store, vault), "cannot include attachment files")
			require.Empty(t, plaintext.Bytes())
			require.ErrorContains(t, WriteEncryptedCXF(context.Background(), &encrypted, store, vault, "password"), "cannot include attachment files")
			require.Empty(t, encrypted.Bytes())
		})
	}
}

func TestExportFailuresLeaveNoFiles(t *testing.T) {
	vault, store, _ := exportFixture(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "credentials.cxf")
	ctx := context.Background()
	reader, writer := io.Pipe()
	require.NoError(t, reader.Close())
	require.Error(t, WriteCXF(ctx, writer, store, vault))
	require.NoError(t, writer.Close())
	reader, writer = io.Pipe()
	require.NoError(t, reader.Close())
	require.Error(t, WriteEncryptedCXF(ctx, writer, store, vault, "secret"))
	require.NoError(t, writer.Close())
	require.Error(t, ExportFile(ctx, store, vault, path, "", false))
	require.Error(t, ExportFile(ctx, store, vault, filepath.Join(dir, "missing", "file"), "", true))
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, ExportFile(canceled, store, vault, path, "", true), context.Canceled)
	itemName := itemRelativePath(vault.Accounts[0].Items[0].ID, testSummaryStateHash(t, vault, vault.Accounts[0].Items[0].ID))
	vaultRoot, err := store.openVaultRoot(vault.Accounts[0].ID)
	require.NoError(t, err)
	require.NoError(t, vaultRoot.Remove(itemName))
	require.NoError(t, vaultRoot.Close())
	require.Error(t, ExportFile(ctx, store, vault, path, "", true))
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, files)
	vault, store, _ = exportFixture(t)
	require.NoError(t, ExportFile(ctx, store, vault, path, "", true))
	info, err := os.Stat(path)
	require.NoError(t, err)
	if runtime.GOOS != "windows" {
		require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Error(t, ExportFile(ctx, store, vault, path, "", true))
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, data, after)
}

func TestExportCancellationBeforeCreationLeavesNoTemporaryFiles(t *testing.T) {
	for _, plaintext := range []bool{true, false} {
		vault, store, _ := exportFixture(t)
		dir := t.TempDir()
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		cancel()
		err := ExportFile(ctx, store, vault, filepath.Join(dir, "export"), "dedicated-password", plaintext)
		require.ErrorIs(t, err, context.Canceled)
		files, err := os.ReadDir(dir)
		require.NoError(t, err)
		require.Empty(t, files)
	}
}

func TestWriteExportCancellationDuringWriting(t *testing.T) {
	for _, plaintext := range []bool{true, false} {
		t.Run(map[bool]string{true: "plaintext", false: "encrypted"}[plaintext], func(t *testing.T) {
			vault, store, _ := exportFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			reader, writer := io.Pipe()
			defer reader.Close()
			defer writer.Close()
			done := make(chan error, 1)
			go func() {
				defer writer.Close()
				done <- WriteExport(ctx, writer, store, vault, "dedicated-password", plaintext)
			}()
			// Reading one byte leaves the first write blocked until after cancellation.
			var first [1]byte
			_, err := io.ReadFull(reader, first[:])
			require.NoError(t, err)
			cancel()
			_, err = io.Copy(io.Discard, reader)
			require.NoError(t, err)
			require.ErrorIs(t, <-done, context.Canceled)
		})
	}
}
