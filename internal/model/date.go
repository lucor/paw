// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"errors"
	"time"
)

// ValidateOptionalDate accepts an empty value or an exact calendar date.
func ValidateOptionalDate(value string) error {
	if value == "" {
		return nil
	}
	date, err := time.Parse(time.DateOnly, value)
	if err != nil || date.Format(time.DateOnly) != value {
		return errors.New("invalid date")
	}
	return nil
}

// ValidateOptionalYearMonth accepts an empty value or an exact year and month.
func ValidateOptionalYearMonth(value string) error {
	if value == "" {
		return nil
	}
	date, err := time.Parse("2006-01", value)
	if err != nil || date.Format("2006-01") != value {
		return errors.New("invalid year-month")
	}
	return nil
}
