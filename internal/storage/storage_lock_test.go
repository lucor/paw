// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestStorageLockAcquisitionContentionAndRelease(t *testing.T) {
	root := t.TempDir()
	first, err := NewFileStorage(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, first.Close()) })
	second, err := NewFileStorage(root)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, second.Close()) })

	lock, err := first.acquireStorageLock()
	require.NoError(t, err)
	lockPath := filepath.Join(root, storageRootName, storageLockFileName)
	require.FileExists(t, lockPath)
	info, err := os.Stat(lockPath)
	require.NoError(t, err)
	require.Zero(t, info.Size())

	_, err = second.acquireStorageLock()
	require.ErrorIs(t, err, ErrStorageBusy)

	require.NoError(t, lock.Close())
	reacquired, err := second.acquireStorageLock()
	require.NoError(t, err)
	require.NoError(t, reacquired.Close())
	require.FileExists(t, lockPath)
}
