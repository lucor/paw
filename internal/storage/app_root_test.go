// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"path/filepath"
	"testing"

	fynetest "fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/paw"
)

func TestNewFileStorageUsesDesktopHomeOverride(t *testing.T) {
	root := t.TempDir()
	t.Setenv(paw.ENV_HOME, root)

	store, err := NewFileStorage("")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.Equal(t, filepath.Join(root, ".paw"), store.Root())
}

// TestAppStorageRootUsesFyneMobileURI verifies that mobile vaults use app storage.
func TestAppStorageRootUsesFyneMobileURI(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)

	for _, platform := range []string{"android", "ios"} {
		root, err := appStorageRoot(app, platform)
		require.NoError(t, err, platform)
		require.Equal(t, app.Storage().RootURI().Path(), root, platform)
	}
}

func TestAppStorageRootRejectsMissingMobileApp(t *testing.T) {
	_, err := appStorageRoot(nil, "android")
	require.EqualError(t, err, "mobile application storage is unavailable")
}
