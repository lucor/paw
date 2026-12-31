// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

func TestFaviconPreviewBackgroundStaysLightAcrossThemes(t *testing.T) {
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		t.Run(variantName(variant), func(t *testing.T) {
			app := fynetest.NewTempApp(t)
			pawTheme := newPawTheme()
			pawTheme.setVariant(variant, true)
			app.Settings().SetTheme(pawTheme)
			favicon := darkFaviconFixture()
			preview := newIconPreview(favicon)
			renderer := preview.CreateRenderer()
			renderer.Refresh()

			require.Equal(t, theme.Color(pawColorNameFaviconBackground), preview.background.FillColor)
			require.Equal(t, favicon.Data, preview.icon.Resource.Content())

			preview.SetResource(icons.Globe)
			require.Equal(t, theme.Color(theme.ColorNameInputBackground), preview.background.FillColor)
			require.NotEqual(t, theme.Color(pawColorNameFaviconBackground), preview.background.FillColor)
			preview.SetResource(favicon)
			require.Equal(t, theme.Color(pawColorNameFaviconBackground), preview.background.FillColor)

			other := theme.VariantDark
			if variant == theme.VariantDark {
				other = theme.VariantLight
			}
			pawTheme.setVariant(other, true)
			renderer.Refresh()
			require.Equal(t, theme.Color(pawColorNameFaviconBackground), preview.background.FillColor)
		})
	}
}

// TestFaviconPreviewIsUsedInVaultListAndActionRows checks the logo inside each list frame.
func TestFaviconPreviewIsUsedInVaultListAndActionRows(t *testing.T) {
	fynetest.NewTempApp(t)
	installPawTheme(model.ThemeSystem)
	favicon := darkFaviconFixture()
	options := entryListFixture()
	options.Entries[0].Icon = favicon
	list := NewEntryList(options)
	fynetest.NewTempWindow(t, list)
	listFavicons := 0
	listInitials := 0
	for _, object := range fynetest.LaidOutObjects(list) {
		if preview, ok := object.(*iconPreview); ok {
			preview.CreateRenderer().Refresh()
			require.Equal(t, pawSize(pawSizeNameListIcon), preview.iconSize)
			if preview.favicon {
				listFavicons++
				require.Equal(t, fyne.NewSquareSize(pawSize(pawSizeNameDetailIcon)), preview.icon.Size())
				require.Equal(t, theme.Color(pawColorNameFaviconBackground), preview.background.FillColor)
			} else if preview.initial != nil {
				listInitials++
			}
		}
	}
	require.Positive(t, listFavicons)
	require.Positive(t, listInitials)

	row := NewActionRow("GitHub", "dev@example.com", favicon, func() {})
	row.SetFlat(true)
	fynetest.NewTempWindow(t, row)
	var codesPreview *iconPreview
	for _, object := range fynetest.LaidOutObjects(row) {
		if preview, ok := object.(*iconPreview); ok {
			codesPreview = preview
			preview.CreateRenderer().Refresh()
			require.Equal(t, pawSize(pawSizeNameListIcon), preview.iconSize)
			break
		}
	}
	require.NotNil(t, codesPreview)
	require.Equal(t, fyne.NewSquareSize(pawSize(pawSizeNameDetailIcon)), codesPreview.icon.Size())
	require.Equal(t, theme.Color(pawColorNameFaviconBackground), codesPreview.background.FillColor)
}

// transparentFaviconFixture represents a previously saved blank logo.
func transparentFaviconFixture(t *testing.T) *model.Favicon {
	t.Helper()
	var encoded bytes.Buffer
	require.NoError(t, png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 64, 64))))
	return model.NewFavicon("github.com", encoded.Bytes(), "png")
}

// TestLoginDetailTransparentFavicon checks the initial for a previously saved blank logo.
func TestLoginDetailTransparentFavicon(t *testing.T) {
	item := detailFixture(t)
	item.Metadata.Favicon = transparentFaviconFixture(t)
	application, window, store, vault := newAttachmentApplication(t, item)
	installPawTheme(model.ThemeSystem)
	stored, err := store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	view := showAttachmentItem(t, application, window, stored)

	var initials []string
	// readInitial captures the visible text on the UI thread.
	readInitial := func() {
		for _, object := range fynetest.LaidOutObjects(view) {
			if text, ok := object.(*canvas.Text); ok && text.Visible() {
				initials = append(initials, text.Text)
			}
		}
	}
	fyne.DoAndWait(readInitial)
	require.Contains(t, initials, "G")
}

// TestEntryDetailUsesFaviconPreview checks the logo inside the detail header.
func TestEntryDetailUsesFaviconPreview(t *testing.T) {
	fynetest.NewTempApp(t)
	installPawTheme(model.ThemeSystem)
	item := detailFixture(t)
	item.Metadata.Favicon = darkFaviconFixture()
	window := fynetest.NewTempWindow(t, nil)
	view, err := NewEntryDetail(context.Background(), item, window, EntryDetailOptions{
		Back:   func() {},
		Edit:   func() {},
		Delete: func() {},
	})
	require.NoError(t, err)
	window.SetContent(view)
	var preview *iconPreview
	for _, object := range fynetest.LaidOutObjects(view) {
		if candidate, ok := object.(*iconPreview); ok {
			preview = candidate
			preview.CreateRenderer().Refresh()
			break
		}
	}
	require.NotNil(t, preview)
	require.Equal(t, pawSize(pawSizeNameDetailIcon), preview.iconSize)
	require.Equal(t, fyne.NewSquareSize(pawSize(pawSizeNameDetailIcon)), preview.icon.Size())
	require.Equal(t, theme.Color(pawColorNameFaviconBackground), preview.background.FillColor)
}

func TestLoginInitialDerivationUsesStableUnicodeVectors(t *testing.T) {
	tests := []struct {
		title      string
		wantLetter string
		wantColor  string
	}{
		{title: "GitHub", wantLetter: "G", wantColor: "green"},
		{title: "  GitHub ", wantLetter: "G", wantColor: "green"},
		{title: "Example", wantLetter: "E", wantColor: "blue"},
		{title: "google", wantLetter: "G", wantColor: "teal"},
		{title: "Market", wantLetter: "M", wantColor: "indigo"},
		{title: "Media", wantLetter: "M", wantColor: "lime"},
		{title: "🔐école", wantLetter: "É", wantColor: "blue"},
		{title: "straße", wantLetter: "S", wantColor: "gray"},
		{title: "123 🔐", wantLetter: "", wantColor: ""},
		{title: "", wantLetter: "", wantColor: ""},
	}
	for _, testCase := range tests {
		t.Run(testCase.title, func(t *testing.T) {
			letter, palette := loginInitial(testCase.title)
			require.Equal(t, testCase.wantLetter, letter)
			require.Equal(t, testCase.wantColor, palette.id)
		})
	}
	letter, palette := loginInitial("  GITHUB  ")
	require.Equal(t, "G", letter)
	require.Equal(t, "green", palette.id)
}

func TestLoginPreviewRendersInitialAndStoredFaviconPriority(t *testing.T) {
	fynetest.NewTempApp(t)
	installPawTheme(model.ThemeSystem)
	preview := newLoginIconPreview("GitHub", nil, pawSize(pawSizeNameDetailIcon))
	renderer := preview.CreateRenderer()
	renderer.Refresh()
	require.NotNil(t, preview.initial)
	require.Equal(t, "G", preview.initial.Text)
	require.True(t, preview.initial.TextStyle.Bold)
	require.Equal(t, fyne.TextAlignCenter, preview.initial.Alignment)
	require.Equal(t, preview.iconSize, preview.initial.TextSize)
	require.Equal(t, theme.Color(theme.ColorNameForeground), preview.initial.Color)
	palette, ok := uiColorPaletteByID("green")
	require.True(t, ok)
	require.Equal(t, uiPaletteColor(palette, false), preview.background.FillColor)

	initial := preview.initial
	preview.SetLogin("GitLab", nil)
	require.Same(t, initial, preview.initial)
	_, updated := loginInitial("GitLab")
	require.Equal(t, uiPaletteColor(updated, false), preview.background.FillColor)

	favicon := darkFaviconFixture()
	preview.SetLogin("GitHub", favicon)
	require.Nil(t, preview.initial)
	require.Same(t, favicon, preview.icon.Resource)
	require.Equal(t, theme.Color(pawColorNameFaviconBackground), preview.background.FillColor)

	preview.SetLogin("GitHub", &model.Favicon{})
	require.NotNil(t, preview.initial, "an empty favicon uses the title initial")
	require.Equal(t, "G", preview.initial.Text)
	preview.SetLogin("123", nil)
	require.Nil(t, preview.initial)
	require.Equal(t, icons.Login.Name(), preview.icon.Resource.Name())
}

func TestLoginPreviewUsesVaultPaletteInLightAndDarkThemes(t *testing.T) {
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		t.Run(variantName(variant), func(t *testing.T) {
			app := fynetest.NewTempApp(t)
			pawTheme := newPawTheme()
			pawTheme.setVariant(variant, true)
			app.Settings().SetTheme(pawTheme)
			preview := newLoginIconPreview("GitHub", nil, pawSize(pawSizeNameDetailIcon))
			renderer := preview.CreateRenderer()
			renderer.Refresh()
			palette, ok := uiColorPaletteByID("green")
			require.True(t, ok)
			require.Equal(t, uiPaletteColor(palette, variant == theme.VariantDark), preview.background.FillColor)
			require.Equal(t, theme.Color(theme.ColorNameForeground), preview.initial.Color)
		})
	}
}

func TestLoginInitialInkIsCentered(t *testing.T) {
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		t.Run(variantName(variant), func(t *testing.T) {
			app := fynetest.NewTempApp(t)
			app.Settings().SetTheme(screenshotTheme{Theme: newPawTheme(), variant: variant})
			view := screenshotLoginInitials()
			window := fynetest.NewTempWindow(t, view)
			window.Resize(fyne.NewSize(400, 120))
			objects := fynetest.LaidOutObjects(view)
			capture := window.Canvas().Capture()
			initials := 0
			for _, object := range objects {
				preview, ok := object.(*iconPreview)
				if !ok || preview.initial == nil {
					continue
				}
				initials++
				pos := app.Driver().AbsolutePositionForObject(preview.background)
				size := preview.background.Size()
				frame := image.Rect(int(pos.X), int(pos.Y), int(pos.X+size.Width), int(pos.Y+size.Height))
				foreground, _, _, _ := preview.initial.Color.RGBA()
				background, _, _, _ := preview.background.FillColor.RGBA()
				// Include antialiased edges with at least one quarter of the text contrast.
				threshold := (foreground + 3*background) / 4
				var ink image.Rectangle
				for y := frame.Min.Y; y < frame.Max.Y; y++ {
					for x := frame.Min.X; x < frame.Max.X; x++ {
						red, _, _, _ := capture.At(x, y).RGBA()
						if (foreground > background && red >= threshold) || (foreground < background && red <= threshold) {
							ink = ink.Union(image.Rect(x, y, x+1, y+1))
						}
					}
				}
				require.False(t, ink.Empty(), "missing initial %s", preview.initial.Text)
				require.True(t, ink.In(frame.Inset(1)), "initial %s reaches the frame edge", preview.initial.Text)
				require.InDelta(t, frame.Min.X+frame.Max.X, ink.Min.X+ink.Max.X, 3, "horizontal center of %s", preview.initial.Text)
				require.InDelta(t, frame.Min.Y+frame.Max.Y, ink.Min.Y+ink.Max.Y, 3, "vertical center of %s", preview.initial.Text)
			}
			require.Equal(t, 16, initials)
		})
	}
}

func TestActionRowReusesLoginIconWithoutRetainingPreviousPreview(t *testing.T) {
	fynetest.NewTempApp(t)
	row := NewActionRow("GitHub", "user@example.com", icons.Login, nil)
	row.SetLeadingObject(container.NewGridWrap(fyne.NewSquareSize(pawSize(pawSizeNameListIconFrame)), newLoginIconPreview("GitHub", nil, pawSize(pawSizeNameListIcon))))
	require.True(t, row.customLeading)

	row.SetContent("Password", "", icons.Password)
	require.False(t, row.customLeading, "an ordinary icon clears a recycled Login initial")
	require.Equal(t, icons.Password.Name(), row.leading.Resource.Name())

	favicon := darkFaviconFixture()
	row.SetContent("GitHub", "user@example.com", favicon)
	require.True(t, row.customLeading, "a stored favicon uses the normal favicon preview")

	row.SetContent("Example", "", icons.Login)
	row.SetLeadingObject(container.NewGridWrap(fyne.NewSquareSize(pawSize(pawSizeNameListIconFrame)), newLoginIconPreview("Example", icons.Login, pawSize(pawSizeNameListIcon))))
	require.True(t, row.customLeading)
	require.Equal(t, icons.Login.Name(), row.leading.Resource.Name())
}

func darkFaviconFixture() *model.Favicon {
	const size = 32
	imageData := image.NewNRGBA(image.Rect(0, 0, size, size))
	black := color.NRGBA{A: 255}
	for y := 7; y < 26; y++ {
		for x := 7; x < 25; x++ {
			dx, dy := x-16, y-16
			if dx*dx+dy*dy <= 90 {
				imageData.SetNRGBA(x, y, black)
			}
		}
	}
	for y := 3; y < 12; y++ {
		for x := 8; x < 14; x++ {
			imageData.SetNRGBA(x, y, black)
		}
		for x := 19; x < 25; x++ {
			imageData.SetNRGBA(x, y, black)
		}
	}
	var encoded bytes.Buffer
	_ = png.Encode(&encoded, imageData)
	return model.NewFavicon("github.com", encoded.Bytes(), "png")
}
