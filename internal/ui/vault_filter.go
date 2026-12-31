// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import "go.lucor.dev/paw/internal/model"

// vaultFilterOptions stores the current item-list filters for one vault.
type vaultFilterOptions struct {
	Name     string
	ItemType model.ItemType
	Tag      string
}
