// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// CompleteClone releases an active clone marker after the clone has transferred.
func (s *FileStorage) CompleteClone(vaultID string, marker *os.File) error {
	if marker == nil {
		return fmt.Errorf("clone marker is required")
	}
	if !isVaultID(vaultID) {
		return errors.Join(fmt.Errorf("invalid vault ID"), marker.Close())
	}
	lock, err := s.acquireStorageLock()
	if err != nil {
		return errors.Join(err, marker.Close())
	}
	defer lock.Close()
	if err := marker.Close(); err != nil {
		return fmt.Errorf("could not close clone marker: %w", err)
	}
	root, err := s.openVaultRoot(vaultID)
	if err != nil {
		return fmt.Errorf("could not open cloned vault: %w", err)
	}
	defer root.Close()
	if err := root.Remove(clonePendingFileName); err != nil {
		return fmt.Errorf("could not mark cloned vault complete: %w", err)
	}
	return nil
}

// DeleteCloneVault releases its marker and removes a cancelled clone.
func (s *FileStorage) DeleteCloneVault(vaultID string, marker *os.File) error {
	if marker == nil {
		return fmt.Errorf("clone marker is required")
	}
	if !isVaultID(vaultID) {
		return errors.Join(fmt.Errorf("invalid vault ID"), marker.Close())
	}
	lock, err := s.acquireStorageLock()
	if err != nil {
		return errors.Join(err, marker.Close())
	}
	defer lock.Close()
	if err := marker.Close(); err != nil {
		return fmt.Errorf("could not close clone marker: %w", err)
	}
	if err := s.root.RemoveAll(vaultDirectory(vaultID)); err != nil {
		return fmt.Errorf("could not delete the cloned vault: %w", err)
	}
	return nil
}

// recoverIncompleteClones removes vaults left behind by an interrupted clone.
func (s *FileStorage) recoverIncompleteClones() error {
	lock, err := s.acquireStorageLock()
	if errors.Is(err, ErrStorageBusy) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("could not lock storage for incomplete clone recovery: %w", err)
	}
	defer lock.Close()
	entries, err := s.readDir(storageRootName)
	if err != nil {
		return fmt.Errorf("could not inspect stored vaults for incomplete clones: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() || !isFilesystemVaultID(entry.Name()) {
			continue
		}
		vaultPath := filepath.Join(storageRootName, entry.Name())
		vault, err := s.root.OpenRoot(vaultPath)
		if err != nil {
			return fmt.Errorf("could not inspect vault for incomplete clone: %w", err)
		}
		marker, markerErr := vault.OpenFile(clonePendingFileName, os.O_RDWR, 0)
		if errors.Is(markerErr, os.ErrNotExist) {
			if err := vault.Close(); err != nil {
				return fmt.Errorf("could not close vault after clone inspection: %w", err)
			}
			continue
		}
		if markerErr != nil {
			closeErr := vault.Close()
			return errors.Join(fmt.Errorf("could not inspect incomplete clone marker: %w", markerErr), closeErr)
		}
		markerLockErr := tryLockStorageFile(marker)
		if errors.Is(markerLockErr, ErrStorageBusy) {
			closeErr := errors.Join(marker.Close(), vault.Close())
			if closeErr != nil {
				return fmt.Errorf("could not close active clone marker: %w", closeErr)
			}
			continue
		}
		if markerLockErr != nil {
			closeErr := errors.Join(marker.Close(), vault.Close())
			return errors.Join(fmt.Errorf("could not lock incomplete clone marker: %w", markerLockErr), closeErr)
		}
		if err := marker.Close(); err != nil {
			_ = vault.Close()
			return fmt.Errorf("could not close abandoned clone marker: %w", err)
		}
		if err := vault.Close(); err != nil {
			return fmt.Errorf("could not close vault after clone recovery: %w", err)
		}
		if err := s.root.RemoveAll(vaultPath); err != nil {
			return fmt.Errorf("could not remove incomplete clone: %w", err)
		}
	}
	return nil
}
