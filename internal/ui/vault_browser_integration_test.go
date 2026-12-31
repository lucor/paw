// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
)

func TestVaultSettingsBrowserIntegration(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal", model.DefaultVaultAppearance())
	id := vault.Accounts[0].ID
	a := &app{
		win:     window,
		storage: store,
		vault:   vault,
		vaultID: id,
	}
	openSettings := func() *widget.Check {
		var check *widget.Check
		var title, description bool
		fyne.DoAndWait(func() {
			for _, action := range a.makeVaultActions() {
				if action.Label == "Vault settings" {
					action.Action()
					break
				}
			}
			for _, object := range fynetest.LaidOutObjects(window.Content()) {
				switch object := object.(type) {
				case *widget.Check:
					check = object
				case *widget.Label:
					title = title || object.Text == "Browser integration"
					description = description || object.Text == "Allow browser access to logins in this vault."
				}
			}
		})
		require.NotNil(t, check)
		require.True(t, title)
		require.True(t, description)
		return check
	}
	assertChecked := func(check *widget.Check, expected bool) {
		var checked bool
		fyne.DoAndWait(func() { checked = check.Checked })
		require.Equal(t, expected, checked)
	}
	assertPersisted := func(expected bool) {
		infos, err := store.Vaults()
		require.NoError(t, err)
		require.Len(t, infos, 1)
		require.Equal(t, expected, infos[0].BrowserIntegrationEnabled)
	}

	original := openSettings()
	assertChecked(original, false)
	fyne.DoAndWait(func() { fynetest.Tap(original) })
	assertChecked(original, true)
	assertPersisted(true)

	current := openSettings()
	assertChecked(current, true)
	fyne.DoAndWait(func() { original.SetChecked(false) })
	assertChecked(original, true)
	assertPersisted(true)

	fyne.DoAndWait(func() { fynetest.Tap(current) })
	assertChecked(current, false)
	assertPersisted(false)

	paths, err := filepath.Glob(filepath.Join(store.Root(), "storage", "*", "metadata.json"))
	require.NoError(t, err)
	require.Len(t, paths, 1)
	require.NoError(t, os.Remove(paths[0]))
	var errorShown bool
	fyne.DoAndWait(func() {
		fynetest.Tap(current)
		errorShown = window.Canvas().Overlays().Top() != nil
	})
	require.True(t, errorShown)
	assertChecked(current, false)
	require.NoFileExists(t, paths[0])

	unavailable := openSettings()
	var disabled bool
	fyne.DoAndWait(func() { disabled = unavailable.Disabled() })
	require.True(t, disabled)
}
