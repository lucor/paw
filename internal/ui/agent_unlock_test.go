// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"bytes"
	"context"
	"crypto"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	test "go.lucor.dev/paw/internal/test"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

type agentUnlockTestWindow struct {
	fyne.Window
	viewInstalled chan struct{}
	events        []string
}

func (w *agentUnlockTestWindow) Show() {
	w.events = append(w.events, "show")
	w.Window.Show()
}

func (w *agentUnlockTestWindow) RequestFocus() {
	w.events = append(w.events, "focus")
	w.Window.RequestFocus()
	select {
	case w.viewInstalled <- struct{}{}:
	default:
	}
}

func TestAgentUnlockCallbackUnlocksVaultAndRunsGUIUnlockLifecycle(t *testing.T) {
	application, currentVault, targetVault, window := newAgentUnlockTestApp(t)
	targetVaultID := targetVault.Accounts[0].ID
	application.unlockedVault[targetVaultID] = targetVault
	application.agentSessions[targetVaultID] = "stale-session"
	sshKey, err := GenerateSSHKey()
	require.NoError(t, err)
	item, err := model.NewSSHKey("Managed", sshKey, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Metadata.AddToAgent = true
	require.NoError(t, application.storage.StoreItem(targetVault, item))
	disabled, err := model.NewSSHKey("Disabled", sshKey, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	broken, err := model.NewSSHKey("Enabled but unreadable", sshKey, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	broken.Metadata.AddToAgent = true
	for _, unavailable := range []*model.Item{disabled, broken} {
		require.NoError(t, application.storage.StoreItem(targetVault, unavailable))
		require.NoError(t, os.WriteFile(test.ItemFilePath(t, application.storage.Root(), unavailable), []byte("unreadable ciphertext"), 0o600))
	}
	var logs bytes.Buffer
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previousLogger) })

	result := startAgentVaultUnlock(t, application, targetVaultID, agent.Requester{})
	var unlock *UnlockVault
	var events, texts []string
	var visible, hasMore bool
	var contextPadding []float32
	fyne.DoAndWait(func() {
		unlock, _ = window.Canvas().Content().(*UnlockVault)
		if unlock == nil {
			return
		}
		events = append(events, application.win.(*agentUnlockTestWindow).events...)
		visible = unlock.contextPanel.Visible()
		texts = auditTexts(unlock.contextPanel)
		hasMore = findUnlockMoreButton(unlock.content) != nil
		for _, object := range renderedObjects(unlock.contextPanel) {
			if label, ok := object.(*widget.Label); ok {
				switch label.Text {
				case "SSH authentication request", "Unlock this vault to continue.":
					if label.Visible() {
						contextPadding = append(contextPadding, label.Theme().Size(theme.SizeNameInnerPadding))
					}
				}
			}
		}
	})
	require.NotNil(t, unlock)
	require.Equal(t, []string{"show", "focus"}, events)
	require.True(t, visible)
	require.Contains(t, texts, "SSH authentication request")
	require.Contains(t, texts, "Unknown process")
	require.Contains(t, texts, "Unlock this vault to continue.")
	require.Equal(t, []float32{0, 0}, contextPadding)
	require.False(t, hasMore)
	fyne.DoAndWait(func() {
		unlock.password.SetText("unlock password")
		fynetest.Tap(unlock.button)
	})
	waitForUnlock(t, unlock)
	require.NoError(t, <-result)
	require.NotSame(t, currentVault, application.vault)
	require.Equal(t, targetVaultID, application.vaultID)
	require.Contains(t, application.unlockedVault, targetVaultID)
	require.NotSame(t, targetVault, application.unlockedVault[targetVaultID])
	agentClient := application.client.(*unlockLifecycleAgent)
	require.Equal(t, []string{targetVaultID}, agentClient.opened)
	require.Equal(t, []string{targetVaultID + ":session:" + targetVaultID}, agentClient.registered)
	require.Equal(t, []string{targetVaultID + ":stale-session"}, agentClient.revoked)
	require.Equal(t, "session:"+targetVaultID, application.agentSessions[targetVaultID])
	require.Same(t, application.main, window.Content())
	require.Equal(t, 1, strings.Count(logs.String(), "could not load SSH key for agent"))
}

// TestAgentUnlockKeepsBrowserConsent checks that adding SSH keys does not end browser consent.
func TestAgentUnlockKeepsBrowserConsent(t *testing.T) {
	application, _, targetVault, window := newAgentUnlockTestApp(t)
	id := targetVault.Accounts[0].ID
	fyne.DoAndWait(func() {
		application.unlockedVault = map[string]*model.Vault{id: targetVault}
		application.browserGeneration = 7
	})
	result := startAgentVaultUnlock(t, application, id, agent.Requester{})
	var unlock *UnlockVault
	fyne.DoAndWait(func() {
		unlock = window.Canvas().Content().(*UnlockVault)
		unlock.password.SetText("unlock password")
		fynetest.Tap(unlock.button)
	})
	waitForUnlock(t, unlock)
	require.NoError(t, <-result)
	var generation uint64
	fyne.DoAndWait(func() { generation = application.browserGeneration })
	require.EqualValues(t, 7, generation)
}

func TestAgentUnlockCallbackCancellationPreservesGUIState(t *testing.T) {
	application, currentVault, targetVault, window := newAgentUnlockTestApp(t)
	targetVaultID := targetVault.Accounts[0].ID
	application.unlockedVault[targetVaultID] = targetVault
	application.agentSessions[targetVaultID] = "existing-session"
	previousMainContent := application.main.Content
	previousWindowContent := window.Content()
	path := filepath.Join("example", "bin", "ssh")
	result := startAgentVaultUnlock(t, application, targetVaultID, agent.Requester{
		PID:  1234,
		Path: path,
	})
	var texts []string
	var hasIcon bool
	var back *widget.Button
	fyne.DoAndWait(func() {
		unlock := window.Canvas().Content().(*UnlockVault)
		texts = auditTexts(unlock.contextPanel)
		back = findUnlockBackButton(unlock.content)
		for _, object := range renderedObjects(unlock.contextPanel) {
			if icon, ok := object.(*widget.Icon); ok && icon.Resource == icons.Laptop {
				hasIcon = true
			}
		}
	})
	require.Contains(t, texts, "ssh")
	require.Contains(t, texts, "PID: 1234")
	require.Contains(t, texts, path)
	require.True(t, hasIcon)
	require.NotNil(t, back)
	fyne.DoAndWait(func() { fynetest.Tap(back) })
	require.EqualError(t, <-result, "vault unlock cancelled")
	require.Same(t, previousMainContent, application.main.Content)
	require.Same(t, previousWindowContent, window.Content())
	require.Same(t, currentVault, application.vault)
	require.Same(t, targetVault, application.unlockedVault[targetVaultID])
	require.Equal(t, "existing-session", application.agentSessions[targetVaultID])
	require.Empty(t, application.client.(*unlockLifecycleAgent).opened)
}

func TestAgentUnlockNavigationCancelsWithoutRestoringPreviousView(t *testing.T) {
	application, _, targetVault, window := newAgentUnlockTestApp(t)
	result := startAgentVaultUnlock(t, application, targetVault.Accounts[0].ID, agent.Requester{})
	var unlock *UnlockVault
	fyne.DoAndWait(func() {
		unlock = window.Canvas().Content().(*UnlockVault)
		unlock.password.SetText("pending password")
		application.showSettingsView()
	})
	require.EqualError(t, <-result, "vault unlock cancelled")

	var content fyne.CanvasObject
	var password string
	fyne.DoAndWait(func() {
		content = window.Canvas().Content()
		password = unlock.password.Text
	})
	require.NotSame(t, unlock, content, "navigation should keep the newly selected view")
	require.Empty(t, password)
	require.Nil(t, application.cancelAgentUnlock)
}

func TestSSHUnlockRequesterDisplaysPartialAndSafeText(t *testing.T) {
	test.NewTempApp(t)
	tests := []struct {
		name      string
		requester agent.Requester
		text      []string
	}{
		{
			name:      "PID only",
			requester: agent.Requester{PID: 1234},
			text:      []string{"Unknown process", "PID: 1234"},
		},
		{
			name: "path only with control characters",
			requester: agent.Requester{
				Path: filepath.Join("bin\x1b", "ssh\n\u202e.exe\u2028\xff"),
			},
			text: []string{
				"ssh��.exe��",
				filepath.Join("bin�", "ssh��.exe��"),
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var texts []string
			fyne.DoAndWait(func() {
				view := NewUnlockVault(model.VaultInfo{Name: "Target"}, nil, UnlockVaultOptions{
					sshRequester: &tt.requester,
				})
				texts = auditTexts(view.contextPanel)
			})
			require.ElementsMatch(t, append([]string{
				"SSH authentication request", "Unlock this vault to continue.",
			}, tt.text...), texts)
		})
	}
}

func TestAboutBackAfterCancellingAgentUnlockReturnsToPreviousView(t *testing.T) {
	application, _, targetVault, window := newAgentUnlockTestApp(t)
	previousContent := window.Content()
	result := startAgentVaultUnlock(t, application, targetVault.Accounts[0].ID, agent.Requester{})
	fyne.DoAndWait(func() {
		unlock := window.Canvas().Content().(*UnlockVault)
		application.showAboutPawView(unlock)
	})
	require.EqualError(t, <-result, "vault unlock cancelled")

	var back *iconButton
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(window.Content()) {
			if button, ok := object.(*iconButton); ok && button.Icon == icons.Back {
				back = button
				break
			}
		}
	})
	require.NotNil(t, back)
	var restoredContent fyne.CanvasObject
	fyne.DoAndWait(func() {
		fynetest.Tap(back)
		restoredContent = window.Canvas().Content()
	})
	require.Same(t, previousContent, restoredContent)
}

func TestAgentUnlockCallbackRejectsOverlappingRequest(t *testing.T) {
	application, _, targetVault, window := newAgentUnlockTestApp(t)
	targetVaultID := targetVault.Accounts[0].ID
	firstResult := startAgentVaultUnlock(t, application, targetVaultID, agent.Requester{})
	var firstUnlock *UnlockVault
	fyne.DoAndWait(func() { firstUnlock = window.Canvas().Content().(*UnlockVault) })

	secondResult := startAgentVaultUnlock(t, application, targetVaultID, agent.Requester{})
	require.EqualError(t, <-secondResult, "another vault unlock is already pending")
	var currentContent fyne.CanvasObject
	fyne.DoAndWait(func() { currentContent = window.Canvas().Content() })
	require.Same(t, firstUnlock, currentContent, "the pending unlock view remains active")

	fyne.DoAndWait(func() { fynetest.Tap(findUnlockBackButton(firstUnlock.content)) })
	require.EqualError(t, <-firstResult, "vault unlock cancelled")
}

func TestAgentUnlockCallbackRejectsWhileSyncIsRunning(t *testing.T) {
	application, _, targetVault, window := newAgentUnlockTestApp(t)
	run := &syncConnectRun{}
	application.syncRun = run
	previousContent := window.Content()
	result := make(chan error, 1)
	go func() { result <- application.unlockVaultForAgent(targetVault.Accounts[0].ID, agent.Requester{}) }()

	require.EqualError(t, <-result, "cannot unlock vault while Sync is running")
	var currentContent fyne.CanvasObject
	fyne.DoAndWait(func() { currentContent = window.Content() })
	require.Same(t, previousContent, currentContent)
	require.Same(t, run, application.syncRun, "the active Sync run remains untouched")
	require.Nil(t, application.cancelAgentUnlock)
}

func TestAgentUnlockCallbackRejectsWhileAttachmentIsBusy(t *testing.T) {
	application, _, targetVault, window := newAgentUnlockTestApp(t)
	application.attachmentBusy = true
	previousContent := window.Content()
	result := make(chan error, 1)
	go func() { result <- application.unlockVaultForAgent(targetVault.Accounts[0].ID, agent.Requester{}) }()

	require.EqualError(t, <-result, "cannot unlock vault while an attachment operation is running")
	var currentContent fyne.CanvasObject
	fyne.DoAndWait(func() { currentContent = window.Content() })
	require.Same(t, previousContent, currentContent)
	require.True(t, application.attachmentBusy, "the attachment operation remains active")
	require.Nil(t, application.cancelAgentUnlock)
}

func TestAgentUnlockTimeoutRestoresViewAndIgnoresLateCallback(t *testing.T) {
	application, _, targetVault, window := newAgentUnlockTestApp(t)
	targetVaultID := targetVault.Accounts[0].ID
	previousContent := window.Content()
	firstResult := startAgentVaultUnlock(t, application, targetVaultID, agent.Requester{})
	var firstUnlock *UnlockVault
	var firstCancel func(error, bool)
	fyne.DoAndWait(func() {
		firstUnlock = window.Canvas().Content().(*UnlockVault)
		firstCancel = application.cancelAgentUnlock
		firstUnlock.password.SetText("pending password")
	})
	timeoutErr := errors.New("vault unlock timed out")
	fyne.DoAndWait(func() { firstCancel(timeoutErr, true) })
	require.EqualError(t, <-firstResult, "vault unlock timed out")
	require.Same(t, previousContent, window.Content())
	var password string
	fyne.DoAndWait(func() { password = firstUnlock.password.Text })
	require.Empty(t, password)

	secondResult := startAgentVaultUnlock(t, application, targetVaultID, agent.Requester{})
	var secondUnlock *UnlockVault
	fyne.DoAndWait(func() { secondUnlock = window.Canvas().Content().(*UnlockVault) })
	fyne.DoAndWait(func() { firstCancel(timeoutErr, true) })
	var currentContent fyne.CanvasObject
	fyne.DoAndWait(func() { currentContent = window.Canvas().Content() })
	require.NotSame(t, firstUnlock, secondUnlock)
	require.Same(t, secondUnlock, currentContent, "a delayed timeout must not restore stale content")

	fyne.DoAndWait(func() { fynetest.Tap(findUnlockBackButton(secondUnlock.content)) })
	require.EqualError(t, <-secondResult, "vault unlock cancelled")
}

func TestLockAllVaultsCancelsAgentUnlock(t *testing.T) {
	application, _, targetVault, window := newAgentUnlockTestApp(t)
	targetVaultID := targetVault.Accounts[0].ID
	result := startAgentVaultUnlock(t, application, targetVaultID, agent.Requester{})
	var unlock *UnlockVault
	fyne.DoAndWait(func() {
		unlock = window.Canvas().Content().(*UnlockVault)
		unlock.password.SetText("unlock password")
	})

	fyne.DoAndWait(application.lockAllVaults)
	require.EqualError(t, <-result, "vault unlock cancelled")

	fyne.DoAndWait(func() { unlock.onUnlocked(targetVault) })
	var password string
	fyne.DoAndWait(func() { password = unlock.password.Text })
	require.Empty(t, password)
	require.Nil(t, application.vault, "a late unlock completion must not reopen the vault")
	require.Empty(t, application.unlockedVault)
	require.Empty(t, application.client.(*unlockLifecycleAgent).opened)
	require.Same(t, application.main, window.Content())
}

type unlockLifecycleAgent struct {
	lifecycleAgent
	registered []string
}

func (a *unlockLifecycleAgent) AddSSHKey(_ crypto.PrivateKey, _ string, vaultID, sessionID string) error {
	a.registered = append(a.registered, vaultID+":"+sessionID)
	return nil
}

func TestAgentUnlockCallbackRejectsUnknownVaultID(t *testing.T) {
	application, currentVault, _, window := newAgentUnlockTestApp(t)
	previousMainContent := application.main.Content
	previousWindowContent := window.Content()

	err := application.unlockVaultForAgent("missing-vault-id", agent.Requester{})

	require.ErrorContains(t, err, "vault \"missing-vault-id\" does not exist")
	require.Same(t, currentVault, application.vault)
	require.Same(t, previousMainContent, application.main.Content)
	require.Same(t, previousWindowContent, window.Content())
}

// TestBrowserAuthorizationPromptsAndDenyCompletesRequest checks the visible consent flow.
func TestBrowserAuthorizationPromptsAndDenyCompletesRequest(t *testing.T) {
	application, currentVault, _, window := newAgentUnlockTestApp(t)
	vaultID := currentVault.Accounts[0].ID
	require.NoError(t, application.storage.SetVaultBrowserIntegration(vaultID, true))
	result := make(chan browserConsentResult, 1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	go func() {
		generation, code := application.authorizeBrowserForAgent(ctx, 0, browser.DefaultBrowserName)
		result <- browserConsentResult{generation: generation, code: code}
	}()
	fyne.DoAndWait(func() {})
	require.Eventually(t, func() bool {
		var visible bool
		fyne.DoAndWait(func() { visible = application.browserConsent != nil })
		return visible
	}, time.Second, time.Millisecond*10)
	var consent *browserConsent
	fyne.DoAndWait(func() { consent = application.browserConsent })
	require.NotNil(t, consent)
	var dialogWidth float32
	var events []string
	fyne.DoAndWait(func() {
		dialogWidth = consent.dialog.MinSize().Width
		events = append(events, application.win.(*agentUnlockTestWindow).events...)
		consent.dialog.Hide()
	})
	require.True(t, dialogWidth > 0)
	require.Equal(t, []string{"show", "focus"}, events)
	response := <-result
	require.Zero(t, response.generation)
	require.Equal(t, browser.CodeAuthorizationDenied, response.code)
	fyne.DoAndWait(func() {
		require.Nil(t, application.browserConsent)
		require.Same(t, window, application.win.(*agentUnlockTestWindow).Window)
	})
}

// TestBrowserAuthorizationIgnoresLateAllowAfterDenial ignores a late allow after denial.
func TestBrowserAuthorizationIgnoresLateAllowAfterDenial(t *testing.T) {
	application, currentVault, _, _ := newAgentUnlockTestApp(t)
	require.NoError(t, application.storage.SetVaultBrowserIntegration(currentVault.Accounts[0].ID, true))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan browserConsentResult, 1)
	go func() {
		generation, code := application.authorizeBrowserForAgent(ctx, 0, browser.DefaultBrowserName)
		result <- browserConsentResult{generation: generation, code: code}
	}()
	waitForBrowserConsent(t, application)
	var consent *browserConsent
	fyne.DoAndWait(func() { consent = application.browserConsent })
	fyne.DoAndWait(func() { consent.dialog.Hide() })
	response := <-result
	require.Equal(t, browser.CodeAuthorizationDenied, response.code)
	fyne.DoAndWait(func() {
		application.resolveBrowserConsent(ctx, consent, true)
		require.Zero(t, application.browserGeneration)
		require.Nil(t, application.browserConsent)
	})
}

// TestBrowserAuthorizationRejectsDisabledPreferenceAndBusyApplication checks
// when authorization is unavailable.
func TestBrowserAuthorizationRejectsDisabledPreferenceAndBusyApplication(t *testing.T) {
	application, currentVault, _, _ := newAgentUnlockTestApp(t)
	result := startBrowserAuthorization(t, application)
	response := <-result
	require.Zero(t, response.generation)
	require.Equal(t, browser.CodeNoEligibleVault, response.code)

	var events []string
	fyne.DoAndWait(func() { events = application.win.(*agentUnlockTestWindow).events })
	require.Equal(t, []string{"show", "focus"}, events)

	require.NoError(t, application.storage.SetVaultBrowserIntegration(currentVault.Accounts[0].ID, true))
	fyne.DoAndWait(func() { application.attachmentBusy = true })
	result = startBrowserAuthorization(t, application)
	response = <-result
	require.Zero(t, response.generation)
	require.Equal(t, browser.CodeApplicationBusy, response.code)
	fyne.DoAndWait(func() { events = application.win.(*agentUnlockTestWindow).events })
	require.Equal(t, []string{"show", "focus"}, events)
}

// TestBrowserAuthorizationRejectsOtherBusyOperations checks other GUI
// operations that block authorization.
func TestBrowserAuthorizationRejectsOtherBusyOperations(t *testing.T) {
	cases := []struct {
		name string
		busy func(*app)
	}{
		{name: "Sync", busy: func(a *app) { a.syncRun = &syncConnectRun{} }},
		{name: "vault deletion", busy: func(a *app) { a.deletingVault = true }},
		{name: "password change", busy: func(a *app) { a.passwordChange = &masterPasswordView{} }},
		{name: "pending lock", busy: func(a *app) { a.pendingLock = true }},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			application, vault, _, _ := newAgentUnlockTestApp(t)
			require.NoError(t, application.storage.SetVaultBrowserIntegration(vault.Accounts[0].ID, true))
			fyne.DoAndWait(func() { testCase.busy(application) })
			response := <-startBrowserAuthorization(t, application)
			require.Zero(t, response.generation)
			require.Equal(t, browser.CodeApplicationBusy, response.code)
		})
	}
}

// TestBrowserAuthorizationFailsClosedOnMalformedVaultMetadata stops when it cannot read vault metadata.
func TestBrowserAuthorizationFailsClosedOnMalformedVaultMetadata(t *testing.T) {
	application, currentVault, _, _ := newAgentUnlockTestApp(t)
	vaultID := currentVault.Accounts[0].ID
	require.NoError(t, application.storage.SetVaultBrowserIntegration(vaultID, true))
	decodedID, err := base64.RawURLEncoding.Strict().DecodeString(vaultID)
	require.NoError(t, err)
	filesystemID := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(decodedID))
	metadataPath := filepath.Join(application.storage.Root(), "storage", filesystemID, "metadata.json")
	require.NoError(t, os.WriteFile(metadataPath, []byte("not json"), 0o600))
	result := startBrowserAuthorization(t, application)
	response := <-result
	require.Zero(t, response.generation)
	require.Equal(t, browser.CodeIntegrationUnavailable, response.code)
	var dialogVisible bool
	fyne.DoAndWait(func() { dialogVisible = application.browserConsent != nil })
	require.False(t, dialogVisible)
}

// TestBrowserAuthorizationSurvivesLockAll checks that only new connections need an unlocked vault.
func TestBrowserAuthorizationSurvivesLockAll(t *testing.T) {
	application, currentVault, _, _ := newAgentUnlockTestApp(t)
	vaultID := currentVault.Accounts[0].ID
	require.NoError(t, application.storage.SetVaultBrowserIntegration(vaultID, true))
	result := startBrowserAuthorization(t, application)
	var consent *browserConsent
	fyne.DoAndWait(func() { consent = application.browserConsent })
	require.NotNil(t, consent)
	fyne.DoAndWait(func() { consent.dialog.Confirm() })
	response := <-result
	require.Empty(t, response.code)
	require.NotZero(t, response.generation)
	var guiGeneration uint64
	fyne.DoAndWait(func() { guiGeneration = application.browserGeneration })
	require.Equal(t, response.generation, guiGeneration)
	authorizedGeneration := response.generation

	// A second connection cannot gain access if eligibility changes before Allow.
	pending := startBrowserAuthorization(t, application)
	require.NoError(t, application.storage.SetVaultBrowserIntegration(vaultID, false))
	fyne.DoAndWait(func() { application.browserConsent.dialog.Confirm() })
	require.Equal(t, browser.CodeNoEligibleVault, (<-pending).code)
	require.NoError(t, application.storage.SetVaultBrowserIntegration(vaultID, true))

	pending = startBrowserAuthorization(t, application)
	fyne.DoAndWait(application.lockAllVaults)
	require.Equal(t, browser.CodeAuthorizationCancelled, (<-pending).code)
	reused := <-startBrowserAuthorizationGeneration(t, application, authorizedGeneration)
	require.Empty(t, reused.code)
	require.Equal(t, authorizedGeneration, reused.generation)

	var lockedView fyne.CanvasObject
	fyne.DoAndWait(func() {
		application.win.(*agentUnlockTestWindow).events = nil
		lockedView = application.win.Content()
	})
	rejected := startBrowserAuthorization(t, application)
	response = <-rejected
	require.Zero(t, response.generation)
	require.Equal(t, browser.CodeNoEligibleVault, response.code)
	var events []string
	var view fyne.CanvasObject
	var unlocked int
	fyne.DoAndWait(func() {
		events = application.win.(*agentUnlockTestWindow).events
		view = application.win.Content()
		unlocked = len(application.unlockedVault)
		consent = application.browserConsent
	})
	require.Equal(t, []string{"show", "focus"}, events)
	require.Same(t, lockedView, view)
	require.Zero(t, unlocked)
	require.Nil(t, consent)

	fyne.DoAndWait(func() { application.unlockedVault[vaultID] = currentVault })
	reauthorized := startBrowserAuthorizationGeneration(t, application, authorizedGeneration)
	fyne.DoAndWait(func() { consent = application.browserConsent })
	require.Nil(t, consent)
	response = <-reauthorized
	require.Empty(t, response.code)
	require.Equal(t, authorizedGeneration, response.generation)
	fyne.DoAndWait(func() { guiGeneration = application.browserGeneration })
	require.Equal(t, response.generation, guiGeneration)
}

// TestBrowserAuthorizationSurvivesLockingOneOfTwoUnlockedVaults keeps consent
// while another vault stays open.
func TestBrowserAuthorizationSurvivesLockingOneOfTwoUnlockedVaults(t *testing.T) {
	application, firstVault, secondVault, _ := newAgentUnlockTestApp(t)
	firstID := firstVault.Accounts[0].ID
	secondID := secondVault.Accounts[0].ID
	fyne.DoAndWait(func() { application.unlockedVault[secondID] = secondVault })
	require.NoError(t, application.storage.SetVaultBrowserIntegration(firstID, true))
	require.NoError(t, application.storage.SetVaultBrowserIntegration(secondID, true))
	result := startBrowserAuthorization(t, application)
	var consent *browserConsent
	fyne.DoAndWait(func() { consent = application.browserConsent })
	require.NotNil(t, consent)
	fyne.DoAndWait(func() { consent.dialog.Confirm() })
	authorized := <-result
	require.Empty(t, authorized.code)

	fyne.DoAndWait(func() { application.removeUnlockedVault(firstID) })
	var secondVaultUnlocked bool
	var guiGeneration uint64
	fyne.DoAndWait(func() {
		_, secondVaultUnlocked = application.unlockedVault[secondID]
		guiGeneration = application.browserGeneration
	})
	require.True(t, secondVaultUnlocked)
	require.Equal(t, authorized.generation, guiGeneration)
	reused := make(chan browserConsentResult, 1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	go func() {
		generation, code := application.authorizeBrowserForAgent(ctx, authorized.generation, browser.DefaultBrowserName)
		reused <- browserConsentResult{generation: generation, code: code}
	}()
	response := <-reused
	require.Empty(t, response.code)
	require.Equal(t, authorized.generation, response.generation)
}

// TestBrowserAuthorizationCancellationTimeoutAndOverlap checks cancellation,
// timeouts, and simultaneous requests.
func TestBrowserAuthorizationCancellationTimeoutAndOverlap(t *testing.T) {
	application, currentVault, _, _ := newAgentUnlockTestApp(t)
	require.NoError(t, application.storage.SetVaultBrowserIntegration(currentVault.Accounts[0].ID, true))

	cancelCtx, cancel := context.WithCancel(context.Background())
	cancelled := make(chan browserConsentResult, 1)
	go func() {
		generation, code := application.authorizeBrowserForAgent(cancelCtx, 0, browser.DefaultBrowserName)
		cancelled <- browserConsentResult{generation: generation, code: code}
	}()
	waitForBrowserConsent(t, application)
	var cancelledConsent *browserConsent
	fyne.DoAndWait(func() { cancelledConsent = application.browserConsent })
	cancel()
	require.Equal(t, browser.CodeAuthorizationCancelled, (<-cancelled).code)
	fyne.DoAndWait(func() {
		application.resolveBrowserConsent(cancelCtx, cancelledConsent, true)
		require.Nil(t, application.browserConsent)
		require.Zero(t, application.browserGeneration)
	})

	timeoutCtx := newBrowserDeadlineContext()
	timedOut := make(chan browserConsentResult, 1)
	go func() {
		generation, code := application.authorizeBrowserForAgent(timeoutCtx, 0, browser.DefaultBrowserName)
		timedOut <- browserConsentResult{generation: generation, code: code}
	}()
	waitForBrowserConsent(t, application)
	var timedOutConsent *browserConsent
	fyne.DoAndWait(func() { timedOutConsent = application.browserConsent })
	timeoutCtx.expire()
	require.Equal(t, browser.CodeAuthorizationTimeout, (<-timedOut).code)
	fyne.DoAndWait(func() {
		application.resolveBrowserConsent(timeoutCtx, timedOutConsent, true)
		require.Nil(t, application.browserConsent)
		require.Zero(t, application.browserGeneration)
	})

	first := startBrowserAuthorization(t, application)
	var consent *browserConsent
	fyne.DoAndWait(func() { consent = application.browserConsent })
	require.NotNil(t, consent)
	second := startBrowserAuthorization(t, application)
	require.Equal(t, browser.CodeApplicationBusy, (<-second).code)
	fyne.DoAndWait(func() { consent.dialog.Hide() })
	require.Equal(t, browser.CodeAuthorizationDenied, (<-first).code)
}

// TestBrowserAuthorizationIgnoresLateAllowAfterLockAll checks that cancelled consent stays cancelled.
func TestBrowserAuthorizationIgnoresLateAllowAfterLockAll(t *testing.T) {
	application, currentVault, _, _ := newAgentUnlockTestApp(t)
	require.NoError(t, application.storage.SetVaultBrowserIntegration(currentVault.Accounts[0].ID, true))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan browserConsentResult, 1)
	go func() {
		generation, code := application.authorizeBrowserForAgent(ctx, 0, browser.DefaultBrowserName)
		result <- browserConsentResult{generation: generation, code: code}
	}()
	waitForBrowserConsent(t, application)
	var consent *browserConsent
	fyne.DoAndWait(func() {
		consent = application.browserConsent
		application.lockAllVaults()
	})
	require.Equal(t, browser.CodeAuthorizationCancelled, (<-result).code)
	var generation uint64
	fyne.DoAndWait(func() {
		generation = application.browserGeneration
		application.resolveBrowserConsent(ctx, consent, true)
		require.Nil(t, application.browserConsent)
		require.Equal(t, generation, application.browserGeneration)
	})
}

// browserDeadlineContext lets a test trigger a consent deadline.
type browserDeadlineContext struct {
	done chan struct{}
}

// newBrowserDeadlineContext creates a context whose deadline the test can trigger.
func newBrowserDeadlineContext() *browserDeadlineContext {
	return &browserDeadlineContext{done: make(chan struct{})}
}

// Deadline reports the test deadline required by context.Context.
func (c *browserDeadlineContext) Deadline() (time.Time, bool) {
	return time.Unix(1, 0), true
}

// Done closes when the test expires the context.
func (c *browserDeadlineContext) Done() <-chan struct{} { return c.done }

// Err reports deadline expiry after Done closes.
func (c *browserDeadlineContext) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

// Value supplies no context values.
func (*browserDeadlineContext) Value(any) any { return nil }

// expire makes the context report a deadline error.
func (c *browserDeadlineContext) expire() { close(c.done) }

// TestBrowserAuthorizationShutdownCancelsPendingDialog checks GUI shutdown cancellation.
func TestBrowserAuthorizationShutdownCancelsPendingDialog(t *testing.T) {
	application, currentVault, _, _ := newAgentUnlockTestApp(t)
	require.NoError(t, application.storage.SetVaultBrowserIntegration(currentVault.Accounts[0].ID, true))
	result := startBrowserAuthorization(t, application)
	var before uint64
	fyne.DoAndWait(func() { before = application.browserGeneration })
	fyne.DoAndWait(application.stopBrowserAuthorization)
	response := <-result
	require.Zero(t, response.generation)
	require.Equal(t, browser.CodeAuthorizationCancelled, response.code)
	fyne.DoAndWait(func() {
		require.True(t, application.browserStopped)
		require.Greater(t, application.browserGeneration, before)
		require.Nil(t, application.browserConsent)
	})
}

// waitForBrowserConsent checks for the dialog on the Fyne thread with a timeout.
func waitForBrowserConsent(t *testing.T, application *app) {
	t.Helper()
	require.Eventually(t, func() bool {
		var pending bool
		fyne.DoAndWait(func() { pending = application.browserConsent != nil })
		return pending
	}, time.Second, time.Millisecond*10)
}

// startBrowserAuthorization starts a request that has no prior consent.
func startBrowserAuthorization(t *testing.T, application *app) <-chan browserConsentResult {
	return startBrowserAuthorizationGeneration(t, application, 0)
}

// startBrowserAuthorizationGeneration starts a request with a prior GUI generation.
func startBrowserAuthorizationGeneration(t *testing.T, application *app, generation uint64) <-chan browserConsentResult {
	t.Helper()
	result := make(chan browserConsentResult, 1)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	t.Cleanup(cancel)
	go func() {
		resultGeneration, code := application.authorizeBrowserForAgent(ctx, generation, browser.DefaultBrowserName)
		result <- browserConsentResult{generation: resultGeneration, code: code}
	}()
	fyne.DoAndWait(func() {})
	require.Eventually(t, func() bool {
		var pending bool
		fyne.DoAndWait(func() { pending = application.browserConsent != nil })
		return pending || len(result) != 0
	}, time.Second, time.Millisecond*10)
	return result
}

func newAgentUnlockTestApp(t *testing.T) (*app, *model.Vault, *model.Vault, fyne.Window) {
	t.Helper()
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	var window fyne.Window
	fyne.DoAndWait(func() { window = driver.NewWindow("Paw") })
	t.Cleanup(func() { fyne.DoAndWait(window.Close) })
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	currentVault := test.CreateVault(t, store, "Current")
	targetVault := test.CreateVaultWithPassword(t, store, "Target", "unlock password")
	previousMainContent := widget.NewLabel("current vault view")
	client := &unlockLifecycleAgent{}
	var application *app
	viewInstalled := make(chan struct{}, 1)
	fyne.DoAndWait(func() {
		application = &app{
			win:           window,
			main:          container.NewVScroll(previousMainContent),
			settings:      model.NewDefaultSettings(),
			storage:       store,
			unlockedVault: map[string]*model.Vault{currentVault.Accounts[0].ID: currentVault},
			agentSessions: make(map[string]string),
			vault:         currentVault,
			vaultID:       currentVault.Accounts[0].ID,
			filter:        make(map[string]*vaultFilterOptions),
			client:        client,
		}
		application.win = &agentUnlockTestWindow{
			Window:        window,
			viewInstalled: viewInstalled,
		}
		window.SetContent(application.main)
		window.Resize(fyne.NewSize(440, 650))
		window.Show()
	})
	return application, currentVault, targetVault, window
}

func startAgentVaultUnlock(t *testing.T, application *app, vaultID string, requester agent.Requester) <-chan error {
	t.Helper()
	unlockWindow, ok := application.win.(*agentUnlockTestWindow)
	require.True(t, ok)
	select {
	case <-unlockWindow.viewInstalled:
	default:
	}
	result := make(chan error, 1)
	go func() {
		result <- application.unlockVaultForAgent(vaultID, requester)
	}()
	select {
	case <-unlockWindow.viewInstalled:
	case err := <-result:
		result <- err
	case <-time.After(5 * time.Second):
		t.Fatal("agent unlock view was not installed")
	}
	return result
}

func findUnlockBackButton(object fyne.CanvasObject) *widget.Button {
	if button, ok := object.(*widget.Button); ok && button.Icon == icons.Back {
		return button
	}
	if contents, ok := object.(*fyne.Container); ok {
		for _, child := range contents.Objects {
			if button := findUnlockBackButton(child); button != nil {
				return button
			}
		}
	}
	return nil
}

func findUnlockMoreButton(object fyne.CanvasObject) *widget.Button {
	if button, ok := object.(*widget.Button); ok && button.Icon == icons.More {
		return button
	}
	if contents, ok := object.(*fyne.Container); ok {
		for _, child := range contents.Objects {
			if button := findUnlockMoreButton(child); button != nil {
				return button
			}
		}
	}
	return nil
}
