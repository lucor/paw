// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package nativehost

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	json "encoding/json/v2"

	"github.com/stretchr/testify/require"
)

// TestManifestContents checks the exact browser allowlists and JSON path encoding.
func TestManifestContents(t *testing.T) {
	require.Equal(t, HostName+".json", ManifestFilename)
	executable := `C:\Users\A "雪"\Paw.exe`
	chromeData, err := json.Marshal(chromeManifest(executable), json.Deterministic(true))
	require.NoError(t, err)
	var chrome manifest
	require.NoError(t, json.Unmarshal(chromeData, &chrome))
	require.Equal(t, HostName, chrome.Name)
	require.Equal(t, "stdio", chrome.Type)
	require.Equal(t, executable, chrome.Path)
	require.Equal(t, []string{"chrome-extension://" + ChromeExtensionID + "/"}, chrome.AllowedOrigins)
	require.Empty(t, chrome.AllowedExtensions)
	firefox := firefoxManifest(executable)
	require.Equal(t, []string{FirefoxExtensionID}, firefox.AllowedExtensions)
	require.Empty(t, firefox.AllowedOrigins)
}

// TestWriteManifestIsIdempotent checks unchanged files keep their modification time.
func TestWriteManifestIsIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "NativeMessagingHosts", ManifestFilename)
	value := chromeManifest(filepath.Join(t.TempDir(), "Paw app \"雪\""))
	require.NoError(t, writeManifest(path, value))
	info, err := os.Stat(path)
	require.NoError(t, err)
	first := info.ModTime()
	require.NoError(t, writeManifest(path, value))
	info, err = os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, first, info.ModTime())
	time.Sleep(10 * time.Millisecond)
	value.Path = filepath.Join(t.TempDir(), "Changed Paw")
	require.NoError(t, writeManifest(path, value))
	info, err = os.Stat(path)
	require.NoError(t, err)
	require.True(t, info.ModTime().After(first))
}

// TestRegisterPathsContinuesAfterFailure checks one failed browser does not block another.
func TestRegisterPathsContinuesAfterFailure(t *testing.T) {
	root := t.TempDir()
	blocker := filepath.Join(root, "file-parent")
	require.NoError(t, os.WriteFile(blocker, []byte("keep"), 0o600))
	goodPath := filepath.Join(root, "working", ManifestFilename)
	failures := registerPaths([]manifestTarget{
		{path: filepath.Join(blocker, ManifestFilename), data: chromeManifest("/Paw")},
		{path: goodPath, data: firefoxManifest("/Paw")},
	})
	require.Len(t, failures, 1)
	contents, err := os.ReadFile(goodPath)
	require.NoError(t, err)
	var got manifest
	require.NoError(t, json.Unmarshal(contents, &got))
	require.Equal(t, []string{FirefoxExtensionID}, got.AllowedExtensions)
	blockerContents, err := os.ReadFile(blocker)
	require.NoError(t, err)
	require.Equal(t, []byte("keep"), blockerContents)
}

// TestBrowserInvocation checks supported browser formats and rejects malformed origins.
func TestBrowserInvocation(t *testing.T) {
	firefoxManifestPath := filepath.Join(t.TempDir(), "native hosts", ManifestFilename)
	wrongFirefoxManifestPath := filepath.Join(t.TempDir(), "wrong.json")
	ordinaryAbsolutePath := filepath.Join(t.TempDir(), "ordinary file")
	tests := []struct {
		name       string
		args       []string
		goos       string
		recognized bool
		valid      bool
	}{
		{name: "chrome", args: []string{"chrome-extension://" + ChromeExtensionID + "/"}, goos: "linux", recognized: true, valid: true},
		{name: "chromium", args: []string{"chrome-extension://" + ChromeExtensionID + "/"}, goos: "darwin", recognized: true, valid: true},
		{name: "chrome windows", args: []string{"chrome-extension://" + ChromeExtensionID + "/", "--parent-window=123"}, goos: "windows", recognized: true, valid: true},
		{name: "invalid windows handle", args: []string{"chrome-extension://" + ChromeExtensionID + "/", "--parent-window=-1"}, goos: "windows", recognized: true},
		{name: "unauthorized extension", args: []string{"chrome-extension://other/"}, goos: "linux", recognized: true},
		{name: "firefox", args: []string{firefoxManifestPath, FirefoxExtensionID}, goos: runtime.GOOS, recognized: true, valid: true},
		{name: "wrong firefox id", args: []string{firefoxManifestPath, "other@lucor.dev"}, goos: runtime.GOOS, recognized: true},
		{name: "relative firefox path", args: []string{ManifestFilename, FirefoxExtensionID}, goos: runtime.GOOS, recognized: true},
		{name: "ordinary args", args: []string{"cli", "version"}, goos: "linux"},
		{name: "ordinary gui args", args: []string{"--window-state=restored"}, goos: "linux"},
		{name: "ordinary absolute path and email", args: []string{ordinaryAbsolutePath, "person@example.com"}, goos: runtime.GOOS},
		{name: "ordinary firefox id argument", args: []string{"cli", FirefoxExtensionID}, goos: runtime.GOOS},
		{name: "wrong manifest filename", args: []string{wrongFirefoxManifestPath, FirefoxExtensionID}, goos: runtime.GOOS},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recognized, valid := BrowserInvocation(test.args, test.goos)
			require.Equal(t, test.recognized, recognized)
			require.Equal(t, test.valid, valid)
		})
	}
}
