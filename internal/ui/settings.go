// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"fyne.io/fyne/v2"
	"go.lucor.dev/paw/internal/model"
)

// makeSettingsView builds application settings with a return to the existing main view.
func (a *app) makeSettingsView() fyne.CanvasObject {
	if a.settings == nil {
		a.settings = model.NewDefaultSettings()
	}
	view := NewSettingsView(a.settings, a.storage, a.win)
	view.configureAutoLock = a.configureAutoLock
	a.connectAboutNavigation(view)
	// back restores the current screen and resumes any deferred biometric availability check.
	back := func() {
		if a.vault != nil {
			a.refreshCurrentView()
		}
		a.win.SetContent(a.main)
		a.resumeVaultUnlock()
	}
	view.BackButton.OnTapped = back
	return view.View
}

func (a *app) passwordEstimatorDisabled() bool {
	return a.settings != nil && a.settings.PasswordEstimatorDisabled
}

func (a *app) connectAboutNavigation(view *SettingsView) {
	view.openAbout = func() { a.showAboutPawView(view.View) }
}
