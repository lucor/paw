// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	pawsync "go.lucor.dev/paw/internal/sync"
	test "go.lucor.dev/paw/internal/test"
	"golang.org/x/crypto/ssh"
	"rsc.io/qr"
)

func TestRefreshSSHAgentIdentitiesUsesCanonicalVaultAndExistingSession(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Synchronized")
	vaultID := vault.Accounts[0].ID
	createSSHKey := func(title string, enabled bool) *model.Item {
		credential, err := GenerateSSHKey()
		require.NoError(t, err)
		credential.KeyComment = title
		item, err := model.NewSSHKey(title, credential, "", model.PasswordSettings{Mode: paw.CustomPassword})
		require.NoError(t, err)
		item.Metadata.AddToAgent = enabled
		require.NoError(t, store.StoreItem(vault, item))
		return item
	}
	publicFingerprint := func(item *model.Item) string {
		credential, err := item.SSHKey()
		require.NoError(t, err)
		_, publicKey, err := model.ParseSSHKey(credential)
		require.NoError(t, err)
		return ssh.FingerprintSHA256(publicKey)
	}
	removed := createSSHKey("Removed", true)
	disabled := createSSHKey("Disabled", true)
	unchanged := createSSHKey("Unchanged", true)
	renamed := createSSHKey("Rename only", true)
	cleared := createSSHKey("Cleared", true)
	enabled := createSSHKey("Enabled", false)
	previous, err := pawsync.SSHAgentIdentities(store, vault)
	require.NoError(t, err)
	client := &lifecycleAgent{}
	a := &app{
		storage:       store,
		vaultID:       "another-vault",
		agentSessions: map[string]string{vaultID: "gui-session"},
		client:        client,
	}

	require.NoError(t, store.DeleteItem(vault, removed.ID))
	disabled.Metadata.AddToAgent = false
	require.NoError(t, store.StoreItem(vault, disabled))
	require.NoError(t, unchanged.SetSSHKeyComment(0, ""))
	require.NoError(t, store.StoreItem(vault, unchanged))
	renamed.Title = "Renamed only"
	require.NoError(t, store.StoreItem(vault, renamed))
	require.NoError(t, cleared.SetSSHKeyComment(0, ""))
	require.NoError(t, store.StoreItem(vault, cleared))
	enabled.Metadata.AddToAgent = true
	require.NoError(t, store.StoreItem(vault, enabled))
	added := createSSHKey("Added", true)

	require.NoError(t, a.refreshSSHAgentIdentities(vault, previous))

	require.ElementsMatch(t, []string{
		vaultID + ":" + publicFingerprint(removed),
		vaultID + ":" + publicFingerprint(disabled),
	}, client.removed)
	require.ElementsMatch(t, []string{
		vaultID + ":gui-session:Enabled:" + publicFingerprint(enabled),
		vaultID + ":gui-session:Added:" + publicFingerprint(added),
	}, client.added)
	require.NotContains(t, client.added, vaultID+":gui-session:Renamed only:"+publicFingerprint(renamed))
	require.ElementsMatch(t, []string{
		vaultID + ":" + publicFingerprint(unchanged) + ":",
		vaultID + ":" + publicFingerprint(cleared) + ":",
	}, client.updatedComments)
	require.Empty(t, client.opened, "reconciliation must not create a GUI authorization")
}

func TestRefreshSSHAgentIdentitiesRemovesInitialKeysWhenFinalSnapshotFails(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Synchronized")
	vaultID := vault.Accounts[0].ID
	createSSHKey := func(title string) *model.Item {
		credential, err := GenerateSSHKey()
		require.NoError(t, err)
		item, err := model.NewSSHKey(title, credential, "", model.PasswordSettings{Mode: paw.CustomPassword})
		require.NoError(t, err)
		item.Metadata.AddToAgent = true
		require.NoError(t, store.StoreItem(vault, item))
		return item
	}
	first := createSSHKey("First")
	second := createSSHKey("Second")
	publicFingerprint := func(item *model.Item) string {
		credential, err := item.SSHKey()
		require.NoError(t, err)
		_, publicKey, err := model.ParseSSHKey(credential)
		require.NoError(t, err)
		return ssh.FingerprintSHA256(publicKey)
	}
	previous, err := pawsync.SSHAgentIdentities(store, vault)
	require.NoError(t, err)
	malformed, err := model.NewNote("Malformed SSH", "not an SSH key")
	require.NoError(t, err)
	malformed.Metadata.Type = model.SSHKeyItemType
	malformed.Metadata.AddToAgent = true
	require.NoError(t, store.StoreItem(vault, malformed))
	client := &lifecycleAgent{}
	a := &app{
		storage:       store,
		vaultID:       "another-vault",
		agentSessions: map[string]string{vaultID: "gui-session"},
		client:        client,
	}

	err = a.refreshSSHAgentIdentities(vault, previous)

	require.ErrorContains(t, err, "load SSH keys after Sync")
	require.ElementsMatch(t, []string{
		vaultID + ":" + publicFingerprint(first),
		vaultID + ":" + publicFingerprint(second),
	}, client.removed)
	require.Empty(t, client.added)
	require.Empty(t, client.opened)
}

func TestRefreshSSHAgentCommentsWithoutSession(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Synchronized")
	credential, err := GenerateSSHKey()
	require.NoError(t, err)
	credential.KeyComment = "before"
	item, err := model.NewSSHKey("Key", credential, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Metadata.AddToAgent = true
	require.NoError(t, store.StoreItem(vault, item))
	previous, err := pawsync.SSHAgentIdentities(store, vault)
	require.NoError(t, err)
	require.NoError(t, item.SetSSHKeyComment(0, "after"))
	require.NoError(t, store.StoreItem(vault, item))
	client := &lifecycleAgent{}
	a := &app{storage: store, client: client, vaultID: vault.Accounts[0].ID}

	require.NoError(t, a.refreshSSHAgentIdentities(vault, previous))

	credential, err = item.SSHKey()
	require.NoError(t, err)
	_, publicKey, err := model.ParseSSHKey(credential)
	require.NoError(t, err)
	require.Equal(t, []string{vault.Accounts[0].ID + ":" + ssh.FingerprintSHA256(publicKey) + ":after"}, client.updatedComments)
	require.Empty(t, client.added)
	require.Empty(t, client.removed)
}

func TestExecuteSyncTransferRefreshesAgentAfterFailureBeforeDone(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Sync")
	t.Cleanup(window.Close)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Synchronized")
	vaultID := vault.Accounts[0].ID
	currentVault, err := store.LoadVault(vaultID, vault.Key())
	require.NoError(t, err)
	credential, err := GenerateSSHKey()
	require.NoError(t, err)
	credential.KeyComment = "Synced key"
	item, err := model.NewSSHKey("Synced key", credential, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Metadata.AddToAgent = true
	require.NoError(t, store.StoreItem(currentVault, item))
	_, publicKey, err := model.ParseSSHKey(credential)
	require.NoError(t, err)
	manager := &pawsync.Manager{}
	ctx := context.Background()
	session, err := manager.StartManual(ctx, store, currentVault, "Local")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, manager.Stop()) })
	plan := &pawsync.Plan{}
	progress := newSyncProgressView(syncProgressOptions{
		DeviceName: "Unreachable",
		Local:      &pawsync.Manifest{},
		Remote:     &pawsync.Manifest{},
		Plan:       plan,
		Cancel:     func() {},
	})
	run := &syncConnectRun{
		transferCtx:  ctx,
		session:      session,
		peer:         pawsync.Peer{Name: "Unreachable"},
		vault:        vault,
		reviewView:   &syncReviewView{plan: plan},
		progressView: progress,
	}
	client := &lifecycleAgent{}
	a := &app{
		win:           window,
		storage:       store,
		vaultID:       "another-vault",
		agentSessions: map[string]string{vaultID: "gui-session"},
		client:        client,
		syncRun:       run,
	}
	fyne.DoAndWait(func() { window.SetContent(progress.view) })
	done := make(chan struct{})
	go func() {
		a.executeSyncTransfer(run)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Sync transfer did not finish")
	}
	fyne.DoAndWait(func() {})

	require.Equal(t, []string{vaultID + ":gui-session:Synced key:" + ssh.FingerprintSHA256(publicKey)}, client.added)
	require.Empty(t, client.opened, "refresh must use the existing GUI authorization")
	require.Contains(t, connectViewText(t, window.Content()), "Sync failed")
}

func TestExecuteSyncTransferLogsRefreshFailureWithoutChangingSyncResult(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Sync")
	t.Cleanup(window.Close)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Synchronized")
	vaultID := vault.Accounts[0].ID
	currentVault, err := store.LoadVault(vaultID, vault.Key())
	require.NoError(t, err)
	malformed, err := model.NewNote("Malformed SSH", "not an SSH key")
	require.NoError(t, err)
	malformed.Metadata.Type = model.SSHKeyItemType
	malformed.Metadata.AddToAgent = true
	require.NoError(t, store.StoreItem(currentVault, malformed))
	manager := &pawsync.Manager{}
	ctx := context.Background()
	session, err := manager.StartManual(ctx, store, currentVault, "Local")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, manager.Stop()) })
	plan := &pawsync.Plan{}
	progress := newSyncProgressView(syncProgressOptions{
		DeviceName: "Unreachable",
		Local:      &pawsync.Manifest{},
		Remote:     &pawsync.Manifest{},
		Plan:       plan,
		Cancel:     func() {},
	})
	run := &syncConnectRun{
		transferCtx:  ctx,
		session:      session,
		peer:         pawsync.Peer{Name: "Unreachable"},
		vault:        vault,
		reviewView:   &syncReviewView{plan: plan},
		progressView: progress,
	}
	client := &lifecycleAgent{}
	a := &app{
		win:           window,
		storage:       store,
		vaultID:       "another-vault",
		agentSessions: map[string]string{vaultID: "gui-session"},
		client:        client,
		syncRun:       run,
	}
	fyne.DoAndWait(func() { window.SetContent(progress.view) })
	var logs bytes.Buffer
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previousLogger) })
	done := make(chan struct{})
	go func() {
		a.executeSyncTransfer(run)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Sync transfer did not finish")
	}
	fyne.DoAndWait(func() {})

	require.Empty(t, client.added)
	require.Empty(t, client.opened, "refresh must use the existing GUI authorization")
	require.Contains(t, logs.String(), "could not refresh SSH keys in the agent")
	require.Contains(t, logs.String(), "load SSH keys after Sync")
	require.Contains(t, logs.String(), "invalid sync endpoint", "reconciliation errors must not replace the Sync result")
	require.Contains(t, connectViewText(t, window.Content()), "Sync failed")
}

func TestExecuteSyncTransferAbortsWhenInitialAgentSnapshotFails(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Sync")
	t.Cleanup(window.Close)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Synchronized")
	vaultID := vault.Accounts[0].ID
	malformed, err := model.NewNote("Malformed SSH", "not an SSH key")
	require.NoError(t, err)
	malformed.Metadata.Type = model.SSHKeyItemType
	malformed.Metadata.AddToAgent = true
	require.NoError(t, store.StoreItem(vault, malformed))
	manager := &pawsync.Manager{}
	ctx := context.Background()
	session, err := manager.StartManual(ctx, store, vault, "Local")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, manager.Stop()) })
	plan := &pawsync.Plan{}
	progress := newSyncProgressView(syncProgressOptions{
		DeviceName: "Unreachable",
		Local:      &pawsync.Manifest{},
		Remote:     &pawsync.Manifest{},
		Plan:       plan,
		Cancel:     func() {},
	})
	run := &syncConnectRun{
		transferCtx:  ctx,
		session:      session,
		peer:         pawsync.Peer{Name: "Unreachable"},
		vault:        vault,
		reviewView:   &syncReviewView{plan: plan},
		progressView: progress,
	}
	client := &lifecycleAgent{}
	a := &app{
		win:           window,
		storage:       store,
		vaultID:       vaultID,
		agentSessions: map[string]string{vaultID: "gui-session"},
		client:        client,
		syncRun:       run,
	}
	var logs bytes.Buffer
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previousLogger) })
	done := make(chan struct{})
	go func() {
		a.executeSyncTransfer(run)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Sync transfer did not finish")
	}
	fyne.DoAndWait(func() {})

	require.Contains(t, logs.String(), "load SSH keys before Sync")
	require.NotContains(t, logs.String(), "invalid sync endpoint")
	require.Empty(t, client.added)
	require.Empty(t, client.removed)
	require.Empty(t, client.opened)
	require.Contains(t, connectViewText(t, window.Content()), "Sync failed")
}

func TestSyncConnectViewShowsDevicesAndStartsConnections(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	window := app.NewWindow("Sync")
	t.Cleanup(window.Close)
	var selected pawsync.Peer
	var selectedTrusted bool
	var manualLink, shared string
	var qrShown bool
	view := newSyncConnectView(syncConnectOptions{
		Back:       func() {},
		ShareLink:  func() { shared = "link" },
		ShowQRCode: func() { qrShown = true },
		SelectPeer: func(peer pawsync.Peer, trusted bool) {
			selected = peer
			selectedTrusted = trusted
		},
		ConnectLink: func(link string) { manualLink = link },
	})
	view.SetDevices([]syncConnectDevice{
		{Peer: pawsync.Peer{ID: "nearby", Fingerprint: "phoenix-fingerprint", Name: "phoenix"}, Name: "phoenix", Status: "New", Online: true},
		{Peer: pawsync.Peer{ID: "known", Fingerprint: "fedora-fingerprint", Name: "fedora"}, Name: "fedora", Status: "Paired", Trusted: true, Online: true},
		{Peer: pawsync.Peer{Fingerprint: "laptop-fingerprint", Name: "laptop"}, Name: "laptop", Status: "Offline", Trusted: true},
	})
	view.SetReady(true)
	require.Len(t, view.deviceList, 2)
	window.SetContent(view.view)
	window.Resize(fyne.NewSize(320, 540))
	window.Show()

	labels := make(map[string]*widget.Label)
	badgeTexts := make(map[string]bool)
	for _, object := range fynetest.LaidOutObjects(view.view) {
		if label, ok := object.(*widget.Label); ok {
			labels[label.Text] = label
		}
		if text, ok := object.(*canvas.Text); ok {
			badgeTexts[text.Text] = true
		}
	}
	for _, label := range []string{"Sync", "Connection link", "Share connection details", "phoenix", "fedora"} {
		require.Contains(t, labels, label)
	}
	for _, badge := range []string{"Paired", "New"} {
		require.True(t, badgeTexts[badge], "expected status badge %q", badge)
	}
	require.True(t, view.connect.Disabled())
	view.link.SetText(" ")
	require.True(t, view.connect.Disabled())
	view.link.SetText("")
	phoenix := labels["phoenix"]
	fynetest.TapCanvas(window.Canvas(), app.Driver().AbsolutePositionForObject(phoenix).Add(fyne.NewPos(phoenix.Size().Width/2, phoenix.Size().Height/2)))
	require.Equal(t, "nearby", selected.ID)
	require.False(t, selectedTrusted)

	fedora := labels["fedora"]
	fynetest.TapCanvas(window.Canvas(), app.Driver().AbsolutePositionForObject(fedora).Add(fyne.NewPos(fedora.Size().Width/2, fedora.Size().Height/2)))
	require.Equal(t, "known", selected.ID)
	require.True(t, selectedTrusted)

	validLink := "paw://127.0.0.1:61654/sync?fp=7a2a9d534f4b092dcc8e5a53f644508ed498fdd0203f387f717c74f8b63c118d"
	view.link.SetText("paw://device-link")
	require.True(t, view.connect.Disabled())
	view.link.SetText(validLink)
	require.False(t, view.connect.Disabled())
	fynetest.Tap(view.connect)
	require.Equal(t, validLink, manualLink)
	manualLink = ""
	view.link.SetText("  " + validLink + "  ")
	require.False(t, view.connect.Disabled())
	fynetest.Tap(view.connect)
	require.Equal(t, validLink, manualLink)

	var copyButton, qrButton *iconButton
	for _, object := range fynetest.LaidOutObjects(view.view) {
		if button, ok := object.(*iconButton); ok {
			switch button.label {
			case "Copy connection link":
				copyButton = button
			case "Show connection QR code":
				qrButton = button
			}
		}
	}
	require.NotNil(t, copyButton)
	require.NotNil(t, qrButton)
	for _, object := range fynetest.LaidOutObjects(view.view) {
		if scroll, ok := object.(*container.Scroll); ok {
			scroll.ScrollToBottom()
		}
	}
	fynetest.TapCanvas(window.Canvas(), app.Driver().AbsolutePositionForObject(copyButton).Add(fyne.NewPos(copyButton.Size().Width/2, copyButton.Size().Height/2)))
	require.Equal(t, "link", shared)
	fynetest.TapCanvas(window.Canvas(), app.Driver().AbsolutePositionForObject(qrButton).Add(fyne.NewPos(qrButton.Size().Width/2, qrButton.Size().Height/2)))
	require.True(t, qrShown)
	view.SetStatus("Could not connect.", true)
	view.SetDevices([]syncConnectDevice{{Peer: pawsync.Peer{ID: "other", Fingerprint: "other-fingerprint", Name: "other"}, Name: "other", Status: "New", Online: true}})
	require.Equal(t, "Could not connect.", view.status.Text)
}

func TestSyncConnectDevicesMergeByFingerprintAndSortByStatus(t *testing.T) {
	paired := map[string]syncConnectDevice{
		"fp-paired-z": {Peer: pawsync.Peer{Fingerprint: "fp-paired-z", Name: "zeta"}, Name: "zeta", Status: "Offline", Trusted: true},
		"fp-shared":   {Peer: pawsync.Peer{Fingerprint: "fp-shared", Name: "mu"}, Name: "mu", Status: "Offline", Trusted: true},
		"fp-offline":  {Peer: pawsync.Peer{Fingerprint: "fp-offline", Name: "offline"}, Name: "offline", Status: "Offline", Trusted: true},
	}
	discovered := map[string]syncConnectDevice{
		"fp-paired-z": {Peer: pawsync.Peer{Fingerprint: "fp-paired-z", Name: "zeta"}, Name: "zeta", Status: "New", Online: true},
		"fp-shared":   {Peer: pawsync.Peer{Fingerprint: "fp-shared", Name: "mu"}, Name: "mu", Status: "New", Online: true},
		"fp-new-z":    {Peer: pawsync.Peer{Fingerprint: "fp-new-z", Name: "alpha"}, Name: "alpha", Status: "New", Online: true},
		"fp-new-a":    {Peer: pawsync.Peer{Fingerprint: "fp-new-a", Name: "alpha"}, Name: "alpha", Status: "New", Online: true},
		"fp-new-b":    {Peer: pawsync.Peer{Fingerprint: "fp-new-b", Name: "beta"}, Name: "beta", Status: "New", Online: true},
	}
	devices := syncConnectDeviceSnapshot(discovered, paired)
	require.Len(t, devices, 6)
	require.Equal(t, []string{"Paired", "Paired", "New", "New", "New", "Offline"}, []string{devices[0].Status, devices[1].Status, devices[2].Status, devices[3].Status, devices[4].Status, devices[5].Status})
	require.Equal(t, []string{"mu", "zeta", "alpha", "alpha", "beta", "offline"}, []string{devices[0].Name, devices[1].Name, devices[2].Name, devices[3].Name, devices[4].Name, devices[5].Name})
	require.True(t, devices[0].Online)
	require.True(t, devices[0].Trusted)
	require.Equal(t, "fp-shared", devices[0].Peer.Fingerprint)

	fynetest.NewTempApp(t)
	rows := syncConnectRows(devices, nil, true)
	content := container.NewVBox(rows...)
	var fingerprintCaptions []string
	for _, object := range fynetest.LaidOutObjects(content) {
		if label, ok := object.(*widget.Label); ok && (label.Text == "fp-new-a" || label.Text == "fp-new-z") {
			fingerprintCaptions = append(fingerprintCaptions, label.Text)
		}
	}
	require.Len(t, fingerprintCaptions, 2)
	require.NotEqual(t, fingerprintCaptions[0], fingerprintCaptions[1])
}

// TestSyncQRCodeDialog checks that the share action encodes the current link and Done returns to Sync.
func TestSyncQRCodeDialog(t *testing.T) {
	application, store := newCodesNavigationApp(t)
	application.settings = model.NewDefaultSettings()
	application.vault = test.CreateVault(t, store, "Personal")
	window := application.win
	link := "paw://127.0.0.1:61654/sync?fp=7a2a9d534f4b092dcc8e5a53f644508ed498fdd0203f387f717c74f8b63c118d"
	code, err := qr.Encode(link, qr.M)
	require.NoError(t, err)

	var run *syncConnectRun
	fyne.DoAndWait(func() {
		application.openSyncConnect(false)
		run = application.syncRun
		run.connectionLink = link
	})
	defer waitSyncConnectRun(t, run)
	defer fyne.DoAndWait(application.closeSyncConnect)

	test.TapUI(t, uiIconButton(t, run.view.view, "Show connection QR code"))
	overlay := test.TopOverlay(t, window)
	require.Contains(t, test.ObjectText(t, overlay), "Connection QR code")
	require.Contains(t, test.WindowText(t, window), link)
	wantPNG := code.PNG()
	var matched bool
	fyne.DoAndWait(func() {
		for _, object := range test.LaidOutObjects(overlay) {
			image, ok := object.(*canvas.Image)
			if ok && image.Resource != nil && bytes.Equal(image.Resource.Content(), wantPNG) {
				matched = true
				break
			}
		}
	})
	require.True(t, matched, "dialog should show the QR code for the connection link")

	test.TapUI(t, test.FindButton(t, overlay, "Done"))
	var remaining fyne.CanvasObject
	fyne.DoAndWait(func() { remaining = window.Canvas().Overlays().Top() })
	require.Nil(t, remaining)
	require.Same(t, run.view.view, test.WindowContent(t, window))
}

func TestCloneConnectViewUsesCloneHeading(t *testing.T) {
	fynetest.NewTempApp(t)
	view := newSyncConnectView(syncConnectOptions{
		Clone:      true,
		Back:       func() {},
		ShareLink:  func() {},
		ShowQRCode: func() {},
	})
	var cloneHeading bool
	for _, object := range fynetest.LaidOutObjects(view.view) {
		if label, ok := object.(*widget.Label); ok && label.Text == "Clone from device" {
			cloneHeading = true
		}
	}
	require.True(t, cloneHeading)
}

func TestSyncPairingInitiatorShowsVerificationCodeAndWaitState(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	labels := make(map[string]bool)
	buttons := make(map[string]bool)
	fyne.DoAndWait(func() {
		view := newSyncPairingView(syncPairingOptions{
			DeviceName: "fedora",
			Code:       "760763",
			Back:       func() {},
		})
		for _, object := range fynetest.LaidOutObjects(view.view) {
			if label, ok := object.(*widget.Label); ok {
				labels[label.Text] = true
			}
			if button, ok := object.(*widget.Button); ok {
				buttons[button.Text] = true
			}
		}
	})
	require.True(t, labels["Pairing"])
	require.True(t, labels["Pairing with fedora"])
	require.True(t, labels["Confirm this code on fedora."])
	require.True(t, labels["760 763"])
	require.True(t, labels["Waiting for confirmation…"])
	require.True(t, buttons["Cancel"])
}

func TestSyncPairingReceiverRequiresExplicitDecision(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	window := app.NewWindow("Pairing")
	t.Cleanup(window.Close)
	var declined, confirmed bool
	labels := make(map[string]bool)
	buttons := make(map[string]*widget.Button)
	fyne.DoAndWait(func() {
		view := newSyncPairingView(syncPairingOptions{
			DeviceName: "phoenix",
			Code:       "123456",
			Receiver:   true,
			Back:       func() { declined = true },
			Confirm:    func() { confirmed = true },
		})
		window.SetContent(view.view)
		window.Show()
		for _, object := range fynetest.LaidOutObjects(view.view) {
			if label, ok := object.(*widget.Label); ok {
				labels[label.Text] = true
			}
			if button, ok := object.(*widget.Button); ok {
				buttons[button.Text] = button
			}
		}
		fynetest.Tap(buttons["Confirm pairing"])
	})
	require.True(t, labels["Pair with phoenix"])
	require.True(t, labels["Does this code match the one on phoenix?"])
	require.True(t, labels["123 456"])
	require.NotNil(t, buttons["Decline"])
	require.NotNil(t, buttons["Confirm pairing"])
	require.True(t, confirmed)
	require.False(t, declined)
	fyne.DoAndWait(func() {
		declineView := newSyncPairingView(syncPairingOptions{
			DeviceName: "phoenix",
			Code:       "123456",
			Receiver:   true,
			Back:       func() { declined = true },
			Confirm:    func() {},
		})
		for _, object := range fynetest.LaidOutObjects(declineView.view) {
			button, ok := object.(*widget.Button)
			if ok && button.Text == "Decline" {
				fynetest.Tap(button)
				break
			}
		}
	})
	require.True(t, declined)
}

func TestSyncPairingReceiverCanGoBackWhileWaiting(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	window := app.NewWindow("Pairing")
	t.Cleanup(window.Close)
	var backed, confirmed bool
	fyne.DoAndWait(func() {
		view := newSyncPairingView(syncPairingOptions{
			DeviceName: "phoenix",
			Code:       "123456",
			Receiver:   true,
			Back:       func() { backed = true },
			Confirm:    func() { confirmed = true },
		})
		window.SetContent(view.view)
		window.Show()
		for _, object := range fynetest.LaidOutObjects(view.view) {
			button, ok := object.(*widget.Button)
			if ok && button.Text == "Confirm pairing" {
				fynetest.Tap(button)
			}
		}
		for _, object := range fynetest.LaidOutObjects(view.view) {
			button, ok := object.(*widget.Button)
			if ok && button.Text == "" {
				fynetest.Tap(button)
				break
			}
		}
	})
	require.True(t, confirmed)
	require.True(t, backed)
}

func TestSyncReviewRequiresAValidDecisionForEveryDifference(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	window := app.NewWindow("Sync")
	t.Cleanup(window.Close)
	modifiedLocal := uint64(100)
	modifiedRemote := uint64(200)
	local := &pawsync.Manifest{Items: []pawsync.ManifestItem{
		{
			ID:          "local",
			Type:        model.LoginItemType,
			Title:       "GitHub",
			ModifiedAt:  &modifiedLocal,
			ContentHash: reviewHash(1),
			StateHash:   reviewHash(1),
		},
		{
			ID:          "different",
			Type:        model.PasswordItemType,
			Title:       "VPN",
			ModifiedAt:  &modifiedLocal,
			ContentHash: reviewHash(2),
			StateHash:   reviewHash(2),
		},
		{
			ID:          "same",
			Type:        model.NoteItemType,
			Title:       "Shared",
			ContentHash: reviewHash(4),
			StateHash:   reviewHash(4),
		},
	}}
	remote := &pawsync.Manifest{Items: []pawsync.ManifestItem{
		{
			ID:          "remote",
			Type:        model.NoteItemType,
			Title:       "Meeting notes",
			ModifiedAt:  &modifiedRemote,
			ContentHash: reviewHash(5),
			StateHash:   reviewHash(5),
		},
		{
			ID:          "different",
			Type:        model.PasswordItemType,
			Title:       "VPN",
			ModifiedAt:  &modifiedRemote,
			ContentHash: reviewHash(3),
			StateHash:   reviewHash(3),
		},
		{
			ID:          "same",
			Type:        model.NoteItemType,
			Title:       "Shared",
			ContentHash: reviewHash(4),
			StateHash:   reviewHash(4),
		},
	}}
	diff, err := pawsync.BuildDiff(local, remote)
	require.NoError(t, err)
	plan, err := pawsync.BuildPlan(diff, local, remote)
	require.NoError(t, err)
	require.NoError(t, plan.RequireDecisions())
	var reviewed bool
	var view *syncReviewView
	var initialDisabled, readyDisabled bool
	var readyBeforeReset bool
	var initialProgress, finalProgress string
	var headingFits, timestampsFit bool
	var itemSpacing []float32
	labels := make(map[string]bool)
	fyne.DoAndWait(func() {
		view = newSyncReviewView(syncReviewViewOptions{
			DeviceName: "fedora",
			Diff:       diff,
			Local:      local,
			Remote:     remote,
			Plan:       plan,
			Cancel:     func() {},
			Review:     func() { reviewed = true },
		})
		initialDisabled = view.review.Disabled()
		initialProgress = view.progress.Text
		window.SetContent(view.view)
		window.Resize(fyne.NewSize(320, 540))
		var heading, device, itemTitle, itemSubtitle, localTime, remoteTime, remoteDevice *widget.Label
		action := view.actions["different"]
		for _, object := range fynetest.LaidOutObjects(view.view) {
			if label, ok := object.(*widget.Label); ok {
				labels[label.Text] = true
				switch label.Text {
				case "Sync with":
					heading = label
				case "fedora":
					if label.TextStyle.Bold {
						device = label
					} else {
						remoteDevice = label
					}
				case "VPN":
					itemTitle = label
				case "Password · Different versions":
					itemSubtitle = label
				case syncReviewTimestamp(&local.Items[1]):
					localTime = label
				case syncReviewTimestamp(&remote.Items[1]):
					remoteTime = label
				}
			}
		}
		if heading != nil && device != nil {
			headingFits = app.Driver().AbsolutePositionForObject(heading).X+heading.Size().Width <= app.Driver().AbsolutePositionForObject(device).X
		}
		if localTime != nil && remoteTime != nil {
			timestampsFit = localTime.Size().Width >= localTime.MinSize().Width && remoteTime.Size().Width >= remoteTime.MinSize().Width
		}
		if itemTitle != nil && itemSubtitle != nil && localTime != nil && remoteDevice != nil && remoteTime != nil && action != nil {
			objects := []fyne.CanvasObject{itemTitle, itemSubtitle, localTime, remoteTime, action}
			for index := 1; index < len(objects); index++ {
				previous := objects[index-1]
				current := objects[index]
				previousBottom := app.Driver().AbsolutePositionForObject(previous).Y + previous.Size().Height
				currentTop := app.Driver().AbsolutePositionForObject(current).Y
				itemSpacing = append(itemSpacing, currentTop-previousBottom)
			}
		}
	})
	require.True(t, initialDisabled)
	require.True(t, labels["Sync with"])
	require.True(t, labels["fedora"])
	require.True(t, labels["1 identical item · 3 items to review"])
	require.Equal(t, "0 of 3 reviewed", initialProgress)
	require.True(t, headingFits)
	require.True(t, timestampsFit)
	require.Len(t, itemSpacing, 4)
	for _, spacing := range itemSpacing {
		require.InDelta(t, 0, spacing, 1, "sync review item rows should not add vertical layout spacing")
	}
	require.True(t, labels["GitHub"])
	require.True(t, labels["Meeting notes"])
	require.True(t, labels["Password · Different versions"])
	fyne.DoAndWait(func() {
		view.actions["local"].SetSelected("Copy to fedora")
		view.actions["remote"].SetSelected("Copy to this device")
		view.actions["different"].SetSelected("Keep fedora’s version (Latest)")
		finalProgress = view.progress.Text
		readyDisabled = view.review.Disabled()
		readyBeforeReset, _ = plan.Ready()
		fynetest.Tap(view.review)
		view.actions["different"].SetSelected("Choose action")
	})
	require.True(t, readyBeforeReset)
	require.Equal(t, "3 of 3 reviewed", finalProgress)
	require.False(t, readyDisabled)
	require.True(t, reviewed)
	ready, err := plan.Ready()
	require.NoError(t, err)
	require.False(t, ready)
}

func TestSyncConfirmViewSummarizesAndRequiresExplicitSyncAction(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	local := &pawsync.Manifest{Items: []pawsync.ManifestItem{
		{
			ID:          "local",
			Type:        model.LoginItemType,
			Title:       "GitHub",
			ContentHash: reviewHash(1),
			StateHash:   reviewHash(1),
		},
		{
			ID:          "same",
			Type:        model.NoteItemType,
			Title:       "Shared",
			ContentHash: reviewHash(4),
			StateHash:   reviewHash(4),
		},
	}}
	remote := &pawsync.Manifest{Items: []pawsync.ManifestItem{
		{
			ID:          "remote",
			Type:        model.NoteItemType,
			Title:       "Meeting notes",
			ContentHash: reviewHash(5),
			StateHash:   reviewHash(5),
		},
		{
			ID:          "delete",
			Type:        model.PasswordItemType,
			Title:       "Old VPN",
			ContentHash: reviewHash(6),
			StateHash:   reviewHash(6),
		},
		{
			ID:          "skip",
			Type:        model.SSHKeyItemType,
			Title:       "Build key",
			ContentHash: reviewHash(7),
			StateHash:   reviewHash(7),
		},
		{
			ID:          "same",
			Type:        model.NoteItemType,
			Title:       "Shared",
			ContentHash: reviewHash(4),
			StateHash:   reviewHash(4),
		},
	}}
	diff, err := pawsync.BuildDiff(local, remote)
	require.NoError(t, err)
	plan, err := pawsync.BuildPlan(diff, local, remote)
	require.NoError(t, err)
	require.NoError(t, plan.SetDecision("local", pawsync.CopyLocalToRemote))
	require.NoError(t, plan.SetDecision("remote", pawsync.CopyRemoteToLocal))
	require.NoError(t, plan.SetDecision("delete", pawsync.DeleteRemote))
	require.NoError(t, plan.SetDecision("skip", pawsync.Skip))
	var back, synced bool
	var view *syncConfirmView
	var disabled bool
	labels := make(map[string]bool)
	buttons := make(map[string]*widget.Button)
	fyne.DoAndWait(func() {
		disabledView := newSyncConfirmView(syncConfirmOptions{
			DeviceName: "fedora",
			Local:      local,
			Remote:     remote,
			Plan:       plan,
			Back:       func() {},
		})
		disabled = disabledView.sync.Disabled()
		view = newSyncConfirmView(syncConfirmOptions{
			DeviceName: "fedora",
			Local:      local,
			Remote:     remote,
			Plan:       plan,
			Back:       func() { back = true },
			Sync:       func() { synced = true },
			Done:       func() {},
		})
		for _, object := range fynetest.LaidOutObjects(view.view) {
			if label, ok := object.(*widget.Label); ok {
				labels[label.Text] = true
			}
			if button, ok := object.(*widget.Button); ok {
				buttons[button.Text] = button
			}
		}
		fynetest.Tap(buttons["Back"])
		fynetest.Tap(buttons["Sync"])
	})
	require.True(t, disabled)
	for _, label := range []string{
		"Ready to sync with fedora",
		"Items (3)",
		"GitHub",
		"Meeting notes",
		"Old VPN",
		"Delete from fedora",
	} {
		require.True(t, labels[label], "expected label %q", label)
	}
	require.False(t, labels["Personal ↔ Personal"])
	require.True(t, labels["Copy to fedora:"])
	require.True(t, labels["1"])
	require.True(t, labels["Delete from fedora"])
	require.True(t, labels["Password"])
	require.True(t, labels["1 item skipped."])
	require.False(t, labels["Skip"])
	require.True(t, back)
	require.True(t, synced)
}

func TestSyncConfirmViewUsesDoneWhenNoOperationsRemain(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	window := app.NewWindow("Sync")
	t.Cleanup(window.Close)
	called := false
	buttonText := ""
	labels := make(map[string]bool)
	local := &pawsync.Manifest{Items: []pawsync.ManifestItem{{ID: "same", Type: model.NoteItemType, Title: "Shared", ContentHash: reviewHash(1), StateHash: reviewHash(1)}}}
	remote := &pawsync.Manifest{Items: []pawsync.ManifestItem{{ID: "same", Type: model.NoteItemType, Title: "Shared", ContentHash: reviewHash(1), StateHash: reviewHash(1)}}}
	diff, err := pawsync.BuildDiff(local, remote)
	require.NoError(t, err)
	plan, err := pawsync.BuildPlan(diff, local, remote)
	require.NoError(t, err)
	fyne.DoAndWait(func() {
		view := newSyncConfirmView(syncConfirmOptions{
			DeviceName: "fedora",
			Local:      local,
			Remote:     remote,
			Plan:       plan,
			Back:       func() {},
			Sync:       func() { t.Error("must not start an empty sync") },
			Done:       func() { called = true },
		})
		window.SetContent(view.view)
		for _, object := range fynetest.LaidOutObjects(view.view) {
			if label, ok := object.(*widget.Label); ok {
				labels[label.Text] = true
			}
		}
		fynetest.Tap(view.sync)
		buttonText = view.sync.Text
	})
	require.True(t, labels["Already in sync"])
	require.True(t, labels["Both vaults are up to date."])
	require.False(t, labels["Ready to sync with fedora"])
	require.False(t, labels["Items (0)"])
	require.True(t, called)
	require.Equal(t, "Done", buttonText)
}

func TestSyncReviewIdenticalVaultsDoneCompletes(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	var completed, canceled bool
	var buttonText string
	var labels = make(map[string]bool)
	fyne.DoAndWait(func() {
		view := newSyncReviewView(syncReviewViewOptions{
			DeviceName: "fedora",
			Local:      &pawsync.Manifest{},
			Remote:     &pawsync.Manifest{},
			Plan:       &pawsync.Plan{},
			Cancel:     func() { canceled = true },
			Review:     func() { completed = true },
		})
		for _, object := range fynetest.LaidOutObjects(view.view) {
			if label, ok := object.(*widget.Label); ok {
				labels[label.Text] = true
			}
		}
		buttonText = view.review.Text
		fynetest.Tap(view.review)
	})
	require.Equal(t, "Done", buttonText)
	require.True(t, labels["Already in sync"])
	require.True(t, completed)
	require.False(t, canceled)
}

func TestSyncConfirmViewAllSkippedPlanDoesNotStartTransfer(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	window := app.NewWindow("Sync")
	t.Cleanup(window.Close)
	local := &pawsync.Manifest{Items: []pawsync.ManifestItem{{ID: "one", Type: model.NoteItemType, Title: "Note", ContentHash: reviewHash(1), StateHash: reviewHash(1)}}}
	remote := &pawsync.Manifest{Items: []pawsync.ManifestItem{{ID: "one", Type: model.NoteItemType, Title: "Note", ContentHash: reviewHash(2), StateHash: reviewHash(2)}}}
	diff, err := pawsync.BuildDiff(local, remote)
	require.NoError(t, err)
	plan, err := pawsync.BuildPlan(diff, local, remote)
	require.NoError(t, err)
	require.NoError(t, plan.SetDecision("one", pawsync.Skip))
	var labels = make(map[string]bool)
	var done bool
	var buttonText string
	var messageCentered bool
	fyne.DoAndWait(func() {
		view := newSyncConfirmView(syncConfirmOptions{
			DeviceName: "fedora",
			Local:      local,
			Remote:     remote,
			Plan:       plan,
			Back:       func() {},
			Sync:       func() { t.Error("all-skipped plan must not start Sync") },
			Done:       func() { done = true },
		})
		window.SetContent(view.view)
		window.Resize(fyne.NewSize(320, 540))
		for _, object := range fynetest.LaidOutObjects(view.view) {
			if label, ok := object.(*widget.Label); ok {
				labels[label.Text] = true
				if label.Text == "1 item skipped." {
					messageCentered = label.Alignment == fyne.TextAlignCenter && label.Size().Width > 100
				}
			}
		}
		fynetest.Tap(view.sync)
		buttonText = view.sync.Text
	})
	require.True(t, labels["No changes selected"])
	require.True(t, labels["1 item skipped."])
	require.True(t, messageCentered)
	require.False(t, labels["Note"])
	require.False(t, labels["Items (1)"])
	require.True(t, done)
	require.Equal(t, "Done", buttonText)
}

func reviewHash(value int) string {
	return fmt.Sprintf("%064x", value)
}

type syncShutdownWindow struct {
	fyne.Window
	contentUpdates chan fyne.CanvasObject
	onContentSet   func(fyne.CanvasObject)
}

func (w *syncShutdownWindow) SetContent(content fyne.CanvasObject) {
	w.Window.SetContent(content)
	if w.onContentSet != nil {
		w.onContentSet(content)
	}
	w.contentUpdates <- content
}

func TestSyncNavigationWaitsForSessionShutdown(t *testing.T) {
	fynetest.NewTempApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	run := &syncConnectRun{
		ctx:    ctx,
		cancel: cancel,
		done:   make(chan struct{}),
		view: newSyncConnectView(syncConnectOptions{
			Back:       func() {},
			ShareLink:  func() {},
			ShowQRCode: func() {},
		}),
	}
	a := &app{syncRun: run}
	next := make(chan struct{})
	var stopping bool
	fyne.DoAndWait(func() {
		stopping = a.stopSyncConnectBefore(func() { close(next) })
	})
	require.True(t, stopping)
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.Same(t, run, a.syncRun, "Sync remains active while shutdown is pending")
	select {
	case <-next:
		t.Fatal("navigation continued before the Sync session stopped")
	default:
	}
	close(run.done)
	select {
	case <-next:
	case <-time.After(time.Second):
		t.Fatal("navigation did not continue after the Sync session stopped")
	}
	require.Nil(t, a.syncRun, "Sync state is cleared only after shutdown")
}

func TestSyncNavigationContinuesAfterAsyncViewUpdateDuringShutdown(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Sync")
	t.Cleanup(window.Close)
	ctx, cancel := context.WithCancel(context.Background())
	run := &syncConnectRun{
		ctx:    ctx,
		cancel: cancel,
		done:   make(chan struct{}),
		view: newSyncConnectView(syncConnectOptions{
			Back:       func() {},
			ShareLink:  func() {},
			ShowQRCode: func() {},
		}),
	}
	a := &app{win: window, syncRun: run}
	navigatedView := widget.NewLabel("Vault")
	fyne.DoAndWait(func() { window.SetContent(run.view.view) })

	navigationComplete := make(chan struct{})
	var stopping bool
	fyne.DoAndWait(func() {
		stopping = a.stopSyncConnectBefore(func() {
			window.SetContent(navigatedView)
			close(navigationComplete)
		})
	})
	require.True(t, stopping)

	callbackComplete := make(chan struct{})
	go func() {
		fyne.Do(func() {
			a.showSyncWaiting(run, "fedora")
			close(callbackComplete)
		})
	}()
	select {
	case <-callbackComplete:
	case <-time.After(time.Second):
		t.Fatal("the asynchronous Sync view update did not complete")
	}

	close(run.done)
	select {
	case <-navigationComplete:
	case <-time.After(time.Second):
		t.Fatal("navigation did not continue after the Sync session stopped")
	}
	var current fyne.CanvasObject
	fyne.DoAndWait(func() { current = window.Content() })
	require.Same(t, navigatedView, current)
}

func TestSyncCannotBeReopenedWhileActiveOrStopping(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Sync")
	t.Cleanup(window.Close)
	ctx, cancel := context.WithCancel(context.Background())
	run := &syncConnectRun{
		ctx:    ctx,
		cancel: cancel,
		done:   make(chan struct{}),
		view: newSyncConnectView(syncConnectOptions{
			Back:       func() {},
			ShareLink:  func() {},
			ShowQRCode: func() {},
		}),
	}
	a := &app{
		win:      window,
		settings: model.NewDefaultSettings(),
		syncRun:  run,
	}
	shutdownComplete := make(chan struct{})
	fyne.DoAndWait(func() {
		window.SetContent(run.view.view)
		a.openSyncConnect(false)
	})
	require.Same(t, run, a.syncRun)
	require.NoError(t, ctx.Err())

	var stopping bool
	fyne.DoAndWait(func() { stopping = a.stopSyncConnectBefore(func() { close(shutdownComplete) }) })
	require.True(t, stopping)
	var stoppingAgain bool
	fyne.DoAndWait(func() {
		stoppingAgain = a.stopSyncConnectBefore(func() { t.Error("navigation ran during Sync shutdown") })
	})
	require.True(t, stoppingAgain)
	fyne.DoAndWait(func() { a.openSyncConnect(true) })
	require.Same(t, run, a.syncRun, "a new Sync action must not replace a stopping run")
	close(run.done)
	select {
	case <-shutdownComplete:
	case <-time.After(time.Second):
		t.Fatal("Sync shutdown did not complete navigation")
	}
	require.Nil(t, a.syncRun)
}

func TestOpenSyncConnectShowsViewForUnlockedVault(t *testing.T) {
	application, _, _, window := newAgentUnlockTestApp(t)
	fyne.DoAndWait(func() { application.openSyncConnect(false) })
	run := application.syncRun
	require.NotNil(t, run)
	require.Same(t, run.view.view, window.Content())

	run.cancel()
	select {
	case <-run.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Sync session did not stop after cancellation")
	}
}

func TestLockAllVaultsCompletesAfterSyncStops(t *testing.T) {
	application, currentVault, targetVault, window := newAgentUnlockTestApp(t)
	currentVaultID := currentVault.Accounts[0].ID
	targetVaultID := targetVault.Accounts[0].ID
	application.unlockedVault[targetVaultID] = targetVault
	application.agentSessions[currentVaultID] = "current-session"
	application.agentSessions[targetVaultID] = "target-session"

	ctx, cancel := context.WithCancel(context.Background())
	run := &syncConnectRun{
		ctx:    ctx,
		cancel: cancel,
		done:   make(chan struct{}),
		view: newSyncConnectView(syncConnectOptions{
			Back:       func() {},
			ShareLink:  func() {},
			ShowQRCode: func() {},
		}),
	}
	application.syncRun = run
	fyne.DoAndWait(func() {
		window.SetContent(run.view.view)
		application.lockAllVaults()
	})
	require.Len(t, application.unlockedVault, 2)
	require.Empty(t, application.client.(*unlockLifecycleAgent).revoked)

	fyne.DoAndWait(func() {
		application.showSettingsView()
		application.openSyncConnect(false)
	})
	var current fyne.CanvasObject
	fyne.DoAndWait(func() { current = window.Content() })
	require.Same(t, run.view.view, current, "navigation stays disabled during Sync shutdown")
	require.Same(t, run, application.syncRun, "a new Sync action cannot replace the stopping run")
	contentUpdates := make(chan fyne.CanvasObject, 1)
	application.win = &syncShutdownWindow{
		Window:         window,
		contentUpdates: contentUpdates,
	}
	close(run.done)
	select {
	case <-contentUpdates:
	case <-time.After(time.Second):
		t.Fatal("locking all vaults did not update the window content")
	}
	require.Empty(t, application.unlockedVault)
	require.Empty(t, application.agentSessions)
	require.Nil(t, application.vault)
	require.Nil(t, application.syncRun)
	client := application.client.(*unlockLifecycleAgent)
	require.ElementsMatch(t, []string{currentVaultID + ":current-session", targetVaultID + ":target-session"}, client.revoked)
	var labels []string
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(window.Content()) {
			if label, ok := object.(*widget.Label); ok {
				labels = append(labels, label.Text)
			}
		}
	})
	require.Contains(t, labels, "Your vaults")
}

func TestAutoLockDuringSyncShutdownTakesPriorityOverNavigation(t *testing.T) {
	application, currentVault, targetVault, window := newAgentUnlockTestApp(t)
	currentVaultID := currentVault.Accounts[0].ID
	targetVaultID := targetVault.Accounts[0].ID
	application.unlockedVault[targetVaultID] = targetVault
	application.agentSessions[currentVaultID] = "current-session"
	application.agentSessions[targetVaultID] = "target-session"

	ctx, cancel := context.WithCancel(context.Background())
	run := &syncConnectRun{
		ctx:    ctx,
		cancel: cancel,
		done:   make(chan struct{}),
		view: newSyncConnectView(syncConnectOptions{
			Back:       application.showCurrentVaultView,
			ShareLink:  func() {},
			ShowQRCode: func() {},
		}),
	}
	application.syncRun = run
	fyne.DoAndWait(func() {
		window.SetContent(run.view.view)
		back := findUnlockBackButton(run.view.view)
		require.NotNil(t, back)
		fynetest.Tap(back)
	})
	require.ErrorIs(t, ctx.Err(), context.Canceled)

	fyne.DoAndWait(application.lockAllVaults)
	require.True(t, application.pendingLock)
	require.True(t, application.pendingLockAllVaults)
	require.Empty(t, application.client.(*unlockLifecycleAgent).revoked)

	fyne.DoAndWait(func() { window.SetContent(widget.NewLabel("A changed view")) })
	contentUpdates := make(chan fyne.CanvasObject, 1)
	application.win = &syncShutdownWindow{
		Window:         window,
		contentUpdates: contentUpdates,
	}
	close(run.done)
	select {
	case <-contentUpdates:
	case <-time.After(time.Second):
		t.Fatal("auto-lock did not update the window content")
	}
	require.Empty(t, application.unlockedVault)
	require.Empty(t, application.agentSessions)
	require.Nil(t, application.vault)
	require.Nil(t, application.syncRun)
	require.False(t, application.pendingLock)
	require.False(t, application.pendingLockAllVaults)
	client := application.client.(*unlockLifecycleAgent)
	require.ElementsMatch(t, []string{currentVaultID + ":current-session", targetVaultID + ":target-session"}, client.revoked)
	var labels []string
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(window.Content()) {
			if label, ok := object.(*widget.Label); ok {
				labels = append(labels, label.Text)
			}
		}
	})
	require.Contains(t, labels, "Your vaults")
}

// TestSyncVaultActionOpensConnectForUnlockedVault checks the Sync menu action in an open vault.
func TestSyncVaultActionOpensConnectForUnlockedVault(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Sync")
	t.Cleanup(window.Close)
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	vault, err := model.NewVault(key, "Personal")
	require.NoError(t, err)
	a := &app{
		win:      window,
		settings: model.NewDefaultSettings(),
		vault:    vault,
		main:     container.NewVScroll(widget.NewLabel("Vault")),
	}

	syncAction := vaultAction(t, a, "Sync")
	var run *syncConnectRun
	fyne.DoAndWait(func() {
		syncAction.Action()
		run = a.syncRun
	})
	require.NotNil(t, run)
	fyne.DoAndWait(a.closeSyncConnect)
	waitSyncConnectRun(t, run)
	var current fyne.CanvasObject
	fyne.DoAndWait(func() { current = window.Content() })
	require.Contains(t, connectViewText(t, current), "Sync")
}

func TestCloneOpensConnectWithoutLocalVault(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Clone")
	t.Cleanup(window.Close)
	a := &app{win: window, settings: model.NewDefaultSettings()}

	var run *syncConnectRun
	fyne.DoAndWait(func() {
		a.showCloneView()
		run = a.syncRun
	})
	require.NotNil(t, run)
	fyne.DoAndWait(a.closeSyncConnect)
	waitSyncConnectRun(t, run)
	var current fyne.CanvasObject
	fyne.DoAndWait(func() { current = window.Content() })
	require.Contains(t, connectViewText(t, current), "Clone from device")
}

func connectViewText(t *testing.T, view fyne.CanvasObject) string {
	t.Helper()
	var text string
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(view) {
			if label, ok := object.(*widget.Label); ok {
				text += label.Text + "\n"
			}
		}
	})
	return text
}

func waitSyncConnectRun(t *testing.T, run *syncConnectRun) {
	t.Helper()
	select {
	case <-run.done:
	case <-time.After(time.Second):
		t.Fatal("Sync connect run did not stop")
	}
}
