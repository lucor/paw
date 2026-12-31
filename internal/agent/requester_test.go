// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build (linux && !android) || (darwin && !ios) || windows || freebsd

package agent

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/test/agenttest"
	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"
)

func TestIdentifyRequesterFromLocalConnection(t *testing.T) {
	const childEndpoint = "PAW_TEST_REQUESTER_ENDPOINT"
	if path := os.Getenv(childEndpoint); path != "" {
		conn, err := dialWithTimeout(path, 5*time.Second)
		require.NoError(t, err)
		defer conn.Close()
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(5*time.Second)))
		var done [1]byte
		_, err = conn.Read(done[:])
		require.NoError(t, err)
		return
	}

	path, _ := testSocketPaths(t)
	listener, err := listen(path)
	require.NoError(t, err)
	defer listener.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	executable, err := os.Executable()
	require.NoError(t, err)
	child := exec.CommandContext(ctx, executable, "-test.run=^TestIdentifyRequesterFromLocalConnection$")
	child.Env = append(os.Environ(), childEndpoint+"="+path)
	child.Stdout = os.Stdout
	child.Stderr = os.Stderr
	require.NoError(t, child.Start())
	childResult := make(chan error, 1)
	go func() { childResult <- child.Wait() }()

	type result struct {
		conn net.Conn
		err  error
	}
	accepted := make(chan result)
	go func() {
		conn, err := listener.Accept()
		select {
		case accepted <- result{
			conn: conn,
			err:  err,
		}:
		case <-ctx.Done():
			if conn != nil {
				_ = conn.Close()
			}
		}
	}()

	var peer result
	select {
	case peer = <-accepted:
		require.NoError(t, peer.err)
	case err := <-childResult:
		t.Fatalf("client exited before its connection was accepted: %v", err)
	case <-ctx.Done():
		t.Fatal("local SSH connection was not accepted")
	}
	defer peer.conn.Close()
	requester := identifyRequester(peer.conn)
	require.Equal(t, child.Process.Pid, requester.PID)
	require.NotEmpty(t, requester.Path)

	want, err := os.Stat(executable)
	require.NoError(t, err)
	got, err := os.Stat(requester.Path)
	require.NoError(t, err)
	require.True(t, os.SameFile(want, got), "expected %q, got %q", executable, requester.Path)
	require.NoError(t, peer.conn.SetWriteDeadline(time.Now().Add(time.Second)))
	_, err = peer.conn.Write([]byte{0})
	require.NoError(t, err)
	require.NoError(t, <-childResult)
	require.Empty(t, identifyRequester(peer.conn).Path)
}

// TestSSHRequesterIsScopedToConcurrentConnections checks requester identity per connection.
func TestSSHRequesterIsScopedToConcurrentConnections(t *testing.T) {
	type request struct {
		vaultID   string
		requester Requester
	}
	requests := make(chan request, 2)
	release := make(chan struct{})
	server := NewGUI(GUICallbacks{UnlockVault: func(vaultID string, requester Requester) error {
		requests <- request{
			vaultID:   vaultID,
			requester: requester,
		}
		<-release
		return errors.New("vault unlock cancelled")
	}})
	defer server.Close()
	releaseHandlers := sync.OnceFunc(func() { close(release) })
	defer releaseHandlers()

	newKey := func(vaultID string) ssh.PublicKey {
		public, private, err := ed25519.GenerateKey(rand.Reader)
		require.NoError(t, err)
		key, err := ssh.NewPublicKey(public)
		require.NoError(t, err)
		prepareInactiveManagedKey(t, server, key, private, vaultID)
		return key
	}
	knownKey := newKey("known")
	unknownKey := newKey("unknown")

	store := agenttest.NewStorage(t)
	listener, err := Start(server, store)
	require.NoError(t, err)
	serveResult := make(chan error, 1)
	go func() { serveResult <- listener.Serve() }()
	t.Cleanup(func() {
		_ = listener.sshListener.Close()
		require.Error(t, <-serveResult)
	})
	knownClient, err := dialWithTimeout(store.SocketAgentPath(), 5*time.Second)
	require.NoError(t, err)
	t.Cleanup(func() { _ = knownClient.Close() })
	require.NoError(t, knownClient.SetDeadline(time.Now().Add(5*time.Second)))

	unknownServer, unknownClient := net.Pipe()
	defer unknownServer.Close()
	defer unknownClient.Close()
	require.NoError(t, unknownClient.SetDeadline(time.Now().Add(5*time.Second)))

	go server.serveSSHConn(unknownServer, identifyRequester(unknownServer))
	signErrors := make(chan error, 2)
	go func() {
		_, err := sshagent.NewClient(knownClient).Sign(knownKey, []byte("known"))
		signErrors <- err
	}()
	go func() {
		_, err := sshagent.NewClient(unknownClient).SignWithFlags(unknownKey, []byte("unknown"), 0)
		signErrors <- err
	}()

	seen := make(map[string]Requester)
	for range 2 {
		select {
		case req := <-requests:
			seen[req.vaultID] = req.requester
		case <-time.After(5 * time.Second):
			t.Fatal("both signing requests must reach the unlock callback concurrently")
		}
	}
	require.Len(t, seen, 2)
	require.Equal(t, os.Getpid(), seen["known"].PID)
	require.NotEmpty(t, seen["known"].Path)
	require.Equal(t, Requester{}, seen["unknown"])

	releaseHandlers()
	for range 2 {
		select {
		case err := <-signErrors:
			require.Error(t, err)
		case <-time.After(5 * time.Second):
			t.Fatal("cancelled signing request did not complete")
		}
	}
}
