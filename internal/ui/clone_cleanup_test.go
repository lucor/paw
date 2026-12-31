// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	test "go.lucor.dev/paw/internal/test"
)

func TestFailedCloneDeletesVaultAndRestoresView(t *testing.T) {
	test.NewTempApp(t)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { _ = store.Close() })
	vault, marker, err := store.CreateCloneVault("Clone", "password")
	require.NoError(t, err)
	id := vault.Accounts[0].ID
	require.NoError(t, store.UpdateSettings(func(settings *model.Settings) error {
		settings.Theme = model.ThemeDark
		settings.LastVaultID = id
		return nil
	}))
	window := test.NewTempWindow(t, nil)
	previous := widget.NewLabel("Previous")
	a := &app{
		storage:       store,
		win:           window,
		main:          container.NewVScroll(widget.NewLabel("Clone")),
		vault:         vault,
		vaultID:       id,
		settings:      &model.Settings{LastVaultID: id},
		unlockedVault: map[string]*model.Vault{id: vault},
	}
	run := &syncConnectRun{
		cloneCreatedVault:   vault,
		cloneMarker:         marker,
		previousVaultID:     "previous-vault",
		previousMainContent: previous,
	}
	require.NoError(t, a.cleanupFailedClone(run, nil))
	vaults, err := store.Vaults()
	require.NoError(t, err)
	require.Empty(t, vaults)
	var current fyne.CanvasObject
	fyne.DoAndWait(func() { current = a.main.Content })
	require.Same(t, previous, current)
	require.Nil(t, a.vault)
	require.Empty(t, a.unlockedVault)
	require.Equal(t, "previous-vault", a.settings.LastVaultID)
	settings, err := store.ReadSettings()
	require.NoError(t, err)
	require.Equal(t, "previous-vault", settings.LastVaultID)
	require.Equal(t, model.ThemeDark, settings.Theme)
}
