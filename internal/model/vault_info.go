// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"fmt"
)

// VaultInfo contains the storage ID and public details shown to users.
type VaultInfo struct {
	// ID is the vault's canonical Base64url identifier.
	ID string
	// Name is the display name.
	Name string
	// Appearance contains the public icon and color identifiers.
	Appearance VaultAppearance
	// BrowserIntegrationEnabled is the local browser integration preference.
	BrowserIntegrationEnabled bool
}

// VaultAppearance contains public stable identifiers for displaying a vault.
type VaultAppearance struct {
	Icon  string
	Color string
}

// DefaultVaultAppearance returns Paw's appearance for vaults without customization.
func DefaultVaultAppearance() VaultAppearance {
	return VaultAppearance{Icon: "paw", Color: "none"}
}

// NormalizeVaultAppearance replaces unsupported identifiers with Paw defaults.
func NormalizeVaultAppearance(appearance VaultAppearance) VaultAppearance {
	if !isVaultAppearanceIcon(appearance.Icon) {
		appearance.Icon = "paw"
	}
	if !isVaultAppearanceColor(appearance.Color) {
		appearance.Color = "none"
	}
	return appearance
}

func isVaultAppearanceIcon(icon string) bool {
	switch icon {
	case "paw", "vault", "briefcase-business", "house", "archive", "shield", "folder", "key-round", "laptop":
		return true
	default:
		return false
	}
}

func isVaultAppearanceColor(color string) bool {
	switch color {
	case "none", "gray", "blue", "green", "purple", "orange", "red",
		"teal", "pink", "yellow", "indigo", "cyan", "lime":
		return true
	default:
		return false
	}
}

// FindVaultInfo resolves an ID or an exact display name.
func FindVaultInfo(vaults []VaultInfo, value string) (VaultInfo, error) {
	for _, vault := range vaults {
		if vault.ID == value || vault.Name == value {
			return vault, nil
		}
	}
	return VaultInfo{}, fmt.Errorf("vault %q does not exist", value)
}
