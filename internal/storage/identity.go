// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package storage

import (
	"errors"
	"fmt"
	"os"

	"go.lucor.dev/paw/internal/paw"
)

const legacyIdentityFileName = "key.age"

// loadVaultKey reads the supported post-quantum identity without changing storage.
func (s *FileStorage) loadVaultKey(vaultID, password string) (*paw.Key, error) {
	root, err := s.root.OpenRoot(vaultDirectory(vaultID))
	if err != nil {
		return nil, fmt.Errorf("could not open vault identity directory: %w", err)
	}
	defer root.Close()
	if _, err := root.Lstat(legacyIdentityFileName); err == nil {
		return nil, fmt.Errorf("legacy X25519 vault identity is unsupported; migrate this vault with Paw v0.34.0 before upgrading")
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("could not inspect vault identity: %w", err)
	}
	return loadKeyFromRoot(root, scryptIdentityPath(), password)
}

// loadKeyFromRoot decrypts one post-quantum identity file.
func loadKeyFromRoot(root *os.Root, path, password string) (*paw.Key, error) {
	info, err := root.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("could not inspect vault identity: %w", err)
	}
	if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("vault identity is not a regular file")
	}
	reader, err := root.Open(path)
	if err != nil {
		return nil, fmt.Errorf("could not read vault identity: %w", err)
	}
	defer reader.Close()
	return paw.LoadKey(password, reader)
}
