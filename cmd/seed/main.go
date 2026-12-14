// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

// Command seed creates Paw's synthetic test data inside the disposable E2E container only.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
)

const (
	storageHome    = "/home/paw/.paw-e2e"
	masterPassword = "synthetic-e2e-master-password"
)

func main() {
	if err := seed(storageHome); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func seed(home string) error {
	if err := os.Mkdir(home, 0o700); err != nil {
		return fmt.Errorf("create synthetic storage home: %w", err)
	}
	store, err := storage.NewFileStorage(filepath.Join(home, ".paw"))
	if err != nil {
		return fmt.Errorf("open Paw storage: %w", err)
	}
	defer store.Close()

	vault, err := store.CreateVault("E2E", masterPassword, model.DefaultVaultAppearance())
	if err != nil {
		return fmt.Errorf("create synthetic vault: %w", err)
	}
	if err := store.SetVaultBrowserIntegration(vault.Accounts[0].ID, true); err != nil {
		return fmt.Errorf("enable browser integration: %w", err)
	}
	item, err := model.NewLogin("Synthetic login", "synthetic@example.invalid", "synthetic-login-password", model.PasswordSettings{Mode: paw.CustomPassword})
	if err != nil {
		return fmt.Errorf("create synthetic login: %w", err)
	}
	if err := item.SetLoginWebsites([]string{"https://example.invalid/login"}); err != nil {
		return fmt.Errorf("set synthetic login website: %w", err)
	}
	if err := store.StoreItem(vault, item); err != nil {
		return fmt.Errorf("store synthetic login: %w", err)
	}
	if err := store.UpdateSettings(func(settings *model.Settings) error {
		settings.AutoLock = model.AutoLockNever
		settings.FaviconDownloader.Disabled = true
		return nil
	}); err != nil {
		return fmt.Errorf("configure synthetic settings: %w", err)
	}
	return nil
}
