// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package storage

import (
	"context"
	"errors"
	"fmt"
	"os"

	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
)

// LoginCode pairs a login summary with the credential needed to generate its code.
type LoginCode struct {
	Summary    cxf.Item
	Credential cxf.TOTP
}

// LoginCodes contains the loaded codes and newly discovered TOTP periods.
type LoginCodes struct {
	Codes      []LoginCode
	discovered map[string]loginTOTPPeriod
}

// DiscoveredTOTPPeriod reports what a successful read found for an unindexed login.
func (codes LoginCodes) DiscoveredTOTPPeriod(itemID string) (uint16, bool) {
	discovery, found := codes.discovered[itemID]
	return discovery.period, found
}

// PeriodForSummary checks the item version before using an unsaved discovery.
func (codes LoginCodes) PeriodForSummary(summary cxf.Item) (uint16, bool) {
	discovery, found := codes.discovered[summary.ID]
	if !found {
		return 0, false
	}
	hash, err := summaryStateHash(summary)
	if err != nil || hash != discovery.hash {
		return 0, false
	}
	return discovery.period, true
}

type loginTOTPPeriod struct {
	hash   string
	period uint16
}

// LoadLoginCodes reads TOTP candidates from a read-only vault snapshot.
// The returned codes remain usable if an individual login fails.
func (s *FileStorage) LoadLoginCodes(ctx context.Context, vault *model.Vault) (LoginCodes, error) {
	if vault == nil || vault.Key() == nil || len(vault.Accounts) != 1 {
		return LoginCodes{}, fmt.Errorf("unlocked vault is required")
	}
	codes := LoginCodes{discovered: make(map[string]loginTOTPPeriod)}
	var result error
	var root *os.Root
	for _, summary := range vault.Accounts[0].Items {
		if err := ctx.Err(); err != nil {
			return LoginCodes{}, err
		}
		period, indexed, err := model.LoginTOTPPeriod(&summary)
		if err != nil {
			result = errors.Join(result, fmt.Errorf("could not read TOTP period for item %q", summary.ID))
			continue
		}
		if indexed && period == 0 {
			continue
		}
		hash, err := summaryStateHash(summary)
		if err != nil {
			result = errors.Join(result, fmt.Errorf("could not read item version for login %q", summary.ID))
			continue
		}
		if root == nil {
			root, err = s.openVaultRoot(vault.Accounts[0].ID)
			if err != nil {
				return codes, errors.Join(result, fmt.Errorf("could not open vault for codes: %w", err))
			}
			defer root.Close()
		}
		item, err := loadItemInRoot(root, vault, summary.ID, hash)
		if err != nil {
			result = errors.Join(result, fmt.Errorf("could not load login %q for codes", summary.ID))
			continue
		}
		credential, err := item.TOTPCredential()
		if err != nil {
			result = errors.Join(result, fmt.Errorf("could not decode TOTP for item %q", summary.ID))
			continue
		}
		period = 0
		if credential != nil {
			period = model.UsableTOTPPeriod(*credential)
		}
		if !indexed {
			codes.discovered[summary.ID] = loginTOTPPeriod{
				hash:   hash,
				period: period,
			}
		}
		if period != 0 {
			codes.Codes = append(codes.Codes, LoginCode{
				Summary:    summary,
				Credential: *credential,
			})
		}
	}
	if err := ctx.Err(); err != nil {
		return LoginCodes{}, err
	}
	return codes, result
}

// SaveLoginTOTPPeriods backfills unchanged login summaries in a single vault write.
func (s *FileStorage) SaveLoginTOTPPeriods(vault *model.Vault, codes LoginCodes) error {
	if len(codes.discovered) == 0 {
		return nil
	}
	lock, err := s.acquireStorageLock()
	if err != nil {
		return fmt.Errorf("could not index login TOTP periods: %w", err)
	}
	defer lock.Close()
	if err := s.checkVaultCurrent(vault); err != nil {
		return fmt.Errorf("could not index login TOTP periods: %w", err)
	}

	updated := *vault
	updated.Accounts = cloneVaultAccounts(vault.Accounts)
	changed := false
	for index := range updated.Accounts[0].Items {
		summary := &updated.Accounts[0].Items[index]
		discovered, found := codes.discovered[summary.ID]
		if !found {
			continue
		}
		hash, err := summaryStateHash(*summary)
		if err != nil {
			return err
		}
		_, indexed, err := model.LoginTOTPPeriod(summary)
		if err != nil {
			return err
		}
		// A discovery only describes the item version read by the loader.
		if indexed || hash != discovered.hash {
			continue
		}
		if err := model.SetSummaryTOTPPeriod(summary, discovered.period); err != nil {
			return fmt.Errorf("could not update login TOTP period: %w", err)
		}
		changed = true
	}
	if !changed {
		return nil
	}
	root, err := s.openVaultRoot(vault.Accounts[0].ID)
	if err != nil {
		return fmt.Errorf("could not open vault to save login TOTP periods: %w", err)
	}
	defer root.Close()
	if err := s.storeEncryptedInRoot(root, vaultFileName, vault.Key(), &updated); err != nil {
		return fmt.Errorf("could not save login TOTP periods: %w", err)
	}
	*vault = updated
	return nil
}
