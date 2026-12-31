// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"fmt"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// TestVaultAppearanceIsShownInVaultHeaderAndUnlock checks the vault appearance in both views.
func TestVaultAppearanceIsShownInVaultHeaderAndUnlock(t *testing.T) {
	fynetest.NewTempApp(t)
	appearance := model.VaultAppearance{Icon: "briefcase-business", Color: "green"}
	options := entryListFixture()
	options.VaultAppearance = appearance
	window := fynetest.NewTempWindow(t, NewEntryList(options))
	window.Resize(fyne.NewSize(440, 650))
	require.True(t, hasVaultAppearance(window.Content(), appearance))

	info := model.VaultInfo{ID: "vault-id", Name: "Work", Appearance: appearance}
	window.SetContent(NewUnlockVault(info, nil, UnlockVaultOptions{
		Back:     func() {},
		AddVault: func() {},
	}))
	require.True(t, hasVaultAppearance(window.Content(), appearance))
}

// TestVaultSelectorUsesStandardNavigationRows checks that the selector uses the shared navigation row.
func TestVaultSelectorUsesStandardNavigationRows(t *testing.T) {
	fynetest.NewTempApp(t)
	view := NewSelectVault([]VaultChoice{{Name: "Personal", Open: func() {}}}, func() {})
	window := fynetest.NewTempWindow(t, view)
	window.Resize(fyne.NewSize(440, 650))

	var list *widget.List
	for _, object := range fynetest.LaidOutObjects(view) {
		if candidate, ok := object.(*widget.List); ok {
			list = candidate
			break
		}
	}
	require.NotNil(t, list)
	require.False(t, list.HideSeparators, "vault rows should follow the standard list separator style")
	_, ok := list.CreateItem().(*fyne.Container)
	require.True(t, ok, "the vault list should use the shared navigation row layout")
}

// TestVaultAppearanceCanSelectNoColor checks that the preview can return to the default color.
func TestVaultAppearanceCanSelectNoColor(t *testing.T) {
	fynetest.NewTempApp(t)
	var selected model.VaultAppearance
	view := newVaultAppearanceView(vaultAppearanceOptions{
		Name: "Work",
		Appearance: model.VaultAppearance{
			Icon:  "paw",
			Color: "green",
		},
		Changed: func(appearance model.VaultAppearance) {
			selected = appearance
		},
		Back: func() {},
	})
	var noColor *widget.Button
	for _, object := range fynetest.LaidOutObjects(view) {
		if button, ok := object.(*widget.Button); ok && button.Icon == nil && button.Text == "" {
			noColor = button
			break
		}
	}
	require.NotNil(t, noColor, "the first color option should be the no-color choice")
	fynetest.Tap(noColor)
	require.Equal(t, model.VaultAppearance{Icon: "paw", Color: "none"}, selected)
	require.Equal(t, "none", model.DefaultVaultAppearance().Color)
	require.Equal(t, "paw", model.DefaultVaultAppearance().Icon)
	require.Len(t, vaultIcons, 8)
	require.Equal(t, "paw", vaultIcons[0].id)
	require.Same(t, icons.Paw, vaultIcons[0].resource)
}

// TestVaultAppearanceSwatchesMatchPreviewColors checks that swatches match the vault icon palette.
func TestVaultAppearanceSwatchesMatchPreviewColors(t *testing.T) {
	app := fynetest.NewTempApp(t)
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		app.Settings().SetTheme(variantTheme{Theme: theme.DefaultTheme(), variant: variant})
		view := newVaultAppearanceView(vaultAppearanceOptions{
			Name: "Work",
			Appearance: model.VaultAppearance{
				Icon:  "paw",
				Color: "blue",
			},
			Back: func() {},
		})
		want := vaultIconPalette("blue", variant, app.Settings().Theme()).background
		var found bool
		for _, object := range fynetest.LaidOutObjects(view) {
			circle, ok := object.(*canvas.Circle)
			if ok && circle.FillColor == want {
				found = true
				break
			}
		}
		require.True(t, found, "%s selector swatch should use the preview background color", variant)

		preview := newVaultIcon(model.VaultAppearance{Icon: "paw", Color: "blue"}, vaultIconMedium)
		renderer := fynetest.WidgetRenderer(preview).(*vaultIconRenderer)
		require.Equal(t, want, renderer.background.FillColor)
	}
}

// TestVaultAppearancePreviewHasCompactGapOnNarrowWindow checks preview spacing and alignment as its content and appearance change.
func TestVaultAppearancePreviewHasCompactGapOnNarrowWindow(t *testing.T) {
	app := fynetest.NewTempApp(t)
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		app.Settings().SetTheme(variantTheme{Theme: theme.DefaultTheme(), variant: variant})
		for _, width := range []float32{320, 440} {
			for _, name := range []string{"", "a", "Personal", "A very long vault name that should be truncated to fit the available preview width"} {
				t.Run(fmt.Sprintf("%v/%.0f/%q", variant, width, name), func(t *testing.T) {
					var selected model.VaultAppearance
					view := newVaultAppearanceView(vaultAppearanceOptions{
						Name:       name,
						Appearance: model.DefaultVaultAppearance(),
						Changed:    func(appearance model.VaultAppearance) { selected = appearance },
						Back:       func() {},
					})
					window := fynetest.NewTempWindow(t, view)
					window.Resize(fyne.NewSize(width, 540))
					for step := 0; step < 3; step++ {
						var previewIcon *vaultIcon
						var previewName, caption *widget.Label
						var iconButton, colorButton *widget.Button
						colorCount := 0
						for _, object := range renderedObjects(view) {
							switch object := object.(type) {
							case *vaultIcon:
								if object.size == vaultIconMedium {
									previewIcon = object
								}
							case *widget.Label:
								if object.Text == name && name != "" {
									previewName = object
								}
								if object.Text == "Vault preview" {
									if name == "" && object.Visible() {
										previewName = object
									} else {
										caption = object
									}
								}
							case *widget.Button:
								if object.Icon == icons.BriefcaseBusiness {
									iconButton = object
								}
								if object.Icon == nil && object.Text == "" {
									colorCount++
									if colorCount == 2 {
										colorButton = object
									}
								}
							}
						}
						require.NotNil(t, previewIcon)
						require.NotNil(t, previewName)
						if step > 0 {
							require.Equal(t, selected, previewIcon.appearance)
						}
						size, _ := vaultIconMedium.dimensions()
						require.Equal(t, fyne.NewSquareSize(size), previewIcon.Size())
						require.Equal(t, fyne.TextTruncateEllipsis, previewName.Truncation)
						iconPosition := app.Driver().AbsolutePositionForObject(previewIcon)
						namePosition := app.Driver().AbsolutePositionForObject(previewName)
						gap := namePosition.X - (iconPosition.X + previewIcon.Size().Width)
						require.InDelta(t, theme.Padding()+theme.InnerPadding(), gap, 0.5, "the preview should retain its horizontal text inset")
						require.Greater(t, previewName.Size().Width, width/2)
						require.LessOrEqual(t, namePosition.X+previewName.Size().Width, width)
						require.GreaterOrEqual(t, iconPosition.X, float32(0))
						textBottom := namePosition.Y + previewName.Size().Height
						if name != "" {
							require.NotNil(t, caption)
							require.True(t, caption.Visible())
							require.GreaterOrEqual(t, caption.Size().Width, caption.MinSize().Width)
							lineSize := fyne.MeasureText(caption.Text, caption.Theme().Size(caption.SizeName), caption.TextStyle)
							require.InDelta(t, lineSize.Height, caption.Size().Height, 0.5, "the caption should occupy one unpadded line")
							captionPosition := app.Driver().AbsolutePositionForObject(caption)
							require.InDelta(t, textBottom, captionPosition.Y, 0.5, "the preview labels should sit together")
							require.LessOrEqual(t, captionPosition.X+caption.Size().Width, width)
							textBottom = captionPosition.Y + caption.Size().Height
						}
						require.LessOrEqual(t, textBottom, float32(540))
						require.InDelta(t, iconPosition.Y+previewIcon.Size().Height/2, (namePosition.Y+textBottom)/2, 0.5, "the text block should align with the icon center")
						if step == 0 {
							require.NotNil(t, iconButton)
							fynetest.Tap(iconButton)
							require.Equal(t, "briefcase-business", selected.Icon)
						}
						if step == 1 {
							require.NotNil(t, colorButton)
							fynetest.Tap(colorButton)
							require.NotEqual(t, "none", selected.Color)
						}
					}
				})
			}
		}
	}
}

// TestSecondaryViewsShareHeaderPosition checks header alignment across secondary views.
func TestSecondaryViewsShareHeaderPosition(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	loginEditor := newTestLoginEditor(t, loginEditorFixture(t), false)
	widths := []float32{320, 440}
	views := []struct {
		title string
		view  fyne.CanvasObject
	}{
		{title: "Add vault", view: NewAddVault(AddVaultOptions{
			Back:    func() {},
			Create:  func() {},
			Restore: func() {},
			Clone:   func() {},
		})},
		{title: "Create new vault", view: NewCreateVault(CreateVaultOptions{
			Back:   func() {},
			Create: func(string, string, model.VaultAppearance, int) error { return nil },
		})},
		{
			title: "Vault appearance",
			view: newVaultAppearanceView(vaultAppearanceOptions{
				Name:       "Personal",
				Appearance: model.DefaultVaultAppearance(),
				Back:       func() {},
			}),
		},
		{title: "Restore from backup", view: auditPage("Restore from backup", func() {}, container.NewVScroll(container.NewVBox()))},
		{title: "Password Audit", view: auditPage("Password Audit", func() {}, container.NewVScroll(container.NewVBox()))},
		{title: "Settings", view: NewSettingsView(nil, nil, window).View},
		{
			title: "Vault settings",
			view: NewVaultSettingsView(VaultSettingsOptions{
				Name:           "Personal",
				Appearance:     model.DefaultVaultAppearance(),
				Edit:           func() {},
				ChangePassword: func() {},
				DeleteVault:    func() {},
				Back:           func() {},
			}),
		},
		{title: "Edit login", view: loginEditor.View},
	}
	for _, width := range widths {
		window.Resize(fyne.NewSize(width, 800))
		var expectedBack, expectedTitle fyne.Position
		for index, page := range views {
			window.SetContent(page.view)
			var backPosition, titlePosition fyne.Position
			var foundBack, foundTitle bool
			for _, object := range fynetest.LaidOutObjects(page.view) {
				switch object := object.(type) {
				case *widget.Button:
					if object.Icon == icons.Back {
						backPosition = fyne.CurrentApp().Driver().AbsolutePositionForObject(object)
						foundBack = true
					}
				case *iconButton:
					if object.Icon == icons.Back {
						backPosition = fyne.CurrentApp().Driver().AbsolutePositionForObject(object)
						foundBack = true
					}
				case *widget.Label:
					if object.Text == page.title {
						titlePosition = fyne.CurrentApp().Driver().AbsolutePositionForObject(object)
						foundTitle = true
					}
				}
			}
			require.True(t, foundBack, "%s back button should be in the shared header", page.title)
			require.True(t, foundTitle, "%s title should be in the shared header", page.title)
			if index == 0 {
				expectedBack, expectedTitle = backPosition, titlePosition
				continue
			}
			require.Equal(t, expectedBack, backPosition, "%s back position at width %g", page.title, width)
			require.Equal(t, expectedTitle, titlePosition, "%s title position at width %g", page.title, width)
		}
	}
}

// TestDefaultVaultAppearanceUsesPawIconAndThemeSurface checks the default icon and theme surface.
func TestDefaultVaultAppearanceUsesPawIconAndThemeSurface(t *testing.T) {
	app := fynetest.NewTempApp(t)
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		app.Settings().SetTheme(variantTheme{Theme: theme.DefaultTheme(), variant: variant})
		view := newVaultIcon(model.DefaultVaultAppearance(), vaultIconLarge)
		renderer := fynetest.WidgetRenderer(view).(*vaultIconRenderer)
		renderer.Layout(view.MinSize())
		palette := vaultIconPalette("none", variant, view.Theme())
		require.Equal(t, palette.background, renderer.background.FillColor)
		require.Equal(t, fyne.NewSquareSize(80), renderer.MinSize())
		require.Equal(t, fyne.NewSquareSize(44), renderer.image.Size())
		require.Equal(t, float32(16), renderer.background.CornerRadius)
		wantResource := icons.PawLight
		if variant == theme.VariantDark {
			wantResource = icons.PawDark
		}
		require.Equal(t, wantResource.Name(), renderer.image.Resource.Name())
	}
}

// TestVaultIconVariantsUsePastelThemePalette checks the vault icon palette across sizes and themes.
func TestVaultIconVariantsUsePastelThemePalette(t *testing.T) {
	app := fynetest.NewTempApp(t)
	variants := []struct {
		size      vaultIconSize
		container float32
		glyph     float32
	}{
		{size: vaultIconLarge, container: 80, glyph: 44},
		{size: vaultIconMedium, container: 40, glyph: 24},
		{size: vaultIconSmall, container: 28, glyph: 18},
	}
	for _, themeVariant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		app.Settings().SetTheme(variantTheme{Theme: theme.DefaultTheme(), variant: themeVariant})
		for _, sizes := range variants {
			icon := newVaultIcon(model.VaultAppearance{Icon: "briefcase-business", Color: "blue"}, sizes.size)
			renderer := fynetest.WidgetRenderer(icon).(*vaultIconRenderer)
			renderer.Layout(icon.MinSize())
			palette := vaultIconPalette("blue", themeVariant, icon.Theme())
			require.Equal(t, fyne.NewSquareSize(sizes.container), renderer.MinSize())
			require.Equal(t, fyne.NewSquareSize(sizes.glyph), renderer.image.Size())
			require.Equal(t, sizes.container*0.2, renderer.background.CornerRadius)
			require.Equal(t, palette.background, renderer.background.FillColor)
			require.Equal(t, vaultIconResource("briefcase-business").Name(), renderer.image.Resource.Name())
		}
	}
}

// hasVaultAppearance reports whether the view displays the expected vault appearance.
func hasVaultAppearance(view fyne.CanvasObject, want model.VaultAppearance) bool {
	for _, object := range fynetest.LaidOutObjects(view) {
		if icon, ok := object.(*vaultIcon); ok && icon.appearance == want {
			return true
		}
	}
	return false
}

func TestVaultSelectorGolden(t *testing.T) {
	for _, variant := range []fyne.ThemeVariant{theme.VariantLight, theme.VariantDark} {
		t.Run(variantName(variant), func(t *testing.T) {
			assertViewGolden(t, "vault-selector-"+variantName(variant)+".png", variant, fyne.NewSize(440, 650), selectorPreview)
		})
	}
}

// TestVaultSelectorInteractions checks that selecting a vault invokes its open action.
func TestVaultSelectorInteractions(t *testing.T) {
	fynetest.NewTempApp(t)
	opened := ""
	window := fynetest.NewTempWindow(t, NewSelectVault([]VaultChoice{
		{Name: "Personal", Open: func() { opened = "Personal" }},
		{Name: "Work", Open: func() { opened = "Work" }},
		{Name: "Archive", Unlocked: true, Open: func() { opened = "Archive" }},
	}, func() {}))
	window.Resize(fyne.NewSize(440, 650))
	for _, object := range fynetest.LaidOutObjects(window.Content()) {
		if list, ok := object.(*widget.List); ok {
			list.Select(1)
			require.Equal(t, "Work", opened)
			list.Select(2)
			require.Equal(t, "Archive", opened)
			return
		}
	}
	t.Fatal("vault list was not rendered")
}

func selectorPreview() fyne.CanvasObject {
	return NewSelectVault([]VaultChoice{
		{Name: "Personal", Open: func() {}},
		{Name: "Work", Open: func() {}},
		{Name: "Archive", Unlocked: true, Open: func() {}},
	}, func() {})
}

// assertViewGolden compares a themed view at the requested size with its reference image.
func assertViewGolden(t *testing.T, golden string, variant fyne.ThemeVariant, size fyne.Size, view func() fyne.CanvasObject) {
	t.Helper()
	app := fynetest.NewTempApp(t)
	app.Settings().SetTheme(variantTheme{Theme: theme.DefaultTheme(), variant: variant})
	window := fynetest.NewTempWindow(t, view())
	window.Resize(size)
	fynetest.AssertImageMatches(t, golden, window.Canvas().Capture())
}

func variantName(variant fyne.ThemeVariant) string {
	if variant == theme.VariantDark {
		return "dark"
	}
	return "light"
}
