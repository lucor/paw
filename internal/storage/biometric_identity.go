// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"bytes"
	"errors"
	"io"
	"os"

	"go.lucor.dev/paw/internal/paw"
)

// biometricIdentityFileName names the device-local record inside identities.
const biometricIdentityFileName = "biometrics.pem"

// ErrBiometricIdentityNotFound means the vault exists but has no local record.
var ErrBiometricIdentityNotFound = errors.New("biometric identity not found")

// openVaultIdentities confines file operations to an existing local directory.
func (s *FileStorage) openVaultIdentities(vaultID string) (*os.Root, error) {
	root, err := s.openVaultRoot(vaultID)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(identitiesDirectoryName)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("vault identities path is not a local directory")
	}
	return root.OpenRoot(identitiesDirectoryName)
}

// LoadBiometricIdentity distinguishes a missing record from a missing vault.
func (s *FileStorage) LoadBiometricIdentity(vaultID string) (paw.BiometricIdentity, error) {
	root, err := s.openVaultIdentities(vaultID)
	if err != nil {
		return paw.BiometricIdentity{}, err
	}
	defer root.Close()
	file, err := openIdentityFile(root, biometricIdentityFileName)
	if errors.Is(err, os.ErrNotExist) {
		return paw.BiometricIdentity{}, ErrBiometricIdentityNotFound
	}
	if err != nil {
		return paw.BiometricIdentity{}, err
	}
	defer file.Close()
	return paw.LoadBiometricIdentity(file)
}

// SaveBiometricIdentity creates a local record and returns os.ErrExist on conflict.
func (s *FileStorage) SaveBiometricIdentity(vaultID string, id paw.BiometricIdentity) error {
	var data bytes.Buffer
	if err := id.WritePEM(&data); err != nil {
		return err
	}
	lock, err := s.acquireStorageLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	root, err := s.openVaultIdentities(vaultID)
	if err != nil {
		return err
	}
	defer root.Close()
	// Keep the existence check under the writer lock because atomicWrite replaces files.
	if _, err := root.Lstat(biometricIdentityFileName); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// writeRecord copies the validated PEM into the file staged by atomicWrite.
	writeRecord := func(w io.Writer) error {
		_, err := data.WriteTo(w)
		return err
	}
	return atomicWrite(root, biometricIdentityFileName, writeRecord)
}

// RemoveBiometricIdentity deletes only the local file, if present.
func (s *FileStorage) RemoveBiometricIdentity(vaultID string) error {
	lock, err := s.acquireStorageLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	root, err := s.openVaultIdentities(vaultID)
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(biometricIdentityFileName)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("biometric identity is not a regular file")
	}
	return root.Remove(biometricIdentityFileName)
}
