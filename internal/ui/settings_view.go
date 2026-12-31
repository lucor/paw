// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/devicename"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

const (
	settingsThemeSystemLabel    = "System"
	settingsThemeLightLabel     = "Light"
	settingsThemeDarkLabel      = "Dark"
	startupVaultLastUsedLabel   = "Last used"
	startupVaultChooseLabel     = "Choose at startup"
	settingsAutoLockNever       = "Never"
	settingsAutoLockDescription = "Lock vaults after Paw is in the background"
)

// SettingsView displays the application's immediately saved settings.
type SettingsView struct {
	View              fyne.CanvasObject
	section           fyne.CanvasObject
	BackButton        *iconButton
	settings          *model.Settings
	storage           *storage.FileStorage
	window            fyne.Window
	configureAutoLock func(string)
	openAbout         func()
}

// NewSettingsView builds the application's Settings view.
func NewSettingsView(settings *model.Settings, store *storage.FileStorage, window fyne.Window) *SettingsView {
	if settings == nil {
		settings = model.NewDefaultSettings()
	}
	e := &SettingsView{settings: settings, storage: store, window: window}
	e.BackButton = newIconButton("Back", icons.Back, nil)
	e.BackButton.Importance = widget.LowImportance
	p := settings
	updating := false
	deviceName := widget.NewEntry()
	deviceName.SetText(p.DeviceName)
	deviceName.Validator = devicename.Validate
	deviceName.OnChanged = func(value string) {
		if updating {
			return
		}
		if devicename.Validate(value) != nil {
			return
		}
		previous := p.DeviceName
		next := strings.TrimSpace(value)
		if e.save(func(settings *model.Settings) { settings.DeviceName = next }) {
			return
		}
		updating = true
		deviceName.SetText(previous)
		updating = false
	}
	autoLock := widget.NewSelect(autoLockLabels(), nil)
	autoLock.Selected = autoLockLabel(p.AutoLock)
	autoLock.OnChanged = func(label string) {
		if updating {
			return
		}
		previous := p.AutoLock
		next := autoLockKey(label)
		if !e.save(func(settings *model.Settings) { settings.AutoLock = next }) {
			updating = true
			autoLock.SetSelected(autoLockLabel(previous))
			updating = false
			return
		}
		if e.configureAutoLock != nil {
			e.configureAutoLock(next)
		}
	}
	startup := widget.NewSelect([]string{startupVaultLastUsedLabel, startupVaultChooseLabel}, nil)
	startup.Selected = startupVaultLabel(p.StartupVault)
	startup.OnChanged = func(value string) {
		if updating {
			return
		}
		next := model.StartupVaultLastUsed
		if value == startupVaultChooseLabel {
			next = model.StartupVaultChooseAtStartup
		}
		previous := p.StartupVault
		if !e.save(func(settings *model.Settings) { settings.StartupVault = next }) {
			updating = true
			startup.SetSelected(startupVaultLabel(previous))
			updating = false
		}
	}
	appearance := widget.NewSelect([]string{settingsThemeSystemLabel, settingsThemeLightLabel, settingsThemeDarkLabel}, nil)
	appearance.Selected = themeLabel(p.Theme)
	appearance.OnChanged = func(value string) {
		if updating {
			return
		}
		next := model.ThemeSystem
		switch value {
		case settingsThemeLightLabel:
			next = model.ThemeLight
		case settingsThemeDarkLabel:
			next = model.ThemeDark
		}
		previous := p.Theme
		if !e.save(func(settings *model.Settings) { settings.Theme = next }) {
			updating = true
			appearance.SetSelected(themeLabel(previous))
			updating = false
			return
		}
		applySettingsTheme(next)
	}
	favicon := widget.NewCheck("", nil)
	favicon.Checked = !p.FaviconDownloader.Disabled
	favicon.OnChanged = func(enabled bool) {
		if updating {
			return
		}
		previous := !p.FaviconDownloader.Disabled
		if !e.save(func(settings *model.Settings) { settings.FaviconDownloader.Disabled = !enabled }) {
			updating = true
			favicon.SetChecked(previous)
			updating = false
		}
	}
	estimator := widget.NewCheck("", nil)
	estimator.Checked = !p.PasswordEstimatorDisabled
	estimator.OnChanged = func(enabled bool) {
		if updating {
			return
		}
		previous := !p.PasswordEstimatorDisabled
		if !e.save(func(settings *model.Settings) { settings.PasswordEstimatorDisabled = !enabled }) {
			updating = true
			estimator.SetChecked(previous)
			updating = false
		}
	}
	about := newNavigationRow(aboutPageTitle, navigationRowIcon(icons.Info), func() {
		if e.openAbout != nil {
			e.openAbout()
		}
	})
	content := container.NewVBox(
		settingsSection("Security",
			settingsRow("Auto-lock", settingsAutoLockDescription, icons.Timer, autoLock),
			settingsRow("Estimate password strength", "Check passwords for common words and patterns.", icons.Password, estimator)),
		settingsSection("General",
			deviceNameRow(deviceName),
			settingsRow("Startup vault", "", icons.Play, startup),
			settingsRow("Download favicons", "Download website icons automatically", icons.Image, favicon)),
		settingsSection("Password generator",
			settingsRow("Passphrase", "Words", icons.WholeWord, e.stepper(
				&p.Password.Passphrase.DefaultLength,
				paw.PassphrasePasswordMinLength,
				paw.PassphrasePasswordMaxLength,
				1,
				func(settings *model.Settings, value int) { settings.Password.Passphrase.DefaultLength = value },
			)),
			settingsRow("PIN", "Digits", icons.Hash, e.stepper(
				&p.Password.Pin.DefaultLength,
				paw.PinPasswordMinLength,
				paw.PinPasswordMaxLength,
				1,
				func(settings *model.Settings, value int) { settings.Password.Pin.DefaultLength = value },
			)),
			settingsRow("Random password", "Characters", icons.Password, e.stepper(
				&p.Password.Random.DefaultLength,
				paw.RandomPasswordMinLength,
				paw.RandomPasswordMaxLength,
				1,
				func(settings *model.Settings, value int) { settings.Password.Random.DefaultLength = value },
			))),
		settingsSection("Appearance", settingsRow("Theme", "", icons.SunMoon, appearance)),
		settingsSection("About", about),
	)
	header := newPageHeader(e.BackButton, newText("Settings", titleStyle), nil)
	scroll := container.NewVScroll(content)
	e.section = container.NewBorder(header, nil, nil, nil, scroll)
	e.View = newSecondaryPage(header, nil, scroll)
	return e
}

func deviceNameRow(entry *widget.Entry) fyne.CanvasObject {
	return container.NewVBox(
		newText("Device name", itemTitleStyle),
		entry,
		newText("Used to identify this device when connecting to others.", captionStyle),
	)
}

func settingsSection(title string, rows ...fyne.CanvasObject) fyne.CanvasObject {
	heading := newText(title, sectionTitleStyle)
	objects := []fyne.CanvasObject{heading}
	objects = append(objects, rows...)
	return container.NewVBox(widget.NewSeparator(), container.New(layout.NewCustomPaddedVBoxLayout(theme.Size(theme.SizeNameInnerPadding)), objects...))
}

func installPawTheme(value string) {
	selected := newPawTheme()
	setPawThemeVariant(selected, value)
	fyne.CurrentApp().Settings().SetTheme(selected)
}

func applySettingsTheme(value string) {
	settings := fyne.CurrentApp().Settings()
	selected, ok := settings.Theme().(*pawTheme)
	if !ok {
		selected = newPawTheme()
	}
	setPawThemeVariant(selected, value)
	settings.SetTheme(selected)
}

func setPawThemeVariant(selected *pawTheme, value string) {
	if value == model.ThemeLight || value == settingsThemeLightLabel {
		selected.setVariant(theme.VariantLight, true)
		return
	}
	if value == model.ThemeDark || value == settingsThemeDarkLabel {
		selected.setVariant(theme.VariantDark, true)
		return
	}
	selected.setVariant(theme.VariantLight, false)
}

func (e *SettingsView) save(update func(*model.Settings)) bool {
	if e.storage == nil {
		return false
	}
	if err := e.storage.UpdateSettings(func(settings *model.Settings) error {
		update(settings)
		return nil
	}); err != nil {
		dialog.ShowError(err, e.window)
		return false
	}
	update(e.settings)
	return true
}

// settingsRow pairs a setting with its control in app and vault preferences.
func settingsRow(title, description string, icon fyne.Resource, control fyne.CanvasObject) fyne.CanvasObject {
	label := newText(title, itemTitleStyle)
	textContent := container.New(layout.NewCustomPaddedVBoxLayout(0), label)
	if description != "" {
		textContent.Add(newText(description, captionStyle))
	}
	text := container.NewThemeOverride(textContent, compactTextTheme{})
	leading := navigationRowIcon(icon)
	return container.NewBorder(nil, nil, leading, container.NewCenter(control), container.NewVBox(layout.NewSpacer(), text, layout.NewSpacer()))
}

func (e *SettingsView) stepper(value *int, min, max, step int, update func(*model.Settings, int)) fyne.CanvasObject {
	return newNumericStepper(value, min, max, step, func(next int) bool {
		return e.save(func(settings *model.Settings) { update(settings, next) })
	})
}

func startupVaultLabel(value string) string {
	if value == model.StartupVaultChooseAtStartup || value == startupVaultChooseLabel {
		return startupVaultChooseLabel
	}
	return startupVaultLastUsedLabel
}

func themeLabel(value string) string {
	switch value {
	case model.ThemeLight, settingsThemeLightLabel:
		return settingsThemeLightLabel
	case model.ThemeDark, settingsThemeDarkLabel:
		return settingsThemeDarkLabel
	default:
		return settingsThemeSystemLabel
	}
}
