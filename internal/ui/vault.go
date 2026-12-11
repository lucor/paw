// SPDX-FileCopyrightText: 2022-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// showCreateVaultView opens the vault creation screen.
func (a *app) showCreateVaultView() {
	if a.stopSyncConnectBefore(a.showCreateVaultView) {
		return
	}
	if a.cancelAgentUnlock != nil {
		a.cancelAgentUnlock(errors.New("vault unlock cancelled"), false)
	}
	a.clearUnlockPassword()
	a.closeItemDetail()
	a.win.SetContent(NewCreateVault(CreateVaultOptions{
		Back:                      a.showCurrentVaultView,
		Create:                    a.createVault,
		PasswordEstimatorDisabled: a.passwordEstimatorDisabled(),
	}))
}

// showAddVaultView opens the available ways to add a vault.
func (a *app) showAddVaultView() {
	if a.stopSyncConnectBefore(a.showAddVaultView) {
		return
	}
	a.clearUnlockPassword()
	a.closeItemDetail()
	ShowAddVault(a.win, ShowAddVaultOptions{
		Back:                      a.showCurrentVaultView,
		Create:                    a.createVault,
		Restore:                   a.showRestoreVaultView,
		Clone:                     a.showCloneView,
		PasswordEstimatorDisabled: a.passwordEstimatorDisabled(),
	})
}

// showRestoreVaultView restores a Paw backup as a new unlocked vault.
func (a *app) showRestoreVaultView() {
	if a.stopSyncConnectBefore(a.showRestoreVaultView) {
		return
	}
	a.clearUnlockPassword()
	a.closeItemDetail()
	ShowRestoreBackup(a.win, a.storage, RestoreBackupOptions{
		Restored: func(vault *model.Vault) {
			a.setVaultView(vault, vault.Accounts[0].ID)
			a.showCurrentVaultView()
			a.updateMainMenu()
			a.makeSysTray()
		},
		PasswordEstimatorDisabled: a.passwordEstimatorDisabled(),
	})
}

// createVault stores a vault and makes it the active vault.
func (a *app) createVault(name, password string, appearance model.VaultAppearance, workFactor int) error {
	vault, err := a.storage.CreateVaultWithWorkFactor(name, password, workFactor, appearance)
	if err != nil {
		return err
	}
	a.setVaultView(vault, vault.Accounts[0].ID)
	a.showCurrentVaultView()
	a.updateMainMenu()
	a.makeSysTray()
	return nil
}

// addItem creates an item of the selected type and opens its editor.
func (a *app) addItem(itemType model.ItemType) {
	item, err := newItemTemplate(itemType)
	if err != nil {
		dialog.ShowError(err, a.win)
		return
	}
	a.showEditItemView(item, true)
}

// makeSelectVaultView displays the available vaults.
func (a *app) makeSelectVaultView(vaults []model.VaultInfo) fyne.CanvasObject {
	choices := make([]VaultChoice, 0, len(vaults))
	showSelector := func() { a.showVaultSelector(vaults) }
	var chooseAnother func()
	if len(vaults) >= 2 {
		chooseAnother = showSelector
	}
	for _, vault := range vaults {
		info := vault
		_, unlocked := a.unlockedVault[info.ID]
		choices = append(choices, VaultChoice{Name: info.Name, Appearance: info.Appearance, Unlocked: unlocked, Open: func() {
			a.setVaultViewByInfo(info, showSelector, chooseAnother)
		}})
	}
	return NewSelectVault(choices, a.showAddVaultView)
}

func (a *app) showVaultSelector(vaults []model.VaultInfo) {
	a.clearUnlockPassword()
	a.main.Content = a.makeSelectVaultView(vaults)
	a.main.Refresh()
	a.showCurrentVaultView()
}

// makeUnlockVaultView displays the password form for a locked vault.
func (a *app) makeUnlockVaultView(info model.VaultInfo, back, chooseAnother func()) fyne.CanvasObject {
	if a.storage != nil {
		vaults, err := a.storage.Vaults()
		if err != nil {
			log.Printf("unable to list vaults for unlock screen: %v", err)
			chooseAnother = nil
		} else if len(vaults) < 2 {
			chooseAnother = nil
		} else if chooseAnother == nil {
			chooseAnother = func() { a.showVaultSelector(vaults) }
		}
	}
	return NewUnlockVault(info, a.storage, UnlockVaultOptions{
		OnUnlocked: func(vault *model.Vault) {
			a.setVaultView(vault, info.ID)
			a.showCurrentVaultView()
		},
		Back:          back,
		AddVault:      a.showAddVaultView,
		ChooseAnother: chooseAnother,
	})
}

func (a *app) unlockVaultForAgent(vaultID string) error {
	vaults, err := a.storage.Vaults()
	if err != nil {
		return fmt.Errorf("could not list vaults: %w", err)
	}
	var info model.VaultInfo
	for _, vault := range vaults {
		if vault.ID == vaultID {
			info = vault
			break
		}
	}
	if info.ID == "" {
		return fmt.Errorf("vault %q does not exist", vaultID)
	}

	unlockDone := make(chan error, 1)
	fyne.Do(func() {
		if a.syncRun != nil {
			unlockDone <- errors.New("cannot unlock vault while Sync is running")
			return
		}
		if a.attachmentBusy {
			unlockDone <- errors.New("cannot unlock vault while an attachment operation is running")
			return
		}
		if a.cancelAgentUnlock != nil {
			unlockDone <- errors.New("another vault unlock is already pending")
			return
		}
		previousWindowContent := a.win.Canvas().Content()
		cancelled := false
		var unlockView *UnlockVault
		var timer *time.Timer
		cancel := func(reason error, restoreWindow bool) {
			if cancelled {
				return
			}
			cancelled = true
			timer.Stop()
			unlockView.ClearPassword()
			a.cancelAgentUnlock = nil
			if restoreWindow && a.win.Content() == unlockView {
				a.win.SetContent(previousWindowContent)
			}
			unlockDone <- reason
		}
		unlockView = NewUnlockVault(info, a.storage, UnlockVaultOptions{
			OnUnlocked: func(vault *model.Vault) {
				if cancelled {
					return
				}
				cancelled = true
				timer.Stop()
				a.cancelAgentUnlock = nil
				a.revokeAgentSession(info.ID)
				delete(a.unlockedVault, info.ID)
				a.setVaultView(vault, info.ID)
				a.showCurrentVaultView()
				unlockDone <- nil
			},
			Back: func() { cancel(errors.New("vault unlock cancelled"), true) },
		})
		unlockView.setContextMessage()
		a.cancelAgentUnlock = cancel
		timer = time.AfterFunc(2*time.Minute, func() {
			fyne.Do(func() {
				cancel(errors.New("vault unlock timed out"), true)
			})
		})
		a.win.SetContent(unlockView)
		a.win.Show()
		a.win.RequestFocus()
	})
	return <-unlockDone
}

// makeCurrentVaultView displays the current vault and its item summaries.
func (a *app) makeCurrentVaultView() fyne.CanvasObject {
	a.closeCodesView()
	vault := a.vault
	filter, ok := a.filter[a.vaultID]
	if !ok {
		filter = &vaultFilterOptions{}
		a.filter[a.vaultID] = filter
	}

	openItem := func(summary *cxf.Item) {
		item, err := a.storage.LoadItem(vault, summary.ID)
		if err != nil {
			msg := fmt.Sprintf("error loading %q.\nDo you want delete from the vault?", summary.Title)
			fyne.LogError("error loading item from vault", err)
			dialog.NewConfirm(
				"Error",
				msg,
				func(delete bool) {
					if delete {
						if err := a.storage.DeleteItem(vault, summary.ID); err != nil {
							dialog.ShowError(err, a.win)
							return
						}
						now := time.Now().UTC()
						a.state.Modified = now
						_ = a.storage.StoreAppState(a.state)
						a.main.Content = a.makeCurrentVaultView()
						a.main.Refresh()
					}
				},
				a.win,
			).Show()
			return
		}

		a.showItemView(item)
	}
	categoryIDs := map[model.ItemType]string{0: "all", model.LoginItemType: "login", model.PasswordItemType: "password", model.NoteItemType: "note", model.SSHKeyItemType: "ssh", model.APIKeyItemType: "api_key", model.CreditCardItemType: "credit_card", model.WiFiItemType: "wifi"}
	var rows []EntryRow
	var codeEntries []codesEntry
	for _, account := range vault.Accounts {
		for _, item := range account.Items {
			summary := item
			kind, _ := model.ItemTypeOf(&summary)
			subtitle := ""
			if summary.Subtitle != nil {
				subtitle = *summary.Subtitle
			}
			rows = append(rows, EntryRow{Title: summary.Title, Subtitle: subtitle, Category: categoryIDs[kind], Tags: summary.Tags, Icon: summaryIcon(&summary), Open: func() { openItem(&summary) }})
			if kind != model.LoginItemType {
				continue
			}
			loaded, err := a.storage.LoadItem(vault, summary.ID)
			if err != nil {
				log.Printf("unable to load login TOTP for %q: %v", summary.Title, err)
				continue
			}
			credentials, err := model.DecodeCredentials(loaded.Credentials)
			if err != nil || credentials.TOTP == nil {
				continue
			}
			username := credentials.TOTP.Username
			if username == "" {
				username = subtitle
			}
			codeEntries = append(codeEntries, codesEntry{Title: summary.Title, Username: username, ItemID: summary.ID, Icon: summaryIcon(&summary), Credential: *credentials.TOTP})
		}
	}
	tags := availableItemTags(vault)
	codesContext, codesCancel := context.WithCancel(context.Background())
	a.codesCancel = codesCancel
	a.codesView = newCodesView(codesContext, codeEntries, a)
	vaults, err := a.storage.Vaults()
	if err != nil {
		fyne.LogError("Unable to list vaults", err)
	}
	choices := make([]VaultChoice, 0, len(vaults))
	currentID := a.vaultID
	currentAppearance := model.DefaultVaultAppearance()
	showSelector := func() { a.showVaultSelector(vaults) }
	var chooseAnother func()
	if len(vaults) >= 2 {
		chooseAnother = showSelector
	}
	for _, info := range vaults {
		_, unlocked := a.unlockedVault[info.ID]
		choices = append(choices, VaultChoice{Name: info.Name, Appearance: info.Appearance, Unlocked: unlocked, Active: info.ID == currentID, Open: func() {
			a.setVaultViewByInfo(info, func() { a.setVaultViewByInfo(model.VaultInfo{ID: currentID}, nil, nil) }, chooseAnother)
		}})
		if info.ID == currentID {
			currentAppearance = info.Appearance
		}
	}
	name, _ := vault.Name()
	categories := []EntryCategory{
		{ID: "all", Label: "All items", Icon: icons.List},
		{ID: "login", Label: "Logins", Icon: icons.Login},
		{ID: "password", Label: "Passwords", Icon: icons.Password},
		{ID: "note", Label: "Notes", Icon: icons.Note},
		{ID: "ssh", Label: "SSH keys", Icon: icons.SSH},
		{ID: "api_key", Label: "API keys", Icon: icons.APIKey},
		{ID: "credit_card", Label: "Credit cards", Icon: icons.CreditCard},
		{ID: "wifi", Label: "Wi-Fi", Icon: icons.WiFi},
	}
	settings := NewSettingsView(a.state, a.storage, a.win)
	settings.configureAutoLock = a.configureAutoLock
	settings.openAbout = func() { a.showAboutPawView(a.main) }
	settings.BackButton.Hide()
	return NewEntryList(EntryListOptions{
		Settings:        settings.section,
		VaultName:       name,
		VaultAppearance: currentAppearance,
		Vaults:          choices,
		VaultActions:    a.makeVaultActions(),
		Entries:         rows,
		Categories:      categories,
		Tags:            tags,
		Tag:             filter.Tag,
		Search:          filter.Name,
		Category:        categoryIDs[filter.ItemType],
		Codes:           a.codesView.View,
		SectionState:    &a.vaultSection,
		SetTagFilter:    &a.filterListByTag,
		AddEntry: func(kind EntryKind) {
			switch kind {
			case EntryNote:
				a.addItem(model.NoteItemType)
			case EntryPassword:
				a.addItem(model.PasswordItemType)
			case EntryLogin:
				a.addItem(model.LoginItemType)
			case EntrySSH:
				a.addItem(model.SSHKeyItemType)
			case EntryAPIKey:
				a.addItem(model.APIKeyItemType)
			case EntryCreditCard:
				a.addItem(model.CreditCardItemType)
			case EntryWiFi:
				a.addItem(model.WiFiItemType)
			}
		},
		AddVault: a.showAddVaultView,
		OnFilterChanged: func(search, category, tag string) {
			filter.Name = search
			filter.Tag = tag
			for kind, id := range categoryIDs {
				if id == category {
					filter.ItemType = kind
					break
				}
			}
		},
	})
}

func availableItemTags(vault *model.Vault) []string {
	if vault == nil {
		return nil
	}
	unique := make(map[string]struct{})
	for _, account := range vault.Accounts {
		for _, item := range account.Items {
			for _, tag := range item.Tags {
				if tag != "" {
					unique[tag] = struct{}{}
				}
			}
		}
	}
	tags := make([]string, 0, len(unique))
	for tag := range unique {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	return tags
}
