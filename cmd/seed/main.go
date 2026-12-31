// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

// Command seed creates Paw's synthetic test data inside the disposable E2E container only.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"go.lucor.dev/cxf"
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

// seed creates synthetic vaults and logins for the browser integration tests.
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
	workAppearance := model.VaultAppearance{
		Icon:  "briefcase-business",
		Color: "green",
	}
	work, err := store.CreateVault("Work", masterPassword, workAppearance)
	if err != nil {
		return fmt.Errorf("create work vault: %w", err)
	}
	// The desktop menu follows storage order. Keep Work in the second row
	// despite randomly generated IDs so the desktop driver can select it.
	if storage.FormatVaultID(work.Accounts[0].ID) < storage.FormatVaultID(vault.Accounts[0].ID) {
		work, vault = vault, work
		if err := store.UpdateVaultIdentity(vault, "E2E", model.DefaultVaultAppearance()); err != nil {
			return err
		}
		if err := store.UpdateVaultIdentity(work, "Work", workAppearance); err != nil {
			return err
		}
	}
	for _, v := range []*model.Vault{vault, work} {
		if err := store.SetVaultBrowserIntegration(v.Accounts[0].ID, true); err != nil {
			return fmt.Errorf("enable browser integration: %w", err)
		}
	}
	for _, title := range []string{"Synthetic team", "Team calendar"} {
		login, err := model.NewLogin(title, "team@example.invalid", "synthetic-password", model.PasswordSettings{Mode: paw.CustomPassword})
		if err != nil {
			return err
		}
		if title == "Synthetic team" {
			if err := login.SetLoginWebsites([]string{"https://example.invalid/team"}); err != nil {
				return err
			}
		}
		if err := store.StoreItem(work, login); err != nil {
			return err
		}
	}
	item, err := model.NewLogin("Synthetic login", "synthetic@example.invalid", "synthetic-login-password", model.PasswordSettings{Mode: paw.CustomPassword})
	if err != nil {
		return fmt.Errorf("create synthetic login: %w", err)
	}
	if err := item.SetTOTP(-1, cxf.TOTP{
		Type:      cxf.CredentialTypeTOTP,
		Secret:    "JBSWY3DPEHPK3PXP",
		Algorithm: "sha1",
		Period:    30,
		Digits:    6,
	}); err != nil {
		return fmt.Errorf("set synthetic TOTP: %w", err)
	}
	if err := item.SetLoginWebsites([]string{
		"https://example.invalid/login",
		"https://127.0.0.1:8787/login?source=paw#form",
	}); err != nil {
		return fmt.Errorf("set synthetic login website: %w", err)
	}
	// Keep an imported HTTP website to exercise filtering in the native browser test.
	item.Scope.URLs = append(item.Scope.URLs, "http://127.0.0.1:8787/login")
	if err := store.StoreItem(vault, item); err != nil {
		return fmt.Errorf("store synthetic login: %w", err)
	}
	if err := store.UpdateSettings(func(settings *model.Settings) error {
		settings.AutoLock = model.AutoLockNever
		settings.LastVaultID = vault.Accounts[0].ID
		settings.FaviconDownloader.Disabled = true
		return nil
	}); err != nil {
		return fmt.Errorf("configure synthetic settings: %w", err)
	}
	return nil
}
