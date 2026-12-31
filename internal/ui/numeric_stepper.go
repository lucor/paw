// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"strconv"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

const (
	numericStepperButtonSize = 32
	numericStepperValueWidth = 40
)

func newNumericStepper(value *int, min, max, step int, changed func(int) bool) fyne.CanvasObject {
	label := newText(strconv.Itoa(*value), bodyStyle)
	label.TextStyle.Monospace = true
	label.Alignment = fyne.TextAlignCenter
	minus := widget.NewButtonWithIcon("", icons.Minus, nil)
	plus := widget.NewButtonWithIcon("", icons.Plus, nil)
	update := func() {
		label.SetText(strconv.Itoa(*value))
		minus.Enable()
		plus.Enable()
		if *value <= min {
			minus.Disable()
		}
		if *value >= max {
			plus.Disable()
		}
	}
	change := func(delta int) {
		previous := *value
		next := previous + delta
		if next < min {
			next = min
		}
		if next > max {
			next = max
		}
		if changed == nil || changed(next) {
			*value = next
		}
		update()
	}
	minus.OnTapped = func() {
		if *value > min {
			change(-step)
		}
	}
	plus.OnTapped = func() {
		if *value < max {
			change(step)
		}
	}
	update()
	buttonSize := fyne.NewSquareSize(numericStepperButtonSize)
	valueSize := fyne.NewSize(numericStepperValueWidth, numericStepperButtonSize)
	return container.NewHBox(
		container.NewGridWrap(buttonSize, minus),
		container.NewGridWrap(valueSize, label),
		container.NewGridWrap(buttonSize, plus),
	)
}
