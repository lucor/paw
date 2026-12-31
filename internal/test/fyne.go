// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package test

import (
	"strings"
	"sync"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
)

// NewApp creates a Fyne test app.
func NewApp() fyne.App {
	return fynetest.NewApp()
}

// NewTempApp creates a Fyne test app that is closed when the test ends.
func NewTempApp(t testing.TB) fyne.App {
	return fynetest.NewTempApp(t)
}

// NewSerializedTempApp creates a Fyne test app for tests with background UI work.
func NewSerializedTempApp(t testing.TB) fyne.App {
	base := fynetest.NewTempApp(t)
	app := &serializedApp{
		App:    base,
		driver: &serializedDriver{Driver: base.Driver()},
	}
	fyne.SetCurrentApp(app)
	return app
}

type serializedApp struct {
	fyne.App
	driver fyne.Driver
}

func (a *serializedApp) Driver() fyne.Driver { return a.driver }

type serializedDriver struct {
	fyne.Driver
	mu sync.Mutex
}

func (d *serializedDriver) DoFromGoroutine(f func(), _ bool) {
	// The Fyne test driver runs callbacks on the calling goroutine, so
	// background dispatch and test actions need the same serialization.
	d.mu.Lock()
	defer d.mu.Unlock()
	f()
}

// NewTempWindow creates a Fyne test window that is closed when the test ends.
func NewTempWindow(t testing.TB, content fyne.CanvasObject) fyne.Window {
	return fynetest.NewTempWindow(t, content)
}

// LaidOutObjects returns visible objects laid out below object.
func LaidOutObjects(object fyne.CanvasObject) []fyne.CanvasObject {
	return fynetest.LaidOutObjects(object)
}

// Tap simulates a tap on a Fyne object.
func Tap(object fyne.Tappable) {
	fynetest.Tap(object)
}

// WindowContent returns a window's content on the Fyne UI thread.
func WindowContent(t testing.TB, window fyne.Window) fyne.CanvasObject {
	t.Helper()
	var content fyne.CanvasObject
	fyne.DoAndWait(func() { content = window.Content() })
	return content
}

// ObjectText returns the visible label text below a canvas object.
func ObjectText(t testing.TB, object fyne.CanvasObject) string {
	t.Helper()
	var text string
	fyne.DoAndWait(func() {
		var labels []string
		for _, child := range LaidOutObjects(object) {
			if label, ok := child.(*widget.Label); ok && label.Visible() {
				labels = append(labels, label.Text)
			}
		}
		text = strings.Join(labels, "\n")
	})
	return text
}

// WindowText returns visible label text from a window's content.
func WindowText(t testing.TB, window fyne.Window) string {
	t.Helper()
	return ObjectText(t, WindowContent(t, window))
}

// FindButton returns the visible text button with the given label.
func FindButton(t testing.TB, view fyne.CanvasObject, label string) *widget.Button {
	t.Helper()
	var found *widget.Button
	fyne.DoAndWait(func() {
		for _, object := range LaidOutObjects(view) {
			if button, ok := object.(*widget.Button); ok && button.Text == label {
				found = button
				break
			}
		}
	})
	return found
}

// TapUI sends a Fyne test tap on the UI thread.
func TapUI(t testing.TB, object fyne.Tappable) {
	t.Helper()
	require.NotNil(t, object)
	fyne.DoAndWait(func() { Tap(object) })
}

// TopOverlay returns the top overlay from a window's canvas.
func TopOverlay(t testing.TB, window fyne.Window) fyne.CanvasObject {
	t.Helper()
	var overlay fyne.CanvasObject
	fyne.DoAndWait(func() { overlay = window.Canvas().Overlays().Top() })
	require.NotNil(t, overlay, "window overlay")
	return overlay
}

// FindForm returns the first visible form below a canvas object.
func FindForm(t testing.TB, view fyne.CanvasObject) *widget.Form {
	t.Helper()
	var found *widget.Form
	fyne.DoAndWait(func() {
		for _, object := range LaidOutObjects(view) {
			if form, ok := object.(*widget.Form); ok {
				found = form
				break
			}
		}
	})
	require.NotNil(t, found, "form in view")
	return found
}

// FindFormEntry returns the entry in the form item with the given label.
func FindFormEntry(t testing.TB, form *widget.Form, label string) *widget.Entry {
	t.Helper()
	var found *widget.Entry
	fyne.DoAndWait(func() {
		found = firstFormEntry(findFormItem(form, label))
	})
	require.NotNil(t, found, "form entry %q", label)
	return found
}

func findFormItem(form *widget.Form, label string) fyne.CanvasObject {
	var found fyne.CanvasObject
	for _, item := range form.Items {
		if item.Text == label {
			found = item.Widget
			return found
		}
	}
	for _, object := range LaidOutObjects(form) {
		nested, ok := object.(*widget.Form)
		if !ok || nested == form {
			continue
		}
		for _, item := range nested.Items {
			if item.Text == label {
				return item.Widget
			}
		}
	}
	return found
}

func firstFormEntry(object fyne.CanvasObject) *widget.Entry {
	if entry, ok := object.(*widget.SelectEntry); ok {
		return &entry.Entry
	}
	if entry, ok := object.(*widget.Entry); ok {
		return entry
	}
	if group, ok := object.(*fyne.Container); ok {
		for _, child := range group.Objects {
			if entry := firstFormEntry(child); entry != nil {
				return entry
			}
		}
	}
	return nil
}

// SetFormEntry sets the entry in the form item with the given label.
func SetFormEntry(t testing.TB, form *widget.Form, label, value string) {
	t.Helper()
	entry := FindFormEntry(t, form, label)
	fyne.DoAndWait(func() { entry.SetText(value) })
}

// TapMenuItem taps the named item in a window's top overlay.
func TapMenuItem(t testing.TB, window fyne.Window, label string) {
	t.Helper()
	menu := TopOverlay(t, window)
	var target fyne.Tappable
	var labelObject *widget.Label
	fyne.DoAndWait(func() {
		for _, object := range LaidOutObjects(menu) {
			if candidate, ok := object.(*widget.Label); ok && candidate.Text == label {
				labelObject = candidate
				break
			}
			control, ok := object.(fyne.Widget)
			if !ok {
				continue
			}
			tappable, ok := control.(fyne.Tappable)
			if !ok {
				continue
			}
			for _, rendered := range fynetest.WidgetRenderer(control).Objects() {
				if text, ok := rendered.(*canvas.Text); ok && text.Text == label {
					target = tappable
					return
				}
			}
		}
		if labelObject != nil {
			position := fyne.CurrentApp().Driver().AbsolutePositionForObject(labelObject).Add(fyne.NewPos(labelObject.Size().Width/2, labelObject.Size().Height/2))
			fynetest.TapCanvas(window.Canvas(), position)
		}
	})
	if labelObject != nil {
		return
	}
	require.NotNil(t, target, "menu item %q", label)
	TapUI(t, target)
}
