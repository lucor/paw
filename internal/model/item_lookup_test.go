// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/paw"
)

func TestValidateItemTitleAvailable(t *testing.T) {
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	vault, err := NewVault(key, "Personal")
	require.NoError(t, err)
	first, err := NewNote("Duplicate", "one")
	require.NoError(t, err)
	second, err := NewNote("Duplicate", "two")
	require.NoError(t, err)
	password, err := NewPassword("Password", "secret", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	other, err := NewNote("Other", "lowercase")
	require.NoError(t, err)
	for _, item := range []*Item{first, second, password, other} {
		summary, err := item.Summary()
		require.NoError(t, err)
		vault.Accounts[0].Items = append(vault.Accounts[0].Items, *summary)
	}

	require.NoError(t, vault.ValidateItemTitleAvailable("Available", NoteItemType, ""))
	require.ErrorContains(t, vault.ValidateItemTitleAvailable("Duplicate", NoteItemType, ""), "item with same name already exists")
	require.NoError(t, vault.ValidateItemTitleAvailable("Duplicate", PasswordItemType, ""))
	require.NoError(t, vault.ValidateItemTitleAvailable("duplicate", NoteItemType, ""))
	require.ErrorContains(t, vault.ValidateItemTitleAvailable("Duplicate", NoteItemType, first.ID), "item with same name already exists")
	vault.Accounts[0].Items = append(vault.Accounts[0].Items[:1], vault.Accounts[0].Items[2:]...)
	require.NoError(t, vault.ValidateItemTitleAvailable("Duplicate", NoteItemType, first.ID))
	require.ErrorContains(t, vault.ValidateItemTitleAvailable("Duplicate", NoteItemType, "unknown"), "item with same name already exists")
	var invalidVault *Vault
	require.ErrorContains(t, invalidVault.ValidateItemTitleAvailable("Available", NoteItemType, ""), "vault is nil")
}
