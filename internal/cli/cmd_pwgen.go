// SPDX-FileCopyrightText: 2022-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"context"
	"fmt"

	urfave "github.com/urfave/cli/v3"

	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
)

// PwGenCmd implements the command that generates a password.
type PwGenCmd struct {
	*command
	clip bool
}

// newPwGenCommand constructs the password-generation command.
func newPwGenCommand(base *command) *urfave.Command {
	cmd := &PwGenCmd{command: base}
	c := &urfave.Command{
		Name:        "pwgen",
		Usage:       "Generate a password",
		Description: "Run without a subcommand for the interactive generator. Use --clip to copy the result instead of printing it.",
		ArgsUsage:   " ",
		Flags: []urfave.Flag{
			&urfave.BoolFlag{
				Name:    "clip",
				Aliases: []string{"c"},
				Usage:   "Copy the generated password to the clipboard",
			},
		},
		OnUsageError: onUsageError,
		Commands: []*urfave.Command{
			newPwGenRandomCommand(cmd),
			newPwGenPassphraseCommand(cmd),
			newPwGenPinCommand(cmd),
		},
	}
	c.Before = cmd.Validate
	c.Action = cmd.Run
	return c
}

// Validate checks that password generation has no positional arguments.
func (cmd *PwGenCmd) Validate(ctx context.Context, c *urfave.Command) (context.Context, error) {
	cmd.clip = c.Bool("clip")
	if c.Args().Present() {
		switch c.Args().First() {
		case "random", "passphrase", "pin":
			return ctx, nil
		}
	}
	if err := validateArgs(c, 0, 0); err != nil {
		return ctx, err
	}
	return ctx, nil
}

// Run generates a password and writes it to the command output.
func (cmd *PwGenCmd) Run(ctx context.Context, _ *urfave.Command) error {
	modes := []paw.PasswordMode{
		paw.RandomPassword,
		paw.PassphrasePassword,
		paw.PinPassword,
	}
	password, err := cmd.Pwgen(modes, paw.RandomPassword)
	if err != nil {
		return err
	}

	return cmd.writePassword(ctx, password.Value)
}

// writePassword sends a generated password to the clipboard or standard output.
func (cmd *PwGenCmd) writePassword(ctx context.Context, password string) error {
	if cmd.clip {
		if err := cmd.command.copyValue(ctx, password); err != nil {
			return err
		}
		return cmd.Infof("Password copied to clipboard\n")
	}
	return cmd.Printf("%s\n", password)
}

// Pwgen prompts for a password mode and generates a password using that mode.
func (cmd *PwGenCmd) Pwgen(modes []paw.PasswordMode, defaultMode paw.PasswordMode) (*paw.PasswordSpec, error) {
	settings, err := cmd.generatorSettings()
	if err != nil {
		return nil, err
	}
	choice, err := cmd.prompter.askPasswordMode("Password type", modes, defaultMode)
	if err != nil {
		return nil, err
	}

	switch choice {
	case paw.CustomPassword:
		return cmd.makeCustomPassword()
	case paw.RandomPassword:
		return cmd.makeRandomPassword(settings.Random)
	case paw.PassphrasePassword:
		return cmd.makePassphrasePassword(settings.Passphrase)
	case paw.PinPassword:
		return cmd.makePinPassword(settings.Pin)
	}
	return nil, fmt.Errorf("unsupported password type: %q", choice)
}

// makeRandomPassword prompts for the length and symbol options and generates a password.
func (cmd *PwGenCmd) makeRandomPassword(settings model.RandomPasswordSettings) (*paw.PasswordSpec, error) {
	defaultPassword := paw.NewRandomPassword()
	defaultPassword.Length = settings.DefaultLength
	defaultPassword.Format = settings.DefaultFormat
	length, err := cmd.prompter.askIntWithDefaultAndRange(
		"Password length",
		defaultPassword.Length,
		paw.RandomPasswordMinLength,
		paw.RandomPasswordMaxLength,
	)
	if err != nil {
		return nil, err
	}
	wantSymbols, err := cmd.prompter.askYesNo("Password should contains symbols?", defaultPassword.Format&paw.SymbolsFormat != 0)
	if err != nil {
		return nil, err
	}
	format := defaultPassword.Format
	if wantSymbols {
		format |= paw.SymbolsFormat
	} else {
		format &^= paw.SymbolsFormat
	}
	return generateRandomPassword(length, format)
}

// makeCustomPassword prompts for and confirms a custom password.
func (cmd *PwGenCmd) makeCustomPassword() (*paw.PasswordSpec, error) {
	p := paw.NewCustomPassword()
	v, err := cmd.prompter.askPasswordWithConfirm()
	if err != nil {
		return nil, err
	}
	p.Value = v
	return p, nil
}

// makePassphrasePassword prompts for the number of words and generates a passphrase.
func (cmd *PwGenCmd) makePassphrasePassword(settings model.PassphrasePasswordSettings) (*paw.PasswordSpec, error) {
	defaultPassword := paw.NewPassphrasePassword()
	defaultPassword.Length = settings.DefaultLength
	length, err := cmd.prompter.askIntWithDefaultAndRange(
		"Passphrase words",
		defaultPassword.Length,
		paw.PassphrasePasswordMinLength,
		paw.PassphrasePasswordMaxLength,
	)
	if err != nil {
		return nil, err
	}
	return generatePassphrasePassword(length)
}

// makePinPassword prompts for a PIN length and generates a numeric PIN.
func (cmd *PwGenCmd) makePinPassword(settings model.PinPasswordSettings) (*paw.PasswordSpec, error) {
	defaultPassword := paw.NewPinPassword()
	defaultPassword.Length = settings.DefaultLength
	length, err := cmd.prompter.askIntWithDefaultAndRange(
		"Pin length",
		defaultPassword.Length,
		paw.PinPasswordMinLength,
		paw.PinPasswordMaxLength,
	)
	if err != nil {
		return nil, err
	}
	return generatePinPassword(length)
}

// generateRandomPassword creates a random password with the selected options.
func generateRandomPassword(length int, format paw.Format) (*paw.PasswordSpec, error) {
	password := paw.NewRandomPassword()
	password.Length = length
	password.Format = format
	value, err := password.Pwgen()
	if err != nil {
		return nil, err
	}
	password.Value = value
	return password, nil
}

// generatePassphrasePassword creates a passphrase with the selected word count.
func generatePassphrasePassword(words int) (*paw.PasswordSpec, error) {
	password := paw.NewPassphrasePassword()
	password.Length = words
	value, err := password.Pwgen()
	if err != nil {
		return nil, err
	}
	password.Value = value
	return password, nil
}

// generatePinPassword creates a numeric password with the selected length.
func generatePinPassword(length int) (*paw.PasswordSpec, error) {
	password := paw.NewPinPassword()
	password.Length = length
	password.Format = paw.DigitsFormat
	value, err := password.Pwgen()
	if err != nil {
		return nil, err
	}
	password.Value = value
	return password, nil
}

type pwGenRandomCmd struct {
	*PwGenCmd
	length       int
	lengthSet    bool
	noSymbols    bool
	noSymbolsSet bool
}

type pwGenPassphraseCmd struct {
	*PwGenCmd
	words    int
	wordsSet bool
}

type pwGenPinCmd struct {
	*PwGenCmd
	length    int
	lengthSet bool
}

// newPwGenRandomCommand registers non-interactive random password generation.
func newPwGenRandomCommand(base *PwGenCmd) *urfave.Command {
	cmd := &pwGenRandomCmd{PwGenCmd: base}
	c := &urfave.Command{
		Name:      "random",
		Usage:     "Generate a random password",
		ArgsUsage: " ",
		Description: fmt.Sprintf(
			"Length must be between %d and %d.",
			paw.RandomPasswordMinLength,
			paw.RandomPasswordMaxLength,
		),
		Flags: []urfave.Flag{
			&urfave.IntFlag{
				Name:  "length",
				Value: paw.NewRandomPassword().Length,
				Usage: "Password length; omitted uses application preferences",
				Validator: func(length int) error {
					if length < paw.RandomPasswordMinLength || length > paw.RandomPasswordMaxLength {
						return fmt.Errorf(
							"--length must be between %d and %d",
							paw.RandomPasswordMinLength,
							paw.RandomPasswordMaxLength,
						)
					}
					return nil
				},
			},
			&urfave.BoolFlag{Name: "no-symbols", Usage: "Set whether symbols are excluded; omitted uses application preferences"},
		},
		OnUsageError: onUsageError,
	}
	c.Before = cmd.Validate
	c.Action = cmd.Run
	return c
}

// Validate checks the random password options.
func (cmd *pwGenRandomCmd) Validate(ctx context.Context, c *urfave.Command) (context.Context, error) {
	if err := validateArgs(c, 0, 0); err != nil {
		return ctx, err
	}
	cmd.length = c.Int("length")
	cmd.lengthSet = c.IsSet("length")
	cmd.noSymbols = c.Bool("no-symbols")
	cmd.noSymbolsSet = c.IsSet("no-symbols")
	return ctx, nil
}

// Run generates and writes a random password.
func (cmd *pwGenRandomCmd) Run(ctx context.Context, _ *urfave.Command) error {
	settings, err := cmd.generatorSettings()
	if err != nil {
		return err
	}
	length := settings.Random.DefaultLength
	if cmd.lengthSet {
		length = cmd.length
	}
	format := settings.Random.DefaultFormat
	if cmd.noSymbolsSet {
		if cmd.noSymbols {
			format &^= paw.SymbolsFormat
		} else {
			format |= paw.SymbolsFormat
		}
	}
	password, err := generateRandomPassword(length, format)
	if err != nil {
		return err
	}
	return cmd.writePassword(ctx, password.Value)
}

// newPwGenPassphraseCommand registers non-interactive passphrase generation.
func newPwGenPassphraseCommand(base *PwGenCmd) *urfave.Command {
	cmd := &pwGenPassphraseCmd{PwGenCmd: base}
	c := &urfave.Command{
		Name:      "passphrase",
		Usage:     "Generate a passphrase",
		ArgsUsage: " ",
		Description: fmt.Sprintf(
			"The word count must be between %d and %d.",
			paw.PassphrasePasswordMinLength,
			paw.PassphrasePasswordMaxLength,
		),
		Flags: []urfave.Flag{&urfave.IntFlag{
			Name:  "words",
			Value: paw.NewPassphrasePassword().Length,
			Usage: "Number of words; omitted uses application preferences",
			Validator: func(words int) error {
				if words < paw.PassphrasePasswordMinLength || words > paw.PassphrasePasswordMaxLength {
					return fmt.Errorf(
						"--words must be between %d and %d",
						paw.PassphrasePasswordMinLength,
						paw.PassphrasePasswordMaxLength,
					)
				}
				return nil
			},
		}},
		OnUsageError: onUsageError,
	}
	c.Before = cmd.Validate
	c.Action = cmd.Run
	return c
}

// Validate checks the passphrase word count.
func (cmd *pwGenPassphraseCmd) Validate(ctx context.Context, c *urfave.Command) (context.Context, error) {
	if err := validateArgs(c, 0, 0); err != nil {
		return ctx, err
	}
	cmd.words = c.Int("words")
	cmd.wordsSet = c.IsSet("words")
	return ctx, nil
}

// Run generates and writes a passphrase.
func (cmd *pwGenPassphraseCmd) Run(ctx context.Context, _ *urfave.Command) error {
	settings, err := cmd.generatorSettings()
	if err != nil {
		return err
	}
	words := settings.Passphrase.DefaultLength
	if cmd.wordsSet {
		words = cmd.words
	}
	password, err := generatePassphrasePassword(words)
	if err != nil {
		return err
	}
	return cmd.writePassword(ctx, password.Value)
}

// newPwGenPinCommand registers non-interactive PIN generation.
func newPwGenPinCommand(base *PwGenCmd) *urfave.Command {
	cmd := &pwGenPinCmd{PwGenCmd: base}
	c := &urfave.Command{
		Name:      "pin",
		Usage:     "Generate a numeric PIN",
		ArgsUsage: " ",
		Description: fmt.Sprintf(
			"Length must be between %d and %d.",
			paw.PinPasswordMinLength,
			paw.PinPasswordMaxLength,
		),
		Flags: []urfave.Flag{&urfave.IntFlag{
			Name:  "length",
			Value: paw.NewPinPassword().Length,
			Usage: "PIN length; omitted uses application preferences",
			Validator: func(length int) error {
				if length < paw.PinPasswordMinLength || length > paw.PinPasswordMaxLength {
					return fmt.Errorf(
						"--length must be between %d and %d",
						paw.PinPasswordMinLength,
						paw.PinPasswordMaxLength,
					)
				}
				return nil
			},
		}},
		OnUsageError: onUsageError,
	}
	c.Before = cmd.Validate
	c.Action = cmd.Run
	return c
}

// Validate checks the PIN length.
func (cmd *pwGenPinCmd) Validate(ctx context.Context, c *urfave.Command) (context.Context, error) {
	if err := validateArgs(c, 0, 0); err != nil {
		return ctx, err
	}
	cmd.length = c.Int("length")
	cmd.lengthSet = c.IsSet("length")
	return ctx, nil
}

// Run generates and writes a numeric PIN.
func (cmd *pwGenPinCmd) Run(ctx context.Context, _ *urfave.Command) error {
	settings, err := cmd.generatorSettings()
	if err != nil {
		return err
	}
	length := settings.Pin.DefaultLength
	if cmd.lengthSet {
		length = cmd.length
	}
	password, err := generatePinPassword(length)
	if err != nil {
		return err
	}
	return cmd.writePassword(ctx, password.Value)
}
