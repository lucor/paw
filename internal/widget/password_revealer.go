// SPDX-FileCopyrightText: 2023-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package widget contains reusable Fyne widgets used by Paw.
package widget

import (
	"strings"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	fynewidget "fyne.io/fyne/v2/widget"
)

type passwordRevealer struct {
	fynewidget.BaseWidget

	button     *fynewidget.Button
	label      *fynewidget.Label
	password   string
	obfuscated string
	revealed   bool
}

func NewPasswordRevealer(password string) fyne.Widget {
	obfuscated := strings.Repeat("*", utf8.RuneCountInString(password))
	pr := &passwordRevealer{
		button:     fynewidget.NewButtonWithIcon("", theme.VisibilityOffIcon(), func() {}),
		label:      fynewidget.NewLabel(obfuscated),
		password:   password,
		obfuscated: obfuscated,
	}
	pr.button.OnTapped = pr.reveal
	pr.ExtendBaseWidget(pr)
	return pr
}

func (r *passwordRevealer) CreateRenderer() fyne.WidgetRenderer {
	return fynewidget.NewSimpleRenderer(container.NewBorder(nil, nil, nil, r.button, container.NewHScroll(r.label)))
}

func (r *passwordRevealer) Tapped(*fyne.PointEvent) {
	r.reveal()
}

func (r *passwordRevealer) reveal() {
	r.revealed = !r.revealed
	if r.revealed {
		r.button.SetIcon(theme.VisibilityIcon())
		r.label.SetText(r.password)
		return
	}
	r.button.SetIcon(theme.VisibilityOffIcon())
	r.label.SetText(r.obfuscated)
}
