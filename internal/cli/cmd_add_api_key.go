// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"context"
	"fmt"

	urfave "github.com/urfave/cli/v3"
	"go.lucor.dev/cxf"

	"go.lucor.dev/paw/internal/model"
)

// apiKeyOptions stores API key flags shared by add and edit.
type apiKeyOptions struct {
	stdin      bool
	keyType    *string
	url        *string
	validFrom  *string
	expiryDate *string
}

// parseAPIKeyOptions reads API key flags shared by add and edit.
func parseAPIKeyOptions(command *urfave.Command) apiKeyOptions {
	return apiKeyOptions{
		stdin:      command.Bool("key-stdin"),
		keyType:    optionalStringFlag(command, "key-type"),
		validFrom:  optionalStringFlag(command, "valid-from"),
		expiryDate: optionalStringFlag(command, "expiry-date"),
	}
}

// optionalURLFlag preserves the API key endpoint's last-value-wins behavior.
func optionalURLFlag(command *urfave.Command) *string {
	if !command.IsSet("url") {
		return nil
	}
	values := command.StringSlice("url")
	value := values[len(values)-1]
	return &value
}

// isZero reports whether no API key specific flags were supplied.
func (options apiKeyOptions) isZero() bool {
	return options == (apiKeyOptions{})
}

// newAddAPIKeyCommand registers add api-key.
func newAddAPIKeyCommand(base *command) *urfave.Command {
	cmd := &AddCmd{command: base, itemPath: itemPath{itemType: model.APIKeyItemType}}
	return &urfave.Command{
		Name:        "api-key",
		Usage:       "Add a " + model.APIKeyItemType.Label() + " item",
		ArgsUsage:   "VAULT NAME",
		Description: vaultReferenceHelp + " Use --key-stdin to read the API key without exposing it in command arguments.",
		Action:      cmd.Run,
		Flags: []urfave.Flag{
			&urfave.BoolFlag{Name: "key-stdin", Usage: "Read the API key from stdin"},
			&urfave.StringFlag{Name: "username", Usage: "API key username"},
			&urfave.StringFlag{Name: "key-type", Usage: "API key type"},
			&urfave.StringFlag{Name: "url", Usage: "API endpoint URL"},
			&urfave.StringFlag{Name: "valid-from", Usage: "API key valid-from date"},
			&urfave.StringFlag{Name: "expiry-date", Usage: "API key expiry date"},
		},
		OnUsageError:  onUsageError,
		ArgValidator:  completionArgValidator(cmd.validateAPIKey),
		ShellComplete: base.completeVaults(false),
	}
}

// validateAPIKey checks API key fields and reserves stdin for its secret.
func (cmd *AddCmd) validateAPIKey(ctx context.Context, c *urfave.Command) (context.Context, error) {
	if err := cmd.validateItem(c); err != nil {
		return ctx, err
	}
	cmd.apiKey = parseAPIKeyOptions(c)
	cmd.apiKey.url = optionalStringFlag(c, "url")
	cmd.username = optionalStringFlag(c, "username")
	if cmd.apiKey.stdin {
		cmd.input = c.Reader
	}
	return ctx, nil
}

// newAPIKey prompts for or reads optional credential fields and builds an API key item.
func (cmd *AddCmd) newAPIKey() (*model.Item, error) {
	key := ""
	if cmd.apiKey.stdin {
		var err error
		key, err = readAddSecret(cmd.input)
		if err != nil {
			return nil, fmt.Errorf("read API key from stdin: %w", err)
		}
	} else if cmd.prompter.interactive {
		var err error
		key, err = cmd.prompter.askPassword("API key (optional)")
		if err != nil {
			return nil, err
		}
	}

	editAdditional := false
	var err error
	if cmd.prompter.interactive && !cmd.apiKey.stdin && hasUnspecifiedAPIKeyFields(cmd.username, cmd.apiKey) {
		editAdditional, err = cmd.prompter.askYesNo("Add additional fields?", false)
		if err != nil {
			return nil, err
		}
	}
	username, err := cmd.apiKeyValue("Username", cmd.username, editAdditional, nil)
	if err != nil {
		return nil, err
	}
	keyType, err := cmd.apiKeyValue("Key type (e.g. Bearer, JWT)", cmd.apiKey.keyType, editAdditional, nil)
	if err != nil {
		return nil, err
	}
	url, err := cmd.apiKeyValue("URL", cmd.apiKey.url, editAdditional, nil)
	if err != nil {
		return nil, err
	}
	validFrom, err := cmd.apiKeyValue("Valid from (YYYY-MM-DD)", cmd.apiKey.validFrom, editAdditional, model.ValidateOptionalDate)
	if err != nil {
		return nil, err
	}
	expiryDate, err := cmd.apiKeyValue("Expiry date (YYYY-MM-DD)", cmd.apiKey.expiryDate, editAdditional, model.ValidateOptionalDate)
	if err != nil {
		return nil, err
	}

	credential := cxf.APIKey{
		Type:       cxf.CredentialTypeAPIKey,
		Key:        model.UpdateOptionalEditableField(key, nil, cxf.FieldTypeConcealedString),
		Username:   model.UpdateOptionalEditableField(username, nil, cxf.FieldTypeString),
		KeyType:    model.UpdateOptionalEditableField(keyType, nil, cxf.FieldTypeString),
		URL:        model.UpdateOptionalEditableField(url, nil, cxf.FieldTypeString),
		ValidFrom:  model.UpdateOptionalEditableField(validFrom, nil, cxf.FieldTypeDate),
		ExpiryDate: model.UpdateOptionalEditableField(expiryDate, nil, cxf.FieldTypeDate),
	}
	return model.NewAPIKey(cmd.itemName, credential)
}

func hasUnspecifiedAPIKeyFields(username *string, options apiKeyOptions) bool {
	return username == nil || options.keyType == nil || options.url == nil || options.validFrom == nil || options.expiryDate == nil
}

// apiKeyValue prompts for an optional non-secret field when no flag supplied it.
func (cmd *AddCmd) apiKeyValue(label string, value *string, editAdditional bool, validator func(string) error) (string, error) {
	if value != nil {
		return *value, nil
	}
	if cmd.apiKey.stdin || !cmd.prompter.interactive || !editAdditional {
		return "", nil
	}
	return cmd.prompter.askInput(label+" (optional)", "", validator)
}
