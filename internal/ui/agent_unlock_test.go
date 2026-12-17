// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"bytes"
	"crypto"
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
	var titleTheme, bodyTheme fyne.Theme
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
				case "SSH authentication request":
					titleTheme = label.Theme()
				case "Unlock this vault to continue.":
					bodyTheme = label.Theme()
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
	require.NotNil(t, titleTheme)
	require.Same(t, titleTheme, bodyTheme)
	require.Zero(t, titleTheme.Size(theme.SizeNameInnerPadding))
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

func newAgentUnlockTestApp(t *testing.T) (*app, *model.Vault, *model.Vault, fyne.Window) {
	t.Helper()
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Paw")
	t.Cleanup(window.Close)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	currentVault := test.CreateVault(t, store, "Current")
	targetVault := test.CreateVaultWithPassword(t, store, "Target", "unlock password")
	previousMainContent := widget.NewLabel("current vault view")
	client := &unlockLifecycleAgent{}
	application := &app{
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
	viewInstalled := make(chan struct{}, 1)
	application.win = &agentUnlockTestWindow{
		Window:        window,
		viewInstalled: viewInstalled,
	}
	window.SetContent(application.main)
	window.Resize(fyne.NewSize(440, 650))
	window.Show()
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
