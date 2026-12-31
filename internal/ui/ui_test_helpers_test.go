// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"github.com/stretchr/testify/require"
)

func uiIconButton(t *testing.T, view fyne.CanvasObject, label string) *iconButton {
	t.Helper()
	var button *iconButton
	fyne.DoAndWait(func() { button = detailIconButton(view, label) })
	return button
}

func findPilotNavigation(t *testing.T, view fyne.CanvasObject) *Navigation {
	t.Helper()
	var found *Navigation
	fyne.DoAndWait(func() {
		var find func(fyne.CanvasObject) *Navigation
		find = func(object fyne.CanvasObject) *Navigation {
			if navigation, ok := object.(*Navigation); ok {
				return navigation
			}
			group, ok := object.(*fyne.Container)
			if !ok {
				return nil
			}
			for _, child := range group.Objects {
				if navigation := find(child); navigation != nil {
					return navigation
				}
			}
			return nil
		}
		found = find(view)
	})
	require.NotNil(t, found, "bottom navigation is not rendered")
	return found
}
