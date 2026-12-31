// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"time"

	"fyne.io/fyne/v2"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/model"
)

// browserGetReply holds a credential result or protocol error code.
type browserGetReply struct {
	result browser.LoginGetResult
	code   string
}

// getLoginForAgent sends a credential request to the Fyne thread and waits for its result.
func (a *app) getLoginForAgent(ctx context.Context, generation uint64, params browser.LoginGetParams) (browser.LoginGetResult, string) {
	done := make(chan browserGetReply, 1)
	fyne.Do(func() {
		result, code := a.getLogin(ctx, generation, params)
		done <- browserGetReply{result: result, code: code}
	})
	select {
	case reply := <-done:
		return reply.result, reply.code
	case <-ctx.Done():
		return browser.LoginGetResult{}, browserRequestContextCode(ctx)
	}
}

// getLogin reads a saved login after checking consent and origin.
// It loads current data because search results may be stale. The extension
// checks the page before filling credentials, but that cannot protect against
// a compromised extension with valid consent.
func (a *app) getLogin(ctx context.Context, generation uint64, params browser.LoginGetParams) (browser.LoginGetResult, string) {
	vaults, code := a.browserRequestState(ctx, generation)
	if code != "" {
		return browser.LoginGetResult{}, code
	}
	_, item, code := a.loadBrowserLogin(ctx, vaults, params.VaultID, params.ItemID)
	if code != "" {
		return browser.LoginGetResult{}, code
	}
	// Search matches can become stale, so fill checks the loaded item's websites again.
	if params.Mode == browser.LoginModeFill && (item.Scope == nil || !model.LoginWebsitesMatchOrigin(item.Scope.URLs, params.URL)) {
		return browser.LoginGetResult{}, browser.CodeOriginMismatch
	}
	if ctx.Err() != nil {
		return browser.LoginGetResult{}, browserRequestContextCode(ctx)
	}
	credentials, err := model.DecodeCredentials(item.Credentials)
	if ctx.Err() != nil {
		return browser.LoginGetResult{}, browserRequestContextCode(ctx)
	}
	if err != nil {
		return browser.LoginGetResult{}, browser.CodeLoginUnavailable
	}
	result := browser.LoginGetResult{}
	// Copy only requested, non-empty fields so other credential data cannot enter the reply.
	for _, field := range params.Fields {
		switch field {
		case browser.LoginFieldUsername:
			if credentials.BasicAuth != nil && credentials.BasicAuth.Username != nil && credentials.BasicAuth.Username.Value != "" {
				result.Username = credentials.BasicAuth.Username.Value
			}
		case browser.LoginFieldPassword:
			if credentials.BasicAuth != nil && credentials.BasicAuth.Password != nil && credentials.BasicAuth.Password.Value != "" {
				result.Password = credentials.BasicAuth.Password.Value
			}
		case browser.LoginFieldTOTP:
			if credentials.TOTP != nil {
				if code, err := model.GenerateTOTPCode(*credentials.TOTP, time.Now()); err == nil {
					result.TOTP = code
				}
			}
		}
	}
	if ctx.Err() != nil {
		return browser.LoginGetResult{}, browserRequestContextCode(ctx)
	}
	if result.Username == "" && result.Password == "" && result.TOTP == "" {
		return browser.LoginGetResult{}, browser.CodeCredentialUnavailable
	}
	return result, ""
}

// loadBrowserLogin reads the current saved login in the requested eligible vault.
// Only credential retrieval for Fill depends on the page origin.
func (a *app) loadBrowserLogin(ctx context.Context, vaults []model.VaultInfo, vaultID, itemID string) (*model.Vault, *model.Item, string) {
	vault, code := a.loadBrowserVault(ctx, vaults, vaultID)
	if code == browser.CodeVaultUnavailable {
		code = browser.CodeLoginUnavailable
	}
	if code != "" {
		return nil, nil, code
	}
	// LoadItem checks membership, exact ID, and the saved state hash.
	item, err := a.storage.LoadItem(vault, itemID)
	if ctx.Err() != nil {
		return nil, nil, browserRequestContextCode(ctx)
	}
	if err != nil || item.Metadata.Type != model.LoginItemType {
		return nil, nil, browser.CodeLoginUnavailable
	}
	return vault, item, ""
}

// loadBrowserVault reloads only the requested browser-enabled, unlocked vault.
func (a *app) loadBrowserVault(ctx context.Context, vaults []model.VaultInfo, vaultID string) (*model.Vault, string) {
	var target *model.VaultInfo
	for i := range vaults {
		if vaults[i].ID == vaultID {
			target = &vaults[i]
			break
		}
	}
	if target == nil || !target.BrowserIntegrationEnabled || a.unlockedVault[vaultID] == nil {
		return nil, browser.CodeVaultUnavailable
	}
	// Cancellation is checked before decoding credentials so a timed out request
	// cannot continue into secret handling on the Fyne thread.
	if ctx.Err() != nil {
		return nil, browserRequestContextCode(ctx)
	}
	unlocked := a.unlockedVault[vaultID]
	vault, err := a.storage.ReadVault(vaultID, unlocked.Key())
	if ctx.Err() != nil {
		return nil, browserRequestContextCode(ctx)
	}
	if err != nil {
		return nil, browser.CodeVaultUnavailable
	}
	return vault, ""
}
