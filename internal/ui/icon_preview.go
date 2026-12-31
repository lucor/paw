// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"bytes"
	"hash/fnv"
	"image/color"
	"strings"
	"unicode"
	"unicode/utf8"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/favicon"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/ui/assets/icons"
	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// iconPreview frames an entry icon, favicon, or Login initial with a theme-aware background.
type iconPreview struct {
	widget.BaseWidget
	background *canvas.Rectangle
	icon       *widget.Icon
	initial    *canvas.Text
	content    *fyne.Container
	iconSize   float32
	favicon    bool
	palette    uiColorPalette
}

func newIconPreview(resource fyne.Resource) *iconPreview {
	return newIconPreviewWithIconSize(resource, pawSize(pawSizeNameDetailIcon))
}

func newIconPreviewWithIconSize(resource fyne.Resource, iconSize float32) *iconPreview {
	if resource == nil {
		resource = icons.Globe
	}
	preview := &iconPreview{
		background: canvas.NewRectangle(color.Transparent),
		icon:       widget.NewIcon(resource),
		iconSize:   iconSize,
		favicon:    isFaviconWithData(resource),
	}
	preview.ExtendBaseWidget(preview)
	return preview
}

// newLoginListIconFrame creates the fixed-size icon frame used in Login lists.
func newLoginListIconFrame(title string, resource fyne.Resource) fyne.CanvasObject {
	preview := newLoginIconPreview(title, resource, pawSize(pawSizeNameListIcon))
	return container.NewGridWrap(fyne.NewSquareSize(pawSize(pawSizeNameListIconFrame)), preview)
}

// newLoginNavigationIcon creates the padded icon area used beside Login navigation rows.
func newLoginNavigationIcon(title string, resource fyne.Resource) fyne.CanvasObject {
	frame := newLoginListIconFrame(title, resource)
	return container.NewGridWrap(fyne.NewSquareSize(pawSize(pawSizeNameListIconArea)), container.NewCenter(frame))
}

// newLoginIconPreview creates a Login preview using its title and optional stored favicon.
func newLoginIconPreview(title string, resource fyne.Resource, iconSize float32) *iconPreview {
	preview := newIconPreviewWithIconSize(icons.Login, iconSize)
	favicon, _ := resource.(*model.Favicon)
	preview.SetLogin(title, favicon)
	return preview
}

func (f *iconPreview) SetResource(resource fyne.Resource) {
	if resource == nil {
		resource = icons.Globe
	}
	f.favicon = isFaviconWithData(resource)
	f.initial = nil
	f.icon.Show()
	f.icon.SetResource(resource)
	f.refreshDisplay()
}

// visibleLoginFavicon reports whether a stored logo can replace the initial.
func visibleLoginFavicon(logo *model.Favicon) bool {
	return logo.HasData() && (logo.Format != "png" || favicon.VisiblePNG(logo.Data))
}

// SetLogin uses a visible favicon, then a title initial, then the generic Login icon.
func (f *iconPreview) SetLogin(title string, logo *model.Favicon) {
	if visibleLoginFavicon(logo) {
		f.SetResource(logo)
		return
	}
	letter, palette := loginInitial(title)
	if letter == "" {
		f.SetResource(icons.Login)
		return
	}
	if f.initial != nil && f.initial.Text == letter {
		if f.palette != palette {
			f.palette = palette
			f.Refresh()
		}
		return
	}
	f.favicon = false
	f.palette = palette
	f.icon.Hide()
	f.initial = canvas.NewText(letter, theme.Color(theme.ColorNameForeground))
	f.initial.TextSize = f.iconSize
	f.initial.TextStyle = fyne.TextStyle{Bold: true}
	f.initial.Alignment = fyne.TextAlignCenter
	f.refreshDisplay()
}

func (f *iconPreview) refreshDisplay() {
	if f.content != nil {
		f.content.Objects[1] = f.displayObject()
	}
	f.Refresh()
}

func isFaviconWithData(resource fyne.Resource) bool {
	favicon, _ := resource.(*model.Favicon)
	return favicon.HasData()
}

func (f *iconPreview) CreateRenderer() fyne.WidgetRenderer {
	f.content = container.NewStack(f.background, f.displayObject())
	return &iconPreviewRenderer{WidgetRenderer: widget.NewSimpleRenderer(f.content), preview: f}
}

// displayObject returns the initial when present and otherwise the current icon.
func (f *iconPreview) displayObject() fyne.CanvasObject {
	if f.initial != nil {
		return f.initialObject()
	}
	return f.iconObject()
}

// iconObject keeps site logos at the detail size even in compact list rows.
func (f *iconPreview) iconObject() fyne.CanvasObject {
	size := f.iconSize
	if f.favicon {
		size = pawSize(pawSizeNameDetailIcon)
	}
	return container.NewCenter(container.NewGridWrap(fyne.NewSquareSize(size), f.icon))
}

func (f *iconPreview) initialObject() fyne.CanvasObject {
	return container.New(&loginInitialLayout{text: f.initial}, f.initial)
}

type loginInitialLayout struct {
	text      *canvas.Text
	fontData  []byte
	inkCenter fyne.Position
	measured  bool
	hasBounds bool
}

func (l *loginInitialLayout) MinSize([]fyne.CanvasObject) fyne.Size {
	return fyne.NewSquareSize(l.text.TextSize)
}

func (l *loginInitialLayout) Layout(_ []fyne.CanvasObject, size fyne.Size) {
	textSize := l.text.MinSize()
	l.text.Resize(textSize)
	fontSource := theme.CurrentForWidget(l.text).Font(l.text.TextStyle)
	var fontData []byte
	if fontSource != nil {
		fontData = fontSource.Content()
	}
	if !l.measured || !bytes.Equal(l.fontData, fontData) {
		l.fontData = fontData
		l.inkCenter, l.hasBounds = loginInitialInkCenter(l.text, fontSource)
		l.measured = true
	}
	center := l.inkCenter
	if !l.hasBounds {
		// Fyne can resolve additional system fonts internally for missing glyphs.
		center = fyne.NewPos(textSize.Width/2, textSize.Height/2)
	}
	l.text.Move(fyne.NewPos(size.Width/2-center.X, size.Height/2-center.Y))
}

// loginInitialInkCenter measures the outline relative to Fyne's drawing origin.
// The font bounds are relative to the baseline, which Fyne places below that origin.
func loginInitialInkCenter(text *canvas.Text, source fyne.Resource) (fyne.Position, bool) {
	letter, _ := utf8.DecodeRuneInString(text.Text)
	for _, resource := range []fyne.Resource{source, theme.DefaultTextBoldFont(), theme.DefaultSymbolFont()} {
		if resource == nil {
			continue
		}
		face, err := sfnt.Parse(resource.Content())
		if err != nil {
			return fyne.Position{}, false
		}
		var buffer sfnt.Buffer
		glyph, err := face.GlyphIndex(&buffer, letter)
		if err != nil || glyph == 0 {
			continue
		}
		unit := float32(fixed.I(1))
		bounds, _, err := face.GlyphBounds(&buffer, glyph, fixed.Int26_6(text.TextSize*unit), font.HintingNone)
		if err != nil || bounds.Empty() {
			return fyne.Position{}, false
		}
		_, baseline := fyne.CurrentApp().Driver().RenderedTextSize(text.Text, text.TextSize, text.TextStyle, resource)
		return fyne.NewPos(float32(bounds.Min.X+bounds.Max.X)/(2*unit), baseline+float32(bounds.Min.Y+bounds.Max.Y)/(2*unit)), true
	}
	return fyne.Position{}, false
}

// loginInitial returns the first Unicode letter in title, uppercased, and its palette entry.
// It hashes the trimmed, lowercased full title with FNV-1a, so equivalent titles select
// the same palette entry regardless of item order. Go's Unicode casing is
// locale-independent.
func loginInitial(title string) (string, uiColorPalette) {
	var letter string
	for _, value := range title {
		if unicode.IsLetter(value) {
			letter = string(unicode.ToUpper(value))
			break
		}
	}
	if letter == "" {
		return "", uiColorPalette{}
	}

	normalized := strings.ToLower(strings.TrimSpace(title))
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(normalized))
	palette := uiColorPalettes[hash.Sum32()%uint32(len(uiColorPalettes))]
	return letter, palette
}

type iconPreviewRenderer struct {
	fyne.WidgetRenderer
	preview *iconPreview
}

func (r *iconPreviewRenderer) Refresh() {
	if r.preview.initial != nil {
		variant := theme.VariantLight
		if app := fyne.CurrentApp(); app != nil {
			variant = app.Settings().ThemeVariant()
		}
		r.preview.background.FillColor = uiPaletteColor(r.preview.palette, isDarkTheme(r.preview.Theme(), variant))
		r.preview.initial.Color = theme.Color(theme.ColorNameForeground)
		r.preview.initial.Refresh()
	} else if r.preview.favicon {
		r.preview.background.FillColor = theme.Color(pawColorNameFaviconBackground)
	} else {
		r.preview.background.FillColor = theme.Color(theme.ColorNameInputBackground)
	}
	r.preview.background.CornerRadius = theme.Size(theme.SizeNameButtonRadius)
	r.preview.background.Refresh()
	r.WidgetRenderer.Refresh()
}
