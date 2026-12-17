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

// LoginCodes contains the loaded codes and newly discovered TOTP statuses.
type LoginCodes struct {
	Codes      []LoginCode
	discovered map[string]loginTOTPStatus
}

// DiscoveredTOTPStatus reports what a successful read found for an unindexed login.
func (codes LoginCodes) DiscoveredTOTPStatus(itemID string) model.TOTPStatus {
	status, found := codes.discovered[itemID]
	if !found {
		return model.TOTPUnknown
	}
	if status.present {
		return model.TOTPPresent
	}
	return model.TOTPAbsent
}

type loginTOTPStatus struct {
	hash    string
	present bool
}

// LoadLoginCodes reads TOTP candidates from a read-only vault snapshot.
// The returned codes remain usable if an individual login fails.
func (s *FileStorage) LoadLoginCodes(ctx context.Context, vault *model.Vault) (LoginCodes, error) {
	if vault == nil || vault.Key() == nil || len(vault.Accounts) != 1 {
		return LoginCodes{}, fmt.Errorf("unlocked vault is required")
	}
	codes := LoginCodes{discovered: make(map[string]loginTOTPStatus)}
	var result error
	var root *os.Root
	for _, summary := range vault.Accounts[0].Items {
		if err := ctx.Err(); err != nil {
			return LoginCodes{}, err
		}
		status, err := model.LoginTOTPStatus(&summary)
		if err != nil {
			result = errors.Join(result, fmt.Errorf("could not read TOTP status for item %q", summary.ID))
			continue
		}
		if status == model.TOTPAbsent {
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
		if status == model.TOTPUnknown {
			codes.discovered[summary.ID] = loginTOTPStatus{
				hash:    hash,
				present: credential != nil,
			}
		}
		if credential != nil {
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

// SaveLoginTOTPStatuses backfills unchanged login summaries in a single vault write.
func (s *FileStorage) SaveLoginTOTPStatuses(vault *model.Vault, codes LoginCodes) error {
	if len(codes.discovered) == 0 {
		return nil
	}
	lock, err := s.acquireStorageLock()
	if err != nil {
		return fmt.Errorf("could not index login TOTP statuses: %w", err)
	}
	defer lock.Close()
	if err := s.checkVaultCurrent(vault); err != nil {
		return fmt.Errorf("could not index login TOTP statuses: %w", err)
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
		status, err := model.LoginTOTPStatus(summary)
		if err != nil {
			return err
		}
		if status != model.TOTPUnknown || hash != discovered.hash {
			continue
		}
		if err := model.SetSummaryTOTP(summary, discovered.present); err != nil {
			return fmt.Errorf("could not update login TOTP status: %w", err)
		}
		changed = true
	}
	if !changed {
		return nil
	}
	root, err := s.openVaultRoot(vault.Accounts[0].ID)
	if err != nil {
		return fmt.Errorf("could not open vault to save login TOTP statuses: %w", err)
	}
	defer root.Close()
	if err := s.storeEncryptedInRoot(root, vaultFileName, vault.Key(), &updated); err != nil {
		return fmt.Errorf("could not save login TOTP statuses: %w", err)
	}
	*vault = updated
	return nil
}
