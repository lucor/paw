// SPDX-FileCopyrightText: 2022-2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"log"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/data/binding"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
)

// makeEditItemView builds the screen for editing or creating an item.
func (a *app) makeEditItemView(original *model.Item, isNew bool) fyne.CanvasObject {
	switch original.Metadata.Type {
	case model.LoginItemType:
		return a.makeLoginEditView(original, isNew)
	case model.PasswordItemType:
		return a.makePasswordEditView(original, isNew)
	case model.NoteItemType:
		return a.makeNoteEditView(original, isNew)
	case model.SSHKeyItemType:
		return a.makeSSHKeyEditView(original, isNew)
	case model.APIKeyItemType:
		return a.makeAPIKeyEditView(original, isNew)
	case model.CreditCardItemType:
		return a.makeCreditCardEditView(original, isNew)
	case model.WiFiItemType:
		return a.makeWiFiEditView(original, isNew)
	}
	dialog.ShowError(fmt.Errorf("unsupported entry type"), a.win)
	return a.main
}

func (a *app) makeWiFiEditView(original *model.Item, isNew bool) fyne.CanvasObject {
	editor, err := NewWiFiEditor(original, isNew)
	if err != nil {
		dialog.ShowError(err, a.win)
		return a.main
	}
	editor.tags.SetSuggestions(availableItemTags(a.vault))
	returnBack := func() {
		if isNew {
			a.showCurrentVaultView()
			return
		}
		a.showItemView(original)
	}
	editor.BackButton.OnTapped = func() { a.confirmEditorBack(editor.IsDirty(), returnBack) }
	editor.SaveButton.OnTapped = func() {
		item, err := editor.UpdatedItem()
		if err != nil {
			if !editor.HasValidationErrors() {
				dialog.ShowError(err, a.win)
			}
			return
		}
		a.saveEditedItem(item, isNew)
	}
	return editor.View
}

func (a *app) makeCreditCardEditView(original *model.Item, isNew bool) fyne.CanvasObject {
	editor, err := NewCreditCardEditor(original, isNew)
	if err != nil {
		dialog.ShowError(err, a.win)
		return a.main
	}
	editor.tags.SetSuggestions(availableItemTags(a.vault))
	returnBack := func() {
		if isNew {
			a.showCurrentVaultView()
			return
		}
		a.showItemView(original)
	}
	editor.BackButton.OnTapped = func() { a.confirmEditorBack(editor.IsDirty(), returnBack) }
	editor.SaveButton.OnTapped = func() {
		item, err := editor.UpdatedItem()
		if err != nil {
			if !editor.HasValidationErrors() {
				dialog.ShowError(err, a.win)
			}
			return
		}
		a.saveEditedItem(item, isNew)
	}
	return editor.View
}

func (a *app) makeAPIKeyEditView(original *model.Item, isNew bool) fyne.CanvasObject {
	editor, err := NewAPIKeyEditor(original, isNew)
	if err != nil {
		dialog.ShowError(err, a.win)
		return a.main
	}
	editor.tags.SetSuggestions(availableItemTags(a.vault))
	returnBack := func() {
		if isNew {
			a.showCurrentVaultView()
			return
		}
		a.showItemView(original)
	}
	editor.BackButton.OnTapped = func() { a.confirmEditorBack(editor.IsDirty(), returnBack) }
	editor.SaveButton.OnTapped = func() {
		item, err := editor.UpdatedItem()
		if err != nil {
			if !editor.HasValidationErrors() {
				dialog.ShowError(err, a.win)
			}
			return
		}
		a.saveEditedItem(item, isNew)
	}
	return editor.View
}

func (a *app) makeSSHKeyEditView(original *model.Item, isNew bool) fyne.CanvasObject {
	editor, err := NewSSHKeyEditor(original, isNew)
	if err != nil {
		dialog.ShowError(err, a.win)
		return a.main
	}
	editor.tags.SetSuggestions(availableItemTags(a.vault))
	editor.ConnectWindow(a.win)
	a.sshEditor = editor
	returnBack := func() {
		if isNew {
			a.showCurrentVaultView()
			return
		}
		a.showItemView(original)
	}
	editor.BackButton.OnTapped = func() { a.confirmEditorBack(editor.IsDirty(), returnBack) }
	editor.SaveButton.OnTapped = func() {
		item, err := editor.UpdatedItem()
		if err != nil {
			if !editor.HasValidationErrors() {
				dialog.ShowError(err, a.win)
			}
			return
		}
		save := func() { a.saveEditedItem(item, isNew) }
		if !isNew && editor.KeyReplaced() {
			dialog.NewCustomConfirm("Replace SSH key?", "Replace", "Cancel", widget.NewLabel("The existing key will be replaced when you save."), func(replace bool) {
				if replace {
					save()
				}
			}, a.win).Show()
			return
		}
		save()
	}
	settings := model.NewDefaultSettings()
	if a.settings != nil {
		settings = a.settings
	}
	editor.GeneratePassphraseButton.OnTapped = func() {
		password := binding.NewString()
		password.AddListener(binding.NewDataListener(func() {
			value, _ := password.Get()
			editor.Passphrase.SetText(value)
			editor.PasswordSpec.Value = value
		}))
		NewPasswordGenerator(settings.Password).ShowPasswordGenerator(password, editor.PasswordSpec, a.win)
	}
	return editor.View
}

// makeLoginEditView installs the normal editor's cleanup after construction.
func (a *app) makeLoginEditView(original *model.Item, isNew bool) fyne.CanvasObject {
	editor, cancel, err := a.buildLoginEditor(original, isNew, a.vault)
	if err != nil {
		dialog.ShowError(err, a.win)
		return a.main
	}
	a.detailCancel = cancel
	return editor.View
}

// buildLoginEditor prepares the normal Save and Back actions without replacing
// the current detail or taking ownership of its cleanup.
func (a *app) buildLoginEditor(original *model.Item, isNew bool, vault *model.Vault) (*LoginEditor, context.CancelFunc, error) {
	settings := model.NewDefaultSettings()
	if a.settings != nil {
		settings = a.settings
	}
	ctx, cancel := context.WithCancel(context.Background())
	editor, err := NewLoginEditor(ctx, original, LoginEditorOptions{
		IsNew:                     isNew,
		FaviconDownloader:         settings.FaviconDownloader,
		PasswordEstimatorDisabled: settings.PasswordEstimatorDisabled,
	})
	if err != nil {
		cancel()
		return nil, nil, err
	}
	editor.tags.SetSuggestions(availableItemTags(vault))
	returnBack := func() {
		if isNew {
			a.showCurrentVaultView()
			return
		}
		a.showItemView(original)
	}
	editor.BackButton.OnTapped = func() { a.confirmEditorBack(editor.IsDirty(), returnBack) }
	editor.SaveButton.OnTapped = func() {
		item, err := editor.UpdatedItem()
		if err != nil {
			if !editor.HasValidationErrors() {
				dialog.ShowError(err, a.win)
			}
			return
		}
		a.saveEditedItem(item, isNew)
	}
	editor.TOTPSettings.OnTapped = func() {
		showTOTPSettingsDialog(editor, a.win)
	}
	editor.GenerateButton.OnTapped = func() {
		password := binding.NewString()
		password.AddListener(binding.NewDataListener(func() {
			value, _ := password.Get()
			editor.Password.Entry.SetText(value)
		}))
		NewPasswordGenerator(settings.Password).ShowPasswordGenerator(password, editor.PasswordSpec, a.win)
	}
	return editor, cancel, nil
}

func (a *app) makePasswordEditView(original *model.Item, isNew bool) fyne.CanvasObject {
	editor, err := NewPasswordEditor(original, PasswordEditorOptions{
		IsNew:                     isNew,
		PasswordEstimatorDisabled: a.passwordEstimatorDisabled(),
	})
	if err != nil {
		dialog.ShowError(err, a.win)
		return a.main
	}
	editor.tags.SetSuggestions(availableItemTags(a.vault))
	returnBack := func() {
		if isNew {
			a.showCurrentVaultView()
			return
		}
		a.showItemView(original)
	}
	editor.BackButton.OnTapped = func() { a.confirmEditorBack(editor.IsDirty(), returnBack) }
	editor.SaveButton.OnTapped = func() {
		item, err := editor.UpdatedItem()
		if err != nil {
			if !editor.HasValidationErrors() {
				dialog.ShowError(err, a.win)
			}
			return
		}
		a.saveEditedItem(item, isNew)
	}
	editor.GenerateButton.OnTapped = func() {
		settings := model.NewDefaultSettings()
		if a.settings != nil {
			settings = a.settings
		}
		password := binding.NewString()
		password.AddListener(binding.NewDataListener(func() {
			value, _ := password.Get()
			editor.Password.Entry.SetText(value)
		}))
		NewPasswordGenerator(settings.Password).ShowPasswordGenerator(password, editor.PasswordSpec, a.win)
	}
	return editor.View
}

func (a *app) makeNoteEditView(original *model.Item, isNew bool) fyne.CanvasObject {
	editor, err := NewNoteEditor(original, isNew)
	if err != nil {
		dialog.ShowError(err, a.win)
		return a.main
	}
	editor.tags.SetSuggestions(availableItemTags(a.vault))
	returnBack := func() {
		if isNew {
			a.showCurrentVaultView()
			return
		}
		a.showItemView(original)
	}
	editor.BackButton.OnTapped = func() { a.confirmEditorBack(editor.IsDirty(), returnBack) }
	editor.SaveButton.OnTapped = func() {
		item, err := editor.UpdatedItem()
		if err != nil {
			if !editor.HasValidationErrors() {
				dialog.ShowError(err, a.win)
			}
			return
		}
		a.saveEditedItem(item, isNew)
	}
	return editor.View
}

func (a *app) confirmEditorBack(isDirty bool, returnBack func()) {
	if !isDirty {
		returnBack()
		return
	}
	dialog.NewCustomConfirm("Discard changes?", "Discard", "Keep editing", widget.NewLabel("Your changes will be lost."), func(discard bool) {
		if discard {
			returnBack()
		}
	}, a.win).Show()
}

func (a *app) saveEditedItem(item *model.Item, isNew bool) {
	now := uint64(time.Now().UTC().Unix())
	var previous *model.Item
	if !isNew {
		loaded, err := a.storage.LoadItem(a.vault, item.ID)
		if err != nil {
			dialog.ShowError(err, a.win)
			return
		}
		previous = loaded
		if item.Title != previous.Title {
			if err := a.vault.ValidateItemTitleAvailable(item.Title, item.Metadata.Type, item.ID); err != nil {
				dialog.ShowError(err, a.win)
				return
			}
		}
		if err := preservePersistedFiles(previous, item); err != nil {
			dialog.ShowError(err, a.win)
			return
		}
		updated, changed, err := model.PrepareItemEdit(previous, item, now, now)
		if err != nil {
			dialog.ShowError(err, a.win)
			return
		}
		if !changed {
			a.showItemView(previous)
			return
		}
		item = updated
	} else {
		if err := a.vault.ValidateItemTitleAvailable(item.Title, item.Metadata.Type, ""); err != nil {
			dialog.ShowError(err, a.win)
			return
		}
		item.ModifiedAt = &now
	}
	if err := a.storage.StoreItem(a.vault, item); err != nil {
		dialog.ShowError(err, a.win)
		return
	}
	if err := a.reconcileSSHKeyAgent(previous, item); err != nil {
		log.Println(err)
	}
	if a.audit != nil {
		a.audit.MarkStale()
	}
	a.refreshCurrentView()
	a.showItemView(item)
}

// reconcileSSHKeyAgent applies a saved or restored SSH item to the current vault's agent identity.
func (a *app) reconcileSSHKeyAgent(previous, updated *model.Item) error {
	previousSSHKey := previous != nil && previous.Metadata.Type == model.SSHKeyItemType
	updatedSSHKey := updated.Metadata.Type == model.SSHKeyItemType
	if !previousSSHKey && !updatedSSHKey {
		return nil
	}
	publicKey, comment, commentErr := model.SSHKeyCommentChanged(previous, updated)
	var reconcileErr error
	if commentErr != nil {
		reconcileErr = errors.Join(reconcileErr, commentErr)
	}
	if publicKey != nil {
		client := a.agentClient()
		if client == nil {
			return reconcileErr
		}
		err := client.UpdateSSHKeyComment(publicKey, comment, a.vaultID)
		a.invalidateAgentClient(err)
		return errors.Join(reconcileErr, err)
	}

	samePublicKey := false
	if previousSSHKey && updatedSSHKey {
		previousCredential, previousErr := previous.SSHKey()
		updatedCredential, updatedErr := updated.SSHKey()
		if previousErr == nil && updatedErr == nil {
			_, previousKey, previousErr := model.ParseSSHKey(previousCredential)
			_, updatedKey, updatedErr := model.ParseSSHKey(updatedCredential)
			if previousErr == nil && updatedErr == nil {
				samePublicKey = bytes.Equal(previousKey.Marshal(), updatedKey.Marshal())
			}
		}
	}

	if previousSSHKey && (!samePublicKey || previous.Metadata.AddToAgent && !updated.Metadata.AddToAgent) {
		reconcileErr = errors.Join(reconcileErr, a.removeSSHKeyFromAgent(previous))
	}
	if updatedSSHKey && updated.Metadata.AddToAgent &&
		!(previousSSHKey && samePublicKey && previous.Metadata.AddToAgent) {
		reconcileErr = errors.Join(reconcileErr, a.addSSHKeyToAgent(updated))
	}
	return reconcileErr
}

func preservePersistedFiles(previous, proposed *model.Item) error {
	if previous.Metadata.Type != model.NoteItemType && previous.Metadata.Type != model.LoginItemType {
		return nil
	}
	if proposed.Metadata.Type != previous.Metadata.Type {
		return nil
	}
	if _, err := previous.Files(); err != nil {
		return fmt.Errorf("cannot preserve attachment references: %w", err)
	}
	var files []jsontext.Value
	for _, raw := range previous.Credentials {
		typeName, err := cxf.CredentialTypeOf(raw)
		if err != nil {
			return fmt.Errorf("cannot preserve attachment references: %w", err)
		}
		if typeName == cxf.CredentialTypeFile {
			files = append(files, raw)
		}
	}
	credentials := make([]jsontext.Value, 0, len(proposed.Credentials)+len(files))
	fileIndex := 0
	for _, raw := range proposed.Credentials {
		typeName, err := cxf.CredentialTypeOf(raw)
		if err != nil {
			return fmt.Errorf("cannot preserve attachment references: %w", err)
		}
		if typeName != cxf.CredentialTypeFile {
			credentials = append(credentials, raw)
		} else if fileIndex < len(files) {
			credentials = append(credentials, files[fileIndex])
			fileIndex++
		}
	}
	credentials = append(credentials, files[fileIndex:]...)
	proposed.Credentials = credentials
	return nil
}

// deleteItem confirms deletion and updates the existing vault navigation.
func (a *app) deleteItem(original *model.Item) {
	showDeleteConfirmation("Delete item?", "Delete item", fmt.Sprintf("Permanently delete %q from this vault? This action cannot be undone.", original.Title), func() {
		if err := a.storage.DeleteItem(a.vault, original.ID); err != nil {
			dialog.ShowError(err, a.win)
			return
		}
		if err := a.removeSSHKeyFromAgent(original); err != nil {
			log.Println(err)
		}
		a.refreshCurrentView()
		a.showCurrentVaultView()
	}, a.win)
}
