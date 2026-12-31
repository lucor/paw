// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"os"
	"strings"

	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
)

// ExportGalleryVault builds a synthetic backup without opening the user's storage.
func ExportGalleryVault(path, password string) error {
	root, err := os.MkdirTemp("", "paw-gallery-vault-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	store, err := storage.NewFileStorage(root)
	if err != nil {
		return err
	}
	defer store.Close()
	key, err := paw.MakeOneTimeKey()
	if err != nil {
		return err
	}
	vault, err := store.CreateVaultWithKey("Paw Gallery", key)
	if err != nil {
		return err
	}
	if err := storeGalleryItems(store, vault); err != nil {
		return err
	}
	return storage.ExportPawFile(context.Background(), store, vault, path, password)
}

func storeGalleryItems(store *storage.FileStorage, vault *model.Vault) error {
	github, err := screenshotLoginEditorFixture()
	if err != nil {
		return err
	}
	github.Metadata.Favicon = model.NewFavicon("github.com", screenshotFavicon, "png")
	if err := store.StoreItem(vault, github); err != nil {
		return err
	}

	settings := model.PasswordSettings{Mode: paw.CustomPassword}
	codes := screenshotCodesEntries(nil)
	// Include a second GitHub account for origin matching and a reused password for the audit.
	for _, login := range []struct {
		title, username, password, website string
	}{
		{
			title:    "GitHub · Work",
			username: "work@example.com",
			password: "Demo-Work-Cloud-84!",
			website:  "https://github.com/login",
		},
		{
			title:    "GitLab",
			username: "dev@example.com",
			password: "Demo-Lab-Lighthouse-72!",
			website:  "https://gitlab.com",
		},
		{
			title:    "Google",
			username: "user@example.com",
			password: "Demo-Mail-Comet-39!",
			website:  "https://accounts.google.com",
		},
		{
			title:    "Old forum",
			username: "user@example.com",
			password: "synthetic-password",
			website:  "https://forum.example.org",
		},
		{
			title:    "Caffè Torino",
			username: "staff@example.com",
			password: "Demo-Caffè-27!",
			website:  "https://example.com",
		},
	} {
		item, err := model.NewLogin(login.title, login.username, login.password, settings)
		if err != nil {
			return err
		}
		if err := item.SetLoginWebsites([]string{login.website}); err != nil {
			return err
		}
		for _, code := range codes {
			if code.Title == login.title {
				if err := item.SetTOTP(-1, code.Credential); err != nil {
					return err
				}
			}
		}
		if err := store.StoreItem(vault, item); err != nil {
			return err
		}
	}

	ssh, err := screenshotSSHDetailFixture()
	if err != nil {
		return err
	}
	wifi, err := model.NewWiFi("Home Wi-Fi", cxf.WiFi{
		Type:                cxf.CredentialTypeWiFi,
		SSID:                model.UpdateOptionalEditableField("Paw Gallery", nil, cxf.FieldTypeString),
		NetworkSecurityType: model.UpdateOptionalEditableField(cxf.WiFiNetworkSecurityTypeWPA3Personal, nil, cxf.FieldTypeWiFiNetworkSecurityType),
		Passphrase:          model.UpdateOptionalEditableField("Demo-WiFi-Orbit-58!", nil, cxf.FieldTypeConcealedString),
	})
	if err != nil {
		return err
	}
	card, err := model.NewCreditCard("Travel · Visa", cxf.CreditCard{
		Type:       cxf.CredentialTypeCreditCard,
		Number:     model.UpdateOptionalEditableField("4242424242424242", nil, cxf.FieldTypeConcealedString),
		FullName:   model.UpdateOptionalEditableField("Alex Example", nil, cxf.FieldTypeString),
		CardType:   model.UpdateOptionalEditableField("Visa", nil, cxf.FieldTypeString),
		ExpiryDate: model.UpdateOptionalEditableField("2030-06", nil, cxf.FieldTypeYearMonth),
	})
	if err != nil {
		return err
	}
	api, err := model.NewAPIKey("Weather API · Sandbox", cxf.APIKey{
		Type: cxf.CredentialTypeAPIKey,
		Key:  model.UpdateOptionalEditableField("demo_weather_0123456789", nil, cxf.FieldTypeConcealedString),
		URL:  model.UpdateOptionalEditableField("https://api.example.org", nil, cxf.FieldTypeString),
	})
	if err != nil {
		return err
	}
	password, err := model.NewPassword("Archive password", "Demo-Archive-Pine-61!", settings)
	if err != nil {
		return err
	}
	note, err := model.NewNote("Recovery codes", "Paw Gallery contains only synthetic data. Never use these credentials or the sample SSH key for real accounts.")
	if err != nil {
		return err
	}
	for _, item := range []*model.Item{ssh, wifi, card, api, password, note} {
		if err := store.StoreItem(vault, item); err != nil {
			return err
		}
	}
	_, err = store.AddAttachment(vault, note.ID, "recovery-codes.txt", strings.NewReader("DEMO-0001\nDEMO-0002\nDEMO-0003\n"))
	return err
}
