// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package storage

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
)

func TestDeviceNamePersists(t *testing.T) {
	store := newTestFileStorage(t)
	state, err := store.LoadAppState()
	require.NoError(t, err)
	require.NotEmpty(t, state.Settings.DeviceName)
	initial := state.Settings.DeviceName
	data, err := store.root.ReadFile(appStateFileName)
	require.NoError(t, err)
	require.Contains(t, string(data), `"deviceName"`)
	require.Contains(t, string(data), initial)
	state, err = store.LoadAppState()
	require.NoError(t, err)
	require.Equal(t, initial, state.Settings.DeviceName)
	state.Settings.DeviceName = "My device"
	require.NoError(t, store.StoreAppState(state))
	state, err = store.LoadAppState()
	require.NoError(t, err)
	require.Equal(t, "My device", state.Settings.DeviceName)
}

func TestStoreAppStateRejectsStorageLockContention(t *testing.T) {
	store := newTestFileStorage(t)
	state, err := store.LoadAppState()
	require.NoError(t, err)
	before, err := store.root.ReadFile(appStateFileName)
	require.NoError(t, err)
	state.Settings.Theme = "dark"
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	defer lock.Close()

	require.ErrorIs(t, store.StoreAppState(state), ErrStorageBusy)
	after, err := store.root.ReadFile(appStateFileName)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestLoadAppStateRejectsDeviceNameInitializationDuringStorageLockContention(t *testing.T) {
	store := newTestFileStorage(t)
	state := &model.AppState{Settings: model.NewDefaultSettings()}
	require.NoError(t, store.StoreAppState(state))
	before, err := store.root.ReadFile(appStateFileName)
	require.NoError(t, err)
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	defer lock.Close()

	_, err = store.LoadAppState()
	require.ErrorIs(t, err, ErrStorageBusy)
	after, err := store.root.ReadFile(appStateFileName)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestLoadInitializedAppStateDuringStorageLockContention(t *testing.T) {
	store := newTestFileStorage(t)
	state, err := store.LoadAppState()
	require.NoError(t, err)
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	defer lock.Close()

	loaded, err := store.LoadAppState()
	require.NoError(t, err)
	require.Equal(t, state.Settings.DeviceName, loaded.Settings.DeviceName)
}
