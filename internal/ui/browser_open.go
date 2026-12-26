// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"

	"fyne.io/fyne/v2"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/model"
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
	vault, item, code := a.prepareBrowserLogin(ctx, generation, params.VaultID, params.ItemID)
	if code != "" {
		return a.finishBrowserNavigation(ctx, code)
	}
	a.vaultSection = 0
	a.setVaultView(vault, params.VaultID)
	if !a.showItemView(item) {
		return browser.CodeLoginUnavailable
	}
	return a.finishBrowserNavigation(ctx, "")
}

// addLoginWebsiteForAgent waits only for the editor to open on the Fyne thread.
func (a *app) addLoginWebsiteForAgent(ctx context.Context, generation uint64, params browser.LoginAddWebsiteParams) string {
	done := make(chan string, 1)
	fyne.Do(func() {
		done <- a.addBrowserLoginWebsite(ctx, generation, params)
	})
	select {
	case code := <-done:
		return code
	case <-ctx.Done():
		return browserRequestContextCode(ctx)
	}
}

// addBrowserLoginWebsite proposes the validated origin without saving the login.
func (a *app) addBrowserLoginWebsite(ctx context.Context, generation uint64, params browser.LoginAddWebsiteParams) string {
	vault, item, code := a.prepareBrowserLogin(ctx, generation, params.VaultID, params.ItemID)
	if code != "" {
		return a.finishBrowserNavigation(ctx, code)
	}
	if item.Scope != nil && model.LoginWebsitesMatchOrigin(item.Scope.URLs, params.URL) {
		return browser.CodeWebsiteAlreadyAssociated
	}
	editor, cancel, err := a.buildLoginEditor(item, false, vault)
	if err != nil {
		return browser.CodeLoginUnavailable
	}
	entry := editor.proposeWebsite(params.URL)
	if ctx.Err() != nil {
		cancel()
		return browserRequestContextCode(ctx)
	}
	if a.autoLock != nil && a.autoLock.expired() {
		cancel()
		return browser.CodeLoginUnavailable
	}
	a.vaultSection = 0
	a.setVaultView(vault, params.VaultID)
	a.detailCancel = cancel
	a.win.SetContent(editor.View)
	if a.win.Content() != editor.View {
		a.closeItemDetail()
		return browser.CodeLoginUnavailable
	}
	editor.focusWebsite(a.win.Canvas(), entry)
	return a.finishBrowserNavigation(ctx, "")
}

// prepareBrowserLogin checks navigation availability and reloads the exact saved
// login before either operation replaces the active screen.
func (a *app) prepareBrowserLogin(ctx context.Context, generation uint64, vaultID, itemID string) (*model.Vault, *model.Item, string) {
	vaults, code := a.browserRequestState(ctx, generation)
	if code != "" {
		return nil, nil, code
	}
	// A secondary screen can retain the underlying detail's cleanup handlers.
	// Only the normal detail itself and the main vault sections are replaceable.
	content := a.win.Content()
	if a.main == nil || a.vault == nil || a.settingsVaultID != "" ||
		(content != a.main && (a.currentDetail == nil || content != a.currentDetail)) {
		return nil, nil, browser.CodeApplicationBusy
	}
	if _, unlocking := a.main.Content.(*UnlockVault); unlocking {
		return nil, nil, browser.CodeApplicationBusy
	}
	vault, item, code := a.loadBrowserLogin(ctx, vaults, vaultID, itemID)
	if code != "" {
		return nil, nil, code
	}
	if ctx.Err() != nil {
		return nil, nil, browserRequestContextCode(ctx)
	}
	// The background timer may still be waiting for its turn on the Fyne thread.
	if a.autoLock != nil && a.autoLock.expired() {
		return nil, nil, browser.CodeLoginUnavailable
	}
	return vault, item, ""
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
