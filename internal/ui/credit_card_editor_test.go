// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"encoding/json/jsontext"
	"testing"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
)

func creditCardEditorFixture(t *testing.T) *model.Item {
	t.Helper()
	item, err := model.NewCreditCard("Card", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard})
	require.NoError(t, err)
	return item
}

func TestCreditCardEditorTypeSuggestions(t *testing.T) {
	fynetest.NewTempApp(t)
	item := creditCardEditorFixture(t)
	editor, err := NewCreditCardEditor(item, false)
	require.NoError(t, err)
	window := fynetest.NewTempWindow(t, editor.View)
	window.Resize(fyne.NewSize(430, 926))
	var selectEntry *widget.SelectEntry
	fyne.DoAndWait(func() {
		for _, field := range editor.form.Items {
			if field.Text == "Card type" {
				selectEntry, _ = field.Widget.(*widget.SelectEntry)
				break
			}
		}
	})
	require.NotNil(t, selectEntry)
	require.Empty(t, selectEntry.Text)
	for _, suggestion := range model.CreditCardTypeSuggestions() {
		fynetest.Tap(selectEntry.ActionItem.(fyne.Tappable))
		test.TapMenuItem(t, window, suggestion)
		require.Equal(t, suggestion, selectEntry.Text)
		selectEntry.SetText("")
	}
	fynetest.Tap(selectEntry.ActionItem.(fyne.Tappable))
	require.False(t, editor.IsDirty())
	fyne.DoAndWait(func() { window.Canvas().Overlays().Top().Hide() })
	require.False(t, editor.IsDirty())
	fynetest.Tap(selectEntry.ActionItem.(fyne.Tappable))
	test.TapMenuItem(t, window, "Visa")
	require.Equal(t, "Visa", editor.CardType.Text)
	require.True(t, editor.IsDirty())
	card, _, err := item.CreditCard()
	require.NoError(t, err)
	require.Nil(t, card.CardType)
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	card, _, err = updated.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "Visa", card.CardType.Value)
}

func TestCreditCardEditorTypePreservesMetadata(t *testing.T) {
	fynetest.NewTempApp(t)
	for _, tc := range []struct {
		name      string
		value     string
		wantDirty bool
	}{
		{name: "unchanged", value: "  custom Brand  ", wantDirty: false},
		{name: "changed", value: "  another Brand  ", wantDirty: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := creditCardEditorFixture(t)
			item.Credentials[0] = jsontext.Value(`{"type":"credit-card","cardType":{"fieldType":"string","value":"  custom Brand  ","label":"Issuer","futureField":{"keep":true}},"futureCredential":{"keep":true}}`)
			editor, err := NewCreditCardEditor(item, false)
			require.NoError(t, err)
			require.Equal(t, "  custom Brand  ", editor.CardType.Text)
			require.False(t, editor.IsDirty())
			editor.CardType.SetText(tc.value)
			require.Equal(t, tc.wantDirty, editor.IsDirty())
			updated, err := editor.UpdatedItem()
			require.NoError(t, err)
			card, _, err := updated.CreditCard()
			require.NoError(t, err)
			require.Equal(t, tc.value, card.CardType.Value)
			require.Equal(t, "Issuer", card.CardType.Label)
			require.Equal(t, cxf.FieldTypeString, card.CardType.FieldType)
			require.Contains(t, string(updated.Credentials[0]), `"futureField":{"keep":true}`)
			require.Contains(t, string(updated.Credentials[0]), `"futureCredential":{"keep":true}`)
		})
	}
}

func TestCreditCardEditorPresentationIgnoresFieldType(t *testing.T) {
	fynetest.NewTempApp(t)
	for _, tc := range []struct {
		name      string
		fieldType string
	}{
		{name: "ordinary", fieldType: "string"},
		{name: "concealed", fieldType: "concealed-string"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := creditCardEditorFixture(t)
			item.Credentials[0] = jsontext.Value(`{"type":"credit-card","number":{"fieldType":"` + tc.fieldType + `","value":"123"},"fullName":{"fieldType":"` + tc.fieldType + `","value":"Alice"},"cardType":{"fieldType":"` + tc.fieldType + `","value":"Visa","label":"Issuer","futureField":{"keep":true}},"expiryDate":{"fieldType":"` + tc.fieldType + `","value":"2030-01"},"verificationNumber":{"fieldType":"` + tc.fieldType + `","value":"123"},"pin":{"fieldType":"` + tc.fieldType + `","value":"1234"},"validFrom":{"fieldType":"` + tc.fieldType + `","value":"2024-01"},"futureCredential":{"keep":true}}`)
			editor, err := NewCreditCardEditor(item, false)
			require.NoError(t, err)
			window := fynetest.NewTempWindow(t, editor.View)
			window.Resize(fyne.NewSize(430, 926))
			for _, entry := range []*widget.Entry{editor.Number, editor.VerificationNumber, editor.PIN} {
				require.True(t, entry.Password)
			}
			for _, entry := range []*widget.Entry{editor.FullName, editor.CardType, editor.ExpiryDate, editor.ValidFrom} {
				require.False(t, entry.Password)
			}
			var selectEntry *widget.SelectEntry
			fyne.DoAndWait(func() {
				for _, field := range editor.form.Items {
					if field.Text == "Card type" {
						selectEntry, _ = field.Widget.(*widget.SelectEntry)
						break
					}
				}
			})
			require.NotNil(t, selectEntry)
			fynetest.Tap(selectEntry.ActionItem.(fyne.Tappable))
			test.TapMenuItem(t, window, "Mastercard")
			updated, err := editor.UpdatedItem()
			require.NoError(t, err)
			card, _, err := updated.CreditCard()
			require.NoError(t, err)
			require.Equal(t, "Mastercard", card.CardType.Value)
			require.Equal(t, tc.fieldType, card.CardType.FieldType)
			require.Equal(t, "Issuer", card.CardType.Label)
			require.Contains(t, string(updated.Credentials[0]), `"futureField":{"keep":true}`)
			require.Contains(t, string(updated.Credentials[0]), `"futureCredential":{"keep":true}`)
		})
	}
}

func TestCreditCardEditorFieldsAndDisclosure(t *testing.T) {
	fynetest.NewTempApp(t)
	item := creditCardEditorFixture(t)
	editor, err := NewCreditCardEditor(item, true)
	require.NoError(t, err)
	window := fynetest.NewTempWindow(t, editor.View)
	window.Resize(fyne.NewSize(430, 926))
	require.Contains(t, auditTexts(editor.View), "New credit card")
	require.True(t, editor.SaveButton.Disabled())
	require.False(t, editor.additional.expanded)
	require.False(t, editor.IsDirty())
	labels := make([]string, len(editor.form.Items))
	for index, field := range editor.form.Items {
		labels[index] = field.Text
	}
	require.Equal(t, []string{"Title", "Card number", "Full name", "Card type", "Expiry date", "Verification number", "", ""}, labels)
	for _, entry := range []*widget.Entry{editor.Number, editor.FullName, editor.CardType, editor.ExpiryDate, editor.VerificationNumber, editor.PIN, editor.ValidFrom} {
		require.Empty(t, entry.Text)
	}
	require.Equal(t, "YYYY-MM", editor.ExpiryDate.PlaceHolder)
	require.Equal(t, "YYYY-MM", editor.ValidFrom.PlaceHolder)
	require.True(t, editor.Number.Password)
	require.True(t, editor.VerificationNumber.Password)
	require.True(t, editor.PIN.Password)
	require.False(t, editor.FullName.Password)
	require.False(t, editor.CardType.Password)
	require.False(t, editor.ExpiryDate.Password)
	require.False(t, editor.ValidFrom.Password)
	editor.Title.SetText("Card")
	require.False(t, editor.SaveButton.Disabled())
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	card, _, err := updated.CreditCard()
	require.NoError(t, err)
	require.Nil(t, card.Number)
	require.Nil(t, card.FullName)
	require.Nil(t, card.CardType)
	require.Nil(t, card.ExpiryDate)
	require.Nil(t, card.VerificationNumber)
	require.Nil(t, card.PIN)
	require.Nil(t, card.ValidFrom)

	for _, tc := range []struct {
		name, fields string
		expanded     bool
	}{
		{name: "none", fields: ``, expanded: false},
		{name: "pin", fields: `,"pin":{"fieldType":"string","value":"001"}`, expanded: true},
		{name: "valid from", fields: `,"validFrom":{"fieldType":"year-month","value":"2024-01"}`, expanded: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := creditCardEditorFixture(t)
			item.Credentials[0] = jsontext.Value(`{"type":"credit-card"` + tc.fields + `}`)
			editor, err := NewCreditCardEditor(item, false)
			require.NoError(t, err)
			require.Equal(t, tc.expanded, editor.additional.expanded)
			require.False(t, editor.IsDirty())
			editor.additional.toggle()
			require.False(t, editor.IsDirty())
		})
	}
}

func TestCreditCardEditorValuesMaskingAndPreservation(t *testing.T) {
	fynetest.NewTempApp(t)
	item := creditCardEditorFixture(t)
	item.Credentials[0] = jsontext.Value(`{"type":"credit-card","number":{"fieldType":"string","value":"00-12","label":"Number","futureField":{"keep":true}},"fullName":{"fieldType":"concealed-string","value":"  A Person "},"cardType":{"fieldType":"concealed-string","value":"Custom"},"expiryDate":{"fieldType":"concealed-string","value":"2030-01"},"verificationNumber":{"fieldType":"string","value":"007"},"pin":{"fieldType":"string","value":"0012"},"validFrom":{"fieldType":"concealed-string","value":"2024-02"},"futureCredential":{"keep":true}}`)
	original := append(jsontext.Value(nil), item.Credentials[0]...)
	editor, err := NewCreditCardEditor(item, false)
	require.NoError(t, err)
	require.Contains(t, auditTexts(editor.View), "Edit credit card")
	require.True(t, editor.additional.expanded)
	for _, tc := range []struct {
		entry    *widget.Entry
		value    string
		password bool
	}{
		{editor.Number, "00-12", true}, {editor.FullName, "  A Person ", false}, {editor.CardType, "Custom", false},
		{editor.ExpiryDate, "2030-01", false}, {editor.VerificationNumber, "007", true}, {editor.PIN, "0012", true}, {editor.ValidFrom, "2024-02", false},
	} {
		require.Equal(t, tc.value, tc.entry.Text)
		require.Equal(t, tc.password, tc.entry.Password)
	}
	editor.Title.SetText("Renamed")
	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, original, updated.Credentials[0])
	require.Equal(t, original, item.Credentials[0])
	editor.Number.SetText("00- 34")
	require.Equal(t, "00- 34", editor.Number.Text)
	updated, err = editor.UpdatedItem()
	require.NoError(t, err)
	card, _, err := updated.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "0034", card.Number.Value)
	require.Equal(t, cxf.FieldTypeString, card.Number.FieldType)
	require.Equal(t, "Number", card.Number.Label)
	require.Contains(t, string(updated.Credentials[0]), `"futureField":{"keep":true}`)
	require.Contains(t, string(updated.Credentials[0]), `"futureCredential":{"keep":true}`)
	require.Equal(t, original, item.Credentials[0])
}

func TestCreditCardEditorUpdatesClearsAndDirty(t *testing.T) {
	fynetest.NewTempApp(t)
	for _, tc := range []struct {
		name, value, want, fieldType string
		entry                        func(*CreditCardEditor) *widget.Entry
		field                        func(cxf.CreditCard) *cxf.EditableField
	}{
		{"number", "00-12", "0012", cxf.FieldTypeConcealedString, func(e *CreditCardEditor) *widget.Entry { return e.Number }, func(c cxf.CreditCard) *cxf.EditableField { return c.Number }},
		{"name", " Person ", " Person ", cxf.FieldTypeString, func(e *CreditCardEditor) *widget.Entry { return e.FullName }, func(c cxf.CreditCard) *cxf.EditableField { return c.FullName }},
		{"type", "Custom", "Custom", cxf.FieldTypeString, func(e *CreditCardEditor) *widget.Entry { return e.CardType }, func(c cxf.CreditCard) *cxf.EditableField { return c.CardType }},
		{"expiry", "2030-01", "2030-01", cxf.FieldTypeYearMonth, func(e *CreditCardEditor) *widget.Entry { return e.ExpiryDate }, func(c cxf.CreditCard) *cxf.EditableField { return c.ExpiryDate }},
		{"verification", "007", "007", cxf.FieldTypeConcealedString, func(e *CreditCardEditor) *widget.Entry { return e.VerificationNumber }, func(c cxf.CreditCard) *cxf.EditableField { return c.VerificationNumber }},
		{"pin", "0012", "0012", cxf.FieldTypeConcealedString, func(e *CreditCardEditor) *widget.Entry { return e.PIN }, func(c cxf.CreditCard) *cxf.EditableField { return c.PIN }},
		{"valid from", "2025-02", "2025-02", cxf.FieldTypeYearMonth, func(e *CreditCardEditor) *widget.Entry { return e.ValidFrom }, func(c cxf.CreditCard) *cxf.EditableField { return c.ValidFrom }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := creditCardEditorFixture(t)
			original := append(jsontext.Value(nil), item.Credentials[0]...)
			editor, err := NewCreditCardEditor(item, false)
			require.NoError(t, err)
			tc.entry(editor).SetText(tc.value)
			require.True(t, editor.IsDirty())
			updated, err := editor.UpdatedItem()
			require.NoError(t, err)
			card, _, err := updated.CreditCard()
			require.NoError(t, err)
			require.Equal(t, tc.want, tc.field(card).Value)
			require.Equal(t, tc.fieldType, tc.field(card).FieldType)
			require.Equal(t, original, item.Credentials[0])
			clear, err := NewCreditCardEditor(updated, false)
			require.NoError(t, err)
			tc.entry(clear).SetText("")
			require.True(t, clear.IsDirty())
			cleared, err := clear.UpdatedItem()
			require.NoError(t, err)
			card, _, err = cleared.CreditCard()
			require.NoError(t, err)
			require.Nil(t, tc.field(card))
		})
	}
}

func TestCreditCardEditorValidationAndOtherDirtyState(t *testing.T) {
	fynetest.NewTempApp(t)
	item := creditCardEditorFixture(t)
	original := append(jsontext.Value(nil), item.Credentials[0]...)
	editor, err := NewCreditCardEditor(item, false)
	require.NoError(t, err)
	editor.Title.SetText(" ")
	require.True(t, editor.SaveButton.Disabled())
	_, err = editor.UpdatedItem()
	require.EqualError(t, err, "title is required")
	require.True(t, editor.HasValidationErrors())
	editor.Title.SetText("Card")
	require.False(t, editor.HasValidationErrors())
	require.False(t, editor.IsDirty())
	for _, entry := range []*widget.Entry{editor.ExpiryDate, editor.ValidFrom} {
		for _, tc := range []struct {
			value string
			valid bool
		}{{"", true}, {"2024-01", true}, {"2024-12", true}, {"2024-00", false}, {"2024-13", false}, {"2024-1", false}, {"2024-01-01", false}} {
			entry.SetText(tc.value)
			_, err := editor.UpdatedItem()
			if tc.valid {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
			require.Equal(t, original, item.Credentials[0])
		}
		entry.SetText("")
	}
	editor.Title.SetText("Changed")
	require.True(t, editor.IsDirty())
	editor.Title.SetText("Card")
	editor.additional.toggle()
	editor.customDisclosure.toggle()
	window := fynetest.NewTempWindow(t, editor.View)
	window.Resize(fyne.NewSize(430, 926))
	reveal, ok := editor.Number.ActionItem.(fyne.Tappable)
	require.True(t, ok)
	fynetest.Tap(reveal)
	require.False(t, editor.Number.Password)
	require.False(t, editor.IsDirty())
	fynetest.Tap(reveal)
	require.True(t, editor.Number.Password)
	require.False(t, editor.IsDirty())
	editor.tags.input.SetText("team")
	editor.tags.addTag()
	require.True(t, editor.IsDirty())
	tagged, err := editor.UpdatedItem()
	require.NoError(t, err)
	require.Equal(t, []string{"team"}, tagged.Tags)
	require.Empty(t, item.Tags)
	require.NoError(t, item.AppendCustomFields(cxf.CustomFields{
		Type:   cxf.CredentialTypeCustomFields,
		Fields: []cxf.EditableField{{FieldType: cxf.FieldTypeString, Label: "Location", Value: "Home"}},
	}))
	other, err := NewCreditCardEditor(item, false)
	require.NoError(t, err)
	other.customFields.groups[0].fields[0].field.Value = "Office"
	require.True(t, other.IsDirty())
	updated, err := other.UpdatedItem()
	require.NoError(t, err)
	require.Contains(t, string(updated.Credentials[1]), "Office")
	require.Contains(t, string(item.Credentials[1]), "Home")
}
