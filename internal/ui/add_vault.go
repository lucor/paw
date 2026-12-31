// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// AddVaultOptions connects the available ways to add a vault to their actions.
type AddVaultOptions struct {
	Back    func()
	Create  func()
	Restore func()
	Clone   func()
}

// NewAddVault shows the available ways to add a vault.
func NewAddVault(options AddVaultOptions) fyne.CanvasObject {
	var backButton fyne.CanvasObject
	if options.Back != nil {
		button := widget.NewButtonWithIcon("", icons.Back, options.Back)
		button.Importance = widget.LowImportance
		backButton = button
	}
	header := newPageHeader(backButton, newText("Add vault", titleStyle), nil)
	createRow := newNavigationRowWithSubtitle("Create new vault", "Start with an empty encrypted vault", navigationRowIcon(icons.PlusCircle), options.Create)
	restoreRow := newNavigationRowWithSubtitle("Restore from backup", "Create a vault from a backup file", navigationRowIcon(icons.ArchiveRestore), options.Restore)
	cloneRow := newNavigationRowWithSubtitle("Clone from device", "Create a vault from another Paw device", navigationRowIcon(icons.CopyPlus), options.Clone)
	choices := container.New(layout.NewVBoxLayout(), createRow, widget.NewSeparator(), restoreRow, widget.NewSeparator(), cloneRow)
	return newSecondaryPage(header, nil, container.NewVScroll(choices))
}

// ShowAddVaultOptions connects the Add Vault flow to navigation and vault creation.
type ShowAddVaultOptions struct {
	Back                      func()
	Create                    func(name, password string, appearance model.VaultAppearance, workFactor int) error
	Restore                   func()
	Clone                     func()
	PasswordEstimatorDisabled bool
}

// ShowAddVault opens the choice page and keeps Back navigation within the flow.
func ShowAddVault(window fyne.Window, options ShowAddVaultOptions) {
	showChoices := func() { ShowAddVault(window, options) }
	window.SetContent(NewAddVault(AddVaultOptions{
		Back: options.Back,
		Create: func() {
			window.SetContent(NewCreateVault(CreateVaultOptions{
				Back:                      showChoices,
				Create:                    options.Create,
				PasswordEstimatorDisabled: options.PasswordEstimatorDisabled,
			}))
		},
		Restore: options.Restore,
		Clone:   options.Clone,
	}))
}
