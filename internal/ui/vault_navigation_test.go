// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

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

func TestVaultNavigationAfterCodesScroll(t *testing.T) {
	const password = "test vault password"
	a, store := newCodesNavigationApp(t)
	vault := test.CreateVaultWithPassword(t, store, "Personal", password)
	// Fill more than one viewport while keeping the fixture small.
	populateCodesNavigationVault(t, store, vault, 24, 23)
	info := model.VaultInfo{
		ID:   vault.Accounts[0].ID,
		Name: "Personal",
	}
	var unlockView *UnlockVault
	var unlocking bool
	fyne.DoAndWait(func() {
		a.setVaultViewByInfo(info, nil, nil)
		unlockView = a.main.Content.(*UnlockVault)
		unlockView.password.SetText(password)
		fynetest.Tap(unlockView.button)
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
			if row, ok := object.(*codeRow); ok && row.title.Text == "Login 022" {
				lastRow = row
				break
			}
		}
		if lastRow == nil {
			return
		}
		codes.updateDisplays(time.Unix(59, 0))
		before = lastRow.display.Value()
		secondsBefore = codes.toolbarCountdown.seconds.Text
		codes.updateDisplays(time.Unix(60, 0))
		after = lastRow.display.Value()
		secondsAfter = codes.toolbarCountdown.seconds.Text
		fynetest.Tap(lastRow.display.copy)
		copied = fyne.CurrentApp().Clipboard().Content()
		copiedFromRow, _ = lastRow.display.codeAt(time.Now())
	})
	require.Contains(t, initialTexts, "23 codes")
	require.Contains(t, initialTexts, "Login 000")
	require.NotContains(t, initialTexts, "Login 022", "offscreen logins should have no laid-out widgets")
	require.Contains(t, finalTexts, "Login 022")
	require.NotContains(t, finalTexts, "Login 000")
	require.NotContains(t, finalTexts, "Login 023", "logins without TOTP should be excluded")
	require.NotNil(t, lastRow)
	credential := testTOTPCredential()
	expectedBefore, err := otp.TOTPFromBase32(sha1.New, credential.Secret, time.Unix(59, 0), 30, 6)
	require.NoError(t, err)
	expectedAfter, err := otp.TOTPFromBase32(sha1.New, credential.Secret, time.Unix(60, 0), 30, 6)
	require.NoError(t, err)
	require.Equal(t, expectedBefore, before)
	require.Equal(t, expectedAfter, after)
	require.Equal(t, "1", secondsBefore)
	require.Equal(t, "30", secondsAfter)
	require.Regexp(t, "^[0-9]{6}$", copied)
	require.Equal(t, copiedFromRow, copied)

	var detailTexts, settingsTexts, vaultTexts []string
	var cleared bool
	fyne.DoAndWait(func() {
		tapCodeRow(a.win, lastRow)
		detailTexts = auditTexts(a.win.Content())
	})
	require.Contains(t, detailTexts, "Login 022")
	test.TapUI(t, uiIconButton(t, test.WindowContent(t, a.win), "Back"))
	fyne.DoAndWait(func() {
		fynetest.Tap(navigation.buttons[2].button)
		settingsTexts = auditTexts(a.win.Content())
		cleared = lastRow.display.settings.Secret == "" && lastRow.display.Value() == ""
		fynetest.Tap(navigation.buttons[0].button)
		vaultTexts = auditTexts(a.win.Content())
	})
	require.Contains(t, settingsTexts, "Settings")
	require.Contains(t, vaultTexts, "25 items")
	require.True(t, cleared)
}

func newCodesNavigationApp(t testing.TB) (*app, *storage.FileStorage) {
	t.Helper()
	test.NewSerializedTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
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
	return a, store
}

func populateCodesNavigationVault(t testing.TB, store *storage.FileStorage, vault *model.Vault, logins, codes int) {
	t.Helper()
	note, err := model.NewNote("Synthetic note", "Synthetic note content")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, note))
	for index := range logins {
		require.NoError(t, store.StoreItem(vault, codeLoginFixture(t, fmt.Sprintf("Login %03d", index), index < codes)))
	}
}
