// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"
)

func TestGUIAuthorizationIsRevokedWhenAgentConnectionCloses(t *testing.T) {
	server := NewGUI(nil)
	serverConn, clientConn := net.Pipe()
	owner := fmt.Sprintf("%p", serverConn)
	done := make(chan struct{})
	go func() { server.serveConn(serverConn); close(done) }()
	client := sshagent.NewClient(clientConn)
	request, err := json.Marshal(Session{Vault: "vault-id"})
	require.NoError(t, err)
	response, err := client.Extension(SessionExtension, append([]byte{SessionActionUnlock}, request...))
	require.NoError(t, err)
	sessionID := string(response)
	server.mu.Lock()
	require.Equal(t, owner, server.sessions[sessionID].owner)
	server.mu.Unlock()

	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	publicKey, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	require.NoError(t, server.addManagedKey(private, "managed", "vault-id", sessionID))

	require.NoError(t, clientConn.Close())
	<-done
	keys, err := server.List()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.Equal(t, publicKey.Marshal(), keys[0].Blob)
	_, err = server.Sign(publicKey, []byte("disconnect"))
	require.Error(t, err)
}

func TestSSHOnlyConnectionSupportsStandardOperationsAndRejectsPawExtensions(t *testing.T) {
	server := NewGUI(nil)
	serverConn, clientConn := net.Pipe()
	done := make(chan struct{})
	go func() {
		server.serveSSHConn(serverConn, Requester{})
		close(done)
	}()
	defer func() {
		_ = clientConn.Close()
		<-done
	}()
	client := sshagent.NewClient(clientConn)

	_, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	require.NoError(t, client.Add(sshagent.AddedKey{PrivateKey: private, Comment: "external"}))
	keys, err := client.List()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	publicKey, err := ssh.NewPublicKey(private.Public())
	require.NoError(t, err)
	data := []byte("wire-level signing")
	signature, err := client.SignWithFlags(publicKey, data, sshagent.SignatureFlags(0))
	require.NoError(t, err)
	require.NoError(t, publicKey.Verify(data, signature))

	for _, extension := range []string{SessionExtension, ManagedKeyExtension, TypeExtension} {
		_, err := client.Extension(extension, nil)
		require.ErrorIs(t, err, sshagent.ErrExtensionUnsupported, extension)
	}
}

func TestSSHOnlyConnectionSupportsOnDemandUnlock(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	publicKey, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	vaultID := "canonical-vault-id"
	var server *Agent
	server = NewGUI(func(requestedVaultID string, requester Requester) error {
		if requester != (Requester{}) {
			return fmt.Errorf("unexpected requester: %+v", requester)
		}
		sessionID, err := server.createSession(&Session{Vault: requestedVaultID})
		if err != nil {
			return err
		}
		return server.addManagedKey(private, "managed", requestedVaultID, string(sessionID))
	})
	prepareInactiveManagedKey(t, server, publicKey, private, vaultID)
	serverConn, clientConn := net.Pipe()
	done := make(chan struct{})
	go func() {
		server.serveSSHConn(serverConn, identifyRequester(serverConn))
		close(done)
	}()
	defer func() {
		_ = clientConn.Close()
		<-done
	}()

	data := []byte("wire-level on-demand unlock")
	signature, err := sshagent.NewClient(clientConn).Sign(publicKey, data)
	require.NoError(t, err)
	require.NoError(t, publicKey.Verify(data, signature))
}

func TestGUIManagedKeySigningUnlocksVaultOnDemand(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	publicKey, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	vaultID := "canonical-vault-id"
	var server *Agent
	unlockCalls := 0
	server = NewGUI(func(requestedVaultID string, _ Requester) error {
		unlockCalls++
		require.Equal(t, vaultID, requestedVaultID)
		sessionID, err := server.createSession(&Session{Vault: requestedVaultID})
		if err != nil {
			return err
		}
		return server.addManagedKey(private, "managed", requestedVaultID, string(sessionID))
	})
	prepareInactiveManagedKey(t, server, publicKey, private, vaultID)

	data := []byte("on-demand unlock")
	signature, err := server.Sign(publicKey, data)
	require.NoError(t, err)
	require.NoError(t, publicKey.Verify(data, signature))
	require.Equal(t, 1, unlockCalls)
}

func TestGUIManagedKeySigningRejectsFailedOrMissingUnlock(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		withUnlock bool
	}{
		{name: "callback failure", withUnlock: true},
		{name: "missing callback"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			public, private, err := ed25519.GenerateKey(rand.Reader)
			require.NoError(t, err)
			publicKey, err := ssh.NewPublicKey(public)
			require.NoError(t, err)
			unlockCalls := 0
			var server *Agent
			if testCase.withUnlock {
				server = NewGUI(func(string, Requester) error {
					unlockCalls++
					return errors.New("unlock rejected")
				})
			} else {
				server = NewGUI(nil)
			}
			prepareInactiveManagedKey(t, server, publicKey, private, "vault-id")

			_, err = server.Sign(publicKey, []byte("rejected"))
			require.Error(t, err)
			if testCase.withUnlock {
				require.EqualError(t, err, "unlock rejected")
				require.Equal(t, 1, unlockCalls)
			} else {
				require.Equal(t, 0, unlockCalls)
			}
		})
	}
}

func TestGUIManagedKeySigningRevalidatesAuthorizationAfterUnlock(t *testing.T) {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	publicKey, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	unlockCalls := 0
	server := NewGUI(func(string, Requester) error {
		unlockCalls++
		return nil
	})
	prepareInactiveManagedKey(t, server, publicKey, private, "vault-id")

	_, err = server.Sign(publicKey, []byte("not authorized after unlock"))
	require.Error(t, err)
	require.Equal(t, 1, unlockCalls)
}

func TestGUIAgentDoesNotUnlockForOtherSigningRequests(t *testing.T) {
	unlockCalls := 0
	server := NewGUI(func(string, Requester) error {
		unlockCalls++
		return nil
	})
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	publicKey, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	require.NoError(t, server.Add(sshagent.AddedKey{PrivateKey: private, Comment: "external"}))
	_, err = server.Sign(publicKey, []byte("external key"))
	require.NoError(t, err)
	unknownPublic, _, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	unknownKey, err := ssh.NewPublicKey(unknownPublic)
	require.NoError(t, err)
	_, err = server.Sign(unknownKey, []byte("unknown key"))
	require.Error(t, err)
	_, err = server.List()
	require.NoError(t, err)
	require.Equal(t, 0, unlockCalls)

	managedPublic, managedPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	managedKey, err := ssh.NewPublicKey(managedPublic)
	require.NoError(t, err)
	prepareInactiveManagedKey(t, server, managedKey, managedPrivate, "vault-id")
	require.NoError(t, server.Lock([]byte("agent passphrase")))
	_, err = server.Sign(managedKey, []byte("locked agent"))
	require.Error(t, err)
	require.Equal(t, 0, unlockCalls)
}

func prepareInactiveManagedKey(t *testing.T, server *Agent, publicKey ssh.PublicKey, privateKey ed25519.PrivateKey, vaultID string) {
	t.Helper()
	sessionID, err := server.createSession(&Session{Vault: vaultID})
	require.NoError(t, err)
	require.NoError(t, server.addManagedKey(privateKey, "managed", vaultID, string(sessionID)))
	server.mu.Lock()
	server.revokeSessionLocked(string(sessionID))
	managed, ok := server.managedKeys[string(publicKey.Marshal())]
	server.mu.Unlock()
	require.True(t, ok)
	require.Empty(t, managed.sessions)
}

func TestManagedCommentUpdatePreservesAuthorizationsAndRetainedIdentity(t *testing.T) {
	server := NewCLI()
	defer server.Close()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	publicKey, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	sessionID := "comment-session"
	server.sessions[sessionID] = session{id: sessionID, vaultName: "vault-id"}
	require.NoError(t, server.addManagedKey(private, "initial", "vault-id", sessionID))
	secondSessionID := "second-comment-session"
	server.sessions[secondSessionID] = session{id: secondSessionID, vaultName: "vault-id"}
	require.NoError(t, server.addManagedKey(private, "initial", "vault-id", secondSessionID))
	previous, err := server.List()
	require.NoError(t, err)
	require.NoError(t, server.updateManagedKeyComment(publicKey, "  Δοκιμή 🔑\t", "vault-id"))
	require.Equal(t, "initial", previous[0].Comment, "comment updates must not mutate returned identity objects")
	listed, err := server.List()
	require.NoError(t, err)
	require.Equal(t, "  Δοκιμή 🔑\t", listed[0].Comment)
	_, err = server.Sign(publicKey, []byte("still authorized"))
	require.NoError(t, err)
	require.ErrorContains(t, server.updateManagedKeyComment(publicKey, "wrong", "other-vault"), "another vault")

	server.mu.Lock()
	server.revokeSessionLocked(sessionID)
	server.mu.Unlock()
	_, err = server.Sign(publicKey, []byte("other authorization remains"))
	require.NoError(t, err)
	server.mu.Lock()
	server.revokeSessionLocked(secondSessionID)
	server.mu.Unlock()
	listed, err = server.List()
	require.NoError(t, err)
	require.Equal(t, "  Δοκιμή 🔑\t", listed[0].Comment)
	_, err = server.Sign(publicKey, []byte("revoked"))
	require.Error(t, err)
	loadedKeys, err := server.keyring.List()
	require.NoError(t, err)
	require.Empty(t, loadedKeys, "final revocation must remove private key material")

	sessionID = "reregistered-session"
	server.sessions[sessionID] = session{id: sessionID, vaultName: "vault-id"}
	require.NoError(t, server.addManagedKey(private, "cleared", "vault-id", sessionID))
	listed, err = server.List()
	require.NoError(t, err)
	require.Equal(t, "cleared", listed[0].Comment)
}

func TestManagedCommentUpdateIgnoresAbsentAndExternalIdentities(t *testing.T) {
	server := NewCLI()
	defer server.Close()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	publicKey, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	require.NoError(t, server.updateManagedKeyComment(publicKey, "absent", "vault-id"))
	require.NoError(t, server.Add(sshagent.AddedKey{PrivateKey: private, Comment: "external"}))
	require.NoError(t, server.updateManagedKeyComment(publicKey, "ignored", "vault-id"))
	listed, err := server.List()
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, "external", listed[0].Comment)
}

func TestFailedManagedKeyRegistrationKeepsRetainedComment(t *testing.T) {
	server := NewCLI()
	defer server.Close()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	publicKey, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	prepareInactiveManagedKey(t, server, publicKey, private, "vault-id")
	require.Error(t, server.addManagedKey(private, "must not persist", "vault-id", "missing-session"))
	listed, err := server.List()
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.Equal(t, "managed", listed[0].Comment)
}

func TestExternalAndManagedDuplicateKeysCannotChangeOwnership(t *testing.T) {
	server := NewCLI()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	publicKey, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	session := session{id: "session-id", vaultName: "vault-id"}
	server.sessions[session.id] = session
	require.NoError(t, server.addManagedKey(private, "managed", session.vaultName, session.id))
	otherSessionID, err := server.createSession(&Session{Vault: "other-vault"})
	require.NoError(t, err)
	err = server.addManagedKey(private, "managed", "other-vault", string(otherSessionID))
	require.Error(t, err)
	signers, err := server.Signers()
	require.NoError(t, err)
	require.Len(t, signers, 1)
	err = server.removeManagedKey(publicKey, "other-vault")
	require.Error(t, err)
	err = server.Add(sshagent.AddedKey{PrivateKey: private, Comment: "external"})
	require.Error(t, err)
	require.NoError(t, server.removeManagedKey(publicKey, session.vaultName))
	require.NoError(t, server.Add(sshagent.AddedKey{PrivateKey: private, Comment: "external"}))
	err = server.addManagedKey(private, "managed", session.vaultName, session.id)
	require.Error(t, err)
	_, err = signers[0].Sign(rand.Reader, []byte("removed managed signer"))
	require.Error(t, err)
	_, err = server.Sign(publicKey, []byte("external remains usable"))
	require.NoError(t, err)
}

func TestVaultRevocationWhileSSHAgentLocked(t *testing.T) {
	server := NewCLI()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	key, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	server.sessions["first"] = session{vaultName: "vault"}
	require.NoError(t, server.addManagedKey(private, "", "vault", "first"))
	passphrase := []byte("agent passphrase")
	require.NoError(t, server.Lock(passphrase))
	keys, err := server.List()
	require.NoError(t, err)
	require.Empty(t, keys)
	require.Error(t, server.RemoveAll())
	_, err = server.Extension(SessionExtension, append([]byte{SessionActionLock}, "vault"...))
	require.NoError(t, err)
	_, err = server.keyring.Sign(key, []byte("revoked while locked"))
	require.Error(t, err)
	_, err = server.createSession(&Session{Vault: "vault"})
	require.NoError(t, err)
	require.NoError(t, server.Unlock(passphrase))
	_, err = server.keyring.Sign(key, []byte("revoked"))
	require.Error(t, err)
	require.NoError(t, server.Remove(key))
	keys, err = server.List()
	require.NoError(t, err)
	require.Empty(t, keys)
}

func TestDeleteVaultRemovesVaultSessionsAndManagedKeysWhileLocked(t *testing.T) {
	server := NewCLI()
	targetPublic, targetPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	targetKey, err := ssh.NewPublicKey(targetPublic)
	require.NoError(t, err)
	retainedPublic, retainedPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	retainedKey, err := ssh.NewPublicKey(retainedPublic)
	require.NoError(t, err)
	otherPublic, otherPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	otherKey, err := ssh.NewPublicKey(otherPublic)
	require.NoError(t, err)
	externalPublic, externalPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	externalKey, err := ssh.NewPublicKey(externalPublic)
	require.NoError(t, err)

	guiSessionID, err := server.createSessionOwned(Session{Vault: "target"}, "gui-connection")
	require.NoError(t, err)
	cliSessionID, err := server.createSession(&Session{Vault: "target"})
	require.NoError(t, err)
	retainedSessionID, err := server.createSession(&Session{Vault: "target"})
	require.NoError(t, err)
	otherSessionID, err := server.createSession(&Session{Vault: "other"})
	require.NoError(t, err)
	require.NoError(t, server.addManagedKey(targetPrivate, "target", "target", string(guiSessionID)))
	require.NoError(t, server.addManagedKey(targetPrivate, "target", "target", string(cliSessionID)))
	require.NoError(t, server.addManagedKey(retainedPrivate, "retained", "target", string(retainedSessionID)))
	server.mu.Lock()
	server.revokeSessionLocked(string(retainedSessionID))
	server.mu.Unlock()
	require.NoError(t, server.addManagedKey(otherPrivate, "other", "other", string(otherSessionID)))
	require.NoError(t, server.Add(sshagent.AddedKey{PrivateKey: externalPrivate, Comment: "external"}))

	require.Error(t, server.DeleteVault(""))
	passphrase := []byte("agent passphrase")
	require.NoError(t, server.Lock(passphrase))
	request := append([]byte{SessionActionDeleteVault}, []byte("target")...)
	_, err = server.Extension(SessionExtension, request)
	require.NoError(t, err)
	_, err = server.Extension(SessionExtension, request)
	require.NoError(t, err, "deleting the same vault twice is safe")
	server.mu.Lock()
	locked := server.locked
	_, guiSessionExists := server.sessions[string(guiSessionID)]
	_, cliSessionExists := server.sessions[string(cliSessionID)]
	_, retainedSessionExists := server.sessions[string(retainedSessionID)]
	_, otherSessionExists := server.sessions[string(otherSessionID)]
	_, targetKeyExists := server.managedKeys[string(targetKey.Marshal())]
	_, retainedKeyExists := server.managedKeys[string(retainedKey.Marshal())]
	server.mu.Unlock()
	require.True(t, locked, "deleting a vault must preserve the agent lock state")
	require.False(t, guiSessionExists, "deleting a vault revokes GUI sessions")
	require.False(t, cliSessionExists, "deleting a vault revokes CLI sessions")
	require.False(t, retainedSessionExists, "deleting a vault revokes every session")
	require.True(t, otherSessionExists, "deleting a vault preserves other vault sessions")
	require.False(t, targetKeyExists)
	require.False(t, retainedKeyExists, "deleting a vault removes retained public identities")
	require.NoError(t, server.Unlock(passphrase))

	keys, err := server.List()
	require.NoError(t, err)
	loaded := make(map[string]bool)
	for _, key := range keys {
		loaded[string(key.Blob)] = true
	}
	require.False(t, loaded[string(targetKey.Marshal())])
	require.False(t, loaded[string(retainedKey.Marshal())])
	require.True(t, loaded[string(otherKey.Marshal())], "other vault keys remain loaded")
	require.True(t, loaded[string(externalKey.Marshal())], "unmanaged SSH keys remain loaded")
	_, err = server.Sign(targetKey, []byte("deleted vault key"))
	require.Error(t, err)
	_, err = server.Sign(otherKey, []byte("other vault key"))
	require.NoError(t, err)
	_, err = server.Sign(externalKey, []byte("unmanaged key"))
	require.NoError(t, err)
}

func TestManagedKeysAreIsolatedByVaultAndSupportRemoval(t *testing.T) {
	server := NewCLI()
	firstPublic, firstPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	firstKey, err := ssh.NewPublicKey(firstPublic)
	require.NoError(t, err)
	secondPublic, secondPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	secondKey, err := ssh.NewPublicKey(secondPublic)
	require.NoError(t, err)

	firstID, err := server.createSession(&Session{Vault: "first", Lifetime: time.Hour})
	require.NoError(t, err)
	secondID, err := server.createSession(&Session{Vault: "second"})
	require.NoError(t, err)
	require.NoError(t, server.addManagedKey(firstPrivate, "first", "first", string(firstID)))
	require.NoError(t, server.addManagedKey(secondPrivate, "second", "second", string(secondID)))

	keys, err := server.List()
	require.NoError(t, err)
	require.Len(t, keys, 2)
	_, err = server.Sign(firstKey, []byte("first vault"))
	require.NoError(t, err)
	_, err = server.Sign(secondKey, []byte("second vault"))
	require.NoError(t, err)

	_, err = server.Extension(SessionExtension, append([]byte{SessionActionLock}, []byte("first")...))
	require.NoError(t, err)
	keys, err = server.List()
	require.NoError(t, err)
	require.Len(t, keys, 2)
	_, err = server.Sign(firstKey, []byte("locked first vault"))
	require.Error(t, err)
	_, err = server.Sign(secondKey, []byte("still unlocked"))
	require.NoError(t, err)

	require.NoError(t, server.Remove(secondKey))
	keys, err = server.List()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	_, err = server.Sign(secondKey, []byte("removed"))
	require.Error(t, err)
	require.NoError(t, server.RemoveAll())
	keys, err = server.List()
	require.NoError(t, err)
	require.Empty(t, keys)
}

func TestConcurrentSigningVaultLockAndSessionExpiration(t *testing.T) {
	server := NewCLI()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	key, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	sessionID, err := server.createSession(&Session{Vault: "vault", Lifetime: 30 * time.Millisecond})
	require.NoError(t, err)
	require.NoError(t, server.addManagedKey(private, "managed", "vault", string(sessionID)))

	var workers sync.WaitGroup
	for range 4 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for range 50 {
				_, _ = server.Sign(key, []byte("concurrent"))
			}
		}()
	}
	workers.Add(1)
	go func() {
		defer workers.Done()
		time.Sleep(time.Millisecond)
		_, _ = server.Extension(SessionExtension, append([]byte{SessionActionLock}, []byte("vault")...))
	}()
	workers.Wait()
	time.Sleep(35 * time.Millisecond)
	_, err = server.Sign(key, []byte("after expiration and lock"))
	require.Error(t, err)
}

func TestManagedAddAfterRemoveAllUsesExistingAuthorization(t *testing.T) {
	server := NewCLI()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	key, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	sessionID, err := server.createSession(&Session{Vault: "vault"})
	require.NoError(t, err)
	require.NoError(t, server.RemoveAll())

	err = server.addManagedKey(private, "managed", "vault", string(sessionID))
	require.NoError(t, err, "RemoveAll must not revoke a valid vault authorization")
	server.mu.Lock()
	_, sessionExists := server.sessions[string(sessionID)]
	server.mu.Unlock()
	require.True(t, sessionExists, "RemoveAll must preserve vault authorization")

	_, err = server.Sign(key, []byte("subsequent add"))
	require.NoError(t, err, "a new add after RemoveAll remains authorized")
}

func TestConcurrentManagedRegistrationAndRemoval(t *testing.T) {
	server := NewCLI()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	key, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	sessionID, err := server.createSession(&Session{Vault: "vault"})
	require.NoError(t, err)

	var workers sync.WaitGroup
	for range 4 {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for range 20 {
				_ = server.addManagedKey(private, "managed", "vault", string(sessionID))
				_ = server.removeManagedKey(key, "vault")
			}
		}()
	}
	workers.Wait()
	require.NoError(t, server.RemoveAll())
	keys, err := server.List()
	require.NoError(t, err)
	require.Empty(t, keys)
	server.mu.Lock()
	_, sessionExists := server.sessions[string(sessionID)]
	server.mu.Unlock()
	require.True(t, sessionExists, "key removal must not revoke the vault session")
}

func TestCLILockRevokesOnlyCLIAuthorizationsForVault(t *testing.T) {
	server := NewCLI()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	key, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	otherPublic, otherPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	otherKey, err := ssh.NewPublicKey(otherPublic)
	require.NoError(t, err)
	externalPublic, externalPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	externalKey, err := ssh.NewPublicKey(externalPublic)
	require.NoError(t, err)

	guiSessionID, err := server.createSessionOwned(Session{Vault: "vault"}, "gui-connection")
	require.NoError(t, err)
	firstCLISessionID, err := server.createSession(&Session{Vault: "vault", Lifetime: time.Minute})
	require.NoError(t, err)
	secondCLISessionID, err := server.createSession(&Session{Vault: "vault"})
	require.NoError(t, err)
	otherVaultSessionID, err := server.createSession(&Session{Vault: "other-vault"})
	require.NoError(t, err)
	require.NoError(t, server.addManagedKey(private, "managed", "vault", string(guiSessionID)))
	require.NoError(t, server.addManagedKey(private, "managed", "vault", string(firstCLISessionID)))
	require.NoError(t, server.addManagedKey(private, "managed", "vault", string(secondCLISessionID)))
	require.NoError(t, server.addManagedKey(otherPrivate, "other", "other-vault", string(otherVaultSessionID)))
	require.NoError(t, server.Add(sshagent.AddedKey{PrivateKey: externalPrivate, Comment: "external"}))
	server.mu.Lock()
	guiSessionBefore := server.sessions[string(guiSessionID)]
	firstCLISessionBefore := server.sessions[string(firstCLISessionID)]
	server.mu.Unlock()
	require.NoError(t, server.updateManagedKeyComment(key, "updated while GUI and CLI are authorized", "vault"))
	server.mu.Lock()
	guiSessionAfter := server.sessions[string(guiSessionID)]
	firstCLISessionAfter := server.sessions[string(firstCLISessionID)]
	server.mu.Unlock()
	require.Equal(t, guiSessionBefore.owner, guiSessionAfter.owner)
	require.Equal(t, firstCLISessionBefore.owner, firstCLISessionAfter.owner)
	require.Equal(t, *firstCLISessionBefore.expire, *firstCLISessionAfter.expire)
	listed, err := server.List()
	require.NoError(t, err)
	require.Equal(t, "updated while GUI and CLI are authorized", listed[0].Comment)
	_, err = server.Sign(key, []byte("comment update preserves signing"))
	require.NoError(t, err)

	_, err = server.Extension(SessionExtension, append([]byte{SessionActionLock}, []byte("vault")...))
	require.NoError(t, err)
	_, err = server.Sign(key, []byte("GUI authorization remains active"))
	require.NoError(t, err)
	_, err = server.Sign(otherKey, []byte("other vault remains active"))
	require.NoError(t, err)
	_, err = server.Sign(externalKey, []byte("external key remains active"))
	require.NoError(t, err)
	server.mu.Lock()
	_, guiSessionExists := server.sessions[string(guiSessionID)]
	_, firstCLISessionExists := server.sessions[string(firstCLISessionID)]
	_, secondCLISessionExists := server.sessions[string(secondCLISessionID)]
	_, otherVaultSessionExists := server.sessions[string(otherVaultSessionID)]
	server.mu.Unlock()
	require.True(t, guiSessionExists, "CLI lock must preserve connection-owned GUI sessions")
	require.False(t, firstCLISessionExists, "CLI lock must revoke every CLI session for the vault")
	require.False(t, secondCLISessionExists, "CLI lock must revoke every CLI session for the vault")
	require.True(t, otherVaultSessionExists, "CLI lock must preserve sessions for other vaults")

	request, err := json.Marshal(Session{ID: string(guiSessionID), Vault: "vault"})
	require.NoError(t, err)
	_, err = server.Extension(SessionExtension, append([]byte{SessionActionRevoke}, request...))
	require.NoError(t, err)
	_, err = server.Sign(key, []byte("last GUI authorization revoked"))
	require.Error(t, err)
	_, err = server.Sign(otherKey, []byte("other vault remains active"))
	require.NoError(t, err)
	_, err = server.Sign(externalKey, []byte("external key remains active"))
	require.NoError(t, err)
	privateKeys, err := server.keyring.List()
	require.NoError(t, err)
	loaded := make(map[string]bool, len(privateKeys))
	for _, loadedKey := range privateKeys {
		loaded[string(loadedKey.Blob)] = true
	}
	require.False(t, loaded[string(key.Marshal())], "revoking the last session must remove the private key")
	require.True(t, loaded[string(otherKey.Marshal())], "other vault keys must remain loaded")
	require.True(t, loaded[string(externalKey.Marshal())], "external SSH keys must remain loaded")
}

func TestSessionExpirationRemovesPrivateKeyWithoutAgentRequest(t *testing.T) {
	server := NewCLI()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	key, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	sessionID, err := server.createSession(&Session{Vault: "vault", Lifetime: time.Second})
	require.NoError(t, err)
	require.NoError(t, server.addManagedKey(private, "managed", "vault", string(sessionID)))
	_, err = server.Sign(key, []byte("before expiration"))
	require.NoError(t, err)
	require.NoError(t, server.updateManagedKeyComment(key, "updated before expiration", "vault"))
	server.mu.Lock()
	sessionBefore := server.sessions[string(sessionID)]
	server.mu.Unlock()
	require.NoError(t, server.updateManagedKeyComment(key, "retained after expiration", "vault"))
	server.mu.Lock()
	sessionAfter := server.sessions[string(sessionID)]
	server.mu.Unlock()
	require.Equal(t, sessionBefore.owner, sessionAfter.owner)
	require.Equal(t, *sessionBefore.expire, *sessionAfter.expire)

	time.Sleep(time.Second + 100*time.Millisecond)
	keys, err := server.keyring.List()
	require.NoError(t, err)
	require.Empty(t, keys, "expiration timer must remove the private key without another agent request")

	keys, err = server.List()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.Equal(t, key.Marshal(), keys[0].Blob)
	require.Equal(t, "retained after expiration", keys[0].Comment)
	_, err = server.Sign(key, []byte("after expiration"))
	require.Error(t, err, "an expired session must no longer authorize signing")
	err = server.addManagedKey(private, "delayed", "vault", string(sessionID))
	require.Error(t, err, "an expired session must not authorize a delayed add")
}

func TestManagedCommentUpdateWhileStandardAgentIsLocked(t *testing.T) {
	server := NewCLI()
	defer server.Close()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	key, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	server.sessions["session"] = session{id: "session", vaultName: "vault"}
	require.NoError(t, server.addManagedKey(private, "before", "vault", "session"))
	passphrase := []byte("agent lock passphrase")
	require.NoError(t, server.Lock(passphrase))
	require.NoError(t, server.updateManagedKeyComment(key, "updated while standard agent is locked", "vault"))
	keys, err := server.List()
	require.NoError(t, err)
	require.Empty(t, keys, "List remains unavailable while locked")
	require.NoError(t, server.Unlock(passphrase))
	keys, err = server.List()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.Equal(t, "updated while standard agent is locked", keys[0].Comment)
	_, err = server.Sign(key, []byte("authorized after unlock"))
	require.NoError(t, err)
}
