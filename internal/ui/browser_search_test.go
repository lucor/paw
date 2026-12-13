// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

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
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/cli"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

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
	require.True(t, result.HasLockedVaults)
	require.NoError(t, application.storage.SetVaultBrowserIntegration(secondID, true))
	result, code = application.searchBrowserForAgent(ctx, authorized.generation, browser.SearchParams{})
	require.Empty(t, code)
	require.Len(t, result.Logins, 1)
	require.Equal(t, item.ID, result.Logins[0].ItemID)
	fyne.DoAndWait(func() { application.removeUnlockedVault(secondID) })
	_, code = application.searchBrowserForAgent(ctx, authorized.generation, browser.SearchParams{})
	require.Equal(t, browser.CodeAuthorizationRequired, code)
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

// TestBrowserSearchObservesCLIChanges checks that search sees CLI edits after
// the GUI loads a vault.
func TestBrowserSearchObservesCLIChanges(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	store := newShortSocketTestStorage(t)
	vault := test.CreateVault(t, store, "Personal")
	require.NoError(t, store.SetVaultBrowserIntegration(vault.Accounts[0].ID, true))
	server := agent.NewGUI(agent.GUICallbacks{})
	t.Cleanup(func() { _ = server.Close() })
	startTestAgentServer(t, store.SocketPawPath(), server)
	client, err := agent.NewClient(store.SocketPawPath())
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	session, err := client.Unlock(vault.Accounts[0].ID, vault.Key(), 0)
	require.NoError(t, err)
	var application *app
	var window fyne.Window
	fyne.DoAndWait(func() {
		window = driver.NewWindow("Paw")
		application = &app{
			win:               window,
			main:              container.NewVScroll(widget.NewLabel("Vault")),
			settings:          model.NewDefaultSettings(),
			storage:           store,
			unlockedVault:     map[string]*model.Vault{vault.Accounts[0].ID: vault},
			browserGeneration: 1,
		}
		window.SetContent(application.main)
	})
	t.Cleanup(func() { fyne.DoAndWait(window.Close) })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	require.NoError(t, cli.Run([]string{"paw", "cli", "add", "--session", session, "login", "--generate-password", "--username", "alice", "--url", "https://example.com", "Personal", "Before"}, store))
	result, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "before"})
	require.Empty(t, code)
	require.Len(t, result.Logins, 1)
	require.NoError(t, cli.Run([]string{"paw", "cli", "edit", "--session", session, "--name", "After", "Personal/login/Before"}, store))
	result, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "after"})
	require.Empty(t, code)
	require.Len(t, result.Logins, 1)
	require.Equal(t, "After", result.Logins[0].Title)
	require.NoError(t, cli.Run([]string{"paw", "cli", "rm", "--session", session, "--yes", "Personal/login/After"}, store))
	result, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "after"})
	require.Empty(t, code)
	require.Empty(t, result.Logins)
}

// TestBrowserSearchPrioritizesOriginBeforeCountLimit checks that matching origins come first.
func TestBrowserSearchPrioritizesOriginBeforeCountLimit(t *testing.T) {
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
	_, code := application.searchBrowserForAgent(ctx, 2, browser.SearchParams{})
	require.Equal(t, browser.CodeAuthorizationRequired, code)
	result, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{})
	require.Empty(t, code)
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
	require.Equal(t, "Current", result.Logins[0].VaultName)
	require.Equal(t, "Current", result.Logins[1].VaultName)
	require.Equal(t, currentIDs[0], result.Logins[0].ItemID)
	require.Equal(t, currentIDs[1], result.Logins[1].ItemID)
	require.Equal(t, "Target", result.Logins[2].VaultName)
	require.False(t, result.HasLockedVaults)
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
	require.True(t, result.HasLockedVaults)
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
	require.NotContains(t, string(payload), locked.Accounts[0].ID)
	require.NotContains(t, string(payload), "private note")
	require.NotContains(t, string(payload), "extension-secret")
	require.NotContains(t, string(payload), "credentials")
	require.NotContains(t, string(payload), "extensions")
	var document map[string]any
	require.NoError(t, json.Unmarshal(payload, &document))
	filtered, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "DISPLAY"})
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
	require.True(t, result.HasLockedVaults)
}
