// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build (linux && !android) || freebsd

package nativehost

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestUnixManifestTargets checks browser locations and XDG config routing on Linux and FreeBSD.
func TestUnixManifestTargets(t *testing.T) {
	config := filepath.Join(t.TempDir(), "xdg config")
	t.Setenv("XDG_CONFIG_HOME", config)
	resolvedConfig, err := os.UserConfigDir()
	require.NoError(t, err)
	require.Equal(t, config, resolvedConfig)
	home := filepath.Join(t.TempDir(), "user home")
	executable := filepath.Join(home, "Paw app")

	linuxTargets := unixManifestTargets(config, home, executable, true)
	require.Len(t, linuxTargets, 3)
	linuxPaths := make([]string, 0, len(linuxTargets))
	for _, target := range linuxTargets {
		linuxPaths = append(linuxPaths, target.path)
	}
	require.ElementsMatch(t, []string{
		filepath.Join(config, "google-chrome", "NativeMessagingHosts", ManifestFilename),
		filepath.Join(config, "chromium", "NativeMessagingHosts", ManifestFilename),
		filepath.Join(home, ".mozilla", "native-messaging-hosts", ManifestFilename),
	}, linuxPaths)

	freebsdTargets := unixManifestTargets(config, home, executable, false)
	require.Len(t, freebsdTargets, 2)
	freebsdPaths := make([]string, 0, len(freebsdTargets))
	for _, target := range freebsdTargets {
		freebsdPaths = append(freebsdPaths, target.path)
	}
	googleChromePath := filepath.Join(config, "google-chrome", "NativeMessagingHosts", ManifestFilename)
	require.NotContains(t, freebsdPaths, googleChromePath)
	require.ElementsMatch(t, []string{
		filepath.Join(config, "chromium", "NativeMessagingHosts", ManifestFilename),
		filepath.Join(home, ".mozilla", "native-messaging-hosts", ManifestFilename),
	}, freebsdPaths)
}

// TestRegisterUnixManifestsContinuesAfterDirectoryResolutionFailure checks independent browser roots on Linux and FreeBSD.
func TestRegisterUnixManifestsContinuesAfterDirectoryResolutionFailure(t *testing.T) {
	directoryErr := errors.New("directory unavailable")
	platforms := []struct {
		name         string
		googleChrome bool
	}{
		{name: "linux", googleChrome: true},
		{name: "freebsd", googleChrome: false},
	}
	for _, platform := range platforms {
		t.Run(platform.name, func(t *testing.T) {
			t.Run("home resolution failure", func(t *testing.T) {
				root := t.TempDir()
				config := filepath.Join(root, "config")
				home := filepath.Join(root, "home")
				executable := filepath.Join(root, "Paw")
				chromePath := filepath.Join(config, "google-chrome", "NativeMessagingHosts", ManifestFilename)
				chromiumPath := filepath.Join(config, "chromium", "NativeMessagingHosts", ManifestFilename)
				firefoxPath := filepath.Join(home, ".mozilla", "native-messaging-hosts", ManifestFilename)

				failures := registerUnixManifests(config, nil, home, directoryErr, executable, platform.googleChrome)
				require.Len(t, failures, 1)
				require.ErrorIs(t, failures[0], directoryErr)
				if platform.googleChrome {
					require.FileExists(t, chromePath)
				} else {
					require.NoFileExists(t, chromePath)
				}
				require.FileExists(t, chromiumPath)
				require.NoFileExists(t, firefoxPath)
			})

			t.Run("configuration resolution failure", func(t *testing.T) {
				root := t.TempDir()
				config := filepath.Join(root, "config")
				home := filepath.Join(root, "home")
				executable := filepath.Join(root, "Paw")
				chromePath := filepath.Join(config, "google-chrome", "NativeMessagingHosts", ManifestFilename)
				chromiumPath := filepath.Join(config, "chromium", "NativeMessagingHosts", ManifestFilename)
				firefoxPath := filepath.Join(home, ".mozilla", "native-messaging-hosts", ManifestFilename)

				failures := registerUnixManifests(config, directoryErr, home, nil, executable, platform.googleChrome)
				require.Len(t, failures, 1)
				require.ErrorIs(t, failures[0], directoryErr)
				require.NoFileExists(t, chromePath)
				require.NoFileExists(t, chromiumPath)
				require.FileExists(t, firefoxPath)
			})
		})
	}
}
