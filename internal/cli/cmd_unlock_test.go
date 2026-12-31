// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	test "go.lucor.dev/paw/internal/test"
)

func TestUnlockLoadsOnlyEnabledSSHKeys(t *testing.T) {
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal")
	broken := storeSyncSSHKey(t, store, vault, "Enabled but unreadable")
	enabled := storeSyncSSHKey(t, store, vault, "Enabled and readable")
	disabled := storeSyncSSHKey(t, store, vault, "Disabled")
	disabled.Metadata.AddToAgent = false
	require.NoError(t, store.StoreItem(vault, disabled))
	for _, unavailable := range []*model.Item{broken, disabled} {
		require.NoError(t, os.WriteFile(test.ItemFilePath(t, store.Root(), unavailable), []byte("unreadable ciphertext"), 0o600))
	}

	client := &unlockSSHKeyAgent{editSSHKeyAgentStub: editSSHKeyAgentStub{vaultKey: vault.Key()}}
	t.Setenv(paw.ENV_SESSION, "existing-session")
	base := &command{
		storage: store,
		getenv:  os.Getenv,
		agentClient: func(string) (agent.PawAgent, error) {
			return client, nil
		},
	}
	stdout, stderr, err := executeSubcommand(t, []string{"unlock", "--lifetime", "5m", "Personal"}, newUnlockCommand, base, "")
	require.NoError(t, err)
	require.Equal(t, "unlocked-session\n", stdout)
	require.Contains(t, stderr, `could not load SSH key "Enabled but unreadable"`)
	require.NotContains(t, stderr, "Disabled")
	require.Equal(t, 5*time.Minute, client.lifetime)
	require.Equal(t, []string{vault.Accounts[0].ID}, client.vaultIDs)
	require.Equal(t, []string{"unlocked-session"}, client.sessionIDs)
	require.Equal(t, []string{"Enabled and readable"}, client.comments)
	require.Len(t, client.privateKeys, 1)
	signer, err := ssh.NewSignerFromKey(client.privateKeys[0])
	require.NoError(t, err)
	require.Equal(t, syncSSHItemPublicKey(t, enabled).Marshal(), signer.PublicKey().Marshal())
}

type unlockSSHKeyAgent struct {
	editSSHKeyAgentStub
	lifetime time.Duration
}

func (a *unlockSSHKeyAgent) Unlock(_ string, _ *paw.Key, lifetime time.Duration) (string, error) {
	a.lifetime = lifetime
	return "unlocked-session", nil
}
