// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"bytes"
	"errors"
	"fmt"

	json "encoding/json/v2"

	"go.lucor.dev/paw/internal/model"
)

// ErrStaleVault reports that the caller's vault differs from persisted state.
var ErrStaleVault = errors.New("vault state is stale")

// checkVaultCurrent compares a vault with its currently persisted state.
func (s *FileStorage) checkVaultCurrent(vault *model.Vault) error {
	if err := vault.Validate(); err != nil {
		return fmt.Errorf("cannot check vault state: %w", err)
	}
	key := vault.Key()
	if key == nil {
		return fmt.Errorf("cannot check vault state: vault key is missing")
	}

	caller := *vault
	caller.Accounts = cloneVaultAccounts(vault.Accounts)
	callerData, err := json.Marshal(&caller, json.Deterministic(true))
	if err != nil {
		return err
	}
	persistedData, err := s.readVaultData(vault.Accounts[0].ID, key)
	if err != nil {
		return err
	}
	persisted, err := model.DecodeVault(persistedData, key)
	if err != nil {
		return err
	}
	persistedJSON, err := json.Marshal(persisted, json.Deterministic(true))
	if err != nil {
		return err
	}
	if !bytes.Equal(callerData, persistedJSON) {
		return ErrStaleVault
	}
	return nil
}
