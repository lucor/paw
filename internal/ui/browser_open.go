// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"

	"fyne.io/fyne/v2"
	"go.lucor.dev/paw/internal/browser"
)

// openVaultForAgent waits only for navigation, never for a password.
func (a *app) openVaultForAgent(ctx context.Context, generation uint64, params browser.VaultOpenParams) string {
	done := make(chan string, 1)
	fyne.Do(func() {
		done <- a.openBrowserVault(ctx, generation, params.VaultID)
	})
	select {
	case code := <-done:
		return code
	case <-ctx.Done():
		return browserRequestContextCode(ctx)
	}
}

// openBrowserVault navigates to an eligible vault or refocuses its existing
// unlock form on the Fyne thread. Rejected requests never queue navigation.
func (a *app) openBrowserVault(ctx context.Context, generation uint64, id string) string {
	vaults, code := a.browserRequestState(ctx, generation)
	if code != "" {
		return a.finishBrowserNavigation(ctx, code)
	}
	// Editors and setup forms replace the main scroll. The password form
	// lives inside it and must remain intact throughout an unlock.
	if a.main == nil || a.win.Content() != a.main || a.settingsVaultID != "" {
		return a.finishBrowserNavigation(ctx, browser.CodeApplicationBusy)
	}
	unlock, unlocking := a.main.Content.(*UnlockVault)
	// The password field is disabled while Paw is checking the password.
	if unlocking && (unlock.info.ID != id || unlock.password.Disabled()) {
		return a.finishBrowserNavigation(ctx, browser.CodeApplicationBusy)
	}
	for _, info := range vaults {
		if info.ID != id || !info.BrowserIntegrationEnabled {
			continue
		}
		if ctx.Err() != nil {
			return browserRequestContextCode(ctx)
		}
		if !unlocking {
			// Start new navigation on the item list. Restoring Codes would load secrets.
			a.vaultSection = 0
			a.setVaultViewByInfo(info, nil, nil)
		}
		return a.finishBrowserNavigation(ctx, "")
	}
	return browser.CodeVaultUnavailable
}

// viewLoginForAgent dispatches navigation to Fyne without waiting past cancellation.
func (a *app) viewLoginForAgent(ctx context.Context, generation uint64, params browser.LoginViewParams) string {
	done := make(chan string, 1)
	fyne.Do(func() {
		done <- a.viewBrowserLogin(ctx, generation, params)
	})
	select {
	case code := <-done:
		return code
	case <-ctx.Done():
		return browserRequestContextCode(ctx)
	}
}

// viewBrowserLogin opens a saved login without sending credentials to the browser.
func (a *app) viewBrowserLogin(ctx context.Context, generation uint64, params browser.LoginViewParams) string {
	vaults, code := a.browserRequestState(ctx, generation)
	if code != "" {
		return a.finishBrowserNavigation(ctx, code)
	}
	// A secondary screen can retain the underlying detail's cleanup handlers.
	// Only the normal detail itself and the main vault sections are replaceable.
	content := a.win.Content()
	if a.main == nil || a.vault == nil || a.settingsVaultID != "" ||
		(content != a.main && (a.currentDetail == nil || content != a.currentDetail)) {
		return a.finishBrowserNavigation(ctx, browser.CodeApplicationBusy)
	}
	if _, unlocking := a.main.Content.(*UnlockVault); unlocking {
		return a.finishBrowserNavigation(ctx, browser.CodeApplicationBusy)
	}
	vault, item, code := a.loadBrowserLogin(ctx, vaults, params.VaultID, params.ItemID)
	if code != "" {
		return code
	}
	if ctx.Err() != nil {
		return browserRequestContextCode(ctx)
	}
	// The background timer may still be waiting for its turn on the Fyne thread.
	if a.autoLock != nil && a.autoLock.expired() {
		return browser.CodeLoginUnavailable
	}
	a.vaultSection = 0
	a.setVaultView(vault, params.VaultID)
	if !a.showItemView(item) {
		return browser.CodeLoginUnavailable
	}
	return a.finishBrowserNavigation(ctx, "")
}

// finishBrowserNavigation reveals the blocking screen on authorized busy requests
// so users can finish their work without losing it or queuing navigation.
func (a *app) finishBrowserNavigation(ctx context.Context, code string) string {
	if ctx.Err() != nil {
		return browserRequestContextCode(ctx)
	}
	if code == "" || code == browser.CodeApplicationBusy {
		a.win.Show()
		a.win.RequestFocus()
	}
	return code
}
