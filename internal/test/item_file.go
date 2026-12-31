// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
)

// ItemFilePath returns the file backing a stored item version.
func ItemFilePath(t testing.TB, root string, item *model.Item) string {
	t.Helper()
	hash, err := item.StateHash()
	require.NoError(t, err)
	paths, err := filepath.Glob(filepath.Join(root, "storage", "*", "items", "*", hash+".age"))
	require.NoError(t, err)
	require.Len(t, paths, 1)
	return paths[0]
}
