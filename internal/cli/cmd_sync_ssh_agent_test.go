// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"bufio"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/sshkey"
	"go.lucor.dev/paw/internal/storage"
	pawsync "go.lucor.dev/paw/internal/sync"
	test "go.lucor.dev/paw/internal/test"
)

func TestSyncRefreshesChangedSSHAgentIdentities(t *testing.T) {
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	removed := storeSyncSSHKey(t, store, vault, "Removed")
	disabled := storeSyncSSHKey(t, store, vault, "Disabled")
	unchanged := storeSyncSSHKey(t, store, vault, "Unchanged")
	renamed := storeSyncSSHKey(t, store, vault, "Rename only")
	enabled := storeSyncSSHKey(t, store, vault, "Enabled")
	enabled.Metadata.AddToAgent = false
	require.NoError(t, store.StoreItem(vault, enabled))

	client := &editSSHKeyAgentStub{vaultKey: vault.Key()}
	base := &command{
		storage: store,
		agentClient: func(string) (agent.PawAgent, error) {
			return client, nil
		},
	}
	cmd := &SyncCmd{command: base}
	previous, err := pawsync.SSHAgentIdentities(store, vault)
	require.NoError(t, err)
	removedPublic := syncSSHItemPublicKey(t, removed)
	disabledPublic := syncSSHItemPublicKey(t, disabled)
	unchangedPublic := syncSSHItemPublicKey(t, unchanged)
	renamedPublic := syncSSHItemPublicKey(t, renamed)
	enabledPublic := syncSSHItemPublicKey(t, enabled)
	require.Equal(t, map[string]pawsync.SSHAgentIdentity{
		string(removedPublic.Marshal()):   {ItemID: removed.ID, Comment: "Removed"},
		string(disabledPublic.Marshal()):  {ItemID: disabled.ID, Comment: "Disabled"},
		string(unchangedPublic.Marshal()): {ItemID: unchanged.ID, Comment: "Unchanged"},
		string(renamedPublic.Marshal()):   {ItemID: renamed.ID, Comment: "Rename only"},
	}, previous)

	require.NoError(t, store.DeleteItem(vault, removed.ID))
	disabled.Metadata.AddToAgent = false
	require.NoError(t, store.StoreItem(vault, disabled))
	require.NoError(t, unchanged.SetSSHKeyComment(0, ""))
	require.NoError(t, store.StoreItem(vault, unchanged))
	renamed.Title = "Renamed only"
	require.NoError(t, store.StoreItem(vault, renamed))
	enabled.Metadata.AddToAgent = true
	require.NoError(t, store.StoreItem(vault, enabled))
	newItem := storeSyncSSHKey(t, store, vault, "New")
	newPublic := syncSSHItemPublicKey(t, newItem)
	require.NoError(t, os.WriteFile(test.ItemFilePath(t, store.Root(), disabled), []byte("unreadable ciphertext"), 0o600))

	require.NoError(t, cmd.refreshSSHAgentIdentities(vault.Key(), vault.Accounts[0].ID, "active-session", previous))

	require.ElementsMatch(t, [][]byte{removedPublic.Marshal(), disabledPublic.Marshal()}, syncSSHAgentPublicKeyBlobs(client.publicKeys))
	addedPublicKeys := make([][]byte, 0, len(client.privateKeys))
	for _, privateKey := range client.privateKeys {
		signer, err := ssh.NewSignerFromKey(privateKey)
		require.NoError(t, err)
		addedPublicKeys = append(addedPublicKeys, signer.PublicKey().Marshal())
	}
	require.ElementsMatch(t, [][]byte{newPublic.Marshal(), enabledPublic.Marshal()}, addedPublicKeys)
	require.NotContains(t, addedPublicKeys, unchangedPublic.Marshal())
	require.ElementsMatch(t, []string{"New", "Enabled"}, client.comments)
	require.Len(t, client.sessionIDs, 2)
	require.ElementsMatch(t, []string{"active-session", "active-session"}, client.sessionIDs)
	require.Equal(t, []string{vault.Accounts[0].ID, vault.Accounts[0].ID, vault.Accounts[0].ID, vault.Accounts[0].ID}, client.vaultIDs)
	require.NotContains(t, client.comments, "Renamed unchanged key")
	require.Len(t, client.updated, 1)
	require.Equal(t, vault.Accounts[0].ID+":"+ssh.FingerprintSHA256(unchangedPublic)+":", client.updated[0])
}

func TestSyncRemovesSSHAgentIdentityWithoutSession(t *testing.T) {
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	removed := storeSyncSSHKey(t, store, vault, "Removed")
	client := &editSSHKeyAgentStub{vaultKey: vault.Key()}
	cmd := &SyncCmd{command: &command{
		storage: store,
		agentClient: func(string) (agent.PawAgent, error) {
			return client, nil
		},
	}}
	previous, err := pawsync.SSHAgentIdentities(store, vault)
	require.NoError(t, err)
	removedPublic := syncSSHItemPublicKey(t, removed)
	require.NoError(t, store.DeleteItem(vault, removed.ID))

	require.NoError(t, cmd.refreshSSHAgentIdentities(vault.Key(), vault.Accounts[0].ID, "", previous))

	require.Equal(t, [][]byte{removedPublic.Marshal()}, syncSSHAgentPublicKeyBlobs(client.publicKeys))
	require.Empty(t, client.privateKeys)
}

func TestSyncRefreshUpdatesSSHAgentCommentWithoutSession(t *testing.T) {
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	item := storeSyncSSHKey(t, store, vault, "Before")
	publicKey := syncSSHItemPublicKey(t, item)
	client := &editSSHKeyAgentStub{vaultKey: vault.Key()}
	cmd := &SyncCmd{command: &command{
		storage: store,
		agentClient: func(string) (agent.PawAgent, error) {
			return client, nil
		},
	}}
	previous, err := pawsync.SSHAgentIdentities(store, vault)
	require.NoError(t, err)
	require.NoError(t, item.SetSSHKeyComment(0, ""))
	require.NoError(t, store.StoreItem(vault, item))

	require.NoError(t, cmd.refreshSSHAgentIdentities(vault.Key(), vault.Accounts[0].ID, "", previous))

	require.Equal(t, []string{vault.Accounts[0].ID + ":" + ssh.FingerprintSHA256(publicKey) + ":"}, client.updated)
	require.Empty(t, client.privateKeys)
	require.Empty(t, client.publicKeys)
	require.Empty(t, client.sessionIDs)
}

func TestSyncRefreshRemovesInitialIdentitiesWhenVaultReloadFails(t *testing.T) {
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	first := storeSyncSSHKey(t, store, vault, "First")
	second := storeSyncSSHKey(t, store, vault, "Second")
	base := &command{storage: store}
	cmd := &SyncCmd{command: base}
	previous, err := pawsync.SSHAgentIdentities(store, vault)
	require.NoError(t, err)
	wrongKey, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	_, reloadErr := store.LoadVault(vault.Accounts[0].ID, wrongKey)
	require.Error(t, reloadErr)
	removeErr := errors.New("agent removal failed")
	client := &editSSHKeyAgentStub{err: removeErr}
	base.agentClient = func(string) (agent.PawAgent, error) {
		return client, nil
	}
	firstPublic := syncSSHItemPublicKey(t, first)
	secondPublic := syncSSHItemPublicKey(t, second)

	err = cmd.refreshSSHAgentIdentities(wrongKey, vault.Accounts[0].ID, "active-session", previous)

	require.ErrorContains(t, err, "reload vault after Sync: "+reloadErr.Error())
	require.ErrorIs(t, err, removeErr)
	require.ElementsMatch(t, [][]byte{firstPublic.Marshal(), secondPublic.Marshal()}, syncSSHAgentPublicKeyBlobs(client.publicKeys))
	require.Empty(t, client.privateKeys)
}

func TestSyncRefreshRemovesInitialIdentitiesWhenSSHSnapshotFails(t *testing.T) {
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	first := storeSyncSSHKey(t, store, vault, "First")
	second := storeSyncSSHKey(t, store, vault, "Second")
	base := &command{storage: store}
	cmd := &SyncCmd{command: base}
	previous, err := pawsync.SSHAgentIdentities(store, vault)
	require.NoError(t, err)
	firstPublic := syncSSHItemPublicKey(t, first)
	secondPublic := syncSSHItemPublicKey(t, second)
	malformed, err := model.NewNote("Malformed SSH", "not an SSH key")
	require.NoError(t, err)
	malformed.Metadata.Type = model.SSHKeyItemType
	malformed.Metadata.AddToAgent = true
	require.NoError(t, store.StoreItem(vault, malformed))
	_, snapshotErr := pawsync.SSHAgentIdentities(store, vault)
	require.Error(t, snapshotErr)
	removeErr := errors.New("agent removal failed")
	client := &editSSHKeyAgentStub{err: removeErr}
	base.agentClient = func(string) (agent.PawAgent, error) {
		return client, nil
	}

	err = cmd.refreshSSHAgentIdentities(vault.Key(), vault.Accounts[0].ID, "active-session", previous)

	require.ErrorContains(t, err, "load SSH keys after Sync: "+snapshotErr.Error())
	require.ErrorIs(t, err, removeErr)
	require.ElementsMatch(t, [][]byte{firstPublic.Marshal(), secondPublic.Marshal()}, syncSSHAgentPublicKeyBlobs(client.publicKeys))
	require.Empty(t, client.privateKeys)
}

func TestSyncRefreshesSSHAgentAfterOutputFailure(t *testing.T) {
	t.Setenv("TERM", "xterm")
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	removed := storeSyncSSHKey(t, store, vault, "Before Sync")
	removedPublic := syncSSHItemPublicKey(t, removed)
	writeErr := errors.New("terminal output failed")
	client := &editSSHKeyAgentStub{vaultKey: vault.Key()}
	writer := &syncSSHMutationFailWriter{err: writeErr}
	base := &command{
		storage: store,
		prompter: &prompter{
			input:       bufio.NewReader(strings.NewReader("")),
			interactive: true,
		},
		errOut: writer,
		getenv: func(name string) string {
			if name == paw.ENV_SESSION {
				return "active-session"
			}
			return ""
		},
		agentClient: func(string) (agent.PawAgent, error) {
			return client, nil
		},
	}
	writer.mutate = func() {
		require.NoError(t, store.DeleteItem(vault, removed.ID))
		storeSyncSSHKey(t, store, vault, "After Sync")
	}
	cmd := &SyncCmd{command: base, vaultName: "Personal", link: "direct"}

	err = cmd.Run(t.Context(), nil)

	require.ErrorIs(t, err, writeErr)
	require.Equal(t, [][]byte{removedPublic.Marshal()}, syncSSHAgentPublicKeyBlobs(client.publicKeys))
	require.Len(t, client.privateKeys, 1)
	require.Equal(t, []string{"active-session"}, client.sessionIDs)
	require.Empty(t, writer.output.String())
}

func TestSyncWarnsAboutSSHAgentUnavailabilityWithoutChangingResult(t *testing.T) {
	t.Setenv("TERM", "xterm")
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	storeSyncSSHKey(t, store, vault, "Existing")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	agentErr := errors.New("agent unavailable")
	client := &editSSHKeyAgentStub{vaultKey: vault.Key()}
	writer := &syncSSHMutationFailWriter{}
	clientRequests := 0
	base := &command{
		storage: store,
		prompter: &prompter{
			input:       bufio.NewReader(strings.NewReader("")),
			interactive: true,
		},
		errOut: writer,
		getenv: func(name string) string {
			if name == paw.ENV_SESSION {
				return "active-session"
			}
			return ""
		},
		agentClient: func(string) (agent.PawAgent, error) {
			clientRequests++
			if clientRequests == 1 {
				return client, nil
			}
			return nil, agentErr
		},
	}
	writer.mutate = func() { storeSyncSSHKey(t, store, vault, "New") }
	writer.afterFirst = cancel
	link := pawsync.ConnectionLink{Host: "127.0.0.1", Port: 1, Fingerprint: strings.Repeat("a", 64)}.String()
	cmd := &SyncCmd{command: base, vaultName: "Personal", link: link}

	err = cmd.Run(ctx, nil)

	require.NoError(t, err, "cancelled Sync keeps its existing successful result")
	require.NotErrorIs(t, err, agentErr)
	require.Contains(t, writer.output.String(), "could not refresh SSH keys in the agent")
	require.Contains(t, writer.output.String(), agentErr.Error())
}

type syncSSHMutationFailWriter struct {
	err        error
	mutate     func()
	afterFirst func()
	failed     bool
	output     strings.Builder
}

func (writer *syncSSHMutationFailWriter) Write(data []byte) (int, error) {
	if writer.mutate != nil {
		writer.mutate()
		writer.mutate = nil
	}
	if !writer.failed {
		writer.failed = true
		if writer.afterFirst != nil {
			writer.afterFirst()
			writer.afterFirst = nil
		}
		if writer.err != nil {
			return 0, writer.err
		}
	}
	return writer.output.Write(data)
}

func storeSyncSSHKey(t *testing.T, store *storage.FileStorage, vault *model.Vault, title string) *model.Item {
	t.Helper()
	key, err := sshkey.GenerateKey()
	require.NoError(t, err)
	credential, err := model.EncodeSSHKey(key.PrivateKey(), key.PublicKey().Type(), title)
	require.NoError(t, err)
	item, err := model.NewSSHKey(title, credential, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Metadata.AddToAgent = true
	require.NoError(t, store.StoreItem(vault, item))
	return item
}

func syncSSHItemPublicKey(t *testing.T, item *model.Item) ssh.PublicKey {
	t.Helper()
	credential, err := item.SSHKey()
	require.NoError(t, err)
	_, publicKey, err := model.ParseSSHKey(credential)
	require.NoError(t, err)
	return publicKey
}

func syncSSHAgentPublicKeyBlobs(publicKeys []ssh.PublicKey) [][]byte {
	blobs := make([][]byte, 0, len(publicKeys))
	for _, publicKey := range publicKeys {
		blobs = append(blobs, publicKey.Marshal())
	}
	return blobs
}
