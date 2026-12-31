// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"os"
	"path/filepath"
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
	"go.lucor.dev/paw/internal/test/agenttest"
)

// TestBrowserGetObservesCLIChanges checks current summaries and credentials after CLI edits.
func TestBrowserGetObservesCLIChanges(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	store := agenttest.NewStorage(t)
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
	require.NoError(t, cli.Run([]string{"paw", "cli", "edit", "--session", session, "--username", "updated-user", "Personal/login/After"}, store))
	previousStdin := os.Stdin
	stdin, passwordInput, err := os.Pipe()
	require.NoError(t, err)
	defer func() {
		os.Stdin = previousStdin
		_ = stdin.Close()
		_ = passwordInput.Close()
	}()
	os.Stdin = stdin
	_, err = passwordInput.Write([]byte("updated-password\n"))
	require.NoError(t, err)
	require.NoError(t, passwordInput.Close())
	require.NoError(t, cli.Run([]string{"paw", "cli", "edit", "--session", session, "--password-stdin", "Personal/login/After"}, store))
	os.Stdin = previousStdin
	require.NoError(t, stdin.Close())
	result, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "after"})
	require.Empty(t, code)
	require.Len(t, result.Logins, 1)
	require.Equal(t, "After", result.Logins[0].Title)
	credentials, code := application.getLoginForAgent(ctx, 1, browser.LoginGetParams{
		VaultID: vault.Accounts[0].ID,
		ItemID:  result.Logins[0].ItemID,
		Mode:    browser.LoginModeFill,
		URL:     "https://example.com/login",
		Fields:  []string{browser.LoginFieldUsername, browser.LoginFieldPassword},
	})
	require.Empty(t, code)
	require.Equal(t, "updated-user", credentials.Username)
	require.Equal(t, "updated-password", credentials.Password)
	require.NoError(t, cli.Run([]string{"paw", "cli", "rm", "--session", session, "--yes", "Personal/login/After"}, store))
	result, code = application.searchBrowserForAgent(ctx, 1, browser.SearchParams{Query: "after"})
	require.Empty(t, code)
	require.Empty(t, result.Logins)
}

// TestBrowserGetReadsCurrentCredentialsAndRechecksOrigin checks exact values and current websites.
func TestBrowserGetReadsCurrentCredentialsAndRechecksOrigin(t *testing.T) {
	application, vault, _, _ := newAgentUnlockTestApp(t)
	vaultID := vault.Accounts[0].ID
	require.NoError(t, application.storage.SetVaultBrowserIntegration(vaultID, true))
	item, err := model.NewLogin("Example", "  alice\n", "  secret\n", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	subtitle := "Display text"
	item.Subtitle = &subtitle
	require.NoError(t, item.SetLoginWebsites([]string{"https://first.example/login", "https://second.example/account"}))
	require.NoError(t, item.SetTOTP(-1, cxf.TOTP{
		Type:      cxf.CredentialTypeTOTP,
		Secret:    "JBSWY3DPEHPK3PXP",
		Algorithm: "sha1",
		Period:    30,
		Digits:    6,
	}))
	require.NoError(t, application.storage.StoreItem(vault, item))
	fyne.DoAndWait(func() { application.browserGeneration = 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	storageRoot := filepath.Join(application.storage.Root(), "storage", storage.FormatVaultID(vaultID))
	vaultFile := filepath.Join(storageRoot, "vault.age")
	vaultBefore, err := os.ReadFile(vaultFile)
	require.NoError(t, err)
	itemDirectory := filepath.Join(storageRoot, "items", storage.FormatVaultID(item.ID))
	itemEntries, err := os.ReadDir(itemDirectory)
	require.NoError(t, err)
	itemFilesBefore := make(map[string][]byte, len(itemEntries))
	for _, entry := range itemEntries {
		data, err := os.ReadFile(filepath.Join(itemDirectory, entry.Name()))
		require.NoError(t, err)
		itemFilesBefore[entry.Name()] = data
	}

	result, code := application.getLoginForAgent(ctx, 1, browser.LoginGetParams{
		VaultID: vaultID,
		ItemID:  item.ID,
		Mode:    browser.LoginModeFill,
		URL:     "https://second.example/login",
		Fields:  []string{browser.LoginFieldUsername, browser.LoginFieldPassword},
	})
	require.Empty(t, code)
	require.Equal(t, "  alice\n", result.Username)
	require.Equal(t, "  secret\n", result.Password)
	require.Empty(t, result.TOTP)
	payload, err := browser.EncodeLoginGet(result)
	require.NoError(t, err)
	require.NotContains(t, string(payload), "JBSWY3DPEHPK3PXP")
	require.NotContains(t, string(payload), "Display text")
	require.NotContains(t, string(payload), "history")
	require.NotContains(t, string(payload), "notes")

	result, code = application.getLoginForAgent(ctx, 1, browser.LoginGetParams{
		VaultID: vaultID,
		ItemID:  item.ID,
		Mode:    browser.LoginModeFill,
		URL:     "https://second.example/other",
		Fields:  []string{browser.LoginFieldUsername},
	})
	require.Empty(t, code)
	require.Equal(t, "  alice\n", result.Username)
	require.Empty(t, result.Password)
	require.Empty(t, result.TOTP)

	result, code = application.getLoginForAgent(ctx, 1, browser.LoginGetParams{
		VaultID: vaultID,
		ItemID:  item.ID,
		Mode:    browser.LoginModeCopy,
		Fields:  []string{browser.LoginFieldTOTP},
	})
	require.Empty(t, code)
	require.Len(t, result.TOTP, 6)
	require.NotContains(t, result.TOTP, "JBSWY3DPEHPK3PXP")
	vaultAfter, err := os.ReadFile(vaultFile)
	require.NoError(t, err)
	require.Equal(t, vaultBefore, vaultAfter)
	for name, before := range itemFilesBefore {
		after, err := os.ReadFile(filepath.Join(itemDirectory, name))
		require.NoError(t, err)
		require.Equal(t, before, after)
	}

	updated, err := application.storage.ReadVault(vaultID, vault.Key())
	require.NoError(t, err)
	current, err := application.storage.LoadItem(updated, item.ID)
	require.NoError(t, err)
	search, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{URL: "https://second.example/login"})
	require.Empty(t, code)
	require.Len(t, search.Logins, 1)
	require.True(t, search.Logins[0].MatchesOrigin)
	require.NoError(t, current.SetLoginWebsites([]string{"https://new.example/login"}))
	require.NoError(t, application.storage.StoreItem(updated, current))
	_, code = application.getLoginForAgent(ctx, 1, browser.LoginGetParams{
		VaultID: vaultID,
		ItemID:  item.ID,
		Mode:    browser.LoginModeFill,
		URL:     "https://second.example/login",
		Fields:  []string{browser.LoginFieldPassword},
	})
	require.Equal(t, browser.CodeOriginMismatch, code)
	for _, pageURL := range []string{"http://new.example/login", "not a URL", "https://"} {
		_, code = application.getLoginForAgent(ctx, 1, browser.LoginGetParams{
			VaultID: vaultID,
			ItemID:  item.ID,
			Mode:    browser.LoginModeFill,
			URL:     pageURL,
			Fields:  []string{browser.LoginFieldPassword},
		})
		require.Equal(t, browser.CodeOriginMismatch, code, pageURL)
	}
	result, code = application.getLoginForAgent(ctx, 1, browser.LoginGetParams{
		VaultID: vaultID,
		ItemID:  item.ID,
		Mode:    browser.LoginModeCopy,
		Fields:  []string{browser.LoginFieldPassword},
	})
	require.Empty(t, code)
	require.Equal(t, "  secret\n", result.Password)
}

// TestBrowserGetHandlesInvalidTOTP checks partial results and unavailable TOTP values.
func TestBrowserGetHandlesInvalidTOTP(t *testing.T) {
	application, vault, _, _ := newAgentUnlockTestApp(t)
	vaultID := vault.Accounts[0].ID
	require.NoError(t, application.storage.SetVaultBrowserIntegration(vaultID, true))
	item, err := model.NewLogin("Example", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, item.SetLoginWebsites([]string{"https://example.com/login"}))
	require.NoError(t, item.SetTOTP(-1, cxf.TOTP{
		Type:      cxf.CredentialTypeTOTP,
		Secret:    "JBSWY3DPEHPK3PXP",
		Algorithm: "md5",
		Period:    30,
		Digits:    6,
	}))
	require.NoError(t, application.storage.StoreItem(vault, item))
	fyne.DoAndWait(func() { application.browserGeneration = 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, code := application.getLoginForAgent(ctx, 1, browser.LoginGetParams{
		VaultID: vaultID,
		ItemID:  item.ID,
		Mode:    browser.LoginModeFill,
		URL:     "https://example.com/login",
		Fields:  []string{browser.LoginFieldPassword, browser.LoginFieldTOTP},
	})
	require.Empty(t, code)
	require.Equal(t, "password", result.Password)
	require.Empty(t, result.TOTP)
	_, code = application.getLoginForAgent(ctx, 1, browser.LoginGetParams{
		VaultID: vaultID,
		ItemID:  item.ID,
		Mode:    browser.LoginModeCopy,
		Fields:  []string{browser.LoginFieldTOTP},
	})
	require.Equal(t, browser.CodeCredentialUnavailable, code)
}

// TestBrowserGetHidesUnavailableTargets checks credential access across lock and preference changes.
func TestBrowserGetHidesUnavailableTargets(t *testing.T) {
	application, vault, locked, _ := newAgentUnlockTestApp(t)
	vaultID := vault.Accounts[0].ID
	lockedID := locked.Accounts[0].ID
	item, err := model.NewLogin("Empty", "", "present", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, item.SetLoginWebsites([]string{"https://example.com/login"}))
	require.NoError(t, application.storage.StoreItem(vault, item))
	note, err := model.NewNote("Note", "private")
	require.NoError(t, err)
	require.NoError(t, application.storage.StoreItem(vault, note))
	require.NoError(t, application.storage.SetVaultBrowserIntegration(vaultID, true))
	require.NoError(t, application.storage.SetVaultBrowserIntegration(lockedID, true))
	fyne.DoAndWait(func() { application.browserGeneration = 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	params := browser.LoginGetParams{
		VaultID: vaultID,
		ItemID:  item.ID,
		Mode:    browser.LoginModeFill,
		URL:     "https://example.com/login",
		Fields:  []string{browser.LoginFieldUsername, browser.LoginFieldPassword},
	}
	result, code := application.getLoginForAgent(ctx, 1, params)
	require.Empty(t, code)
	require.Empty(t, result.Username)
	require.Equal(t, "present", result.Password)
	fyne.DoAndWait(func() { application.removeUnlockedVault(vaultID) })
	result, code = application.getLoginForAgent(ctx, 1, params)
	require.Equal(t, browser.CodeLoginUnavailable, code)
	require.Empty(t, result)
	params.Mode = browser.LoginModeCopy
	params.URL = ""
	params.Fields = []string{browser.LoginFieldPassword}
	result, code = application.getLoginForAgent(ctx, 1, params)
	require.Equal(t, browser.CodeLoginUnavailable, code)
	require.Empty(t, result)
	fyne.DoAndWait(func() { application.unlockedVault[vaultID] = vault })
	result, code = application.getLoginForAgent(ctx, 1, params)
	require.Empty(t, code)
	require.Equal(t, "present", result.Password)
	params.Fields = []string{browser.LoginFieldUsername}
	_, code = application.getLoginForAgent(ctx, 1, params)
	require.Equal(t, browser.CodeCredentialUnavailable, code)

	params.ItemID = "AAAAAAAAAAAAAAAAAAAAAA"
	_, code = application.getLoginForAgent(ctx, 1, params)
	require.Equal(t, browser.CodeLoginUnavailable, code)
	params.ItemID = note.ID
	_, code = application.getLoginForAgent(ctx, 1, params)
	require.Equal(t, browser.CodeLoginUnavailable, code)
	params.ItemID = item.ID
	params.VaultID = lockedID
	_, code = application.getLoginForAgent(ctx, 1, params)
	require.Equal(t, browser.CodeLoginUnavailable, code)
	params.VaultID = vaultID
	require.NoError(t, application.storage.SetVaultBrowserIntegration(vaultID, false))
	_, code = application.getLoginForAgent(ctx, 1, params)
	require.Equal(t, browser.CodeLoginUnavailable, code)
	fyne.DoAndWait(func() { application.removeUnlockedVault(vaultID) })
	_, code = application.getLoginForAgent(ctx, 1, params)
	require.Equal(t, browser.CodeLoginUnavailable, code)
	search, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{})
	require.Empty(t, code)
	require.Len(t, search.Vaults, 1)
	require.Equal(t, lockedID, search.Vaults[0].ID)
	require.Empty(t, search.Logins)
}

// TestBrowserGetAfterExternalVaultRemoval checks that deletion only removes access to the target.
func TestBrowserGetAfterExternalVaultRemoval(t *testing.T) {
	application, vault, _, _ := newAgentUnlockTestApp(t)
	vaultID := vault.Accounts[0].ID
	require.NoError(t, application.storage.SetVaultBrowserIntegration(vaultID, true))
	fyne.DoAndWait(func() { application.browserGeneration = 1 })
	external, err := storage.NewFileStorage(application.storage.Root())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, external.Close()) })
	require.NoError(t, external.DeleteVault(vaultID))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, code := application.getLoginForAgent(ctx, 1, browser.LoginGetParams{
		VaultID: vaultID,
		ItemID:  "AAAAAAAAAAAAAAAAAAAAAA",
		Mode:    browser.LoginModeCopy,
		Fields:  []string{browser.LoginFieldPassword},
	})
	require.Equal(t, browser.CodeLoginUnavailable, code)
	search, code := application.searchBrowserForAgent(ctx, 1, browser.SearchParams{})
	require.Empty(t, code)
	require.Empty(t, search.Vaults)
	require.Empty(t, search.Logins)
}
