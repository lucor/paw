// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"

	"go.lucor.dev/paw/internal/devicename"
	"go.lucor.dev/paw/internal/model"
)

// settingsFile is the private persisted envelope for the settings stored in paw.json.
// Keeping the envelope here preserves the file format without adding storage concerns to the domain model.
type settingsFile struct {
	Settings *model.Settings `json:"settings"`
}

// LoadSettings loads settings and initializes the device name when needed.
func (s *FileStorage) LoadSettings() (*model.Settings, error) {
	settings, err := s.ReadSettings()
	if err != nil {
		return settings, err
	}
	return s.ensureDeviceName(settings)
}

// ReadSettings reads settings without initializing or persisting local settings.
func (s *FileStorage) ReadSettings() (*model.Settings, error) {
	settings, err := s.readSettingsFile()
	if errors.Is(err, fs.ErrNotExist) {
		return model.NewDefaultSettings(), nil
	}
	if err != nil {
		return model.NewDefaultSettings(), err
	}
	return settings, nil
}

func (s *FileStorage) readSettingsFile() (*model.Settings, error) {
	r, err := s.root.Open(settingsFileName)
	if err != nil {
		return nil, fmt.Errorf("could not read URI: %w", err)
	}
	file := &settingsFile{}
	err = json.UnmarshalRead(r, file)
	closeErr := r.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close settings: %w", closeErr)
	}
	return normalizeSettings(file.Settings), nil
}

func normalizeSettings(settings *model.Settings) *model.Settings {
	if settings == nil {
		settings = model.NewDefaultSettings()
	}
	model.NormalizePasswordGeneratorDefaults(settings)
	return settings
}

// ensureDeviceName initializes the local name once and saves it with the settings.
func (s *FileStorage) ensureDeviceName(settings *model.Settings) (*model.Settings, error) {
	if settings.DeviceName == "" {
		deviceName := devicename.Detect()
		lock, err := s.acquireStorageLock()
		if err != nil {
			settings.DeviceName = deviceName
			return settings, fmt.Errorf("save device name: %w", err)
		}
		defer lock.Close()

		persisted, err := s.ReadSettings()
		if err != nil {
			return settings, err
		}
		settings = persisted
		if settings.DeviceName == "" {
			settings.DeviceName = deviceName
			if err := s.writeSettings(settings); err != nil {
				return settings, fmt.Errorf("save device name: %w", err)
			}
		}
	}
	return settings, nil
}

// UpdateSettings reads the latest normalized settings, applies the update, and writes
// the result while holding the storage lock. The callback must not perform nested
// storage operations that require the same lock.
func (s *FileStorage) UpdateSettings(update func(*model.Settings) error) error {
	lock, err := s.acquireStorageLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	settings, err := s.ReadSettings()
	if err != nil {
		return err
	}
	if err := update(settings); err != nil {
		return err
	}
	return s.writeSettings(settings)
}

// writeSettings atomically persists the settings envelope while the caller holds the storage lock.
func (s *FileStorage) writeSettings(settings *model.Settings) error {
	return atomicWrite(s.root, settingsFileName, func(w io.Writer) error {
		file := &settingsFile{Settings: settings}
		return json.MarshalWrite(w, file, json.Deterministic(true), json.FormatNilSliceAsNull(true))
	})
}
