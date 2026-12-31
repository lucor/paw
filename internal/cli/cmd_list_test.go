// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	test "go.lucor.dev/paw/internal/test"
)

func TestListEmptyAndFilteredResultsHaveNoOutput(t *testing.T) {
	store, err := storage.NewFileStorage(filepath.Join(t.TempDir(), "data"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVaultWithPassword(t, store, "Personal", "password")
	prompter := newPrompter(strings.NewReader(""), io.Discard)
	prompter.readPassword = func() ([]byte, error) { return []byte("password"), nil }
	base := &command{storage: store, prompter: prompter}

	out, stderr, err := executeSubcommand(t, []string{"ls", "Personal/*"}, newListCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, out)
	require.Empty(t, stderr)

	item, err := model.NewNote("memo", "note")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, item))
	out, stderr, err = executeSubcommand(t, []string{"ls", "Personal/note/missing"}, newListCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, out)
	require.Empty(t, stderr)

	out, stderr, err = executeSubcommand(t, []string{"ls", "Personal/*"}, newListCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, stderr)
	require.Equal(t, "Personal ("+shortVaultID(vault.Accounts[0].ID)+")\n└── note\n    └── memo\n", out)
}

func TestListMigratesLoginPeriodAtUnlock(t *testing.T) {
	store, vault, _, base := historyCLIFixture(t)
	login, err := model.NewLogin("Legacy", "user", "synthetic-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, login))
	id := vault.Accounts[0].ID
	path := filepath.Join(store.Root(), "storage", storage.FormatVaultID(id), "vault.age")
	test.WriteUnindexedLogins(t, path, vault, login.ID)

	out, stderr, err := executeSubcommand(t, []string{"ls", "Personal/login"}, newListCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, stderr)
	require.Contains(t, out, "Legacy")
	current, err := store.ReadVault(id, vault.Key())
	require.NoError(t, err)
	items, err := current.FilterItems("", model.LoginItemType)
	require.NoError(t, err)
	require.Len(t, items, 1)
	period, indexed, err := model.LoginTOTPPeriod(&items[0])
	require.NoError(t, err)
	require.True(t, indexed)
	require.Zero(t, period)
}

func TestListCreditCards(t *testing.T) {
	store, vault, _, base := historyCLIFixture(t)
	card := creditCardTestItem(t, "Travel Card")
	card.Tags = []string{"travel"}
	require.NoError(t, store.StoreItem(vault, card))
	for _, tc := range []struct {
		name string
		args []string
		want bool
	}{
		{name: "all", args: []string{"ls", "Personal/*"}, want: true},
		{name: "type", args: []string{"ls", "Personal/credit_card"}, want: true},
		{name: "name", args: []string{"ls", "Personal/credit_card/Travel"}, want: true},
		{name: "missing name", args: []string{"ls", "Personal/credit_card/Missing"}},
		{name: "tag", args: []string{"ls", "--tag", "travel", "Personal/credit_card"}, want: true},
		{name: "missing tag", args: []string{"ls", "--tag", "other", "Personal/credit_card"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, stderr, err := executeSubcommand(t, tc.args, newListCommand, base, "")
			require.NoError(t, err)
			require.Empty(t, stderr)
			if tc.want {
				require.Contains(t, out, "credit_card\n")
				require.Contains(t, out, "Travel Card\n")
			} else {
				require.Empty(t, out)
			}
		})
	}
}
