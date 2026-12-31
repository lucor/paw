// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"crypto/sha1"
	"slices"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/otp"
)

func TestCodesGroupsShareClockAndKeepRowActions(t *testing.T) {
	application := fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	opener := &testCodeEntryOpener{}
	entries := groupedCodesFixture()
	ctx, cancel := context.WithCancel(t.Context())
	view := newCodesView(ctx, entries, opener)
	cancel()
	window.SetContent(view.View)
	window.Resize(fyne.NewSize(440, 620))
	window.Show()
	search := codesSearchEntry(t, view.View)
	driver := application.Driver()

	fyne.DoAndWait(func() {
		var rows []*codeRow
		for _, object := range renderedObjects(view.View) {
			if row, ok := object.(*codeRow); ok {
				rows = append(rows, row)
			}
		}
		require.Len(t, rows, 5)
		fast, first, second, slow, third := rows[0], rows[1], rows[2], rows[3], rows[4]
		require.Equal(t, "20-second codes", fast.period.Text)
		require.Equal(t, entries[2].Title, first.title.Text)
		require.Equal(t, entries[1].Title, second.title.Text)
		require.Equal(t, "30-second codes", slow.period.Text)
		require.Equal(t, entries[0].Title, third.title.Text, "period order takes precedence over title order")
		require.False(t, view.toolbarCountdown.Visible())

		binds := 0
		bind := view.list.UpdateItem
		view.list.UpdateItem = func(index widget.ListItemID, object fyne.CanvasObject) {
			binds++
			bind(index, object)
		}
		checkTick := func(secondOfEpoch int64, fastRemaining, slowRemaining string, fastSweep, slowSweep float32) {
			now := time.Unix(secondOfEpoch, 0)
			view.updateDisplays(now)
			require.Equal(t, fastRemaining, fast.countdown.seconds.Text)
			require.Equal(t, slowRemaining, slow.countdown.seconds.Text)
			require.InDelta(t, fastSweep, fast.countdown.sweep.EndAngle, 0.01)
			require.InDelta(t, slowSweep, slow.countdown.sweep.EndAngle, 0.01)
			for _, row := range []*codeRow{first, second, third} {
				entry := entries[slices.IndexFunc(entries, func(entry codesEntry) bool { return entry.ItemID == row.itemID })]
				credential := entry.Credential
				want, err := otp.TOTPFromBase32(sha1.New, credential.Secret, now, int(credential.Period), int(credential.Digits))
				require.NoError(t, err)
				require.Equal(t, formatTOTPCode(want), row.display.code.Text)
			}
		}
		checkTick(19, "1", "11", 18, 132)
		firstBefore, secondBefore, thirdBefore := first.display.Value(), second.display.Value(), third.display.Value()
		checkTick(20, "20", "10", 360, 120)
		require.NotEqual(t, firstBefore, first.display.Value())
		require.NotEqual(t, secondBefore, second.display.Value())
		require.Equal(t, thirdBefore, third.display.Value())
		firstBefore, secondBefore = first.display.Value(), second.display.Value()
		checkTick(30, "10", "30", 180, 360)
		require.Equal(t, firstBefore, first.display.Value())
		require.Equal(t, secondBefore, second.display.Value())
		require.NotEqual(t, thirdBefore, third.display.Value())
		require.Zero(t, binds, "ticks and rollovers must leave the list alone")

		headerPosition := driver.AbsolutePositionForObject(fast.period).Add(fyne.NewPos(10, 10))
		fynetest.TapCanvas(window.Canvas(), headerPosition)
		require.Empty(t, opener.opened)
		search.SetText(entries[0].Subtitle)
		require.True(t, fast.credential.Visible(), "the list reuses its first slot for the filtered credential")
		require.False(t, fast.header.Visible())
		require.False(t, fast.countdown.Visible())
		require.Equal(t, entries[0].Title, fast.title.Text)
		require.Equal(t, "30", view.toolbarCountdown.seconds.Text)
		tapCodeRow(window, fast)
		require.Equal(t, entries[0].ItemID, opener.opened)

		application.Clipboard().SetContent("")
		before := time.Now()
		fynetest.Tap(fast.display.copy)
		after := time.Now()
		credential := entries[0].Credential
		firstCopy, err := otp.TOTPFromBase32(sha1.New, credential.Secret, before, int(credential.Period), int(credential.Digits))
		require.NoError(t, err)
		lastCopy, err := otp.TOTPFromBase32(sha1.New, credential.Secret, after, int(credential.Period), int(credential.Digits))
		require.NoError(t, err)
		require.Contains(t, []string{firstCopy, lastCopy}, application.Clipboard().Content())
		require.Equal(t, entries[0].ItemID, opener.opened)

		search.SetText("")
		require.True(t, fast.header.Visible())
		require.False(t, fast.credential.Visible())
		require.Empty(t, fast.display.settings.Secret)
		require.Empty(t, fast.display.Value())
		require.True(t, fast.display.copy.Disabled())
		opener.opened = ""
		view.list.Select(0)
		require.Empty(t, opener.opened, "a recycled credential slot cannot navigate as a header")
	})
}

func TestCodesViewGolden(t *testing.T) {
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		t.Run(variantName(variant), func(t *testing.T) {
			for _, layout := range []string{"grouped", "single"} {
				t.Run(layout, func(t *testing.T) {
					assertViewGolden(t, "codes-"+layout+"-"+variantName(variant)+".png", variant, fyne.NewSize(320, 540), func() fyne.CanvasObject {
						ctx, cancel := context.WithCancel(t.Context())
						entries := groupedCodesFixture()
						if layout == "single" {
							entries = entries[1:]
						}
						view := newCodesView(ctx, entries, nil)
						cancel()
						view.updateDisplays(time.Unix(35, 0))
						options := entryListFixture()
						options.Codes = view.View
						section := 1
						options.SectionState = &section
						return NewEntryList(options)
					})
				})
			}
		})
	}
}

func groupedCodesFixture() []codesEntry {
	slow := testTOTPCredential()
	fast := slow
	fast.Period = 20
	long := fast
	long.Digits = 10
	long.Secret = "GEZDGNBVGY3TQOJQ"
	return []codesEntry{
		{
			Title:      "Archive",
			Subtitle:   "backup@example.test",
			ItemID:     "archive",
			Credential: slow,
		},
		{
			Title:      "Studio",
			Subtitle:   "design@example.test",
			ItemID:     "studio",
			Credential: fast,
		},
		{
			Title:      "engineering team with a long name",
			Subtitle:   "engineering-team@example.test",
			ItemID:     "engineering",
			Credential: long,
		},
	}
}
