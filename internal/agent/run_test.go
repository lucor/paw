// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/sshkey"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test/agenttest"
	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"
)

func TestRunClosesSSHListenerWhenPawListenerCannotBind(t *testing.T) {
	sshPath, pawPath := testSocketPaths(t)
	pawListener, err := listen(pawPath)
	require.NoError(t, err)
	defer pawListener.Close()

	_, _, err = listenBoth(sshPath, pawPath)
	require.Error(t, err)

	sshListener, err := listen(sshPath)
	require.NoError(t, err)
	require.NoError(t, sshListener.Close())
}

// TestSeparateAgentSocketsShareState verifies both sockets use the same agent state.
func TestSeparateAgentSocketsShareState(t *testing.T) {
	store := agenttest.NewStorage(t)
	serverAgent := NewCLI()
	server, err := Start(serverAgent, store)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = server.sshListener.Close()
		_ = server.pawListener.Close()
		_ = serverAgent.Close()
	})
	_, _, startupLock, err := store.PrepareAgentSockets()
	if runtime.GOOS == "windows" {
		require.NoError(t, err, "named pipe availability is checked while binding listeners")
		require.NoError(t, startupLock.Close())
		secondAgent := NewCLI()
		_, err = Start(secondAgent, store)
		require.Error(t, err)
		require.NoError(t, secondAgent.Close())
	} else {
		require.ErrorIs(t, err, storage.ErrSocketInUse, "startup must release the storage lock after binding both listeners")
		require.Nil(t, startupLock)
	}
	serveResult := make(chan error, 1)
	serveDone := make(chan struct{})
	go func() {
		serveResult <- server.Serve()
		close(serveDone)
	}()
	t.Cleanup(func() {
		_ = serverAgent.Shutdown()
		_ = server.sshListener.Close()
		_ = server.pawListener.Close()
		select {
		case <-serveDone:
		case <-time.After(5 * time.Second):
			t.Error("server did not stop during test cleanup")
		}
	})

	controlClient, err := NewClient(store.SocketPawPath())
	require.NoError(t, err)
	defer controlClient.Close()
	sshConn, err := dialWithTimeout(store.SocketAgentPath(), time.Second)
	require.NoError(t, err)
	sshClient := sshagent.NewClient(sshConn)
	defer sshConn.Close()

	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	publicKey, err := ssh.NewPublicKey(public)
	require.NoError(t, err)
	vaultID := "shared-vault"
	sessionID, err := controlClient.Unlock(vaultID, nil, 0)
	require.NoError(t, err)
	require.NoError(t, controlClient.AddSSHKey(private, "managed", vaultID, sessionID))
	keys, err := sshClient.List()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.Equal(t, publicKey.Marshal(), keys[0].Blob)
	data := []byte("shared agent state")
	signature, err := sshClient.Sign(publicKey, data)
	require.NoError(t, err)
	require.NoError(t, publicKey.Verify(data, signature))
	for _, extension := range []string{SessionExtension, ManagedKeyExtension, TypeExtension} {
		_, err := sshClient.Extension(extension, nil)
		require.ErrorIs(t, err, sshagent.ErrExtensionUnsupported, extension)
	}
	_ = server.sshListener.Close()
	_ = server.pawListener.Close()
	require.Error(t, <-serveResult)
}

// TestBrowserAuthorizationUsesOnlyPawControlSocket checks consent, search, and get
// on the Paw control socket.
func TestBrowserAuthorizationUsesOnlyPawControlSocket(t *testing.T) {
	store := agenttest.NewStorage(t)
	var consents atomic.Int32
	names := make(chan string, 2)
	var guiGeneration atomic.Uint64
	guiGeneration.Store(1)
	serverAgent := NewGUI(GUICallbacks{
		AuthorizeBrowser: func(_ context.Context, previous uint64, name string) (uint64, string) {
			names <- name
			if previous == 0 {
				consents.Add(1)
			}
			return 1, ""
		},
		SearchBrowser: func(_ context.Context, generation uint64, params browser.SearchParams) (browser.SearchResult, string) {
			if generation != guiGeneration.Load() {
				return browser.SearchResult{}, browser.CodeAuthorizationRequired
			}
			return browser.SearchResult{
				Vaults: []browser.Vault{
					{
						ID:    "v",
						Name:  "Personal",
						Icon:  "paw",
						Color: "none",
					},
					{
						ID:     "locked",
						Name:   "Private",
						Icon:   "paw",
						Color:  "none",
						Locked: true,
					},
				},
				Logins: []browser.Login{{
					VaultID: "v",
					Title:   params.Query,
					URLs:    []string{},
				}},
				Theme: model.DefaultTheme,
			}, ""
		},
		GetLogin: func(_ context.Context, generation uint64, _ browser.LoginGetParams) (browser.LoginGetResult, string) {
			if generation != guiGeneration.Load() {
				return browser.LoginGetResult{}, browser.CodeAuthorizationRequired
			}
			return browser.LoginGetResult{Username: "alice", Password: "current"}, ""
		},
	})
	server, err := Start(serverAgent, store)
	require.NoError(t, err)
	serveResult := make(chan error, 1)
	serveDone := make(chan struct{})
	go func() {
		serveResult <- server.Serve()
		close(serveDone)
	}()
	t.Cleanup(func() {
		_ = serverAgent.Shutdown()
		_ = server.sshListener.Close()
		_ = server.pawListener.Close()
		select {
		case <-serveDone:
		case <-time.After(5 * time.Second):
			t.Error("server did not stop during test cleanup")
		}
	})
	browserClient, err := NewBrowserClient(store.SocketPawPath())
	require.NoError(t, err)
	defer browserClient.Close()
	invalid, err := browserClient.BrowserRequest([]byte(`{"action":"session.authorize","params":{"browser_name":"Unknown Browser"}}`))
	require.NoError(t, err)
	invalidResponse, err := browser.DecodeResponse(invalid)
	require.NoError(t, err)
	require.Equal(t, browser.CodeInvalidRequest, invalidResponse.Error.Code)
	require.Empty(t, names)
	require.Zero(t, consents.Load())
	for _, name := range []string{"Firefox", "Microsoft Edge", "Brave", "Ladybird"} {
		request := []byte(`{"action":"session.authorize","params":{"browser_name":"` + name + `"}}`)
		payload, err := browserClient.BrowserRequest(request)
		require.NoError(t, err)
		response, err := browser.DecodeResponse(payload)
		require.NoError(t, err)
		require.Nil(t, response.Error)
		require.True(t, response.Result.Authorized)
		require.Equal(t, name, <-names)
	}
	require.EqualValues(t, 1, consents.Load())

	controlConn, err := dialWithTimeout(store.SocketPawPath(), time.Second)
	require.NoError(t, err)
	defer controlConn.Close()
	control := sshagent.NewClient(controlConn)
	search := []byte(`{"action":"login.search","params":{"query":"Example"}}`)
	payload, err := control.Extension(browser.Extension, search)
	require.NoError(t, err)
	response, err := browser.DecodeResponse(payload)
	require.NoError(t, err)
	require.Equal(t, browser.CodeAuthorizationRequired, response.Error.Code)
	require.Nil(t, response.Result)
	require.NotContains(t, string(payload), "Private")
	require.EqualValues(t, 1, consents.Load())
	_, err = control.Extension(browser.Extension, mustBrowserRequest(t))
	require.NoError(t, err)
	require.Equal(t, browser.DefaultBrowserName, <-names)
	payload, err = control.Extension(browser.Extension, search)
	require.NoError(t, err)
	response, err = browser.DecodeResponse(payload)
	require.NoError(t, err)
	require.Equal(t, "Example", response.Result.Search.Logins[0].Title)
	require.Len(t, response.Result.Search.Vaults, 2)
	require.Equal(t, "Private", response.Result.Search.Vaults[1].Name)
	require.True(t, response.Result.Search.Vaults[1].Locked)
	get := []byte(`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"fill","url":"https://example.com/login","fields":["username","password"]}}`)
	payload, err = control.Extension(browser.Extension, get)
	require.NoError(t, err)
	response, err = browser.DecodeResponse(payload)
	require.NoError(t, err)
	require.Nil(t, response.Error, "%+v", response.Error)
	require.NotNil(t, response.Result)
	require.NotNil(t, response.Result.Get)
	require.Equal(t, "alice", response.Result.Get.Username)
	require.Equal(t, "current", response.Result.Get.Password)
	guiGeneration.Store(2)
	payload, err = control.Extension(browser.Extension, search)
	require.NoError(t, err)
	response, err = browser.DecodeResponse(payload)
	require.NoError(t, err)
	require.Equal(t, browser.CodeAuthorizationRequired, response.Error.Code)
	require.EqualValues(t, 2, consents.Load())
	require.NoError(t, serverAgent.Close())
	payload, err = control.Extension(browser.Extension, search)
	require.NoError(t, err)
	response, err = browser.DecodeResponse(payload)
	require.NoError(t, err)
	require.Equal(t, browser.CodeAuthorizationRequired, response.Error.Code)

	sshConn, err := dialWithTimeout(store.SocketAgentPath(), time.Second)
	require.NoError(t, err)
	defer sshConn.Close()
	_, err = sshagent.NewClient(sshConn).Extension(browser.Extension, mustBrowserRequest(t))
	require.ErrorIs(t, err, sshagent.ErrExtensionUnsupported)
}

// TestServerShutdownCancelsPendingBrowserAuthorization checks that shutdown
// cancels pending consent.
func TestServerShutdownCancelsPendingBrowserAuthorization(t *testing.T) {
	store := agenttest.NewStorage(t)
	callbackStarted := make(chan struct{}, 1)
	var callbackCalls atomic.Int32
	serverAgent := NewGUI(GUICallbacks{AuthorizeBrowser: func(ctx context.Context, _ uint64, _ string) (uint64, string) {
		callbackCalls.Add(1)
		callbackStarted <- struct{}{}
		<-ctx.Done()
		return 0, browser.CodeAuthorizationCancelled
	}})
	server, err := Start(serverAgent, store)
	require.NoError(t, err)
	serveResult := make(chan error, 1)
	serveDone := make(chan struct{})
	go func() {
		serveResult <- server.Serve()
		close(serveDone)
	}()
	t.Cleanup(func() {
		_ = serverAgent.Shutdown()
		_ = server.sshListener.Close()
		_ = server.pawListener.Close()
		select {
		case <-serveDone:
		case <-time.After(5 * time.Second):
			t.Error("server did not stop during test cleanup")
		}
	})

	client, err := NewBrowserClient(store.SocketPawPath())
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	request := mustBrowserRequest(t)
	requestResult := make(chan error, 1)
	go func() {
		_, err := client.BrowserRequest(request)
		requestResult <- err
	}()
	select {
	case <-callbackStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("browser consent callback did not start")
	}
	require.NoError(t, client.Close())
	select {
	case err := <-requestResult:
		require.Error(t, err, "closing BrowserClient should unblock its pending request")
	case <-time.After(time.Second):
		t.Fatal("closing BrowserClient did not unblock authorization")
	}
	_, err = client.BrowserRequest(request)
	require.Error(t, err, "a closed browser client must not reconnect")
	require.EqualValues(t, 1, callbackCalls.Load())

	require.NoError(t, server.sshListener.Close())
	require.Eventually(t, func() bool {
		serverAgent.mu.Lock()
		defer serverAgent.mu.Unlock()
		return serverAgent.browserShutdown
	}, time.Second, time.Millisecond*10)

	response, err := (&connectionAgent{Agent: serverAgent, owner: "new-connection"}).Extension(browser.Extension, mustBrowserRequest(t))
	require.NoError(t, err)
	decoded, err := browser.DecodeResponse(response)
	require.NoError(t, err)
	require.Equal(t, browser.CodeIntegrationUnavailable, decoded.Error.Code)

	select {
	case <-serveDone:
	case <-time.After(5 * time.Second):
		t.Fatal("server waited for the browser confirmation timeout")
	}
	<-serveResult
}

// TestCompositeSSHKeyManagedAgentLifecycle verifies SSH signing through both sockets.
func TestCompositeSSHKeyManagedAgentLifecycle(t *testing.T) {
	store := agenttest.NewStorage(t)
	generated, err := sshkey.GenerateKey()
	require.NoError(t, err)
	private, public := generated.PrivateKey(), generated.PublicKey()
	const vaultID = "composite-key-vault"
	const comment = "managed composite key"
	unlocked := make(chan string, 1)
	var serverAgent *Agent
	serverAgent = NewGUI(GUICallbacks{UnlockVault: func(requestedVaultID string, _ Requester) error {
		sessionID, err := serverAgent.createSession(&Session{Vault: requestedVaultID})
		if err != nil {
			return err
		}
		if err := serverAgent.addManagedKey(private, comment, requestedVaultID, string(sessionID)); err != nil {
			return err
		}
		unlocked <- requestedVaultID
		return nil
	}})
	t.Cleanup(func() { require.NoError(t, serverAgent.Close()) })
	server, err := Start(serverAgent, store)
	require.NoError(t, err)
	serveResult := make(chan error, 1)
	go func() { serveResult <- server.Serve() }()
	t.Cleanup(func() {
		_ = server.sshListener.Close()
		require.Error(t, <-serveResult)
	})

	control, err := NewClient(store.SocketPawPath())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, control.Close()) })
	sshConn, err := dialWithTimeout(store.SocketAgentPath(), time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, sshConn.Close()) })
	require.NoError(t, sshConn.SetDeadline(time.Now().Add(5*time.Second)))
	sshClient := sshagent.NewClient(sshConn)

	sessionID, err := control.Unlock(vaultID, nil, 0)
	require.NoError(t, err)
	require.NoError(t, control.AddSSHKey(private, comment, vaultID, sessionID))
	keys, err := sshClient.List()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, keys[0].Type())
	require.Equal(t, public.Marshal(), keys[0].Blob)
	require.Equal(t, comment, keys[0].Comment)
	message := []byte("managed composite SSH signing")
	signature, err := sshClient.Sign(keys[0], message)
	require.NoError(t, err)
	require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, signature.Format)
	require.NoError(t, public.Verify(message, signature))
	require.Empty(t, unlocked)

	require.NoError(t, control.Revoke(vaultID, sessionID))
	keys, err = sshClient.List()
	require.NoError(t, err)
	require.Len(t, keys, 1)
	require.Equal(t, public.Marshal(), keys[0].Blob)
	message = []byte("composite SSH signing after on-demand unlock")
	signature, err = sshClient.Sign(keys[0], message)
	require.NoError(t, err)
	require.NoError(t, public.Verify(message, signature))
	require.Len(t, unlocked, 1)
	require.Equal(t, vaultID, <-unlocked)

	require.NoError(t, control.RemoveSSHKey(public, vaultID))
	keys, err = sshClient.List()
	require.NoError(t, err)
	require.Empty(t, keys)
	_, err = sshClient.Sign(public, message)
	require.Error(t, err)
	require.Empty(t, unlocked)
}

// TestServerShutdownClosesEstablishedClientsAfterInFlightUnlock checks that
// shutdown waits for unlock to finish before closing clients.
func TestServerShutdownClosesEstablishedClientsAfterInFlightUnlock(t *testing.T) {
	store := agenttest.NewStorage(t)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	publicKey, err := ssh.NewPublicKey(public)
	require.NoError(t, err)

	unlockStarted := make(chan struct{})
	continueUnlock := make(chan struct{})
	var serverAgent *Agent
	serverAgent = NewGUI(GUICallbacks{UnlockVault: func(vaultID string, _ Requester) error {
		close(unlockStarted)
		<-continueUnlock
		sessionID, err := serverAgent.createSession(&Session{Vault: vaultID})
		if err != nil {
			return err
		}
		return serverAgent.addManagedKey(private, "managed", vaultID, string(sessionID))
	}})
	server, err := Start(serverAgent, store)
	require.NoError(t, err)
	serveResult := make(chan error, 1)
	serveDone := make(chan struct{})
	go func() {
		serveResult <- server.Serve()
		close(serveDone)
	}()
	t.Cleanup(func() {
		select {
		case <-continueUnlock:
		default:
			close(continueUnlock)
		}
		_ = server.sshListener.Close()
		_ = server.pawListener.Close()
		select {
		case <-serveDone:
		case <-time.After(2 * time.Second):
			t.Error("server did not stop during cleanup")
		}
	})

	controlClient, err := NewClient(store.SocketPawPath())
	require.NoError(t, err)
	t.Cleanup(func() { _ = controlClient.Close() })
	sshConn, err := dialWithTimeout(store.SocketAgentPath(), time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = sshConn.Close() })
	sshClient := sshagent.NewClient(sshConn)

	vaultID := "shutdown-vault"
	_, err = controlClient.Type()
	require.NoError(t, err)
	sessionID, err := serverAgent.createSession(&Session{Vault: vaultID})
	require.NoError(t, err)
	require.NoError(t, serverAgent.addManagedKey(private, "managed", vaultID, string(sessionID)))
	serverAgent.mu.Lock()
	serverAgent.revokeSessionLocked(string(sessionID))
	serverAgent.mu.Unlock()

	signResult := make(chan error, 1)
	go func() {
		_, err := sshClient.Sign(publicKey, []byte("shutdown while unlocking"))
		signResult <- err
	}()
	select {
	case <-unlockStarted:
	case <-time.After(time.Second):
		t.Fatal("on-demand unlock did not start")
	}

	require.NoError(t, server.sshListener.Close())
	select {
	case err := <-signResult:
		require.Error(t, err, "shutdown must close the established SSH connection")
	case <-time.After(2 * time.Second):
		t.Fatal("SSH client remained blocked after its connection was closed")
	}
	select {
	case err := <-serveResult:
		t.Fatalf("server returned before the in-flight unlock finished: %v", err)
	case <-time.After(25 * time.Millisecond):
	}

	close(continueUnlock)
	select {
	case err := <-serveResult:
		require.Error(t, err)
	case <-time.After(2 * time.Second):
		t.Fatal("server did not finish after the on-demand unlock completed")
	}
	_, err = sshClient.List()
	require.Error(t, err)
	_, err = controlClient.Type()
	require.Error(t, err)
	serverAgent.mu.Lock()
	sessionCount := len(serverAgent.sessions)
	serverAgent.mu.Unlock()
	require.Zero(t, sessionCount, "final Agent.Close must revoke sessions created by an in-flight handler")
}

// TestAgentStorageIsolation checks that independent roots can bind both endpoints at once.
func TestAgentStorageIsolation(t *testing.T) {
	first := agenttest.NewStorage(t)
	second := agenttest.NewStorage(t)
	require.NotEqual(t, first.SocketAgentPath(), second.SocketAgentPath())
	require.NotEqual(t, first.SocketPawPath(), second.SocketPawPath())
	for _, store := range []*storage.FileStorage{first, second} {
		a := NewCLI()
		defer a.Close()
		server, err := Start(a, store)
		require.NoError(t, err)
		defer server.sshListener.Close()
		defer server.pawListener.Close()
	}
}

// TestConcurrentAgentStartupBindsOnlyOneSocketPair checks contention within one root.
func TestConcurrentAgentStartupBindsOnlyOneSocketPair(t *testing.T) {
	firstStore, secondStore := agenttest.NewStoragePair(t)
	require.Equal(t, firstStore.SocketAgentPath(), secondStore.SocketAgentPath())
	require.Equal(t, firstStore.SocketPawPath(), secondStore.SocketPawPath())
	start := make(chan struct{})
	results := make(chan struct {
		server *Server
		agent  *Agent
		err    error
	}, 2)
	for _, store := range []*storage.FileStorage{firstStore, secondStore} {
		go func(store *storage.FileStorage) {
			<-start
			a := NewCLI()
			server, err := Start(a, store)
			results <- struct {
				server *Server
				agent  *Agent
				err    error
			}{server: server, agent: a, err: err}
		}(store)
	}
	close(start)
	first := <-results
	second := <-results
	successes := 0
	for _, result := range []struct {
		server *Server
		agent  *Agent
		err    error
	}{first, second} {
		if result.err == nil {
			successes++
			_, _, startupLock, err := firstStore.PrepareAgentSockets()
			if runtime.GOOS == "windows" {
				require.NoError(t, err)
				require.NoError(t, startupLock.Close())
			} else {
				require.ErrorIs(t, err, storage.ErrSocketInUse)
				require.Nil(t, startupLock)
			}
			_ = result.server.sshListener.Close()
			_ = result.server.pawListener.Close()
		} else {
			require.Error(t, result.err)
		}
		require.NoError(t, result.agent.Close())
	}
	require.Equal(t, 1, successes)
}

// testSocketPaths reserves a temporary root for low-level listener tests.
func testSocketPaths(t *testing.T) (string, string) {
	t.Helper()
	store := agenttest.NewStorage(t)
	return store.SocketAgentPath(), store.SocketPawPath()
}
