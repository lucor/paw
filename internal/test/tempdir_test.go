// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTempDir(t *testing.T) {
	first := TempDir(t)
	second := TempDir(t)

	require.DirExists(t, first)
	require.DirExists(t, second)
	require.NotEqual(t, first, second)
	resolved, err := filepath.EvalSymlinks(first)
	require.NoError(t, err)
	require.Equal(t, resolved, first)

	var subtestDirectory string
	t.Run("cleanup", func(t *testing.T) {
		subtestDirectory = TempDir(t)
		require.DirExists(t, subtestDirectory)
	})
	_, err = os.Stat(subtestDirectory)
	require.ErrorIs(t, err, os.ErrNotExist)
}
