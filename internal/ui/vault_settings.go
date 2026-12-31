// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// VaultSettingsOptions provides the vault identity and settings actions.
type VaultSettingsOptions struct {
	Name                      string
	Appearance                model.VaultAppearance
	BrowserIntegrationEnabled bool
	SetBrowserIntegration     func(bool) error
	Edit                      func()
	ChangePassword            func()
	DeleteVault               func()
	Back                      func()
	BiometricRow              fyne.CanvasObject
	ExportFile                func()
}

// NewVaultSettingsView displays settings for the currently selected vault.
func NewVaultSettingsView(options VaultSettingsOptions) fyne.CanvasObject {
	backButton := widget.NewButtonWithIcon("", icons.Back, options.Back)
	backButton.Importance = widget.LowImportance
	header := newPageHeader(backButton, newText("Vault settings", titleStyle), nil)

	row := newNavigationRowWithSubtitle(options.Name, "Change name, icon and color", newVaultIcon(options.Appearance, vaultIconMedium), options.Edit)
	securityIcon := navigationRowIcon(icons.Password)
	dangerIcon := navigationRowIcon(icons.Delete)
	security := newNavigationRow("Change master password", securityIcon, options.ChangePassword)
	browserIntegration := widget.NewCheck("", nil)
	enabled := options.BrowserIntegrationEnabled
	browserIntegration.Checked = enabled
	if options.SetBrowserIntegration == nil {
		browserIntegration.Disable()
	} else {
		rollingBack := false
		browserIntegration.OnChanged = func(next bool) {
			if rollingBack {
				return
			}
			if err := options.SetBrowserIntegration(next); err != nil {
				rollingBack = true
				browserIntegration.SetChecked(enabled)
				rollingBack = false
				return
			}
			enabled = next
		}
	}
	browser := settingsRow("Browser integration", "Allow browser access to logins in this vault.", icons.Globe, browserIntegration)
	backup := newNavigationRow("Export vault", navigationRowIcon(icons.Export), options.ExportFile)
	danger := newNavigationRow("Delete vault", dangerIcon, options.DeleteVault)
	securityHeading := newText("Security", sectionTitleStyle)
	backupHeading := newText("Backup", sectionTitleStyle)
	dangerHeading := newText("Danger zone", sectionTitleStyle)
	section := container.New(layout.NewCustomPaddedVBoxLayout(0), securityHeading, security)
	if options.BiometricRow != nil {
		section.Add(options.BiometricRow)
	}
	section.Add(browser)
	content := container.NewVBox(row, widget.NewSeparator(),
		section,
		widget.NewSeparator(),
		container.New(layout.NewCustomPaddedVBoxLayout(0), backupHeading, backup),
		widget.NewSeparator(),
		container.New(layout.NewCustomPaddedVBoxLayout(0), dangerHeading, danger))
	return newSecondaryPage(header, nil, container.NewVScroll(content))
}

// VaultIdentityEditorOptions provides the initial identity and editor actions.
type VaultIdentityEditorOptions struct {
	Name       string
	Appearance model.VaultAppearance
	Save       func(name string, appearance model.VaultAppearance) error
	Back       func()
}

// NewVaultIdentityEditor keeps name and appearance changes temporary until Save.
func NewVaultIdentityEditor(options VaultIdentityEditorOptions) fyne.CanvasObject {
	appearance := model.NormalizeVaultAppearance(options.Appearance)

	nameField := widget.NewEntry()
	nameField.SetText(options.Name)
	nameField.SetPlaceHolder("e.g. Personal")

	saveButton := widget.NewButton("Save", nil)
	saveButton.Importance = widget.HighImportance
	saveButton.Disable()
	errorText := newErrorText("")
	errorText.Hide()
	updateSave := func() {
		if strings.TrimSpace(nameField.Text) == "" {
			saveButton.Disable()
			return
		}
		saveButton.Enable()
	}
	nameField.OnChanged = func(string) {
		errorText.Hide()
		updateSave()
	}
	saveButton.OnTapped = func() {
		newName := strings.TrimSpace(nameField.Text)
		if newName == "" {
			updateSave()
			return
		}
		if err := options.Save(newName, appearance); err != nil {
			errorText.SetText(err.Error())
			errorText.Show()
		}
	}
	updateSave()

	backButton := widget.NewButtonWithIcon("", icons.Back, options.Back)
	backButton.Importance = widget.LowImportance
	header := newPageHeader(backButton, newText("Edit vault", titleStyle), nil)

	previewButton := widget.NewButton("", nil)
	previewButton.Importance = widget.LowImportance
	preview := container.NewCenter(newEditableVaultPreview(appearance, previewButton))
	form := widget.NewForm(widget.NewFormItem("Vault name", nameField))
	form.Orientation = widget.Vertical
	fields := container.New(layout.NewCustomPaddedVBoxLayout(theme.Size(theme.SizeNameInnerPadding)),
		preview,
		form,
	)
	footer := container.NewVBox(errorText, container.NewStack(saveButton))
	editor := newSecondaryPage(header, footer, container.NewVScroll(fields))
	screen := container.NewStack(editor)
	previewButton.OnTapped = func() {
		errorText.Hide()
		appearancePage := newVaultAppearanceView(vaultAppearanceOptions{
			Name:       nameField.Text,
			Appearance: appearance,
			Changed: func(updated model.VaultAppearance) {
				appearance = updated
				preview.Objects[0] = newEditableVaultPreview(appearance, previewButton)
				preview.Refresh()
			},
			Back: func() {
				screen.Objects = []fyne.CanvasObject{editor}
				screen.Refresh()
			},
		})
		screen.Objects = []fyne.CanvasObject{appearancePage}
		screen.Refresh()
	}
	return screen
}

func (a *app) showVaultSettingsView() {
	if a.stopSyncConnectBefore(a.showVaultSettingsView) {
		return
	}
	if a.vault == nil || a.vaultID == "" {
		return
	}
	a.closeItemDetail()
	a.settingsVaultID = a.vaultID
	a.showVaultSettings()
}

// showVaultSettings binds settings to one visit to the selected vault.
func (a *app) showVaultSettings() {
	a.closeBiometricSetting()
	if a.vault == nil || a.vaultID == "" || a.settingsVaultID != a.vaultID {
		a.settingsVaultID = ""
		a.showCurrentVaultView()
		return
	}
	name, err := a.vault.Name()
	if err != nil {
		a.settingsVaultID = ""
		dialog.ShowError(err, a.win)
		return
	}
	vaultID := a.vaultID
	infos, err := a.storage.Vaults()
	if err != nil {
		a.settingsVaultID = ""
		dialog.ShowError(err, a.win)
		return
	}
	appearance := model.DefaultVaultAppearance()
	var browserIntegrationEnabled bool
	var setBrowserIntegration func(bool) error
	var view fyne.CanvasObject
	for _, info := range infos {
		if info.ID == vaultID {
			appearance = info.Appearance
			browserIntegrationEnabled = info.BrowserIntegrationEnabled
			setBrowserIntegration = func(enabled bool) error {
				if a.vault == nil || a.vaultID != vaultID || a.settingsVaultID != vaultID || a.win.Content() != view {
					return errors.New("the vault settings view is no longer current")
				}
				err := a.storage.SetVaultBrowserIntegration(vaultID, enabled)
				if err != nil {
					dialog.ShowError(err, a.win)
				}
				return err
			}
			break
		}
	}
	b := a.newBiometricSetting(name)
	view = NewVaultSettingsView(VaultSettingsOptions{
		BiometricRow:              b.row,
		BrowserIntegrationEnabled: browserIntegrationEnabled,
		SetBrowserIntegration:     setBrowserIntegration,
		Name:                      name,
		Appearance:                appearance,
		Edit: func() {
			a.closeBiometricSetting()
			a.showVaultIdentityEditor(vaultID, name, appearance)
		},
		ChangePassword: func() {
			a.closeBiometricSetting()
			a.showChangeMasterPassword()
		},
		ExportFile: a.exportToFile,
		DeleteVault: func() {
			a.confirmDeleteVault(vaultID, name)
		},
		Back: func() {
			a.settingsVaultID = ""
			a.showCurrentVaultView()
		},
	})
	a.win.SetContent(view)
	b.view = view
	b.load()
}

// confirmDeleteVault deletes the selected vault and removes its unlocked state.
func (a *app) confirmDeleteVault(vaultID, name string) {
	if a.vault == nil || a.vaultID != vaultID || a.settingsVaultID != vaultID || a.deletingVault {
		return
	}
	showDeleteConfirmation("Delete vault?", "Delete vault", fmt.Sprintf("Permanently delete %q and its locally stored data from this device?\nThis action cannot be undone.", name), func() {
		if a.vault == nil || a.vaultID != vaultID || a.settingsVaultID != vaultID || a.deletingVault {
			return
		}
		a.deletingVault = true
		defer func() { a.deletingVault = false }()
		if err := a.storage.DeleteVault(vaultID); err != nil {
			dialog.ShowError(err, a.win)
			return
		}
		var agentCleanupErr error
		if c := a.agentClient(); c == nil {
			agentCleanupErr = errors.New("the Paw agent is unavailable")
		} else if deleteErr := c.DeleteVault(vaultID); deleteErr != nil {
			a.invalidateAgentClient(deleteErr)
			if !agent.IsConnectionError(deleteErr) {
				a.revokeAgentSession(vaultID)
			}
			agentCleanupErr = deleteErr
			slog.Warn("could not delete vault from agent", "component", "ui", "error", deleteErr)
		}
		if agentCleanupErr != nil {
			cleanupMessage := fmt.Errorf("vault data was deleted from this device, but cleanup in the SSH agent could not be confirmed; restart the Paw agent before using SSH keys again: %w", agentCleanupErr)
			dialog.ShowError(cleanupMessage, a.win)
		}
		delete(a.agentSessions, vaultID)
		a.removeUnlockedVault(vaultID)
		vaults, err := a.storage.Vaults()
		if err != nil {
			a.main.Content = NewAddVault(AddVaultOptions{
				Create:  a.showCreateVaultView,
				Restore: a.showRestoreVaultView,
				Clone:   a.showCloneView,
			})
			a.lockVault()
			dialog.ShowError(err, a.win)
			return
		}
		if len(vaults) == 0 {
			a.main.Content = NewAddVault(AddVaultOptions{
				Create:  a.showCreateVaultView,
				Restore: a.showRestoreVaultView,
				Clone:   a.showCloneView,
			})
		} else {
			a.main.Content = a.makeSelectVaultView(vaults)
		}
		a.lockVault()
		a.main.Refresh()
	}, a.win)
}

func (a *app) showVaultIdentityEditor(vaultID, name string, appearance model.VaultAppearance) {
	if a.vault == nil || a.vaultID != vaultID || a.settingsVaultID != vaultID {
		a.settingsVaultID = ""
		a.showCurrentVaultView()
		return
	}
	view := NewVaultIdentityEditor(VaultIdentityEditorOptions{
		Name:       name,
		Appearance: appearance,
		Save: func(updatedName string, updatedAppearance model.VaultAppearance) error {
			if a.vault == nil || a.vaultID != vaultID || a.settingsVaultID != vaultID {
				return errors.New("the selected vault is no longer available")
			}
			if err := a.storage.UpdateVaultIdentity(a.vault, updatedName, updatedAppearance); err != nil {
				return err
			}
			a.settingsVaultID = ""
			a.main.Content = a.makeCurrentVaultView()
			a.main.Refresh()
			a.showCurrentVaultView()
			return nil
		},
		Back: func() {
			a.showVaultSettings()
		},
	})
	a.win.SetContent(view)
}
