// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

func navigationRowIcon(resource fyne.Resource) fyne.CanvasObject {
	iconSize := pawSize(pawSizeNameListIcon)
	frameSize := pawSize(pawSizeNameListIconFrame)
	areaSize := pawSize(pawSizeNameListIconArea)
	if favicon, _ := resource.(*model.Favicon); favicon.HasData() {
		preview := newIconPreviewWithIconSize(favicon, iconSize)
		return container.NewGridWrap(fyne.NewSquareSize(areaSize), container.NewCenter(container.NewGridWrap(fyne.NewSquareSize(frameSize), preview)))
	}
	return container.NewGridWrap(fyne.NewSquareSize(areaSize), container.NewCenter(container.NewGridWrap(fyne.NewSquareSize(frameSize), container.NewCenter(container.NewGridWrap(fyne.NewSquareSize(iconSize), widget.NewIcon(resource))))))
}

// newNavigationRow creates a clickable row with one text line.
func newNavigationRow(title string, leading fyne.CanvasObject, tapped func()) *navigationRow {
	return newNavigationRowWithContent(title, nil, leading, icons.Next, tapped)
}

// newNavigationRowWithSubtitle adds an optional secondary line to the same layout.
func newNavigationRowWithSubtitle(title, subtitle string, leading fyne.CanvasObject, tapped func()) *navigationRow {
	secondary := newText(subtitle, captionStyle)
	if subtitle == "" {
		secondary.Hide()
	}
	return newNavigationRowWithContent(title, secondary, leading, icons.Next, tapped)
}

func newNavigationRowWithTrailingIcon(title string, leading fyne.CanvasObject, trailing fyne.Resource, tapped func()) fyne.CanvasObject {
	return newNavigationRowWithContent(title, nil, leading, trailing, tapped)
}

type navigationRow struct {
	widget.BaseWidget
	button    *widget.Button
	title     *widget.Label
	secondary fyne.CanvasObject
	text      *fyne.Container
	leading   *fyne.Container
	middle    *fyne.Container
	border    *fyne.Container
	content   *fyne.Container
}

// newNavigationRowWithContent reuses the row layout with a secondary component.
func newNavigationRowWithContent(title string, secondary, leading fyne.CanvasObject, trailing fyne.Resource, tapped func()) *navigationRow {
	row := &navigationRow{
		button:    widget.NewButton("", tapped),
		title:     newText(title, itemTitleStyle),
		secondary: secondary,
		leading:   container.NewCenter(leading),
	}
	row.button.Importance = widget.LowImportance
	row.text = container.NewVBox(row.title)
	if secondary != nil {
		row.text.Add(secondary)
	}
	compact := container.NewThemeOverride(container.NewPadded(row.text), compactTextTheme{})
	trailingIcon := container.NewCenter(container.NewGridWrap(fyne.NewSquareSize(pawSize(pawSizeNameListIcon)), widget.NewIcon(trailing)))
	row.middle = container.NewVBox(layout.NewSpacer(), compact, layout.NewSpacer())
	row.border = container.NewBorder(nil, nil, row.leading, trailingIcon, row.middle)
	row.content = container.NewStack(row.button, container.NewPadded(row.border))
	row.ExtendBaseWidget(row)
	return row
}

func (r *navigationRow) CreateRenderer() fyne.WidgetRenderer {
	return &navigationRowRenderer{
		WidgetRenderer: widget.NewSimpleRenderer(r.content),
		row:            r,
	}
}

func (r *navigationRow) setSubtitle(subtitle string) {
	label := r.secondary.(*widget.Label)
	label.SetText(subtitle)
	if subtitle == "" {
		label.Hide()
	} else {
		label.Show()
	}
}

func (r *navigationRow) update(title string, leading fyne.CanvasObject, tapped func()) {
	r.title.SetText(title)
	r.button.OnTapped = tapped
	if leading != nil {
		r.leading.Objects[0] = leading
	}
	r.Refresh()
}

type navigationRowRenderer struct {
	fyne.WidgetRenderer
	row *navigationRow
}

func (renderer *navigationRowRenderer) Refresh() {
	r := renderer.row
	// The text widgets already have the compact theme. Lay out their new content
	// without refreshing the override or replacing it when a list reuses the row.
	r.border.Layout.Layout(r.border.Objects, r.border.Size())
	r.leading.Layout.Layout(r.leading.Objects, r.leading.Size())
	r.middle.Layout.Layout(r.middle.Objects, r.middle.Size())
	r.text.Layout.Layout(r.text.Objects, r.text.Size())
	canvas.Refresh(r)
}
