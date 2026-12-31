// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"image/color"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

const countdownCircle = 360

type totpCountdown struct {
	widget.BaseWidget
	track     *canvas.Arc
	sweep     *canvas.Arc
	seconds   *canvas.Text
	period    uint16
	remaining int64
}

func newTOTPCountdown() *totpCountdown {
	countdown := &totpCountdown{
		track:   canvas.NewArc(0, countdownCircle, 0, color.Transparent),
		sweep:   canvas.NewArc(0, 0, 0, color.Transparent),
		seconds: canvas.NewText("", color.Transparent),
	}
	countdown.seconds.Alignment = fyne.TextAlignCenter
	countdown.ExtendBaseWidget(countdown)
	return countdown
}

func (c *totpCountdown) setPeriod(period uint16, now time.Time) {
	if c.period != period {
		c.period = period
		c.remaining = 0
	}
	if period == 0 {
		c.Hide()
		c.seconds.Text = ""
		c.sweep.EndAngle = 0
		return
	}
	c.updateAt(now)
	c.Show()
}

func (c *totpCountdown) updateAt(now time.Time) {
	period := int64(c.period)
	if period == 0 {
		return
	}
	remaining := period - now.Unix()%period
	if c.remaining == remaining {
		return
	}
	c.remaining = remaining
	c.seconds.Text = strconv.FormatInt(remaining, 10)
	c.sweep.EndAngle = countdownCircle * float32(remaining) / float32(period)
	c.seconds.Refresh()
	c.sweep.Refresh()
}

func (c *totpCountdown) AccessibilityLabel() string { return c.seconds.Text + " seconds remaining" }

func (*totpCountdown) AccessibilityRole() fyne.AccessibleRole { return fyne.AccessibleRoleText }

func (c *totpCountdown) CreateRenderer() fyne.WidgetRenderer {
	renderer := &totpCountdownRenderer{
		objects:   []fyne.CanvasObject{c.track, c.sweep, c.seconds},
		countdown: c,
	}
	renderer.Refresh()
	return renderer
}

type totpCountdownRenderer struct {
	objects   []fyne.CanvasObject
	countdown *totpCountdown
	size      fyne.Size
}

func (r *totpCountdownRenderer) MinSize() fyne.Size { return r.size }

func (r *totpCountdownRenderer) Objects() []fyne.CanvasObject { return r.objects }

func (*totpCountdownRenderer) Destroy() {}

func (r *totpCountdownRenderer) Layout(size fyne.Size) {
	diameter := min(r.size.Width, size.Width, size.Height)
	square := fyne.NewSquareSize(diameter)
	position := fyne.NewPos((size.Width-diameter)/2, (size.Height-diameter)/2)
	c := r.countdown
	c.track.Resize(square)
	c.track.Move(position)
	c.sweep.Resize(square)
	c.sweep.Move(position)
	height := c.seconds.MinSize().Height
	c.seconds.Resize(fyne.NewSize(diameter, height))
	c.seconds.Move(fyne.NewPos(position.X, (size.Height-height)/2))
}

func (r *totpCountdownRenderer) Refresh() {
	c := r.countdown
	th := c.Theme()
	variant := fyne.CurrentApp().Settings().ThemeVariant()
	c.seconds.TextSize = th.Size(captionStyle.size)
	c.seconds.TextStyle = captionStyle.weight
	c.seconds.FontSource = th.Font(c.seconds.TextStyle)
	c.seconds.Color = th.Color(theme.ColorNameForeground, variant)
	padding := th.Size(theme.SizeNamePadding)
	// Vault periods can occupy five digits. Reserve room for them at the
	// current theme scale so the ring stays the same size throughout a tick.
	digits, _ := fyne.CurrentApp().Driver().RenderedTextSize("88888", c.seconds.TextSize, c.seconds.TextStyle, c.seconds.FontSource)
	diameter := max(pawSize(pawSizeNameListIconFrame), digits.Width+2*padding)
	r.size = fyne.NewSquareSize(diameter)
	c.track.CutoutRatio = 1 - padding/diameter
	c.sweep.CutoutRatio = c.track.CutoutRatio
	c.track.FillColor = th.Color(theme.ColorNameDisabled, variant)
	c.sweep.FillColor = th.Color(theme.ColorNamePrimary, variant)
	r.Layout(c.Size())
	c.track.Refresh()
	c.sweep.Refresh()
	c.seconds.Refresh()
}
