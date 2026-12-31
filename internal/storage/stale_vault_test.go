// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"testing"

	"github.com/stretchr/testify/require"

	"go.lucor.dev/paw/internal/test"
)

func TestCheckVaultCurrent(t *testing.T) {
	t.Run("unchanged", func(t *testing.T) {
		store := newTestFileStorage(t)
		vault := test.CreateVaultWithPassword(t, store, "Personal", "password")
		before := cloneVaultAccounts(vault.Accounts)

		require.NoError(t, store.checkVaultCurrent(vault))
		require.Equal(t, before, vault.Accounts)
	})

	t.Run("persisted state changed without timestamp change", func(t *testing.T) {
		store := newTestFileStorage(t)
		vault := test.CreateVaultWithPassword(t, store, "Personal", "password")
		timestamp := vault.Timestamp
		persisted := *vault
		persisted.Metadata.VaultName = "Renamed on disk"
		persisted.Accounts = cloneVaultAccounts(vault.Accounts)
		root, err := store.openVaultRoot(vault.Accounts[0].ID)
		require.NoError(t, err)
		require.NoError(t, store.storeEncryptedInRoot(root, vaultFileName, vault.Key(), &persisted))
		require.NoError(t, root.Close())

		require.Equal(t, timestamp, vault.Timestamp)
		require.Equal(t, "Personal", vault.Metadata.VaultName)
		require.ErrorIs(t, store.checkVaultCurrent(vault), ErrStaleVault)
	})
}
