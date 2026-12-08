// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/paw"
)

const scryptMemoryWarning = "Your device may be unable to unlock the vault if it doesn't have enough available memory."

func newScryptAdvanced(workFactor int) (*widget.Accordion, *widget.Select) {
	options := []string{
		"18 (Recommended) — 256 MiB",
		"19 — 512 MiB",
		"20 — 1 GiB",
		"21 — 2 GiB",
		"22 — 4 GiB",
	}
	selectBox := widget.NewSelect(options, nil)
	help := newText("Higher values make your password harder to guess, but unlocking your vault takes longer and requires more memory.", captionStyle)
	warning := newText(scryptMemoryWarning, captionStyle)
	warning.Importance = widget.WarningImportance
	warning.Hide()
	selectBox.OnChanged = func(string) {
		if selectedScryptWorkFactor(selectBox) > paw.ScryptWorkFactorDefault {
			warning.Show()
			return
		}
		warning.Hide()
	}
	selectBox.SetSelectedIndex(workFactor - paw.ScryptWorkFactorMin)
	content := container.New(layout.NewCustomPaddedVBoxLayout(theme.Size(theme.SizeNameInnerPadding)),
		newText("Scrypt work factor", captionStyle),
		selectBox,
		help,
		warning,
	)
	accordion := widget.NewAccordion(widget.NewAccordionItem("Advanced", content))
	return accordion, selectBox
}

func selectedScryptWorkFactor(selectBox *widget.Select) int {
	index := selectBox.SelectedIndex()
	if index < 0 {
		return 0
	}
	return paw.ScryptWorkFactorMin + index
}
