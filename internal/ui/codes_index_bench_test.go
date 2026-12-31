// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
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

// BenchmarkCodesFirstOpen measures vault loading and the first visible codes.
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
	var unlock, grouped time.Duration
	var retained int64
	for range b.N {
		if !indexed {
			writeUnindexedCodesFixture(b, store, vault, ids...)
		}
		before := liveVaultHeap()
		b.StartTimer()
		start := time.Now()
		vault, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
		require.NoError(b, err)
		unlock += time.Since(start)
		start = time.Now()
		fyne.DoAndWait(func() {
			a.vault = vault
			a.prepareCodesView()
			window.SetContent(a.openCodes(store))
		})
		var count string
		fyne.DoAndWait(func() {
			grouped += time.Since(start)
			count = a.codesView.count.Text
		})
		require.Equal(b, codeCountLabel(size*9/10), count)
		waitForCodes(b, a)
		b.StopTimer()
		retained += int64(liveVaultHeap()) - int64(before)
		fyne.DoAndWait(func() {
			a.hideCodesView()
			window.SetContent(a.openCodes(store))
			a.codesView.View.Refresh()
		})
		waitForCodes(b, a)
		fyne.DoAndWait(a.closeCodesView)
	}
	b.ReportMetric(float64(unlock.Microseconds())/float64(b.N)/1000, "unlock-ms/op")
	b.ReportMetric(float64(grouped.Microseconds())/float64(b.N)/1000, "grouped-ms/op")
	b.ReportMetric(float64(retained)/float64(b.N)/1024, "retained-KiB/op")
}
