// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"testing"

	fynetest "fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/require"
)

func TestLoginURLEntryPreservesTextOnFocusLoss(t *testing.T) {
	fynetest.NewTempApp(t)
	entry := NewLoginURLEntry("example.com")
	entry.FocusLost()
	require.Equal(t, "example.com", entry.Text)
}
