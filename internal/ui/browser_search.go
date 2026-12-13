// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"errors"
	"sort"
	"strings"

	"fyne.io/fyne/v2"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/model"
)

// browserSearchReply holds a search result or error code for the agent.
type browserSearchReply struct {
	result browser.SearchResult
	code   string
}

// searchBrowserForAgent sends the search to the Fyne thread and waits for a
// result or context cancellation.
func (a *app) searchBrowserForAgent(ctx context.Context, generation uint64, params browser.SearchParams) (browser.SearchResult, string) {
	done := make(chan browserSearchReply, 1)
	fyne.Do(func() {
		result, code := a.searchBrowser(ctx, generation, params)
		done <- browserSearchReply{result: result, code: code}
	})
	select {
	case reply := <-done:
		return reply.result, reply.code
	case <-ctx.Done():
		return browser.SearchResult{}, browserSearchContextCode(ctx)
	}
}

// browserSearchContextCode returns a browser error code for timeout or cancellation.
func browserSearchContextCode(ctx context.Context) string {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return browser.CodeRequestTimeout
	}
	return browser.CodeAuthorizationRequired
}

// searchBrowser reads current vault summaries on the Fyne thread. It returns
// summary fields only, never credentials. Subtitle is display text and may not
// be the actual username. A matching origin changes result order; it does not
// enable autofill.
func (a *app) searchBrowser(ctx context.Context, generation uint64, params browser.SearchParams) (browser.SearchResult, string) {
	result := browser.SearchResult{Logins: []browser.Login{}, Theme: a.settings.Theme}
	if a.browserStopped || generation == 0 || generation != a.browserGeneration {
		return browser.SearchResult{}, browser.CodeAuthorizationRequired
	}
	if ctx.Err() != nil {
		return browser.SearchResult{}, browserSearchContextCode(ctx)
	}
	if a.browserConsent != nil || a.browserOperationBusy() {
		return browser.SearchResult{}, browser.CodeApplicationBusy
	}
	vaults, err := a.storage.Vaults()
	if err != nil {
		a.invalidateBrowserAuthorization()
		return browser.SearchResult{}, browser.CodeIntegrationUnavailable
	}
	available := false
	for _, info := range vaults {
		if ctx.Err() != nil {
			return browser.SearchResult{}, browserSearchContextCode(ctx)
		}
		unlocked := a.unlockedVault[info.ID]
		if unlocked != nil {
			available = true
		}
		if !info.BrowserIntegrationEnabled {
			continue
		}
		if unlocked == nil {
			result.HasLockedVaults = true
			continue
		}
		vault, err := a.storage.ReadVault(info.ID, unlocked.Key())
		if err != nil {
			return browser.SearchResult{}, browser.CodeIntegrationUnavailable
		}
		if ctx.Err() != nil {
			return browser.SearchResult{}, browserSearchContextCode(ctx)
		}
		items, err := vault.FilterItems(params.Query, model.LoginItemType)
		if err != nil {
			return browser.SearchResult{}, browser.CodeIntegrationUnavailable
		}
		for i := range items {
			if ctx.Err() != nil {
				return browser.SearchResult{}, browserSearchContextCode(ctx)
			}
			item := &items[i]
			metadata, err := model.SummaryMetadata(item)
			if err != nil {
				return browser.SearchResult{}, browser.CodeIntegrationUnavailable
			}
			login := browser.Login{
				VaultID:   info.ID,
				ItemID:    item.ID,
				VaultName: info.Name,
				Title:     item.Title,
				URLs:      []string{},
			}
			if item.Subtitle != nil {
				login.Subtitle = *item.Subtitle
			}
			if item.Scope != nil {
				login.URLs = append(login.URLs, item.Scope.URLs...)
			}
			login.MatchesOrigin = model.LoginWebsitesMatchOrigin(login.URLs, params.URL)
			icon := metadata.Favicon
			if icon != nil && (icon.Format == "png" || icon.Format == "svg") && len(icon.Data) > 0 && len(icon.Data) <= browser.MaxFaviconSize {
				login.Favicon = &browser.Favicon{
					Format: icon.Format,
					Data:   icon.Data,
				}
			}
			result.Logins = append(result.Logins, login)
		}
	}
	if !available {
		a.invalidateBrowserAuthorization()
		return browser.SearchResult{}, browser.CodeAuthorizationRequired
	}
	sort.Slice(result.Logins, func(i, j int) bool {
		left, right := result.Logins[i], result.Logins[j]
		if left.MatchesOrigin != right.MatchesOrigin {
			return left.MatchesOrigin
		}
		if x, y := strings.ToLower(left.Title), strings.ToLower(right.Title); x != y {
			return x < y
		}
		if x, y := strings.ToLower(left.VaultName), strings.ToLower(right.VaultName); x != y {
			return x < y
		}
		if left.VaultID != right.VaultID {
			return left.VaultID < right.VaultID
		}
		return left.ItemID < right.ItemID
	})
	return result, ""
}
