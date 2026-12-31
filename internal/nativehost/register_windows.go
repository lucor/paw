// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build windows

package nativehost

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

const (
	chromeManifestRegistryKey   = `Software\Google\Chrome\NativeMessagingHosts\` + HostName
	chromiumManifestRegistryKey = `Software\Chromium\NativeMessagingHosts\` + HostName
	firefoxManifestRegistryKey  = `Software\Mozilla\NativeMessagingHosts\` + HostName
)

// Register installs per-user manifests and registers their paths in HKCU.
// Windows browser lookup uses HKCU values that point to stable files under UserConfigDir;
// per-user registration needs no administrator access.
func Register() []error {
	executable, err := os.Executable()
	if err != nil {
		return []error{fmt.Errorf("resolve Paw executable: %w", err)}
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		return []error{fmt.Errorf("resolve absolute Paw executable: %w", err)}
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return []error{fmt.Errorf("resolve user configuration directory: %w", err)}
	}
	chromiumPath, firefoxPath := windowsManifestPaths(config)
	var failures []error
	if err := writeManifest(chromiumPath, chromeManifest(executable)); err != nil {
		failures = append(failures, fmt.Errorf("register Chromium manifest: %w", err))
	} else {
		for _, keyPath := range []string{chromeManifestRegistryKey, chromiumManifestRegistryKey} {
			if err := setManifestRegistryPath(keyPath, chromiumPath); err != nil {
				failures = append(failures, fmt.Errorf("register browser key %s: %w", keyPath, err))
			}
		}
	}
	if err := writeManifest(firefoxPath, firefoxManifest(executable)); err != nil {
		failures = append(failures, fmt.Errorf("register Firefox manifest: %w", err))
	} else if err := setManifestRegistryPath(firefoxManifestRegistryKey, firefoxPath); err != nil {
		failures = append(failures, fmt.Errorf("register browser key %s: %w", firefoxManifestRegistryKey, err))
	}
	return failures
}

// windowsManifestPaths returns stable per-user locations for the two Windows manifests.
func windowsManifestPaths(config string) (string, string) {
	base := filepath.Join(config, "Paw", "NativeMessagingHosts")
	return filepath.Join(base, "chromium", ManifestFilename), filepath.Join(base, "firefox", ManifestFilename)
}

// setManifestRegistryPath stores the manifest location in the user's registry hive.
func setManifestRegistryPath(path, manifestPath string) error {
	return setManifestRegistryPathIn(registry.CURRENT_USER, path, manifestPath)
}

// setManifestRegistryPathIn updates one registry key under the supplied hive root.
func setManifestRegistryPathIn(root registry.Key, path, manifestPath string) error {
	key, _, err := registry.CreateKey(root, path, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if current, _, err := key.GetStringValue(""); err == nil && current == manifestPath {
		return nil
	}
	return key.SetStringValue("", manifestPath)
}
