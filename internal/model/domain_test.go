// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	json "encoding/json/v2"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/paw"
)

// TestItemTypeCompatibility protects stored category values during package moves.
func TestItemTypeCompatibility(t *testing.T) {
	for _, test := range []struct {
		kind  ItemType
		value int
		name  string
	}{
		{NoteItemType, 2, "note"},
		{PasswordItemType, 4, "password"},
		{LoginItemType, 8, "login"},
		{SSHKeyItemType, 16, "ssh_key"},
		{APIKeyItemType, 32, "api_key"},
		{CreditCardItemType, 64, "credit_card"},
		{WiFiItemType, 128, "wifi"},
	} {
		require.Equal(t, test.value, int(test.kind))
		kind, err := ItemTypeFromString(test.name)
		require.NoError(t, err)
		require.Equal(t, test.kind, kind)
		require.Equal(t, test.name, kind.String())
	}
	_, err := ItemTypeFromString("metadata")
	require.Error(t, err)
}

func TestAutoLockDuration(t *testing.T) {
	for _, tc := range []struct {
		key     string
		want    time.Duration
		enabled bool
	}{
		{key: AutoLockNever},
		{key: AutoLockOneMinute, want: time.Minute, enabled: true},
		{key: AutoLockFiveMinutes, want: 5 * time.Minute, enabled: true},
		{key: AutoLockTenMinutes, want: 10 * time.Minute, enabled: true},
		{key: AutoLockFifteenMinutes, want: 15 * time.Minute, enabled: true},
		{key: AutoLockThirtyMinutes, want: 30 * time.Minute, enabled: true},
		{key: AutoLockOneHour, want: time.Hour, enabled: true},
		{key: AutoLockTwoHours, want: 2 * time.Hour, enabled: true},
		{key: AutoLockFourHours, want: 4 * time.Hour, enabled: true},
		{key: AutoLockEightHours, want: 8 * time.Hour, enabled: true},
		{key: AutoLockOneDay, want: 24 * time.Hour, enabled: true},
		{key: "unsupported"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			got, enabled := AutoLockDuration(tc.key)
			require.Equal(t, tc.want, got)
			require.Equal(t, tc.enabled, enabled)
		})
	}
}

func TestItemTypeIsZero(t *testing.T) {
	for _, test := range []struct {
		itemType ItemType
		want     bool
	}{
		{itemType: NoteItemType},
		{itemType: PasswordItemType},
		{itemType: LoginItemType},
		{itemType: SSHKeyItemType},
		{itemType: APIKeyItemType},
		{itemType: CreditCardItemType},
		{itemType: WiFiItemType},
		{itemType: 0, want: true},
		{itemType: 1, want: true},
	} {
		require.Equal(t, test.want, test.itemType.IsZero())
	}
}

// TestSettingsCompatibility checks saved settings and defaults for new profiles.
func TestSettingsCompatibility(t *testing.T) {
	var settings Settings
	require.NoError(t, json.Unmarshal([]byte(`{"theme":"dark","auto_lock":"1m","password":{"random":{"default_length":27,"default_format":15}}}`), &settings))
	require.Equal(t, ThemeDark, settings.Theme)
	require.Equal(t, AutoLockOneMinute, settings.AutoLock)
	require.Equal(t, 27, settings.Password.Random.DefaultLength)
	data, err := json.Marshal(&settings, json.Deterministic(true))
	require.NoError(t, err)
	var restored Settings
	require.NoError(t, json.Unmarshal(data, &restored))
	require.Equal(t, settings, restored)
	defaults := NewDefaultSettings()
	require.Equal(t, AutoLockFiveMinutes, defaults.AutoLock)
	require.True(t, defaults.FaviconDownloader.Disabled)
	require.Equal(t, paw.RandomPasswordDefaultLength, defaults.Password.Random.DefaultLength)
}

func TestNormalizePasswordGeneratorDefaults(t *testing.T) {
	settings := &Settings{Password: PasswordGeneratorSettings{
		Random: RandomPasswordSettings{DefaultLength: paw.RandomPasswordDefaultLength},
	}}
	NormalizePasswordGeneratorDefaults(settings)
	require.Equal(t, paw.RandomPasswordDefaultFormat, settings.Password.Random.DefaultFormat)
}

func TestVaultCatalogLookup(t *testing.T) {
	vaults := []VaultInfo{
		{ID: "first", Name: "Personal"},
		{ID: "second", Name: "Work"},
		{ID: "third", Name: "PERSONAL"},
	}
	cases := []struct {
		name  string
		ref   string
		want  VaultInfo
		found bool
	}{
		{name: "exact name", ref: "Personal", want: vaults[0], found: true},
		{name: "exact name with different case", ref: "PERSONAL", want: vaults[2], found: true},
		{name: "case sensitive name", ref: "personal"},
		{name: "ID", ref: "second", want: vaults[1], found: true},
		{name: "missing", ref: "missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info, err := FindVaultInfo(vaults, tc.ref)
			if !tc.found {
				require.ErrorContains(t, err, "does not exist")
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, info)
		})
	}
}

func TestNormalizeVaultAppearance(t *testing.T) {
	require.Equal(t, DefaultVaultAppearance(), NormalizeVaultAppearance(VaultAppearance{Icon: "invalid", Color: "invalid"}))
}
