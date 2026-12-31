// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build !windows

package agent

import (
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/test/agenttest"
	sshagent "golang.org/x/crypto/ssh/agent"
)

// TestSIGHUPRevokesSessionsWithoutClosingConnections checks revocation on a live client.
func TestSIGHUPRevokesSessionsWithoutClosingConnections(t *testing.T) {
	store := agenttest.NewStorage(t)
	serverAgent := NewCLI()
	server, err := Start(serverAgent, store)
	require.NoError(t, err)
	serveResult := make(chan error, 1)
	serveDone := make(chan struct{})
	go func() {
		serveResult <- server.Serve()
		close(serveDone)
	}()
	t.Cleanup(func() {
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

	_, err = controlClient.Unlock("sighup-vault", nil, 0)
	require.NoError(t, err)
	serverAgent.mu.Lock()
	sessionCount := len(serverAgent.sessions)
	serverAgent.mu.Unlock()
	require.Equal(t, 1, sessionCount)
	require.NoError(t, syscall.Kill(os.Getpid(), syscall.SIGHUP))
	require.Eventually(t, func() bool {
		serverAgent.mu.Lock()
		defer serverAgent.mu.Unlock()
		return len(serverAgent.sessions) == 0
	}, time.Second, 10*time.Millisecond)

	agentType, err := controlClient.Type()
	require.NoError(t, err)
	require.Equal(t, Type(CLI), agentType)
	keys, err := sshClient.List()
	require.NoError(t, err)
	require.Empty(t, keys)

	require.NoError(t, server.sshListener.Close())
	require.Error(t, <-serveResult)
}
