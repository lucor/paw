// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package model

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"go.lucor.dev/cxf"
)

// NewCreditCard creates a credit card item with a new ID and current dates.
func NewCreditCard(title string, credential cxf.CreditCard) (*Item, error) {
	if err := ValidateItemTitle(title); err != nil {
		return nil, fmt.Errorf("cannot create credit card: %w", err)
	}
	credential, err := prepareCreditCard(credential, cxf.CreditCard{})
	if err != nil {
		return nil, fmt.Errorf("cannot create credit card: %w", err)
	}
	id, err := newID()
	if err != nil {
		return nil, fmt.Errorf("cannot generate credit card ID: %w", err)
	}
	encoded, err := json.Marshal(credential, json.Deterministic(true))
	if err != nil {
		return nil, errors.New("cannot encode credit card credential")
	}
	created := uint64(time.Now().Unix())
	modified := created
	metadata := ItemMetadata{Type: CreditCardItemType}
	extension, err := encodeItemExtension(nil, metadata)
	if err != nil {
		return nil, fmt.Errorf("cannot encode credit card metadata: %w", err)
	}
	item := &Item{
		Item: cxf.Item{
			ID:          id,
			Title:       title,
			CreationAt:  &created,
			ModifiedAt:  &modified,
			Credentials: []jsontext.Value{encoded},
			Extensions:  []jsontext.Value{extension},
		},
		Metadata: metadata,
	}
	if err := item.Validate(); err != nil {
		return nil, fmt.Errorf("cannot create credit card: %w", err)
	}
	return item, nil
}

// CreditCard reads the first credit card credential and its position.
func (item *Item) CreditCard() (cxf.CreditCard, int, error) {
	decoded, err := DecodeCredentials(item.Credentials)
	if decoded.CreditCard == nil {
		return cxf.CreditCard{}, -1, err
	}
	return *decoded.CreditCard, decoded.CreditCardIndex, err
}

// SetCreditCard replaces or appends a credit card credential.
func (item *Item) SetCreditCard(index int, credential cxf.CreditCard) error {
	if index < -1 || index >= len(item.Credentials) {
		return errors.New("credential index out of range")
	}
	var previous cxf.CreditCard
	if index >= 0 {
		typeName, err := cxf.CredentialTypeOf(item.Credentials[index])
		if err != nil {
			return err
		}
		if typeName != cxf.CredentialTypeCreditCard {
			return errors.New("credential at index is not a credit card")
		}
		if err := json.Unmarshal(item.Credentials[index], &previous); err != nil {
			return err
		}
	}
	credential, err := prepareCreditCard(credential, previous)
	if err != nil {
		return fmt.Errorf("invalid credit card credential: %w", err)
	}
	encoded, err := json.Marshal(credential, json.Deterministic(true))
	if err != nil {
		return errors.New("cannot encode credit card credential")
	}
	if index < 0 {
		item.Credentials = append(item.Credentials, encoded)
		return nil
	}
	previousEncoded, err := json.Marshal(previous, json.Deterministic(true))
	if err != nil {
		return errors.New("cannot encode existing credit card credential")
	}
	if string(previousEncoded) == string(encoded) {
		return nil
	}
	encoded, err = preserveCredentialUnknown(item.Credentials[index], encoded, []string{
		"type", "number", "fullName", "cardType", "verificationNumber", "pin", "expiryDate", "validFrom",
	})
	if err != nil {
		return fmt.Errorf("cannot preserve credit card properties: %w", err)
	}
	item.Credentials[index] = encoded
	return nil
}

// prepareCreditCard validates changed values without modifying the caller's fields.
func prepareCreditCard(card, previous cxf.CreditCard) (cxf.CreditCard, error) {
	if card.Number != nil && (previous.Number == nil || card.Number.Value != previous.Number.Value) {
		number := *card.Number
		number.Value = strings.NewReplacer(" ", "", "-", "").Replace(number.Value)
		card.Number = &number
	}
	if card.ExpiryDate != nil && (previous.ExpiryDate == nil || card.ExpiryDate.Value != previous.ExpiryDate.Value) {
		if err := ValidateOptionalYearMonth(card.ExpiryDate.Value); err != nil {
			return card, err
		}
	}
	if card.ValidFrom != nil && (previous.ValidFrom == nil || card.ValidFrom.Value != previous.ValidFrom.Value) {
		if err := ValidateOptionalYearMonth(card.ValidFrom.Value); err != nil {
			return card, err
		}
	}
	card.Number = optionalEditableField(card.Number, previous.Number, cxf.FieldTypeConcealedString)
	card.FullName = optionalEditableField(card.FullName, previous.FullName, cxf.FieldTypeString)
	card.CardType = optionalEditableField(card.CardType, previous.CardType, cxf.FieldTypeString)
	card.VerificationNumber = optionalEditableField(card.VerificationNumber, previous.VerificationNumber, cxf.FieldTypeConcealedString)
	card.PIN = optionalEditableField(card.PIN, previous.PIN, cxf.FieldTypeConcealedString)
	card.ExpiryDate = optionalEditableField(card.ExpiryDate, previous.ExpiryDate, cxf.FieldTypeYearMonth)
	card.ValidFrom = optionalEditableField(card.ValidFrom, previous.ValidFrom, cxf.FieldTypeYearMonth)
	if err := card.Validate(); err != nil {
		return card, err
	}
	return card, nil
}
