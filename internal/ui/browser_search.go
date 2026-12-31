// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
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
		return browser.SearchResult{}, browserRequestContextCode(ctx)
	}
}

// searchBrowser reads enabled vault metadata and unlocked login summaries on
// the Fyne thread. Display metadata may contain sensitive text, including
// usernames in subtitles. Summaries omit dedicated password and OTP value fields.
// Explicit credential retrieval uses login.get. Search exports only eligible
// HTTPS websites in stored order. A matching origin affects result ordering only.
func (a *app) searchBrowser(ctx context.Context, generation uint64, params browser.SearchParams) (browser.SearchResult, string) {
	result := browser.SearchResult{
		Vaults: []browser.Vault{},
		Logins: []browser.Login{},
		Theme:  a.settings.Theme,
	}
	vaults, code := a.browserRequestState(ctx, generation)
	if code != "" {
		return browser.SearchResult{}, code
	}
	sortNames := make(map[string]string, len(vaults))
	for _, info := range vaults {
		if ctx.Err() != nil {
			return browser.SearchResult{}, browserRequestContextCode(ctx)
		}
		if !info.BrowserIntegrationEnabled {
			continue
		}
		unlocked := a.unlockedVault[info.ID]
		appearance := model.NormalizeVaultAppearance(info.Appearance)
		result.Vaults = append(result.Vaults, browser.Vault{
			ID:     info.ID,
			Name:   info.Name,
			Icon:   appearance.Icon,
			Color:  appearance.Color,
			Locked: unlocked == nil,
		})
		if unlocked == nil || (params.VaultID != "" && info.ID != params.VaultID) {
			continue
		}
		sortNames[info.ID] = strings.ToLower(info.Name)
		vault, err := a.storage.ReadVault(info.ID, unlocked.Key())
		if err != nil {
			return browser.SearchResult{}, browser.CodeIntegrationUnavailable
		}
		if ctx.Err() != nil {
			return browser.SearchResult{}, browserRequestContextCode(ctx)
		}
		items, err := vault.FilterItems(params.Query, model.LoginItemType)
		if err != nil {
			return browser.SearchResult{}, browser.CodeIntegrationUnavailable
		}
		for i := range items {
			if ctx.Err() != nil {
				return browser.SearchResult{}, browserRequestContextCode(ctx)
			}
			item := &items[i]
			metadata, err := model.SummaryMetadata(item)
			if err != nil {
				return browser.SearchResult{}, browser.CodeIntegrationUnavailable
			}
			login := browser.Login{
				VaultID: info.ID,
				ItemID:  item.ID,
				Title:   item.Title,
				URLs:    []string{},
			}
			period, _, err := model.LoginTOTPPeriod(item)
			if err != nil {
				return browser.SearchResult{}, browser.CodeIntegrationUnavailable
			}
			login.HasTOTP = period > 0
			if item.Subtitle != nil {
				login.Subtitle = *item.Subtitle
			}
			if item.Scope != nil {
				for _, website := range item.Scope.URLs {
					if model.LoginWebsiteCanExport(website) {
						login.URLs = append(login.URLs, website)
					}
				}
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
	sort.Slice(result.Logins, func(i, j int) bool {
		left, right := result.Logins[i], result.Logins[j]
		if left.MatchesOrigin != right.MatchesOrigin {
			return left.MatchesOrigin
		}
		if x, y := strings.ToLower(left.Title), strings.ToLower(right.Title); x != y {
			return x < y
		}
		if x, y := sortNames[left.VaultID], sortNames[right.VaultID]; x != y {
			return x < y
		}
		if left.VaultID != right.VaultID {
			return left.VaultID < right.VaultID
		}
		return left.ItemID < right.ItemID
	})
	return result, ""
}
