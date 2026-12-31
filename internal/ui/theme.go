// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const (
	// pawColorNameFair marks the yellow midpoint of the password scale.
	pawColorNameFair fyne.ThemeColorName = "pawFair"
	// pawColorNameVeryStrong distinguishes the highest score from ordinary success.
	pawColorNameVeryStrong fyne.ThemeColorName = "pawVeryStrong"

	pawColorNameFaviconBackground      fyne.ThemeColorName = "pawFaviconBackground"
	pawColorNameSuccessBadgeBackground fyne.ThemeColorName = "pawSuccessBadgeBackground"
	pawColorNameSuccessBadgeForeground fyne.ThemeColorName = "pawSuccessBadgeForeground"
	pawColorNameInfoBadgeBackground    fyne.ThemeColorName = "pawInfoBadgeBackground"
	pawColorNameInfoBadgeForeground    fyne.ThemeColorName = "pawInfoBadgeForeground"
	pawColorNameNeutralBadgeBackground fyne.ThemeColorName = "pawNeutralBadgeBackground"
	pawColorNameNeutralBadgeForeground fyne.ThemeColorName = "pawNeutralBadgeForeground"

	pawSizeNamePagePadding    fyne.ThemeSizeName = "pawPagePadding"
	pawSizeNameFormSpacing    fyne.ThemeSizeName = "pawFormSpacing"
	pawSizeNameListIcon       fyne.ThemeSizeName = "pawListIcon"
	pawSizeNameListIconFrame  fyne.ThemeSizeName = "pawListIconFrame"
	pawSizeNameListIconArea   fyne.ThemeSizeName = "pawListIconArea"
	pawSizeNameDetailIcon     fyne.ThemeSizeName = "pawDetailIcon"
	pawSizeNameDetailIconArea fyne.ThemeSizeName = "pawDetailIconArea"
)

// pawTheme applies Paw's pastel palette and shared sizes to native Fyne controls.
type pawTheme struct {
	fyne.Theme
	variant       fyne.ThemeVariant
	variantPinned bool
}

// newPawTheme inherits Fyne defaults for roles outside Paw's palette.
func newPawTheme() *pawTheme {
	return &pawTheme{Theme: theme.DefaultTheme()}
}

func (t *pawTheme) setVariant(variant fyne.ThemeVariant, pinned bool) {
	t.variant = variant
	t.variantPinned = pinned
}

// Color overrides Paw's semantic palette and delegates all other colors.
func (t *pawTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	if name == pawColorNameFaviconBackground {
		return color.NRGBA{R: 0xF5, G: 0xF5, B: 0xF5, A: 0xFF}
	}
	if t.variantPinned {
		variant = t.variant
	}

	dark := variant == theme.VariantDark
	switch name {
	case pawColorNameSuccessBadgeBackground:
		if dark {
			return pawTint(0x1C, 0x37, 0x20, 0xFF)
		}
		return pawTint(0xE4, 0xF6, 0xE5, 0xFF)
	case pawColorNameInfoBadgeBackground:
		if dark {
			return color.NRGBA{R: 0x1E, G: 0x35, B: 0x5B, A: 0xFF}
		}
		return color.NRGBA{R: 0xDB, G: 0xEA, B: 0xFE, A: 0xFF}
	case pawColorNameInfoBadgeForeground:
		if dark {
			return color.NRGBA{R: 0x93, G: 0xC5, B: 0xFD, A: 0xFF}
		}
		return color.NRGBA{R: 0x1D, G: 0x4E, B: 0xD8, A: 0xFF}
	case pawColorNameNeutralBadgeBackground:
		if dark {
			return color.NRGBA{R: 0x33, G: 0x37, B: 0x3F, A: 0xFF}
		}
		return color.NRGBA{R: 0xF3, G: 0xF4, B: 0xF6, A: 0xFF}
	case pawColorNameNeutralBadgeForeground:
		if dark {
			return color.NRGBA{R: 0xCB, G: 0xD0, B: 0xD8, A: 0xFF}
		}
		return color.NRGBA{R: 0x37, G: 0x41, B: 0x51, A: 0xFF}
	}
	switch name {
	case theme.ColorNameBackground:
		if dark {
			return pawTint(0x10, 0x12, 0x16, 0xFF)
		}
		return pawTint(0xFF, 0xFF, 0xFF, 0xFF)
	case theme.ColorNameInputBackground, theme.ColorNameMenuBackground:
		if dark {
			return pawTint(0x20, 0x23, 0x29, 0xFF)
		}
		return pawTint(0xFF, 0xFF, 0xFF, 0xFF)
	case theme.ColorNameButton:
		if dark {
			return pawTint(0x30, 0x36, 0x40, 0xFF)
		}
		return pawTint(0xE7, 0xEF, 0xFA, 0xFF)
	case theme.ColorNamePrimary:
		// Fyne also uses primary for focused entry borders, which need contrast on white.
		if dark {
			return pawTint(0xB4, 0xDA, 0xFE, 0xFF)
		}
		return pawTint(0x5A, 0x99, 0xD4, 0xFF)
	case theme.ColorNameForegroundOnPrimary:
		if dark {
			return pawTint(0x09, 0x20, 0x39, 0xFF)
		}
		return pawTint(0x01, 0x09, 0x13, 0xFF)
	case theme.ColorNameFocus:
		// A neutral overlay preserves status hues because Fyne shares it across buttons.
		if dark {
			return pawTint(0x77, 0x77, 0x77, 0x76)
		}
		return pawTint(0x00, 0x00, 0x00, 0x2B)
	case theme.ColorNameSelection:
		if dark {
			return pawTint(0x7A, 0xB7, 0xFF, 0x55)
		}
		return pawTint(0x6B, 0xAF, 0xFD, 0x55)
	case theme.ColorNameHover:
		if dark {
			return pawTint(0xFF, 0xFF, 0xFF, 0x24)
		}
		return pawTint(0x00, 0x00, 0x00, 0x11)
	case theme.ColorNamePressed:
		if dark {
			return pawTint(0xFF, 0xFF, 0xFF, 0x40)
		}
		// Avoid darkening the already focused primary below readable contrast.
		return pawTint(0x79, 0x79, 0x79, 0x30)
	case theme.ColorNameForeground:
		if dark {
			return color.NRGBA{R: 0xF1, G: 0xF2, B: 0xF4, A: 0xFF}
		}
		return color.NRGBA{R: 0x25, G: 0x28, B: 0x2E, A: 0xFF}
	case theme.ColorNameDisabled:
		if dark {
			return color.NRGBA{R: 0xA9, G: 0xAD, B: 0xB5, A: 0xFF}
		}
		return color.NRGBA{R: 0x68, G: 0x70, B: 0x7A, A: 0xFF}
	case theme.ColorNamePlaceHolder:
		if dark {
			return color.NRGBA{R: 0x92, G: 0x98, B: 0xA3, A: 0xFF}
		}
		return pawTint(0x6B, 0x72, 0x7D, 0xFF)
	case theme.ColorNameInputBorder:
		if dark {
			return color.NRGBA{R: 0x76, G: 0x7D, B: 0x89, A: 0xFF}
		}
		return color.NRGBA{R: 0x85, G: 0x8B, B: 0x95, A: 0xFF}
	case theme.ColorNameDisabledButton:
		if dark {
			return pawTint(0x29, 0x2D, 0x34, 0xFF)
		}
		return pawTint(0xF0, 0xF4, 0xF9, 0xFF)
	// Fyne uses status colors for both label text and button fills.
	case theme.ColorNameError:
		if dark {
			return pawTint(0xEF, 0x53, 0x50, 0xFF)
		}
		return pawTint(0xC6, 0x28, 0x28, 0xFF)
	case theme.ColorNameForegroundOnError:
		if dark {
			// The dark theme's red needs darker lettering under the focus overlay.
			return pawTint(0x09, 0x09, 0x09, 0xFF)
		}
		return t.Theme.Color(name, variant)
	case theme.ColorNameWarning:
		if dark {
			return pawTint(0xFF, 0xA7, 0x26, 0xFF)
		}
		return pawTint(0xCB, 0x4B, 0x00, 0xFF)
	case theme.ColorNameSuccess, pawColorNameSuccessBadgeForeground:
		if dark {
			return pawTint(0x81, 0xC7, 0x84, 0xFF)
		}
		return pawTint(0x29, 0x7A, 0x2D, 0xFF)
	case pawColorNameFair:
		if dark {
			return pawTint(0xFF, 0xD5, 0x4F, 0xFF)
		}
		return pawTint(0xAB, 0x90, 0x00, 0xFF)
	case pawColorNameVeryStrong:
		if dark {
			return pawTint(0x4C, 0xAF, 0x50, 0xFF)
		}
		return pawTint(0x1B, 0x5E, 0x20, 0xFF)
	case theme.ColorNameHyperlink:
		if dark {
			return pawTint(0x9A, 0xCB, 0xFF, 0xFF)
		}
		return pawTint(0x32, 0x66, 0x9F, 0xFF)
	default:
		return t.Theme.Color(name, variant)
	}
}

// pawTint builds a palette color with unpremultiplied channels for Fyne's overlays.
func pawTint(red, green, blue, alpha uint8) color.NRGBA {
	return color.NRGBA{
		R: red,
		G: green,
		B: blue,
		A: alpha,
	}
}

// Size defines Paw's shared spacing and icon sizes from scalable Fyne values.
func (t *pawTheme) Size(name fyne.ThemeSizeName) float32 {
	padding := t.Theme.Size(theme.SizeNamePadding)
	switch name {
	case pawSizeNamePagePadding:
		return padding * 6
	case pawSizeNameFormSpacing:
		return padding * 4
	case pawSizeNameListIcon:
		return padding * 4
	case pawSizeNameListIconFrame:
		return padding * 8
	case pawSizeNameListIconArea:
		return padding * 10
	case pawSizeNameDetailIcon:
		return padding * 6
	case pawSizeNameDetailIconArea:
		return padding * 8
	default:
		return t.Theme.Size(name)
	}
}

// pawSize reads a Paw token from the active theme, with a fallback for unthemed test widgets.
func pawSize(name fyne.ThemeSizeName) float32 {
	if app := fyne.CurrentApp(); app != nil {
		if _, ok := app.Settings().Theme().(*pawTheme); ok {
			return theme.Size(name)
		}
	}
	return newPawTheme().Size(name)
}

// pawColor reads a Paw color from the active theme, with a fallback for unthemed test widgets.
func pawColor(name fyne.ThemeColorName) color.Color {
	if app := fyne.CurrentApp(); app != nil {
		if _, ok := app.Settings().Theme().(*pawTheme); ok {
			return theme.Color(name)
		}
		return newPawTheme().Color(name, app.Settings().ThemeVariant())
	}
	return newPawTheme().Color(name, theme.VariantLight)
}

// passwordStrengthColor uses Paw's selected appearance even when it differs from the system.
func passwordStrengthColor(score int) color.Color {
	roles := [...]fyne.ThemeColorName{
		theme.ColorNameError,
		theme.ColorNameWarning,
		pawColorNameFair,
		theme.ColorNameSuccess,
		pawColorNameVeryStrong,
	}
	return pawColor(roles[score])
}

// textStyle defines one typography role using native Fyne theme values.
type textStyle struct {
	size       fyne.ThemeSizeName
	weight     fyne.TextStyle
	importance widget.Importance
	wrapping   fyne.TextWrap
}

var (
	titleStyle        = textStyle{size: theme.SizeNameSubHeadingText, weight: fyne.TextStyle{Bold: true}}
	itemTitleStyle    = textStyle{size: theme.SizeNameText, weight: fyne.TextStyle{Bold: true}}
	formLabelStyle    = itemTitleStyle
	sectionTitleStyle = textStyle{size: theme.SizeNameCaptionText, weight: fyne.TextStyle{Bold: true}}
	countStyle        = sectionTitleStyle
	bodyStyle         = textStyle{size: theme.SizeNameText, wrapping: fyne.TextWrapWord}
	captionStyle      = textStyle{size: theme.SizeNameCaptionText, wrapping: fyne.TextWrapWord}
	headingStyle      = textStyle{size: theme.SizeNameHeadingText, weight: fyne.TextStyle{Bold: true}}
)

// newText applies a shared typography role to a native label.
func newText(text string, style textStyle) *widget.Label {
	label := widget.NewLabel(text)
	label.SizeName = style.size
	label.TextStyle = style.weight
	label.Importance = style.importance
	label.Wrapping = style.wrapping
	return label
}

// newErrorText uses the Caption role with Fyne's semantic error color.
func newErrorText(text string) *widget.Label {
	label := newText(text, captionStyle)
	label.Importance = widget.DangerImportance
	return label
}

// compactTextTheme removes label insets and inherits the active application theme.
type compactTextTheme struct{}

func (compactTextTheme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	return fyne.CurrentApp().Settings().Theme().Color(name, variant)
}

func (compactTextTheme) Font(style fyne.TextStyle) fyne.Resource {
	return fyne.CurrentApp().Settings().Theme().Font(style)
}

func (compactTextTheme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return fyne.CurrentApp().Settings().Theme().Icon(name)
}

func (compactTextTheme) Size(name fyne.ThemeSizeName) float32 {
	if name == theme.SizeNameInnerPadding {
		return 0
	}
	return fyne.CurrentApp().Settings().Theme().Size(name)
}
