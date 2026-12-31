// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"image/color"
	"testing"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
)

// TestPasswordStrengthSegmentsAndTheme checks score colors and geometry across appearance changes.
func TestPasswordStrengthSegmentsAndTheme(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	var indicator *PasswordStrengthIndicator
	var visible bool
	fyne.DoAndWait(func() {
		indicator = NewPasswordStrengthIndicator()
		visible = indicator.Visible()
		window.SetContent(indicator)
		window.Resize(fyne.NewSize(320, 40))
	})
	require.False(t, visible)
	roles := [...]fyne.ThemeColorName{
		theme.ColorNameError,
		theme.ColorNameWarning,
		pawColorNameFair,
		theme.ColorNameSuccess,
		pawColorNameVeryStrong,
	}
	for _, mode := range []string{model.ThemeLight, model.ThemeDark} {
		fyne.DoAndWait(func() { installPawTheme(mode) })
		var segmentSize fyne.Size
		var labelPosition fyne.Position
		for score, label := range []string{"Very weak", "Weak", "Fair", "Strong", "Very strong"} {
			var actual string
			var position fyne.Position
			var sizes [5]fyne.Size
			var fills [5]color.Color
			var active, inactive, background color.Color
			fyne.DoAndWait(func() {
				indicator.SetScore(score)
				indicator.Refresh()
				visible = indicator.Visible()
				actual = indicator.label.Text
				position = indicator.label.Position()
				active = theme.Color(roles[score])
				inactive = theme.Color(theme.ColorNameInputBorder)
				background = theme.Color(theme.ColorNameBackground)
				for index, segment := range indicator.segments {
					sizes[index] = segment.Size()
					fills[index] = segment.FillColor
				}
			})
			require.True(t, visible)
			require.Equal(t, label, actual)
			require.GreaterOrEqual(t, contrastRatio(active, background), 3.0, label)
			if score == 0 {
				segmentSize = sizes[0]
				labelPosition = position
			}
			require.Equal(t, segmentSize, sizes[0], "label length must not resize the bar")
			require.Equal(t, labelPosition, position, "label length must not move the text")
			for index, size := range sizes {
				require.Greater(t, size.Width, float32(20))
				require.Equal(t, float32(6), size.Height)
				if index <= score {
					require.Equal(t, active, fills[index])
				} else {
					require.Equal(t, inactive, fills[index])
				}
			}
		}
	}
	var cleared string
	var hidden bool
	fyne.DoAndWait(func() {
		indicator.Clear()
		hidden = !indicator.Visible()
		cleared = indicator.label.Text
		indicator.SetScore(0)
		visible = indicator.Visible()
	})
	require.True(t, hidden)
	require.Empty(t, cleared)
	require.True(t, visible)
}

// TestPasswordFieldHidesStrengthWhenEstimatorDisabled checks the disabled estimator setting.
func TestPasswordFieldHidesStrengthWhenEstimatorDisabled(t *testing.T) {
	fynetest.NewTempApp(t)
	field := NewPasswordField(true)
	fynetest.NewTempWindow(t, field)
	field.Entry.SetText("password")
	require.False(t, field.strength.Visible())
	require.Equal(t, "password", field.Entry.Text)
}

// TestCreateVaultUpdatesPasswordStrength checks feedback while creating a vault.
func TestCreateVaultUpdatesPasswordStrength(t *testing.T) {
	fynetest.NewTempApp(t)
	view := NewCreateVault(CreateVaultOptions{
		Back:   func() {},
		Create: func(string, string, model.VaultAppearance, int) error { return nil },
	})
	window := fynetest.NewTempWindow(t, view)
	window.Resize(fyne.NewSize(440, 650))
	// The hidden indicator remains accessible through the form's items.
	var indicator *PasswordStrengthIndicator
	for _, object := range fynetest.LaidOutObjects(view) {
		if form, ok := object.(*widget.Form); ok {
			field := form.Items[1].Widget.(*PasswordField)
			indicator = field.strength
			password := field.Entry
			require.False(t, indicator.Visible())
			password.SetText("password")
			require.True(t, indicator.Visible())
			require.Greater(t, indicator.Size().Width, float32(100))
			for _, segment := range indicator.segments {
				require.Greater(t, segment.Size().Width, float32(20))
			}
			require.Equal(t, "Very weak", indicator.label.Text)
			gap := indicator.Position().Y - (password.Position().Y + password.Size().Height)
			require.InDelta(t, theme.Padding(), gap, 0.1, "feedback should use only native spacing below the entry")
			password.SetText("9g&TQ2#zK7!mR8$wV5@xL3")
			require.Equal(t, "Very strong", indicator.label.Text)
			password.SetText("")
			require.False(t, indicator.Visible())
		}
	}
	require.NotNil(t, indicator)
}
