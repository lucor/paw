// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/cxf"
)

type apiKeyAdditionalDisclosure struct {
	View     *fyne.Container
	content  *fyne.Container
	heading  *widget.Button
	header   *fyne.Container
	expanded bool
}

func newAPIKeyAdditionalDisclosure(fields *widget.Form, expanded bool) *apiKeyAdditionalDisclosure {
	disclosure := &apiKeyAdditionalDisclosure{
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

func (d *apiKeyAdditionalDisclosure) toggle() {
	d.expanded = !d.expanded
	d.refresh()
}

func (d *apiKeyAdditionalDisclosure) refresh() {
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

func hasAPIKeyAdditionalFields(credential cxf.APIKey) bool {
	return editableValue(credential.Username) != "" ||
		editableValue(credential.KeyType) != "" ||
		editableValue(credential.URL) != "" ||
		editableValue(credential.ValidFrom) != "" ||
		editableValue(credential.ExpiryDate) != ""
}
