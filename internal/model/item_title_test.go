// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import "testing"

func TestValidateItemTitle(t *testing.T) {
	for _, title := range []string{"", " \t\n", string([]byte{0xff})} {
		if ValidateItemTitle(title) == nil {
			t.Errorf("expected invalid title %q", title)
		}
	}
	for _, title := range []string{"ordinary", " /a//../ ", "/"} {
		if err := ValidateItemTitle(title); err != nil {
			t.Errorf("title %q: %v", title, err)
		}
	}
}
