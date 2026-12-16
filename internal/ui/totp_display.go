// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"fmt"
	"hash"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/otp"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// TOTPDisplay shows a code, a countdown, and a copy button.
type TOTPDisplay struct {
	settings  cxf.TOTP
	code      *widget.Label
	progress  *widget.ProgressBar
	copy      *iconButton
	codeValue string
	remaining int
	counter   int64
}

// newTOTPDisplay builds the compact TOTP row used by Login Detail and Codes.
func newTOTPDisplay(credential cxf.TOTP) (*TOTPDisplay, bool) {
	display := newTOTPDisplayWidgets()
	display.settings = credential
	if !display.Update() {
		return nil, false
	}
	return display, true
}

func totpHasher(credential cxf.TOTP) func() hash.Hash {
	if credential.Secret == "" || credential.Period == 0 || credential.Digits == 0 {
		return nil
	}
	switch credential.Algorithm {
	case "sha1", "sha256", "sha512":
		return paw.TOTPHash(strings.ToUpper(credential.Algorithm)).Hasher()
	default:
		return nil
	}
}

func newTOTPDisplayWidgets() *TOTPDisplay {
	display := &TOTPDisplay{
		code:     newText("", headingStyle),
		progress: widget.NewProgressBar(),
	}
	display.progress.TextFormatter = func() string { return fmt.Sprintf("%ds", display.remaining) }
	display.copy = newIconButton("Copy verification code", icons.Copy, func() {
		if display.Update() {
			detailCopy("Verification code", display.Value())
		}
	})
	return display
}

// View returns the code and countdown on a single expanding row.
func (d *TOTPDisplay) View() fyne.CanvasObject {
	progress := container.New(layout.NewCustomPaddedVBoxLayout(0), layout.NewSpacer(), d.progress, layout.NewSpacer())
	return container.NewBorder(nil, nil, d.code, container.NewCenter(d.copy), progress)
}

// Update calculates the current code and remaining period seconds.
func (d *TOTPDisplay) Update() bool {
	return d.updateAt(time.Now())
}

func (d *TOTPDisplay) updateAt(now time.Time) bool {
	if d.settings.Secret == "" {
		return false
	}
	period := int64(d.settings.Period)
	if period == 0 {
		return false
	}
	counter := now.Unix() / period
	// The code stays the same until the next period starts.
	if d.codeValue == "" || d.counter != counter {
		hasher := totpHasher(d.settings)
		if hasher == nil {
			return false
		}
		value, err := otp.TOTPFromBase32(hasher, d.settings.Secret, now, int(period), int(d.settings.Digits))
		if err != nil {
			d.codeValue = ""
			d.code.SetText("")
			return false
		}
		d.counter = counter
		d.codeValue = value
		d.code.SetText(formatTOTPCode(value))
	}
	remaining := int(period - now.Unix()%period)
	if d.remaining != remaining || d.progress.Value != float64(remaining)/float64(period) {
		d.remaining = remaining
		d.progress.SetValue(float64(remaining) / float64(period))
	}
	return true
}

// Value returns the current code without spaces.
func (d *TOTPDisplay) Value() string { return d.codeValue }

// Run refreshes the display once a second until its view is closed.
func (d *TOTPDisplay) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			fyne.Do(func() {
				if ctx.Err() == nil {
					d.Update()
				}
			})
		}
	}
}

// Clear removes the code and its settings from the row.
func (d *TOTPDisplay) Clear() {
	d.settings = cxf.TOTP{}
	d.codeValue = ""
	d.remaining = 0
	d.code.SetText("")
	d.progress.SetValue(0)
}

func formatTOTPCode(value string) string {
	if len(value) < 6 || len(value)%2 != 0 {
		return value
	}
	middle := len(value) / 2
	return value[:middle] + " " + value[middle:]
}
