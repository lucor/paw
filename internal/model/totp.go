// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"time"

	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/otp"
)

// GenerateTOTPCode validates a stored credential and creates its code at now.
// CLI, GUI, and browser use this rule so imported settings work the same way.
func GenerateTOTPCode(credential cxf.TOTP, now time.Time) (string, error) {
	hasher, key, err := ValidateTOTP(credential)
	if err != nil {
		return "", err
	}
	return otp.TOTP(hasher, key, now.UTC(), int(credential.Period), int(credential.Digits))
}
