// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"crypto/sha1"
	"fmt"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/otp"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
)

func TestVaultNavigationWithManyCodes(t *testing.T) {
	a, info := newPerformanceVault(t)
	var unlockView *UnlockVault
	fyne.DoAndWait(func() {
		a.setVaultViewByInfo(info, nil, nil)
		unlockView = a.main.Content.(*UnlockVault)
		unlockView.password.SetText(performanceVaultPassword)
		fynetest.Tap(unlockView.button)
	})
	var unlocking bool
	fyne.DoAndWait(func() {
		unlocking = unlockView.activity.Visible() && unlockView.message.Text == "Unlocking vault…"
	})
	require.True(t, unlocking)
	waitForUnlock(t, unlockView)

	var vaultView fyne.CanvasObject
	fyne.DoAndWait(func() { vaultView = a.main.Content })
	navigation := findPilotNavigation(t, vaultView)
	var selected int
	fyne.DoAndWait(func() {
		fynetest.Tap(navigation.buttons[1].button)
		selected = navigation.Selected
	})
	require.Equal(t, 1, selected)
	codes := waitForCodes(t, a)
	var initialTexts, finalTexts []string
	var lastRow *codeRow
	var before, after, copied, copiedFromRow string
	var secondsBefore, secondsAfter string
	fyne.DoAndWait(func() {
		initialTexts = renderedTexts(codes.View)
		codes.list.ScrollToBottom()
	})
	waitForCodes(t, a)
	fyne.DoAndWait(func() {
		finalTexts = renderedTexts(codes.View)
		for _, object := range renderedObjects(codes.View) {
			if row, ok := object.(*codeRow); ok && row.header.title.Text == "Login 089" {
				lastRow = row
				break
			}
		}
		if lastRow == nil {
			return
		}
		lastRow.display.updateAt(time.Unix(59, 0))
		before = lastRow.display.Value()
		secondsBefore = lastRow.display.progress.TextFormatter()
		lastRow.display.updateAt(time.Unix(60, 0))
		after = lastRow.display.Value()
		secondsAfter = lastRow.display.progress.TextFormatter()
		fynetest.Tap(lastRow.display.copy)
		copied = fyne.CurrentApp().Clipboard().Content()
		copiedFromRow = lastRow.display.Value()
	})
	require.Contains(t, initialTexts, "90 codes")
	require.Contains(t, initialTexts, "Login 000")
	require.NotContains(t, initialTexts, "Login 089", "offscreen logins should have no laid-out widgets")
	require.Contains(t, finalTexts, "Login 089")
	require.NotContains(t, finalTexts, "Login 000")
	require.NotContains(t, finalTexts, "Login 090", "logins without TOTP should be excluded")
	require.NotNil(t, lastRow)
	credential := testTOTPCredential()
	expectedBefore, err := otp.TOTPFromBase32(sha1.New, credential.Secret, time.Unix(59, 0), 30, 6)
	require.NoError(t, err)
	expectedAfter, err := otp.TOTPFromBase32(sha1.New, credential.Secret, time.Unix(60, 0), 30, 6)
	require.NoError(t, err)
	require.Equal(t, expectedBefore, before)
	require.Equal(t, expectedAfter, after)
	require.Equal(t, "1s", secondsBefore)
	require.Equal(t, "30s", secondsAfter)
	require.Regexp(t, "^[0-9]{6}$", copied)
	require.Equal(t, copiedFromRow, copied)

	var detailTexts, settingsTexts, vaultTexts []string
	var cleared bool
	fyne.DoAndWait(func() {
		fynetest.Tap(lastRow.header.button)
		detailTexts = auditTexts(a.win.Content())
	})
	require.Contains(t, detailTexts, "Login 089")
	test.TapUI(t, uiIconButton(t, test.WindowContent(t, a.win), "Back"))
	fyne.DoAndWait(func() {
		fynetest.Tap(navigation.buttons[2].button)
		settingsTexts = auditTexts(a.win.Content())
		cleared = lastRow.display.settings.Secret == "" && lastRow.display.Value() == ""
		fynetest.Tap(navigation.buttons[0].button)
		vaultTexts = auditTexts(a.win.Content())
	})
	require.Contains(t, settingsTexts, "Settings")
	require.Contains(t, vaultTexts, "101 items")
	require.True(t, cleared)
}

const performanceVaultPassword = "synthetic vault password"

func newPerformanceVault(t testing.TB) (*app, model.VaultInfo) {
	test.NewSerializedTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault, err := store.CreateVault("Performance", performanceVaultPassword)
	require.NoError(t, err)
	note, err := model.NewNote("Synthetic note", "Synthetic note content")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, note))
	for index := range 100 {
		require.NoError(t, store.StoreItem(vault, codeLoginFixture(t, fmt.Sprintf("Login %03d", index), index < 90)))
	}
	a := &app{
		win:           window,
		main:          container.NewVScroll(nil),
		storage:       store,
		filter:        make(map[string]*vaultFilterOptions),
		unlockedVault: make(map[string]*model.Vault),
	}
	fyne.DoAndWait(func() {
		installPawTheme(model.ThemeLight)
		window.Resize(fyne.NewSize(440, 720))
		window.Show()
	})
	t.Cleanup(func() { fyne.DoAndWait(a.closeCodesView) })
	return a, model.VaultInfo{
		ID:   vault.Accounts[0].ID,
		Name: "Performance",
	}
}
