// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package storage

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"go.lucor.dev/paw/internal/test"
)

func TestChangeMasterPasswordValidatesBeforeStorage(t *testing.T) {
	store, vault := newItemStoreVault(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	for _, testCase := range []struct {
		name, id, current, next string
		ctx                     context.Context
		want                    string
	}{
		{name: "invalid vault ID", id: "../outside", current: "old", next: "new", want: "invalid vault ID"},
		{name: "missing current password", id: vault.Accounts[0].ID, next: "new", want: "master passwords are required"},
		{name: "missing new password", id: vault.Accounts[0].ID, current: "old", want: "master passwords are required"},
		{name: "canceled", id: vault.Accounts[0].ID, current: "old", next: "new", ctx: ctx, want: context.Canceled.Error()},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := testCase.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			err := store.ChangeMasterPassword(ctx, testCase.id, testCase.current, testCase.next)
			require.ErrorContains(t, err, testCase.want)
		})
	}
}

func TestChangeMasterPasswordRejectsStorageLockContention(t *testing.T) {
	store := newTestFileStorage(t)
	vault := test.CreateVaultWithPassword(t, store, "Personal", "current-password")
	protectedKey := keyPath(store, vault.Accounts[0].ID)
	before, err := os.ReadFile(protectedKey)
	require.NoError(t, err)
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	defer lock.Close()
	err = store.ChangeMasterPassword(context.Background(), vault.Accounts[0].ID, "current-password", "next-password")
	require.ErrorIs(t, err, ErrStorageBusy)
	after, err := os.ReadFile(protectedKey)
	require.NoError(t, err)
	require.Equal(t, before, after)
}
