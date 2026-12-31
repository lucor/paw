// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	test "go.lucor.dev/paw/internal/test"
)

func TestGalleryVaultRestores(t *testing.T) {
	root := test.TempDir(t)
	path := filepath.Join(root, "gallery.paw")
	images := filepath.Join(root, "gallery")
	require.NoError(t, run(images, path))
	require.FileExists(t, filepath.Join(images, "restore-review-collision-light.png"))
	file, err := os.Open(path)
	require.NoError(t, err)
	defer file.Close()
	backup, err := storage.ReadPawArchive(t.Context(), file, "paw-gallery")
	require.NoError(t, err)
	defer backup.Close()
	require.Equal(t, "Paw Gallery", backup.Name)

	store, err := storage.NewFileStorage(filepath.Join(root, "restore"))
	require.NoError(t, err)
	defer store.Close()
	vault, err := store.Restore(t.Context(), backup, backup.Name, "new-demo-password")
	require.NoError(t, err)
	require.Len(t, vault.Accounts[0].Items, 12)
	var github, codes []string
	for _, summary := range vault.Accounts[0].Items {
		item, err := store.LoadItem(vault, summary.ID)
		require.NoError(t, err)
		require.False(t, item.Metadata.AddToAgent)
		if item.Metadata.Type != model.LoginItemType {
			continue
		}
		if item.Scope != nil && model.LoginWebsitesMatchOrigin(item.Scope.URLs, "https://github.com") {
			github = append(github, item.Title)
		}
		period, indexed, err := model.LoginTOTPPeriod(&summary)
		require.NoError(t, err)
		require.True(t, indexed)
		if period > 0 {
			codes = append(codes, item.Title)
		}
	}
	require.ElementsMatch(t, []string{"GitHub", "GitHub · Work"}, github)
	require.ElementsMatch(t, []string{"GitHub", "GitLab", "Google"}, codes)
	note, err := vault.FindItem("Recovery codes", model.NoteItemType)
	require.NoError(t, err)
	files, err := store.ListAttachments(vault, note.ID)
	require.NoError(t, err)
	require.Len(t, files, 1)
	ok, err := store.VerifyAttachment(vault, note.ID, files[0])
	require.NoError(t, err)
	require.True(t, ok)
}
