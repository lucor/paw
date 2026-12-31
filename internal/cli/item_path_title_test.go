// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
)

func TestItemPathPreservesTitle(t *testing.T) {
	for _, title := range []string{"ordinary", "/leading", "trailing/", "a//b", "a/../b", "./"} {
		path := "vault/login/" + title
		parsed, err := parseItemPath(path, itemPathOptions{fullPath: true})
		if err != nil {
			t.Fatalf("parse %q: %v", path, err)
		}
		if parsed.itemName != title || parsed.String() != path {
			t.Errorf("path %q became %q with title %q", path, parsed.String(), parsed.itemName)
		}
	}
}

func TestItemPathPartialAndWildcard(t *testing.T) {
	for _, tc := range []struct {
		path string
		name string
	}{
		{path: "vault"},
		{path: "vault/note"},
		{path: "vault/*/a/b", name: "a/b"},
	} {
		parsed, err := parseItemPath(tc.path, itemPathOptions{wildcard: true})
		require.NoError(t, err)
		require.Equal(t, tc.name, parsed.itemName)
	}
	_, err := parseItemPath("vault/*/title", itemPathOptions{fullPath: true})
	require.Error(t, err)
	_, err = parseItemPath("vault/note/", itemPathOptions{fullPath: true})
	require.Error(t, err)
}

func TestSlashTitleThroughCommands(t *testing.T) {
	base, vault := addTestCommand(t)
	title := " /first//../item/ "
	path := "Personal/note/" + title
	_, _, err := executeSubcommand(t, []string{"add", "note", "--session", "active", "--input", "-", "Personal", title}, newAddCommand, base, "contents")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem(title, model.NoteItemType)
	require.NoError(t, err)
	require.Equal(t, title, summary.Title)

	shown, _, err := executeSubcommand(t, []string{"show", "--session", "active", path}, newShowCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, shown, "contents")
	listed, _, err := executeSubcommand(t, []string{"ls", "--session", "active", "Personal/*/first//../item"}, newListCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, listed, title)
	_, _, err = executeSubcommand(t, []string{"attachment", "list", "--session", "active", path}, newAttachmentCommand, base, "")
	require.NoError(t, err)

	renamed := "/renamed//./item/"
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--name", renamed, path}, newEditCommand, base, "")
	require.NoError(t, err)
	path = "Personal/note/" + renamed
	shown, _, err = executeSubcommand(t, []string{"show", "--session", "active", path}, newShowCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, shown, "contents")
	_, _, err = executeSubcommand(t, []string{"history", "--session", "active", "list", path}, newHistoryCommand, base, "")
	require.NoError(t, err)
	_, _, err = executeSubcommand(t, []string{"rm", "--session", "active", "--yes", path}, newRemoveCommand, base, "")
	require.NoError(t, err)
	loaded, err = base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	_, err = loaded.FindItem(renamed, model.NoteItemType)
	require.Error(t, err)
}
