// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build darwin && !ios

package nativehost

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDarwinManifestTargets checks macOS's per-user browser manifest locations.
func TestDarwinManifestTargets(t *testing.T) {
	home := filepath.Join(string(filepath.Separator), "Users", "Paw User")
	targets := darwinManifestTargets(home, filepath.Join(home, "Applications", "Paw.app", "Contents", "MacOS", "paw"))
	base := filepath.Join(home, "Library", "Application Support")
	require.Equal(t, filepath.Join(base, "Google", "Chrome", "NativeMessagingHosts", ManifestFilename), targets[0].path)
	require.Equal(t, filepath.Join(base, "Chromium", "NativeMessagingHosts", ManifestFilename), targets[1].path)
	require.Equal(t, filepath.Join(base, "Mozilla", "NativeMessagingHosts", ManifestFilename), targets[2].path)
}
