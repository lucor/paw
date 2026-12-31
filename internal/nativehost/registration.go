// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package nativehost

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	json "encoding/json/v2"

	"go.lucor.dev/paw/internal/storage"
)

const (
	// HostName is the registered browser Native Messaging host name.
	HostName = "paw"
	// ManifestFilename is the host manifest filename installed for supported browsers.
	ManifestFilename = HostName + ".json"
	// ChromeExtensionID identifies the only Chrome extension allowed to connect.
	ChromeExtensionID = "ohjpkogjiflbfojapbclppikjgdianon"
	// FirefoxExtensionID identifies the only Firefox extension allowed to connect.
	FirefoxExtensionID = "paw-firefox@lucor.dev"
)

// manifest is the browser Native Messaging registration document.
type manifest struct {
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	Path              string   `json:"path"`
	Type              string   `json:"type"`
	AllowedOrigins    []string `json:"allowed_origins,omitzero"`
	AllowedExtensions []string `json:"allowed_extensions,omitzero"`
}

// manifestTarget pairs a registration location with its browser-specific document.
type manifestTarget struct {
	path string
	data manifest
}

// chromeManifest returns the shared Chrome and Chromium host document.
func chromeManifest(executable string) manifest {
	return manifest{
		Name:           HostName,
		Description:    "Paw Native Messaging host",
		Path:           executable,
		Type:           "stdio",
		AllowedOrigins: []string{"chrome-extension://" + ChromeExtensionID + "/"},
	}
}

// firefoxManifest returns the Firefox host document.
func firefoxManifest(executable string) manifest {
	return manifest{
		Name:              HostName,
		Description:       "Paw Native Messaging host",
		Path:              executable,
		Type:              "stdio",
		AllowedExtensions: []string{FirefoxExtensionID},
	}
}

// BrowserInvocation recognizes documented launch shapes and checks their extension IDs.
// Arguments identify a format only; connection-scoped GUI consent remains required.
// Unmarked malformed arguments cannot always be distinguished from ordinary application arguments.
func BrowserInvocation(args []string, goos string) (recognized, valid bool) {
	if len(args) == 0 {
		return false, false
	}
	first := args[0]
	if strings.HasPrefix(first, "chrome-extension:") {
		if first != "chrome-extension://"+ChromeExtensionID+"/" {
			return true, false
		}
		if goos == "windows" {
			if len(args) != 2 || !strings.HasPrefix(args[1], "--parent-window=") {
				return true, false
			}
			value := strings.TrimPrefix(args[1], "--parent-window=")
			if _, err := strconv.ParseUint(value, 10, 64); err != nil {
				return true, false
			}
			return true, true
		}
		return true, len(args) == 1
	}
	if strings.HasPrefix(first, "--parent-window=") {
		return true, false
	}
	firefoxManifestMarker := filepath.Base(first) == ManifestFilename
	if firefoxManifestMarker {
		valid := len(args) == 2 && filepath.IsAbs(first) && args[1] == FirefoxExtensionID
		return true, valid
	}
	return false, false
}

// writeManifest avoids needless writes so repeated GUI starts preserve file modification times.
func writeManifest(path string, value manifest) error {
	data, err := json.Marshal(value, json.Deterministic(true))
	if err != nil {
		return err
	}
	if current, err := os.ReadFile(path); err == nil && bytes.Equal(current, data) {
		return nil
	} else if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("could not create native host directory: %w", err)
	}
	return storage.WriteAtomicFile(path, data)
}

// registerPaths attempts every manifest write and collects independent failures.
func registerPaths(paths []manifestTarget) []error {
	var failures []error
	for _, entry := range paths {
		if err := writeManifest(entry.path, entry.data); err != nil {
			failures = append(failures, fmt.Errorf("register manifest %s: %w", entry.path, err))
		}
	}
	return failures
}
