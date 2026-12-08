// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package storage

import (
	json "encoding/json/v2"
	"fmt"
	"io"
	"os"
	"time"

	"go.lucor.dev/paw/internal/devicename"
	"go.lucor.dev/paw/internal/model"
)

// LoadAppState load the configuration from the underlying storage
func (s *FileStorage) LoadAppState() (*model.AppState, error) {
	appState, err := s.ReadAppState()
	if err != nil {
		return appState, err
	}
	return s.ensureDeviceName(appState)
}

// ReadAppState reads application state without initializing or persisting local settings.
func (s *FileStorage) ReadAppState() (*model.AppState, error) {
	defaultAppState := &model.AppState{
		Modified: time.Now().UTC(),
		Settings: model.NewDefaultSettings(),
	}
	r, err := s.root.Open(appStateFileName)
	if os.IsNotExist(err) {
		return defaultAppState, nil
	}
	if err != nil {
		return defaultAppState, fmt.Errorf("could not read URI: %w", err)
	}
	appState := &model.AppState{}
	err = json.UnmarshalRead(r, appState)
	closeErr := r.Close()
	if err != nil {
		return defaultAppState, err
	}
	if closeErr != nil {
		return defaultAppState, fmt.Errorf("close app state: %w", closeErr)
	}
	if appState.Settings == nil {
		appState.Settings = model.NewDefaultSettings()
	}
	model.NormalizePasswordGeneratorDefaults(appState.Settings)
	return appState, nil
}

// ensureDeviceName initializes the local name once and saves it with the settings.
func (s *FileStorage) ensureDeviceName(state *model.AppState) (*model.AppState, error) {
	if state.Settings == nil {
		state.Settings = model.NewDefaultSettings()
	}
	model.NormalizePasswordGeneratorDefaults(state.Settings)
	if state.Settings.DeviceName == "" {
		deviceName := devicename.Detect()
		lock, err := s.acquireStorageLock()
		if err != nil {
			state.Settings.DeviceName = deviceName
			return state, fmt.Errorf("save device name: %w", err)
		}
		defer lock.Close()

		r, err := s.root.Open(appStateFileName)
		if err == nil {
			persisted := &model.AppState{}
			err = json.UnmarshalRead(r, persisted)
			closeErr := r.Close()
			if err != nil {
				return state, err
			}
			if closeErr != nil {
				return state, fmt.Errorf("close app state: %w", closeErr)
			}
			state = persisted
		} else if !os.IsNotExist(err) {
			return state, fmt.Errorf("could not read URI: %w", err)
		}
		if state.Settings == nil {
			state.Settings = model.NewDefaultSettings()
		}
		model.NormalizePasswordGeneratorDefaults(state.Settings)
		if state.Settings.DeviceName == "" {
			state.Settings.DeviceName = deviceName
			if err := s.writeAppState(state); err != nil {
				return state, fmt.Errorf("save device name: %w", err)
			}
		}
	}
	return state, nil
}

// StoreAppState store the configuration into the underlying storage
func (s *FileStorage) StoreAppState(appState *model.AppState) error {
	lock, err := s.acquireStorageLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	return s.writeAppState(appState)
}

// writeAppState atomically persists app state while the caller holds the storage lock.
func (s *FileStorage) writeAppState(appState *model.AppState) error {
	return atomicWrite(s.root, appStateFileName, func(w io.Writer) error {
		return json.MarshalWrite(w, appState, json.Deterministic(true), json.FormatNilSliceAsNull(true))
	})
}
