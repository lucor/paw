// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"errors"
	"os"

	"go.lucor.dev/paw/internal/model"
)

// migrateLoginTOTPPeriods runs under LoadVault's storage lock. A persisted
// zero is final too. Only unreadable or unsaved summaries need another try.
func (s *FileStorage) migrateLoginTOTPPeriods(root *os.Root, vault *model.Vault) error {
	var updated *model.Vault
	var incomplete bool
	for i := range vault.Accounts[0].Items {
		summary := &vault.Accounts[0].Items[i]
		_, indexed, err := model.LoginTOTPPeriod(summary)
		if err != nil {
			incomplete = true
			continue
		}
		if indexed {
			continue
		}
		_, period, err := readLoginTOTP(root, vault, *summary)
		if err != nil {
			incomplete = true
			continue
		}
		if updated == nil {
			// Keep the live vault identical to disk if the atomic write fails.
			next := *vault
			next.Accounts = cloneVaultAccounts(vault.Accounts)
			updated = &next
		}
		if err := model.SetSummaryTOTPPeriod(&updated.Accounts[0].Items[i], period); err != nil {
			return err
		}
	}
	if updated != nil {
		if err := s.checkVaultCurrent(vault); err != nil {
			return err
		}
		if err := s.storeEncryptedInRoot(root, vaultFileName, vault.Key(), updated); err != nil {
			return err
		}
		*vault = *updated
	}
	if incomplete {
		return errors.New("some login summaries could not be indexed")
	}
	return nil
}
