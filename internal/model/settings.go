// SPDX-FileCopyrightText: 2024-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"time"

	"go.lucor.dev/paw/internal/paw"
)

const (
	// FaviconDownloaderDisabledDefault keeps favicon downloads opt-in.
	FaviconDownloaderDisabledDefault = true
	ThemeSystem                      = "system"
	ThemeLight                       = "light"
	ThemeDark                        = "dark"
	StartupVaultLastUsed             = "last_used"
	StartupVaultChooseAtStartup      = "choose_at_startup"
	DefaultTheme                     = ThemeSystem
	DefaultStartupVault              = StartupVaultLastUsed
	AutoLockNever                    = "never"
	AutoLockOneMinute                = "1m"
	AutoLockFiveMinutes              = "5m"
	AutoLockTenMinutes               = "10m"
	AutoLockFifteenMinutes           = "15m"
	AutoLockThirtyMinutes            = "30m"
	AutoLockOneHour                  = "1h"
	AutoLockTwoHours                 = "2h"
	AutoLockFourHours                = "4h"
	AutoLockEightHours               = "8h"
	AutoLockOneDay                   = "24h"
)

// AutoLockDuration converts an AutoLock setting key to its timeout.
func AutoLockDuration(key string) (time.Duration, bool) {
	switch key {
	case AutoLockOneMinute:
		return time.Minute, true
	case AutoLockFiveMinutes:
		return 5 * time.Minute, true
	case AutoLockTenMinutes:
		return 10 * time.Minute, true
	case AutoLockFifteenMinutes:
		return 15 * time.Minute, true
	case AutoLockThirtyMinutes:
		return 30 * time.Minute, true
	case AutoLockOneHour:
		return time.Hour, true
	case AutoLockTwoHours:
		return 2 * time.Hour, true
	case AutoLockFourHours:
		return 4 * time.Hour, true
	case AutoLockEightHours:
		return 8 * time.Hour, true
	case AutoLockOneDay:
		return 24 * time.Hour, true
	default:
		return 0, false
	}
}

// NewDefaultSettings returns the settings for a new profile.
func NewDefaultSettings() *Settings {
	return &Settings{
		Theme:        DefaultTheme,
		StartupVault: DefaultStartupVault,
		AutoLock:     AutoLockFiveMinutes,
		FaviconDownloader: FaviconDownloaderSettings{
			Disabled: FaviconDownloaderDisabledDefault,
		},
		Password: PasswordGeneratorSettings{
			Passphrase: PassphrasePasswordSettings{
				DefaultLength: paw.PassphrasePasswordDefaultLength,
			},
			Pin: PinPasswordSettings{
				DefaultLength: paw.PinPasswordDefaultLength,
			},
			Random: RandomPasswordSettings{
				DefaultLength: paw.RandomPasswordDefaultLength,
				DefaultFormat: paw.RandomPasswordDefaultFormat,
			},
		},
	}
}

type Settings struct {
	DeviceName                string                    `json:"deviceName,omitempty"`
	Theme                     string                    `json:"theme,omitempty"`
	StartupVault              string                    `json:"startup_vault,omitempty"`
	AutoLock                  string                    `json:"auto_lock,omitempty"`
	LastVaultID               string                    `json:"last_vault_id,omitempty"`
	FaviconDownloader         FaviconDownloaderSettings `json:"favicon_downloader,omitempty"`
	Password                  PasswordGeneratorSettings `json:"password,omitempty"`
	PasswordEstimatorDisabled bool                      `json:"password_estimator_disabled,omitempty"`
}

// FaviconDownloaderSettings configures automatic favicon downloads.
// FaviconDownloader tool is opt-out, hence the default value is false.
type FaviconDownloaderSettings struct {
	Disabled bool `json:"disabled,omitempty"` // Disabled is true if the favicon downloader is disabled.
}

type PasswordGeneratorSettings struct {
	Passphrase PassphrasePasswordSettings `json:"passphrase,omitempty"`
	Pin        PinPasswordSettings        `json:"pin,omitempty"`
	Random     RandomPasswordSettings     `json:"random,omitempty"`
}

type PassphrasePasswordSettings struct {
	DefaultLength int `json:"default_length,omitempty"`
}

type PinPasswordSettings struct {
	DefaultLength int `json:"default_length,omitempty"`
}
type RandomPasswordSettings struct {
	DefaultLength int        `json:"default_length,omitempty"`
	DefaultFormat paw.Format `json:"default_format,omitempty"`
}

// NormalizePasswordGeneratorDefaults fills invalid application defaults from the factory settings.
func NormalizePasswordGeneratorDefaults(settings *Settings) {
	if settings.Password.Random.DefaultFormat == 0 {
		settings.Password.Random.DefaultFormat = paw.RandomPasswordDefaultFormat
	}
	if settings.Password.Random.DefaultLength < paw.RandomPasswordMinLength || settings.Password.Random.DefaultLength > paw.RandomPasswordMaxLength {
		settings.Password.Random.DefaultLength = paw.RandomPasswordDefaultLength
	}
	if settings.Password.Pin.DefaultLength < paw.PinPasswordMinLength || settings.Password.Pin.DefaultLength > paw.PinPasswordMaxLength {
		settings.Password.Pin.DefaultLength = paw.PinPasswordDefaultLength
	}
	if settings.Password.Passphrase.DefaultLength < paw.PassphrasePasswordMinLength || settings.Password.Passphrase.DefaultLength > paw.PassphrasePasswordMaxLength {
		settings.Password.Passphrase.DefaultLength = paw.PassphrasePasswordDefaultLength
	}
}
