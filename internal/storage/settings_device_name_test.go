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

func TestLoadSettingsPersistsDeviceName(t *testing.T) {
	store := newTestFileStorage(t)
	settings, err := store.LoadSettings()
	require.NoError(t, err)
	require.NotEmpty(t, settings.DeviceName)
	deviceName := settings.DeviceName
	data, err := store.root.ReadFile(settingsFileName)
	require.NoError(t, err)
	require.Contains(t, string(data), `"deviceName"`)

	settings, err = store.LoadSettings()
	require.NoError(t, err)
	require.Equal(t, deviceName, settings.DeviceName)
	settings.DeviceName = "My device"
	require.NoError(t, store.StoreSettings(settings))
	settings, err = store.LoadSettings()
	require.NoError(t, err)
	require.Equal(t, "My device", settings.DeviceName)
}

func TestSettingsReadAndWritePreservePreferencesAndDropModified(t *testing.T) {
	store := newTestFileStorage(t)
	legacy := `{"modified":"2026-01-02T03:04:05Z","settings":{"deviceName":"Existing","theme":"dark","auto_lock":"1m","password":{"random":{"default_length":25,"default_format":5,"min_length":1,"max_length":2},"pin":{"default_length":99},"passphrase":{"default_length":0}}}}`
	require.NoError(t, store.root.WriteFile(settingsFileName, []byte(legacy), 0600))

	settings, err := store.ReadSettings()
	require.NoError(t, err)
	require.Equal(t, "Existing", settings.DeviceName)
	require.Equal(t, model.ThemeDark, settings.Theme)
	require.Equal(t, model.AutoLockOneMinute, settings.AutoLock)
	require.Equal(t, 25, settings.Password.Random.DefaultLength)
	require.Equal(t, paw.LowercaseFormat|paw.DigitsFormat, settings.Password.Random.DefaultFormat)
	require.Equal(t, paw.PinPasswordDefaultLength, settings.Password.Pin.DefaultLength)
	require.Equal(t, paw.PassphrasePasswordDefaultLength, settings.Password.Passphrase.DefaultLength)
	before, err := store.root.ReadFile(settingsFileName)
	require.NoError(t, err)
	require.Equal(t, []byte(legacy), before, "ReadSettings must not rewrite the file")

	settings.Password.Random.DefaultLength = paw.RandomPasswordMinLength + 1
	settings.Password.Pin.DefaultLength = paw.PinPasswordMaxLength - 1
	settings.Password.Passphrase.DefaultLength = paw.PassphrasePasswordMinLength + 1
	require.NoError(t, store.StoreSettings(settings))
	data, err := store.root.ReadFile(settingsFileName)
	require.NoError(t, err)
	require.Contains(t, string(data), `"settings"`)
	require.NotContains(t, string(data), `"modified"`)
	require.NotContains(t, string(data), `"min_length"`)
	require.NotContains(t, string(data), `"max_length"`)
	reloaded, err := store.ReadSettings()
	require.NoError(t, err)
	require.Equal(t, paw.RandomPasswordMinLength+1, reloaded.Password.Random.DefaultLength)
	require.Equal(t, paw.PinPasswordMaxLength-1, reloaded.Password.Pin.DefaultLength)
	require.Equal(t, paw.PassphrasePasswordMinLength+1, reloaded.Password.Passphrase.DefaultLength)
	require.Equal(t, paw.LowercaseFormat|paw.DigitsFormat, reloaded.Password.Random.DefaultFormat)
	require.Equal(t, settings, reloaded)
}

func TestLoadSettingsNormalizesDefaultsWhenInitializingDeviceName(t *testing.T) {
	store := newTestFileStorage(t)
	legacy := `{"modified":"2026-01-02T03:04:05Z","settings":{"password":{"random":{"default_length":999,"min_length":1,"max_length":2},"pin":{"default_length":1},"passphrase":{}}}}`
	require.NoError(t, store.root.WriteFile(settingsFileName, []byte(legacy), 0600))
	settings, err := store.LoadSettings()
	require.NoError(t, err)
	require.NotEmpty(t, settings.DeviceName)
	require.Equal(t, paw.RandomPasswordDefaultLength, settings.Password.Random.DefaultLength)
	require.Equal(t, paw.PinPasswordDefaultLength, settings.Password.Pin.DefaultLength)
	require.Equal(t, paw.PassphrasePasswordDefaultLength, settings.Password.Passphrase.DefaultLength)
	data, err := store.root.ReadFile(settingsFileName)
	require.NoError(t, err)
	require.NotContains(t, string(data), `"modified"`)
	reloaded, err := store.LoadSettings()
	require.NoError(t, err)
	require.Equal(t, settings.DeviceName, reloaded.DeviceName)
	require.Equal(t, paw.RandomPasswordDefaultLength, reloaded.Password.Random.DefaultLength)
	require.Equal(t, paw.PinPasswordDefaultLength, reloaded.Password.Pin.DefaultLength)
	require.Equal(t, paw.PassphrasePasswordDefaultLength, reloaded.Password.Passphrase.DefaultLength)
}

func TestStoreSettingsRejectsStorageLockContention(t *testing.T) {
	store := newTestFileStorage(t)
	settings, err := store.LoadSettings()
	require.NoError(t, err)
	before, err := store.root.ReadFile(settingsFileName)
	require.NoError(t, err)
	settings.Theme = model.ThemeDark
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	defer lock.Close()

	require.ErrorIs(t, store.StoreSettings(settings), ErrStorageBusy)
	after, err := store.root.ReadFile(settingsFileName)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestLoadSettingsRejectsDeviceNameInitializationDuringStorageLockContention(t *testing.T) {
	store := newTestFileStorage(t)
	settings := model.NewDefaultSettings()
	require.NoError(t, store.StoreSettings(settings))
	before, err := store.root.ReadFile(settingsFileName)
	require.NoError(t, err)
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	defer lock.Close()

	_, err = store.LoadSettings()
	require.ErrorIs(t, err, ErrStorageBusy)
	after, err := store.root.ReadFile(settingsFileName)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestLoadInitializedSettingsDuringStorageLockContention(t *testing.T) {
	store := newTestFileStorage(t)
	settings, err := store.LoadSettings()
	require.NoError(t, err)
	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	defer lock.Close()

	loaded, err := store.LoadSettings()
	require.NoError(t, err)
	require.Equal(t, settings.DeviceName, loaded.DeviceName)
}

func TestReadSettingsUsesDefaultsWithoutCreatingFile(t *testing.T) {
	store := newTestFileStorage(t)
	settings, err := store.ReadSettings()
	require.NoError(t, err)
	require.Equal(t, model.NewDefaultSettings(), settings)
	_, err = store.root.Open(settingsFileName)
	require.True(t, os.IsNotExist(err))
}

func TestReadSettingsDoesNotInitializeDeviceNameOrRewriteFile(t *testing.T) {
	store := newTestFileStorage(t)
	data := []byte(`{"modified":"2026-01-02T03:04:05Z","settings":{"theme":"dark","password":{"random":{"default_length":25,"default_format":0,"min_length":1,"max_length":2},"pin":{"default_length":99},"passphrase":{"default_length":0}}}}`)
	require.NoError(t, store.root.WriteFile(settingsFileName, data, 0600))
	settings, err := store.ReadSettings()
	require.NoError(t, err)
	require.Empty(t, settings.DeviceName)
	require.Equal(t, model.ThemeDark, settings.Theme)
	require.Equal(t, 25, settings.Password.Random.DefaultLength)
	require.Equal(t, paw.RandomPasswordDefaultFormat, settings.Password.Random.DefaultFormat)
	require.Equal(t, paw.PinPasswordDefaultLength, settings.Password.Pin.DefaultLength)
	require.Equal(t, paw.PassphrasePasswordDefaultLength, settings.Password.Passphrase.DefaultLength)
	after, err := store.root.ReadFile(settingsFileName)
	require.NoError(t, err)
	require.Equal(t, data, after)
}

func TestReadSettingsWorksDuringStorageLockContention(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(map[bool]string{false: "missing", true: "existing"}[existing], func(t *testing.T) {
			store := newTestFileStorage(t)
			settings := model.NewDefaultSettings()
			if existing {
				require.NoError(t, store.StoreSettings(settings))
			}
			lock, err := store.acquireStorageLock()
			require.NoError(t, err)
			defer lock.Close()

			loaded, err := store.ReadSettings()
			require.NoError(t, err)
			require.Equal(t, settings.Password, loaded.Password)
			require.Empty(t, loaded.DeviceName)
		})
	}
}

func TestReadSettingsPropagatesDecodeAndReadErrors(t *testing.T) {
	store := newTestFileStorage(t)
	require.NoError(t, store.root.WriteFile(settingsFileName, []byte(`{"settings":`), 0600))
	_, err := store.ReadSettings()
	require.Error(t, err)

	store = newTestFileStorage(t)
	require.NoError(t, store.root.Mkdir(settingsFileName, 0700))
	_, err = store.ReadSettings()
	require.Error(t, err)
}
