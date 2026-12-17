// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/otp"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// TOTPDisplay shows a code, a countdown, and a copy button.
type TOTPDisplay struct {
	settings  cxf.TOTP
	code      *widget.Label
	countdown *totpCountdown
	copy      *iconButton
	codeValue string
	counter   int64
}

// newTOTPDisplay builds the code and countdown for Login Detail.
func newTOTPDisplay(credential cxf.TOTP) (*TOTPDisplay, bool) {
	display := newTOTPCodeDisplay(headingStyle)
	display.countdown = newTOTPCountdown()
	display.settings = credential
	if !display.Update() {
		return nil, false
	}
	return display, true
}

func newTOTPCodeDisplay(style textStyle) *TOTPDisplay {
	display := &TOTPDisplay{code: newText("", style)}
	display.copy = newIconButton("Copy verification code", icons.Copy, func() {
		now := time.Now()
		if display.countdown != nil {
			if display.updateAt(now) {
				detailCopy("Verification code", display.Value())
			}
			return
		}
		// Copy the current code while the list and group indicator stay on
		// their shared tick.
		if value, _ := display.codeAt(now); value != "" {
			detailCopy("Verification code", value)
		}
	})
	return display
}

// View returns the code and countdown on a single expanding row.
func (d *TOTPDisplay) View() fyne.CanvasObject {
	actions := container.NewHBox(d.countdown, container.NewCenter(d.copy))
	return container.NewBorder(nil, nil, d.code, actions)
}

// Update calculates the current code and remaining period seconds.
func (d *TOTPDisplay) Update() bool {
	return d.updateAt(time.Now())
}

func (d *TOTPDisplay) updateAt(now time.Time) bool {
	value, counter := d.codeAt(now)
	if value == "" {
		if d.codeValue != "" {
			d.codeValue = ""
			d.code.SetText("")
		}
		return false
	}
	d.counter = counter
	if d.codeValue != value {
		d.codeValue = value
		if formatted := formatTOTPCode(value); d.code.Text != formatted {
			d.code.SetText(formatted)
		}
	}
	if d.countdown != nil {
		d.countdown.setPeriod(d.settings.Period, now)
	}
	return true
}

func (d *TOTPDisplay) codeAt(now time.Time) (string, int64) {
	period := int64(d.settings.Period)
	if period == 0 {
		return "", 0
	}
	counter := now.Unix() / period
	// Decode the key only when a new code is needed.
	if d.codeValue != "" && d.counter == counter {
		return d.codeValue, counter
	}
	hasher, key, err := model.ValidateTOTP(d.settings)
	if err != nil {
		return "", 0
	}
	value, err := otp.TOTP(hasher, key, now, int(period), int(d.settings.Digits))
	if err != nil {
		return "", 0
	}
	return value, counter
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
	d.counter = 0
	if d.code.Text != "" {
		d.code.SetText("")
	}
	if d.countdown != nil {
		d.countdown.setPeriod(0, time.Time{})
	}
}

func formatTOTPCode(value string) string {
	if len(value) < 6 || len(value)%2 != 0 {
		return value
	}
	middle := len(value) / 2
	return value[:middle] + " " + value[middle:]
}
