// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"errors"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
)

type backfillStore struct {
	*storage.FileStorage
	fail        bool
	saves       int
	discoveries []string
	loaded      chan struct{}
	resume      chan struct{}
}

func (s *backfillStore) LoadLoginCodes(ctx context.Context, vault *model.Vault) (storage.LoginCodes, error) {
	result, err := s.FileStorage.LoadLoginCodes(ctx, vault)
	if s.loaded != nil && len(s.discoveries) == 0 {
		close(s.loaded)
		select {
		case <-s.resume:
		case <-ctx.Done():
			return storage.LoginCodes{}, ctx.Err()
		}
	}
	for _, item := range vault.Accounts[0].Items {
		if _, found := result.DiscoveredTOTPPeriod(item.ID); found {
			s.discoveries = append(s.discoveries, item.ID)
		}
	}
	return result, err
}

func TestCodesBackfillSkipsChangedVersion(t *testing.T) {
	test.NewSerializedTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	login := codeLoginFixture(t, "Original", true)
	require.NoError(t, store.StoreItem(vault, login))
	writeUnindexedCodesFixture(t, store, vault, login.ID)
	reader := &backfillStore{
		FileStorage: store,
		loaded:      make(chan struct{}),
		resume:      make(chan struct{}),
	}
	a := &app{vault: vault}
	t.Cleanup(func() { fyne.DoAndWait(a.closeCodesView) })
	fyne.DoAndWait(func() {
		window.SetContent(a.openCodes(reader))
		window.Resize(fyne.NewSize(440, 650))
	})
	select {
	case <-reader.loaded:
	case <-time.After(5 * time.Second):
		t.Fatal("indexing did not start")
	}
	login.Title = "Changed"
	require.NoError(t, store.StoreItem(vault, login))
	writeUnindexedCodesFixture(t, store, vault, login.ID)
	close(reader.resume)
	waitForCodes(t, a)
	texts := codesRenderedTexts(t, window)
	require.Contains(t, texts, "Changed")
	require.Contains(t, texts, "Unavailable")
	require.Contains(t, texts, "0 codes")
	require.NotContains(t, texts, "Original")
}

func (s *backfillStore) SaveLoginTOTPPeriods(vault *model.Vault, result storage.LoginCodes) error {
	s.saves++
	if s.fail {
		return errors.New("backfill write failed")
	}
	return s.FileStorage.SaveLoginTOTPPeriods(vault, result)
}

func TestCodesBackfillVisits(t *testing.T) {
	for _, scenario := range []string{"success", "failed write", "failed write without codes"} {
		t.Run(scenario, func(t *testing.T) {
			test.NewSerializedTempApp(t)
			window := fynetest.NewTempWindow(t, nil)
			store, err := storage.NewFileStorage(test.TempDir(t))
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			vault := test.CreateVault(t, store, "Personal")
			plain := codeLoginFixture(t, "Plain", false)
			require.NoError(t, store.StoreItem(vault, plain))
			ids := []string{plain.ID}
			if scenario != "failed write without codes" {
				login := codeLoginFixture(t, "Mail", true)
				require.NoError(t, store.StoreItem(vault, login))
				ids = append(ids, login.ID)
			}
			writeUnindexedCodesFixture(t, store, vault, ids...)
			reader := &backfillStore{
				FileStorage: store,
				fail:        scenario != "success",
			}
			a := &app{vault: vault}
			t.Cleanup(func() { fyne.DoAndWait(a.closeCodesView) })
			persisted := false
			expectedSaves := 0
			var preparedVisible bool
			fyne.DoAndWait(func() {
				a.prepareCodesView()
				preparedVisible = a.preparedCodes.activity.Visible()
			})
			require.False(t, preparedVisible)
			for range 3 {
				var visibleAtOpen, visibleAfterLoad bool
				fyne.DoAndWait(func() {
					window.SetContent(a.openCodes(reader))
					visibleAtOpen = a.codesView.activity.Visible()
					window.Resize(fyne.NewSize(440, 650))
					a.codesView.View.Refresh()
				})
				view := waitForCodes(t, a)
				fyne.DoAndWait(func() { visibleAfterLoad = view.activity.Visible() })
				require.Equal(t, !persisted, visibleAtOpen)
				require.False(t, visibleAfterLoad)
				texts := codesRenderedTexts(t, window)
				require.Contains(t, texts, codeCountLabel(len(ids)-1))
				require.NotContains(t, texts, "Plain")
				if len(ids) == 2 {
					require.Contains(t, texts, "Mail")
				}
				fyne.DoAndWait(a.hideCodesView)
				require.Same(t, view, a.preparedCodes)
				reopened, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
				require.NoError(t, err)
				for _, summary := range reopened.Accounts[0].Items {
					period, indexed, err := model.LoginTOTPPeriod(&summary)
					require.NoError(t, err)
					require.Equal(t, !reader.fail, indexed)
					if indexed && summary.ID != plain.ID {
						require.EqualValues(t, 30, period)
					} else {
						require.Zero(t, period)
					}
				}
				if persisted {
					require.Empty(t, reader.discoveries)
				} else {
					expectedSaves++
					if !reader.fail {
						require.ElementsMatch(t, ids, reader.discoveries, "lazy reads must use the persisted summaries")
						persisted = true
					}
				}
				require.Equal(t, expectedSaves, reader.saves)
				reader.fail = false
				reader.discoveries = nil
			}
		})
	}
}
