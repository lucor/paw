// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidateOptionalDate(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		value   string
		invalid bool
	}{
		{name: "empty"},
		{name: "calendar date", value: "2026-03-01"},
		{name: "impossible date", value: "2026-02-30", invalid: true},
		{name: "non-padded date", value: "2026-3-1", invalid: true},
		{name: "trailing space", value: "2026-03-01 ", invalid: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			err := ValidateOptionalDate(testCase.value)
			if testCase.invalid {
				require.ErrorContains(t, err, "invalid date")
				return
			}
			require.NoError(t, err)
		})
	}
}
