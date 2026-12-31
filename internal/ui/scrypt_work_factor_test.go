// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/paw"
)

func TestScryptAdvancedInitialSelectionAndCollapsed(t *testing.T) {
	fynetest.NewTempApp(t)
	accordion, selectBox := newScryptAdvanced(19)
	fynetest.NewTempWindow(t, accordion)

	var selectedIndex int
	var workFactor int
	var open bool
	fyne.DoAndWait(func() {
		selectedIndex = selectBox.SelectedIndex()
		workFactor = selectedScryptWorkFactor(selectBox)
		open = accordion.Items[0].Open
	})
	require.Equal(t, 1, selectedIndex)
	require.Equal(t, 19, workFactor)
	require.False(t, open)

	for _, initialWorkFactor := range []int{paw.ScryptWorkFactorMin - 1, paw.ScryptWorkFactorMax + 1} {
		_, unselected := newScryptAdvanced(initialWorkFactor)
		var selected int
		var actualWorkFactor int
		fyne.DoAndWait(func() {
			selected = unselected.SelectedIndex()
			actualWorkFactor = selectedScryptWorkFactor(unselected)
		})
		require.Equal(t, -1, selected)
		require.Zero(t, actualWorkFactor)
	}
}

func TestScryptAdvancedMapsWorkFactorsAndUpdatesWarning(t *testing.T) {
	fynetest.NewTempApp(t)
	accordion, selectBox := newScryptAdvanced(paw.ScryptWorkFactorDefault)
	fynetest.NewTempWindow(t, accordion)

	var header *widget.Button
	var warning *widget.Label
	fyne.DoAndWait(func() {
		header = findAccordionHeader(t, accordion, "Advanced")
		fynetest.Tap(header)
		for _, object := range fynetest.LaidOutObjects(accordion) {
			if label, ok := object.(*widget.Label); ok && label.Text == scryptMemoryWarning {
				warning = label
			}
		}
	})
	require.NotNil(t, warning)

	for index := 0; index <= paw.ScryptWorkFactorMax-paw.ScryptWorkFactorMin; index++ {
		var workFactor int
		var warningVisible bool
		fyne.DoAndWait(func() {
			selectBox.SetSelectedIndex(index)
			workFactor = selectedScryptWorkFactor(selectBox)
			warningVisible = warning.Visible()
		})
		require.Equal(t, paw.ScryptWorkFactorMin+index, workFactor)
		require.Equal(t, workFactor > paw.ScryptWorkFactorDefault, warningVisible)
	}
}

func TestScryptAdvancedOptionsUseSupportedRangeAndMemory(t *testing.T) {
	fynetest.NewTempApp(t)
	_, selectBox := newScryptAdvanced(paw.ScryptWorkFactorDefault)
	require.Len(t, selectBox.Options, paw.ScryptWorkFactorMax-paw.ScryptWorkFactorMin+1)
	require.Equal(t, []string{
		"18 (Recommended) — ~256 MiB",
		"19 — ~512 MiB",
		"20 — ~1 GiB",
		"21 — ~2 GiB",
		"22 — ~4 GiB",
	}, selectBox.Options)
}

func TestScryptAdvancedPreservesSelectionWhenAccordionToggles(t *testing.T) {
	fynetest.NewTempApp(t)
	accordion, selectBox := newScryptAdvanced(paw.ScryptWorkFactorDefault)
	fynetest.NewTempWindow(t, accordion)

	var header *widget.Button
	fyne.DoAndWait(func() {
		header = findAccordionHeader(t, accordion, "Advanced")
		selectBox.SetSelectedIndex(3)
		fynetest.Tap(header)
	})
	var workFactor int
	var open bool
	fyne.DoAndWait(func() {
		workFactor = selectedScryptWorkFactor(selectBox)
		open = accordion.Items[0].Open
	})
	require.Equal(t, 21, workFactor)
	require.True(t, open)

	fyne.DoAndWait(func() { fynetest.Tap(header) })
	fyne.DoAndWait(func() { fynetest.Tap(header) })
	fyne.DoAndWait(func() {
		workFactor = selectedScryptWorkFactor(selectBox)
		open = accordion.Items[0].Open
	})
	require.Equal(t, 21, workFactor)
	require.True(t, open)
}
