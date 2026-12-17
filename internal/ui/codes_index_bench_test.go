// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"fmt"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
)

type timedCodesStore struct {
	*storage.FileStorage
	candidates int
	read       time.Duration
	save       time.Duration
	saved      chan error
}

func (s *timedCodesStore) LoadLoginCodes(ctx context.Context, vault *model.Vault) (storage.LoginCodes, error) {
	start := time.Now()
	result, err := s.FileStorage.LoadLoginCodes(ctx, vault)
	if _, discovered := result.DiscoveredTOTPPeriod(vault.Accounts[0].Items[0].ID); discovered {
		s.read += time.Since(start)
		s.candidates += len(vault.Accounts[0].Items)
	}
	return result, err
}

func (s *timedCodesStore) SaveLoginTOTPPeriods(vault *model.Vault, result storage.LoginCodes) error {
	start := time.Now()
	err := s.FileStorage.SaveLoginTOTPPeriods(vault, result)
	s.save += time.Since(start)
	s.saved <- err
	return err
}

// BenchmarkCodesFirstOpen measures the first visit after vault preparation
// through loading the visible codes. Use -benchtime=1x for a cold visit.
func BenchmarkCodesFirstOpen(b *testing.B) {
	for _, size := range []int{100, 1000} {
		for _, indexed := range []bool{true, false} {
			b.Run(fmt.Sprintf("logins=%d/indexed=%t", size, indexed), func(b *testing.B) {
				benchmarkCodesFirstOpen(b, size, indexed)
			})
		}
	}
}

func benchmarkCodesFirstOpen(b *testing.B, size int, indexed bool) {
	b.StopTimer()
	test.NewSerializedTempApp(b)
	window := fynetest.NewTempWindow(b, nil)
	store, err := storage.NewFileStorage(test.TempDir(b))
	require.NoError(b, err)
	b.Cleanup(func() { require.NoError(b, store.Close()) })
	vault := test.CreateVault(b, store, "Personal")
	ids := make([]string, size)
	for index := range ids {
		login := codeLoginFixture(b, fmt.Sprintf("Login %04d", index), index%10 != 9)
		require.NoError(b, store.StoreItem(vault, login))
		ids[index] = login.ID
	}
	a := &app{vault: vault}
	b.Cleanup(func() { fyne.DoAndWait(a.closeCodesView) })
	fyne.DoAndWait(func() {
		installPawTheme(model.ThemeLight)
		window.Resize(fyne.NewSize(440, 650))
		window.Show()
	})
	b.ReportAllocs()
	var read, save, grouped time.Duration
	var retained int64
	for range b.N {
		reader := &timedCodesStore{
			FileStorage: store,
			saved:       make(chan error, 1),
		}
		if !indexed {
			writeUnindexedCodesFixture(b, store, vault, ids...)
		}
		fyne.DoAndWait(a.prepareCodesView)
		before := liveVaultHeap()
		b.StartTimer()
		start := time.Now()
		fyne.DoAndWait(func() { window.SetContent(a.openCodes(reader)) })
		if !indexed {
			select {
			case err := <-reader.saved:
				require.NoError(b, err)
			case <-time.After(time.Minute):
				b.Fatal("backfill timed out")
			}
		}
		// The UI callback that saves the vault also binds the grouped list.
		var count string
		fyne.DoAndWait(func() {
			grouped += time.Since(start)
			count = a.codesView.count.Text
		})
		require.Equal(b, codeCountLabel(size*9/10), count)
		waitForCodes(b, a)
		b.StopTimer()
		retained += int64(liveVaultHeap()) - int64(before)
		read += reader.read
		save += reader.save
		want := 0
		if !indexed {
			want = size
		}
		require.Equal(b, want, reader.candidates)
		fyne.DoAndWait(func() {
			a.hideCodesView()
			window.SetContent(a.openCodes(reader))
			a.codesView.View.Refresh()
		})
		waitForCodes(b, a)
		require.Equal(b, want, reader.candidates)
		fyne.DoAndWait(a.closeCodesView)
	}
	b.ReportMetric(float64(read.Microseconds())/float64(b.N)/1000, "read-ms/op")
	b.ReportMetric(float64(save.Microseconds())/float64(b.N)/1000, "save-ui-ms/op")
	b.ReportMetric(float64(grouped.Microseconds())/float64(b.N)/1000, "grouped-ms/op")
	b.ReportMetric(float64(retained)/float64(b.N)/1024, "retained-KiB/op")
}
