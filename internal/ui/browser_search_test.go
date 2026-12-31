// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

func TestBrowserSearchTOTPAvailability(t *testing.T) {
	application, vault, _, _ := newAgentUnlockTestApp(t)
	id := vault.Accounts[0].ID
	require.NoError(t, application.storage.SetVaultBrowserIntegration(id, true))
	fyne.DoAndWait(func() { application.browserGeneration = 1 })
	with := codeLoginFixture(t, "A", true)
	without := codeLoginFixture(t, "B", false)
	invalid := codeLoginFixture(t, "C", false)
	credential := testTOTPCredential()
	credential.Algorithm = "md5"
	require.NoError(t, invalid.SetTOTP(-1, credential))
	require.NoError(t, application.storage.StoreItem(vault, with))
	require.NoError(t, application.storage.StoreItem(vault, without))
	require.NoError(t, application.storage.StoreItem(vault, invalid))
	writeUnindexedCodesFixture(t, application.storage, vault, with.ID, without.ID, invalid.ID)
	for _, indexed := range []bool{false, true} {
		if indexed {
			loaded, err := application.storage.LoadVault(id, vault.Key())
			require.NoError(t, err)
			fyne.DoAndWait(func() { application.unlockedVault[id] = loaded })
		}
		result, code := application.searchBrowserForAgent(t.Context(), 1, browser.SearchParams{})
		require.Empty(t, code)
		require.Len(t, result.Logins, 3)
		require.Equal(t, indexed, result.Logins[0].HasTOTP, "search must use only persisted summaries")
		require.False(t, result.Logins[1].HasTOTP)
		require.False(t, result.Logins[2].HasTOTP)
		payload, err := browser.EncodeSearch(result)
		require.NoError(t, err)
		for _, forbidden := range []string{testTOTPCredential().Secret, "synthetic-password", "totpPeriod", "totp_period", `"totp"`, `"username"`, `"password"`} {
			require.False(t, strings.Contains(string(payload), forbidden))
		}
		current, err := application.storage.ReadVault(id, vault.Key())
		require.NoError(t, err)
		for i := range current.Accounts[0].Items {
			_, got, err := model.LoginTOTPPeriod(&current.Accounts[0].Items[i])
			require.NoError(t, err)
			require.Equal(t, indexed, got)
		}
	}
	fyne.DoAndWait(func() { application.invalidateBrowserAuthorization() })
	reply, code := application.getLoginForAgent(t.Context(), 1, browser.LoginGetParams{
		VaultID: id,
		ItemID:  with.ID,
		Mode:    browser.LoginModeCopy,
		Fields:  []string{browser.LoginFieldTOTP},
	})
	require.Equal(t, browser.CodeAuthorizationRequired, code)
	require.Empty(t, reply)
}

// TestBrowserSearchSurvivesEligibleVaultLock checks consent after a vault
// locks and reads the latest preference.
func TestBrowserSearchSurvivesEligibleVaultLock(t *testing.T) {
	application, first, second, _ := newAgentUnlockTestApp(t)
	firstID := first.Accounts[0].ID
	secondID := second.Accounts[0].ID
	item, err := model.NewLogin("Second", "", "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, application.storage.StoreItem(second, item))
	require.NoError(t, application.storage.SetVaultBrowserIntegration(firstID, true))
	fyne.DoAndWait(func() { application.unlockedVault[secondID] = second })
	consentResult := startBrowserAuthorization(t, application)
	var consent *browserConsent
	fyne.DoAndWait(func() { consent = application.browserConsent })
	require.NotNil(t, consent)
	fyne.DoAndWait(func() { consent.dialog.Confirm() })
	authorized := <-consentResult
	require.Empty(t, authorized.code)
	fyne.DoAndWait(func() { application.removeUnlockedVault(firstID) })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, code := application.searchBrowserForAgent(ctx, authorized.generation, browser.SearchParams{})
	require.Empty(t, code)
	require.Empty(t, result.Logins)
	require.Len(t, result.Vaults, 1)
	require.Equal(t, firstID, result.Vaults[0].ID)
	require.True(t, result.Vaults[0].Locked)
	require.NoError(t, application.storage.SetVaultBrowserIntegration(secondID, true))
	result, code = application.searchBrowserForAgent(ctx, authorized.generation, browser.SearchParams{})
	require.Empty(t, code)
	require.Len(t, result.Logins, 1)
	require.Len(t, result.Vaults, 2)
	require.Equal(t, item.ID, result.Logins[0].ItemID)
	fyne.DoAndWait(func() { application.unlockedVault[firstID] = first })
	result, code = application.searchBrowserForAgent(ctx, authorized.generation, browser.SearchParams{})
	require.Empty(t, code)
	require.Len(t, result.Vaults, 2)
	for _, vault := range result.Vaults {
		require.False(t, vault.Locked)
	}
	fyne.DoAndWait(func() { application.removeUnlockedVault(firstID) })
	fyne.DoAndWait(func() { application.removeUnlockedVault(secondID) })
	result, code = application.searchBrowserForAgent(ctx, authorized.generation, browser.SearchParams{})
	require.Empty(t, code)
	require.Empty(t, result.Logins)
	require.Len(t, result.Vaults, 2)
	for _, vault := range result.Vaults {
		require.True(t, vault.Locked)
	}
	fyne.DoAndWait(func() { application.unlockedVault[secondID] = second })
	result, code = application.searchBrowserForAgent(ctx, authorized.generation, browser.SearchParams{})
	require.Empty(t, code)
	require.Len(t, result.Logins, 1)
	require.Equal(t, item.ID, result.Logins[0].ItemID)
}

// TestBrowserSearchLeavesVaultFilesUntouched checks that search does not clean up vault files.
func TestBrowserSearchLeavesVaultFilesUntouched(t *testing.T) {
	application, vault, _, _ := newAgentUnlockTestApp(t)
	id := vault.Accounts[0].ID
	require.NoError(t, application.storage.SetVaultBrowserIntegration(id, true))
	root := filepath.Join(application.storage.Root(), "storage", storage.FormatVaultID(id))
	dir := filepath.Join(root, "items", storage.FormatVaultID("AAAAAAAAAAAAAAAAAAAAAA"))
	require.NoError(t, os.MkdirAll(dir, 0o700))
	obsolete := filepath.Join(dir, strings.Repeat("a", 64)+".age")
	require.NoError(t, os.WriteFile(obsolete, []byte("old version"), 0o600))
	before, err := os.ReadFile(filepath.Join(root, "vault.age"))
	require.NoError(t, err)
	fyne.DoAndWait(func() { application.browserGeneration = 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{})
	require.Empty(t, code)
	after, err := os.ReadFile(filepath.Join(root, "vault.age"))
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.FileExists(t, obsolete)
}

// TestBrowserSearchPrioritizesOriginBeforeLimits checks the ordered prefix used by Fill login.
func TestBrowserSearchPrioritizesOriginBeforeLimits(t *testing.T) {
	require.Equal(t, 100, browser.MaxLoginResults)
	require.Equal(t, 512*1024, browser.MaxResponseSize)
	application, vault, _, _ := newAgentUnlockTestApp(t)
	id := vault.Accounts[0].ID
	require.NoError(t, application.storage.SetVaultBrowserIntegration(id, true))
	var matchID string
	for i := 0; i <= browser.MaxLoginResults; i++ {
		item, err := model.NewLogin(fmt.Sprintf("Login %03d", i), "", "", model.PasswordSettings{Mode: paw.CustomPassword})
		require.NoError(t, err)
		if i == browser.MaxLoginResults {
			require.NoError(t, item.SetLoginWebsites([]string{"https://example.com"}))
			matchID = item.ID
		}
		require.NoError(t, application.storage.StoreItem(vault, item))
	}
	fyne.DoAndWait(func() { application.browserGeneration = 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	result, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{URL: "https://example.com/login"})
	require.Empty(t, code)
	payload, err := browser.EncodeSearch(result)
	require.NoError(t, err)
	response, err := browser.DecodeResponse(payload)
	require.NoError(t, err)
	require.Len(t, response.Result.Search.Logins, browser.MaxLoginResults)
	require.True(t, response.Result.Search.Truncated)
	require.Equal(t, matchID, response.Result.Search.Logins[0].ItemID)
	require.True(t, response.Result.Search.Logins[0].MatchesOrigin)
	require.False(t, response.Result.Search.Logins[1].MatchesOrigin)
	require.Equal(t, result.Logins[:browser.MaxLoginResults], response.Result.Search.Logins)

	// Force the size limit alone to cut off an unrelated login.
	result.Logins = result.Logins[:4]
	result.Logins[2].Title = strings.Repeat("x", browser.MaxResponseSize)
	payload, err = browser.EncodeSearch(result)
	require.NoError(t, err)
	require.LessOrEqual(t, len(payload), browser.MaxResponseSize)
	response, err = browser.DecodeResponse(payload)
	require.NoError(t, err)
	require.True(t, response.Result.Search.Truncated)
	require.Equal(t, result.Logins[:2], response.Result.Search.Logins)
}

// TestSummaryIconUsesStoredFavicon preserves the desktop icon and fallback behavior.
func TestSummaryIconUsesStoredFavicon(t *testing.T) {
	newAgentUnlockTestApp(t)
	item, err := model.NewLogin("Icon", "", "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Metadata.Favicon = &model.Favicon{Host: "example.com", Format: "svg", Data: []byte("icon")}
	summary, err := item.Summary()
	require.NoError(t, err)
	var name string
	var data []byte
	fyne.DoAndWait(func() {
		resource := summaryIcon(summary)
		name = resource.Name()
		data = resource.Content()
	})
	require.Equal(t, "example.com", name)
	require.Equal(t, []byte("icon"), data)
	item.Metadata.Favicon = nil
	summary, err = item.Summary()
	require.NoError(t, err)
	fyne.DoAndWait(func() { name = summaryIcon(summary).Name() })
	require.Equal(t, icons.Login.Name(), name)
}

// TestBrowserSearchChecksGenerationAndLatestPreference checks the generation
// and preference on the Fyne thread.
func TestBrowserSearchChecksGenerationAndLatestPreference(t *testing.T) {
	application, vault, _, _ := newAgentUnlockTestApp(t)
	id := vault.Accounts[0].ID
	fyne.DoAndWait(func() { application.browserGeneration = 1 })
	fyne.DoAndWait(func() { application.settings.Theme = model.ThemeDark })
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	result, code := application.searchBrowserForAgent(ctx, 2, browser.SearchParams{})
	require.Equal(t, browser.CodeAuthorizationRequired, code)
	require.Empty(t, result.Vaults)
	result, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{})
	require.Empty(t, code)
	require.Empty(t, result.Vaults)
	require.Empty(t, result.Logins)
	require.Equal(t, model.ThemeDark, result.Theme)
	fyne.DoAndWait(func() { application.attachmentBusy = true })
	_, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{})
	require.Equal(t, browser.CodeApplicationBusy, code)
	fyne.DoAndWait(func() { application.attachmentBusy = false })
	require.NoError(t, application.storage.SetVaultBrowserIntegration(id, true))
	result, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{})
	require.Empty(t, code)
	require.Empty(t, result.Logins)
	fyne.DoAndWait(func() { application.invalidateBrowserAuthorization() })
	_, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{})
	require.Equal(t, browser.CodeAuthorizationRequired, code)
}

// TestBrowserSearchContextErrorsDistinguishesTimeoutFromCancellation checks
// timeout and cancellation results.
func TestBrowserSearchContextErrorsDistinguishesTimeoutFromCancellation(t *testing.T) {
	application, _, _, _ := newAgentUnlockTestApp(t)
	fyne.DoAndWait(func() { application.browserGeneration = 1 })
	timedOut, cancelTimeout := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelTimeout()
	_, code := application.searchBrowserForAgent(timedOut, 1, browser.SearchParams{})
	require.Equal(t, browser.CodeRequestTimeout, code)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	_, code = application.searchBrowserForAgent(cancelled, 1, browser.SearchParams{})
	require.Equal(t, browser.CodeAuthorizationRequired, code)
}

// TestBrowserSearchFailsClosedOnStorageErrors checks that a storage error
// returns no results.
func TestBrowserSearchFailsClosedOnStorageErrors(t *testing.T) {
	for _, target := range []string{"vault.age", "metadata.json"} {
		t.Run(target, func(t *testing.T) {
			application, vault, _, _ := newAgentUnlockTestApp(t)
			id := vault.Accounts[0].ID
			require.NoError(t, application.storage.SetVaultBrowserIntegration(id, true))
			path := filepath.Join(application.storage.Root(), "storage", storage.FormatVaultID(id), target)
			require.NoError(t, os.WriteFile(path, []byte("invalid"), 0o600))
			fyne.DoAndWait(func() { application.browserGeneration = 1 })
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			result, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{})
			require.Equal(t, browser.CodeIntegrationUnavailable, code)
			require.Empty(t, result.Logins)
			if target == "metadata.json" {
				_, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{})
				require.Equal(t, browser.CodeAuthorizationRequired, code)
			}
		})
	}
}

// TestBrowserSearchOrdersEqualTitlesByVault checks the order of results with the same title.
func TestBrowserSearchOrdersEqualTitlesByVault(t *testing.T) {
	application, current, target, _ := newAgentUnlockTestApp(t)
	var currentIDs []string
	for _, vault := range []*model.Vault{current, target} {
		require.NoError(t, application.storage.SetVaultBrowserIntegration(vault.Accounts[0].ID, true))
		item, err := model.NewLogin("Same", "", "", model.PasswordSettings{Mode: paw.CustomPassword})
		require.NoError(t, err)
		require.NoError(t, application.storage.StoreItem(vault, item))
		if vault == current {
			currentIDs = append(currentIDs, item.ID)
			other, err := model.NewLogin("same", "", "", model.PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			require.NoError(t, application.storage.StoreItem(vault, other))
			currentIDs = append(currentIDs, other.ID)
		}
	}
	fyne.DoAndWait(func() {
		application.browserGeneration = 1
		application.unlockedVault[target.Accounts[0].ID] = target
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{})
	require.Empty(t, code)
	require.Len(t, result.Logins, 3)
	slices.Sort(currentIDs)
	require.Equal(t, current.Accounts[0].ID, result.Logins[0].VaultID)
	require.Equal(t, current.Accounts[0].ID, result.Logins[1].VaultID)
	require.Equal(t, currentIDs[0], result.Logins[0].ItemID)
	require.Equal(t, currentIDs[1], result.Logins[1].ItemID)
	require.Equal(t, target.Accounts[0].ID, result.Logins[2].VaultID)
	require.Len(t, result.Vaults, 2)
	for _, vault := range result.Vaults {
		require.False(t, vault.Locked)
	}
}

// TestBrowserSearchVaultCatalog checks metadata independently of query and filter.
func TestBrowserSearchVaultCatalog(t *testing.T) {
	application, first, second, _ := newAgentUnlockTestApp(t)
	firstID := first.Accounts[0].ID
	secondID := second.Accounts[0].ID
	require.NoError(t, application.storage.UpdateVaultIdentity(first, "Shared", model.VaultAppearance{
		Icon:  "unknown",
		Color: "blue",
	}))
	require.NoError(t, application.storage.UpdateVaultIdentity(second, "Shared", model.VaultAppearance{
		Icon:  "house",
		Color: "unknown",
	}))
	for _, id := range []string{firstID, secondID} {
		require.NoError(t, application.storage.SetVaultBrowserIntegration(id, true))
	}
	fyne.DoAndWait(func() {
		application.browserGeneration = 1
		application.unlockedVault[secondID] = second
	})
	ctx := t.Context()
	empty, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "absent"})
	require.Empty(t, code)
	require.Empty(t, empty.Logins)
	require.ElementsMatch(t, []browser.Vault{
		{
			ID:    firstID,
			Name:  "Shared",
			Icon:  "paw",
			Color: "blue",
		},
		{
			ID:    secondID,
			Name:  "Shared",
			Icon:  "house",
			Color: "none",
		},
	}, empty.Vaults)
	for i := 0; i <= browser.MaxLoginResults; i++ {
		vault := first
		if i == browser.MaxLoginResults {
			vault = second
		}
		item, err := model.NewLogin(fmt.Sprintf("Login %03d", i), "", "", model.PasswordSettings{Mode: paw.CustomPassword})
		require.NoError(t, err)
		require.NoError(t, application.storage.StoreItem(vault, item))
	}
	for _, id := range []string{"", secondID, "unavailable"} {
		result, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{
			Query:   "login",
			VaultID: id,
		})
		require.Empty(t, code)
		data, err := browser.EncodeSearch(result)
		require.NoError(t, err)
		reply, err := browser.DecodeResponse(data)
		require.NoError(t, err)
		search := reply.Result.Search
		require.Equal(t, empty.Vaults, search.Vaults)
		require.Equal(t, id == "", search.Truncated)
		switch id {
		case "":
			require.Len(t, search.Logins, browser.MaxLoginResults)
			require.Equal(t, firstID, search.Logins[browser.MaxLoginResults-1].VaultID)
		case secondID:
			require.Len(t, search.Logins, 1)
			require.Equal(t, secondID, search.Logins[0].VaultID)
		default:
			require.Empty(t, search.Logins)
		}
	}
}

// TestBrowserSearchExportsOnlyEligibleWebsites checks the wire response and stored data.
func TestBrowserSearchExportsOnlyEligibleWebsites(t *testing.T) {
	application, vault, _, _ := newAgentUnlockTestApp(t)
	id := vault.Accounts[0].ID
	require.NoError(t, application.storage.SetVaultBrowserIntegration(id, true))
	const passwordMarker = "synthetic-url-password"
	const deepLink = "HTTPS://Valid.EXAMPLE:08443/Sign%2Fin?next=%2fhome#Form"
	excluded := []string{
		"http://http-only.example/login",
		"https://user:" + passwordMarker + "@userinfo.example/login",
		"https://@empty-userinfo.example/",
		"ftp://example.com/login",
		"/relative/login",
		"//scheme-relative.example/login",
		"https:opaque.example",
		"https:///missing-host",
		"https://invalid..example",
		"https://invalid-port.example:bad",
		"https://out-of-range.example:65536",
		"https://%65xample.com",
		"https://127.1",
		`https://example.com/back\slash`,
		"https://example.com/raw space",
		"https://example.com/#\n",
		"https://example.com/?q=%zz",
	}
	eligible := []string{deepLink, "https://another.example/path", deepLink}
	mixed, err := model.NewLogin("Mixed destinations", "mixed", "mixed-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	mixed.Scope = &cxf.CredentialScope{
		URLs:        slices.Concat(eligible[:1], excluded, eligible[1:]),
		AndroidApps: []cxf.AndroidAppID{},
	}
	require.NoError(t, application.storage.StoreItem(vault, mixed))
	invalid, err := model.NewLogin("Excluded destinations", "copy-user", "copy-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	invalid.Scope = &cxf.CredentialScope{
		URLs:        excluded,
		AndroidApps: []cxf.AndroidAppID{},
	}
	require.NoError(t, application.storage.StoreItem(vault, invalid))
	fyne.DoAndWait(func() { application.browserGeneration = 1 })

	invalidOnly, code := application.searchBrowserForAgent(t.Context(), 1, browser.SearchParams{Query: "Excluded destinations"})
	require.Empty(t, code)
	require.Len(t, invalidOnly.Logins, 1)
	require.Equal(t, invalid.ID, invalidOnly.Logins[0].ItemID)
	require.Equal(t, []string{}, invalidOnly.Logins[0].URLs)

	for _, pageURL := range []string{
		"",
		"https://http-only.example/login",
		"https://userinfo.example/login",
		"https://empty-userinfo.example/",
		"https://valid.example:8443/current-page",
	} {
		result, code := application.searchBrowserForAgent(t.Context(), 1, browser.SearchParams{URL: pageURL})
		require.Empty(t, code, pageURL)
		payload, err := browser.EncodeSearch(result)
		require.NoError(t, err)
		require.NotContains(t, string(payload), passwordMarker)
		require.Contains(t, string(payload), `"urls":[]`)
		require.NotContains(t, string(payload), `"urls":null`)
		for _, website := range excluded {
			encoded, err := json.Marshal(website)
			require.NoError(t, err)
			require.NotContains(t, string(payload), string(encoded))
		}
		reply, err := browser.DecodeResponse(payload)
		require.NoError(t, err)
		logins := reply.Result.Search.Logins
		require.Len(t, logins, 2)
		matches := pageURL == "https://valid.example:8443/current-page"
		require.Equal(t, matches, logins[0].ItemID == mixed.ID)
		for _, login := range logins {
			if login.ItemID == mixed.ID {
				require.Equal(t, eligible, login.URLs)
				require.Equal(t, matches, login.MatchesOrigin, pageURL)
			} else {
				require.Equal(t, invalid.ID, login.ItemID)
				require.Equal(t, []string{}, login.URLs)
				require.False(t, login.MatchesOrigin, pageURL)
			}
		}
	}

	copyResult, code := application.getLoginForAgent(t.Context(), 1, browser.LoginGetParams{
		VaultID: id,
		ItemID:  invalid.ID,
		Mode:    browser.LoginModeCopy,
		Fields:  []string{browser.LoginFieldPassword},
	})
	require.Empty(t, code)
	require.Equal(t, "copy-password", copyResult.Password)
	stored, err := application.storage.ReadVault(id, vault.Key())
	require.NoError(t, err)
	for _, original := range []*model.Item{mixed, invalid} {
		summary, err := stored.FindItem(original.Title, model.LoginItemType)
		require.NoError(t, err)
		require.Equal(t, original.Scope.URLs, summary.Scope.URLs)
		loaded, err := application.storage.LoadItem(stored, original.ID)
		require.NoError(t, err)
		require.Equal(t, original, loaded)
	}
}

// TestBrowserSearchReadsCurrentSummaries checks filters, order, and CLI edits.
func TestBrowserSearchReadsCurrentSummaries(t *testing.T) {
	application, vault, locked, _ := newAgentUnlockTestApp(t)
	id := vault.Accounts[0].ID
	require.NoError(t, application.storage.SetVaultBrowserIntegration(id, true))
	require.NoError(t, application.storage.SetVaultBrowserIntegration(locked.Accounts[0].ID, true))
	lockedItem, err := model.NewLogin("Locked", "locked-user", "locked-secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, application.storage.StoreItem(locked, lockedItem))
	// Searching must still succeed when the locked vault's contents cannot be read.
	lockedPath := filepath.Join(application.storage.Root(), "storage", storage.FormatVaultID(locked.Accounts[0].ID), "vault.age")
	require.NoError(t, os.WriteFile(lockedPath, []byte("invalid"), 0o600))
	external, err := application.storage.ReadVault(id, vault.Key())
	require.NoError(t, err)
	const username = "display"
	first, err := model.NewLogin("Zulu", username, "private-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	subtitle := "Presentation label"
	first.Subtitle = &subtitle
	first.Scope = &cxf.CredentialScope{
		URLs:        []string{"https://other.example/path", "https://example.com/unchanged", "https://example.com/second"},
		AndroidApps: []cxf.AndroidAppID{},
	}
	first.Tags = []string{"Work"}
	first.Extensions = append(first.Extensions, jsontext.Value(`{"name":"example.com/private","secret":"extension-secret"}`))
	first.Metadata.Favicon = &model.Favicon{Format: "svg", Data: []byte("icon")}
	require.NoError(t, application.storage.StoreItem(external, first))
	second, err := model.NewLogin("Alpha", "else", "other-secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, application.storage.StoreItem(external, second))
	note, err := model.NewNote("Hidden note", "private note")
	require.NoError(t, err)
	require.NoError(t, application.storage.StoreItem(external, note))
	fyne.DoAndWait(func() { application.browserGeneration = 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{URL: "https://example.com/login"})
	require.Empty(t, code)
	require.Len(t, result.Vaults, 2)
	require.Len(t, result.Logins, 2)
	require.Equal(t, first.ID, result.Logins[0].ItemID)
	require.True(t, result.Logins[0].MatchesOrigin)
	require.Equal(t, first.Scope.URLs, result.Logins[0].URLs)
	require.Equal(t, username, result.Logins[0].Subtitle)
	require.Equal(t, []byte("icon"), result.Logins[0].Favicon.Data)
	require.Equal(t, second.ID, result.Logins[1].ItemID)
	payload, err := browser.EncodeSearch(result)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "private-password")
	require.NotContains(t, string(payload), "other-secret")
	require.NotContains(t, string(payload), "locked-user")
	require.NotContains(t, string(payload), "locked-secret")
	require.NotContains(t, string(payload), lockedItem.ID)
	require.NotContains(t, string(payload), "private note")
	require.NotContains(t, string(payload), "extension-secret")
	require.NotContains(t, string(payload), "credentials")
	require.NotContains(t, string(payload), "extensions")
	var document map[string]any
	require.NoError(t, json.Unmarshal(payload, &document))
	filtered, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{VaultID: locked.Accounts[0].ID})
	require.Empty(t, code)
	require.Equal(t, result.Vaults, filtered.Vaults)
	require.Empty(t, filtered.Logins)
	filtered, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "DISPLAY"})
	require.Empty(t, code)
	require.Len(t, filtered.Logins, 1)
	require.Equal(t, first.ID, filtered.Logins[0].ItemID)
	filtered, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "PRESENTATION"})
	require.Empty(t, code)
	require.Empty(t, filtered.Logins)
	filtered, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "zULu"})
	require.Empty(t, code)
	require.Len(t, filtered.Logins, 1)
	require.Equal(t, first.ID, filtered.Logins[0].ItemID)
	for _, pageURL := range []string{"", "invalid", "http://example.com", "file:///example.com"} {
		unmatched, searchCode := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{URL: pageURL})
		require.Empty(t, searchCode)
		require.Len(t, unmatched.Logins, 2)
		require.Equal(t, second.ID, unmatched.Logins[0].ItemID)
		for _, login := range unmatched.Logins {
			require.False(t, login.MatchesOrigin)
		}
	}
	result, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "wOrK", URL: "http://example.com"})
	require.Empty(t, code)
	require.Len(t, result.Logins, 1)
	require.False(t, result.Logins[0].MatchesOrigin)
	for _, icon := range []*model.Favicon{
		{Format: "gif", Data: []byte("icon")},
		{Format: "png", Data: make([]byte, browser.MaxFaviconSize+1)},
	} {
		first.Metadata.Favicon = icon
		require.NoError(t, application.storage.StoreItem(external, first))
		result, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "work"})
		require.Empty(t, code)
		require.Len(t, result.Logins, 1)
		require.Nil(t, result.Logins[0].Favicon)
	}
	first.Title = "Changed"
	require.NoError(t, application.storage.StoreItem(external, first))
	result, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "changed"})
	require.Empty(t, code)
	require.Len(t, result.Logins, 1)
	require.Equal(t, "Changed", result.Logins[0].Title)
	require.NoError(t, application.storage.DeleteItem(external, first.ID))
	result, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "changed"})
	require.Empty(t, code)
	require.Empty(t, result.Logins)
	require.NoError(t, application.storage.SetVaultBrowserIntegration(id, false))
	result, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{})
	require.Empty(t, code)
	require.Empty(t, result.Logins)
	require.Len(t, result.Vaults, 1)
	require.Equal(t, locked.Accounts[0].ID, result.Vaults[0].ID)
	require.True(t, result.Vaults[0].Locked)
	require.NoError(t, application.storage.SetVaultBrowserIntegration(locked.Accounts[0].ID, false))
	result, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{})
	require.Empty(t, code)
	require.Empty(t, result.Vaults)
	require.Empty(t, result.Logins)
}
