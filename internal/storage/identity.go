// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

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

// VaultScryptWorkFactor reads the unauthenticated scrypt work factor from a vault identity.
func (s *FileStorage) VaultScryptWorkFactor(id string) (int, error) {
	root, err := s.openVaultRoot(id)
	if err != nil {
		return 0, fmt.Errorf("could not open vault identity directory: %w", err)
	}
	defer root.Close()
	reader, err := openIdentityFile(root, scryptIdentityPath())
	if err != nil {
		return 0, err
	}
	defer reader.Close()
	return paw.ReadScryptWorkFactor(reader)
}

// loadKeyFromRoot decrypts one post-quantum identity file.
func loadKeyFromRoot(root *os.Root, path, password string) (*paw.Key, error) {
	reader, err := openIdentityFile(root, path)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return paw.LoadKey(password, reader)
}

func openIdentityFile(root *os.Root, path string) (*os.File, error) {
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
	return reader, nil
}
