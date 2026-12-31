// SPDX-FileCopyrightText: 2023-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/test"
	"go.lucor.dev/paw/internal/test/agenttest"
	"golang.org/x/crypto/ssh"
)

// Test_Client exercises the control client against its own SSH agent.
func Test_Client(t *testing.T) {
	s := agenttest.NewStorage(t)
	server := NewCLI()
	t.Cleanup(func() { _ = server.Close() })

	vault := test.CreateVault(t, s, "client-test")
	listeners, err := Start(server, s)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- listeners.Serve() }()
	t.Cleanup(func() {
		_ = listeners.sshListener.Close()
		_ = listeners.pawListener.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("agent did not stop during cleanup")
		}
	})
	vaultID := vault.Accounts[0].ID
	key := vault.Key()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	publicKey, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	client, err := NewClient(s.SocketPawPath())
	require.NoError(t, err)
	defer client.Close()
	sshClient := server

	t.Run("interface", func(t *testing.T) {
		at, err := client.Type()
		require.NoError(t, err)
		require.EqualValues(t, CLI, at)

		sid, err := client.Unlock(vaultID, key, 0)
		require.NoError(t, err)
		require.Contains(t, sid, SessionIDPrefix)

		sessions, err := client.Sessions()
		require.NoError(t, err)
		assert.Len(t, sessions, 1)

		assert.Equal(t, vaultID, sessions[0].Vault)
		assert.Equal(t, sid, sessions[0].ID)

		keySession, err := client.Key(vaultID, sid)
		require.NoError(t, err)
		require.Equal(t, key, keySession)
		require.NoError(t, client.AddSSHKey(private, "managed", vaultID, sid))
		comment := "  déploy 🔐  "
		require.NoError(t, client.UpdateSSHKeyComment(publicKey, comment, vaultID))
		listed, err := sshClient.List()
		require.NoError(t, err)
		require.Len(t, listed, 1)
		require.Equal(t, comment, listed[0].Comment)
		_, err = sshClient.Sign(publicKey, []byte("unlocked"))
		require.NoError(t, err)
		signers, err := server.Signers()
		require.NoError(t, err)
		require.Len(t, signers, 1)

		err = client.Lock(vaultID)
		require.NoError(t, err)
		require.NoError(t, client.UpdateSSHKeyComment(publicKey, "", vaultID))
		_, err = signers[0].Sign(rand.Reader, []byte("locked"))
		require.Error(t, err)
		require.Error(t, client.AddSSHKey(private, "delayed", vaultID, sid))
		_, err = sshClient.Sign(publicKey, []byte("locked"))
		require.Error(t, err)
		listed, err = sshClient.List()
		require.NoError(t, err)
		require.Len(t, listed, 1)
		require.Equal(t, publicKey.Marshal(), listed[0].Blob)

		sid, err = client.Unlock(vaultID, key, 0)
		require.NoError(t, err)
		listed, err = sshClient.List()
		require.NoError(t, err)
		require.Equal(t, "", listed[0].Comment)
		require.NoError(t, client.AddSSHKey(private, "managed", vaultID, sid))
		_, err = sshClient.Sign(publicKey, []byte("unlocked again"))
		require.NoError(t, err)
		require.NoError(t, client.Lock(vaultID))
	})

	t.Run("lifetime session", func(t *testing.T) {
		lifetime := 1 * time.Second
		sid, err := client.Unlock(vaultID, key, lifetime)
		require.NoError(t, err)
		require.Contains(t, sid, SessionIDPrefix)
		longSession, err := client.Unlock(vaultID, key, 1200*time.Millisecond)
		require.NoError(t, err)
		require.NoError(t, client.AddSSHKey(private, "managed", vaultID, sid))
		require.NoError(t, client.AddSSHKey(private, "managed", vaultID, longSession))

		sessions, err := client.Sessions()
		require.NoError(t, err)
		assert.Len(t, sessions, 2)
		assert.Contains(t, []string{sessions[0].ID, sessions[1].ID}, sid)
		assert.Equal(t, vaultID, sessions[0].Vault)
		assert.Contains(t, []string{sessions[0].ID, sessions[1].ID}, sid)

		keySession, err := client.Key(vaultID, sid)
		require.NoError(t, err)
		require.Equal(t, key, keySession)

		time.Sleep(lifetime + 10*time.Millisecond)
		_, err = sshClient.Sign(publicKey, []byte("other session still active"))
		require.NoError(t, err)
		sessions, err = client.Sessions()
		require.NoError(t, err)
		require.Len(t, sessions, 1)
		require.Equal(t, longSession, sessions[0].ID)
		time.Sleep(250 * time.Millisecond)
		_, err = sshClient.Sign(publicKey, []byte("expired"))
		require.Error(t, err)
		listed, err := sshClient.List()
		require.NoError(t, err)
		require.Len(t, listed, 1)

		keySession, err = client.Key(vaultID, sid)
		require.Error(t, err)
		require.Nil(t, keySession)
	})

	t.Run("remove while ssh agent locked", func(t *testing.T) {
		_, managedPrivate, err := ed25519.GenerateKey(rand.Reader)
		require.NoError(t, err)
		managedPublic, err := ssh.NewPublicKey(managedPrivate.Public())
		require.NoError(t, err)
		sid, err := client.Unlock(vaultID, key, 0)
		require.NoError(t, err)
		require.NoError(t, client.AddSSHKey(managedPrivate, "managed", vaultID, sid))
		passphrase := []byte("agent passphrase")
		require.NoError(t, server.Lock(passphrase))
		require.NoError(t, client.RemoveSSHKey(managedPublic, vaultID))
		require.NoError(t, server.Unlock(passphrase))
		_, err = sshClient.Sign(managedPublic, []byte("removed while locked"))
		require.Error(t, err)
	})

	t.Run("delete vault", func(t *testing.T) {
		vault := test.CreateVault(t, s, "client-delete-vault")
		deleteVaultID := vault.Accounts[0].ID
		sessionID, err := client.Unlock(deleteVaultID, vault.Key(), 0)
		require.NoError(t, err)
		_, managedPrivate, err := ed25519.GenerateKey(rand.Reader)
		require.NoError(t, err)
		managedPublic, err := ssh.NewPublicKey(managedPrivate.Public())
		require.NoError(t, err)
		require.NoError(t, client.AddSSHKey(managedPrivate, "managed", deleteVaultID, sessionID))

		passphrase := []byte("agent passphrase")
		require.NoError(t, server.Lock(passphrase))
		require.NoError(t, client.DeleteVault(deleteVaultID))
		require.NoError(t, client.DeleteVault(deleteVaultID), "deleting the same vault twice is safe")
		require.Error(t, client.DeleteVault(""), "empty vault IDs must be rejected")
		require.NoError(t, server.Unlock(passphrase))
		sessions, err := client.Sessions()
		require.NoError(t, err)
		for _, session := range sessions {
			require.NotEqual(t, sessionID, session.ID)
		}
		keys, err := sshClient.List()
		require.NoError(t, err)
		for _, key := range keys {
			require.NotEqual(t, managedPublic.Marshal(), key.Blob)
		}
	})
}
