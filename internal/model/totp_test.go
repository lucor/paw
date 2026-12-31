// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"encoding/base32"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/paw"
)

// TestGenerateTOTPCodeMatchesRFCVectors checks all supported hashes at a fixed time.
func TestGenerateTOTPCodeMatchesRFCVectors(t *testing.T) {
	now := time.Unix(59, 0).UTC()
	for _, test := range []struct {
		name      string
		algorithm string
		secretLen int
		want      string
	}{
		{"sha1", "sha1", 20, "94287082"},
		{"sha256", "sha256", 32, "46119246"},
		{"sha512", "sha512", 64, "90693936"},
	} {
		t.Run(test.name, func(t *testing.T) {
			secretBytes := []byte(strings.Repeat("1234567890", test.secretLen/10) + "1234567890"[:test.secretLen%10])
			credential := cxf.TOTP{
				Secret:    base32.StdEncoding.EncodeToString(secretBytes),
				Algorithm: test.algorithm,
				Period:    30,
				Digits:    8,
			}
			got, err := GenerateTOTPCode(credential, now)
			require.NoError(t, err)
			require.Equal(t, test.want, got)
		})
	}
}

// TestGenerateTOTPCodeAcceptsStoredDigitsAndPeriods covers digit limits and imported periods.
func TestGenerateTOTPCodeAcceptsStoredDigitsAndPeriods(t *testing.T) {
	now := time.Unix(1_700_000_000, 0).UTC()
	for _, digits := range []uint16{uint16(paw.TOTPDigitsMinimum), uint16(paw.TOTPDigitsMaximum)} {
		for _, period := range []uint16{
			uint16(paw.TOTPIntervalMinimum),
			uint16(paw.TOTPIntervalDefault),
			47,
			uint16(paw.TOTPIntervalMaximum),
			61,
		} {
			code, err := GenerateTOTPCode(cxf.TOTP{
				Secret:    "JBSWY3DPEHPK3PXP",
				Algorithm: "sha1",
				Digits:    digits,
				Period:    period,
			}, now)
			require.NoError(t, err)
			require.Len(t, code, int(digits))
		}
	}
}

// TestGenerateTOTPCodeRejectsInvalidStoredParameters checks stored values without editor limits.
func TestGenerateTOTPCodeRejectsInvalidStoredParameters(t *testing.T) {
	for _, credential := range []cxf.TOTP{
		{Algorithm: "sha1", Period: 30, Digits: 6},
		{Secret: "!", Algorithm: "sha1", Period: 30, Digits: 6},
		{Secret: "JBSWY3DPEHPK3PXP", Algorithm: "md5", Period: 30, Digits: 6},
		{Secret: "JBSWY3DPEHPK3PXP", Algorithm: "SHA1", Period: 30, Digits: 6},
		{Secret: "JBSWY3DPEHPK3PXP", Algorithm: "sha1", Period: 0, Digits: 6},
		{Secret: "JBSWY3DPEHPK3PXP", Algorithm: "sha1", Period: 30, Digits: 0},
		{Secret: "JBSWY3DPEHPK3PXP", Algorithm: "sha1", Period: 30, Digits: uint16(paw.TOTPDigitsMinimum - 1)},
		{Secret: "JBSWY3DPEHPK3PXP", Algorithm: "sha1", Period: 30, Digits: uint16(paw.TOTPDigitsMaximum + 1)},
	} {
		_, err := GenerateTOTPCode(credential, time.Unix(1_700_000_000, 0))
		require.Error(t, err)
	}
}
