// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	fynetest "fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
)

// TestBrowserVaultOpen checks foreground navigation and preservation of consent and vaults.
func TestBrowserVaultOpen(t *testing.T) {
	a, current, target, window := newAgentUnlockTestApp(t)
	id := target.Accounts[0].ID
	params := browser.VaultOpenParams{VaultID: id}
	require.NoError(t, a.storage.SetVaultBrowserIntegration(current.Accounts[0].ID, true))
	fyne.DoAndWait(func() { a.browserGeneration = 1 })
	require.Equal(t, browser.CodeVaultUnavailable, a.openVaultForAgent(t.Context(), 1, params))
	require.Equal(t, browser.CodeVaultUnavailable, a.openVaultForAgent(t.Context(), 1, browser.VaultOpenParams{VaultID: "unknown"}))
	require.NoError(t, a.storage.SetVaultBrowserIntegration(id, true))
	fyne.DoAndWait(func() {
		a.unlockedVault[id] = target
		a.vaultSection = 1
	})
	require.Empty(t, a.openVaultForAgent(t.Context(), 1, params))
	var title string
	var events []string
	var preserved bool
	fyne.DoAndWait(func() {
		title = window.Title()
		events = append(events, a.win.(*agentUnlockTestWindow).events...)
		preserved = window.Content() == a.main && a.vault == target && a.vaultSection == 0 &&
			a.unlockedVault[current.Accounts[0].ID] == current && a.browserGeneration == 1
	})
	require.True(t, preserved)
	require.Equal(t, "Target - Paw", title)
	require.Equal(t, []string{"show", "focus"}, events)
}

// TestBrowserVaultOpenLocked checks that refocusing the same vault preserves the password form.
func TestBrowserVaultOpenLocked(t *testing.T) {
	a, current, target, window := newAgentUnlockTestApp(t)
	id := target.Accounts[0].ID
	require.NoError(t, a.storage.SetVaultBrowserIntegration(id, true))
	require.NoError(t, a.storage.SetVaultBrowserIntegration(current.Accounts[0].ID, true))
	fyne.DoAndWait(func() { a.browserGeneration = 1 })
	params := browser.VaultOpenParams{VaultID: id}
	require.Empty(t, a.openVaultForAgent(t.Context(), 1, params))
	var unlock *UnlockVault
	var displayed bool
	fyne.DoAndWait(func() {
		unlock, _ = a.main.Content.(*UnlockVault)
		displayed = unlock != nil && unlock.info.ID == id && window.Content() == a.main && a.unlockedVault[id] == nil
		if displayed {
			unlock.password.SetText("unfinished")
			a.win.(*agentUnlockTestWindow).events = nil
		}
	})
	require.True(t, displayed)
	require.Empty(t, a.openVaultForAgent(t.Context(), 1, params))
	var events []string
	fyne.DoAndWait(func() {
		events = a.win.(*agentUnlockTestWindow).events
		a.win.(*agentUnlockTestWindow).events = nil
		displayed = a.main.Content == unlock && unlock.password.Text == "unfinished" && unlock.unlockDone == nil
	})
	require.True(t, displayed)
	require.Equal(t, []string{"show", "focus"}, events)
	require.Equal(t, browser.CodeApplicationBusy, a.openVaultForAgent(t.Context(), 1, browser.VaultOpenParams{VaultID: current.Accounts[0].ID}))
	fyne.DoAndWait(func() { unlock.password.Disable() })
	require.Equal(t, browser.CodeApplicationBusy, a.openVaultForAgent(t.Context(), 1, params))
	fyne.DoAndWait(func() { unlock.password.Enable() })
	require.NoError(t, a.storage.SetVaultBrowserIntegration(id, false))
	require.Equal(t, browser.CodeVaultUnavailable, a.openVaultForAgent(t.Context(), 1, params))
	require.NoError(t, a.storage.DeleteVault(id))
	require.Equal(t, browser.CodeVaultUnavailable, a.openVaultForAgent(t.Context(), 1, params))
	var intact bool
	fyne.DoAndWait(func() {
		events = a.win.(*agentUnlockTestWindow).events
		intact = a.main.Content == unlock && unlock.password.Text == "unfinished" &&
			a.unlockedVault[current.Accounts[0].ID] == current && a.browserGeneration == 1
	})
	require.True(t, intact)
	require.Equal(t, []string{"show", "focus", "show", "focus"}, events)
}

// TestBrowserVaultOpenRejected checks that rejected requests never replace active work.
func TestBrowserVaultOpenRejected(t *testing.T) {
	a, _, target, window := newAgentUnlockTestApp(t)
	params := browser.VaultOpenParams{VaultID: target.Accounts[0].ID}
	require.NoError(t, a.storage.SetVaultBrowserIntegration(params.VaultID, true))
	fyne.DoAndWait(func() {
		a.browserGeneration = 1
		a.invalidateBrowserAuthorization()
	})
	require.Equal(t, browser.CodeAuthorizationRequired, a.openVaultForAgent(t.Context(), 1, params))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.Equal(t, browser.CodeAuthorizationRequired, a.openVaultForAgent(ctx, 2, params))
	expired, stop := context.WithTimeout(t.Context(), -time.Second)
	defer stop()
	require.Equal(t, browser.CodeRequestTimeout, a.openVaultForAgent(expired, 2, params))
	var modal dialog.Dialog
	fyne.DoAndWait(func() {
		modal = dialog.NewInformation("Active", "Message", window)
		modal.Show()
	})
	require.Equal(t, browser.CodeApplicationBusy, a.openVaultForAgent(t.Context(), 2, params))
	var visible bool
	fyne.DoAndWait(func() {
		visible = window.Canvas().Overlays().Top() != nil
		modal.Hide()
		a.attachmentBusy = true
	})
	require.True(t, visible)
	require.Equal(t, browser.CodeApplicationBusy, a.openVaultForAgent(t.Context(), 2, params))
	var editor fyne.CanvasObject
	fyne.DoAndWait(func() {
		a.attachmentBusy = false
		a.addItem(model.NoteItemType)
		editor = window.Content()
	})
	require.NotSame(t, a.main, editor)
	require.Equal(t, browser.CodeApplicationBusy, a.openVaultForAgent(t.Context(), 2, params))
	var unchanged bool
	var events []string
	fyne.DoAndWait(func() {
		unchanged = window.Content() == editor
		events = a.win.(*agentUnlockTestWindow).events
	})
	require.True(t, unchanged)
	require.Equal(t, []string{"show", "focus", "show", "focus", "show", "focus"}, events)
}

// TestBrowserLoginView opens fresh login details and checks replacement, Back and lock cleanup.
func TestBrowserLoginView(t *testing.T) {
	a, current, target, window := newAgentUnlockTestApp(t)
	id := current.Accounts[0].ID
	other := target.Accounts[0].ID
	require.NoError(t, a.storage.SetVaultBrowserIntegration(id, true))
	require.NoError(t, a.storage.SetVaultBrowserIntegration(other, true))
	first, err := model.NewLogin("First", "alice", "old-secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, a.storage.StoreItem(current, first))
	// Save through another snapshot so the GUI's cached target lacks the new login.
	fresh, err := a.storage.ReadVault(other, target.Key())
	require.NoError(t, err)
	second, err := model.NewLogin("Second", "updated-user", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, a.storage.StoreItem(fresh, second))
	fyne.DoAndWait(func() {
		a.browserGeneration = 1
		a.unlockedVault[other] = target
		a.setVaultView(current, id)
		window.Hide()
	})
	params := browser.LoginViewParams{
		VaultID: id,
		ItemID:  first.ID,
	}
	require.Empty(t, a.viewLoginForAgent(t.Context(), 1, params))
	var previous fyne.CanvasObject
	var before, after, displayed string
	fyne.DoAndWait(func() {
		previous = window.Content()
		fynetest.Tap(findIconButtonByLabel(t, previous, "Show Password"))
		before = strings.Join(auditTexts(previous), "\n")
	})
	require.Contains(t, before, "old-secret")
	params.VaultID = other
	params.ItemID = second.ID
	require.Empty(t, a.viewLoginForAgent(t.Context(), 1, params))
	var selected, returned bool
	var events []string
	fyne.DoAndWait(func() {
		after = strings.Join(auditTexts(previous), "\n")
		displayed = strings.Join(auditTexts(window.Content()), "\n")
		selected = a.vaultID == other && a.vault != target && a.settings.LastVaultID == other && a.vaultSection == 0
		events = a.win.(*agentUnlockTestWindow).events
		fynetest.Tap(findIconButtonByLabel(t, window.Content(), "Back"))
		returned = window.Content() == a.main && a.currentDetail == nil && a.vaultID == other
	})
	require.True(t, selected)
	require.True(t, returned)
	require.NotContains(t, after, "old-secret")
	require.Contains(t, displayed, "updated-user")
	require.Equal(t, []string{"show", "focus", "show", "focus"}, events)
	for _, section := range []int{1, 2} {
		fyne.DoAndWait(func() {
			a.vaultSection = section
			a.setVaultView(a.vault, other)
		})
		require.Empty(t, a.viewLoginForAgent(t.Context(), 1, params))
		fyne.DoAndWait(func() {
			selected = a.vaultSection == 0 && window.Content() == a.currentDetail
			a.showCurrentVaultView()
		})
		require.True(t, selected)
	}
	require.Empty(t, a.viewLoginForAgent(t.Context(), 1, params))
	var cleared bool
	fyne.DoAndWait(func() {
		a.lockAllVaults()
		cleared = a.currentDetail == nil && a.detailClear == nil && a.vault == nil && window.Content() == a.main
	})
	require.True(t, cleared)
}

// TestBrowserLoginViewUnavailable checks that failed requests leave Paw in the background.
func TestBrowserLoginViewUnavailable(t *testing.T) {
	a, vault, locked, window := newAgentUnlockTestApp(t)
	id := vault.Accounts[0].ID
	lockedID := locked.Accounts[0].ID
	item, err := model.NewLogin("Example", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, a.storage.StoreItem(vault, item))
	note, err := model.NewNote("Note", "private")
	require.NoError(t, err)
	require.NoError(t, a.storage.StoreItem(vault, note))
	require.NoError(t, a.storage.SetVaultBrowserIntegration(lockedID, true))
	fyne.DoAndWait(func() { a.browserGeneration = 2 })
	params := browser.LoginViewParams{
		VaultID: id,
		ItemID:  item.ID,
	}
	require.Equal(t, browser.CodeLoginUnavailable, a.viewLoginForAgent(t.Context(), 2, params))
	require.NoError(t, a.storage.SetVaultBrowserIntegration(id, true))
	require.Equal(t, browser.CodeAuthorizationRequired, a.viewLoginForAgent(t.Context(), 1, params))
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	require.Equal(t, browser.CodeAuthorizationRequired, a.viewLoginForAgent(cancelled, 2, params))
	expired, stop := context.WithTimeout(t.Context(), -time.Second)
	defer stop()
	require.Equal(t, browser.CodeRequestTimeout, a.viewLoginForAgent(expired, 2, params))
	fyne.DoAndWait(func() {
		a.autoLock = newBackgroundAutoLock(a.lockAllVaults)
		a.autoLock.delay = time.Minute
		a.autoLock.started = time.Now().Add(-time.Hour)
	})
	require.Equal(t, browser.CodeLoginUnavailable, a.viewLoginForAgent(t.Context(), 2, params))
	fyne.DoAndWait(func() { a.autoLock = nil })
	for _, vaultID := range []string{lockedID, "missing"} {
		params.VaultID = vaultID
		require.Equal(t, browser.CodeLoginUnavailable, a.viewLoginForAgent(t.Context(), 2, params))
	}
	params.VaultID = id
	params.ItemID = note.ID
	require.Equal(t, browser.CodeLoginUnavailable, a.viewLoginForAgent(t.Context(), 2, params))
	params.ItemID = item.ID
	require.NoError(t, a.storage.DeleteItem(vault, item.ID))
	require.Equal(t, browser.CodeLoginUnavailable, a.viewLoginForAgent(t.Context(), 2, params))
	var unchanged, opened bool
	fyne.DoAndWait(func() {
		unchanged = window.Content() == a.main && len(a.win.(*agentUnlockTestWindow).events) == 0
		// An invalid item exercises the existing construction fallback directly.
		opened = a.showItemView(&model.Item{})
	})
	require.True(t, unchanged)
	require.False(t, opened)
}

// TestBrowserLoginViewBusy checks that foreground activation preserves interactive work.
func TestBrowserLoginViewBusy(t *testing.T) {
	a, vault, target, window := newAgentUnlockTestApp(t)
	id := vault.Accounts[0].ID
	require.NoError(t, a.storage.SetVaultBrowserIntegration(id, true))
	item, err := model.NewLogin("Example", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	history := addHistorySnapshotForUI(t, item)
	require.NoError(t, a.storage.StoreItem(vault, item))
	params := browser.LoginViewParams{
		VaultID: id,
		ItemID:  item.ID,
	}
	// checkBusy verifies one activation without replacing the screen or its overlay.
	checkBusy := func() {
		t.Helper()
		var content, main, overlay fyne.CanvasObject
		fyne.DoAndWait(func() {
			content = window.Content()
			main = a.main.Content
			overlay = window.Canvas().Overlays().Top()
			a.win.(*agentUnlockTestWindow).events = nil
		})
		require.Equal(t, browser.CodeApplicationBusy, a.viewLoginForAgent(t.Context(), 1, params))
		var events []string
		var unchanged bool
		fyne.DoAndWait(func() {
			events = a.win.(*agentUnlockTestWindow).events
			unchanged = window.Content() == content && a.main.Content == main && window.Canvas().Overlays().Top() == overlay
		})
		require.True(t, unchanged)
		require.Equal(t, []string{"show", "focus"}, events)
	}
	fyne.DoAndWait(func() {
		a.browserGeneration = 1
		a.showEditItemView(item, false)
	})
	checkBusy()
	fyne.DoAndWait(func() {
		a.showItemView(item)
		window.SetContent(newDetailFullValueView("Field", "value", false, a.showCurrentVaultView, nil).View)
	})
	checkBusy()
	fyne.DoAndWait(func() { a.showItemHistory(item.ID, nil) })
	checkBusy()
	fyne.DoAndWait(func() { a.showHistoricalItemDetail(item.ID, 0, history.Entries[0], nil) })
	checkBusy()
	var modal dialog.Dialog
	fyne.DoAndWait(func() {
		a.showCurrentVaultView()
		modal = dialog.NewInformation("Active", "Message", window)
		modal.Show()
	})
	checkBusy()
	fyne.DoAndWait(func() {
		modal.Hide()
		a.syncRun = &syncConnectRun{}
	})
	checkBusy()
	fyne.DoAndWait(func() {
		a.syncRun = nil
		a.attachmentBusy = true
	})
	checkBusy()
	fyne.DoAndWait(func() {
		a.attachmentBusy = false
		a.passwordChange = &masterPasswordView{}
	})
	checkBusy()
	fyne.DoAndWait(func() {
		a.passwordChange = nil
		a.settingsVaultID = id
	})
	checkBusy()
	fyne.DoAndWait(func() {
		a.settingsVaultID = ""
		a.setVaultViewByInfo(model.VaultInfo{ID: target.Accounts[0].ID}, nil, nil)
	})
	checkBusy()
}
