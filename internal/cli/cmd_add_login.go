// SPDX-FileCopyrightText: 2022-2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package cli

import (
	"context"
	"fmt"
	"strings"

	urfave "github.com/urfave/cli/v3"
	"go.lucor.dev/cxf"

	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
)

// newAddLoginCommand registers add login.
func newAddLoginCommand(base *command) *urfave.Command {
	cmd := &AddCmd{command: base, itemPath: itemPath{itemType: model.LoginItemType}}
	return &urfave.Command{
		Name:        "login",
		Usage:       "Add a " + model.LoginItemType.Label() + " item",
		ArgsUsage:   "VAULT NAME",
		Description: vaultReferenceHelp + " --password-stdin and --totp-stdin cannot be combined. --totp-stdin requires --generate-password.",
		Action:      cmd.Run,
		Flags: append(addPasswordFlags(),
			&urfave.StringFlag{Name: "username", Usage: "Login username"},
			&repeatedStringFlag{
				Name:  "url",
				Usage: "`string` Login website; may be repeated",
			},
			&urfave.BoolFlag{Name: "totp-stdin", Usage: "Read a Base32 authenticator secret from stdin"},
		),
		OnUsageError:  onUsageError,
		ArgValidator:  completionArgValidator(cmd.validateLogin),
		ShellComplete: base.completeVaults(false),
	}
}

// validateLogin checks the website and the sources for the password and authenticator.
func (cmd *AddCmd) validateLogin(ctx context.Context, c *urfave.Command) (context.Context, error) {
	if err := cmd.validateItem(c); err != nil {
		return ctx, err
	}
	cmd.totpStdin = c.Bool("totp-stdin")
	if err := validateStdinConsumers(c.Bool("password-stdin"), cmd.totpStdin); err != nil {
		return ctx, err
	}
	if err := cmd.validatePasswordFlags(c); err != nil {
		return ctx, err
	}
	if cmd.totpStdin {
		if !cmd.password.random {
			return ctx, invalidArgumentsError("--totp-stdin requires --generate-password because stdin is reserved for the authenticator")
		}
		cmd.input = c.Reader
	}
	cmd.username = optionalStringFlag(c, "username")
	cmd.loginURLs = nil
	cmd.loginURLsSet = c.IsSet("url")
	if cmd.loginURLsSet {
		cmd.loginURLs = c.StringSlice("url")
	}
	for _, value := range cmd.loginURLs {
		if value == "" {
			continue
		}
		if _, err := model.ParseLoginWebsite(value); err != nil {
			return ctx, invalidArgumentsError("%w", err)
		}
	}
	return ctx, nil
}

// newLogin prompts for login fields and builds a CXF item.
func (cmd *AddCmd) newLogin() (*model.Item, error) {
	websites := append([]string(nil), cmd.loginURLs...)
	username := ""
	if cmd.username != nil {
		username = *cmd.username
	}
	var err error
	if cmd.input == nil && cmd.prompter.interactive {
		if !cmd.loginURLsSet {
			initial := strings.Join(websites, "\n")
			value, err := cmd.prompter.editMultiline("Website URLs", initial)
			if err != nil {
				return nil, err
			}
			websites = strings.Split(value, "\n")
		}
		if cmd.username == nil {
			username, err = cmd.prompter.ask("Username")
			if err != nil {
				return nil, err
			}
		}
	}
	password, err := cmd.generatePassword(paw.CustomPassword)
	if err != nil {
		return nil, err
	}
	item, err := model.NewLogin(cmd.itemName, username, password.Value, model.PasswordSettings{Mode: password.Mode, Length: password.Length, Format: password.Format})
	if err != nil {
		return nil, err
	}
	if err := item.SetLoginWebsites(websites); err != nil {
		return nil, err
	}
	if cmd.totpStdin {
		secret, err := readAddSecret(cmd.input)
		if err != nil {
			return nil, fmt.Errorf("read authenticator from stdin: %w", err)
		}
		credential, err := parseAddTOTP(secret)
		if err != nil {
			return nil, err
		}
		if err := item.SetTOTP(-1, credential); err != nil {
			return nil, err
		}
	}
	var note string
	if cmd.wizard {
		addNote, err := cmd.prompter.askYesNo("Add a note?", false)
		if err != nil {
			return nil, err
		}
		if addNote {
			note, err = cmd.editNote()
			if err != nil {
				return nil, err
			}
		}
	}
	if note != "" {
		credential := cxf.Note{Type: cxf.CredentialTypeNote, Content: cxf.EditableField{FieldType: cxf.FieldTypeString, Value: note}}
		if err := item.SetNote(-1, credential); err != nil {
			return nil, err
		}
	}
	return item, nil
}

// addTOTP prompts for and attaches an authenticator credential.
func (cmd *AddCmd) addTOTP(item *model.Item) error {
	credentials, err := model.DecodeCredentials(item.Credentials)
	if err != nil {
		return err
	}
	if credentials.TOTP != nil {
		return fmt.Errorf("item already has an authenticator")
	}
	secret, err := cmd.prompter.askPassword("Authenticator secret")
	if err != nil {
		return err
	}
	if secret == "" {
		return nil
	}
	credential := cxf.TOTP{
		Type:      cxf.CredentialTypeTOTP,
		Secret:    model.NormalizeTOTPSecret(secret),
		Algorithm: strings.ToLower(string(paw.TOTPHashDefault)),
		Period:    uint16(paw.TOTPIntervalDefault),
		Digits:    uint16(paw.TOTPDigitsDefault),
	}
	if err := configureTOTP(cmd.prompter, &credential); err != nil {
		return err
	}
	if err := credential.Validate(); err != nil {
		return fmt.Errorf("invalid authenticator secret: %w", err)
	}
	return item.SetTOTP(-1, credential)
}

// parseAddTOTP accepts a Base32 TOTP secret without echoing it in errors.
func parseAddTOTP(value string) (cxf.TOTP, error) {
	credential := cxf.TOTP{
		Type:      cxf.CredentialTypeTOTP,
		Algorithm: strings.ToLower(string(paw.TOTPHashDefault)),
		Digits:    paw.TOTPDigitsDefault,
		Period:    paw.TOTPIntervalDefault,
	}
	value = strings.TrimSpace(value)
	credential.Secret = model.NormalizeTOTPSecret(value)
	if credential.Secret == "" || credential.Validate() != nil {
		return credential, fmt.Errorf("invalid Base32 authenticator secret")
	}
	return credential, nil
}
