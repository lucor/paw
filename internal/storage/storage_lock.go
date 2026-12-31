// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"errors"
	"os"
	"path/filepath"
)

// ErrStorageBusy reports that another process holds the storage lock.
var ErrStorageBusy = errors.New("storage is busy")

// acquireStorageLock opens and exclusively locks the storage lock file.
// Closing the returned file releases the lock.
func (s *FileStorage) acquireStorageLock() (*os.File, error) {
	name := filepath.Join(storageRootName, storageLockFileName)
	file, err := s.root.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := tryLockStorageFile(file); err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}
