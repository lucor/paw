// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"fmt"

	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/paw"
)

const scryptMemoryWarning = "Your device may be unable to unlock the vault if it doesn't have enough available memory."

func newScryptAdvanced(workFactor int) (*widget.Accordion, *widget.Select) {
	options := make([]string, 0, paw.ScryptWorkFactorMax-paw.ScryptWorkFactorMin+1)
	for factor := paw.ScryptWorkFactorMin; factor <= paw.ScryptWorkFactorMax; factor++ {
		// Age scrypt with r = 8 requires 2^(factor+10) bytes of memory.
		memoryMiB := 1 << (factor - 10)
		memory := fmt.Sprintf("~%d MiB", memoryMiB)
		if memoryMiB >= 1024 {
			memory = fmt.Sprintf("~%d GiB", memoryMiB/1024)
		}
		label := fmt.Sprintf("%d — %s", factor, memory)
		if factor == paw.ScryptWorkFactorDefault {
			label = fmt.Sprintf("%d (Recommended) — %s", factor, memory)
		}
		options = append(options, label)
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
