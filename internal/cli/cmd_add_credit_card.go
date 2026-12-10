// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package cli

import (
	"context"
	"fmt"

	urfave "github.com/urfave/cli/v3"
	"go.lucor.dev/cxf"

	"go.lucor.dev/paw/internal/model"
)

// creditCardOptions stores Credit Card flags shared by add and edit.
type creditCardOptions struct {
	numberStdin             bool
	verificationNumberStdin bool
	pinStdin                bool
	fullName                *string
	cardType                *string
	expiryDate              *string
	validFrom               *string
}

// isZero reports whether no Credit Card flags were supplied.
func (options creditCardOptions) isZero() bool { return options == (creditCardOptions{}) }

// parseCreditCardOptions reads shared Credit Card flags.
func parseCreditCardOptions(command *urfave.Command) creditCardOptions {
	return creditCardOptions{
		numberStdin:             command.Bool("number-stdin"),
		verificationNumberStdin: command.Bool("verification-number-stdin"),
		pinStdin:                command.Bool("pin-stdin"),
		fullName:                optionalStringFlag(command, "full-name"),
		cardType:                optionalStringFlag(command, "card-type"),
		expiryDate:              optionalStringFlag(command, "expiry-date"),
		validFrom:               optionalStringFlag(command, "valid-from"),
	}
}

// hasStdin reports whether a sensitive Credit Card field uses stdin.
func (options creditCardOptions) hasStdin() bool {
	return options.numberStdin || options.verificationNumberStdin || options.pinStdin
}

// stdinFlag returns the supplied sensitive-input flag name.
func (options creditCardOptions) stdinFlag() string {
	switch {
	case options.numberStdin:
		return "--number-stdin"
	case options.verificationNumberStdin:
		return "--verification-number-stdin"
	case options.pinStdin:
		return "--pin-stdin"
	default:
		return "Credit Card stdin flags"
	}
}

// creditCardSpecificFlags returns fresh flags shared by Credit Card commands.
func creditCardSpecificFlags() []urfave.Flag {
	return []urfave.Flag{
		&urfave.BoolFlag{
			Name:  "number-stdin",
			Usage: "Read the card number from stdin",
		},
		&urfave.StringFlag{
			Name:  "full-name",
			Usage: "Set the cardholder name",
		},
		&urfave.StringFlag{
			Name:  "card-type",
			Usage: "Set the card type",
		},
		&urfave.BoolFlag{
			Name:  "verification-number-stdin",
			Usage: "Read the verification number from stdin",
		},
		&urfave.BoolFlag{
			Name:  "pin-stdin",
			Usage: "Read the PIN from stdin",
		},
	}
}

// newAddCreditCardCommand registers add credit-card.
func newAddCreditCardCommand(base *command) *urfave.Command {
	cmd := &AddCmd{
		command:  base,
		itemPath: itemPath{itemType: model.CreditCardItemType},
	}
	flags := creditCardSpecificFlags()
	flags = append(flags,
		&urfave.StringFlag{
			Name:  "expiry-date",
			Usage: "Set the expiry date (YYYY-MM)",
		},
		&urfave.StringFlag{
			Name:  "valid-from",
			Usage: "Set the valid-from date (YYYY-MM)",
		},
	)
	return &urfave.Command{
		Name: "credit-card", Usage: "Add a credit card item", ArgsUsage: "VAULT NAME",
		Description:   vaultReferenceHelp + " Sensitive card values are read from stdin.",
		Action:        cmd.Run,
		Flags:         flags,
		OnUsageError:  onUsageError,
		ArgValidator:  completionArgValidator(cmd.validateCreditCard),
		ShellComplete: base.completeVaults(false),
	}
}

// validateCreditCard checks Credit Card flags and reserves stdin for its secret.
func (cmd *AddCmd) validateCreditCard(ctx context.Context, c *urfave.Command) (context.Context, error) {
	if err := cmd.validateItem(c); err != nil {
		return ctx, err
	}
	cmd.creditCard = parseCreditCardOptions(c)
	if stdinSecretCount(cmd.creditCard) > 1 {
		return ctx, invalidArgumentsError("Credit Card stdin flags are mutually exclusive")
	}
	if cmd.creditCard.hasStdin() {
		cmd.input = c.Reader
	}
	return ctx, nil
}

// stdinSecretCount reports how many Credit Card sensitive-input flags were supplied.
func stdinSecretCount(options creditCardOptions) int {
	n := 0
	if options.numberStdin {
		n++
	}
	if options.verificationNumberStdin {
		n++
	}
	if options.pinStdin {
		n++
	}
	return n
}

// newCreditCard prompts for or reads optional fields and builds a Credit Card item.
func (cmd *AddCmd) newCreditCard() (*model.Item, error) {
	var number, verification, pin string
	if cmd.creditCard.hasStdin() {
		value, err := readSecretLine(cmd.input, true)
		if err != nil {
			return nil, fmt.Errorf("read Credit Card value from stdin: %w", err)
		}
		switch {
		case cmd.creditCard.numberStdin:
			number = value
		case cmd.creditCard.verificationNumberStdin:
			verification = value
		case cmd.creditCard.pinStdin:
			pin = value
		}
	} else if cmd.prompter.interactive {
		var err error
		number, err = cmd.prompter.askPassword("Card number (optional)")
		if err != nil {
			return nil, err
		}
	}
	var err error
	fullName, err := cmd.creditCardValue("Full name", cmd.creditCard.fullName, nil)
	if err != nil {
		return nil, err
	}
	cardType, err := cmd.creditCardValue("Card type", cmd.creditCard.cardType, nil, model.CreditCardTypeSuggestions()...)
	if err != nil {
		return nil, err
	}
	expiry, err := cmd.creditCardValue("Expiry date (YYYY-MM)", cmd.creditCard.expiryDate, model.ValidateOptionalYearMonth)
	if err != nil {
		return nil, err
	}
	if !cmd.creditCard.hasStdin() && cmd.prompter.interactive {
		verification, err = cmd.prompter.askPassword("Verification number (optional)")
		if err != nil {
			return nil, err
		}
	}
	addAdditional := false
	if cmd.prompter.interactive && !cmd.creditCard.hasStdin() {
		addAdditional, err = cmd.prompter.askYesNo("Add additional fields?", false)
		if err != nil {
			return nil, err
		}
	}
	validFrom := valueOrEmpty(cmd.creditCard.validFrom)
	if addAdditional {
		pin, err = cmd.prompter.askPassword("PIN (optional)")
		if err != nil {
			return nil, err
		}
		if cmd.creditCard.validFrom == nil {
			validFrom, err = cmd.prompter.askInput("Valid from (YYYY-MM, optional)", "", model.ValidateOptionalYearMonth)
			if err != nil {
				return nil, err
			}
		}
	}
	credential := cxf.CreditCard{
		Type:               cxf.CredentialTypeCreditCard,
		Number:             model.UpdateOptionalEditableField(number, nil, cxf.FieldTypeConcealedString),
		FullName:           model.UpdateOptionalEditableField(fullName, nil, cxf.FieldTypeString),
		CardType:           model.UpdateOptionalEditableField(cardType, nil, cxf.FieldTypeString),
		VerificationNumber: model.UpdateOptionalEditableField(verification, nil, cxf.FieldTypeConcealedString),
		PIN:                model.UpdateOptionalEditableField(pin, nil, cxf.FieldTypeConcealedString),
		ExpiryDate:         model.UpdateOptionalEditableField(expiry, nil, cxf.FieldTypeYearMonth),
		ValidFrom:          model.UpdateOptionalEditableField(validFrom, nil, cxf.FieldTypeYearMonth),
	}
	return model.NewCreditCard(cmd.itemName, credential)
}

// valueOrEmpty returns the string value or an empty string when it is absent.
func valueOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// creditCardValue prompts for an optional non-secret field when no flag supplied it.
func (cmd *AddCmd) creditCardValue(label string, value *string, validator func(string) error, suggestions ...string) (string, error) {
	if value != nil {
		return *value, nil
	}
	if !cmd.prompter.interactive || cmd.creditCard.hasStdin() {
		return "", nil
	}
	return cmd.prompter.askInput(label+" (optional)", "", validator, suggestions...)
}
