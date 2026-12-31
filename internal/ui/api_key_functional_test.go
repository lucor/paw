// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
)

func TestAPIKeyApplicationSavesSlashTitle(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)
	openAPIKeyAddForm(t, application, window)
	form := test.FindForm(t, test.WindowContent(t, window))
	test.SetFormEntry(t, form, "Title", " /service//../key/ ")
	test.SetFormEntry(t, form, "API key", "secret")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	id := findAPIKeyID(t, vault, " /service//../key/ ")
	created := loadFunctionalItem(t, store, vault, id)
	require.Equal(t, " /service//../key/ ", created.Title)
	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Back"))
	selectAPIKeyCategoryAndOpen(t, application, window)
	openAPIKeyEditFromDetail(t, window, " /service//../key/ ")
	form = test.FindForm(t, test.WindowContent(t, window))
	test.SetFormEntry(t, form, "Title", "/renamed/key/")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	updated := loadFunctionalItem(t, store, vault, id)
	require.Equal(t, "/renamed/key/", updated.Title)
}

func TestApplicationSavesSlashTitlesForItemTypes(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind model.ItemType
	}{
		{name: "Login", kind: model.LoginItemType},
		{name: "Password", kind: model.PasswordItemType},
		{name: "Note", kind: model.NoteItemType},
		{name: "SSH key", kind: model.SSHKeyItemType},
	} {
		t.Run(tc.name, func(t *testing.T) {
			application, window, store, vault := newFunctionalVaultApp(t)
			var view fyne.CanvasObject
			fyne.DoAndWait(func() { view = application.main.Content })
			test.TapUI(t, uiIconButton(t, view, "Add entry"))
			test.TapMenuItem(t, window, tc.name)
			findTitle := func() *widget.Entry {
				content := test.WindowContent(t, window)
				if tc.kind != model.NoteItemType {
					return test.FindFormEntry(t, test.FindForm(t, content), "Title")
				}
				var entry *widget.Entry
				fyne.DoAndWait(func() {
					for _, object := range fynetest.LaidOutObjects(content) {
						if candidate, ok := object.(*widget.Entry); ok && !candidate.MultiLine {
							entry = candidate
							break
						}
					}
				})
				require.NotNil(t, entry)
				return entry
			}
			titleEntry := findTitle()
			save := test.FindButton(t, test.WindowContent(t, window), "Save")
			var disabled bool
			fyne.DoAndWait(func() { disabled = save.Disabled() })
			require.True(t, disabled)
			fyne.DoAndWait(func() { titleEntry.SetText(" \t ") })
			fyne.DoAndWait(func() { disabled = save.Disabled() })
			require.True(t, disabled)
			title := " /new//../item/ "
			fyne.DoAndWait(func() { titleEntry.SetText(title) })
			fyne.DoAndWait(func() { disabled = save.Disabled() })
			require.False(t, disabled)
			test.TapUI(t, save)
			loadedVault, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loadedVault.FindItem(title, tc.kind)
			require.NoError(t, err)
			created := loadFunctionalItem(t, store, vault, summary.ID)
			require.Equal(t, title, created.Title)
			detail := test.WindowContent(t, window)
			test.TapUI(t, uiIconButton(t, detail, "Entry actions"))
			test.TapMenuItem(t, window, "Edit entry")
			titleEntry = findTitle()
			fyne.DoAndWait(func() { titleEntry.SetText("/renamed//title/") })
			test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
			updated := loadFunctionalItem(t, store, vault, summary.ID)
			require.Equal(t, "/renamed//title/", updated.Title)
		})
	}
}

func TestAPIKeyApplicationCreateEditHistoryAndRestore(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)

	openAPIKeyAddForm(t, application, window)
	form := test.FindForm(t, test.WindowContent(t, window))
	require.NotContains(t, test.WindowText(t, window), "Username")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Additional fields"))
	test.SetFormEntry(t, form, "Title", "Example service")
	test.SetFormEntry(t, form, "API key", "  initial secret\n")
	test.SetFormEntry(t, form, "Username", "service-user")
	test.SetFormEntry(t, form, "Key type", "Bearer")
	test.SetFormEntry(t, form, "URL", "https://api.example.test/v1")
	selectedDate := "2026-01-02"
	test.SetFormEntry(t, form, "Valid from", selectedDate)
	test.SetFormEntry(t, form, "Expiry date", "2027-03-04")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Additional fields"))
	require.NotContains(t, test.WindowText(t, window), "Username")
	addFunctionalCustomField(t, window, form, "Account ID", " acct-42 \n")
	addFunctionalTag(t, form, "production")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))

	created := loadFunctionalItem(t, store, vault, findAPIKeyID(t, vault, "Example service"))
	require.Equal(t, model.APIKeyItemType, created.Metadata.Type)
	require.Equal(t, []string{"production"}, created.Tags)
	createdCredential, _, err := created.APIKey()
	require.NoError(t, err)
	require.Equal(t, "  initial secret\n", createdCredential.Key.Value)
	require.Equal(t, "service-user", createdCredential.Username.Value)
	require.Equal(t, "Bearer", createdCredential.KeyType.Value)
	require.Equal(t, "https://api.example.test/v1", createdCredential.URL.Value)
	require.Equal(t, selectedDate, createdCredential.ValidFrom.Value)
	require.Equal(t, "2027-03-04", createdCredential.ExpiryDate.Value)
	createdCustomFields, err := created.CustomFields()
	require.NoError(t, err)
	require.Len(t, createdCustomFields, 1)
	require.Equal(t, "Account ID", createdCustomFields[0].Credential.Fields[0].Label)
	require.Equal(t, " acct-42 \n", createdCustomFields[0].Credential.Fields[0].Value)

	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Back"))
	selectAPIKeyCategoryAndOpen(t, application, window)
	require.Contains(t, test.WindowText(t, window), "Example service")

	openAPIKeyEditFromDetail(t, window, "Example service")
	form = test.FindForm(t, test.WindowContent(t, window))
	test.SetFormEntry(t, form, "Title", "Discarded title")
	test.SetFormEntry(t, form, "API key", "discarded secret")
	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Back"))
	confirmation := test.TopOverlay(t, window)
	require.Contains(t, test.ObjectText(t, confirmation), "Discard changes?")
	test.TapUI(t, test.FindButton(t, confirmation, "Discard"))
	created = loadFunctionalItem(t, store, vault, created.ID)
	require.Equal(t, "Example service", created.Title)
	createdCredential, _, err = created.APIKey()
	require.NoError(t, err)
	require.Equal(t, "  initial secret\n", createdCredential.Key.Value)

	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Back"))
	selectAPIKeyCategoryAndOpen(t, application, window)
	openAPIKeyEditFromDetail(t, window, "Example service")
	form = test.FindForm(t, test.WindowContent(t, window))
	validFrom := test.FindFormEntry(t, form, "Valid from")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Additional fields"))
	originalStateHash, err := created.StateHash()
	require.NoError(t, err)
	test.SetFormEntry(t, form, "Title", "Should not save")
	fyne.DoAndWait(func() { validFrom.SetText("not a date") })
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	errorDialog := test.TopOverlay(t, window)
	require.Contains(t, strings.ToLower(test.ObjectText(t, errorDialog)), "invalid date")
	persistedVault, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	persistedItems, err := persistedVault.FilterItems("Example service", model.APIKeyItemType)
	require.NoError(t, err)
	require.Len(t, persistedItems, 1, "invalid date text must not persist another item")
	persistedItem, err := store.LoadItem(persistedVault, created.ID)
	require.NoError(t, err)
	persistedCredential, _, err := persistedItem.APIKey()
	require.NoError(t, err)
	require.Equal(t, selectedDate, persistedCredential.ValidFrom.Value, "invalid input must not save the stale selected date")
	persistedStateHash, err := persistedItem.StateHash()
	require.NoError(t, err)
	require.Equal(t, originalStateHash, persistedStateHash, "invalid date prevents saving the changed title")
	test.TapUI(t, test.FindButton(t, errorDialog, "OK"))
	fyne.DoAndWait(func() { validFrom.SetText(selectedDate) })
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Additional fields"))
	test.SetFormEntry(t, form, "Title", "Example service updated")
	test.SetFormEntry(t, form, "API key", "  rotated secret\n ")
	test.SetFormEntry(t, form, "Key type", "Custom token scheme")
	test.SetFormEntry(t, form, "URL", "https://api.example.test/v2")
	test.SetFormEntry(t, form, "Expiry date", "")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))

	updated := loadFunctionalItem(t, store, vault, created.ID)
	require.Equal(t, "Example service updated", updated.Title)
	updatedCredential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Equal(t, "  rotated secret\n ", updatedCredential.Key.Value)
	require.Equal(t, "https://api.example.test/v2", updatedCredential.URL.Value)
	require.Equal(t, "service-user", updatedCredential.Username.Value)
	require.Equal(t, "Custom token scheme", updatedCredential.KeyType.Value)
	require.Equal(t, selectedDate, updatedCredential.ValidFrom.Value)
	require.Nil(t, updatedCredential.ExpiryDate, "clearing an existing date removes the optional field")
	require.Equal(t, []string{"production"}, updated.Tags)
	updatedCustomFields, err := updated.CustomFields()
	require.NoError(t, err)
	require.Equal(t, " acct-42 \n", updatedCustomFields[0].Credential.Fields[0].Value)
	history, err := updated.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 1)
	require.Equal(t, "Example service", history.Entries[0].Item.Title)

	apiKeyDetail := test.WindowContent(t, window)
	require.NotContains(t, test.WindowText(t, window), "rotated secret")
	test.TapUI(t, test.FindButton(t, apiKeyDetail, "History"))
	historyView := test.WindowContent(t, window)
	apiKeyHistoryList := historyList(t, historyView)
	fyne.DoAndWait(func() { apiKeyHistoryList.Select(0) })
	historicalDetail := test.WindowContent(t, window)
	require.Contains(t, test.WindowText(t, window), "History ·")
	require.Contains(t, test.WindowText(t, window), "Example service")
	test.TapUI(t, test.FindButton(t, historicalDetail, "Restore"))
	confirmation = test.TopOverlay(t, window)
	test.TapUI(t, test.FindButton(t, confirmation, "Restore"))

	restored := loadFunctionalItem(t, store, vault, created.ID)
	require.Equal(t, "Example service", restored.Title)
	restoredCredential, _, err := restored.APIKey()
	require.NoError(t, err)
	require.Equal(t, "  initial secret\n", restoredCredential.Key.Value)
	require.Equal(t, "service-user", restoredCredential.Username.Value)
	require.Equal(t, "Bearer", restoredCredential.KeyType.Value)
	require.Equal(t, "https://api.example.test/v1", restoredCredential.URL.Value)
	require.Equal(t, "2027-03-04", restoredCredential.ExpiryDate.Value)
	require.Equal(t, []string{"production"}, restored.Tags)
	restoredCustomFields, err := restored.CustomFields()
	require.NoError(t, err)
	require.Equal(t, " acct-42 \n", restoredCustomFields[0].Credential.Fields[0].Value)
	_, err = os.Stat(filepath.Join(store.Root(), "paw.json"))
	require.True(t, os.IsNotExist(err), "creating, editing, and restoring an item must not create settings")
}

func TestAPIKeyApplicationDetailSecretAndLock(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)
	item, err := model.NewAPIKey("Delete after review", cxf.APIKey{
		Type: cxf.CredentialTypeAPIKey,
		Key:  &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "  exact private token\n"},
	})
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, item))
	fyne.DoAndWait(application.refreshCurrentView)
	selectAPIKeyCategoryAndOpen(t, application, window)
	detail := test.WindowContent(t, window)
	require.NotContains(t, test.WindowText(t, window), "exact private token")
	require.NotNil(t, uiIconButton(t, detail, "Show API key"))
	test.TapUI(t, uiIconButton(t, detail, "Copy API key"))
	var copiedSecret string
	fyne.DoAndWait(func() { copiedSecret = fyne.CurrentApp().Clipboard().Content() })
	require.Equal(t, "  exact private token\n", copiedSecret)
	test.TapUI(t, uiIconButton(t, detail, "Show API key"))
	require.Contains(t, test.WindowText(t, window), "exact private token")

	test.TapUI(t, uiIconButton(t, detail, "Back"))
	selectAPIKeyCategoryAndOpen(t, application, window)
	detail = test.WindowContent(t, window)
	require.NotContains(t, test.WindowText(t, window), "exact private token")
	test.TapUI(t, uiIconButton(t, detail, "Show API key"))
	require.Contains(t, test.WindowText(t, window), "exact private token")
	fyne.DoAndWait(application.lockVault)
	require.NotContains(t, test.ObjectText(t, detail), "exact private token")
	require.Contains(t, test.ObjectText(t, detail), "••••••")
	fyne.DoAndWait(func() { fyne.CurrentApp().Clipboard().SetContent("stale clipboard value") })
	test.TapUI(t, uiIconButton(t, detail, "Copy API key"))
	var copiedAfterLock string
	fyne.DoAndWait(func() { copiedAfterLock = fyne.CurrentApp().Clipboard().Content() })
	require.Empty(t, copiedAfterLock, "locking clears the value retained by the Copy action")
	test.TapUI(t, uiIconButton(t, detail, "Show API key"))
	require.NotContains(t, test.ObjectText(t, detail), "exact private token", "Show cannot recover a cleared secret")
}

func TestAPIKeyApplicationDeleteConfirmation(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)
	item, err := model.NewAPIKey("Delete after review", cxf.APIKey{
		Type: cxf.CredentialTypeAPIKey,
		Key:  &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "  exact private token\n"},
	})
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, item))
	fyne.DoAndWait(application.refreshCurrentView)
	selectAPIKeyCategoryAndOpen(t, application, window)
	detail := test.WindowContent(t, window)
	test.TapUI(t, uiIconButton(t, detail, "Entry actions"))
	test.TapMenuItem(t, window, "Delete entry")
	confirmation := test.TopOverlay(t, window)
	require.Contains(t, test.ObjectText(t, confirmation), "Delete after review")
	test.TapUI(t, test.FindButton(t, confirmation, "Cancel"))
	var overlay fyne.CanvasObject
	fyne.DoAndWait(func() { overlay = window.Canvas().Overlays().Top() })
	require.Nil(t, overlay, "cancelling deletion closes the confirmation dialog")
	detail = test.WindowContent(t, window)
	require.Contains(t, test.ObjectText(t, detail), "Delete after review")
	require.NotNil(t, uiIconButton(t, detail, "Entry actions"), "the item detail remains accessible")
	loaded := loadFunctionalItem(t, store, vault, item.ID)
	require.Equal(t, item.ID, loaded.ID, "cancelling deletion preserves encrypted storage")

	detail = test.WindowContent(t, window)
	test.TapUI(t, uiIconButton(t, detail, "Entry actions"))
	test.TapMenuItem(t, window, "Delete entry")
	confirmation = test.TopOverlay(t, window)
	test.TapUI(t, test.FindButton(t, confirmation, "Delete item"))

	persistedVault, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err, "the vault remains readable after deleting an item")
	apiKeys, err := persistedVault.FilterItems("", model.APIKeyItemType)
	require.NoError(t, err)
	require.Empty(t, apiKeys, "the deleted API key is absent from the persisted vault")
	_, err = store.LoadItem(persistedVault, item.ID)
	require.EqualError(t, err, "item is not in the vault")
	require.Same(t, application.main, test.WindowContent(t, window), "deletion returns to the vault list")
	var list *widget.List
	var itemCount int
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(application.main.Content) {
			if candidate, ok := object.(*widget.List); ok {
				list = candidate
				itemCount = candidate.Length()
				break
			}
		}
	})
	require.NotNil(t, list)
	require.Zero(t, itemCount, "the API keys list is empty after deletion")
	_, err = os.Stat(filepath.Join(store.Root(), "paw.json"))
	require.True(t, os.IsNotExist(err), "deleting an item must not create settings")
}

func newFunctionalVaultApp(t *testing.T) (*app, fyne.Window, *storage.FileStorage, *model.Vault) {
	t.Helper()
	fynetest.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	window.Resize(fyne.NewSize(440, 650))
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	vault := test.CreateVault(t, store, "Personal", model.DefaultVaultAppearance())
	application := &app{
		win:           window,
		main:          container.NewVScroll(widget.NewLabel("Vault")),
		settings:      model.NewDefaultSettings(),
		storage:       store,
		unlockedVault: map[string]*model.Vault{vault.Accounts[0].ID: vault},
		vault:         vault,
		vaultID:       vault.Accounts[0].ID,
		filter:        make(map[string]*vaultFilterOptions),
	}
	fyne.DoAndWait(func() {
		application.main = container.NewVScroll(application.makeCurrentVaultView())
		window.SetContent(application.main)
	})
	t.Cleanup(func() {
		application.closeItemDetail()
		application.closeCodesView()
		require.NoError(t, store.Close())
	})
	return application, window, store, vault
}

func openAPIKeyAddForm(t *testing.T, application *app, window fyne.Window) {
	t.Helper()
	var vaultView fyne.CanvasObject
	fyne.DoAndWait(func() { vaultView = application.main.Content })
	test.TapUI(t, uiIconButton(t, vaultView, "Add entry"))
	test.TapMenuItem(t, window, "API key")
	require.Contains(t, test.WindowText(t, window), "New API key")
}

func selectAPIKeyCategoryAndOpen(t *testing.T, application *app, window fyne.Window) {
	t.Helper()
	var view fyne.CanvasObject
	var list *widget.List
	fyne.DoAndWait(func() {
		view = application.main.Content
		for _, object := range fynetest.LaidOutObjects(view) {
			if candidate, ok := object.(*widget.List); ok {
				list = candidate
			}
		}
	})
	require.NotNil(t, list)
	categoryLabel := "All items"
	if options := application.filter[application.vaultID]; options != nil && options.ItemType == model.APIKeyItemType {
		categoryLabel = "API keys"
	}
	category := findEntryListLabel(t, view, categoryLabel)
	chooseEntryCategory(t, fyne.CurrentApp(), window, category, "API keys")
	require.Equal(t, model.APIKeyItemType, application.filter[application.vaultID].ItemType)
	var length int
	fyne.DoAndWait(func() { length = list.Length() })
	require.Equal(t, 1, length)
	fyne.DoAndWait(func() { list.Select(0) })
}

func openAPIKeyEditFromDetail(t *testing.T, window fyne.Window, title string) {
	t.Helper()
	require.Contains(t, test.WindowText(t, window), title)
	detail := test.WindowContent(t, window)
	test.TapUI(t, uiIconButton(t, detail, "Entry actions"))
	test.TapMenuItem(t, window, "Edit entry")
	require.Contains(t, test.WindowText(t, window), "Edit API key")
}

func addFunctionalCustomField(t *testing.T, window fyne.Window, form *widget.Form, name, value string) {
	t.Helper()
	add := test.FindButton(t, form, "Add field")
	require.NotNil(t, add)
	test.TapUI(t, add)
	overlay := test.TopOverlay(t, window)
	dialogForm := test.FindForm(t, overlay)
	test.SetFormEntry(t, dialogForm, "Field name", name)
	test.SetFormEntry(t, dialogForm, "Value", value)
	addField := test.FindButton(t, overlay, "Add")
	require.NotNil(t, addField)
	test.TapUI(t, addField)
}

func addFunctionalTag(t *testing.T, form *widget.Form, value string) {
	t.Helper()
	add := test.FindButton(t, form, "Add tag")
	require.NotNil(t, add)
	test.TapUI(t, add)
	var input *widget.SelectEntry
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(form) {
			if candidate, ok := object.(*widget.SelectEntry); ok && candidate.PlaceHolder == "Tag" {
				input = candidate
				break
			}
		}
	})
	require.NotNil(t, input)
	fyne.DoAndWait(func() {
		input.SetText(value)
		input.OnSubmitted(value)
	})
}

func findAPIKeyID(t *testing.T, vault *model.Vault, title string) string {
	t.Helper()
	items, err := vault.FilterItems(title, model.APIKeyItemType)
	require.NoError(t, err)
	require.Len(t, items, 1)
	return items[0].ID
}
