// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build darwin && !ios

package nativehost

import (
	"fmt"
	"os"
	"path/filepath"
)

// Register installs per-user host manifests at macOS's default browser locations.
// Browser lookup paths differ by platform, and per-user registration needs no administrator access.
// Paw must be launched from its intended installation location before browser integration is used.
func Register() []error {
	executable, err := os.Executable()
	if err != nil {
		return []error{fmt.Errorf("resolve Paw executable: %w", err)}
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		return []error{fmt.Errorf("resolve absolute Paw executable: %w", err)}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return []error{fmt.Errorf("resolve user home directory: %w", err)}
	}
	return registerPaths(darwinManifestTargets(home, executable))
}

// darwinManifestTargets returns the user-level manifest locations used by macOS browsers.
func darwinManifestTargets(home, executable string) []manifestTarget {
	base := filepath.Join(home, "Library", "Application Support")
	return []manifestTarget{
		{path: filepath.Join(base, "Google", "Chrome", "NativeMessagingHosts", ManifestFilename), data: chromeManifest(executable)},
		{path: filepath.Join(base, "Chromium", "NativeMessagingHosts", ManifestFilename), data: chromeManifest(executable)},
		{path: filepath.Join(base, "Mozilla", "NativeMessagingHosts", ManifestFilename), data: firefoxManifest(executable)},
	}
}
