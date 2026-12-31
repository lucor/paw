// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build darwin

package test

import (
	"os"
	"testing"
)

// ShortSocketTempDir creates a short temporary directory for Unix socket tests.
func ShortSocketTempDir(t testing.TB, pattern string) string {
	t.Helper()
	// macOS Unix socket paths have a short limit, so use its short temporary alias.
	root, err := os.MkdirTemp("/tmp", pattern)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Errorf("remove temporary socket directory: %v", err)
		}
	})
	return root
}
