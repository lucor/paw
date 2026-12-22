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
		return code
	}
	// Editors and setup forms replace the main scroll. The password form
	// lives inside it and must remain intact throughout an unlock.
	if a.main == nil || a.win.Content() != a.main || a.settingsVaultID != "" {
		return browser.CodeApplicationBusy
	}
	unlock, unlocking := a.main.Content.(*UnlockVault)
	// The password field is disabled while Paw is checking the password.
	if unlocking && (unlock.info.ID != id || unlock.password.Disabled()) {
		return browser.CodeApplicationBusy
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
		a.win.Show()
		a.win.RequestFocus()
		return ""
	}
	return browser.CodeVaultUnavailable
}
