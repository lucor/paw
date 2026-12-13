// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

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
	var target *model.VaultInfo
	for i := range vaults {
		if vaults[i].ID == params.VaultID {
			target = &vaults[i]
			break
		}
	}
	if target == nil || !target.BrowserIntegrationEnabled || a.unlockedVault[params.VaultID] == nil {
		return browser.LoginGetResult{}, browser.CodeLoginUnavailable
	}
	// Cancellation is checked before decoding credentials so a timed out request
	// cannot continue into secret handling on the Fyne thread.
	if ctx.Err() != nil {
		return browser.LoginGetResult{}, browserRequestContextCode(ctx)
	}
	unlocked := a.unlockedVault[params.VaultID]
	vault, err := a.storage.ReadVault(params.VaultID, unlocked.Key())
	if ctx.Err() != nil {
		return browser.LoginGetResult{}, browserRequestContextCode(ctx)
	}
	if err != nil {
		return browser.LoginGetResult{}, browser.CodeLoginUnavailable
	}
	// LoadItem checks membership, exact ID, and the saved state hash.
	item, err := a.storage.LoadItem(vault, params.ItemID)
	if ctx.Err() != nil {
		return browser.LoginGetResult{}, browserRequestContextCode(ctx)
	}
	if err != nil || item.Metadata.Type != model.LoginItemType {
		return browser.LoginGetResult{}, browser.CodeLoginUnavailable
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
