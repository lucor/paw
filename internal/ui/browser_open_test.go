// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/test"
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
	require.Equal(t, []string{"show", "focus", "show", "focus"}, events)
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
	var events []string
	fyne.DoAndWait(func() {
		unchanged = window.Content() == editor
		events = a.win.(*agentUnlockTestWindow).events
	})
	require.True(t, unchanged)
	require.Equal(t, []string{"show", "focus", "show", "focus", "show", "focus"}, events)
}

// TestBrowserLoginNew exercises cross-vault drafts, discard and explicit Save.
func TestBrowserLoginNew(t *testing.T) {
	a, current, target, window := newAgentUnlockTestApp(t)
	id := target.Accounts[0].ID
	require.NoError(t, a.storage.SetVaultBrowserIntegration(id, true))
	fyne.DoAndWait(func() {
		a.browserGeneration = 1
		a.unlockedVault[id] = target
		a.setVaultView(current, current.Accounts[0].ID)
	})
	params := browser.LoginNewParams{
		VaultID: id,
		Title:   "Sign in to Example",
		URL:     "https://example.org:8443",
	}
	// checkDraft reads the visible form and reopens storage independently.
	checkDraft := func(focus string) {
		t.Helper()
		require.Empty(t, a.newLoginForAgent(t.Context(), 1, params))
		require.Contains(t, test.WindowText(t, window), "New login")
		form := test.FindForm(t, test.WindowContent(t, window))
		title := test.FindFormEntry(t, form, "Title")
		username := test.FindFormEntry(t, form, "Username")
		wantFocus := test.FindFormEntry(t, form, focus)
		websites := functionalWebsiteEntries(t, window)
		require.Len(t, websites, 1)
		var focused bool
		var values, events []string
		fyne.DoAndWait(func() {
			focused = a.vaultID == id && window.Canvas().Focused() == wantFocus
			values = []string{title.Text, username.Text, websites[0].Text}
			events = a.win.(*agentUnlockTestWindow).events
			a.win.(*agentUnlockTestWindow).events = nil
		})
		require.True(t, focused)
		require.Equal(t, []string{params.Title, "", params.URL}, values)
		require.Equal(t, []string{"show", "focus"}, events)
		fresh, err := a.storage.ReadVault(id, target.Key())
		require.NoError(t, err)
		require.Empty(t, fresh.Accounts[0].Items)
	}
	checkDraft("Username")
	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Back"))
	test.TapUI(t, test.FindButton(t, test.TopOverlay(t, window), "Discard"))
	params.Title = ""
	params.URL = ""
	checkDraft("Title")
	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Back"))
	require.Same(t, a.main, test.WindowContent(t, window))
	params.URL = "https://example.org"
	checkDraft("Title")
	content := test.WindowContent(t, window)
	test.SetFormEntry(t, test.FindForm(t, content), "Title", "Edited title")
	test.TapUI(t, test.FindButton(t, content, "Save"))
	fresh, err := a.storage.ReadVault(id, target.Key())
	require.NoError(t, err)
	summary, err := fresh.FindItem("Edited title", model.LoginItemType)
	require.NoError(t, err)
	saved := loadFunctionalItem(t, a.storage, target, summary.ID)
	require.Equal(t, []string{params.URL}, saved.Scope.URLs)
	require.Nil(t, saved.Metadata.Favicon)
}

// TestBrowserLoginNewFavicon saves a downloaded logo without focusing the website.
func TestBrowserLoginNewFavicon(t *testing.T) {
	logo := darkFaviconFixture()
	// serveIcon provides both discovery and image responses on the same origin.
	serveIcon := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head><link rel="icon" href="/icon.png"></head></html>`))
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(logo.Data)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(serveIcon))
	defer server.Close()
	// The production downloader uses the default transport. Trust this test
	// server only for the duration of this non-parallel test.
	previous := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport
	defer func() { http.DefaultTransport = previous }()

	a, current, target, window := newAgentUnlockTestApp(t)
	id := target.Accounts[0].ID
	require.NoError(t, a.storage.SetVaultBrowserIntegration(id, true))
	fyne.DoAndWait(func() {
		a.settings.FaviconDownloader.Disabled = false
		a.browserGeneration = 1
		a.unlockedVault[id] = target
		a.setVaultView(current, current.Accounts[0].ID)
	})
	params := browser.LoginNewParams{
		VaultID: id,
		Title:   "Example",
		URL:     server.URL,
	}
	require.Empty(t, a.newLoginForAgent(t.Context(), 1, params))
	// hasPreview checks the displayed icon before Save snapshots the draft.
	hasPreview := func() bool {
		var visible bool
		fyne.DoAndWait(func() {
			for _, object := range fynetest.LaidOutObjects(window.Content()) {
				if preview, ok := object.(*iconPreview); ok && preview.favicon {
					visible = true
					return
				}
			}
		})
		return visible
	}
	require.Eventually(t, hasPreview, 3*time.Second, 10*time.Millisecond)
	fresh, err := a.storage.ReadVault(id, target.Key())
	require.NoError(t, err)
	require.Empty(t, fresh.Accounts[0].Items)
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	fresh, err = a.storage.ReadVault(id, target.Key())
	require.NoError(t, err)
	summary, err := fresh.FindItem(params.Title, model.LoginItemType)
	require.NoError(t, err)
	saved := loadFunctionalItem(t, a.storage, target, summary.ID)
	require.Equal(t, []string{params.URL}, saved.Scope.URLs)
	require.True(t, saved.Metadata.Favicon.HasData())
	require.Equal(t, model.LoginWebsiteHostname(params.URL), saved.Metadata.Favicon.Host)
}

// TestBrowserLoginAddWebsite exercises navigation, discard, Save and subsequent Fill eligibility.
func TestBrowserLoginAddWebsite(t *testing.T) {
	a, current, target, window := newAgentUnlockTestApp(t)
	id := target.Accounts[0].ID
	require.NoError(t, a.storage.SetVaultBrowserIntegration(id, true))
	fresh, err := a.storage.ReadVault(id, target.Key())
	require.NoError(t, err)
	item := loginEditorFixture(t)
	item.Scope.URLs = []string{"https://github.com/login", "imported.example/path"}
	item.Scope.AndroidApps = []cxf.AndroidAppID{{BundleID: "com.example.app"}}
	require.NoError(t, a.storage.StoreItem(fresh, item))
	_, err = a.storage.AddAttachment(fresh, item.ID, "test.txt", strings.NewReader("synthetic"))
	require.NoError(t, err)
	before := loadFunctionalItem(t, a.storage, target, item.ID)
	previousHistory, err := before.History()
	require.NoError(t, err)
	fyne.DoAndWait(func() {
		a.browserGeneration = 1
		a.unlockedVault[id] = target
		a.setVaultView(current, current.Accounts[0].ID)
	})
	params := browser.LoginAddWebsiteParams{
		VaultID: id,
		ItemID:  item.ID,
		URL:     "https://github.com",
	}
	require.Equal(t, browser.CodeWebsiteAlreadyAssociated, a.addLoginWebsiteForAgent(t.Context(), 1, params))
	var unchanged bool
	fyne.DoAndWait(func() {
		unchanged = a.vault == current && window.Content() == a.main && len(a.win.(*agentUnlockTestWindow).events) == 0
	})
	require.True(t, unchanged)
	params.URL = "https://accounts.example:8443"
	search := browser.SearchParams{URL: params.URL}
	result, code := a.searchBrowserForAgent(t.Context(), 1, search)
	require.Empty(t, code)
	require.Len(t, result.Logins, 1)
	require.False(t, result.Logins[0].MatchesOrigin)
	require.Empty(t, a.addLoginWebsiteForAgent(t.Context(), 1, params))
	require.Contains(t, test.WindowText(t, window), "Edit login")
	entries := functionalWebsiteEntries(t, window)
	require.Len(t, entries, 3)
	var focused bool
	fyne.DoAndWait(func() {
		focused = a.vaultID == id && window.Canvas().Focused() == entries[2] && entries[2].Text == params.URL
	})
	require.True(t, focused)
	require.Equal(t, item.Scope.URLs, loadFunctionalItem(t, a.storage, target, item.ID).Scope.URLs)
	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Back"))
	test.TapUI(t, test.FindButton(t, test.TopOverlay(t, window), "Discard"))
	require.Equal(t, item.Scope.URLs, loadFunctionalItem(t, a.storage, target, item.ID).Scope.URLs)
	require.Empty(t, a.addLoginWebsiteForAgent(t.Context(), 1, params))
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	var displayed bool
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(window.Content()) {
			if link, ok := object.(*widget.Hyperlink); ok && link.Text == params.URL {
				displayed = window.Content() == a.currentDetail
			}
		}
	})
	require.True(t, displayed)
	saved := loadFunctionalItem(t, a.storage, target, item.ID)
	require.Equal(t, []string{"https://github.com/login", "imported.example/path", params.URL}, saved.Scope.URLs)
	require.Equal(t, item.Scope.AndroidApps, saved.Scope.AndroidApps)
	files, err := saved.Files()
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.Equal(t, "test.txt", files[0].Name)
	require.Len(t, saved.Credentials, len(before.Credentials))
	for index, credential := range before.Credentials {
		require.JSONEq(t, string(credential), string(saved.Credentials[index]))
	}
	history, err := saved.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, len(previousHistory.Entries)+1)
	result, code = a.searchBrowserForAgent(t.Context(), 1, search)
	require.Empty(t, code)
	require.Len(t, result.Logins, 1)
	require.True(t, result.Logins[0].MatchesOrigin)
	credentials, code := a.getLoginForAgent(t.Context(), 1, browser.LoginGetParams{
		VaultID: id,
		ItemID:  item.ID,
		Mode:    browser.LoginModeFill,
		URL:     params.URL + "/login",
		Fields:  []string{browser.LoginFieldUsername},
	})
	require.Empty(t, code)
	require.Equal(t, "dev@example.com", credentials.Username)
	require.Equal(t, browser.CodeWebsiteAlreadyAssociated, a.addLoginWebsiteForAgent(t.Context(), 1, params))
}

// TestBrowserLoginView opens fresh login details and checks replacement, Back and lock cleanup.
func TestBrowserLoginView(t *testing.T) {
	a, current, target, window := newAgentUnlockTestApp(t)
	id := current.Accounts[0].ID
	other := target.Accounts[0].ID
	require.NoError(t, a.storage.SetVaultBrowserIntegration(id, true))
	require.NoError(t, a.storage.SetVaultBrowserIntegration(other, true))
	first, err := model.NewLogin("First", "alice", "old-secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, a.storage.StoreItem(current, first))
	// Save through another snapshot so the GUI's cached target lacks the new login.
	fresh, err := a.storage.ReadVault(other, target.Key())
	require.NoError(t, err)
	second, err := model.NewLogin("Second", "updated-user", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, a.storage.StoreItem(fresh, second))
	fyne.DoAndWait(func() {
		a.browserGeneration = 1
		a.unlockedVault[other] = target
		a.setVaultView(current, id)
		window.Hide()
	})
	params := browser.LoginViewParams{
		VaultID: id,
		ItemID:  first.ID,
	}
	require.Empty(t, a.viewLoginForAgent(t.Context(), 1, params))
	var previous fyne.CanvasObject
	var before, after, displayed string
	fyne.DoAndWait(func() {
		previous = window.Content()
		fynetest.Tap(findIconButtonByLabel(t, previous, "Show Password"))
		before = strings.Join(auditTexts(previous), "\n")
	})
	require.Contains(t, before, "old-secret")
	params.VaultID = other
	params.ItemID = second.ID
	require.Empty(t, a.viewLoginForAgent(t.Context(), 1, params))
	var selected, returned bool
	var events []string
	fyne.DoAndWait(func() {
		after = strings.Join(auditTexts(previous), "\n")
		displayed = strings.Join(auditTexts(window.Content()), "\n")
		selected = a.vaultID == other && a.vault != target && a.settings.LastVaultID == other && a.vaultSection == 0
		events = a.win.(*agentUnlockTestWindow).events
		fynetest.Tap(findIconButtonByLabel(t, window.Content(), "Back"))
		returned = window.Content() == a.main && a.currentDetail == nil && a.vaultID == other
	})
	require.True(t, selected)
	require.True(t, returned)
	require.NotContains(t, after, "old-secret")
	require.Contains(t, displayed, "updated-user")
	require.Equal(t, []string{"show", "focus", "show", "focus"}, events)
	for _, section := range []int{1, 2} {
		fyne.DoAndWait(func() {
			a.vaultSection = section
			a.setVaultView(a.vault, other)
		})
		require.Empty(t, a.viewLoginForAgent(t.Context(), 1, params))
		fyne.DoAndWait(func() {
			selected = a.vaultSection == 0 && window.Content() == a.currentDetail
			a.showCurrentVaultView()
		})
		require.True(t, selected)
	}
	require.Empty(t, a.viewLoginForAgent(t.Context(), 1, params))
	var cleared bool
	fyne.DoAndWait(func() {
		a.lockAllVaults()
		cleared = a.currentDetail == nil && a.detailClear == nil && a.vault == nil && window.Content() == a.main
	})
	require.True(t, cleared)
}

// TestBrowserLoginViewUnavailable checks that failed login navigation leaves Paw in the background.
func TestBrowserLoginViewUnavailable(t *testing.T) {
	a, vault, locked, window := newAgentUnlockTestApp(t)
	id := vault.Accounts[0].ID
	lockedID := locked.Accounts[0].ID
	item, err := model.NewLogin("Example", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, a.storage.StoreItem(vault, item))
	note, err := model.NewNote("Note", "private")
	require.NoError(t, err)
	require.NoError(t, a.storage.StoreItem(vault, note))
	require.NoError(t, a.storage.SetVaultBrowserIntegration(lockedID, true))
	fyne.DoAndWait(func() { a.browserGeneration = 2 })
	params := browser.LoginViewParams{
		VaultID: id,
		ItemID:  item.ID,
	}
	// checkUnavailable verifies login navigation preserves the current screen.
	checkUnavailable := func(ctx context.Context, generation uint64, want string) {
		t.Helper()
		require.Equal(t, want, a.viewLoginForAgent(ctx, generation, params))
		require.Equal(t, want, a.addLoginWebsiteForAgent(ctx, generation, browser.LoginAddWebsiteParams{
			VaultID: params.VaultID,
			ItemID:  params.ItemID,
			URL:     "https://example.org",
		}))
	}
	checkUnavailable(t.Context(), 2, browser.CodeLoginUnavailable)
	draft := browser.LoginNewParams{VaultID: id}
	require.Equal(t, browser.CodeVaultUnavailable, a.newLoginForAgent(t.Context(), 2, draft))
	require.NoError(t, a.storage.SetVaultBrowserIntegration(id, true))
	checkUnavailable(t.Context(), 1, browser.CodeAuthorizationRequired)
	require.Equal(t, browser.CodeAuthorizationRequired, a.newLoginForAgent(t.Context(), 1, draft))
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	checkUnavailable(cancelled, 2, browser.CodeAuthorizationRequired)
	require.Equal(t, browser.CodeAuthorizationRequired, a.newLoginForAgent(cancelled, 2, draft))
	expired, stop := context.WithTimeout(t.Context(), -time.Second)
	defer stop()
	checkUnavailable(expired, 2, browser.CodeRequestTimeout)
	require.Equal(t, browser.CodeRequestTimeout, a.newLoginForAgent(expired, 2, draft))
	fyne.DoAndWait(func() {
		a.autoLock = newBackgroundAutoLock(a.lockAllVaults)
		a.autoLock.delay = time.Minute
		a.autoLock.started = time.Now().Add(-time.Hour)
	})
	checkUnavailable(t.Context(), 2, browser.CodeLoginUnavailable)
	require.Equal(t, browser.CodeVaultUnavailable, a.newLoginForAgent(t.Context(), 2, draft))
	fyne.DoAndWait(func() { a.autoLock = nil })
	for _, vaultID := range []string{lockedID, "missing"} {
		params.VaultID = vaultID
		require.Equal(t, browser.CodeVaultUnavailable, a.newLoginForAgent(t.Context(), 2, browser.LoginNewParams{VaultID: vaultID}))
		checkUnavailable(t.Context(), 2, browser.CodeLoginUnavailable)
	}
	params.VaultID = id
	params.ItemID = note.ID
	checkUnavailable(t.Context(), 2, browser.CodeLoginUnavailable)
	params.ItemID = item.ID
	require.NoError(t, a.storage.DeleteItem(vault, item.ID))
	checkUnavailable(t.Context(), 2, browser.CodeLoginUnavailable)
	var unchanged, opened bool
	fyne.DoAndWait(func() {
		unchanged = window.Content() == a.main && len(a.win.(*agentUnlockTestWindow).events) == 0
		// An invalid item exercises the existing construction fallback directly.
		_, _, buildErr := a.buildLoginEditor(&model.Item{}, false, vault)
		unchanged = unchanged && buildErr != nil && window.Content() == a.main
		opened = a.showItemView(&model.Item{})
	})
	require.True(t, unchanged)
	require.False(t, opened)
}

// TestBrowserLoginViewBusy checks that login actions preserve interactive work.
func TestBrowserLoginViewBusy(t *testing.T) {
	a, vault, target, window := newAgentUnlockTestApp(t)
	id := vault.Accounts[0].ID
	require.NoError(t, a.storage.SetVaultBrowserIntegration(id, true))
	item, err := model.NewLogin("Example", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	history := addHistorySnapshotForUI(t, item)
	require.NoError(t, a.storage.StoreItem(vault, item))
	params := browser.LoginViewParams{
		VaultID: id,
		ItemID:  item.ID,
	}
	// checkBusy verifies one activation per request without replacing the screen or its overlay.
	checkBusy := func() {
		t.Helper()
		var content, main, overlay fyne.CanvasObject
		fyne.DoAndWait(func() {
			content = window.Content()
			main = a.main.Content
			overlay = window.Canvas().Overlays().Top()
			a.win.(*agentUnlockTestWindow).events = nil
		})
		require.Equal(t, browser.CodeApplicationBusy, a.viewLoginForAgent(t.Context(), 1, params))
		require.Equal(t, browser.CodeApplicationBusy, a.newLoginForAgent(t.Context(), 1, browser.LoginNewParams{VaultID: id}))
		require.Equal(t, browser.CodeApplicationBusy, a.addLoginWebsiteForAgent(t.Context(), 1, browser.LoginAddWebsiteParams{
			VaultID: id,
			ItemID:  item.ID,
			URL:     "https://example.org",
		}))
		var events []string
		var unchanged bool
		fyne.DoAndWait(func() {
			events = a.win.(*agentUnlockTestWindow).events
			unchanged = window.Content() == content && a.main.Content == main && window.Canvas().Overlays().Top() == overlay
		})
		require.True(t, unchanged)
		require.Equal(t, []string{"show", "focus", "show", "focus", "show", "focus"}, events)
	}
	fyne.DoAndWait(func() {
		a.browserGeneration = 1
		a.showEditItemView(item, false)
	})
	checkBusy()
	fyne.DoAndWait(func() {
		a.showItemView(item)
		window.SetContent(newDetailFullValueView("Field", "value", false, a.showCurrentVaultView, nil).View)
	})
	checkBusy()
	fyne.DoAndWait(func() { a.showItemHistory(item.ID, nil) })
	checkBusy()
	fyne.DoAndWait(func() { a.showHistoricalItemDetail(item.ID, 0, history.Entries[0], nil) })
	checkBusy()
	var modal dialog.Dialog
	fyne.DoAndWait(func() {
		a.showCurrentVaultView()
		modal = dialog.NewInformation("Active", "Message", window)
		modal.Show()
	})
	checkBusy()
	fyne.DoAndWait(func() {
		modal.Hide()
		a.syncRun = &syncConnectRun{}
	})
	checkBusy()
	fyne.DoAndWait(func() {
		a.syncRun = nil
		a.attachmentBusy = true
	})
	checkBusy()
	fyne.DoAndWait(func() {
		a.attachmentBusy = false
		a.passwordChange = &masterPasswordView{}
	})
	checkBusy()
	fyne.DoAndWait(func() {
		a.passwordChange = nil
		a.settingsVaultID = id
	})
	checkBusy()
	fyne.DoAndWait(func() {
		a.settingsVaultID = ""
		a.setVaultViewByInfo(model.VaultInfo{ID: target.Accounts[0].ID}, nil, nil)
	})
	checkBusy()
}
