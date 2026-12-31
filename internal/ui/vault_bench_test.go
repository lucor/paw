// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"fmt"
	"runtime"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
)

func BenchmarkCodesViewport(b *testing.B) {
	for _, workload := range []string{"Scroll", "SteadyTick"} {
		b.Run(workload, func(b *testing.B) {
			application := fynetest.NewTempApp(b)
			var view *codesView
			fyne.DoAndWait(func() {
				installPawTheme(model.ThemeLight)
				entries := make([]codesEntry, 90)
				favicon := darkFaviconFixture()
				names := []string{"Atlas", "Amber", "Box", "Cloud", "Delta", "Drive", "Mail", "Studio", "Work"}
				for index := range entries {
					// Keep the mix of initials and favicons at both ends after sorting.
					title := fmt.Sprintf("%03d %s", index, names[index%len(names)])
					entries[index] = codesEntry{
						Title:      title,
						ItemID:     title,
						Subtitle:   "dev@example.com",
						Credential: testTOTPCredential(),
					}
					if index%3 == 2 {
						entries[index].Icon = favicon
					}
				}
				ctx, cancel := context.WithCancel(b.Context())
				view = newCodesView(ctx, entries, nil)
				cancel() // This benchmark supplies its own clock samples.
				window := application.NewWindow("Codes")
				b.Cleanup(func() { fyne.DoAndWait(window.Close) })
				window.SetContent(view.View)
				window.Resize(fyne.NewSize(440, 650))
				window.Show()
				view.updateDisplays(time.Unix(60, 0))
			})
			b.ReportAllocs()
			fyne.DoAndWait(func() {
				second := int64(61)
				for b.Loop() {
					switch workload {
					case "Scroll":
						view.list.ScrollToBottom()
						view.list.ScrollToTop()
					case "SteadyTick":
						view.updateDisplays(time.Unix(second, 0))
						second = 123 - second
					}
				}
			})
		})
	}
}

// BenchmarkVaultInteractions uses the Fyne test driver and Paw's default
// password work factor. It measures the live heap after garbage collection.
func BenchmarkVaultInteractions(b *testing.B) {
	const password = "synthetic vault password"
	a, store := newCodesNavigationApp(b)
	vault, err := store.CreateVault("Performance", password)
	require.NoError(b, err)
	populateCodesNavigationVault(b, store, vault, 100, 90)
	info := model.VaultInfo{
		ID:   vault.Accounts[0].ID,
		Name: "Performance",
	}
	var unlock, unlockUI, toCodes, loadCodes, codesTick, toSettings, toVault time.Duration
	var lockedHeap, unlockedHeap, codesHeap, relockedHeap uint64
	b.ReportAllocs()
	for b.Loop() {
		b.StopTimer()
		var unlockView *UnlockVault
		fyne.DoAndWait(func() {
			a.lockAllVaults()
			a.setVaultViewByInfo(info, nil, nil)
			unlockView = a.main.Content.(*UnlockVault)
			unlockView.password.SetText(password)
			onUnlocked := unlockView.onUnlocked
			unlockView.onUnlocked = func(vault *model.Vault) {
				start := time.Now()
				onUnlocked(vault)
				unlockUI += time.Since(start)
			}
		})
		if lockedHeap == 0 {
			lockedHeap = liveVaultHeap()
		}
		b.StartTimer()
		start := time.Now()
		test.TapUI(b, unlockView.button)
		select {
		case <-unlockView.unlockDone:
		case <-time.After(10 * time.Second):
			b.Fatal("vault did not unlock")
		}
		unlock += time.Since(start)
		b.StopTimer()
		if unlockedHeap == 0 {
			unlockedHeap = liveVaultHeap()
		}
		var navigation *Navigation
		fyne.DoAndWait(func() {
			for _, object := range renderedObjects(a.main.Content) {
				if candidate, ok := object.(*Navigation); ok {
					navigation = candidate
					break
				}
			}
		})
		require.NotNil(b, navigation)
		b.StartTimer()
		fyne.DoAndWait(func() {
			start = time.Now()
			fynetest.Tap(navigation.buttons[1].button)
			toCodes += time.Since(start)
		})
		codes := waitForCodes(b, a)
		loadCodes += time.Since(start)
		b.StopTimer()
		if codesHeap == 0 {
			var labels []string
			fyne.DoAndWait(func() { labels = renderedTexts(codes.View) })
			require.Contains(b, labels, "Login 000", "the benchmark needs a laid-out Codes viewport")
			codesHeap = liveVaultHeap()
		}
		b.StartTimer()
		fyne.DoAndWait(func() {
			start = time.Now()
			codes.updateDisplays(start.Add(time.Second))
			codesTick += time.Since(start)
			start = time.Now()
			fynetest.Tap(navigation.buttons[2].button)
			toSettings += time.Since(start)
			start = time.Now()
			fynetest.Tap(navigation.buttons[0].button)
			toVault += time.Since(start)
		})
		b.StopTimer()
		if relockedHeap == 0 {
			fyne.DoAndWait(a.lockAllVaults)
			relockedHeap = liveVaultHeap()
		}
		b.StartTimer()
	}
	for metric, elapsed := range map[string]time.Duration{
		"unlock-ms/op":     unlock,
		"unlock-ui-ms/op":  unlockUI,
		"tap-codes-ms/op":  toCodes,
		"load-codes-ms/op": loadCodes,
		"codes-tick-ms/op": codesTick,
		"settings-ms/op":   toSettings,
		"vault-ms/op":      toVault,
	} {
		b.ReportMetric(float64(elapsed.Microseconds())/float64(b.N)/1000, metric)
	}
	b.ReportMetric(float64(lockedHeap)/(1<<20), "locked-MiB")
	b.ReportMetric(float64(unlockedHeap)/(1<<20), "unlocked-MiB")
	b.ReportMetric(float64(codesHeap)/(1<<20), "codes-MiB")
	b.ReportMetric(float64(relockedHeap)/(1<<20), "relocked-MiB")
}

func liveVaultHeap() uint64 {
	runtime.GC()
	var stats runtime.MemStats
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}
