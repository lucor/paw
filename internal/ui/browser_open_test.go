// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/model"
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
	require.Empty(t, events)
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
	fyne.DoAndWait(func() {
		unchanged = window.Content() == editor && len(a.win.(*agentUnlockTestWindow).events) == 0
	})
	require.True(t, unchanged)
}
