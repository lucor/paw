// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	pawsync "go.lucor.dev/paw/internal/sync"
	"go.lucor.dev/paw/internal/test"
)

type syncViewRefreshBarrier struct {
	fyne.CanvasObject
	refreshed chan struct{}
}

func (v *syncViewRefreshBarrier) Refresh() {
	v.CanvasObject.Refresh()
	select {
	case v.refreshed <- struct{}{}:
	default:
	}
}

func syncViewText(view fyne.CanvasObject) string {
	var text strings.Builder
	for _, object := range fynetest.LaidOutObjects(view) {
		if label, ok := object.(*widget.Label); ok {
			text.WriteString(label.Text)
		}
	}
	return text.String()
}

func TestSyncReviewTerminalActionsNotifyResponder(t *testing.T) {
	for _, tc := range []struct {
		name      string
		different bool
		skip      bool
		cancel    bool
	}{
		{name: "identical"},
		{name: "all skipped", different: true, skip: true},
		{name: "cancel review", different: true, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testApp := test.NewApp()
			t.Cleanup(testApp.Quit)
			window := testApp.NewWindow("Sync")
			t.Cleanup(window.Close)
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			plannerStore, err := storage.NewFileStorage(t.TempDir())
			require.NoError(t, err)
			defer plannerStore.Close()
			plannerVault := test.CreateVault(t, plannerStore, "Planner")
			responderStore, err := storage.NewFileStorage(t.TempDir())
			require.NoError(t, err)
			defer responderStore.Close()
			responderVault := test.CreateVault(t, responderStore, "Responder")
			var itemID string
			if tc.different {
				item, err := model.NewNote("Remote note", "contents")
				require.NoError(t, err)
				itemID = item.ID
				require.NoError(t, responderStore.StoreItem(responderVault, item))
			}
			plannerPublic, _, err := plannerStore.LoadOrCreateSyncIdentity(plannerVault)
			require.NoError(t, err)
			responderPublic, _, err := responderStore.LoadOrCreateSyncIdentity(responderVault)
			require.NoError(t, err)
			require.NoError(t, plannerStore.AddSyncPeer(plannerVault, storage.SyncPeer{
				PublicKey: responderPublic.Bytes(),
				Name:      "Responder",
			}))
			require.NoError(t, responderStore.AddSyncPeer(responderVault, storage.SyncPeer{
				PublicKey: plannerPublic.Bytes(),
				Name:      "Planner",
			}))
			var plannerManager, responderManager pawsync.Manager
			planner, err := plannerManager.StartManual(ctx, plannerStore, plannerVault, "Planner")
			require.NoError(t, err)
			defer plannerManager.Stop()
			responder, err := responderManager.StartManual(ctx, responderStore, responderVault, "Responder")
			require.NoError(t, err)
			defer responderManager.Stop()
			link := pawsync.ConnectionLink{
				Host:        net.ParseIP("127.0.0.1").String(),
				Port:        responder.Port(),
				Fingerprint: pawsync.Fingerprint(responderPublic),
			}
			_, peer, err := planner.ConnectLink(ctx, link)
			require.NoError(t, err)
			peer.Name = "Responder"
			runCtx, runCancel := context.WithCancel(ctx)
			defer runCancel()
			run := &syncConnectRun{
				ctx:            runCtx,
				cancel:         runCancel,
				done:           make(chan struct{}),
				session:        planner,
				vault:          plannerVault,
				finishRequests: make(chan struct{}, 1),
			}
			a := &app{
				win:     window,
				main:    container.NewVScroll(widget.NewLabel("Planner")),
				syncRun: run,
				storage: plannerStore,
				vault:   plannerVault,
			}
			fyne.DoAndWait(func() {
				run.view = newSyncConnectView(syncConnectOptions{
					Back:       func() {},
					ShareLink:  func() {},
					ShowQRCode: func() {},
				})
				window.SetContent(run.view.view)
			})
			a.beginSyncReview(run, peer)
			require.NotNil(t, run.reviewView)
			if tc.cancel {
				fyne.DoAndWait(func() {
					for _, object := range test.LaidOutObjects(run.reviewView.view) {
						if button, ok := object.(*widget.Button); ok && button.Text == "Cancel" {
							test.Tap(button)
							break
						}
					}
				})
				require.ErrorIs(t, runCtx.Err(), context.Canceled)
				require.NoError(t, run.notifySyncOutcome(false, true))
				fyne.DoAndWait(func() { window.SetContent(widget.NewLabel("Closed")) })
				close(run.done)
			} else {
				fyne.DoAndWait(func() {
					if tc.skip {
						run.reviewView.actions[itemID].SetSelected("Skip")
						test.Tap(run.reviewView.review)
						test.Tap(run.confirmView.sync)
					} else {
						test.Tap(run.reviewView.review)
					}
				})
				select {
				case <-run.finishRequests:
					require.NoError(t, run.notifySyncOutcome(true, false))
				case <-ctx.Done():
					t.Fatal("Done did not request completion")
				}
			}
			select {
			case successful := <-responder.SyncOutcomes():
				require.Equal(t, !tc.cancel, successful)
				require.Equal(t, tc.cancel, responder.SyncOutcomeCancelled())
			case <-ctx.Done():
				t.Fatal("responder did not receive the outcome")
			}
			require.NoError(t, run.notifySyncOutcome(false, true))
			select {
			case <-responder.SyncOutcomes():
				t.Fatal("repeated termination sent a second outcome")
			default:
			}
			manifest, err := pawsync.BuildManifest(ctx, plannerStore, plannerVault)
			require.NoError(t, err)
			require.Empty(t, manifest.Items)
		})
	}
}

func TestRunSyncConnectReconcilesPartialIncomingSyncOnCancellation(t *testing.T) {
	driver := test.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Sync")
	t.Cleanup(window.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	t.Cleanup(cancel)

	receiverStore, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, receiverStore.Close()) })
	receiverVault := test.CreateVault(t, receiverStore, "Receiver")
	receiverID := receiverVault.Accounts[0].ID
	receiverPublic, _, err := receiverStore.LoadOrCreateSyncIdentity(receiverVault)
	require.NoError(t, err)

	senderStore, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, senderStore.Close()) })
	senderVault := test.CreateVault(t, senderStore, "Sender")
	senderPublic, _, err := senderStore.LoadOrCreateSyncIdentity(senderVault)
	require.NoError(t, err)
	require.NoError(t, receiverStore.AddSyncPeer(receiverVault, storage.SyncPeer{
		PublicKey: senderPublic.Bytes(),
		Name:      "Sender",
	}))
	require.NoError(t, senderStore.AddSyncPeer(senderVault, storage.SyncPeer{
		PublicKey: receiverPublic.Bytes(),
		Name:      "Receiver",
	}))
	for _, title := range []string{"Incoming SSH key", "Another SSH key"} {
		credential, err := GenerateSSHKey()
		require.NoError(t, err)
		credential.KeyComment = title
		item, err := model.NewSSHKey(title, credential, "", model.PasswordSettings{Mode: paw.CustomPassword})
		require.NoError(t, err)
		item.Metadata.AddToAgent = true
		require.NoError(t, senderStore.StoreItem(senderVault, item))
	}

	client := &lifecycleAgent{}
	receiverPort := 0
	listenerClosedAtAdd := false
	client.beforeAdd = func() {
		connection, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(receiverPort)), 50*time.Millisecond)
		if err == nil {
			_ = connection.Close()
			return
		}
		listenerClosedAtAdd = err != nil
	}
	runCtx, stopRun := context.WithCancel(ctx)
	run := &syncConnectRun{
		deviceName:              "Receiver",
		ctx:                     runCtx,
		cancel:                  stopRun,
		done:                    make(chan struct{}),
		manager:                 &pawsync.Manager{},
		vault:                   receiverVault,
		trustedByFingerprint:    make(map[string]syncConnectDevice),
		discoveredByFingerprint: make(map[string]syncConnectDevice),
	}
	contentUpdates := make(chan fyne.CanvasObject, 16)
	terminalViewUpdates := make(chan string, 1)
	shutdownWindow := &syncShutdownWindow{
		Window:         window,
		contentUpdates: contentUpdates,
		onContentSet: func(content fyne.CanvasObject) {
			text := syncViewText(content)
			if strings.Contains(text, "Sync cancelled") {
				select {
				case terminalViewUpdates <- text:
				default:
				}
			}
		},
	}
	a := &app{
		win:           shutdownWindow,
		storage:       receiverStore,
		vault:         receiverVault,
		vaultID:       receiverID,
		agentSessions: map[string]string{receiverID: "gui-session"},
		client:        client,
		syncRun:       run,
	}
	viewRefreshed := make(chan struct{}, 1)
	fyne.DoAndWait(func() {
		run.view = newSyncConnectView(syncConnectOptions{
			Back:       func() {},
			ShareLink:  func() {},
			ShowQRCode: func() {},
		})
		run.view.view = &syncViewRefreshBarrier{
			CanvasObject: run.view.view,
			refreshed:    viewRefreshed,
		}
		window.SetContent(run.view.view)
	})
	select {
	case <-viewRefreshed:
	default:
	}
	go a.runSyncConnect(run)
	t.Cleanup(func() {
		stopRun()
		select {
		case <-run.done:
		case <-time.After(5 * time.Second):
			t.Error("receiver Sync session did not stop")
		}
	})

	select {
	case <-viewRefreshed:
	case <-ctx.Done():
		t.Fatal("receiver Sync session did not become ready")
	}
	receiver := run.session
	require.NotNil(t, receiver)
	receiverPort = receiver.Port()
	var senderManager pawsync.Manager
	sender, err := senderManager.StartManual(ctx, senderStore, senderVault, "Sender")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, senderManager.Stop()) })
	_, peer, err := sender.ConnectLink(ctx, pawsync.ConnectionLink{
		Host:        "127.0.0.1",
		Port:        receiver.Port(),
		Fingerprint: pawsync.Fingerprint(receiverPublic),
	})
	require.NoError(t, err)
	peer.Name = "Receiver"
	localManifest, err := pawsync.BuildManifest(ctx, senderStore, senderVault)
	require.NoError(t, err)
	remoteManifest, err := sender.RemoteManifest(ctx, peer)
	require.NoError(t, err)
	diff, err := pawsync.BuildDiff(localManifest, remoteManifest)
	require.NoError(t, err)
	plan, err := pawsync.BuildPlan(diff, localManifest, remoteManifest)
	require.NoError(t, err)
	transferCtx, cancelTransfer := context.WithCancel(ctx)
	defer cancelTransfer()
	cancelAfterFirstItem := false
	result, err := sender.ExecuteWithProgress(transferCtx, peer, plan, func(_ pawsync.PlanEntry, started bool, transferErr error) {
		if !started && transferErr == nil && !cancelAfterFirstItem {
			cancelAfterFirstItem = true
			cancelTransfer()
		}
	})
	require.ErrorIs(t, err, context.Canceled)
	require.Len(t, result.Completed, 1)
	require.NoError(t, sender.NotifySyncCancelled(ctx, peer))

	var terminalViewText string
	select {
	case terminalViewText = <-terminalViewUpdates:
	case <-ctx.Done():
		t.Fatal("receiver did not show the cancelled Sync view")
	}
	require.Contains(t, terminalViewText, "Sync cancelled")
	require.True(t, listenerClosedAtAdd, "receiver listener must be closed when AddSSHKey is called")
	require.Len(t, client.added, 1)
	require.NoError(t, receiver.Wait())
	require.True(t,
		strings.HasPrefix(client.added[0], receiverID+":gui-session:Incoming SSH key:") ||
			strings.HasPrefix(client.added[0], receiverID+":gui-session:Another SSH key:"),
	)
	require.Empty(t, client.opened, "receiver reconciliation must reuse the existing GUI authorization")
}

func TestRunSyncConnectAbortsWhenInitialAgentSnapshotFails(t *testing.T) {
	driver := test.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Sync")
	t.Cleanup(window.Close)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Receiver")
	malformed, err := model.NewNote("Malformed SSH", "not an SSH key")
	require.NoError(t, err)
	malformed.Metadata.Type = model.SSHKeyItemType
	malformed.Metadata.AddToAgent = true
	require.NoError(t, store.StoreItem(vault, malformed))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	run := &syncConnectRun{
		deviceName:              "Receiver",
		ctx:                     ctx,
		cancel:                  cancel,
		done:                    make(chan struct{}),
		manager:                 &pawsync.Manager{},
		vault:                   vault,
		trustedByFingerprint:    make(map[string]syncConnectDevice),
		discoveredByFingerprint: make(map[string]syncConnectDevice),
	}
	a := &app{win: window, storage: store, syncRun: run}
	fyne.DoAndWait(func() {
		run.view = newSyncConnectView(syncConnectOptions{
			Back:       func() {},
			ShareLink:  func() {},
			ShowQRCode: func() {},
		})
		window.SetContent(run.view.view)
	})
	go a.runSyncConnect(run)
	select {
	case <-run.done:
	case <-time.After(5 * time.Second):
		t.Fatal("receiver Sync setup did not finish")
	}
	fyne.DoAndWait(func() {})

	var status string
	fyne.DoAndWait(func() { status = run.view.status.Text })
	require.Contains(t, status, "SSH")
	require.Nil(t, run.session, "Sync listener must not start without the initial SSH snapshot")
}
