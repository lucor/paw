// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"crypto/sha1"
	"testing"
	"testing/synctest"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/otp"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/test"
)

// TestEntryDetailTOTPHistoricalRolloverAndCancellation checks the live code and its removal.
func TestEntryDetailTOTPHistoricalRolloverAndCancellation(t *testing.T) {
	test.NewSerializedTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		view, err := NewEntryDetail(ctx, loginTOTPFixture(t, 6), window, EntryDetailOptions{Historical: true})
		require.NoError(t, err)
		var code *widget.Label
		var countdown *totpCountdown
		fyne.DoAndWait(func() {
			window.SetContent(view)
			code, countdown = detailCodeRow(t, view, 6)
		})
		var value, seconds string
		var angle float64
		var visible bool
		// readRow snapshots the widgets under the same lock as the ticker.
		readRow := func() {
			value = code.Text
			seconds = countdown.seconds.Text
			angle = float64(countdown.sweep.EndAngle)
			visible = countdown.Visible()
		}
		time.Sleep(29 * time.Second)
		synctest.Wait()
		fyne.DoAndWait(readRow)
		before := value
		require.Equal(t, "1", seconds)
		require.InDelta(t, 12, angle, 0.01)
		time.Sleep(time.Second)
		synctest.Wait()
		want, err := otp.TOTPFromBase32(sha1.New, "JBSWY3DPEHPK3PXP", time.Now(), 30, 6)
		require.NoError(t, err)
		fyne.DoAndWait(readRow)
		require.NotEqual(t, before, value)
		require.Equal(t, formatTOTPCode(want), value)
		require.Equal(t, "30", seconds)
		require.InDelta(t, 360, angle, 0.01)
		cancel()
		synctest.Wait()
		fyne.DoAndWait(readRow)
		require.Empty(t, value)
		require.Empty(t, seconds)
		require.False(t, visible)
	})
}

func TestTOTPDisplayCopyRefreshesExpiredCode(t *testing.T) {
	app := fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	synctest.Test(t, func(t *testing.T) {
		credential := cxf.TOTP{
			Type:      cxf.CredentialTypeTOTP,
			Secret:    "JBSWY3DPEHPK3PXP",
			Algorithm: "sha1",
			Period:    65535,
			Digits:    10,
		}
		display, ok := newTOTPDisplay(credential)
		require.True(t, ok)
		window.SetContent(display.View())
		before := display.Value()
		// Let the code expire without a ticker to exercise recalculation on tap.
		time.Sleep(time.Duration(display.countdown.remaining) * time.Second)
		fynetest.Tap(display.copy)
		want, err := otp.TOTPFromBase32(sha1.New, credential.Secret, time.Now(), 65535, 10)
		require.NoError(t, err)
		require.NotEqual(t, before, want)
		require.Equal(t, want, app.Clipboard().Content())
		require.Equal(t, formatTOTPCode(want), display.code.Text)
		require.Equal(t, "65535", display.countdown.seconds.Text)
		display.Clear()
		require.Empty(t, display.settings.Secret)
		require.Empty(t, display.Value())
		require.Empty(t, display.code.Text)
		require.Zero(t, display.countdown.sweep.EndAngle)
	})
}

func TestEntryDetailTOTPClearsOnExit(t *testing.T) {
	for _, action := range []string{"close", "back", "lock", "switch"} {
		t.Run(action, func(t *testing.T) {
			application := fynetest.NewTempApp(t)
			window := fynetest.NewTempWindow(t, nil)
			key, err := paw.MakeOneTimeKey()
			require.NoError(t, err)
			vault, err := model.NewVault(key, "Personal")
			require.NoError(t, err)
			a := &app{
				win:           window,
				main:          container.NewVScroll(widget.NewLabel("Vault")),
				vault:         vault,
				vaultID:       "personal",
				unlockedVault: map[string]*model.Vault{"personal": vault},
			}
			t.Cleanup(a.closeItemDetail)
			view := a.makeShowItemView(loginTOTPFixture(t, 6))
			window.SetContent(view)
			code, countdown := detailCodeRow(t, view, 6)
			copyCode := uiIconButton(t, view, "Copy verification code")
			require.NotNil(t, copyCode)
			switch action {
			case "close":
				a.closeItemDetail()
			case "back":
				fynetest.Tap(uiIconButton(t, view, "Back"))
			case "lock":
				a.lockVault()
			case "switch":
				a.setVaultViewByInfo(model.VaultInfo{
					ID:   "work",
					Name: "Work",
				}, nil, nil)
			}
			require.Nil(t, a.detailCancel)
			require.Nil(t, a.detailClear)
			require.Empty(t, code.Text)
			require.Empty(t, countdown.seconds.Text)
			application.Clipboard().SetContent("unchanged")
			fynetest.Tap(copyCode)
			require.Equal(t, "unchanged", application.Clipboard().Content())
		})
	}
}
