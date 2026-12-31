// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
)

func TestCreditCardTypeSuggestions(t *testing.T) {
	want := []string{"American Express", "Bancomat", "Diners Club", "Discover", "JCB", "Maestro", "Mastercard", "RuPay", "UnionPay", "Visa"}
	suggestions := CreditCardTypeSuggestions()
	require.Equal(t, want, suggestions)
	suggestions[0] = "Changed"
	require.Equal(t, want, CreditCardTypeSuggestions())
}

func TestCreditCardRoundTrip(t *testing.T) {
	card := cxf.CreditCard{
		Type:               cxf.CredentialTypeCreditCard,
		Number:             UpdateOptionalEditableField("0012- 0345", nil, cxf.FieldTypeConcealedString),
		FullName:           UpdateOptionalEditableField("A Person", nil, cxf.FieldTypeString),
		CardType:           UpdateOptionalEditableField("Any card", nil, cxf.FieldTypeString),
		VerificationNumber: UpdateOptionalEditableField("007", nil, cxf.FieldTypeConcealedString),
		PIN:                UpdateOptionalEditableField("0012", nil, cxf.FieldTypeConcealedString),
		ExpiryDate:         UpdateOptionalEditableField("2029-01", nil, cxf.FieldTypeYearMonth),
		ValidFrom:          UpdateOptionalEditableField("2030-12", nil, cxf.FieldTypeYearMonth),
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
}

func TestCreditCardUpdatesPreserveValuesAndMetadata(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{
		jsontext.Value(`{"type":"note","content":{"fieldType":"string","value":"keep"}}`),
		jsontext.Value(`{"type":"credit-card","number":{"fieldType":"string","value":"001- 23","id":"AQ","label":"Number","extensions":[{"name":"example.test/number","future":true}],"futureField":{"keep":true}},"fullName":{"fieldType":"string","value":"Alice"},"pin":{"fieldType":"concealed-string","value":""},"expiryDate":{"fieldType":"year-month","value":"2028-07","id":"Ag","label":"Expiry","extensions":[{"name":"example.test/expiry","future":true}],"futureDateField":{"keep":true}},"validFrom":{"fieldType":"custom-month","value":"2027-03","id":"Aw","label":"Valid from","extensions":[{"name":"example.test/start","future":true}],"futureDateField":{"keep":true}},"futureCredential":{"keep":true}}`),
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
	require.Contains(t, string(item.Credentials[1]), `"futureField":{"keep":true}`)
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
	require.Equal(t, "AQ", *card.Number.ID)
	require.Equal(t, "Number", card.Number.Label)
	require.JSONEq(t, `{"name":"example.test/number","future":true}`, string(card.Number.Extensions[0]))
	require.Equal(t, "2028-07", card.ExpiryDate.Value)
	require.Equal(t, cxf.FieldTypeYearMonth, card.ExpiryDate.FieldType)
	require.Equal(t, "Ag", *card.ExpiryDate.ID)
	require.Equal(t, "Expiry", card.ExpiryDate.Label)
	require.JSONEq(t, `{"name":"example.test/expiry","future":true}`, string(card.ExpiryDate.Extensions[0]))
	require.Equal(t, "2027-03", card.ValidFrom.Value)
	require.Equal(t, "custom-month", card.ValidFrom.FieldType)
	require.Equal(t, "Aw", *card.ValidFrom.ID)
	require.Equal(t, "Valid from", card.ValidFrom.Label)
	require.JSONEq(t, `{"name":"example.test/start","future":true}`, string(card.ValidFrom.Extensions[0]))
	require.Nil(t, card.FullName)
	require.Contains(t, string(item.Credentials[1]), `"futureField":{"keep":true}`)
	require.Contains(t, string(item.Credentials[1]), `"futureDateField":{"keep":true}`)
	require.Contains(t, string(item.Credentials[1]), `"futureCredential":{"keep":true}`)
	before = append(jsontext.Value(nil), item.Credentials[1]...)
	card.ExpiryDate = UpdateEditableField("2027-13", nil, cxf.FieldTypeYearMonth)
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

func TestNewCreditCardValidatesOptionalYearMonth(t *testing.T) {
	cases := []struct {
		name       string
		expiryDate *cxf.EditableField
		validFrom  *cxf.EditableField
		wantError  bool
	}{
		{name: "absent dates"},
		{name: "valid expiry", expiryDate: UpdateEditableField("2026-12", nil, cxf.FieldTypeYearMonth)},
		{name: "valid start", validFrom: UpdateEditableField("2027-01", nil, cxf.FieldTypeString)},
		{name: "empty optional dates", expiryDate: UpdateEditableField("", nil, cxf.FieldTypeString), validFrom: UpdateEditableField("", nil, cxf.FieldTypeString)},
		{name: "invalid expiry month", expiryDate: UpdateEditableField("2026-13", nil, cxf.FieldTypeString), wantError: true},
		{name: "invalid start month", validFrom: UpdateEditableField("2026-00", nil, cxf.FieldTypeString), wantError: true},
		{name: "incorrect expiry format", expiryDate: UpdateEditableField("2026-1", nil, cxf.FieldTypeString), wantError: true},
		{name: "incorrect start format", validFrom: UpdateEditableField("26-01", nil, cxf.FieldTypeString), wantError: true},
		{name: "empty year-month expiry field", expiryDate: UpdateEditableField("", nil, cxf.FieldTypeYearMonth), wantError: true},
		{name: "empty year-month start field", validFrom: UpdateEditableField("", nil, cxf.FieldTypeYearMonth), wantError: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewCreditCard("Card", cxf.CreditCard{
				Type:       cxf.CredentialTypeCreditCard,
				ExpiryDate: tc.expiryDate,
				ValidFrom:  tc.validFrom,
			})
			if tc.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestSetCreditCardValidatesOptionalYearMonth(t *testing.T) {
	cases := []struct {
		name          string
		credential    cxf.CreditCard
		wantError     bool
		wantExpiry    *cxf.EditableField
		wantValidFrom *cxf.EditableField
	}{
		{
			name: "valid expiry string field",
			credential: cxf.CreditCard{
				Type:       cxf.CredentialTypeCreditCard,
				ExpiryDate: UpdateEditableField("2026-12", nil, cxf.FieldTypeString),
			},
			wantExpiry: UpdateEditableField("2026-12", nil, cxf.FieldTypeString),
		},
		{
			name: "valid start string field",
			credential: cxf.CreditCard{
				Type:      cxf.CredentialTypeCreditCard,
				ValidFrom: UpdateEditableField("2027-01", nil, "custom-month"),
			},
			wantValidFrom: UpdateEditableField("2027-01", nil, "custom-month"),
		},
		{
			name: "invalid expiry date",
			credential: cxf.CreditCard{
				Type:       cxf.CredentialTypeCreditCard,
				ExpiryDate: UpdateEditableField("2026-13", nil, cxf.FieldTypeString),
			},
			wantError: true,
		},
		{
			name: "invalid start date",
			credential: cxf.CreditCard{
				Type:      cxf.CredentialTypeCreditCard,
				ValidFrom: UpdateEditableField("2026-00", nil, cxf.FieldTypeString),
			},
			wantError: true,
		},
		{
			name: "incorrect expiry format",
			credential: cxf.CreditCard{
				Type:       cxf.CredentialTypeCreditCard,
				ExpiryDate: UpdateEditableField("2026-1", nil, cxf.FieldTypeString),
			},
			wantError: true,
		},
		{
			name: "incorrect start format",
			credential: cxf.CreditCard{
				Type:      cxf.CredentialTypeCreditCard,
				ValidFrom: UpdateEditableField("26-01", nil, cxf.FieldTypeString),
			},
			wantError: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item, err := NewCreditCard("Card", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard})
			require.NoError(t, err)
			before := append(jsontext.Value(nil), item.Credentials[0]...)
			_, index, err := item.CreditCard()
			require.NoError(t, err)
			err = item.SetCreditCard(index, tc.credential)
			if tc.wantError {
				require.ErrorContains(t, err, "invalid year-month")
				require.Equal(t, before, item.Credentials[0], "rejected updates leave the item unchanged")
				return
			}
			require.NoError(t, err)
			got, _, err := item.CreditCard()
			require.NoError(t, err)
			require.Equal(t, tc.wantExpiry, got.ExpiryDate)
			require.Equal(t, tc.wantValidFrom, got.ValidFrom)
		})
	}
}

func TestSetCreditCardRejectsUnchangedInvalidYearMonth(t *testing.T) {
	cases := []struct {
		name       string
		credential string
	}{
		{name: "expiry date", credential: `{"type":"credit-card","expiryDate":{"fieldType":"string","value":"old date"}}`},
		{name: "start date", credential: `{"type":"credit-card","validFrom":{"fieldType":"string","value":"2026-1"}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item := &Item{Credentials: []jsontext.Value{jsontext.Value(tc.credential)}}
			credential, index, err := item.CreditCard()
			require.NoError(t, err)
			before := append(jsontext.Value(nil), item.Credentials[index]...)
			err = item.SetCreditCard(index, credential)
			require.ErrorContains(t, err, "invalid year-month")
			require.Equal(t, before, item.Credentials[index], "rejected updates leave the item unchanged")
		})
	}
}

func TestSetCreditCardCorrectsInvalidYearMonthPreservingMetadata(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{jsontext.Value(`{"type":"credit-card","expiryDate":{"fieldType":"string","value":"old date","id":"AQ","label":"Expiry","extensions":[{"name":"example.test/expiry","future":true}],"futureField":{"keep":true}},"validFrom":{"fieldType":"custom-month","value":"2025-03","label":"Start"},"futureCredential":{"keep":true}}`)}}
	credential, index, err := item.CreditCard()
	require.NoError(t, err)
	credential.ExpiryDate = UpdateEditableField("2026-12", credential.ExpiryDate, credential.ExpiryDate.FieldType)
	require.NoError(t, item.SetCreditCard(index, credential))

	updated, _, err := item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "2026-12", updated.ExpiryDate.Value)
	require.Equal(t, cxf.FieldTypeString, updated.ExpiryDate.FieldType)
	require.Equal(t, "AQ", *updated.ExpiryDate.ID)
	require.Equal(t, "Expiry", updated.ExpiryDate.Label)
	require.JSONEq(t, `{"name":"example.test/expiry","future":true}`, string(updated.ExpiryDate.Extensions[0]))
	require.Equal(t, "2025-03", updated.ValidFrom.Value)
	require.Equal(t, "custom-month", updated.ValidFrom.FieldType)
	require.Contains(t, string(item.Credentials[0]), `"futureField":{"keep":true}`)
	require.Contains(t, string(item.Credentials[0]), `"futureCredential":{"keep":true}`)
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
		Number:     UpdateEditableField(" - - ", nil, cxf.FieldTypeConcealedString),
		ExpiryDate: UpdateEditableField("", nil, cxf.FieldTypeString),
		ValidFrom:  UpdateEditableField("", nil, cxf.FieldTypeString),
	}))
	card, index, err := item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, 1, index)
	require.Nil(t, card.Number)
	require.Equal(t, "", card.ExpiryDate.Value)
	require.Equal(t, "", card.ValidFrom.Value)
	card.Number = UpdateEditableField("0012", nil, cxf.FieldTypeConcealedString)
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
		FullName: UpdateEditableField("Second", nil, cxf.FieldTypeString),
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

func TestCreditCardNumberNormalization(t *testing.T) {
	cases := []struct {
		name     string
		previous *cxf.EditableField
		input    string
		want     *cxf.EditableField
	}{
		{name: "new formatted", input: "01- 23", want: UpdateEditableField("0123", nil, cxf.FieldTypeConcealedString)},
		{name: "only spaces and hyphens", input: " - ", want: nil},
		{name: "clear existing", previous: UpdateEditableField("123", nil, cxf.FieldTypeConcealedString), input: " - ", want: nil},
		{name: "unchanged empty", previous: UpdateEditableField("", nil, cxf.FieldTypeConcealedString), input: "", want: UpdateEditableField("", nil, cxf.FieldTypeConcealedString)},
		{name: "other characters remain", input: "1\t2-3", want: UpdateEditableField("1\t23", nil, cxf.FieldTypeConcealedString)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			previous := cxf.CreditCard{Type: cxf.CredentialTypeCreditCard, Number: tc.previous}
			card := cxf.CreditCard{Type: cxf.CredentialTypeCreditCard, Number: UpdateEditableField(tc.input, tc.previous, cxf.FieldTypeConcealedString)}
			got, err := prepareCreditCard(card, previous)
			require.NoError(t, err)
			require.Equal(t, tc.want, got.Number)
			require.Equal(t, tc.input, card.Number.Value)
		})
	}
}

func TestCreditCardPreservesSuppliedEmptyFields(t *testing.T) {
	card := cxf.CreditCard{
		Type:               cxf.CredentialTypeCreditCard,
		FullName:           UpdateEditableField("", nil, cxf.FieldTypeString),
		CardType:           UpdateEditableField("", nil, cxf.FieldTypeString),
		VerificationNumber: UpdateEditableField("", nil, cxf.FieldTypeConcealedString),
		PIN:                UpdateEditableField("", nil, cxf.FieldTypeConcealedString),
		ExpiryDate:         UpdateEditableField("", nil, cxf.FieldTypeString),
		ValidFrom:          UpdateEditableField("", nil, cxf.FieldTypeString),
	}
	item, err := NewCreditCard("", card)
	require.NoError(t, err)
	got, index, err := item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, card, got)
	got.FullName = UpdateEditableField("changed", got.FullName, cxf.FieldTypeString)
	require.NoError(t, item.SetCreditCard(index, got))
	got, _, err = item.CreditCard()
	require.NoError(t, err)
	card.FullName = UpdateEditableField("changed", card.FullName, cxf.FieldTypeString)
	require.Equal(t, card, got)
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
