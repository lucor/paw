// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build !windows

package storage

import (
	"fmt"
	"os"
	"syscall"
)

// secureSocketDirectory restricts agent socket creation to its owning user.
func secureSocketDirectory(store *FileStorage) error {
	directory, err := store.root.Open(".")
	if err != nil {
		return fmt.Errorf("inspect agent socket directory: %w", err)
	}
	defer directory.Close()
	info, err := directory.Stat()
	if err != nil {
		return fmt.Errorf("inspect agent socket directory: %w", err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) {
		return fmt.Errorf("agent socket directory %q is not owned by the current user", store.Root())
	}
	if err := directory.Chmod(0o700); err != nil {
		return fmt.Errorf("restrict agent socket directory permissions: %w", err)
	}
	return nil
}
