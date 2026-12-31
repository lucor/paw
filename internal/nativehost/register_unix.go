// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build (linux && !android) || freebsd

package nativehost

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// Register installs per-user manifests because each user's browser resolves its own host configuration.
// Browser lookup paths differ by platform; no system-wide path or administrator access is needed.
// Chromium follows XDG_CONFIG_HOME; Firefox uses the user's home directory.
func Register() []error {
	executable, err := os.Executable()
	if err != nil {
		return []error{fmt.Errorf("resolve Paw executable: %w", err)}
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		return []error{fmt.Errorf("resolve absolute Paw executable: %w", err)}
	}
	config, configErr := os.UserConfigDir()
	home, homeErr := os.UserHomeDir()
	return registerUnixManifests(config, configErr, home, homeErr, executable, runtime.GOOS == "linux")
}

// registerUnixManifests registers each browser whose configuration base resolved successfully.
func registerUnixManifests(config string, configErr error, home string, homeErr error, executable string, googleChrome bool) []error {
	var failures []error
	if configErr != nil {
		failures = append(failures, fmt.Errorf("resolve user configuration directory: %w", configErr))
		config = ""
	}
	if homeErr != nil {
		failures = append(failures, fmt.Errorf("resolve user home directory: %w", homeErr))
		home = ""
	}
	if config != "" || home != "" {
		failures = append(failures, registerPaths(unixManifestTargets(config, home, executable, googleChrome))...)
	}
	return failures
}

// unixManifestTargets returns the user-level manifest locations used by Linux and FreeBSD browsers.
func unixManifestTargets(config, home, executable string, googleChrome bool) []manifestTarget {
	var targets []manifestTarget
	if config != "" {
		if googleChrome {
			targets = append(targets, manifestTarget{
				path: filepath.Join(config, "google-chrome", "NativeMessagingHosts", ManifestFilename),
				data: chromeManifest(executable),
			})
		}
		targets = append(targets, manifestTarget{
			path: filepath.Join(config, "chromium", "NativeMessagingHosts", ManifestFilename),
			data: chromeManifest(executable),
		})
	}
	if home != "" {
		targets = append(targets, manifestTarget{
			path: filepath.Join(home, ".mozilla", "native-messaging-hosts", ManifestFilename),
			data: firefoxManifest(executable),
		})
	}
	return targets
}
