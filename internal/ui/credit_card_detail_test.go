// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	json "encoding/json/v2"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
)

func TestCreditCardDetailFieldsAndControls(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	card := cxf.CreditCard{
		Number:             &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: " 0000 1234 "},
		FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "Name"},
		CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "Brand"},
		ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "2028-01"},
		VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "007"},
		PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "0001"},
		ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "2024-01"},
	}
	original, err := json.Marshal(card)
	require.NoError(t, err)
	view, secrets := detailCreditCard(card)
	window.SetContent(view)
	fields := view.(*fyne.Container).Objects
	expected := []struct {
		label, value string
		sensitive    bool
	}{
		{"Card number", " 0000 1234 ", true}, {"Full name", "Name", false}, {"Card type", "Brand", false},
		{"Expiry date", "2028-01", false}, {"Verification number", "007", true}, {"PIN", "0001", true}, {"Valid from", "2024-01", false},
	}
	require.Len(t, fields, len(expected))
	require.Len(t, secrets, 3)
	for i, item := range expected {
		require.Contains(t, auditTexts(fields[i]), item.label)
		buttons := detailIconButtons(t, fields[i])
		fynetest.Tap(buttons["Copy "+item.label])
		require.Equal(t, item.value, fyne.CurrentApp().Clipboard().Content())
		if !item.sensitive {
			require.Contains(t, auditTexts(fields[i]), item.value)
			require.NotContains(t, buttons, "Show "+item.label)
			continue
		}
		require.NotContains(t, auditTexts(fields[i]), item.value)
		fynetest.Tap(buttons["Show "+item.label])
		require.Contains(t, auditTexts(fields[i]), item.value)
		fynetest.Tap(buttons["Show "+item.label])
		require.NotContains(t, auditTexts(fields[i]), item.value)
		fynetest.Tap(buttons["Show "+item.label])
	}
	clearDetailSecrets(secrets)
	for _, secret := range secrets {
		require.Empty(t, secret.value)
		require.False(t, secret.revealed)
		require.Equal(t, secret.mask, secret.text.Text)
	}
	after, err := json.Marshal(card)
	require.NoError(t, err)
	require.Equal(t, original, after)
}

func TestCreditCardDetailEmptyAndOrdinaryFields(t *testing.T) {
	fynetest.NewTempApp(t)
	cases := []struct {
		name   string
		card   cxf.CreditCard
		fields []struct{ label, value string }
	}{
		{name: "empty", card: cxf.CreditCard{}},
		{name: "empty values", card: cxf.CreditCard{
			Number: &cxf.EditableField{}, FullName: &cxf.EditableField{}, CardType: &cxf.EditableField{},
			ExpiryDate: &cxf.EditableField{}, VerificationNumber: &cxf.EditableField{}, PIN: &cxf.EditableField{}, ValidFrom: &cxf.EditableField{},
		}},
		{name: "ordinary", card: cxf.CreditCard{
			FullName: &cxf.EditableField{Value: "  Alice  "}, CardType: &cxf.EditableField{Value: "Visa"},
			ExpiryDate: &cxf.EditableField{Value: "2030-09"}, ValidFrom: &cxf.EditableField{Value: "2025-03"},
		}, fields: []struct{ label, value string }{
			{label: "Full name", value: "  Alice  "}, {label: "Card type", value: "Visa"},
			{label: "Expiry date", value: "2030-09"}, {label: "Valid from", value: "2025-03"},
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			view, secrets := detailCreditCard(tc.card)
			require.Empty(t, secrets)
			if len(tc.fields) == 0 {
				require.Nil(t, view)
				return
			}
			fynetest.NewTempWindow(t, container.NewVBox(view))
			fields := view.(*fyne.Container).Objects
			require.Len(t, fields, len(tc.fields))
			buttons := detailIconButtons(t, view)
			for i, expected := range tc.fields {
				require.Contains(t, auditTexts(fields[i]), expected.label)
				require.Contains(t, auditTexts(fields[i]), expected.value)
				fynetest.Tap(buttons["Copy "+expected.label])
				require.Equal(t, expected.value, fyne.CurrentApp().Clipboard().Content())
			}
		})
	}
}
