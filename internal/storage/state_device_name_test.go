// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package storage

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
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

func TestLoadAppStateIgnoresLegacyBoundsAndNormalizesDefaults(t *testing.T) {
	store := newTestFileStorage(t)
	legacy := `{"settings":{"deviceName":"Existing","password":{"random":{"default_length":25,"default_format":5,"min_length":1,"max_length":2},"pin":{"default_length":99},"passphrase":{"default_length":0}}}}`
	require.NoError(t, store.root.WriteFile(appStateFileName, []byte(legacy), 0600))
	original, err := store.root.ReadFile(appStateFileName)
	require.NoError(t, err)
	state, err := store.LoadAppState()
	require.NoError(t, err)
	require.Equal(t, 25, state.Settings.Password.Random.DefaultLength)
	require.Equal(t, paw.LowercaseFormat|paw.DigitsFormat, state.Settings.Password.Random.DefaultFormat)
	require.Equal(t, paw.PinPasswordDefaultLength, state.Settings.Password.Pin.DefaultLength)
	require.Equal(t, paw.PassphrasePasswordDefaultLength, state.Settings.Password.Passphrase.DefaultLength)
	data, err := store.root.ReadFile(appStateFileName)
	require.NoError(t, err)
	require.Equal(t, original, data, "loading initialized legacy state must not rewrite the file")

	state.Settings.Password.Random.DefaultLength = paw.RandomPasswordMinLength + 1
	state.Settings.Password.Pin.DefaultLength = paw.PinPasswordMaxLength - 1
	state.Settings.Password.Passphrase.DefaultLength = paw.PassphrasePasswordMinLength + 1
	require.NoError(t, store.StoreAppState(state))
	data, err = store.root.ReadFile(appStateFileName)
	require.NoError(t, err)
	require.NotContains(t, string(data), "min_length")
	require.NotContains(t, string(data), "max_length")
	reloaded, err := store.LoadAppState()
	require.NoError(t, err)
	require.Equal(t, paw.RandomPasswordMinLength+1, reloaded.Settings.Password.Random.DefaultLength)
	require.Equal(t, paw.PinPasswordMaxLength-1, reloaded.Settings.Password.Pin.DefaultLength)
	require.Equal(t, paw.PassphrasePasswordMinLength+1, reloaded.Settings.Password.Passphrase.DefaultLength)
	require.Equal(t, paw.LowercaseFormat|paw.DigitsFormat, reloaded.Settings.Password.Random.DefaultFormat)
}

func TestLoadAppStateNormalizesDefaultsWhenInitializingDeviceName(t *testing.T) {
	store := newTestFileStorage(t)
	legacy := `{"settings":{"password":{"random":{"default_length":999,"min_length":1,"max_length":2},"pin":{"default_length":1},"passphrase":{}}}}`
	require.NoError(t, store.root.WriteFile(appStateFileName, []byte(legacy), 0600))
	state, err := store.LoadAppState()
	require.NoError(t, err)
	require.NotEmpty(t, state.Settings.DeviceName)
	require.Equal(t, paw.RandomPasswordDefaultLength, state.Settings.Password.Random.DefaultLength)
	require.Equal(t, paw.PinPasswordDefaultLength, state.Settings.Password.Pin.DefaultLength)
	require.Equal(t, paw.PassphrasePasswordDefaultLength, state.Settings.Password.Passphrase.DefaultLength)
	data, err := store.root.ReadFile(appStateFileName)
	require.NoError(t, err)
	reloaded, err := store.LoadAppState()
	require.NoError(t, err)
	require.Equal(t, paw.RandomPasswordDefaultLength, reloaded.Settings.Password.Random.DefaultLength)
	require.Equal(t, paw.PinPasswordDefaultLength, reloaded.Settings.Password.Pin.DefaultLength)
	require.Equal(t, paw.PassphrasePasswordDefaultLength, reloaded.Settings.Password.Passphrase.DefaultLength)
	require.Contains(t, string(data), `"deviceName"`)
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

func TestReadAppStateUsesDefaultsWithoutCreatingState(t *testing.T) {
	store := newTestFileStorage(t)
	state, err := store.ReadAppState()
	require.NoError(t, err)
	require.Equal(t, model.NewDefaultSettings(), state.Settings)
	_, err = store.root.Open(appStateFileName)
	require.True(t, os.IsNotExist(err))
}

func TestReadAppStateNormalizesExistingSettingsWithoutWriting(t *testing.T) {
	store := newTestFileStorage(t)
	legacy := `{"settings":{"password":{"random":{"default_length":25,"default_format":0},"pin":{"default_length":99},"passphrase":{"default_length":0}}}}`
	require.NoError(t, store.root.WriteFile(appStateFileName, []byte(legacy), 0600))
	original, err := store.root.ReadFile(appStateFileName)
	require.NoError(t, err)
	state, err := store.ReadAppState()
	require.NoError(t, err)
	require.Empty(t, state.Settings.DeviceName)
	require.Equal(t, 25, state.Settings.Password.Random.DefaultLength)
	require.Equal(t, paw.RandomPasswordDefaultFormat, state.Settings.Password.Random.DefaultFormat)
	require.Equal(t, paw.PinPasswordDefaultLength, state.Settings.Password.Pin.DefaultLength)
	require.Equal(t, paw.PassphrasePasswordDefaultLength, state.Settings.Password.Passphrase.DefaultLength)
	after, err := store.root.ReadFile(appStateFileName)
	require.NoError(t, err)
	require.Equal(t, original, after)
}

func TestReadAppStateWorksDuringStorageLockContention(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing", true: "existing"}[existing], func(t *testing.T) {
			store := newTestFileStorage(t)
			if existing {
				state := &model.AppState{Settings: model.NewDefaultSettings()}
				require.NoError(t, store.StoreAppState(state))
			}
			lock, err := store.acquireStorageLock()
			require.NoError(t, err)
			defer lock.Close()

			state, err := store.ReadAppState()
			require.NoError(t, err)
			require.Equal(t, paw.RandomPasswordDefaultLength, state.Settings.Password.Random.DefaultLength)
		})
	}
}

func TestReadAppStatePropagatesDecodeErrors(t *testing.T) {
	store := newTestFileStorage(t)
	require.NoError(t, store.root.WriteFile(appStateFileName, []byte(`{"settings":`), 0600))
	_, err := store.ReadAppState()
	require.Error(t, err)
}

func TestReadAppStatePropagatesReadErrors(t *testing.T) {
	store := newTestFileStorage(t)
	require.NoError(t, store.root.Mkdir(appStateFileName, 0700))
	_, err := store.ReadAppState()
	require.Error(t, err)
}
