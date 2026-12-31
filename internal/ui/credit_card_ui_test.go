// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	pawtest "go.lucor.dev/paw/internal/test"
	"go.lucor.dev/paw/internal/ui/assets/icons"
	"go.lucor.dev/paw/internal/ui/widgets"
)

func TestCreditCardCategoryFiltering(t *testing.T) {
	appDriver := test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := pawtest.CreateVault(t, store, "Personal", model.DefaultVaultAppearance())
	card, err := model.NewCreditCard("Personal card", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard,
		Number: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4111111111111111"},
	})
	require.NoError(t, err)
	note, err := model.NewNote("Note", "body")
	require.NoError(t, err)
	note.Tags = []string{"Personal", "work"}
	for _, item := range []*model.Item{card, note} {
		require.NoError(t, store.StoreItem(vault, item))
	}
	vaultID := vault.Accounts[0].ID
	a := &app{win: window, storage: store, vault: vault, vaultID: vaultID, unlockedVault: map[string]*model.Vault{vaultID: vault}, filter: map[string]*vaultFilterOptions{}}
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
	chooseEntryCategory(t, appDriver, window, category, "Credit cards")
	require.Equal(t, 1, list.Length())
	require.Equal(t, model.CreditCardItemType, a.filter[vaultID].ItemType)
	require.Contains(t, auditTexts(view), "Personal card")
	require.NotContains(t, strings.Join(auditTexts(view), "\n"), "4111111111111111")
	summary, err := card.Summary()
	require.NoError(t, err)
	require.Equal(t, icons.CreditCard.Name(), summaryIcon(summary).Name())
	require.Equal(t, icons.CreditCard.Name(), syncReviewItemIcon(model.CreditCardItemType).Name())
}

func TestCreditCardTemplateAndEditorRouting(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)
	note, err := model.NewNote("Tagged", "body")
	require.NoError(t, err)
	note.Tags = []string{"Personal", "work"}
	require.NoError(t, store.StoreItem(vault, note))
	card, err := model.NewCreditCard("Personal card", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard})
	require.NoError(t, err)
	cardTemplate, err := newItemTemplate(model.CreditCardItemType)
	require.NoError(t, err)
	require.Equal(t, model.CreditCardItemType, cardTemplate.Metadata.Type)
	credential, index, err := cardTemplate.CreditCard()
	require.NoError(t, err)
	require.Zero(t, index)
	require.Equal(t, cxf.CredentialTypeCreditCard, credential.Type)
	require.Empty(t, cardTemplate.Title)
	require.Nil(t, credential.Number)
	require.Nil(t, credential.FullName)
	require.Nil(t, credential.CardType)
	require.Nil(t, credential.ExpiryDate)
	require.Nil(t, credential.VerificationNumber)
	require.Nil(t, credential.PIN)
	require.Nil(t, credential.ValidFrom)
	for _, tc := range []struct {
		name  string
		item  *model.Item
		isNew bool
		title string
	}{
		{name: "new", item: cardTemplate, isNew: true, title: "New credit card"},
		{name: "existing", item: card, isNew: false, title: "Edit credit card"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			editorView := application.makeEditItemView(tc.item, tc.isNew)
			require.Contains(t, auditTexts(editorView), tc.title)
			window.SetContent(editorView)
			add := pawtest.FindButton(t, editorView, "Add tag")
			require.NotNil(t, add)
			test.Tap(add)
			var input *widget.SelectEntry
			for _, object := range test.LaidOutObjects(editorView) {
				if candidate, ok := object.(*widget.SelectEntry); ok && candidate.PlaceHolder == "Tag" {
					input = candidate
					break
				}
			}
			require.NotNil(t, input)
			var dropdown *widget.Button
			for _, object := range test.WidgetRenderer(input).Objects() {
				if button, ok := object.(*widget.Button); ok {
					dropdown = button
				}
			}
			require.NotNil(t, dropdown)
			test.Tap(dropdown)
			pawtest.TapMenuItem(t, window, "Personal")
			var badge *widgets.Badge
			for _, object := range test.LaidOutObjects(editorView) {
				if candidate, ok := object.(*widgets.Badge); ok && candidate.Text == "Personal" {
					badge = candidate
				}
			}
			require.NotNil(t, badge, "selected suggestion appears as a tag")
		})
	}
}

func TestCreditCardAddMenuRoutesToEditor(t *testing.T) {
	application, window, _, _ := newFunctionalVaultApp(t)
	var view fyne.CanvasObject
	fyne.DoAndWait(func() { view = application.main.Content })
	pawtest.TapUI(t, uiIconButton(t, view, "Add entry"))
	pawtest.TapMenuItem(t, window, "Credit card")
	require.Contains(t, pawtest.WindowText(t, window), "New credit card")
}

func TestCreditCardDetailIntegration(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	fields := []struct {
		label, value string
		sensitive    bool
	}{
		{"Card number", "4111111111111111", true}, {"Full name", "Alice Example", false},
		{"Card type", "Example", false}, {"Expiry date", "2030-09", false},
		{"Verification number", "123", true}, {"PIN", "4567", true}, {"Valid from", "2025-03", false},
	}
	card := cxf.CreditCard{
		Type:               cxf.CredentialTypeCreditCard,
		Number:             &cxf.EditableField{Value: "4111111111111111"},
		FullName:           &cxf.EditableField{Value: "Alice Example"},
		CardType:           &cxf.EditableField{Value: "Example"},
		ExpiryDate:         &cxf.EditableField{Value: "2030-09"},
		VerificationNumber: &cxf.EditableField{Value: "123"},
		PIN:                &cxf.EditableField{Value: "4567"},
		ValidFrom:          &cxf.EditableField{Value: "2025-03"},
	}
	for _, tc := range []struct {
		name     string
		card     cxf.CreditCard
		expected []struct {
			label, value string
			sensitive    bool
		}
	}{
		{name: "complete", card: card, expected: fields},
		{name: "empty", card: cxf.CreditCard{Type: cxf.CredentialTypeCreditCard}, expected: nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item, err := model.NewCreditCard("Card", tc.card)
			require.NoError(t, err)
			view, clear, err := newEntryDetailWithClear(context.Background(), item, window, EntryDetailOptions{Back: func() {}, Edit: func() {}, Delete: func() {}})
			require.NoError(t, err)
			window.SetContent(view)
			for _, field := range fields {
				if len(tc.expected) == 0 {
					require.NotContains(t, auditTexts(view), field.label)
					buttons := detailIconButtons(t, view)
					require.NotContains(t, buttons, "Show "+field.label)
					require.NotContains(t, buttons, "Copy "+field.label)
				}
			}
			buttons := detailIconButtons(t, view)
			for _, field := range tc.expected {
				require.Contains(t, auditTexts(view), field.label)
				if !field.sensitive {
					require.Contains(t, auditTexts(view), field.value)
					continue
				}
				require.NotContains(t, auditTexts(view), field.value)
				button := buttons["Show "+field.label]
				require.NotNil(t, button)
				test.Tap(button)
				require.Contains(t, auditTexts(view), field.value)
			}
			clear()
			for _, field := range tc.expected {
				if field.sensitive {
					require.NotContains(t, auditTexts(view), field.value)
				}
			}
		})
	}
}
