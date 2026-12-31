// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
)

func TestCreditCardApplicationCreateEditHistoryAndRestore(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)
	var view fyne.CanvasObject
	fyne.DoAndWait(func() { view = application.main.Content })
	test.TapUI(t, uiIconButton(t, view, "Add entry"))
	test.TapMenuItem(t, window, "Credit card")
	require.Contains(t, test.WindowText(t, window), "New credit card")
	form := test.FindForm(t, test.WindowContent(t, window))
	var cardType *widget.SelectEntry
	fyne.DoAndWait(func() {
		for _, field := range form.Items {
			if field.Text == "Card type" {
				cardType, _ = field.Widget.(*widget.SelectEntry)
			}
		}
	})
	require.NotNil(t, cardType)
	test.TapUI(t, cardType.ActionItem.(fyne.Tappable))
	test.TapMenuItem(t, window, "Visa")
	var selectedType string
	fyne.DoAndWait(func() { selectedType = cardType.Text })
	require.Equal(t, "Visa", selectedType)
	itemsBeforeSave, err := vault.FilterItems("", model.CreditCardItemType)
	require.NoError(t, err)
	require.Empty(t, itemsBeforeSave)
	require.Contains(t, test.WindowText(t, window), "New credit card")
	test.TapUI(t, test.FindButton(t, form, "Additional fields"))
	for _, field := range []struct{ label, value string }{
		{"Title", "Travel card"}, {"Card number", "00 12-3456 7890"},
		{"Full name", "Alex Example"}, {"Card type", "Example"},
		{"Expiry date", "2030-09"}, {"Verification number", "007"},
		{"PIN", "0012"}, {"Valid from", "2025-03"},
	} {
		test.SetFormEntry(t, form, field.label, field.value)
	}
	addFunctionalCustomField(t, window, form, "Account", "account-42")
	addFunctionalTag(t, form, "travel")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	items, err := vault.FilterItems("Travel card", model.CreditCardItemType)
	require.NoError(t, err)
	require.Len(t, items, 1)
	created := loadFunctionalItem(t, store, vault, items[0].ID)
	require.Equal(t, model.CreditCardItemType, created.Metadata.Type)
	original, _, err := created.CreditCard()
	require.NoError(t, err)
	require.Equal(t, cxf.CredentialTypeCreditCard, original.Type)
	for _, field := range []struct {
		label, value, fieldType string
		field                   *cxf.EditableField
	}{
		{"Card number", "001234567890", cxf.FieldTypeConcealedString, original.Number},
		{"Full name", "Alex Example", cxf.FieldTypeString, original.FullName},
		{"Card type", "Example", cxf.FieldTypeString, original.CardType},
		{"Expiry date", "2030-09", cxf.FieldTypeYearMonth, original.ExpiryDate},
		{"Verification number", "007", cxf.FieldTypeConcealedString, original.VerificationNumber},
		{"PIN", "0012", cxf.FieldTypeConcealedString, original.PIN},
		{"Valid from", "2025-03", cxf.FieldTypeYearMonth, original.ValidFrom},
	} {
		require.NotNil(t, field.field, field.label)
		require.Equal(t, field.value, field.field.Value, field.label)
		require.Equal(t, field.fieldType, field.field.FieldType, field.label)
	}
	custom, err := created.CustomFields()
	require.NoError(t, err)
	require.Len(t, custom, 1)
	require.Len(t, custom[0].Credential.Fields, 1)
	require.Equal(t, "Account", custom[0].Credential.Fields[0].Label)
	require.Equal(t, "account-42", custom[0].Credential.Fields[0].Value)
	require.Equal(t, []string{"travel"}, created.Tags)

	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Back"))
	selectCreditCardAndOpen(t, application, window)
	openCreditCardEdit(t, window)
	form = test.FindForm(t, test.WindowContent(t, window))
	for _, field := range []struct{ label, value string }{
		{"Title", "Updated card"}, {"Card number", "99-00"},
		{"Full name", "Alex Updated"}, {"Verification number", "008"},
		{"Expiry date", ""}, {"PIN", ""}, {"Valid from", ""},
	} {
		test.SetFormEntry(t, form, field.label, field.value)
	}
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	updated := loadFunctionalItem(t, store, vault, created.ID)
	require.Equal(t, "Updated card", updated.Title)
	card, _, err := updated.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "9900", card.Number.Value)
	require.Equal(t, "Alex Updated", card.FullName.Value)
	require.Equal(t, "008", card.VerificationNumber.Value)
	require.Equal(t, original.CardType, card.CardType)
	require.Nil(t, card.ExpiryDate)
	require.Nil(t, card.PIN)
	require.Nil(t, card.ValidFrom)
	updatedCustom, err := updated.CustomFields()
	require.NoError(t, err)
	require.Equal(t, custom, updatedCustom)
	require.Equal(t, created.Tags, updated.Tags)

	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "History"))
	list := historyList(t, test.WindowContent(t, window))
	fyne.DoAndWait(func() { list.Select(0) })
	historical := test.WindowContent(t, window)
	require.Contains(t, test.ObjectText(t, historical), "Travel card")
	for _, field := range []struct {
		label, value string
		sensitive    bool
	}{
		{"Card number", "001234567890", true}, {"Full name", "Alex Example", false},
		{"Card type", "Example", false}, {"Expiry date", "2030-09", false},
		{"Verification number", "007", true}, {"PIN", "0012", true}, {"Valid from", "2025-03", false},
	} {
		text := test.ObjectText(t, historical)
		require.Contains(t, text, field.label)
		if field.sensitive {
			require.NotContains(t, text, field.value)
			require.NotNil(t, uiIconButton(t, historical, "Show "+field.label))
		} else {
			require.Contains(t, text, field.value)
		}
	}
	test.TapUI(t, test.FindButton(t, historical, "Restore"))
	test.TapUI(t, test.FindButton(t, test.TopOverlay(t, window), "Restore"))
	restored := loadFunctionalItem(t, store, vault, created.ID)
	restoredCard, _, err := restored.CreditCard()
	require.NoError(t, err)
	require.Equal(t, original, restoredCard)
	require.Equal(t, created.Title, restored.Title)
	restoredCustom, err := restored.CustomFields()
	require.NoError(t, err)
	require.Equal(t, custom, restoredCustom)
	require.Equal(t, created.Tags, restored.Tags)
	history, err := restored.History()
	require.NoError(t, err)
	require.NotEmpty(t, history.Entries)
	require.Equal(t, "Updated card", history.Entries[len(history.Entries)-1].Item.Title)
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "History"))
	list = historyList(t, test.WindowContent(t, window))
	fyne.DoAndWait(func() { list.Select(0) })
	require.Contains(t, test.WindowText(t, window), "Updated card")
}

func TestCreditCardApplicationDiscardAndInvalidDate(t *testing.T) {
	for _, tc := range []struct{ label, invalid, corrected, expiry, validFrom string }{
		{"Expiry date", "2030-13", "2031-02", "2031-02", "2025-03"},
		{"Valid from", "2025-00", "2026-04", "2030-09", "2026-04"},
	} {
		t.Run(tc.label, func(t *testing.T) {
			application, window, store, vault := newFunctionalVaultApp(t)
			item := functionalCreditCard(t)
			require.NoError(t, store.StoreItem(vault, item))
			original := loadFunctionalItem(t, store, vault, item.ID)
			hash, err := original.StateHash()
			require.NoError(t, err)
			originalHistory, err := original.History()
			require.NoError(t, err)
			originalSnapshot, err := original.Snapshot()
			require.NoError(t, err)
			fyne.DoAndWait(application.refreshCurrentView)
			selectCreditCardAndOpen(t, application, window)
			openCreditCardEdit(t, window)
			form := test.FindForm(t, test.WindowContent(t, window))
			test.SetFormEntry(t, form, "Title", "Discarded")
			test.SetFormEntry(t, form, "Card number", "9876")
			test.SetFormEntry(t, form, "Verification number", "999")
			test.SetFormEntry(t, form, "PIN", "9999")
			test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Back"))
			confirmation := test.TopOverlay(t, window)
			require.Contains(t, test.ObjectText(t, confirmation), "Discard changes?")
			test.TapUI(t, test.FindButton(t, confirmation, "Discard"))
			persisted := loadFunctionalItem(t, store, vault, item.ID)
			afterDiscard, err := persisted.StateHash()
			require.NoError(t, err)
			require.Equal(t, hash, afterDiscard)
			discardHistory, err := persisted.History()
			require.NoError(t, err)
			require.Equal(t, originalHistory, discardHistory)
			openCreditCardEdit(t, window)
			form = test.FindForm(t, test.WindowContent(t, window))
			test.SetFormEntry(t, form, "Title", "Corrected card")
			test.SetFormEntry(t, form, tc.label, tc.invalid)
			test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
			dialog := test.TopOverlay(t, window)
			require.Contains(t, strings.ToLower(test.ObjectText(t, dialog)), "invalid")
			persisted = loadFunctionalItem(t, store, vault, item.ID)
			afterInvalid, err := persisted.StateHash()
			require.NoError(t, err)
			require.Equal(t, hash, afterInvalid)
			invalidHistory, err := persisted.History()
			require.NoError(t, err)
			require.Equal(t, originalHistory, invalidHistory)
			test.TapUI(t, test.FindButton(t, dialog, "OK"))
			require.Contains(t, test.WindowText(t, window), "Edit credit card")
			test.SetFormEntry(t, form, tc.label, tc.corrected)
			test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
			persisted = loadFunctionalItem(t, store, vault, item.ID)
			require.Equal(t, "Corrected card", persisted.Title)
			card, _, err := persisted.CreditCard()
			require.NoError(t, err)
			require.Equal(t, tc.expiry, card.ExpiryDate.Value)
			require.Equal(t, tc.validFrom, card.ValidFrom.Value)
			savedHistory, err := persisted.History()
			require.NoError(t, err)
			require.Len(t, savedHistory.Entries, len(originalHistory.Entries)+1)
			require.Equal(t, originalHistory.Entries, savedHistory.Entries[:len(originalHistory.Entries)])
			require.Equal(t, *originalSnapshot, savedHistory.Entries[len(originalHistory.Entries)].Item)
		})
	}
}

func TestCreditCardApplicationDetailSecretsAndLock(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)
	item := functionalCreditCard(t)
	card, index, err := item.CreditCard()
	require.NoError(t, err)
	card.Number.FieldType = cxf.FieldTypeString
	card.VerificationNumber.FieldType = cxf.FieldTypeString
	card.PIN.FieldType = cxf.FieldTypeString
	card.FullName = &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "Alice"}
	card.CardType = &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "Visa"}
	card.ExpiryDate.FieldType = cxf.FieldTypeConcealedString
	card.ValidFrom.FieldType = cxf.FieldTypeConcealedString
	require.NoError(t, item.SetCreditCard(index, card))
	require.NoError(t, store.StoreItem(vault, item))
	fyne.DoAndWait(application.refreshCurrentView)
	selectCreditCardAndOpen(t, application, window)
	fields := []struct{ label, value string }{{"Card number", "990088776655"}, {"Verification number", "007"}, {"PIN", "0012"}}
	detail := test.WindowContent(t, window)
	for _, value := range []string{"Alice", "Visa", "2030-09", "2025-03"} {
		require.Contains(t, test.ObjectText(t, detail), value)
	}
	for _, field := range fields {
		require.NotContains(t, test.ObjectText(t, detail), field.value)
	}
	for _, field := range fields {
		test.TapUI(t, uiIconButton(t, detail, "Show "+field.label))
		require.Contains(t, test.ObjectText(t, detail), field.value)
	}
	test.TapUI(t, uiIconButton(t, detail, "Back"))
	for _, field := range fields {
		require.NotContains(t, test.ObjectText(t, detail), field.value)
	}
	selectCreditCardAndOpen(t, application, window)
	detail = test.WindowContent(t, window)
	for _, field := range fields {
		require.NotContains(t, test.ObjectText(t, detail), field.value)
	}
	for _, field := range fields {
		test.TapUI(t, uiIconButton(t, detail, "Show "+field.label))
		require.Contains(t, test.ObjectText(t, detail), field.value)
	}
	fyne.DoAndWait(application.lockVault)
	for _, field := range fields {
		require.NotContains(t, test.ObjectText(t, detail), field.value)
		fyne.DoAndWait(func() { fyne.CurrentApp().Clipboard().SetContent("stale") })
		test.TapUI(t, uiIconButton(t, detail, "Copy "+field.label))
		var copied string
		fyne.DoAndWait(func() { copied = fyne.CurrentApp().Clipboard().Content() })
		require.Empty(t, copied)
		test.TapUI(t, uiIconButton(t, detail, "Show "+field.label))
		require.NotContains(t, test.ObjectText(t, detail), field.value)
	}
}

func TestCreditCardApplicationEditConcealedCardType(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)
	item := functionalCreditCard(t)
	card, index, err := item.CreditCard()
	require.NoError(t, err)
	card.CardType = &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "Visa", Label: "Issuer"}
	require.NoError(t, item.SetCreditCard(index, card))
	require.NoError(t, store.StoreItem(vault, item))
	fyne.DoAndWait(application.refreshCurrentView)
	selectCreditCardAndOpen(t, application, window)
	openCreditCardEdit(t, window)
	form := test.FindForm(t, test.WindowContent(t, window))
	var selectEntry *widget.SelectEntry
	fyne.DoAndWait(func() {
		for _, field := range form.Items {
			if field.Text == "Card type" {
				selectEntry, _ = field.Widget.(*widget.SelectEntry)
			}
		}
	})
	require.NotNil(t, selectEntry)
	test.TapUI(t, selectEntry.ActionItem.(fyne.Tappable))
	test.TapMenuItem(t, window, "Mastercard")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	updated := loadFunctionalItem(t, store, vault, item.ID)
	card, _, err = updated.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "Mastercard", card.CardType.Value)
	require.Equal(t, cxf.FieldTypeConcealedString, card.CardType.FieldType)
	require.Equal(t, "Issuer", card.CardType.Label)
	require.Contains(t, test.WindowText(t, window), "Mastercard")
}

func TestCreditCardApplicationDeleteConfirmation(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)
	item := functionalCreditCard(t)
	require.NoError(t, store.StoreItem(vault, item))
	original := loadFunctionalItem(t, store, vault, item.ID)
	hash, err := original.StateHash()
	require.NoError(t, err)
	fyne.DoAndWait(application.refreshCurrentView)
	selectCreditCardAndOpen(t, application, window)
	detail := test.WindowContent(t, window)
	test.TapUI(t, uiIconButton(t, detail, "Entry actions"))
	test.TapMenuItem(t, window, "Delete entry")
	confirmation := test.TopOverlay(t, window)
	require.Contains(t, test.ObjectText(t, confirmation), item.Title)
	test.TapUI(t, test.FindButton(t, confirmation, "Cancel"))
	var overlay fyne.CanvasObject
	fyne.DoAndWait(func() { overlay = window.Canvas().Overlays().Top() })
	require.Nil(t, overlay)
	detail = test.WindowContent(t, window)
	require.Contains(t, test.ObjectText(t, detail), item.Title)
	require.NotNil(t, uiIconButton(t, detail, "Entry actions"))
	persisted := loadFunctionalItem(t, store, vault, item.ID)
	afterCancel, err := persisted.StateHash()
	require.NoError(t, err)
	require.Equal(t, hash, afterCancel)
	test.TapUI(t, uiIconButton(t, detail, "Entry actions"))
	test.TapMenuItem(t, window, "Delete entry")
	test.TapUI(t, test.FindButton(t, test.TopOverlay(t, window), "Delete item"))
	persistedVault, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	items, err := persistedVault.FilterItems("", model.CreditCardItemType)
	require.NoError(t, err)
	require.Empty(t, items)
	_, err = store.LoadItem(persistedVault, item.ID)
	require.EqualError(t, err, "item is not in the vault")
	require.Same(t, application.main, test.WindowContent(t, window))
	var count int
	var list *widget.List
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(application.main.Content) {
			if candidate, ok := object.(*widget.List); ok {
				list = candidate
				count = candidate.Length()
				break
			}
		}
	})
	require.NotNil(t, list)
	require.Zero(t, count)
}

func functionalCreditCard(t *testing.T) *model.Item {
	t.Helper()
	item, err := model.NewCreditCard("Travel card", cxf.CreditCard{
		Type:               cxf.CredentialTypeCreditCard,
		Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "990088776655"},
		VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "007"},
		PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "0012"},
		ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-09"},
		ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-03"},
	})
	require.NoError(t, err)
	return item
}

func selectCreditCardAndOpen(t *testing.T, application *app, window fyne.Window) {
	t.Helper()
	var view fyne.CanvasObject
	var list *widget.List
	category := "All items"
	fyne.DoAndWait(func() {
		view = application.main.Content
		if options := application.filter[application.vaultID]; options != nil && options.ItemType == model.CreditCardItemType {
			category = "Credit cards"
		}
		for _, object := range fynetest.LaidOutObjects(view) {
			if candidate, ok := object.(*widget.List); ok {
				list = candidate
			}
		}
	})
	require.NotNil(t, list)
	chooseEntryCategory(t, fyne.CurrentApp(), window, findEntryListLabel(t, view, category), "Credit cards")
	var selectedType model.ItemType
	fyne.DoAndWait(func() {
		if options := application.filter[application.vaultID]; options != nil {
			selectedType = options.ItemType
		}
	})
	require.Equal(t, model.CreditCardItemType, selectedType)
	var length int
	fyne.DoAndWait(func() { length = list.Length() })
	require.Equal(t, 1, length)
	fyne.DoAndWait(func() { list.Select(0) })
}

func openCreditCardEdit(t *testing.T, window fyne.Window) {
	t.Helper()
	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Entry actions"))
	test.TapMenuItem(t, window, "Edit entry")
	require.Contains(t, test.WindowText(t, window), "Edit credit card")
}
