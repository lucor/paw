// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

func TestReadmeScreenshotFixtures(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	list := NewEntryList(screenshotEntryListFixture())
	var hasWiFiIcon bool
	var listLabels []string
	fyne.DoAndWait(func() {
		window.SetContent(list)
		window.Resize(fyne.NewSize(440, 800))
		hasWiFiIcon = containsIconResource(fynetest.LaidOutObjects(list), icons.WiFi)
		listLabels = auditTexts(list)
	})
	require.True(t, hasWiFiIcon)
	require.Contains(t, listLabels, "Home Wi-Fi")

	login, err := screenshotLoginEditorFixture()
	require.NoError(t, err)
	detail, err := NewEntryDetail(t.Context(), login, window, EntryDetailOptions{})
	require.NoError(t, err)
	var websiteURLs []string
	var hasCountdown bool
	fyne.DoAndWait(func() {
		window.SetContent(detail)
		for _, object := range fynetest.LaidOutObjects(detail) {
			if link, ok := object.(*widget.Hyperlink); ok && link.Visible() {
				websiteURLs = append(websiteURLs, link.URL.String())
			}
			if countdown, ok := object.(*totpCountdown); ok && countdown.Visible() {
				hasCountdown = true
			}
		}
	})
	require.Equal(t, []string{"https://github.com", "https://github.com/login"}, websiteURLs)
	require.True(t, hasCountdown)
}

func TestReadmeVerificationCodesScreenshotFixture(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	ctx, cancel := context.WithCancel(t.Context())
	view := newCodesView(ctx, screenshotCodesEntries(nil), nil)
	cancel()
	var groups []string
	var codes []string
	fyne.DoAndWait(func() {
		view.updateDisplays(time.Unix(35, 0))
		window.SetContent(view.View)
		window.Resize(fyne.NewSize(440, 800))
		for _, object := range fynetest.LaidOutObjects(view.View) {
			if row, ok := object.(*codeRow); ok {
				if row.header.Visible() && row.countdown.Visible() {
					groups = append(groups, row.period.Text)
				}
				if row.credential.Visible() {
					codes = append(codes, row.display.Value())
				}
			}
		}
	})
	require.ElementsMatch(t, []string{"20-second codes", "30-second codes"}, groups)
	require.Len(t, codes, 3)
	require.NotContains(t, codes, "")
	require.NotEqual(t, codes[0], codes[1])
	require.NotEqual(t, codes[0], codes[2])
	require.NotEqual(t, codes[1], codes[2])
}
