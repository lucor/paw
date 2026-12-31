// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build !darwin

package test

import "testing"

// ShortSocketTempDir creates a temporary directory for agent endpoint tests.
func ShortSocketTempDir(t testing.TB, _ string) string {
	t.Helper()
	return t.TempDir()
}
