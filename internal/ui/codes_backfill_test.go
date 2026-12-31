// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
)

func TestCodesUsesOnlyPeriodsSavedAtUnlock(t *testing.T) {
	test.NewSerializedTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	login := codeLoginFixture(t, "Mail", true)
	plain := codeLoginFixture(t, "Plain", false)
	for _, item := range []*model.Item{login, plain} {
		require.NoError(t, store.StoreItem(vault, item))
	}
	writeUnindexedCodesFixture(t, store, vault, login.ID, plain.ID)
	reader := &observedLoginCodesStore{
		FileStorage: store,
		requests:    make(chan string, 8),
	}
	a := &app{vault: vault}
	t.Cleanup(func() { fyne.DoAndWait(a.closeCodesView) })
	// A read-only unlock can leave periods unresolved. Visiting Codes
	// must not retry the migration or retain credentials for those rows.
	for _, writable := range []bool{false, true} {
		if writable {
			loaded, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			fyne.DoAndWait(func() { a.vault = loaded })
		}
		for range 2 {
			fyne.DoAndWait(func() {
				window.SetContent(a.openCodes(reader))
				window.Resize(fyne.NewSize(440, 650))
				a.codesView.View.Refresh()
			})
			view := waitForCodes(t, a)
			texts := codesRenderedTexts(t, window)
			require.NotContains(t, texts, plain.Title)
			if writable {
				require.Equal(t, []string{login.ID}, reader.reads())
				require.Contains(t, texts, "1 code")
				require.Contains(t, texts, login.Title)
			} else {
				require.Empty(t, reader.reads())
				require.Contains(t, texts, "0 codes")
				require.Contains(t, texts, "No verification codes")
				require.NotContains(t, texts, login.Title)
				require.NotContains(t, texts, "Unavailable")
			}
			fyne.DoAndWait(a.hideCodesView)
			require.Same(t, view, a.preparedCodes)
			saved, err := store.ReadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			for _, summary := range saved.Accounts[0].Items {
				_, indexed, err := model.LoginTOTPPeriod(&summary)
				require.NoError(t, err)
				require.Equal(t, writable, indexed)
			}
		}
		fyne.DoAndWait(a.closeCodesView)
	}
}
