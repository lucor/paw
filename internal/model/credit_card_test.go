// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package model

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
)

func TestCreditCardRoundTrip(t *testing.T) {
	field := func(value string) *cxf.EditableField { return &cxf.EditableField{Value: value} }
	card := cxf.CreditCard{
		Type:               cxf.CredentialTypeCreditCard,
		Number:             field("0012- 0345"),
		FullName:           field("A Person"),
		CardType:           field("Any card"),
		VerificationNumber: field("007"),
		PIN:                field("0012"),
		ExpiryDate:         field("2029-01"),
		ValidFrom:          field("2030-12"),
	}
	item, err := NewCreditCard("Card", card)
	require.NoError(t, err)
	require.Equal(t, "0012- 0345", card.Number.Value)
	require.Equal(t, CreditCardItemType, item.Metadata.Type)
	require.Equal(t, "Credit card", CreditCardItemType.Label())
	require.NoError(t, item.Validate())
	got, index, err := item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, 0, index)
	require.Equal(t, "00120345", got.Number.Value)
	require.Equal(t, "007", got.VerificationNumber.Value)
	require.Equal(t, "0012", got.PIN.Value)
	require.Equal(t, cxf.FieldTypeConcealedString, got.Number.FieldType)
	require.Equal(t, cxf.FieldTypeConcealedString, got.VerificationNumber.FieldType)
	require.Equal(t, cxf.FieldTypeConcealedString, got.PIN.FieldType)
	require.Equal(t, cxf.FieldTypeString, got.FullName.FieldType)
	require.Equal(t, cxf.FieldTypeString, got.CardType.FieldType)
	require.Equal(t, cxf.FieldTypeYearMonth, got.ExpiryDate.FieldType)
	require.Equal(t, cxf.FieldTypeYearMonth, got.ValidFrom.FieldType)
	encoded, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	var restored Item
	require.NoError(t, json.Unmarshal(encoded, &restored))
	restoredCard, _, err := restored.CreditCard()
	require.NoError(t, err)
	require.Equal(t, got, restoredCard)
	empty, err := NewCreditCard("Empty", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard})
	require.NoError(t, err)
	require.NoError(t, empty.Validate())
	_, index, err = empty.CreditCard()
	require.NoError(t, err)
	require.Equal(t, 0, index)
	_, err = NewCreditCard(" ", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard})
	require.ErrorContains(t, err, "title is required")
}

func TestCreditCardUpdatesPreserveValuesAndMetadata(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{
		jsontext.Value(`{"type":"note","content":{"fieldType":"string","value":"keep"}}`),
		jsontext.Value(`{"type":"credit-card","number":{"fieldType":"string","value":"001- 23","label":"Number","futureField":true},"fullName":{"fieldType":"string","value":"Alice"},"pin":{"fieldType":"concealed-string","value":""},"futureCredential":{"keep":true}}`),
	}}
	card, index, err := item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, 1, index)
	before := append(jsontext.Value(nil), item.Credentials[1]...)
	require.NoError(t, item.SetCreditCard(index, card))
	require.Equal(t, before, item.Credentials[1])
	card.FullName = UpdateOptionalEditableField("Bob", card.FullName, cxf.FieldTypeString)
	require.NoError(t, item.SetCreditCard(index, card))
	require.Contains(t, string(item.Credentials[1]), `"futureCredential":{"keep":true}`)
	require.Contains(t, string(item.Credentials[1]), `"futureField":true`)
	require.JSONEq(t, `{"type":"note","content":{"fieldType":"string","value":"keep"}}`, string(item.Credentials[0]))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "001- 23", card.Number.Value)
	require.Equal(t, "", card.PIN.Value)
	card.Number = UpdateOptionalEditableField("00-42", card.Number, cxf.FieldTypeConcealedString)
	card.FullName = UpdateOptionalEditableField("", card.FullName, cxf.FieldTypeString)
	require.NoError(t, item.SetCreditCard(index, card))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "0042", card.Number.Value)
	require.Equal(t, cxf.FieldTypeString, card.Number.FieldType)
	require.Equal(t, "Number", card.Number.Label)
	require.Nil(t, card.FullName)
	require.Contains(t, string(item.Credentials[1]), `"futureField":true`)
	before = append(jsontext.Value(nil), item.Credentials[1]...)
	card.ExpiryDate = &cxf.EditableField{Value: "2027-13"}
	card.Number.Value = "99-99"
	require.Error(t, item.SetCreditCard(index, card))
	require.Equal(t, before, item.Credentials[1])
	require.Equal(t, "99-99", card.Number.Value)
	require.Error(t, item.SetCreditCard(-2, card))
	require.Error(t, item.SetCreditCard(2, card))
	require.ErrorContains(t, item.SetCreditCard(0, card), "not a credit card")
	require.Error(t, item.SetCreditCard(-1, cxf.CreditCard{}))
	require.NoError(t, item.SetCreditCard(-1, cxf.CreditCard{Type: cxf.CredentialTypeCreditCard}))
}

func TestValidateOptionalYearMonth(t *testing.T) {
	for _, value := range []string{"", "2026-01", "0000-12"} {
		require.NoError(t, ValidateOptionalYearMonth(value), value)
	}
	for _, value := range []string{"2026-00", "2026-13", "2026-1", "26-01", "2026-01-01", " 2026-01"} {
		require.Error(t, ValidateOptionalYearMonth(value), value)
	}
}

func TestCreditCardIndependentUpdatesAndClears(t *testing.T) {
	item, err := NewCreditCard("Card", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard})
	require.NoError(t, err)
	card, index, err := item.CreditCard()
	require.NoError(t, err)
	card.Number = UpdateOptionalEditableField("00-42", card.Number, cxf.FieldTypeConcealedString)
	require.NoError(t, item.SetCreditCard(index, card))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "0042", card.Number.Value)
	card.FullName = UpdateOptionalEditableField("Person", card.FullName, cxf.FieldTypeString)
	require.NoError(t, item.SetCreditCard(index, card))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	card.CardType = UpdateOptionalEditableField("Custom", card.CardType, cxf.FieldTypeString)
	require.NoError(t, item.SetCreditCard(index, card))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	card.VerificationNumber = UpdateOptionalEditableField("007", card.VerificationNumber, cxf.FieldTypeConcealedString)
	require.NoError(t, item.SetCreditCard(index, card))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	card.PIN = UpdateOptionalEditableField("001", card.PIN, cxf.FieldTypeConcealedString)
	require.NoError(t, item.SetCreditCard(index, card))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	card.ExpiryDate = UpdateOptionalEditableField("2031-02", card.ExpiryDate, cxf.FieldTypeYearMonth)
	require.NoError(t, item.SetCreditCard(index, card))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	card.ValidFrom = UpdateOptionalEditableField("2032-03", card.ValidFrom, cxf.FieldTypeYearMonth)
	require.NoError(t, item.SetCreditCard(index, card))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "0042", card.Number.Value)
	require.Equal(t, "Person", card.FullName.Value)
	require.Equal(t, "Custom", card.CardType.Value)
	require.Equal(t, "007", card.VerificationNumber.Value)
	require.Equal(t, "001", card.PIN.Value)
	require.Equal(t, "2031-02", card.ExpiryDate.Value)
	require.Equal(t, "2032-03", card.ValidFrom.Value)
	card.Number = UpdateOptionalEditableField("", card.Number, cxf.FieldTypeConcealedString)
	card.FullName = UpdateOptionalEditableField("", card.FullName, cxf.FieldTypeString)
	card.CardType = UpdateOptionalEditableField("", card.CardType, cxf.FieldTypeString)
	card.VerificationNumber = UpdateOptionalEditableField("", card.VerificationNumber, cxf.FieldTypeConcealedString)
	card.PIN = UpdateOptionalEditableField("", card.PIN, cxf.FieldTypeConcealedString)
	card.ExpiryDate = UpdateOptionalEditableField("", card.ExpiryDate, cxf.FieldTypeYearMonth)
	card.ValidFrom = UpdateOptionalEditableField("", card.ValidFrom, cxf.FieldTypeYearMonth)
	require.NoError(t, item.SetCreditCard(index, card))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	require.Nil(t, card.Number)
	require.Nil(t, card.FullName)
	require.Nil(t, card.CardType)
	require.Nil(t, card.VerificationNumber)
	require.Nil(t, card.PIN)
	require.Nil(t, card.ExpiryDate)
	require.Nil(t, card.ValidFrom)
}

func TestCreditCardDateValidationAndMetadata(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{jsontext.Value(`{"type":"credit-card","number":{"fieldType":"concealed-string","value":"0123","id":"AQ","label":"Card number","extensions":[{"name":"example.test/field","future":"keep"}],"futureField":true},"expiryDate":{"fieldType":"string","value":"old date"},"futureCredential":true}`)}}
	card, index, err := item.CreditCard()
	require.NoError(t, err)
	card.Number = UpdateOptionalEditableField("0456", card.Number, cxf.FieldTypeConcealedString)
	require.NoError(t, item.SetCreditCard(index, card))
	got, _, err := item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "old date", got.ExpiryDate.Value)
	require.Equal(t, "AQ", *got.Number.ID)
	require.Equal(t, "Card number", got.Number.Label)
	require.Contains(t, string(item.Credentials[0]), `"extensions":[{"name":"example.test/field","future":"keep"}]`)
	require.Contains(t, string(item.Credentials[0]), `"futureField":true`)
	require.Contains(t, string(item.Credentials[0]), `"futureCredential":true`)
	before := append(jsontext.Value(nil), item.Credentials[0]...)
	got.ExpiryDate = UpdateOptionalEditableField("2026-13", got.ExpiryDate, cxf.FieldTypeYearMonth)
	require.Error(t, item.SetCreditCard(index, got))
	require.Equal(t, before, item.Credentials[0])
	got.ExpiryDate = UpdateOptionalEditableField("2026-12", got.ExpiryDate, cxf.FieldTypeYearMonth)
	require.NoError(t, item.SetCreditCard(index, got))
	got, _, err = item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, cxf.FieldTypeString, got.ExpiryDate.FieldType)
	require.Equal(t, "2026-12", got.ExpiryDate.Value)
	_, err = NewCreditCard("Card", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard, ValidFrom: &cxf.EditableField{Value: "2026-1"}})
	require.Error(t, err)
	_, err = NewCreditCard("Card", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard, ExpiryDate: &cxf.EditableField{Value: ""}})
	require.NoError(t, err)
}

func TestCreditCardNormalizationAndSelection(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{
		jsontext.Value(`{"type":"note","content":{"fieldType":"string","value":"keep"}}`),
	}}
	_, index, err := item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, -1, index)
	require.NoError(t, item.SetCreditCard(-1, cxf.CreditCard{
		Type:       cxf.CredentialTypeCreditCard,
		Number:     &cxf.EditableField{Value: " - - "},
		ExpiryDate: &cxf.EditableField{Value: ""},
		ValidFrom:  &cxf.EditableField{Value: ""},
	}))
	card, index, err := item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, 1, index)
	require.Nil(t, card.Number)
	require.Nil(t, card.ExpiryDate)
	require.Nil(t, card.ValidFrom)
	require.JSONEq(t, `{"type":"credit-card"}`, string(item.Credentials[index]))
	card.Number = &cxf.EditableField{Value: "0012"}
	require.NoError(t, item.SetCreditCard(index, card))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	before := append(jsontext.Value(nil), item.Credentials[index]...)
	card.Number = UpdateOptionalEditableField("00- 12", card.Number, cxf.FieldTypeConcealedString)
	require.NoError(t, item.SetCreditCard(index, card))
	require.Equal(t, before, item.Credentials[index])
	require.Equal(t, "00- 12", card.Number.Value)
	require.NoError(t, item.SetCreditCard(-1, cxf.CreditCard{
		Type:     cxf.CredentialTypeCreditCard,
		FullName: &cxf.EditableField{Value: "Second"},
	}))
	card, index, err = item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, 1, index)
	require.Equal(t, "0012", card.Number.Value)
	require.Nil(t, card.FullName)
	card.Number = UpdateOptionalEditableField(" - ", card.Number, cxf.FieldTypeConcealedString)
	require.NoError(t, item.SetCreditCard(index, card))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	require.Nil(t, card.Number)
}

func TestCreditCardSetterUsesSuppliedKnownMetadata(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{jsontext.Value(`{"type":"credit-card","number":{"fieldType":"string","value":"123","label":"Old","futureField":true},"futureCredential":true}`)}}
	card, index, err := item.CreditCard()
	require.NoError(t, err)
	card.Number = UpdateOptionalEditableField("456", card.Number, cxf.FieldTypeConcealedString)
	require.Equal(t, "Old", card.Number.Label)
	require.Equal(t, cxf.FieldTypeString, card.Number.FieldType)
	require.NoError(t, item.SetCreditCard(index, card))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "Old", card.Number.Label)
	require.Equal(t, cxf.FieldTypeString, card.Number.FieldType)
	card.Number = &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "789", Label: "New"}
	require.NoError(t, item.SetCreditCard(index, card))
	card, _, err = item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "New", card.Number.Label)
	require.Equal(t, cxf.FieldTypeConcealedString, card.Number.FieldType)
	require.Contains(t, string(item.Credentials[index]), `"futureField":true`)
	require.Contains(t, string(item.Credentials[index]), `"futureCredential":true`)
}
