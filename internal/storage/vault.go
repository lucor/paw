// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"time"

	"filippo.io/age"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
)

// DeleteVault removes a vault directory by its canonical ID.
func (s *FileStorage) DeleteVault(vaultID string) error {
	if !isVaultID(vaultID) {
		return fmt.Errorf("invalid vault ID")
	}
	lock, err := s.acquireStorageLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	vaultRoot, err := s.openVaultRoot(vaultID)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	marker, markerErr := vaultRoot.OpenFile(clonePendingFileName, os.O_RDWR, 0)
	if markerErr == nil {
		if err := tryLockStorageFile(marker); err != nil {
			_ = marker.Close()
			_ = vaultRoot.Close()
			return err
		}
		if err := marker.Close(); err != nil {
			_ = vaultRoot.Close()
			return err
		}
	} else if !errors.Is(markerErr, os.ErrNotExist) {
		_ = vaultRoot.Close()
		return markerErr
	}
	if err := vaultRoot.Close(); err != nil {
		return err
	}
	if err := s.root.RemoveAll(vaultDirectory(vaultID)); err != nil {
		return fmt.Errorf("could not delete the vault: %w", err)
	}
	return nil
}

// LoadVaultKey decrypts the vault key using its canonical ID and password.
func (s *FileStorage) LoadVaultKey(vaultID, password string) (*paw.Key, error) {
	if !isVaultID(vaultID) {
		return nil, fmt.Errorf("invalid vault ID")
	}
	return s.loadVaultKey(vaultID, password)
}

// SetVaultBrowserIntegration updates the local preference for an existing vault.
func (s *FileStorage) SetVaultBrowserIntegration(vaultID string, enabled bool) error {
	if !isVaultID(vaultID) {
		return fmt.Errorf("invalid vault ID")
	}
	lock, err := s.acquireStorageLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	root, err := s.openVaultRoot(vaultID)
	if err != nil {
		return fmt.Errorf("could not open vault directory: %w", err)
	}
	defer root.Close()
	if _, err := root.Lstat(clonePendingFileName); err == nil {
		return fmt.Errorf("vault clone is incomplete")
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("could not inspect clone marker: %w", err)
	}
	info, err := readVaultInfo(root, vaultID)
	if err != nil {
		return err
	}
	if info.BrowserIntegrationEnabled == enabled {
		return nil
	}
	info.BrowserIntegrationEnabled = enabled
	return storeVaultInfo(root, info)
}

func readVaultInfo(root *os.Root, id string) (model.VaultInfo, error) {
	data, err := root.ReadFile(vaultMetadataFileName)
	if err != nil {
		return model.VaultInfo{}, fmt.Errorf("could not read vault metadata: %w", err)
	}
	return vaultInfoFromMetadata(id, data)
}

func storeVaultInfo(root *os.Root, info model.VaultInfo) error {
	return atomicWrite(root, vaultMetadataFileName, func(w io.Writer) error { return writeVaultMetadata(w, info) })
}

// Vaults returns vault IDs and display names for current vaults.
func (s *FileStorage) Vaults() ([]model.VaultInfo, error) {
	entries, err := s.readDir(storageRootName)
	if err != nil {
		return nil, err
	}
	vaults := []model.VaultInfo{}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasSuffix(entry.Name(), vaultBackupSuffix) {
			continue
		}
		name := entry.Name()
		if !isFilesystemVaultID(name) {
			continue
		}
		vaultRoot, err := s.openNamedVaultRoot(entry.Name())
		if err != nil {
			return nil, fmt.Errorf("could not open vault directory: %w", err)
		}
		_, markerErr := vaultRoot.Lstat(clonePendingFileName)
		if markerErr == nil {
			if err := vaultRoot.Close(); err != nil {
				return nil, fmt.Errorf("could not close pending clone vault: %w", err)
			}
			continue
		}
		if !errors.Is(markerErr, os.ErrNotExist) {
			closeErr := vaultRoot.Close()
			return nil, errors.Join(fmt.Errorf("could not inspect clone marker: %w", markerErr), closeErr)
		}
		data, readErr := vaultRoot.ReadFile(vaultMetadataFileName)
		closeErr := vaultRoot.Close()
		err = errors.Join(readErr, closeErr)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("could not read vault metadata: %w", err)
		}
		info, err := vaultInfoFromFilesystemName(name, data)
		if err != nil {
			return nil, fmt.Errorf("invalid metadata for vault %q: %w", entry.Name(), err)
		}
		vaults = append(vaults, info)
	}
	return vaults, nil
}

// CreateVault saves a new CXF vault before publishing its catalog entry.
func (s *FileStorage) CreateVault(name, password string, appearances ...model.VaultAppearance) (*model.Vault, error) {
	return s.CreateVaultWithWorkFactor(name, password, paw.ScryptWorkFactorDefault, appearances...)
}

// CreateVaultWithWorkFactor saves a new CXF vault using the requested password work factor.
func (s *FileStorage) CreateVaultWithWorkFactor(name, password string, workFactor int, appearances ...model.VaultAppearance) (*model.Vault, error) {
	vault, _, err := s.createVault(name, password, false, workFactor, appearances...)
	return vault, err
}

// CreateVaultWithKey creates a vault encrypted with the supplied Paw key.
func (s *FileStorage) CreateVaultWithKey(name string, key *paw.Key, appearances ...model.VaultAppearance) (*model.Vault, error) {
	vault, _, err := s.createVaultWithKey(name, key, nil, false, appearances...)
	return vault, err
}

// SaveVaultKey protects a vault's Paw key for password-based unlocking.
func (s *FileStorage) SaveVaultKey(vaultID string, key *paw.Key, recipient *age.ScryptRecipient) error {
	if !isVaultID(vaultID) {
		return fmt.Errorf("invalid vault ID")
	}
	if key == nil || recipient == nil {
		return fmt.Errorf("key and recipient are required")
	}
	var keyData bytes.Buffer
	if err := key.WriteEncrypted(&keyData, recipient); err != nil {
		return fmt.Errorf("could not protect vault key: %w", err)
	}
	lock, err := s.acquireStorageLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	vaultRoot, err := s.openVaultRoot(vaultID)
	if err != nil {
		return fmt.Errorf("could not open vault directory: %w", err)
	}
	defer vaultRoot.Close()
	return atomicWrite(vaultRoot, scryptIdentityPath(), func(w io.Writer) error {
		_, err := w.Write(keyData.Bytes())
		return err
	})
}

// CreateCloneVault creates a pending clone and returns its locked marker handle.
// The caller must pass the handle to CompleteClone or DeleteCloneVault.
func (s *FileStorage) CreateCloneVault(name, password string, appearances ...model.VaultAppearance) (*model.Vault, *os.File, error) {
	return s.createVault(name, password, true, paw.ScryptWorkFactorDefault, appearances...)
}

func (s *FileStorage) createVault(name, password string, clonePending bool, workFactor int, appearances ...model.VaultAppearance) (*model.Vault, *os.File, error) {
	recipient, err := paw.NewScryptRecipient(password, workFactor)
	if err != nil {
		return nil, nil, err
	}
	key, err := paw.GenerateKey()
	if err != nil {
		return nil, nil, fmt.Errorf("could not create vault key: %w", err)
	}
	return s.createVaultWithKey(name, key, recipient, clonePending, appearances...)
}

func (s *FileStorage) createVaultWithKey(name string, key *paw.Key, recipient *age.ScryptRecipient, clonePending bool, appearances ...model.VaultAppearance) (result *model.Vault, cloneMarker *os.File, resultErr error) {
	lock, err := s.acquireStorageLock()
	if err != nil {
		return nil, nil, err
	}
	defer lock.Close()
	var vaultID string
	vaultCreated := false
	var markerHandle *os.File
	defer func() {
		if !clonePending || resultErr == nil {
			return
		}
		if markerHandle != nil {
			resultErr = errors.Join(resultErr, markerHandle.Close())
			markerHandle = nil
		}
		if vaultCreated {
			resultErr = errors.Join(resultErr, s.root.RemoveAll(vaultDirectory(vaultID)))
		}
	}()
	if key == nil {
		return nil, nil, fmt.Errorf("key is required")
	}
	vault, err := model.NewVault(key, name)
	if err != nil {
		return nil, nil, err
	}
	vaultID = vault.Accounts[0].ID
	if err := s.root.Mkdir(vaultDirectory(vaultID), 0o700); err != nil {
		return nil, nil, fmt.Errorf("could not create vault directory: %w", err)
	}
	vaultCreated = true
	vaultRoot, err := s.openVaultRoot(vaultID)
	if err != nil {
		return nil, nil, err
	}
	defer vaultRoot.Close()
	if clonePending {
		markerHandle, err = vaultRoot.OpenFile(clonePendingFileName, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if err != nil {
			return nil, nil, fmt.Errorf("could not mark incomplete clone: %w", err)
		}
		if err := tryLockStorageFile(markerHandle); err != nil {
			closeErr := markerHandle.Close()
			markerHandle = nil
			return nil, nil, errors.Join(fmt.Errorf("could not lock incomplete clone marker: %w", err), closeErr)
		}
	}
	if err := vaultRoot.Mkdir(itemsDirectoryName, 0o700); err != nil {
		return nil, nil, fmt.Errorf("could not create item storage directory: %w", err)
	}
	if err := vaultRoot.Mkdir(identitiesDirectoryName, 0o700); err != nil {
		return nil, nil, fmt.Errorf("could not create identity storage directory: %w", err)
	}
	if recipient != nil {
		var keyData bytes.Buffer
		if err := key.WriteEncrypted(&keyData, recipient); err != nil {
			return nil, nil, fmt.Errorf("could not protect vault key: %w", err)
		}
		if err := atomicWrite(vaultRoot, scryptIdentityPath(), func(w io.Writer) error {
			_, err := w.Write(keyData.Bytes())
			return err
		}); err != nil {
			return nil, nil, fmt.Errorf("could not store vault key: %w", err)
		}
	}
	if err := s.storeEncryptedInRoot(vaultRoot, vaultFileName, vault.Key(), vault); err != nil {
		return nil, nil, fmt.Errorf("could not store vault: %w", err)
	}
	info := model.VaultInfo{ID: vaultID, Name: name, Appearance: requestedVaultAppearance(appearances)}
	if err := storeVaultInfo(vaultRoot, info); err != nil {
		return nil, nil, fmt.Errorf("could not publish vault metadata: %w", err)
	}
	return vault, markerHandle, nil
}

// LoadVault unlocks a vault and performs maintenance when storage is writable.
func (s *FileStorage) LoadVault(vaultID string, key *paw.Key) (*model.Vault, error) {
	if !isVaultID(vaultID) {
		return nil, fmt.Errorf("invalid vault ID")
	}
	lock, lockErr := s.acquireStorageLock()
	if lockErr != nil && !errors.Is(lockErr, ErrStorageBusy) {
		return nil, lockErr
	}
	if lockErr == nil {
		defer lock.Close()
	}
	vault, err := s.ReadVault(vaultID, key)
	if err != nil {
		return nil, err
	}
	if errors.Is(lockErr, ErrStorageBusy) {
		return vault, nil
	}
	root, err := s.openVaultRoot(vaultID)
	if err != nil {
		return nil, err
	}
	if err := s.migrateLoginTOTPPeriods(root, vault); err != nil {
		slog.Warn("could not index all login TOTP periods at unlock", "component", "storage")
	}
	s.cleanupItemVersionsBestEffort(root, vault)
	_ = root.Close()
	return vault, nil
}

// ReadVault reads and validates the persisted vault without performing maintenance.
// This allows consumers to inspect current summaries without changing storage.
func (s *FileStorage) ReadVault(vaultID string, key *paw.Key) (*model.Vault, error) {
	if !isVaultID(vaultID) {
		return nil, fmt.Errorf("invalid vault ID")
	}
	data, err := s.readVaultData(vaultID, key)
	if err != nil {
		return nil, err
	}
	vault, err := model.DecodeVault(data, key)
	if err != nil {
		return nil, fmt.Errorf("could not decode CXF vault: %w", err)
	}
	if vault.Accounts[0].ID != vaultID {
		return nil, fmt.Errorf("vault ID does not match requested ID")
	}
	if err := s.validateItemLayout(vault); err != nil {
		return nil, fmt.Errorf("could not validate vault item storage: %w", err)
	}
	return vault, nil
}

// readVaultData reads and fully decrypts a vault file.
func (s *FileStorage) readVaultData(vaultID string, key *paw.Key) ([]byte, error) {
	root, err := s.openVaultRoot(vaultID)
	if err != nil {
		return nil, fmt.Errorf("could not open vault: %w", err)
	}
	defer root.Close()
	return readEncryptedRoot(root, vaultFileName, key)
}

// RenameVault updates the encrypted vault name and its catalog entry.
func (s *FileStorage) RenameVault(vault *model.Vault, name string) error {
	lock, err := s.acquireStorageLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := s.checkVaultCurrent(vault); err != nil {
		return err
	}
	return s.updateVaultIdentity(vault, name, nil)
}

// UpdateVaultIdentity updates the encrypted name and public appearance metadata.
func (s *FileStorage) UpdateVaultIdentity(vault *model.Vault, name string, appearance model.VaultAppearance) error {
	lock, err := s.acquireStorageLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := s.checkVaultCurrent(vault); err != nil {
		return err
	}
	return s.updateVaultIdentity(vault, name, &appearance)
}

func (s *FileStorage) updateVaultIdentity(vault *model.Vault, name string, appearance *model.VaultAppearance) error {
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf("vault name is required")
	}
	id := vault.Accounts[0].ID
	root, err := s.openVaultRoot(id)
	if err != nil {
		return fmt.Errorf("could not open vault: %w", err)
	}
	defer root.Close()
	info, err := readVaultInfo(root, id)
	if err != nil {
		return err
	}
	info.Name = name
	if appearance != nil {
		info.Appearance = *appearance
	}
	if name == vault.Metadata.VaultName {
		return storeVaultInfo(root, info)
	}
	updated := *vault
	updated.Metadata.VaultName = name
	updated.Accounts = cloneVaultAccounts(vault.Accounts)
	updated.Timestamp = uint64(time.Now().Unix())
	if err := updated.Validate(); err != nil {
		return fmt.Errorf("cannot rename vault: %w", err)
	}
	if err := s.storeEncryptedInRoot(root, vaultFileName, vault.Key(), &updated); err != nil {
		return fmt.Errorf("could not store renamed vault: %w", err)
	}
	if err := storeVaultInfo(root, info); err != nil {
		return fmt.Errorf("could not update vault catalog: %w", err)
	}
	*vault = updated
	return nil
}

// cloneVaultAccounts copies the account and mutable slices before a vault update.
func cloneVaultAccounts(accounts []cxf.Account) []cxf.Account {
	cloned := slices.Clone(accounts)
	for index := range cloned {
		cloned[index].Items = slices.Clone(accounts[index].Items)
		cloned[index].Extensions = slices.Clone(accounts[index].Extensions)
	}
	return cloned
}

// prepareVault creates a CXF vault and its password-encrypted key contents.
func prepareVault(name, password string) (*model.Vault, []byte, error) {
	var keyData bytes.Buffer
	key, err := paw.MakeKey(password, &keyData)
	if err != nil {
		return nil, nil, fmt.Errorf("could not create vault key: %w", err)
	}
	vault, err := model.NewVault(key, name)
	if err != nil {
		return nil, nil, err
	}
	return vault, keyData.Bytes(), nil
}

// vaultInfoFromFilesystemName decodes a vault directory name and its metadata.
func vaultInfoFromFilesystemName(name string, data []byte) (model.VaultInfo, error) {
	id, ok := idFromFilesystemName(name)
	if !ok {
		return model.VaultInfo{}, fmt.Errorf("invalid vault directory ID")
	}
	return vaultInfoFromMetadata(id, data)
}

// vaultInfoFromMetadata decodes a CXF vault's listing metadata.
func vaultInfoFromMetadata(id string, data []byte) (model.VaultInfo, error) {
	if !isVaultID(id) {
		return model.VaultInfo{}, fmt.Errorf("invalid CXF vault ID")
	}
	metadata, err := decodeVaultMetadata(data)
	if err != nil {
		return model.VaultInfo{}, err
	}
	return model.VaultInfo{
		ID:                        id,
		Name:                      metadata.Name,
		Appearance:                model.NormalizeVaultAppearance(model.VaultAppearance{Icon: metadata.Icon, Color: metadata.Color}),
		BrowserIntegrationEnabled: metadata.BrowserIntegrationEnabled,
	}, nil
}

// requestedVaultAppearance returns the normalized requested appearance or its default.
func requestedVaultAppearance(appearances []model.VaultAppearance) model.VaultAppearance {
	if len(appearances) == 0 {
		return model.DefaultVaultAppearance()
	}
	return model.NormalizeVaultAppearance(appearances[0])
}
