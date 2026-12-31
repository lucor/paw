// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"fyne.io/fyne/v2/widget"
)

// LoginURLEntry is an editable website whose text is preserved while editing.
type LoginURLEntry struct {
	widget.Entry
	onFocusLost func()
}

// NewLoginURLEntry creates a website entry.
func NewLoginURLEntry(value string) *LoginURLEntry {
	e := &LoginURLEntry{}
	e.ExtendBaseWidget(e)
	e.SetText(value)
	e.OnSubmitted = func(string) { e.FocusLost() }
	return e
}

// FocusLost notifies the editor without rewriting the user's input.
func (e *LoginURLEntry) FocusLost() {
	e.Entry.FocusLost()
	if e.onFocusLost != nil {
		e.onFocusLost()
	}
}
