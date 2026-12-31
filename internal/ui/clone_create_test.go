// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"errors"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	pawsync "go.lucor.dev/paw/internal/sync"
)

// TestCloneCreateViewRequiresMatchingLocalPassword checks readiness and submitted values.
func TestCloneCreateViewRequiresMatchingLocalPassword(t *testing.T) {
	testApp := fynetest.NewApp()
	t.Cleanup(testApp.Quit)
	var name, password, defaultName string
	var labels []string
	var view *cloneCreateView
	fyne.DoAndWait(func() {
		view = newCloneCreateView(cloneCreateOptions{
			DeviceName: "phoenix.localdomain",
			Vault: pawsync.VaultReference{
				Name:        "Work vault",
				Items:       5,
				Collections: 3,
				Attachments: 1,
			},
			Back: func() {},
			Create: func(gotName, gotPassword string) error {
				name = gotName
				password = gotPassword
				return nil
			},
		})
		defaultName = view.name.Text
		require.True(t, view.create.Disabled())
		require.EqualError(t, view.password.Entry.Validate(), "master password is required")
		view.password.Entry.SetText("local secret")
		require.True(t, view.password.strength.Visible())
		require.True(t, view.create.Disabled())
		require.EqualError(t, view.confirm.Validate(), "password confirmation is required")
		view.confirm.SetText("different secret")
		require.EqualError(t, view.confirm.Validate(), "passwords do not match")
		require.True(t, view.create.Disabled())
		view.confirm.SetText("local secret")
		require.False(t, view.create.Disabled())
		view.password.Entry.SetText("")
		require.True(t, view.create.Disabled())
		view.password.Entry.SetText(" local secret ")
		require.True(t, view.create.Disabled())
		view.confirm.SetText(" local secret ")
		require.False(t, view.create.Disabled())
		view.name.SetText("")
		require.True(t, view.create.Disabled())
		view.name.SetText("   ")
		require.True(t, view.create.Disabled())
		view.name.SetText("  Work vault  ")
		require.False(t, view.create.Disabled())
		for _, object := range fynetest.LaidOutObjects(view.view) {
			if label, ok := object.(*widget.Label); ok {
				labels = append(labels, label.Text)
			}
		}
		fynetest.Tap(view.create)
	})
	require.Contains(t, labels, "Review vault")
	require.Contains(t, labels, "Clone from phoenix")
	require.Contains(t, labels, "5 items · 1 attachment")
	require.NotContains(t, labels, "Work vault")
	require.NotContains(t, labels, "Source vault")
	require.NotContains(t, labels, "Device")
	require.NotContains(t, labels, "New vault")
	require.NotContains(t, labels, "3 collections")
	require.Equal(t, "Work vault", defaultName)
	require.Equal(t, "Work vault", name)
	require.Equal(t, " local secret ", password)
	var singularAndPluralCounts bool
	fyne.DoAndWait(func() {
		view := newCloneCreateView(cloneCreateOptions{
			DeviceName: "phoenix",
			Vault: pawsync.VaultReference{
				Items:       1,
				Attachments: 3,
			},
			Back: func() {},
		})
		for _, object := range fynetest.LaidOutObjects(view.view) {
			if label, ok := object.(*widget.Label); ok && label.Text == "1 item · 3 attachments" {
				singularAndPluralCounts = true
			}
		}
	})
	require.True(t, singularAndPluralCounts)
}

// TestCloneCreateViewFitsNarrowWindowWithLongDeviceName checks layout in both themes.
func TestCloneCreateViewFitsNarrowWindowWithLongDeviceName(t *testing.T) {
	app := fynetest.NewTempApp(t)
	window := app.NewWindow("Review vault")
	t.Cleanup(window.Close)
	view := newCloneCreateView(cloneCreateOptions{
		DeviceName: strings.Repeat("long-device-name", 8) + ".localdomain",
		Vault: pawsync.VaultReference{
			Name: "Work vault", Items: 5, Attachments: 1,
		},
		Back:   func() {},
		Create: func(string, string) error { return nil },
	})
	window.SetContent(view.view)
	window.Resize(fyne.NewSize(320, 540))
	fyne.DoAndWait(func() {
		view.password.Entry.SetText("weak password")
		view.confirm.SetText("different password")
		require.Error(t, view.confirm.Validate())
	})
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		app.Settings().SetTheme(variantTheme{Theme: theme.DefaultTheme(), variant: variant})
		fyne.DoAndWait(func() {
			var summary *widget.Label
			for _, object := range fynetest.LaidOutObjects(view.view) {
				if label, ok := object.(*widget.Label); ok && strings.HasPrefix(label.Text, "Clone from ") {
					summary = label
				}
			}
			require.Equal(t, container.ScrollVerticalOnly, view.scroll.Direction)
			require.LessOrEqual(t, view.scroll.Content.Size().Width, view.scroll.Size().Width)
			require.NotNil(t, summary)
			require.Equal(t, fyne.TextWrapBreak, summary.Wrapping)
			require.NotContains(t, summary.Text, ".localdomain")
			require.Greater(t, view.scroll.Content.Size().Height, view.scroll.Size().Height)
			buttonPosition := app.Driver().AbsolutePositionForObject(view.create)
			canvasHeight := window.Canvas().Size().Height
			require.GreaterOrEqual(t, buttonPosition.Y, float32(0))
			require.LessOrEqual(t, buttonPosition.Y+view.create.Size().Height, canvasHeight)
		})
	}
}

// TestCloneCreateViewShowsCreationError checks recovery and a successful retry.
func TestCloneCreateViewShowsCreationError(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	var message string
	var attempts int
	fyne.DoAndWait(func() {
		view := newCloneCreateView(cloneCreateOptions{
			DeviceName: "phoenix",
			Vault: pawsync.VaultReference{
				Name: "Work vault",
			},
			Back: func() {},
			Create: func(string, string) error {
				attempts++
				if attempts == 1 {
					return errors.New("storage failed")
				}
				return nil
			},
		})
		view.password.Entry.SetText("local secret")
		view.confirm.SetText("local secret")
		fynetest.Tap(view.create)
		message = view.error.Text
		require.True(t, view.error.Visible())
		require.Equal(t, "Clone vault", view.create.Text)
		require.False(t, view.back.Disabled())
		require.False(t, view.name.Disabled())
		require.False(t, view.password.Entry.Disabled())
		require.False(t, view.confirm.Disabled())
		require.False(t, view.create.Disabled())
		fynetest.Tap(view.create)
		require.Equal(t, "Creating vault…", view.create.Text)
		require.True(t, view.back.Disabled())
		require.True(t, view.name.Disabled())
		require.True(t, view.password.Entry.Disabled())
		require.True(t, view.confirm.Disabled())
		require.True(t, view.create.Disabled())

		// Programmatic edits still trigger change handlers on disabled entries.
		view.name.SetText("Personal")
		require.True(t, view.create.Disabled())
		view.confirm.SetText("different")
		view.SetBusy(false)
		require.True(t, view.create.Disabled())
		view.password.Entry.SetText("different")
		require.False(t, view.create.Disabled())
	})
	require.Equal(t, "storage failed", message)
	require.Equal(t, 2, attempts)
}
