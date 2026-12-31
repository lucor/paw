// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	pawtest "go.lucor.dev/paw/internal/test"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

func TestAPIKeyDetailMasksRevealsCopiesAndClearsSecret(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	item, err := model.NewAPIKey("Service", cxf.APIKey{
		Type:       cxf.CredentialTypeAPIKey,
		Key:        &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "  private token\n"},
		Username:   &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "alice"},
		KeyType:    &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Bearer"},
		URL:        &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "https://example.test"},
		ValidFrom:  &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2026-01-01"},
		ExpiryDate: &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2027-01-01"},
	})
	require.NoError(t, err)
	view, clear, err := newEntryDetailWithClear(context.Background(), item, window, EntryDetailOptions{
		Back:   func() {},
		Edit:   func() {},
		Delete: func() {},
	})
	require.NoError(t, err)
	window.SetContent(view)
	texts := strings.Join(auditTexts(view), "\n")
	require.NotContains(t, texts, "private token")
	for _, value := range []string{"Username", "Key type", "URL", "Valid from", "Expiry date"} {
		require.Contains(t, texts, value)
	}
	buttons := detailIconButtons(t, view)
	require.Contains(t, buttons, "Show API key")
	require.Contains(t, buttons, "Copy API key")
	test.Tap(buttons["Copy API key"])
	require.Equal(t, "  private token\n", fyne.CurrentApp().Clipboard().Content())
	test.Tap(buttons["Show API key"])
	require.Contains(t, strings.Join(auditTexts(view), "\n"), "private token")
	clear()
	require.NotContains(t, strings.Join(auditTexts(view), "\n"), "private token")
	require.Equal(t, "Show API key", buttons["Show API key"].label)
}

func TestAPIKeyDetailOmitsEmptyFieldsAndSupportsHistory(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	item, err := model.NewAPIKey("Empty API key", cxf.APIKey{Type: cxf.CredentialTypeAPIKey})
	require.NoError(t, err)
	view, _, err := newEntryDetailWithClear(context.Background(), item, window, EntryDetailOptions{
		Historical: true,
		CapturedAt: 1790000000,
		Back:       func() {},
		Restore:    func() {},
	})
	require.NoError(t, err)
	texts := strings.Join(auditTexts(view), "\n")
	require.Contains(t, texts, "History ·")
	require.NotContains(t, texts, "Show API key")
	require.NotContains(t, texts, "Entry actions")
	var restore bool
	for _, object := range test.LaidOutObjects(view) {
		if button, ok := object.(*widget.Button); ok && button.Text == "Restore" {
			restore = true
		}
	}
	require.True(t, restore)
}

func TestAPIKeyCategoryFilteringSummaryIconAndAddRouting(t *testing.T) {
	appDriver := test.NewTempApp(t)
	item := apiKeyEditorFixture(t)
	summary, err := item.Summary()
	require.NoError(t, err)
	require.Empty(t, summary.Credentials, "API key values must not enter item summaries")
	require.Equal(t, icons.APIKey.Name(), summaryIcon(summary).Name())
	require.Equal(t, icons.APIKey.Name(), syncReviewItemIcon(model.APIKeyItemType).Name())

	options := entryListFixture()
	options.Categories = append(options.Categories, EntryCategory{ID: "api_key", Label: "API keys", Icon: icons.APIKey})
	options.Entries = append(options.Entries, EntryRow{Title: "Service", Category: "api_key", Icon: icons.APIKey, Open: func() {}})
	view := NewEntryList(options)
	window := test.NewTempWindow(t, view)
	window.Resize(fyne.NewSize(440, 650))
	var category *widget.Label
	var list *widget.List
	for _, object := range test.LaidOutObjects(view) {
		if label, ok := object.(*widget.Label); ok && label.Text == "All items" {
			category = label
		}
		if value, ok := object.(*widget.List); ok {
			list = value
		}
	}
	require.NotNil(t, category)
	require.NotNil(t, list)
	chooseEntryCategory(t, appDriver, window, category, "API keys")
	require.Equal(t, 1, list.Length())
	require.Contains(t, auditTexts(view), "Service")

	added := EntryKind("")
	options = entryListFixture()
	options.AddEntry = func(kind EntryKind) { added = kind }
	view = NewEntryList(options)
	window = test.NewTempWindow(t, view)
	for _, object := range test.LaidOutObjects(view) {
		button, ok := object.(*iconButton)
		if !ok || button.AccessibilityLabel() != "Add entry" {
			continue
		}
		test.Tap(button)
		menu := window.Canvas().Overlays().Top()
		require.NotNil(t, menu)
		for _, child := range test.LaidOutObjects(menu) {
			control, ok := child.(fyne.Widget)
			if !ok {
				continue
			}
			for _, rendered := range test.WidgetRenderer(control).Objects() {
				if label, ok := rendered.(*canvas.Text); ok && label.Text == "API key" {
					test.Tap(child.(fyne.Tappable))
				}
			}
		}
		break
	}
	require.Equal(t, EntryAPIKey, added)

	template, err := newItemTemplate(model.APIKeyItemType)
	require.NoError(t, err)
	require.Equal(t, model.APIKeyItemType, template.Metadata.Type)
	credential, index, err := template.APIKey()
	require.NoError(t, err)
	require.Zero(t, index)
	require.Equal(t, cxf.CredentialTypeAPIKey, credential.Type)
	application := &app{win: window, main: container.NewVScroll(widget.NewLabel("main"))}
	editView := application.makeEditItemView(template, true)
	require.Contains(t, auditTexts(editView), "New API key")
	routedEditor, err := NewAPIKeyEditor(template, true)
	require.NoError(t, err)
	require.Equal(t, []string{"Title", "API key", "", ""}, formItemLabels(routedEditor.form))
	require.IsType(t, &widget.Entry{}, routedEditor.KeyType)
	require.Equal(t, "e.g. Bearer, JWT", routedEditor.KeyType.PlaceHolder)
}

func TestVaultAPIKeyCategoryFiltering(t *testing.T) {
	appDriver := test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := pawtest.CreateVault(t, store, "Personal", model.DefaultVaultAppearance())
	apiKey, err := model.NewAPIKey("Service", cxf.APIKey{
		Type: cxf.CredentialTypeAPIKey,
		Key:  &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "never-list-this-secret"},
	})
	require.NoError(t, err)
	note, err := model.NewNote("Note", "body")
	require.NoError(t, err)
	for _, item := range []*model.Item{apiKey, note} {
		require.NoError(t, store.StoreItem(vault, item))
	}
	vaultID := vault.Accounts[0].ID
	a := &app{
		win:           window,
		storage:       store,
		vault:         vault,
		vaultID:       vaultID,
		unlockedVault: map[string]*model.Vault{vaultID: vault},
		filter:        map[string]*vaultFilterOptions{},
	}
	view := a.makeCurrentVaultView()
	window.SetContent(view)
	window.Resize(fyne.NewSize(440, 650))
	var category *widget.Label
	var list *widget.List
	for _, object := range test.LaidOutObjects(view) {
		if label, ok := object.(*widget.Label); ok && label.Text == "All items" {
			category = label
		}
		if value, ok := object.(*widget.List); ok {
			list = value
		}
	}
	require.NotNil(t, category)
	require.NotNil(t, list)
	require.Equal(t, 2, list.Length())
	chooseEntryCategory(t, appDriver, window, category, "API keys")
	require.Equal(t, 1, list.Length())
	require.Equal(t, model.APIKeyItemType, a.filter[vaultID].ItemType)
	require.Contains(t, auditTexts(view), "Service")
	require.NotContains(t, strings.Join(auditTexts(view), "\n"), "never-list-this-secret")
}

func formItemLabels(form *widget.Form) []string {
	labels := make([]string, len(form.Items))
	for index, item := range form.Items {
		labels[index] = item.Text
	}
	return labels
}
