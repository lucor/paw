// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build windows

package nativehost

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows/registry"
)

// TestWindowsManifestLocations checks stable per-user manifest paths and browser registry mappings.
func TestWindowsManifestLocations(t *testing.T) {
	config := filepath.Join(`C:\Users\Paw User`, "AppData", "Roaming")
	chromium, firefox := windowsManifestPaths(config)
	require.Equal(t, filepath.Join(config, "Paw", "NativeMessagingHosts", "chromium", ManifestFilename), chromium)
	require.Equal(t, filepath.Join(config, "Paw", "NativeMessagingHosts", "firefox", ManifestFilename), firefox)
	require.Equal(t, `Software\Google\Chrome\NativeMessagingHosts\`+HostName, chromeManifestRegistryKey)
	require.Equal(t, `Software\Chromium\NativeMessagingHosts\`+HostName, chromiumManifestRegistryKey)
	require.Equal(t, `Software\Mozilla\NativeMessagingHosts\`+HostName, firefoxManifestRegistryKey)
}

// TestSetManifestRegistryPathIn uses an isolated HKCU test key and checks idempotent values.
func TestSetManifestRegistryPathIn(t *testing.T) {
	path := filepath.Join("Software", "PawNativeHostTest", filepath.Base(filepath.Dir(t.TempDir())))
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, path) })
	firstPath := filepath.Join(`C:\Paw`, ManifestFilename)
	updatedPath := filepath.Join(`D:\Paw`, ManifestFilename)
	require.NoError(t, setManifestRegistryPathIn(registry.CURRENT_USER, path, firstPath))
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.QUERY_VALUE)
	require.NoError(t, err)
	value, _, err := key.GetStringValue("")
	require.NoError(t, err)
	require.Equal(t, firstPath, value)
	time.Sleep(10 * time.Millisecond)
	beforeUnchanged, err := key.Stat()
	require.NoError(t, err)
	require.NoError(t, setManifestRegistryPathIn(registry.CURRENT_USER, path, firstPath))
	afterUnchanged, err := key.Stat()
	require.NoError(t, err)
	require.Equal(t, beforeUnchanged.ModTime(), afterUnchanged.ModTime())
	time.Sleep(10 * time.Millisecond)
	require.NoError(t, setManifestRegistryPathIn(registry.CURRENT_USER, path, updatedPath))
	updatedInfo, err := key.Stat()
	require.NoError(t, err)
	require.NotEqual(t, afterUnchanged.ModTime(), updatedInfo.ModTime())
	value, _, err = key.GetStringValue("")
	require.NoError(t, err)
	require.Equal(t, updatedPath, value)
	time.Sleep(10 * time.Millisecond)
	beforeSecondUnchanged, err := key.Stat()
	require.NoError(t, err)
	require.NoError(t, setManifestRegistryPathIn(registry.CURRENT_USER, path, updatedPath))
	afterSecondUnchanged, err := key.Stat()
	require.NoError(t, err)
	require.Equal(t, beforeSecondUnchanged.ModTime(), afterSecondUnchanged.ModTime())
	require.NoError(t, key.Close())
}
