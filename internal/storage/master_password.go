// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"context"
	"errors"
	"fmt"
	"io"

	"filippo.io/age"
	"go.lucor.dev/paw/internal/paw"
)

// ErrIncorrectMasterPassword identifies a failed current-password authentication.
var ErrIncorrectMasterPassword = errors.New("current master password is incorrect")

// ChangeMasterPassword atomically replaces the password protection of the existing key.
// A nil workFactor preserves the authenticated identity's work factor; a non-nil
// value explicitly requests a new work factor.
func (s *FileStorage) ChangeMasterPassword(ctx context.Context, id, current, next string, workFactor *int) error {
	if workFactor != nil {
		if err := paw.ValidateScryptWorkFactor(*workFactor); err != nil {
			return err
		}
	}
	if !isVaultID(id) {
		return fmt.Errorf("invalid vault ID")
	}
	if current == "" || next == "" {
		return fmt.Errorf("master passwords are required")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	lock, err := s.acquireStorageLock()
	if err != nil {
		return err
	}
	defer lock.Close()
	root, err := s.openVaultRoot(id)
	if err != nil {
		return fmt.Errorf("open protected key directory: %w", err)
	}
	defer root.Close()
	reader, err := openIdentityFile(root, scryptIdentityPath())
	if err != nil {
		return fmt.Errorf("read protected vault key: %w", err)
	}
	selectedFactor := 0
	if workFactor != nil {
		selectedFactor = *workFactor
	} else {
		selectedFactor, err = paw.ReadScryptWorkFactor(reader)
		if err != nil {
			_ = reader.Close()
			return fmt.Errorf("read protected vault key work factor: %w", err)
		}
		if _, err := reader.Seek(0, io.SeekStart); err != nil {
			_ = reader.Close()
			return fmt.Errorf("read protected vault key: %w", err)
		}
	}
	key, readErr := paw.LoadKey(current, reader)
	closeErr := reader.Close()
	if err := errors.Join(readErr, closeErr); err != nil {
		var mismatch *age.NoIdentityMatchError
		if errors.As(err, &mismatch) {
			return ErrIncorrectMasterPassword
		}
		return fmt.Errorf("read protected vault key: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := atomicWrite(root, scryptIdentityPath(), func(w io.Writer) error {
		recipient, err := age.NewScryptRecipient(next)
		if err != nil {
			return err
		}
		recipient.SetWorkFactor(selectedFactor)
		if err := key.WriteEncrypted(w, recipient); err != nil {
			return err
		}
		return ctx.Err()
	}); err != nil {
		return fmt.Errorf("replace protected key file: %w", err)
	}
	return nil
}
