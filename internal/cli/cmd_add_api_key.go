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

// newAddAPIKeyCommand registers add api_key.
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
	cmd.apiKeyStdin = c.Bool("key-stdin")
	if cmd.apiKeyStdin {
		cmd.input = c.Reader
	}
	cmd.apiUsername = c.String("username")
	cmd.apiUsernameSet = c.IsSet("username")
	cmd.apiKeyType = c.String("key-type")
	cmd.apiKeyTypeSet = c.IsSet("key-type")
	cmd.apiURL = c.String("url")
	cmd.apiURLSet = c.IsSet("url")
	cmd.validFrom = c.String("valid-from")
	cmd.validFromSet = c.IsSet("valid-from")
	cmd.expiryDate = c.String("expiry-date")
	cmd.expiryDateSet = c.IsSet("expiry-date")
	return ctx, nil
}

// newAPIKey prompts for or reads optional credential fields and builds an API key item.
func (cmd *AddCmd) newAPIKey() (*model.Item, error) {
	key := ""
	if cmd.apiKeyStdin {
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

	username, err := cmd.apiKeyValue("Username", cmd.apiUsername, cmd.apiUsernameSet)
	if err != nil {
		return nil, err
	}
	keyType, err := cmd.apiKeyValue("Key type", cmd.apiKeyType, cmd.apiKeyTypeSet)
	if err != nil {
		return nil, err
	}
	url, err := cmd.apiKeyValue("URL", cmd.apiURL, cmd.apiURLSet)
	if err != nil {
		return nil, err
	}
	validFrom, err := cmd.apiKeyValue("Valid from", cmd.validFrom, cmd.validFromSet)
	if err != nil {
		return nil, err
	}
	expiryDate, err := cmd.apiKeyValue("Expiry date", cmd.expiryDate, cmd.expiryDateSet)
	if err != nil {
		return nil, err
	}

	credential := cxf.APIKey{Type: cxf.CredentialTypeAPIKey}
	if key != "" {
		credential.Key = &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: key}
	}
	if username != "" {
		credential.Username = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: username}
	}
	if keyType != "" {
		credential.KeyType = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: keyType}
	}
	if url != "" {
		credential.URL = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: url}
	}
	if validFrom != "" {
		credential.ValidFrom = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: validFrom}
	}
	if expiryDate != "" {
		credential.ExpiryDate = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: expiryDate}
	}
	return model.NewAPIKey(cmd.itemName, credential)
}

// apiKeyValue prompts for an optional non-secret field when no flag supplied it.
func (cmd *AddCmd) apiKeyValue(label, value string, set bool) (string, error) {
	if set || cmd.apiKeyStdin || !cmd.prompter.interactive {
		return value, nil
	}
	return cmd.prompter.ask(label + " (optional)")
}
