// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type additionalFieldsDisclosure struct {
	View     *fyne.Container
	content  *fyne.Container
	heading  *widget.Button
	header   *fyne.Container
	expanded bool
}

func newAdditionalFieldsDisclosure(fields *widget.Form, expanded bool) *additionalFieldsDisclosure {
	disclosure := &additionalFieldsDisclosure{
		View:     container.NewVBox(),
		content:  container.NewVBox(fields),
		heading:  widget.NewButtonWithIcon("Additional fields", theme.Icon(theme.IconNameArrowDropDown), nil),
		expanded: expanded,
	}
	background := canvas.NewRectangle(theme.Color(theme.ColorNameInputBackground))
	background.CornerRadius = theme.Size(theme.SizeNamePadding)
	disclosure.header = container.NewStack(background, disclosure.heading)
	disclosure.heading.Alignment = widget.ButtonAlignLeading
	disclosure.heading.Importance = widget.LowImportance
	disclosure.heading.OnTapped = disclosure.toggle
	disclosure.refresh()
	return disclosure
}

func (d *additionalFieldsDisclosure) toggle() {
	d.expanded = !d.expanded
	d.refresh()
}

func (d *additionalFieldsDisclosure) refresh() {
	icon := theme.Icon(theme.IconNameArrowDropDown)
	if d.expanded {
		icon = theme.Icon(theme.IconNameArrowDropUp)
		d.content.Show()
	} else {
		d.content.Hide()
	}
	d.heading.SetIcon(icon)
	d.View.Objects = []fyne.CanvasObject{d.header, d.content}
	d.View.Refresh()
}
