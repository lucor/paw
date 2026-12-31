// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
)

func TestStoreItemRejectsStaleEditWithoutLosingCommittedItems(t *testing.T) {
	store, vault := newItemStoreVault(t)
	first, err := model.NewNote("First", "First content")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, first))

	other, err := NewFileStorage(store.Root())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, other.Close()) })
	stale, err := other.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)

	committed, err := model.NewNote("Committed", "Committed before stale write")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, committed))

	staleEdit, err := other.LoadItem(stale, first.ID)
	require.NoError(t, err)
	staleEdit.Title = "Stale edit"
	note, noteIndex, err := staleEdit.Note()
	require.NoError(t, err)
	note.Content.Value = "Stale edit content"
	require.NoError(t, staleEdit.SetNote(noteIndex, note))
	require.ErrorIs(t, other.StoreItem(stale, staleEdit), ErrStaleVault)
	require.NoFileExists(t, itemPath(store, vault.Accounts[0].ID, staleEdit.ID, testItemStateHash(t, staleEdit)))

	current, err := other.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	require.Len(t, current.Accounts[0].Items, 2)
	for _, item := range []*model.Item{first, committed} {
		loaded, err := other.LoadItem(current, item.ID)
		require.NoError(t, err)
		require.Equal(t, item.Item, loaded.Item)
		require.Equal(t, item.Metadata, loaded.Metadata)
	}

	refreshed, err := other.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	refreshedEdit, err := other.LoadItem(refreshed, first.ID)
	require.NoError(t, err)
	refreshedEdit.Title = "Fresh edit"
	note, noteIndex, err = refreshedEdit.Note()
	require.NoError(t, err)
	note.Content.Value = "Fresh edit content"
	require.NoError(t, refreshedEdit.SetNote(noteIndex, note))
	require.NoError(t, other.StoreItem(refreshed, refreshedEdit))

	current, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	require.Len(t, current.Accounts[0].Items, 2)
	for _, item := range []*model.Item{refreshedEdit, committed} {
		loaded, err := store.LoadItem(current, item.ID)
		require.NoError(t, err)
		require.Equal(t, item.Item, loaded.Item)
		require.Equal(t, item.Metadata, loaded.Metadata)
	}
}

func TestDeleteItemRejectsStaleVault(t *testing.T) {
	store, vault := newItemStoreVault(t)
	kept, err := model.NewNote("Keep", "Keep this committed item")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, kept))

	other, err := NewFileStorage(store.Root())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, other.Close()) })
	stale, err := other.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)

	newer, err := model.NewNote("Newer", "Newer persisted state")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, newer))

	require.ErrorIs(t, other.DeleteItem(stale, kept.ID), ErrStaleVault)
	require.FileExists(t, itemPath(store, vault.Accounts[0].ID, kept.ID, testItemStateHash(t, kept)))
	current, err := other.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	require.Len(t, current.Accounts[0].Items, 2)
	for _, item := range []*model.Item{kept, newer} {
		loaded, err := other.LoadItem(current, item.ID)
		require.NoError(t, err)
		require.Equal(t, item.Title, loaded.Title)
	}
}

func TestItemWritesRejectStorageLockContention(t *testing.T) {
	store, vault := newItemStoreVault(t)
	proposed, err := model.NewNote("Blocked", "Must not be written")
	require.NoError(t, err)

	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	require.ErrorIs(t, store.StoreItem(vault, proposed), ErrStorageBusy)
	require.NoError(t, lock.Close())

	kept, err := model.NewNote("Kept", "Must remain")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, kept))
	lock, err = store.acquireStorageLock()
	require.NoError(t, err)
	require.ErrorIs(t, store.DeleteItem(vault, kept.ID), ErrStorageBusy)
	require.NoError(t, lock.Close())

	current, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	require.Len(t, current.Accounts[0].Items, 1)
	require.Equal(t, kept.ID, current.Accounts[0].Items[0].ID)
}
