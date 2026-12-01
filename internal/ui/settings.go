// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"fyne.io/fyne/v2"
	"go.lucor.dev/paw/internal/model"
)

func (a *app) makeSettingsView() fyne.CanvasObject {
	if a.state == nil {
		a.state = &model.AppState{Settings: model.NewDefaultSettings()}
	}
	view := NewSettingsView(a.state, a.storage, a.win)
	view.configureAutoLock = a.configureAutoLock
	a.connectAboutNavigation(view)
	view.BackButton.OnTapped = func() {
		if a.vault != nil {
			a.refreshCurrentView()
		}
		a.win.SetContent(a.main)
	}
	return view.View
}

func (a *app) passwordEstimatorDisabled() bool {
	return a.state != nil && a.state.Settings != nil && a.state.Settings.PasswordEstimatorDisabled
}

func (a *app) connectAboutNavigation(view *SettingsView) {
	view.openAbout = func() { a.showAboutPawView(view.View) }
}
