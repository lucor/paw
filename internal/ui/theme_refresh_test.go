// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/model"
)

func BenchmarkVaultItemListRefresh(b *testing.B) {
	app := fynetest.NewApp()
	b.Cleanup(app.Quit)
	var list *widget.List
	fyne.DoAndWait(func() {
		installPawTheme(model.ThemeLight)
		window := app.NewWindow("Vault")
		b.Cleanup(func() { fyne.DoAndWait(window.Close) })
		view := NewEntryList(entryListFixture())
		window.SetContent(view)
		window.Resize(fyne.NewSize(440, 650))
		window.Show()
		for _, object := range renderedObjects(view) {
			if candidate, ok := object.(*widget.List); ok {
				list = candidate
				break
			}
		}
	})
	if list == nil {
		b.Fatal("vault item list is missing")
	}
	b.ReportAllocs()
	fyne.DoAndWait(func() {
		for b.Loop() {
			list.Refresh()
		}
	})
}

// renderedObjects reads the current renderers without rebuilding lists or theme scopes.
func renderedObjects(object fyne.CanvasObject) []fyne.CanvasObject {
	if !object.Visible() {
		return nil
	}
	objects := []fyne.CanvasObject{object}
	var children []fyne.CanvasObject
	switch object := object.(type) {
	case *fyne.Container:
		children = object.Objects
	case fyne.Widget:
		children = fynetest.WidgetRenderer(object).Objects()
	}
	for _, child := range children {
		objects = append(objects, renderedObjects(child)...)
	}
	return objects
}
