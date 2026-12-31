// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"fmt"

	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
)

// editCreditCardFlags applies explicitly supplied Credit Card fields.
func (cmd *EditCmd) editCreditCardFlags(item *model.Item) error {
	card, index, err := item.CreditCard()
	if err != nil {
		return err
	}
	if cmd.creditCard.hasStdin() {
		value, err := readSecretLine(cmd.input, true)
		if err != nil {
			return fmt.Errorf("read Credit Card value from stdin: %w", err)
		}
		switch {
		case cmd.creditCard.numberStdin:
			card.Number = updateOptionalField(value, card.Number, cxf.FieldTypeConcealedString)
		case cmd.creditCard.verificationNumberStdin:
			card.VerificationNumber = updateOptionalField(value, card.VerificationNumber, cxf.FieldTypeConcealedString)
		case cmd.creditCard.pinStdin:
			card.PIN = updateOptionalField(value, card.PIN, cxf.FieldTypeConcealedString)
		}
	}
	if cmd.creditCard.fullName != nil {
		card.FullName = updateOptionalField(*cmd.creditCard.fullName, card.FullName, cxf.FieldTypeString)
	}
	if cmd.creditCard.cardType != nil {
		card.CardType = updateOptionalField(*cmd.creditCard.cardType, card.CardType, cxf.FieldTypeString)
	}
	if cmd.creditCard.expiryDate != nil {
		card.ExpiryDate = updateOptionalField(*cmd.creditCard.expiryDate, card.ExpiryDate, cxf.FieldTypeYearMonth)
	}
	if cmd.creditCard.validFrom != nil {
		card.ValidFrom = updateOptionalField(*cmd.creditCard.validFrom, card.ValidFrom, cxf.FieldTypeYearMonth)
	}
	return item.SetCreditCard(index, card)
}

// editCreditCard prompts for changes to the seven Credit Card fields.
func (cmd *EditCmd) editCreditCard(item *model.Item) error {
	card, index, err := item.CreditCard()
	if err != nil {
		return err
	}
	change, err := cmd.prompter.askYesNo("Change card number?", false)
	if err != nil {
		return err
	}
	if change {
		value, err := cmd.prompter.askPassword("New card number (empty clears it)")
		if err != nil {
			return err
		}
		card.Number = updateOptionalField(value, card.Number, cxf.FieldTypeConcealedString)
	}
	fullName, changed, err := cmd.editOptionalFieldValue("Full name", card.FullName, nil)
	if err != nil {
		return err
	}
	if changed {
		card.FullName = updateOptionalField(fullName, card.FullName, cxf.FieldTypeString)
	}
	cardType, changed, err := cmd.editOptionalFieldValue("Card type", card.CardType, nil, model.CreditCardTypeSuggestions()...)
	if err != nil {
		return err
	}
	if changed {
		card.CardType = updateOptionalField(cardType, card.CardType, cxf.FieldTypeString)
	}
	expiry, changed, err := cmd.editOptionalFieldValue("Expiry date (YYYY-MM)", card.ExpiryDate, model.ValidateOptionalYearMonth)
	if err != nil {
		return err
	}
	if changed {
		card.ExpiryDate = updateOptionalField(expiry, card.ExpiryDate, cxf.FieldTypeYearMonth)
	}
	change, err = cmd.prompter.askYesNo("Change verification number?", false)
	if err != nil {
		return err
	}
	if change {
		value, err := cmd.prompter.askPassword("New verification number (empty clears it)")
		if err != nil {
			return err
		}
		card.VerificationNumber = updateOptionalField(value, card.VerificationNumber, cxf.FieldTypeConcealedString)
	}
	additional, err := cmd.prompter.askYesNo("Edit additional fields?", false)
	if err != nil || !additional {
		if err != nil {
			return err
		}
		return item.SetCreditCard(index, card)
	}
	change, err = cmd.prompter.askYesNo("Change PIN?", false)
	if err != nil {
		return err
	}
	if change {
		value, err := cmd.prompter.askPassword("New PIN (empty clears it)")
		if err != nil {
			return err
		}
		card.PIN = updateOptionalField(value, card.PIN, cxf.FieldTypeConcealedString)
	}
	validFrom, changed, err := cmd.editOptionalFieldValue("Valid from (YYYY-MM)", card.ValidFrom, model.ValidateOptionalYearMonth)
	if err != nil {
		return err
	}
	if changed {
		card.ValidFrom = updateOptionalField(validFrom, card.ValidFrom, cxf.FieldTypeYearMonth)
	}
	return item.SetCreditCard(index, card)
}
