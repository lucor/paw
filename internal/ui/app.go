// SPDX-FileCopyrightText: 2022-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

// Package ui implements Paw's Fyne user interface.
package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"
	"github.com/godbus/dbus/v5"

	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/icon"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
)

const (
	// AppID represents the application ID
	AppID = "dev.lucor.paw"
	// AppTitle represents the application title
	AppTitle = "Paw"
	// DefaultWindowWidth is the default desktop window width in logical Fyne units.
	DefaultWindowWidth = 400
	// DefaultWindowHeight is the default desktop window height in logical Fyne units.
	DefaultWindowHeight = 640
)

// app owns Paw's Fyne-thread state, including browser consent and vault views.
type app struct {
	win      fyne.Window
	main     *container.Scroll
	settings *model.Settings
	storage  *storage.FileStorage

	unlockedVault map[string]*model.Vault
	agentSessions map[string]string

	vault           *model.Vault
	vaultID         string
	vaultSection    int
	filterListByTag func(string)
	settingsVaultID string
	passwordChange  *masterPasswordView
	biometrics      fyne.Biometrics
	biometric       *biometricSetting
	biometricBusy   bool
	unlockWorker    *UnlockVault
	unlockClosed    bool
	deletingVault   bool

	filter        map[string]*vaultFilterOptions
	audit         *PasswordAudit
	detailCancel  context.CancelFunc
	codesCancel   context.CancelFunc
	codesView     *codesView
	preparedCodes *codesView
	sshEditor     *SSHKeyEditor
	autoLock      *backgroundAutoLock
	detailClear   func()
	// Only this exact screen may be replaced while detail cleanup is pending.
	currentDetail fyne.CanvasObject

	attachmentBusy       bool
	pendingLock          bool
	pendingLockAllVaults bool
	syncRun              *syncConnectRun

	// Paw agent client
	client            agent.PawAgent
	cancelAgentUnlock func(error, bool)
	// Browser consent fields belong to the Fyne thread.
	browserConsent    *browserConsent
	browserGeneration uint64
	browserStopped    bool
}

// MakeApp builds Paw's main Fyne interface and returns its GUI agent callbacks.
func MakeApp(s *storage.FileStorage, w fyne.Window) (fyne.CanvasObject, agent.GUICallbacks) {
	settings, err := s.LoadSettings()
	if err != nil {
		dialog.NewError(err, w)
	}

	a := &app{
		biometrics:    fyne.CurrentApp().Biometrics(),
		settings:      settings,
		filter:        make(map[string]*vaultFilterOptions),
		storage:       s,
		unlockedVault: make(map[string]*model.Vault),
		agentSessions: make(map[string]string),
		win:           w,
	}
	if a.settings == nil {
		a.settings = model.NewDefaultSettings()
	}
	a.autoLock = newBackgroundAutoLock(a.lockAllVaults)
	if c, err := agent.NewClient(s.SocketPawPath()); err == nil {
		a.client = c
	}
	a.configureAutoLock(a.settings.AutoLock)
	fyne.CurrentApp().Lifecycle().SetOnExitedForeground(func() { fyne.Do(a.autoLock.exitedForeground) })
	// enteredForeground waits for the native window before starting a biometric prompt.
	enteredForeground := func() {
		fyne.Do(func() {
			a.autoLock.enteredForeground()
			a.resumeVaultUnlock()
		})
	}
	fyne.CurrentApp().Lifecycle().SetOnEnteredForeground(enteredForeground)
	// Close the password prompt even if the driver stops dispatching shortly afterward.
	w.SetOnClosed(func() {
		a.stopBrowserAuthorization()
		a.unlockClosed = true
		a.clearUnlockPassword()
		a.closeBiometricSetting()
	})
	fyne.CurrentApp().Lifecycle().SetOnStopped(func() {
		fyne.Do(func() {
			a.stopBrowserAuthorization()
			a.unlockClosed = true
			a.clearUnlockPassword()
			a.closeBiometricSetting()
			a.closeSyncConnect()
			a.autoLock.close()
			a.revokeAgentSessions()
			if a.client != nil {
				_ = a.client.Close()
				a.client = nil
			}
		})
	})

	a.updateMainMenu()
	if a.settings != nil {
		installPawTheme(a.settings.Theme)
	}

	a.main = a.makeApp()
	a.makeSysTray()

	return a.main, agent.GUICallbacks{
		UnlockVault:      a.unlockVaultForAgent,
		AuthorizeBrowser: a.authorizeBrowserForAgent,
		SearchBrowser:    a.searchBrowserForAgent,
		GetLogin:         a.getLoginForAgent,
		OpenVault:        a.openVaultForAgent,
		ViewLogin:        a.viewLoginForAgent,
		NewLogin:         a.newLoginForAgent,
		AddLoginWebsite:  a.addLoginWebsiteForAgent,
	}
}

// agentClient returns the configured agent client when it is available.
func (a *app) agentClient() agent.PawAgent {
	if a.client != nil {
		return a.client
	}
	c, err := agent.NewClient(a.storage.SocketPawPath())
	if err != nil {
		slog.Warn("agent not available", "component", "ui", "error", err)
		return nil
	}
	a.client = c
	return c
}

func (a *app) invalidateAgentClient(err error) {
	if !agent.IsConnectionError(err) {
		return
	}
	a.clearAgentAuthorization()
}

func (a *app) clearAgentAuthorization() {
	if a.client != nil {
		_ = a.client.Close()
		a.client = nil
	}
	clear(a.agentSessions)
}

func (a *app) authorizeAgentVault(vaultID string) {
	if _, ok := a.agentSessions[vaultID]; ok {
		return
	}
	c := a.agentClient()
	if c == nil {
		return
	}
	sessionID, err := c.Unlock(vaultID, nil, 0)
	if err != nil && agent.IsConnectionError(err) {
		a.invalidateAgentClient(err)
		if c = a.agentClient(); c != nil {
			sessionID, err = c.Unlock(vaultID, nil, 0)
		}
	}
	if err != nil {
		a.invalidateAgentClient(err)
		slog.Warn("could not authorize SSH keys for vault", "component", "ui", "error", err)
		return
	}
	a.agentSessions[vaultID] = sessionID
}

func (a *app) revokeAgentSession(vaultID string) {
	sessionID, ok := a.agentSessions[vaultID]
	if !ok {
		return
	}
	if c := a.agentClient(); c != nil {
		if err := c.Revoke(vaultID, sessionID); err != nil {
			a.clearAgentAuthorization()
			slog.Warn("could not revoke SSH key authorization", "component", "ui", "error", err)
		}
	}
	delete(a.agentSessions, vaultID)
}

func (a *app) revokeAgentSessions() {
	for vaultID := range a.agentSessions {
		a.revokeAgentSession(vaultID)
	}
}

// makeSysTray configures the system tray when the desktop supports it.
func (a *app) makeSysTray() {
	if desk, ok := fyne.CurrentApp().(desktop.App); ok {
		if err := checkStatusNotifierWatcher(); err != nil {
			slog.Warn("systray not available", "component", "ui", "error", err)
			return
		}
		a.win.SetCloseIntercept(func() {
			a.cancelBrowserConsent()
			a.win.Hide()
		})
		menu := fyne.NewMenu("Vaults", a.makeVaultMenuItems()...)
		desk.SetSystemTrayMenu(menu)
		desk.SetSystemTrayIcon(icon.PawSystray)
	}
}

// makeApp selects the initial vault screen.
func (a *app) makeApp() *container.Scroll {
	vaults, err := a.storage.Vaults()
	if err != nil {
		slog.Error("could not load vaults", "component", "ui", "error", err)
		dialog.ShowError(err, a.win)
		return container.NewVScroll(widget.NewLabel("Could not load vaults."))
	}

	var o fyne.CanvasObject
	var chooseAnother func()
	if len(vaults) >= 2 {
		chooseAnother = func() { a.showVaultSelector(vaults) }
	}

	switch len(vaults) {
	case 0:
		o = NewAddVault(AddVaultOptions{
			Create:  a.showCreateVaultView,
			Restore: a.showRestoreVaultView,
			Clone:   a.showCloneView,
		})
	case 1:
		o = a.makeUnlockVaultView(vaults[0], nil, nil)
	default:
		if a.settings != nil && a.settings.StartupVault == model.StartupVaultLastUsed && a.settings.LastVaultID != "" {
			if info, err := model.FindVaultInfo(vaults, a.settings.LastVaultID); err == nil {
				o = a.makeUnlockVaultView(info, nil, chooseAnother)
				break
			}
		}
		o = a.makeSelectVaultView(vaults)
	}
	return container.NewVScroll(o)
}

// setVaultViewByInfo selects the unlocked vault or displays its unlock screen.
func (a *app) setVaultViewByInfo(info model.VaultInfo, back, chooseAnother func()) {
	if a.attachmentBusy {
		return
	}
	if a.settingsVaultID != "" {
		return
	}
	if a.stopSyncConnectBefore(func() { a.setVaultViewByInfo(info, back, chooseAnother) }) {
		return
	}
	if a.cancelAgentUnlock != nil {
		a.cancelAgentUnlock(errors.New("vault unlock cancelled"), false)
	}
	a.clearUnlockPassword()
	a.closeItemDetail()
	a.closePasswordAudit()
	a.closeCodesView()
	vault, ok := a.unlockedVault[info.ID]
	if !ok {
		a.vault = nil
		a.main.Content = a.makeUnlockVaultView(info, back, chooseAnother)
		a.main.Refresh()
		a.setWindowTitle()
		a.showCurrentVaultView()
		return
	}
	a.setVaultView(vault, info.ID)
	a.showCurrentVaultView()
}

// addSSHKeyToAgent adds a configured SSH item to the agent.
func (a *app) addSSHKeyToAgent(item *model.Item) error {
	if item.Metadata.Type != model.SSHKeyItemType || !item.Metadata.AddToAgent {
		return nil
	}
	credential, err := item.SSHKey()
	if err != nil {
		return err
	}
	key, _, err := model.ParseSSHKey(credential)
	if err != nil {
		return err
	}
	if c := a.agentClient(); c != nil {
		err := c.AddSSHKey(key, credential.KeyComment, a.vaultID, a.agentSessions[a.vaultID])
		a.invalidateAgentClient(err)
		return err
	}
	return nil
}

// removeSSHKeyFromAgent removes an SSH item's public key from the agent.
func (a *app) removeSSHKeyFromAgent(item *model.Item) error {
	if item.Metadata.Type != model.SSHKeyItemType {
		return nil
	}
	credential, err := item.SSHKey()
	if err != nil {
		return err
	}
	_, publicKey, err := model.ParseSSHKey(credential)
	if err != nil {
		return err
	}
	if c := a.agentClient(); c != nil {
		err := c.RemoveSSHKey(publicKey, a.vaultID)
		a.invalidateAgentClient(err)
		return err
	}
	return nil
}

// addSSHKeysToAgent adds configured SSH items from the current vault.
func (a *app) addSSHKeysToAgent() {
	summaries, err := a.vault.SSHAgentItems()
	if err != nil {
		slog.Error("could not list SSH keys for agent", "component", "ui", "error", err)
		return
	}
	for _, summary := range summaries {
		item, err := a.storage.LoadItem(a.vault, summary.ID)
		if err != nil {
			slog.Warn("could not load SSH key for agent", "component", "ui", "error", err)
			continue
		}
		err = a.addSSHKeyToAgent(item)
		if err != nil {
			slog.Warn("could not add SSH key to agent", "component", "ui", "error", err)
		}
	}
}

// setVaultView selects the vault and remembers it as unlocked.
func (a *app) setVaultView(vault *model.Vault, vaultID string) {
	_, alreadyUnlocked := a.unlockedVault[vaultID]
	a.closeBiometricSetting()
	a.closeItemDetail()
	a.closePasswordAudit()
	if a.vaultID != "" && a.vaultID != vaultID {
		if filter := a.filter[a.vaultID]; filter != nil {
			filter.Tag = ""
		}
		if filter := a.filter[vaultID]; filter != nil {
			filter.Tag = ""
		}
	}
	a.vault = vault
	a.vaultID = vaultID
	a.unlockedVault[vaultID] = vault
	if !alreadyUnlocked {
		a.authorizeAgentVault(vaultID)
		a.addSSHKeysToAgent()
	}
	if a.settings != nil && a.settings.LastVaultID != vaultID {
		if err := a.storage.UpdateSettings(func(settings *model.Settings) error {
			settings.LastVaultID = vaultID
			return nil
		}); err != nil {
			slog.Warn("could not save last used vault", "component", "ui", "error", err)
		} else {
			a.settings.LastVaultID = vaultID
		}
	}
	a.main.Content = a.makeCurrentVaultView()
	a.main.Refresh()
	a.setWindowTitle()
}

// showAuditPasswordView opens the password audit screen.
func (a *app) showAuditPasswordView() {
	if a.stopSyncConnectBefore(a.showAuditPasswordView) {
		return
	}
	a.closeItemDetail()
	if a.vault == nil {
		return
	}
	a.closePasswordAudit()
	a.win.SetContent(a.makeAuditPasswordView())
}

// showCurrentVaultView displays the selected vault or its unlock screen.
func (a *app) showCurrentVaultView() {
	if a.stopSyncConnectBefore(a.showCurrentVaultView) {
		return
	}
	a.closeBiometricSetting()
	a.closeMasterPasswordView()
	a.closeItemDetail()
	a.closePasswordAudit()
	a.win.SetContent(a.main)
	a.resumeVaultUnlock()
}

// setWindowTitle updates the title to match the current vault state.
func (a *app) setWindowTitle() {
	title := "Paw"
	if a.vault != nil {
		name, _ := a.vault.Name()
		title = name + " - " + title
	}
	a.win.SetTitle(title)
}

// showItemView reports whether the detail opened or construction fell back to the list.
func (a *app) showItemView(item *model.Item) bool {
	a.showItemViewWithBack(item, nil)
	return a.currentDetail != nil && a.win.Content() == a.currentDetail
}

// showEditItemView opens the selected item's editor.
func (a *app) showEditItemView(item *model.Item, isNew bool) {
	a.closeItemDetail()
	a.win.SetContent(a.makeEditItemView(item, isNew))
	if isNew {
		a.win.Canvas().FocusNext()
	}
}

// showSettingsView opens the application settings.
func (a *app) showSettingsView() {
	if a.stopSyncConnectBefore(a.showSettingsView) {
		return
	}
	if a.cancelAgentUnlock != nil {
		a.cancelAgentUnlock(errors.New("vault unlock cancelled"), false)
	}
	a.clearUnlockPassword()
	a.closeBiometricSetting()
	a.closeItemDetail()
	a.closePasswordAudit()
	a.win.SetContent(a.makeSettingsView())
}

// clearUnlockPassword cancels pending ordinary unlock work and clears its input.
func (a *app) clearUnlockPassword() {
	if a.main == nil {
		return
	}
	if unlock, ok := a.main.Content.(*UnlockVault); ok {
		unlock.ClearPassword()
	}
}

// lockVault removes the current vault from the unlocked views.
func (a *app) lockVault() {
	if a.attachmentBusy {
		a.pendingLock = true
		return
	}
	if a.syncRun != nil {
		a.pendingLock = true
		a.stopSyncConnectBefore(a.lockVault)
		return
	}
	a.closeBiometricSetting()
	a.revokeAgentSession(a.vaultID)
	a.closeMasterPasswordView()
	a.settingsVaultID = ""
	a.closeItemDetail()
	a.closePasswordAudit()
	a.closeCodesView()
	a.removeUnlockedVault(a.vaultID)
	a.vault = nil
	a.vaultID = ""
	a.win.SetContent(a.main)
	a.showLockedVaultUnlock()
}

func (a *app) configureAutoLock(key string) {
	if a.autoLock != nil {
		a.autoLock.configure(key)
	}
}

// lockAllVaults locks every open vault and cancels pending prompts.
func (a *app) lockAllVaults() {
	if a.attachmentBusy {
		a.pendingLock = true
		a.pendingLockAllVaults = true
		return
	}
	if a.syncRun != nil {
		a.pendingLock = true
		a.pendingLockAllVaults = true
		a.stopSyncConnectBefore(a.lockAllVaults)
		return
	}
	if a.cancelAgentUnlock != nil {
		a.cancelAgentUnlock(errors.New("vault unlock cancelled"), false)
	}
	a.closeBiometricSetting()
	a.revokeAgentSessions()
	a.clearUnlockPassword()
	slog.Debug("locking unlocked vaults", "component", "ui", "count", len(a.unlockedVault))
	a.closeMasterPasswordView()
	a.settingsVaultID = ""
	a.closeItemDetail()
	a.closePasswordAudit()
	a.closeCodesView()
	a.unlockedVault = make(map[string]*model.Vault)
	a.cancelBrowserConsent()
	a.vault = nil
	a.vaultID = ""
	a.main.Content = a.makeApp().Content
	a.main.Refresh()
	a.win.SetContent(a.main)
	a.resumeVaultUnlock()
}

// showLockedVaultUnlock makes biometrics available without prompting during a lock.
func (a *app) showLockedVaultUnlock() {
	if u, ok := a.main.Content.(*UnlockVault); ok {
		u.biometricManual = true
		u.form.Show()
		a.resumeVaultUnlock()
	}
}

// closeCodesView clears the codes and drops the view for the old vault.
func (a *app) closeCodesView() {
	a.hideCodesView()
	a.preparedCodes = nil
}

// hideCodesView clears codes while keeping the list for the next visit.
func (a *app) hideCodesView() {
	if a.codesCancel != nil {
		a.codesCancel()
		a.codesCancel = nil
	}
	if a.codesView != nil {
		a.codesView.Clear()
		a.codesView = nil
	}
}

// closeItemDetail stops updates when leaving an entry or locking its vault.
func (a *app) closeItemDetail() {
	a.currentDetail = nil
	if a.detailCancel != nil {
		a.detailCancel()
		a.detailCancel = nil
	}
	if a.detailClear != nil {
		a.detailClear()
		a.detailClear = nil
	}
	if a.sshEditor != nil {
		a.sshEditor.ClearSensitive()
		a.sshEditor = nil
	}
}

// closePasswordAudit discards the active vault's transient audit session.
func (a *app) closePasswordAudit() {
	if a.audit != nil {
		a.audit.Close()
		a.audit = nil
	}
}

// refreshCurrentView redraws the current vault screen.
func (a *app) refreshCurrentView() {
	a.main.Content = a.makeCurrentVaultView()
	a.main.Refresh()
}

// checkStatusNotifierWatcher checks if the StatusNotifierWatcher is available on the supported unix system
func checkStatusNotifierWatcher() error {
	// systrayUnixSupportedOSes list the supported unix system by https://github.com/fyne-io/systray
	// see: https://github.com/fyne-io/systray/blob/master/systray_unix.go#L1
	systrayUnixSupportedOSes := map[string]bool{
		"linux":   true,
		"freebsd": true,
		"openbsd": true,
		"netbsd":  true,
	}
	if !systrayUnixSupportedOSes[runtime.GOOS] {
		return nil
	}
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return fmt.Errorf("failed to connect to session bus: %w", err)
	}
	defer conn.Close()

	obj := conn.Object("org.kde.StatusNotifierWatcher", "/StatusNotifierWatcher")
	call := obj.Call("org.kde.StatusNotifierWatcher.RegisterStatusNotifierItem", 0, "/StatusNotifierItem")
	return call.Err
}
