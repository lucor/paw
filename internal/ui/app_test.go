// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"crypto"
	"errors"
	"net"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/cli"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
	"go.lucor.dev/paw/internal/ui/assets/icons"
	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"
)

type lifecycleAgent struct {
	agent.PawAgent
	revoked         []string
	opened          []string
	locked          []string
	added           []string
	beforeAdd       func()
	removed         []string
	updatedComments []string
	updateErr       error
	revokeErr       error
	deleted         []string
	deleteErr       error
	closed          int
}

func (a *lifecycleAgent) Revoke(vaultID, sessionID string) error {
	a.revoked = append(a.revoked, vaultID+":"+sessionID)
	if a.PawAgent != nil {
		return a.PawAgent.Revoke(vaultID, sessionID)
	}
	return a.revokeErr
}

func (a *lifecycleAgent) DeleteVault(vaultID string) error {
	a.deleted = append(a.deleted, vaultID)
	if a.PawAgent != nil {
		return a.PawAgent.DeleteVault(vaultID)
	}
	return a.deleteErr
}

func (a *lifecycleAgent) Lock(vaultID string) error {
	a.locked = append(a.locked, vaultID)
	return nil
}

func (a *lifecycleAgent) Close() error {
	a.closed++
	return nil
}

func (a *lifecycleAgent) Unlock(vaultID string, _ *paw.Key, _ time.Duration) (string, error) {
	a.opened = append(a.opened, vaultID)
	return "session:" + vaultID, nil
}

func (a *lifecycleAgent) AddSSHKey(privateKey crypto.PrivateKey, comment, vaultID, sessionID string) error {
	if a.beforeAdd != nil {
		a.beforeAdd()
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		return err
	}
	a.added = append(a.added, vaultID+":"+sessionID+":"+comment+":"+ssh.FingerprintSHA256(signer.PublicKey()))
	return nil
}

func (a *lifecycleAgent) RemoveSSHKey(publicKey ssh.PublicKey, vaultID string) error {
	a.removed = append(a.removed, vaultID+":"+ssh.FingerprintSHA256(publicKey))
	return nil
}

func (a *lifecycleAgent) UpdateSSHKeyComment(publicKey ssh.PublicKey, comment, vaultID string) error {
	a.updatedComments = append(a.updatedComments, vaultID+":"+ssh.FingerprintSHA256(publicKey)+":"+comment)
	return a.updateErr
}

func TestSwitchingUnlockedVaultsReusesAgentAuthorization(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Paw")
	t.Cleanup(window.Close)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.UpdateSettings(func(settings *model.Settings) error {
		settings.Theme = model.ThemeDark
		settings.FaviconDownloader.Disabled = true
		return nil
	}))

	firstKey, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	first, err := model.NewVault(firstKey, "First")
	require.NoError(t, err)
	secondKey, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	second, err := model.NewVault(secondKey, "Second")
	require.NoError(t, err)
	client := &lifecycleAgent{}
	a := &app{
		win:           window,
		main:          container.NewVScroll(nil),
		settings:      model.NewDefaultSettings(),
		storage:       store,
		filter:        make(map[string]*vaultFilterOptions),
		unlockedVault: make(map[string]*model.Vault),
		agentSessions: make(map[string]string),
		client:        client,
	}
	a.setVaultView(first, first.Accounts[0].ID)
	persistedSettings, err := store.ReadSettings()
	require.NoError(t, err)
	require.Equal(t, first.Accounts[0].ID, persistedSettings.LastVaultID)
	require.Equal(t, model.ThemeDark, persistedSettings.Theme)
	require.True(t, persistedSettings.FaviconDownloader.Disabled)
	require.Equal(t, first.Accounts[0].ID, a.settings.LastVaultID)
	a.setVaultView(second, second.Accounts[0].ID)
	a.setVaultView(first, first.Accounts[0].ID)

	require.Equal(t, []string{first.Accounts[0].ID, second.Accounts[0].ID}, client.opened)
	require.Equal(t, "session:"+first.Accounts[0].ID, a.agentSessions[first.Accounts[0].ID])
	require.Equal(t, "session:"+second.Accounts[0].ID, a.agentSessions[second.Accounts[0].ID])
}

func TestNavigatingVaultsDoesNotRestoreRemovedAgentKeys(t *testing.T) {
	for _, removeAll := range []bool{false, true} {
		t.Run(map[bool]string{false: "remove", true: "remove all"}[removeAll], func(t *testing.T) {
			driver := fynetest.NewApp()
			t.Cleanup(driver.Quit)
			window := driver.NewWindow("Paw")
			t.Cleanup(window.Close)
			store := newShortSocketTestStorage(t)
			first := test.CreateVault(t, store, "First", model.DefaultVaultAppearance())
			second := test.CreateVault(t, store, "Second", model.DefaultVaultAppearance())
			sshKey, err := GenerateSSHKey()
			require.NoError(t, err)
			item, err := model.NewSSHKey("Managed", sshKey, "", model.PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			item.Metadata.AddToAgent = true
			require.NoError(t, store.StoreItem(first, item))
			_, publicKey, err := model.ParseSSHKey(sshKey)
			require.NoError(t, err)

			server := agent.NewCLI()
			t.Cleanup(func() { _ = server.Close() })
			listener, err := test.ListenAgentEndpoint(store.SocketPawPath())
			require.NoError(t, err)
			defer listener.Close()
			go func() {
				conn, err := listener.Accept()
				if err == nil {
					_ = sshagent.ServeAgent(server, conn)
					_ = conn.Close()
				}
			}()
			a := &app{
				win:           window,
				main:          container.NewVScroll(nil),
				settings:      model.NewDefaultSettings(),
				storage:       store,
				filter:        make(map[string]*vaultFilterOptions),
				unlockedVault: make(map[string]*model.Vault),
				agentSessions: make(map[string]string),
			}
			t.Cleanup(func() {
				if a.client != nil {
					_ = a.client.Close()
				}
			})
			a.setVaultView(first, first.Accounts[0].ID)
			keys, err := server.List()
			require.NoError(t, err)
			require.Len(t, keys, 1)

			if removeAll {
				require.NoError(t, server.RemoveAll())
			} else {
				require.NoError(t, server.Remove(publicKey))
			}
			a.setVaultView(second, second.Accounts[0].ID)
			a.setVaultView(first, first.Accounts[0].ID)
			keys, err = server.List()
			require.NoError(t, err)
			require.Empty(t, keys, "vault navigation must not restore a removed key")
		})
	}
}

// TestCLILockDoesNotCloseVaultInGUI preserves GUI state when the CLI locks its session.
func TestCLILockDoesNotCloseVaultInGUI(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Paw")
	t.Cleanup(window.Close)
	store := newShortSocketTestStorage(t)
	server := agent.NewGUI(agent.GUICallbacks{})
	t.Cleanup(func() { _ = server.Close() })
	startTestAgentServer(t, store.SocketPawPath(), server)
	vault := test.CreateVault(t, store, "Personal", model.DefaultVaultAppearance())
	vaultID := vault.Accounts[0].ID
	a := &app{
		win:           window,
		main:          container.NewVScroll(nil),
		settings:      model.NewDefaultSettings(),
		storage:       store,
		filter:        make(map[string]*vaultFilterOptions),
		unlockedVault: make(map[string]*model.Vault),
		agentSessions: make(map[string]string),
	}
	client, err := agent.NewClient(store.SocketPawPath())
	require.NoError(t, err)
	a.client = client
	t.Cleanup(func() { _ = a.client.Close() })
	a.setVaultView(vault, vaultID)
	guiSessionID := a.agentSessions[vaultID]
	require.NotEmpty(t, guiSessionID)
	cliClient, err := agent.NewClient(store.SocketPawPath())
	require.NoError(t, err)
	t.Cleanup(func() { _ = cliClient.Close() })
	cliSessionID, err := cliClient.Unlock(vaultID, vault.Key(), 0)
	require.NoError(t, err)
	require.NotEmpty(t, cliSessionID)
	cliSessions, err := cliClient.Sessions()
	require.NoError(t, err)
	cliSessionFound := false
	for _, session := range cliSessions {
		if session.ID == cliSessionID {
			cliSessionFound = true
			break
		}
	}
	require.True(t, cliSessionFound, "the CLI lock must have an active CLI session to revoke")
	window.SetContent(a.main)
	require.NoError(t, cli.Run([]string{"paw", "cli", "lock", "Personal"}, store))
	cliSessions, err = cliClient.Sessions()
	require.NoError(t, err)
	for _, session := range cliSessions {
		require.NotEqual(t, cliSessionID, session.ID, "CLI lock must revoke its CLI session")
	}
	require.Same(t, vault, a.vault, "CLI lock does not change the GUI's unlocked vault state")
	require.Same(t, a.main, window.Content(), "CLI lock does not replace the GUI's current vault view")
}

func TestVaultLocksRevokeGUIAgentAuthorizations(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Paw")
	t.Cleanup(window.Close)
	for _, testCase := range []struct {
		name string
		lock func(*app)
	}{
		{name: "explicit lock", lock: func(a *app) { a.lockVault() }},
		{name: "auto-lock", lock: func(a *app) { a.lockAllVaults() }},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			store, err := storage.NewFileStorage(t.TempDir())
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			client := &lifecycleAgent{}
			a := &app{
				win:           window,
				main:          container.NewScroll(widget.NewLabel("main")),
				settings:      model.NewDefaultSettings(),
				storage:       store,
				unlockedVault: map[string]*model.Vault{"vault": {}},
				vault:         &model.Vault{},
				vaultID:       "vault",
				agentSessions: map[string]string{"vault": "session"},
				client:        client,
			}
			window.SetContent(a.main)
			testCase.lock(a)
			require.Equal(t, []string{"vault:session"}, client.revoked)
			require.Empty(t, a.agentSessions)
		})
	}
}

func TestFailedAgentSessionRevokeClosesClientAndClearsAuthorizations(t *testing.T) {
	client := &lifecycleAgent{revokeErr: errors.New("revoke rejected")}
	a := &app{
		agentSessions: map[string]string{
			"vault":       "session",
			"other-vault": "other-session",
		},
		client: client,
	}

	a.revokeAgentSession("vault")

	require.Equal(t, []string{"vault:session"}, client.revoked)
	require.Equal(t, 1, client.closed)
	require.Nil(t, a.client)
	require.Empty(t, a.agentSessions)
}

func TestAgentClientReconnectsAfterExternalAgentRestart(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Paw")
	t.Cleanup(window.Close)
	tempRoot := test.ShortSocketTempDir(t, "paw-agent-")
	store, err := storage.NewFileStorage(filepath.Join(tempRoot, "s"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal", model.DefaultVaultAppearance())

	firstAgent := agent.NewCLI()
	firstServer := startTestAgentServer(t, store.SocketPawPath(), firstAgent)
	t.Cleanup(func() { _ = firstAgent.Close() })
	a := &app{
		win:           window,
		main:          container.NewVScroll(nil),
		settings:      model.NewDefaultSettings(),
		storage:       store,
		filter:        make(map[string]*vaultFilterOptions),
		unlockedVault: make(map[string]*model.Vault),
		agentSessions: make(map[string]string),
	}
	t.Cleanup(func() {
		if a.client != nil {
			_ = a.client.Close()
		}
	})
	a.setVaultView(vault, vault.Accounts[0].ID)
	require.NotNil(t, a.client)
	require.NotEmpty(t, a.agentSessions[vault.Accounts[0].ID])

	cachedClient := a.client
	a.lockVault()
	require.Same(t, cachedClient, a.client, "locking should leave the connected agent client cached")
	firstServer.close()
	secondAgent := agent.NewCLI()
	secondServer := startTestAgentServer(t, store.SocketPawPath(), secondAgent)
	t.Cleanup(func() { secondServer.close(); _ = secondAgent.Close() })
	a.setVaultView(vault, vault.Accounts[0].ID)
	require.NotNil(t, a.client, "authorization should reconnect to the restarted agent")
	require.NotSame(t, cachedClient, a.client, "authorization should replace the stale cached client")
	require.NotEmpty(t, a.agentSessions[vault.Accounts[0].ID], "the same unlock should authorize the restarted agent")
	sessions, err := a.client.Sessions()
	require.NoError(t, err)
	require.Len(t, sessions, 1)
}

type testAgentServer struct {
	listener net.Listener
	mu       sync.Mutex
	conns    []net.Conn
	accept   sync.WaitGroup
	workers  sync.WaitGroup
	stopOnce sync.Once
}

func newShortSocketTestStorage(t *testing.T) *storage.FileStorage {
	t.Helper()
	root := test.ShortSocketTempDir(t, "paw-sock-")
	store, err := storage.NewFileStorage(filepath.Join(root, "s"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return store
}

func startTestAgentServer(t *testing.T, path string, server sshagent.ExtendedAgent) *testAgentServer {
	listener, err := test.ListenAgentEndpoint(path)
	require.NoError(t, err)
	result := &testAgentServer{listener: listener}
	result.accept.Add(1)
	go func() {
		defer result.accept.Done()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			result.mu.Lock()
			result.conns = append(result.conns, conn)
			result.mu.Unlock()
			result.workers.Add(1)
			go func() {
				defer result.workers.Done()
				_ = sshagent.ServeAgent(server, conn)
				_ = conn.Close()
			}()
		}
	}()
	t.Cleanup(result.close)
	return result
}

func (s *testAgentServer) close() {
	s.stopOnce.Do(func() {
		_ = s.listener.Close()
		s.mu.Lock()
		for _, conn := range s.conns {
			_ = conn.Close()
		}
		s.mu.Unlock()
		s.accept.Wait()
		s.workers.Wait()
	})
}

func TestFirstRunUsesAddVaultAndReturnsFromCreateAndRestore(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Paw")
	t.Cleanup(window.Close)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	settings := model.NewDefaultSettings()
	settings.StartupVault = model.StartupVaultLastUsed
	settings.LastVaultID = "previously-used"
	application := &app{win: window, storage: store, settings: settings}
	application.main = application.makeApp()
	window.SetContent(application.main)
	window.Show()

	objects := fynetest.LaidOutObjects(application.main)
	texts := unlockViewText(t, application.main)
	for _, expected := range []string{"Add vault", "Create new vault", "Restore from backup", "Clone from device"} {
		require.Contains(t, texts, expected)
	}
	for _, obsolete := range []string{"Welcome to Paw", "Connect via Sync"} {
		require.NotContains(t, texts, obsolete)
	}
	for _, object := range objects {
		if button, ok := object.(*widget.Button); ok {
			require.NotEqual(t, icons.Back, button.Icon, "first-run Add vault has no Back button")
		}
	}

	fynetest.Tap(findNavigationRowButton(t, application.main, "Create new vault"))
	var back *widget.Button
	for _, object := range fynetest.LaidOutObjects(window.Content()) {
		if button, ok := object.(*widget.Button); ok && button.Icon == icons.Back {
			back = button
			break
		}
	}
	require.NotNil(t, back)
	fynetest.Tap(back)
	require.Same(t, application.main, window.Content(), "Cancel from Create Vault returns to first-run Add vault")
	require.Contains(t, unlockViewText(t, window.Content()), "Add vault")

	fynetest.Tap(findNavigationRowButton(t, application.main, "Restore from backup"))
	var restoreBack *widget.Button
	for _, object := range fynetest.LaidOutObjects(window.Content()) {
		if button, ok := object.(*widget.Button); ok && button.Icon == icons.Back {
			restoreBack = button
			break
		}
	}
	require.NotNil(t, restoreBack)
	require.Contains(t, unlockViewText(t, window.Content()), "Restore from backup")
	fynetest.Tap(restoreBack)
	require.Same(t, application.main, window.Content(), "Cancel from Restore returns to first-run Add vault")
	require.Contains(t, unlockViewText(t, window.Content()), "Add vault")
}

func TestMakeAppShowsStorageErrorInsteadOfExiting(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Paw")
	t.Cleanup(window.Close)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, store.Close())

	application := &app{win: window, storage: store}
	content := application.makeApp()
	require.Equal(t, "Could not load vaults.", content.Content.(*widget.Label).Text)
	require.Nil(t, application.makeVaultMenuItems())
}

// TestMakeAppWindowCloseStopsBrowserAuthorization checks the production window callback.
func TestMakeAppWindowCloseStopsBrowserAuthorization(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	var window fyne.Window
	fyne.DoAndWait(func() { window = driver.NewWindow("Paw") })
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	var authorizeBrowser agent.BrowserAuthorize
	fyne.DoAndWait(func() {
		content, callbacks := MakeApp(store, window)
		authorizeBrowser = callbacks.AuthorizeBrowser
		window.SetContent(content)
		window.Show()
		window.Close()
	})

	generation, code := authorizeBrowser(context.Background(), 0, browser.DefaultBrowserName)
	require.Zero(t, generation)
	require.Equal(t, browser.CodeIntegrationUnavailable, code)
}

func TestMakeAppAndAutoLockUseLastUsedVaultSetting(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Paw")
	t.Cleanup(window.Close)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	test.CreateVault(t, store, "First", model.DefaultVaultAppearance())
	last := test.CreateVault(t, store, "Last", model.DefaultVaultAppearance())
	settings := model.NewDefaultSettings()
	settings.LastVaultID = last.Accounts[0].ID
	application := &app{win: window, storage: store, settings: settings}
	content := application.makeApp()

	var unlock *UnlockVault
	for _, object := range fynetest.LaidOutObjects(content) {
		if candidate, ok := object.(*UnlockVault); ok {
			unlock = candidate
		}
	}
	require.NotNil(t, unlock, "last used vault should open to its unlock screen")
	require.Equal(t, last.Accounts[0].ID, unlock.info.ID)

	application.main = content
	window.SetContent(application.main)
	window.Show()
	var chooseAnother *widget.Button
	for _, object := range fynetest.LaidOutObjects(unlock) {
		if button, ok := object.(*widget.Button); ok && button.Text == "Choose another vault" {
			chooseAnother = button
			break
		}
	}
	require.NotNil(t, chooseAnother, "last-used startup unlock should offer the local vault selector")

	application.vault = last
	application.vaultID = last.Accounts[0].ID
	application.unlockedVault = map[string]*model.Vault{last.Accounts[0].ID: last}
	application.lockAllVaults()
	unlock, unlockScreen := application.main.Content.(*UnlockVault)
	require.True(t, unlockScreen, "auto-lock should preserve the last-used unlock screen")
	require.Equal(t, last.Accounts[0].ID, unlock.info.ID)
	chooseAnother = nil
	for _, object := range fynetest.LaidOutObjects(unlock) {
		if button, ok := object.(*widget.Button); ok && button.Text == "Choose another vault" {
			chooseAnother = button
			break
		}
	}
	require.NotNil(t, chooseAnother, "auto-lock should offer the selector when multiple vaults exist")
	fynetest.Tap(chooseAnother)
	require.Equal(t, last.Accounts[0].ID, settings.LastVaultID)
	require.Nil(t, application.vault)
	require.Empty(t, application.unlockedVault)

	var selector *widget.List
	for _, object := range fynetest.LaidOutObjects(application.main) {
		if list, ok := object.(*widget.List); ok {
			selector = list
			break
		}
	}
	require.NotNil(t, selector)
	selector.Select(0)
	unlock, unlockScreen = application.main.Content.(*UnlockVault)
	require.True(t, unlockScreen)
	chooseAnother = nil
	for _, object := range fynetest.LaidOutObjects(unlock) {
		if button, ok := object.(*widget.Button); ok && button.Text == "Choose another vault" {
			chooseAnother = button
		}
	}
	require.NotNil(t, chooseAnother)
	fynetest.Tap(chooseAnother)
	selectorCount := 0
	for _, object := range fynetest.LaidOutObjects(application.main) {
		if _, ok := object.(*widget.List); ok {
			selectorCount++
		}
	}
	require.Equal(t, 1, selectorCount, "repeated selection should replace, not stack, the selector")
	require.Equal(t, last.Accounts[0].ID, settings.LastVaultID)

	settings.LastVaultID = "missing"
	content = application.makeApp()
	var selectorFound bool
	for _, object := range fynetest.LaidOutObjects(content) {
		if _, ok := object.(*widget.List); ok {
			selectorFound = true
		}
	}
	require.True(t, selectorFound, "missing last used vault should fall back to selector")
}

// TestManualLockShowsVaultSelectorOnlyWhenMultipleVaultsExist checks navigation after locking a vault.
func TestManualLockShowsVaultSelectorOnlyWhenMultipleVaultsExist(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		vaultCount int
	}{
		{name: "single vault", vaultCount: 1},
		{name: "multiple vaults", vaultCount: 2},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			driver := fynetest.NewApp()
			t.Cleanup(driver.Quit)
			window := driver.NewWindow("Paw")
			t.Cleanup(window.Close)
			store, err := storage.NewFileStorage(t.TempDir())
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			vaults := make([]*model.Vault, 0, testCase.vaultCount)
			for index := 0; index < testCase.vaultCount; index++ {
				name := []string{"Personal", "Work"}[index]
				vault := test.CreateVault(t, store, name, model.DefaultVaultAppearance())
				vaults = append(vaults, vault)
			}
			available, err := store.Vaults()
			require.NoError(t, err)

			current := vaults[0]
			currentID := current.Accounts[0].ID
			application := &app{
				win:           window,
				main:          container.NewVScroll(widget.NewLabel("Unlocked vault")),
				storage:       store,
				vault:         current,
				vaultID:       currentID,
				unlockedVault: map[string]*model.Vault{currentID: current},
			}
			window.SetContent(application.main)
			lock := vaultAction(t, application, "Lock vault")
			lock.Action()

			unlock, ok := application.main.Content.(*UnlockVault)
			require.True(t, ok, "manual lock should keep the just-locked vault's unlock screen")
			require.Equal(t, currentID, unlock.info.ID)
			var chooseAnother *widget.Button
			for _, object := range fynetest.LaidOutObjects(unlock) {
				if button, ok := object.(*widget.Button); ok && button.Text == "Choose another vault" {
					chooseAnother = button
					break
				}
			}
			require.Equal(t, testCase.vaultCount > 1, chooseAnother != nil)
			if chooseAnother == nil {
				return
			}

			fynetest.Tap(chooseAnother)
			var selector *widget.List
			for _, object := range fynetest.LaidOutObjects(application.main) {
				if list, ok := object.(*widget.List); ok {
					selector = list
					break
				}
			}
			require.NotNil(t, selector)
			require.Equal(t, testCase.vaultCount, selector.Length())
			selector.Select(1)
			nextUnlock, ok := application.main.Content.(*UnlockVault)
			require.True(t, ok)
			require.Equal(t, available[1].ID, nextUnlock.info.ID)
		})
	}
}

func TestCreateVaultReportsSaveFailure(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Paw")
	t.Cleanup(window.Close)
	var gotName, gotPassword string
	view := NewCreateVault(CreateVaultOptions{
		Back: func() {},
		Create: func(name, password string, _ model.VaultAppearance, _ int) error {
			gotName, gotPassword = name, password
			return errors.New("storage failure")
		},
	})
	window.SetContent(view)
	window.Show()

	var entries []*widget.Entry
	var create *widget.Button
	for _, object := range fynetest.LaidOutObjects(window.Content()) {
		switch object := object.(type) {
		case *widget.Entry:
			entries = append(entries, object)
		case *widget.Button:
			if object.Text == "Create vault" {
				create = object
			}
		}
	}
	require.Len(t, entries, 3)
	require.NotNil(t, create)
	entries[0].SetText("Personal")
	entries[1].SetText("secret password")
	entries[2].SetText("secret password")
	fynetest.Tap(create)
	require.Equal(t, "Personal", gotName)
	require.Equal(t, "secret password", gotPassword)
	foundError := false
	for _, object := range fynetest.LaidOutObjects(window.Content()) {
		if label, ok := object.(*widget.Label); ok && label.Text == "storage failure" {
			foundError = true
		}
	}
	require.True(t, foundError)
}
