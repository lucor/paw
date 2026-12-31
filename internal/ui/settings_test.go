// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

func TestOnlinePairedDeviceUsesAdvertisedName(t *testing.T) {
	device := syncConnectDevice{
		Name:    "Previous name",
		Online:  true,
		Trusted: true,
	}
	device.Peer.Name = "Current name"
	require.Equal(t, "Current name", syncConnectDeviceName(device))
	device.Online = false
	require.Equal(t, "Previous name", syncConnectDeviceName(device))
}

// TestSettingsViewEditsAndPersistsSettings checks that edits survive a reload.
func TestSettingsViewEditsAndPersistsSettings(t *testing.T) {
	driver := test.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Settings")
	t.Cleanup(window.Close)
	settings := model.NewDefaultSettings()
	settings.DeviceName = "Initial device"
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	view := NewSettingsView(settings, store, window)
	window.SetContent(view.View)
	window.Resize(fyne.NewSize(430, 926))

	var checks []*widget.Check
	var deviceName *widget.Entry
	var selects []*widget.Select
	var steppers []*widget.Button
	for _, object := range test.LaidOutObjects(view.View) {
		switch object := object.(type) {
		case *widget.Check:
			checks = append(checks, object)
		case *widget.Entry:
			deviceName = object
		case *widget.Select:
			selects = append(selects, object)
		case *widget.Button:
			if object.Icon == icons.Plus {
				steppers = append(steppers, object)
			}
		}
	}
	require.Len(t, checks, 2)
	estimator, favicon := checks[0], checks[1]
	require.True(t, estimator.Checked)
	require.NotNil(t, deviceName)
	require.Equal(t, "Initial device", deviceName.Text)
	deviceName.SetText("My device")
	require.Equal(t, "My device", settings.DeviceName)
	deviceName.SetText("   ")
	require.Error(t, deviceName.Validate())
	require.Equal(t, "My device", settings.DeviceName)
	deviceName.SetText(strings.Repeat("x", 201))
	require.Error(t, deviceName.Validate())
	require.Equal(t, "My device", settings.DeviceName)
	require.Len(t, selects, 3)
	require.Len(t, steppers, 3)
	require.NotNil(t, view.BackButton)

	require.False(t, favicon.Checked)
	test.Tap(favicon)
	require.False(t, settings.FaviconDownloader.Disabled)
	test.Tap(estimator)
	require.True(t, settings.PasswordEstimatorDisabled)
	for _, selectWidget := range selects {
		if len(selectWidget.Options) == 2 {
			selectWidget.SetSelected(startupVaultChooseLabel)
		}
	}
	test.Tap(steppers[0])
	require.Equal(t, model.StartupVaultChooseAtStartup, settings.StartupVault)
	require.Equal(t, paw.PassphrasePasswordDefaultLength+1, settings.Password.Passphrase.DefaultLength)
	persisted, err := store.LoadSettings()
	require.NoError(t, err)
	require.Equal(t, settings, persisted)
	require.True(t, persisted.PasswordEstimatorDisabled)
	application := &app{
		win:      window,
		storage:  store,
		settings: persisted,
	}
	application.showSettingsView()
	var reloadedChecks []*widget.Check
	for _, object := range test.LaidOutObjects(window.Content()) {
		if check, ok := object.(*widget.Check); ok {
			reloadedChecks = append(reloadedChecks, check)
		}
	}
	require.Len(t, reloadedChecks, 2)
	require.True(t, reloadedChecks[1].Checked)
	window.SetContent(view.View)
	test.Tap(estimator)
	persisted, err = store.LoadSettings()
	require.NoError(t, err)
	require.False(t, persisted.PasswordEstimatorDisabled)
	test.Tap(favicon)
	persisted, err = store.LoadSettings()
	require.NoError(t, err)
	require.True(t, persisted.FaviconDownloader.Disabled)

	texts := auditTexts(view.View)
	require.Contains(t, texts, "Settings")
	require.Contains(t, texts, "Estimate password strength")
	require.Contains(t, texts, "Check passwords for common words and patterns.")
	require.Contains(t, texts, "Download favicons")
	require.Contains(t, texts, "Download website icons automatically")
	require.NotContains(t, texts, "TOTP defaults")
	require.NotContains(t, texts, "Algorithm")
	require.NotContains(t, texts, "Interval")
}

func TestSettingsPasswordLengthSteppersUseSharedMaximums(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	settings := model.NewDefaultSettings()
	settings.Password.Passphrase.DefaultLength = paw.PassphrasePasswordMaxLength
	settings.Password.Pin.DefaultLength = paw.PinPasswordMaxLength
	settings.Password.Random.DefaultLength = paw.RandomPasswordMaxLength
	window := app.NewWindow("Settings")
	t.Cleanup(window.Close)
	view := NewSettingsView(settings, nil, window)
	window.SetContent(view.View)
	var plusButtons []*widget.Button
	for _, object := range test.LaidOutObjects(view.View) {
		if button, ok := object.(*widget.Button); ok && button.Icon == icons.Plus {
			plusButtons = append(plusButtons, button)
		}
	}
	require.Len(t, plusButtons, 3)
	for _, button := range plusButtons {
		require.True(t, button.Disabled())
	}
}

// TestSettingsPersistenceFailureRestoresControlsAndDefersSideEffects checks rollback after a failed save.
func TestSettingsPersistenceFailureRestoresControlsAndDefersSideEffects(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	installPawTheme(model.ThemeLight)
	settings := model.NewDefaultSettings()
	initialSettings := *settings
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, store.UpdateSettings(func(current *model.Settings) error {
		current.AutoLock = settings.AutoLock
		current.Theme = settings.Theme
		current.Password.Passphrase.DefaultLength = settings.Password.Passphrase.DefaultLength
		return nil
	}))
	window := app.NewWindow("Settings")
	t.Cleanup(window.Close)
	view := NewSettingsView(settings, store, window)
	window.SetContent(view.View)
	autoLockCalls := 0
	view.configureAutoLock = func(string) { autoLockCalls++ }
	var autoLock, startup, appearance *widget.Select
	var plus *widget.Button
	var checks []*widget.Check
	var deviceName *widget.Entry
	for _, object := range test.LaidOutObjects(view.View) {
		switch object := object.(type) {
		case *widget.Select:
			if len(object.Options) > 3 {
				autoLock = object
			} else if len(object.Options) == 3 {
				appearance = object
			} else if len(object.Options) == 2 {
				startup = object
			}
		case *widget.Button:
			if object.Icon == icons.Plus && plus == nil {
				plus = object
			}
		case *widget.Check:
			checks = append(checks, object)
		case *widget.Entry:
			deviceName = object
		}
	}
	require.NotNil(t, autoLock)
	require.NotNil(t, appearance)
	require.NotNil(t, startup)
	require.NotNil(t, plus)
	require.Len(t, checks, 2)
	require.NotNil(t, deviceName)
	previousForeground := app.Settings().Theme().Color(theme.ColorNameForeground, theme.VariantLight)
	require.NoError(t, os.WriteFile(filepath.Join(store.Root(), "paw.json"), []byte(`{"settings":`), 0600))
	for _, option := range autoLock.Options {
		if option != autoLock.Selected {
			autoLock.SetSelected(option)
			break
		}
	}
	appearance.SetSelected(settingsThemeDarkLabel)
	startup.SetSelected(startupVaultChooseLabel)
	test.Tap(plus)
	deviceName.SetText("Changed device")
	test.Tap(checks[0])
	test.Tap(checks[1])
	require.Equal(t, initialSettings, *view.settings)
	require.Equal(t, 0, autoLockCalls)
	require.Equal(t, settingsThemeSystemLabel, appearance.Selected)
	require.Equal(t, settings.AutoLock, autoLockKey(autoLock.Selected))
	require.Equal(t, startupVaultLastUsedLabel, startup.Selected)
	require.Empty(t, deviceName.Text)
	require.True(t, checks[0].Checked)
	require.False(t, checks[1].Checked)
	require.Equal(t, previousForeground, app.Settings().Theme().Color(theme.ColorNameForeground, theme.VariantLight))
	require.Equal(t, strconv.Itoa(settings.Password.Passphrase.DefaultLength), stepperValueLabel(view.View, plus).Text)
}

func TestNumericStepperRejectsValueAndRestoresButtons(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	for _, testCase := range []struct {
		name      string
		value     int
		icon      fyne.Resource
		candidate int
	}{
		{name: "rejected minimum", value: 2, icon: icons.Minus, candidate: 1},
		{name: "rejected maximum", value: 9, icon: icons.Plus, candidate: 10},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			value := testCase.value
			calls := 0
			stepper := newNumericStepper(&value, 1, 10, 1, func(candidate int) bool {
				calls++
				require.Equal(t, testCase.candidate, candidate)
				return false
			})
			var button *widget.Button
			for _, object := range test.LaidOutObjects(stepper) {
				candidate, ok := object.(*widget.Button)
				if ok && candidate.Icon == testCase.icon {
					button = candidate
				}
			}
			require.NotNil(t, button)
			test.Tap(button)
			require.Equal(t, 1, calls)
			require.Equal(t, testCase.value, value)
			require.Equal(t, strconv.Itoa(testCase.value), stepperValueLabel(stepper, button).Text)
			for _, object := range test.LaidOutObjects(stepper) {
				if candidate, ok := object.(*widget.Button); ok && candidate.Icon == icons.Minus {
					require.False(t, candidate.Disabled())
				}
				if candidate, ok := object.(*widget.Button); ok && candidate.Icon == icons.Plus {
					require.False(t, candidate.Disabled())
				}
			}
		})
	}
}

func stepperValueLabel(root fyne.CanvasObject, button *widget.Button) *widget.Label {
	var containsButton func(fyne.CanvasObject) bool
	containsButton = func(object fyne.CanvasObject) bool {
		if object == button {
			return true
		}
		for _, child := range stepperChildren(object) {
			if containsButton(child) {
				return true
			}
		}
		return false
	}
	var findText func(fyne.CanvasObject) *widget.Label
	findText = func(object fyne.CanvasObject) *widget.Label {
		if label, ok := object.(*widget.Label); ok {
			return label
		}
		for _, child := range stepperChildren(object) {
			if label := findText(child); label != nil {
				return label
			}
		}
		return nil
	}
	var find func(fyne.CanvasObject) *widget.Label
	find = func(object fyne.CanvasObject) *widget.Label {
		group, ok := object.(*fyne.Container)
		if !ok {
			for _, child := range stepperChildren(object) {
				if label := find(child); label != nil {
					return label
				}
			}
			return nil
		}
		for _, child := range group.Objects {
			if label := find(child); label != nil {
				return label
			}
		}
		if len(group.Objects) == 3 && containsButton(group) {
			return findText(group.Objects[1])
		}
		return nil
	}
	return find(root)
}

func stepperChildren(object fyne.CanvasObject) []fyne.CanvasObject {
	switch object := object.(type) {
	case *fyne.Container:
		return object.Objects
	case *container.Scroll:
		return []fyne.CanvasObject{object.Content}
	default:
		return nil
	}
}

func TestSettingsViewPersistsStableSelectionKeys(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	settings := model.NewDefaultSettings()
	require.Equal(t, model.DefaultTheme, settings.Theme)
	require.Equal(t, model.DefaultStartupVault, settings.StartupVault)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	window := app.NewWindow("Settings")
	t.Cleanup(window.Close)
	view := NewSettingsView(settings, store, window)

	var selects []*widget.Select
	for _, object := range test.LaidOutObjects(view.View) {
		if selectWidget, ok := object.(*widget.Select); ok {
			selects = append(selects, selectWidget)
		}
	}
	require.Len(t, selects, 3)

	var startup, appearance *widget.Select
	for _, selectWidget := range selects {
		switch selectWidget.Selected {
		case startupVaultLastUsedLabel:
			startup = selectWidget
		case settingsThemeSystemLabel:
			appearance = selectWidget
		}
	}
	require.NotNil(t, startup)
	require.NotNil(t, appearance)
	startup.SetSelected(startupVaultChooseLabel)
	appearance.SetSelected(settingsThemeDarkLabel)
	require.Equal(t, model.StartupVaultChooseAtStartup, settings.StartupVault)
	require.Equal(t, model.ThemeDark, settings.Theme)
	persisted, err := store.ReadSettings()
	require.NoError(t, err)
	require.Equal(t, model.StartupVaultChooseAtStartup, persisted.StartupVault)
	require.Equal(t, model.ThemeDark, persisted.Theme)
}

// TestSettingsViewPersistsCanonicalAutoLockKey checks the displayed default and the stored key.
func TestSettingsViewPersistsCanonicalAutoLockKey(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	settings := model.NewDefaultSettings()
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	window := app.NewWindow("Settings")
	t.Cleanup(window.Close)
	view := NewSettingsView(settings, store, window)
	autoLockUpdates := 0
	view.configureAutoLock = func(value string) {
		autoLockUpdates++
		require.Equal(t, model.AutoLockOneMinute, value)
	}

	var autoLock *widget.Select
	for _, object := range test.LaidOutObjects(view.View) {
		selectWidget, ok := object.(*widget.Select)
		if ok && len(selectWidget.Options) == len(autoLockChoices) {
			autoLock = selectWidget
			break
		}
	}
	require.NotNil(t, autoLock)
	require.Equal(t, "5 minutes", autoLock.Selected)
	autoLock.SetSelected("1 minute")
	require.Equal(t, model.AutoLockOneMinute, settings.AutoLock)
	require.Equal(t, 1, autoLockUpdates)
}

func TestSettingsTypographyFollowsSelectedTheme(t *testing.T) {
	app := test.NewApp()
	t.Cleanup(app.Quit)
	installPawTheme(model.ThemeLight)
	window := app.NewWindow("Settings")
	t.Cleanup(window.Close)
	settings := model.NewDefaultSettings()
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	view := NewSettingsView(settings, store, window)
	window.SetContent(view.View)
	window.Resize(fyne.NewSize(430, 926))
	window.Show()

	var appearance *widget.Select
	for _, object := range test.LaidOutObjects(view.View) {
		selectWidget, ok := object.(*widget.Select)
		if ok && len(selectWidget.Options) == 3 && selectWidget.Options[0] == settingsThemeSystemLabel {
			appearance = selectWidget
			break
		}
	}
	require.NotNil(t, appearance)

	findRenderedLabel := func(label string) *canvas.Text {
		for _, object := range test.LaidOutObjects(view.View) {
			if text, ok := object.(*canvas.Text); ok && text.Text == label {
				return text
			}
		}
		return nil
	}
	labels := []string{"Settings", "General", "Startup vault", "Download website icons automatically"}
	for _, selection := range []string{settingsThemeSystemLabel, settingsThemeDarkLabel, settingsThemeLightLabel} {
		appearance.SetSelected(selection)
		want := app.Settings().Theme().Color(theme.ColorNameForeground, app.Settings().ThemeVariant())
		for _, label := range labels {
			text := findRenderedLabel(label)
			require.NotNil(t, text, label)
			require.Equal(t, want, text.Color, selection+": "+label)
		}
	}
}
