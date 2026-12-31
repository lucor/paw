// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

// Package agenttest provides isolated storage for tests that bind agent endpoints.
// It lives below test because storage's own tests import the parent package.
package agenttest

import (
	"crypto/rand"
	"testing"

	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
)

// NewStorage creates a private directory and endpoint pair for one test.
func NewStorage(t testing.TB) *storage.FileStorage {
	t.Helper()
	return openStorage(t, test.ShortSocketTempDir(t, "paw-agent-"), "-test-"+rand.Text())
}

// NewStoragePair opens two handles that share one temporary root and endpoint pair.
func NewStoragePair(t testing.TB) (*storage.FileStorage, *storage.FileStorage) {
	t.Helper()
	root := test.ShortSocketTempDir(t, "paw-agent-")
	suffix := "-test-" + rand.Text()
	return openStorage(t, root, suffix), openStorage(t, root, suffix)
}

// openStorage opens a handle and registers its cleanup.
func openStorage(t testing.TB, root, suffix string) *storage.FileStorage {
	t.Helper()
	store, err := storage.NewAgentTestStorage(root, suffix)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Errorf("close agent test storage: %v", err)
		}
	})
	return store
}
