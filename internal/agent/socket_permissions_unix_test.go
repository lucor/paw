// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build !windows

package agent

import (
	"os"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/test/agenttest"
)

// TestStartRestrictsSocketModesWithPermissiveUmask checks both socket modes and the storage directory mode.
func TestStartRestrictsSocketModesWithPermissiveUmask(t *testing.T) {
	store := agenttest.NewStorage(t)
	require.NoError(t, os.Chmod(store.Root(), 0o777))
	previousUmask := syscall.Umask(0)
	t.Cleanup(func() { syscall.Umask(previousUmask) })

	agent := NewCLI()
	server, err := Start(agent, store)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = server.sshListener.Close()
		_ = server.pawListener.Close()
		_ = agent.Close()
	})

	rootInfo, err := os.Stat(store.Root())
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), rootInfo.Mode().Perm())
	for _, path := range []string{store.SocketAgentPath(), store.SocketPawPath()} {
		info, err := os.Stat(path)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
}
