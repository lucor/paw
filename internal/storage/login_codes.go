// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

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

// LoginCodes contains the credentials loaded for visible rows.
type LoginCodes struct {
	Codes []LoginCode
}

// LoadLoginCodes reads TOTP candidates from a read-only vault snapshot.
// The returned codes remain usable if an individual login fails.
func (s *FileStorage) LoadLoginCodes(ctx context.Context, vault *model.Vault) (LoginCodes, error) {
	if vault == nil || vault.Key() == nil || len(vault.Accounts) != 1 {
		return LoginCodes{}, fmt.Errorf("unlocked vault is required")
	}
	var codes LoginCodes
	var result error
	var root *os.Root
	for _, summary := range vault.Accounts[0].Items {
		if err := ctx.Err(); err != nil {
			return LoginCodes{}, err
		}
		period, _, err := model.LoginTOTPPeriod(&summary)
		if err != nil {
			result = errors.Join(result, fmt.Errorf("could not read TOTP period for item %q", summary.ID))
			continue
		}
		if period == 0 {
			continue
		}
		if root == nil {
			root, err = s.openVaultRoot(vault.Accounts[0].ID)
			if err != nil {
				return codes, errors.Join(result, fmt.Errorf("could not open vault for codes: %w", err))
			}
			defer root.Close()
		}
		credential, period, err := readLoginTOTP(root, vault, summary)
		if err != nil {
			result = errors.Join(result, err)
			continue
		}
		if period > 0 {
			codes.Codes = append(codes.Codes, LoginCode{
				Summary:    summary,
				Credential: credential,
			})
		}
	}
	if err := ctx.Err(); err != nil {
		return LoginCodes{}, err
	}
	return codes, result
}

func readLoginTOTP(root *os.Root, vault *model.Vault, summary cxf.Item) (cxf.TOTP, uint16, error) {
	hash, err := summaryStateHash(summary)
	if err != nil {
		return cxf.TOTP{}, 0, fmt.Errorf("could not read item version for login %q", summary.ID)
	}
	item, err := loadItemInRoot(root, vault, summary.ID, hash)
	if err != nil {
		return cxf.TOTP{}, 0, fmt.Errorf("could not load login %q for codes", summary.ID)
	}
	credential, err := item.TOTPCredential()
	if err != nil {
		return cxf.TOTP{}, 0, fmt.Errorf("could not decode TOTP for item %q", summary.ID)
	}
	if credential == nil {
		return cxf.TOTP{}, 0, nil
	}
	return *credential, model.UsableTOTPPeriod(*credential), nil
}
