// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"errors"
	"fmt"
	"os"

	"go.lucor.dev/paw/internal/model"
)

// validateItemLayout checks that each vault item has its committed current-format file.
func (s *FileStorage) validateItemLayout(vault *model.Vault) (returnErr error) {
	account := vault.Accounts[0]
	root, err := s.openVaultRoot(account.ID)
	if err != nil {
		return fmt.Errorf("open vault directory: %w", err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("close vault directory: %w", err))
		}
	}()
	itemsInfo, err := root.Lstat(itemsDirectoryName)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("vault has an incomplete item layout; recover it with Paw v0.34.0 before upgrading")
	}
	if err != nil {
		return fmt.Errorf("inspect item storage directory: %w", err)
	}
	if !itemsInfo.IsDir() || itemsInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("vault has an incomplete item layout; recover it with Paw v0.34.0 before upgrading")
	}
	for _, item := range account.Items {
		legacyPath := filesystemID(item.ID) + ".age"
		if _, err := root.Lstat(legacyPath); err == nil {
			return fmt.Errorf("item %q uses a legacy flat layout; migrate this vault with Paw v0.34.0 before upgrading", item.ID)
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect legacy Item %q: %w", item.ID, err)
		}
		hash, err := summaryStateHash(item)
		if errors.Is(err, errMissingStateHash) {
			return fmt.Errorf("item %q is missing its StateHash; migrate this vault with Paw v0.34.0 before upgrading", item.ID)
		}
		if err != nil {
			return err
		}
		path := itemRelativePath(item.ID, hash)
		info, err := root.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("item %q has no committed storage file; migrate or recover this vault with Paw v0.34.0 before upgrading", item.ID)
		}
		if err != nil {
			return fmt.Errorf("inspect committed Item %q: %w", item.ID, err)
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("committed Item %q is not a regular file", item.ID)
		}
	}
	return nil
}
