// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/paw"
)

func TestSocketPaths(t *testing.T) {
	root := t.TempDir()
	store, err := NewFileStorage(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	if runtime.GOOS == "windows" {
		require.Equal(t, `\\.\pipe\paw`, store.SocketAgentPath())
		require.Equal(t, `\\.\pipe\paw-control`, store.SocketPawPath())
		return
	}

	require.Equal(t, filepath.Join(root, "agent.sock"), store.SocketAgentPath())
	require.Equal(t, filepath.Join(root, "paw.sock"), store.SocketPawPath())
}

// TestDefaultPawSocketPathDoesNotCreateStorage checks endpoint resolution only.
func TestDefaultPawSocketPathDoesNotCreateStorage(t *testing.T) {
	if runtime.GOOS == "windows" {
		path, err := DefaultPawSocketPath()
		require.NoError(t, err)
		require.Equal(t, pawNamedPipe, path)
		return
	}
	root := filepath.Join(t.TempDir(), "not-created")
	t.Setenv(paw.ENV_HOME, root)
	path, err := DefaultPawSocketPath()
	require.NoError(t, err)
	require.Equal(t, filepath.Join(root, ".paw", pawSocketFileName), path)
	require.NoDirExists(t, filepath.Join(root, ".paw"))
}

// TestDefaultPawSocketPathUsesUserHome checks the fallback desktop root rule.
func TestDefaultPawSocketPathUsesUserHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Windows control endpoint is a fixed named pipe")
	}
	t.Setenv(paw.ENV_HOME, "")
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	path, err := DefaultPawSocketPath()
	require.NoError(t, err)
	require.Equal(t, filepath.Join(home, ".paw", pawSocketFileName), path)
}

func TestPrepareAgentSocketsLeavesRunningSocketsInPlace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket preparation does not apply to named pipes")
	}
	tempDir := os.TempDir()
	if runtime.GOOS == "darwin" {
		tempDir = "/tmp"
	}
	root, err := os.MkdirTemp(tempDir, "paw-sock-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	store, err := NewFileStorage(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	for _, socketPath := range []string{store.SocketAgentPath(), store.SocketPawPath()} {
		t.Run(filepath.Base(socketPath), func(t *testing.T) {
			listener, err := net.Listen("unix", socketPath)
			require.NoError(t, err)
			defer listener.Close()

			_, _, _, err = store.PrepareAgentSockets()
			require.ErrorContains(t, err, "already in use")
			require.ErrorIs(t, err, ErrSocketInUse)

			conn, err := net.Dial("unix", socketPath)
			require.NoError(t, err)
			require.NoError(t, conn.Close())
		})
	}
}

func TestPrepareAgentSocketsRemovesStaleUnixSockets(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket preparation does not apply to named pipes")
	}
	tempDir := os.TempDir()
	if runtime.GOOS == "darwin" {
		tempDir = "/tmp"
	}
	root, err := os.MkdirTemp(tempDir, "paw-stale-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	store, err := NewFileStorage(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	for _, socketPath := range []string{store.SocketAgentPath(), store.SocketPawPath()} {
		listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socketPath, Net: "unix"})
		require.NoError(t, err)
		listener.SetUnlinkOnClose(false)
		require.NoError(t, listener.Close())
		require.FileExists(t, socketPath)
	}

	_, _, startupLock, err := store.PrepareAgentSockets()
	require.NoError(t, err)
	require.NoError(t, startupLock.Close())
	require.NoFileExists(t, store.SocketAgentPath())
	require.NoFileExists(t, store.SocketPawPath())
}

func TestPrepareAgentSocketsPreservesNonSocketPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket paths are not filesystem entries on Windows")
	}
	for _, entryType := range []string{"file", "directory", "symlink"} {
		t.Run(entryType, func(t *testing.T) {
			tempDir := os.TempDir()
			if runtime.GOOS == "darwin" {
				tempDir = "/tmp"
			}
			root, err := os.MkdirTemp(tempDir, "paw-path-")
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
			store, err := NewFileStorage(root)
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			path := store.SocketAgentPath()
			switch entryType {
			case "file":
				require.NoError(t, os.WriteFile(path, []byte("keep"), 0o600))
			case "directory":
				require.NoError(t, os.Mkdir(path, 0o700))
			case "symlink":
				target := filepath.Join(root, "target")
				require.NoError(t, os.WriteFile(target, []byte("keep"), 0o600))
				require.NoError(t, os.Symlink(target, path))
			}

			_, _, _, err = store.PrepareAgentSockets()
			require.ErrorIs(t, err, ErrInvalidSocketPath)
			info, err := os.Lstat(path)
			require.NoError(t, err)
			switch entryType {
			case "file":
				require.True(t, info.Mode().IsRegular())
				contents, err := os.ReadFile(path)
				require.NoError(t, err)
				require.Equal(t, "keep", string(contents))
			case "directory":
				require.True(t, info.IsDir())
			case "symlink":
				require.NotZero(t, info.Mode()&os.ModeSymlink)
			}
		})
	}
}
