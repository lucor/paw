// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// TestPawThemeSemanticColors checks the light and dark palette roles.
func TestPawThemeSemanticColors(t *testing.T) {
	cases := []struct {
		name  fyne.ThemeColorName
		light color.NRGBA
		dark  color.NRGBA
	}{
		{theme.ColorNameForeground, color.NRGBA{R: 0x25, G: 0x28, B: 0x2E, A: 0xFF}, color.NRGBA{R: 0xF1, G: 0xF2, B: 0xF4, A: 0xFF}},
		{theme.ColorNameDisabled, color.NRGBA{R: 0x68, G: 0x70, B: 0x7A, A: 0xFF}, color.NRGBA{R: 0xA9, G: 0xAD, B: 0xB5, A: 0xFF}},
		{
			name:  theme.ColorNamePlaceHolder,
			light: pawTint(0x6B, 0x72, 0x7D, 0xFF),
			dark:  pawTint(0x92, 0x98, 0xA3, 0xFF),
		},
		{theme.ColorNameInputBorder, color.NRGBA{R: 0x85, G: 0x8B, B: 0x95, A: 0xFF}, color.NRGBA{R: 0x76, G: 0x7D, B: 0x89, A: 0xFF}},
		{
			name:  theme.ColorNameBackground,
			light: pawTint(0xFF, 0xFF, 0xFF, 0xFF),
			dark:  pawTint(0x10, 0x12, 0x16, 0xFF),
		},
		{
			name:  theme.ColorNameDisabledButton,
			light: pawTint(0xF0, 0xF4, 0xF9, 0xFF),
			dark:  pawTint(0x29, 0x2D, 0x34, 0xFF),
		},
		{
			name:  theme.ColorNamePrimary,
			light: pawTint(0x5A, 0x99, 0xD4, 0xFF),
			dark:  pawTint(0xB4, 0xDA, 0xFE, 0xFF),
		},
		{
			name:  theme.ColorNameError,
			light: pawTint(0xC6, 0x28, 0x28, 0xFF),
			dark:  pawTint(0xEF, 0x53, 0x50, 0xFF),
		},
		{
			name:  theme.ColorNameWarning,
			light: pawTint(0xCB, 0x4B, 0x00, 0xFF),
			dark:  pawTint(0xFF, 0xA7, 0x26, 0xFF),
		},
		{
			name:  theme.ColorNameSuccess,
			light: pawTint(0x29, 0x7A, 0x2D, 0xFF),
			dark:  pawTint(0x81, 0xC7, 0x84, 0xFF),
		},
		{
			name:  theme.ColorNameHyperlink,
			light: pawTint(0x32, 0x66, 0x9F, 0xFF),
			dark:  pawTint(0x9A, 0xCB, 0xFF, 0xFF),
		},
	}
	pawTheme := newPawTheme()
	for _, item := range cases {
		t.Run(string(item.name), func(t *testing.T) {
			require.Equal(t, item.light, pawTheme.Color(item.name, theme.VariantLight))
			require.Equal(t, item.dark, pawTheme.Color(item.name, theme.VariantDark))
		})
	}
}

func TestPawThemeSharedSizes(t *testing.T) {
	app := test.NewTempApp(t)
	pawTheme := newPawTheme()
	app.Settings().SetTheme(pawTheme)
	basePadding := pawTheme.Theme.Size(theme.SizeNamePadding)
	for name, expected := range map[fyne.ThemeSizeName]float32{
		pawSizeNamePagePadding:    basePadding * 6,
		pawSizeNameFormSpacing:    basePadding * 4,
		pawSizeNameListIcon:       basePadding * 4,
		pawSizeNameListIconFrame:  basePadding * 8,
		pawSizeNameListIconArea:   basePadding * 10,
		pawSizeNameDetailIcon:     basePadding * 6,
		pawSizeNameDetailIconArea: basePadding * 8,
	} {
		require.Equal(t, expected, pawTheme.Size(name), string(name))
	}
	require.Equal(t, pawTheme.Theme.Size(theme.SizeNameInputBorder), pawTheme.Size(theme.SizeNameInputBorder))
}

// TestPawThemeDelegatesUnspecifiedColors checks roles supplied by Fyne.
func TestPawThemeDelegatesUnspecifiedColors(t *testing.T) {
	base := theme.DefaultTheme()
	pawTheme := newPawTheme()
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		for _, name := range []fyne.ThemeColorName{theme.ColorNameShadow, theme.ColorNameSeparator} {
			require.Equal(t, base.Color(name, variant), pawTheme.Color(name, variant), string(name))
		}
	}
}

func TestPawThemeInstallationAndAppearanceChanges(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	installPawTheme(model.ThemeSystem)
	installed, ok := app.Settings().Theme().(*pawTheme)
	require.True(t, ok)

	applySettingsTheme(model.ThemeDark)
	require.Same(t, installed, app.Settings().Theme())
	require.Equal(t, color.NRGBA{R: 0xF1, G: 0xF2, B: 0xF4, A: 0xFF}, app.Settings().Theme().Color(theme.ColorNameForeground, theme.VariantLight))
	applySettingsTheme(model.ThemeLight)
	require.Same(t, installed, app.Settings().Theme())
	require.Equal(t, color.NRGBA{R: 0x25, G: 0x28, B: 0x2E, A: 0xFF}, app.Settings().Theme().Color(theme.ColorNameForeground, theme.VariantDark))
	applySettingsTheme(model.ThemeSystem)
	require.Same(t, installed, app.Settings().Theme())
	require.Equal(t, color.NRGBA{R: 0x25, G: 0x28, B: 0x2E, A: 0xFF}, app.Settings().Theme().Color(theme.ColorNameForeground, theme.VariantLight))
	require.Equal(t, color.NRGBA{R: 0xF1, G: 0xF2, B: 0xF4, A: 0xFF}, app.Settings().Theme().Color(theme.ColorNameForeground, theme.VariantDark))
}

// TestPawThemeTextAndControlContrast checks text and border contrast on Paw surfaces.
func TestPawThemeTextAndControlContrast(t *testing.T) {
	pawTheme := newPawTheme()
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		background := pawTheme.Color(theme.ColorNameBackground, variant)
		inputBackground := pawTheme.Color(theme.ColorNameInputBackground, variant)
		require.GreaterOrEqual(t, contrastRatio(pawTheme.Color(theme.ColorNameForeground, variant), background), 4.5, "foreground on background")
		require.GreaterOrEqual(t, contrastRatio(pawTheme.Color(theme.ColorNameDisabled, variant), background), 4.5, "secondary text on background")
		require.GreaterOrEqual(t, contrastRatio(pawTheme.Color(theme.ColorNameHyperlink, variant), background), 4.5, "link on background")
		require.GreaterOrEqual(t, contrastRatio(pawTheme.Color(theme.ColorNameInputBorder, variant), inputBackground), 3.0, "input border")
		require.GreaterOrEqual(t, contrastRatio(pawTheme.Color(theme.ColorNamePlaceHolder, variant), inputBackground), 4.5, "placeholder on input background")
		disabledButton := pawTheme.Color(theme.ColorNameDisabledButton, variant)
		require.GreaterOrEqual(t, contrastRatio(pawTheme.Color(theme.ColorNameDisabled, variant), disabledButton), 4.5, "disabled button text")
	}
}

// TestPawThemeFocusContrast checks text readability on the shared focus overlay.
func TestPawThemeFocusContrast(t *testing.T) {
	test.NewTempApp(t)
	pawTheme := newPawTheme()
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		focus := pawTheme.Color(theme.ColorNameFocus, variant)
		primary := pawTheme.Color(theme.ColorNamePrimary, variant)
		focusedPrimary := compositeThemeColor(primary, focus)
		hoveredPrimary := compositeThemeColor(primary, pawTheme.Color(theme.ColorNameHover, variant))
		primaryText := pawTheme.Color(theme.ColorNameForegroundOnPrimary, variant)
		require.Less(t, relativeLuminance(focusedPrimary), relativeLuminance(primary))
		require.GreaterOrEqual(t, contrastRatio(primary, primaryText), 4.5, "primary text")
		require.GreaterOrEqual(t, contrastRatio(hoveredPrimary, primaryText), 4.5, "hovered primary text")
		require.GreaterOrEqual(t, contrastRatio(primary, hoveredPrimary), 1.05, "hover must change the fill")
		require.GreaterOrEqual(t, contrastRatio(hoveredPrimary, focusedPrimary), 1.2, "hover and focus must be distinct")
		require.GreaterOrEqual(t, contrastRatio(primary, pawTheme.Color(theme.ColorNameInputBackground, variant)), 3.0, "focused entry border")
		require.GreaterOrEqual(t, contrastRatio(primary, focusedPrimary), 1.35, "focus must darken the primary fill")
		require.GreaterOrEqual(t, contrastRatio(focusedPrimary, primaryText), 4.5, "focused primary text")

		pressed := pawTheme.Color(theme.ColorNamePressed, variant)
		require.GreaterOrEqual(t, contrastRatio(compositeThemeColor(focusedPrimary, pressed), primaryText), 4.5, "activated primary text")
		badge := pawTheme.Color(pawColorNameSuccessBadgeForeground, variant)
		require.Equal(t, pawTheme.Color(theme.ColorNameSuccess, variant), badge)
		require.GreaterOrEqual(t, contrastRatio(badge, pawTheme.Color(pawColorNameSuccessBadgeBackground, variant)), 4.5, "success badge")
		foreground := pawTheme.Color(theme.ColorNameForeground, variant)
		selection := pawTheme.Color(theme.ColorNameSelection, variant)
		for _, surface := range []fyne.ThemeColorName{theme.ColorNameButton, theme.ColorNameBackground, theme.ColorNameMenuBackground, theme.ColorNameInputBackground} {
			base := pawTheme.Color(surface, variant)
			require.GreaterOrEqual(t, contrastRatio(foreground, base), 4.5, "%s text", surface)
			focused := compositeThemeColor(base, focus)
			require.GreaterOrEqual(t, contrastRatio(foreground, compositeThemeColor(base, selection)), 4.5, "selected %s text", surface)
			require.GreaterOrEqual(t, contrastRatio(foreground, focused), 4.5, "focused %s text", surface)
		}
	}
}

// TestPawThemeStatusContrast checks native message text and the matching button colors.
func TestPawThemeStatusContrast(t *testing.T) {
	fynetest.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	for _, mode := range []string{model.ThemeLight, model.ThemeDark} {
		for _, status := range []struct {
			importance widget.Importance
			fill       fyne.ThemeColorName
			text       fyne.ThemeColorName
		}{
			{
				importance: widget.DangerImportance,
				fill:       theme.ColorNameError,
				text:       theme.ColorNameForegroundOnError,
			},
			{
				importance: widget.WarningImportance,
				fill:       theme.ColorNameWarning,
				text:       theme.ColorNameForegroundOnWarning,
			},
			{
				importance: widget.SuccessImportance,
				fill:       theme.ColorNameSuccess,
				text:       theme.ColorNameForegroundOnSuccess,
			},
		} {
			var message, background, fill, text, hover, focus, pressed color.Color
			fyne.DoAndWait(func() {
				installPawTheme(mode)
				label := newText("Status", captionStyle)
				label.Importance = status.importance
				window.SetContent(label)
				window.Resize(fyne.NewSize(180, 50))
				for _, obj := range test.LaidOutObjects(label) {
					if rendered, ok := obj.(*canvas.Text); ok && rendered.Text == label.Text {
						message = rendered.Color
						break
					}
				}
				background = theme.Color(theme.ColorNameBackground)
				fill = theme.Color(status.fill)
				text = theme.Color(status.text)
				hover = theme.Color(theme.ColorNameHover)
				focus = theme.Color(theme.ColorNameFocus)
				pressed = theme.Color(theme.ColorNamePressed)
			})
			for _, base := range []color.Color{fill, compositeThemeColor(fill, hover), compositeThemeColor(fill, focus)} {
				require.GreaterOrEqual(t, contrastRatio(text, compositeThemeColor(base, pressed)), 4.5, "%s %s pressed", mode, status.fill)
			}
			require.Equal(t, fill, message, "%s %s label", mode, status.fill)
			require.GreaterOrEqual(t, contrastRatio(message, background), 4.5, "%s %s message", mode, status.fill)
			require.GreaterOrEqual(t, contrastRatio(text, fill), 4.5, "%s %s button", mode, status.fill)
			require.GreaterOrEqual(t, contrastRatio(text, compositeThemeColor(fill, hover)), 4.5, "%s %s hover", mode, status.fill)
			require.GreaterOrEqual(t, contrastRatio(text, compositeThemeColor(fill, focus)), 4.5, "%s %s focus", mode, status.fill)
		}
	}
}

// TestNoteEditorKeyboardFocusMakesSaveVisible checks the rendered Save button and its keyboard action.
func TestNoteEditorKeyboardFocusMakesSaveVisible(t *testing.T) {
	for _, appearance := range []string{model.ThemeLight, model.ThemeDark} {
		t.Run(appearance, func(t *testing.T) {
			item, err := model.NewNote("Example note", "Example content")
			require.NoError(t, err)
			_, store, vault, window := openFunctionalEditor(t, item)
			fyne.DoAndWait(func() { installPawTheme(appearance) })
			view := test.WindowContent(t, window)
			save := test.FindButton(t, view, "Save")
			var title *widget.Entry
			fyne.DoAndWait(func() {
				for _, object := range test.LaidOutObjects(view) {
					if entry, ok := object.(*widget.Entry); ok && entry.Text == item.Title {
						title = entry
						break
					}
				}
			})
			require.NotNil(t, title)

			var unfocused, forward, reverse, primary, label color.Color
			var before, afterShiftTab, afterTab fyne.Focusable
			fyne.DoAndWait(func() {
				window.Resize(fyne.NewSize(520, 400))
				title.SetText("Renamed example note")
				c := window.Canvas()
				c.Focus(title)
				pos := fyne.CurrentApp().Driver().AbsolutePositionForObject(save)
				// Sample the fill just inside the leading edge, away from the label.
				x, y := int(pos.X+5), int(pos.Y+save.Size().Height/2)
				unfocused = c.Capture().At(x, y)
				c.FocusPrevious()
				afterShiftTab = c.Focused()
				reverse = c.Capture().At(x, y)
				c.FocusPrevious()
				before = c.Focused()
				c.FocusNext()
				afterTab = c.Focused()
				forward = c.Capture().At(x, y)
				primary = theme.Color(theme.ColorNamePrimary)
				label = theme.Color(theme.ColorNameForegroundOnPrimary)
			})
			require.Same(t, save, afterShiftTab)
			require.NotSame(t, save, before)
			require.Same(t, save, afterTab)
			require.Equal(t, color.NRGBAModel.Convert(primary), color.NRGBAModel.Convert(unfocused), "unfocused Save retains its primary fill")
			require.Equal(t, reverse, forward, "both directions render the same focus state")
			require.GreaterOrEqual(t, contrastRatio(unfocused, forward), 1.35, "focus must visibly change the rendered fill")
			require.GreaterOrEqual(t, contrastRatio(label, forward), 4.5, "Save text remains readable")
			fyne.DoAndWait(func() { window.Canvas().Focused().TypedKey(&fyne.KeyEvent{Name: fyne.KeySpace}) })
			require.Equal(t, "Renamed example note", loadFunctionalItem(t, store, vault, item.ID).Title)
		})
	}
}

// compositeThemeColor applies a translucent theme color to the surface underneath it.
func compositeThemeColor(surface, overlay color.Color) color.Color {
	pixel := image.NewRGBA(image.Rect(0, 0, 1, 1))
	pixel.Set(0, 0, surface)
	draw.Draw(pixel, pixel.Bounds(), image.NewUniform(overlay), image.Point{}, draw.Over)
	return pixel.At(0, 0)
}

func contrastRatio(first, second color.Color) float64 {
	return (max(relativeLuminance(first), relativeLuminance(second)) + 0.05) / (min(relativeLuminance(first), relativeLuminance(second)) + 0.05)
}

func relativeLuminance(value color.Color) float64 {
	r, g, b, _ := value.RGBA()
	linear := func(component uint32) float64 {
		channel := float64(component) / 65535
		if channel <= 0.04045 {
			return channel / 12.92
		}
		return math.Pow((channel+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
}

func TestCompactTextColorsFollowApplicationTheme(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	applySettingsTheme(model.ThemeSystem)
	compact := compactTextTheme{}
	for _, selection := range []string{model.ThemeSystem, model.ThemeDark, model.ThemeLight} {
		applySettingsTheme(selection)
		variant := app.Settings().ThemeVariant()
		require.Equal(t, app.Settings().Theme().Color(theme.ColorNameForeground, variant), compact.Color(theme.ColorNameForeground, variant), selection)
	}
}

func TestVaultItemListRefreshesWhenThemeChanges(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	installPawTheme(model.ThemeDark)
	window := app.NewWindow("Vault")
	t.Cleanup(window.Close)
	window.SetContent(NewEntryList(EntryListOptions{
		VaultName: "Personal",
		Entries:   []EntryRow{{Title: "GitHub", Subtitle: "dev@example.com", Category: "login", Icon: theme.InfoIcon()}},
	}))
	window.Resize(fyne.NewSize(440, 650))
	window.Show()

	assertEntryTitleColor := func(expected color.Color) {
		t.Helper()
		var got color.Color
		fyne.DoAndWait(func() {
			for _, object := range renderedObjects(window.Content()) {
				if text, ok := object.(*canvas.Text); ok && text.Text == "GitHub" {
					got = text.Color
					break
				}
			}
		})
		require.Equal(t, expected, got)
	}

	assertEntryTitleColor(color.NRGBA{R: 0xF1, G: 0xF2, B: 0xF4, A: 0xFF})
	applySettingsTheme(model.ThemeLight)
	assertEntryTitleColor(color.NRGBA{R: 0x25, G: 0x28, B: 0x2E, A: 0xFF})
	applySettingsTheme(model.ThemeDark)
	assertEntryTitleColor(color.NRGBA{R: 0xF1, G: 0xF2, B: 0xF4, A: 0xFF})
}

func TestVaultItemListCanFilterAndOpenAfterRefresh(t *testing.T) {
	test.NewTempApp(t)
	installPawTheme(model.ThemeLight)
	options := entryListFixture()
	opened := false
	options.Entries[2].Open = func() { opened = true }
	view := NewEntryList(options)
	window := test.NewTempWindow(t, view)
	window.Resize(fyne.NewSize(440, 650))

	hasVisibleLabel := func(title string) bool {
		var found bool
		fyne.DoAndWait(func() {
			for _, object := range renderedObjects(view) {
				if label, ok := object.(*widget.Label); ok && label.Visible() && label.Text == title {
					found = true
					return
				}
			}
		})
		return found
	}
	var search *widget.Entry
	var list *widget.List
	fyne.DoAndWait(func() {
		for _, object := range renderedObjects(view) {
			switch object := object.(type) {
			case *widget.Entry:
				search = object
			case *widget.List:
				list = object
			}
		}
	})
	require.NotNil(t, search)
	require.NotNil(t, list)
	require.True(t, hasVisibleLabel("GitHub"))
	fyne.DoAndWait(list.Refresh)
	require.True(t, hasVisibleLabel("GitHub"))

	fyne.DoAndWait(func() { search.SetText("Home WiFi") })
	require.True(t, hasVisibleLabel("Home WiFi"))
	require.False(t, hasVisibleLabel("dev@example.com"))
	var button *widget.Button
	fyne.DoAndWait(func() { button = findNavigationRowButton(t, window.Content(), "Home WiFi") })
	fyne.DoAndWait(func() { fynetest.Tap(button) })
	require.True(t, opened)

	fyne.DoAndWait(func() { search.SetText("") })
	require.True(t, hasVisibleLabel("GitHub"))
	require.True(t, hasVisibleLabel("dev@example.com"))
}

// TestTypographyFollowsTheme checks rendered roles keep their hierarchy across theme changes.
func TestTypographyFollowsTheme(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	window := app.NewWindow("Typography")
	t.Cleanup(window.Close)
	cases := []struct {
		text  string
		style textStyle
		size  fyne.ThemeSizeName
		bold  bool
		color fyne.ThemeColorName
	}{
		{"Title", titleStyle, theme.SizeNameSubHeadingText, true, theme.ColorNameForeground},
		{"Body", bodyStyle, theme.SizeNameText, false, theme.ColorNameForeground},
		{"Caption", captionStyle, theme.SizeNameCaptionText, false, theme.ColorNameForeground},
		{"Heading", headingStyle, theme.SizeNameHeadingText, true, theme.ColorNameForeground},
	}
	content := container.NewVBox()
	for _, item := range cases {
		content.Add(newText(item.text, item.style))
	}
	window.SetContent(content)
	window.Resize(fyne.NewSize(440, 700))
	window.Show()
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark, theme.VariantLight} {
		app.Settings().SetTheme(variantTheme{Theme: theme.DefaultTheme(), variant: variant})
		for _, object := range content.Objects {
			object.Refresh()
		}
		errorLabel := newErrorText("Error")
		content.Add(errorLabel)
		content.Refresh()
		objects := fynetest.LaidOutObjects(content)
		for _, item := range cases {
			var rendered *canvas.Text
			for _, object := range objects {
				if text, ok := object.(*canvas.Text); ok && text.Text == item.text {
					rendered = text
					break
				}
			}
			require.NotNil(t, rendered, item.text)
			require.Equal(t, theme.Size(item.size), rendered.TextSize, item.text)
			require.Equal(t, item.bold, rendered.TextStyle.Bold, item.text)
			require.Equal(t, theme.Color(item.color), rendered.Color, item.text)
		}
		var errorText *canvas.Text
		for _, object := range objects {
			if text, ok := object.(*canvas.Text); ok && text.Text == "Error" {
				errorText = text
				break
			}
		}
		require.NotNil(t, errorText)
		require.Equal(t, theme.Size(theme.SizeNameCaptionText), errorText.TextSize)
		require.Equal(t, theme.Color(theme.ColorNameError), errorText.Color)
		content.Remove(errorLabel)
	}
}

func TestSharedRowsUseSameTitleAndSecondaryTypography(t *testing.T) {
	app := test.NewTempApp(t)
	installPawTheme(model.ThemeSystem)
	window := app.NewWindow("Rows")
	t.Cleanup(window.Close)
	action := NewActionRow("Item", "Secondary", icons.Globe, nil)
	navigation := newNavigationRowWithSubtitle("Item", "Secondary", navigationRowIcon(icons.Globe), nil)
	window.SetContent(container.NewVBox(action, navigation))
	window.Show()

	var navigationLabels []*widget.Label
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(navigation) {
			if label, ok := object.(*widget.Label); ok {
				navigationLabels = append(navigationLabels, label)
			}
		}
	})
	var navTitle, navSecondary *widget.Label
	for _, label := range navigationLabels {
		switch label.Text {
		case "Item":
			navTitle = label
		case "Secondary":
			navSecondary = label
		}
	}
	require.NotNil(t, navTitle)
	require.NotNil(t, navSecondary)
	require.Equal(t, action.title.SizeName, navTitle.SizeName)
	require.Equal(t, action.title.TextStyle, navTitle.TextStyle)
	require.Equal(t, action.detail.SizeName, navSecondary.SizeName)
	require.Equal(t, action.detail.TextStyle, navSecondary.TextStyle)
}

func TestActionRowShowsUpdatedContentWithCompactPadding(t *testing.T) {
	test.NewTempApp(t)
	installPawTheme(model.ThemeLight)
	var padding float32
	var texts []string
	fyne.DoAndWait(func() {
		row := NewActionRow("Item", "Summary", icons.Globe, nil)
		window := test.NewTempWindow(t, row)
		window.Resize(fyne.NewSize(440, 100))
		row.SetFlat(true)
		row.SetContent("Updated", "New summary", icons.Login)
		row.SetTrailingText("2")
		padding = row.title.Theme().Size(theme.SizeNameInnerPadding)
		for _, object := range renderedObjects(row) {
			if text, ok := object.(*canvas.Text); ok {
				texts = append(texts, text.Text)
			}
		}
	})
	require.Zero(t, padding)
	require.Contains(t, texts, "Updated")
	require.Contains(t, texts, "New summary")
	require.Contains(t, texts, "2")
}
