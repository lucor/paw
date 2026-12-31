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

// wifiOptions stores Wi-Fi flags shared by add and edit.
type wifiOptions struct {
	passphraseStdin     bool
	ssid                *string
	networkSecurityType *string
	hidden              *string
}

// isZero reports whether no Wi-Fi-specific flags were supplied.
func (options wifiOptions) isZero() bool {
	return options == (wifiOptions{})
}

// parseWiFiOptions reads Wi-Fi flags shared by add and edit.
func parseWiFiOptions(command *urfave.Command) wifiOptions {
	return wifiOptions{
		passphraseStdin:     command.Bool("passphrase-stdin"),
		ssid:                optionalStringFlag(command, "ssid"),
		networkSecurityType: optionalStringFlag(command, "network-security-type"),
		hidden:              optionalStringFlag(command, "hidden"),
	}
}

// wifiFlags returns Wi-Fi flags shared by add and edit.
func wifiFlags() []urfave.Flag {
	return []urfave.Flag{
		&urfave.StringFlag{Name: "ssid", Usage: "Set the network SSID"},
		&urfave.BoolFlag{Name: "passphrase-stdin", Usage: "Read the network passphrase from stdin"},
		&urfave.StringFlag{Name: "network-security-type", Usage: "Set the network security type"},
		&urfave.StringFlag{Name: "hidden", Usage: "Set whether the network is hidden (true or false)"},
	}
}

func validateWiFiHiddenValue(value string) error {
	if value == "" {
		return nil
	}
	return (&cxf.EditableField{FieldType: cxf.FieldTypeBoolean, Value: value}).Validate()
}

// newAddWiFiCommand registers add wifi.
func newAddWiFiCommand(base *command) *urfave.Command {
	cmd := &AddCmd{command: base, itemPath: itemPath{itemType: model.WiFiItemType}}
	return &urfave.Command{
		Name:          "wifi",
		Usage:         "Add a Wi-Fi item",
		ArgsUsage:     "VAULT NAME",
		Description:   vaultReferenceHelp + " Use --passphrase-stdin to read the network passphrase without exposing it in command arguments.",
		Action:        cmd.Run,
		Flags:         wifiFlags(),
		OnUsageError:  onUsageError,
		ArgValidator:  completionArgValidator(cmd.validateWiFi),
		ShellComplete: base.completeVaults(false),
	}
}

// validateWiFi reads Wi-Fi fields and reserves stdin for its passphrase.
func (cmd *AddCmd) validateWiFi(ctx context.Context, c *urfave.Command) (context.Context, error) {
	if err := cmd.validateItem(c); err != nil {
		return ctx, err
	}
	cmd.wifi = parseWiFiOptions(c)
	if cmd.wifi.hidden != nil {
		if err := validateWiFiHiddenValue(*cmd.wifi.hidden); err != nil {
			return ctx, invalidArgumentsError("--hidden: %w", err)
		}
	}
	if cmd.wifi.passphraseStdin {
		cmd.input = c.Reader
	}
	return ctx, nil
}

// newWiFi creates an item from the supplied or interactively entered Wi-Fi fields.
func (cmd *AddCmd) newWiFi() (*model.Item, error) {
	var passphrase string
	if cmd.wifi.passphraseStdin {
		value, err := readSecretLine(cmd.input, true)
		if err != nil {
			return nil, fmt.Errorf("read Wi-Fi passphrase from stdin: %w", err)
		}
		passphrase = value
	} else if cmd.prompter.interactive {
		var err error
		passphrase, err = cmd.prompter.askPassword("Passphrase (optional)")
		if err != nil {
			return nil, err
		}
	}

	ssid := ""
	if cmd.wifi.ssid != nil {
		ssid = *cmd.wifi.ssid
	} else if cmd.prompter.interactive && !cmd.wifi.passphraseStdin {
		var err error
		ssid, err = cmd.prompter.askInput("SSID (optional)", "", nil)
		if err != nil {
			return nil, err
		}
	}

	securityType := valueOrEmpty(cmd.wifi.networkSecurityType)
	hidden := valueOrEmpty(cmd.wifi.hidden)
	if cmd.prompter.interactive && !cmd.wifi.passphraseStdin && (cmd.wifi.networkSecurityType == nil || cmd.wifi.hidden == nil) {
		addAdditional, err := cmd.prompter.askYesNo("Add additional fields?", false)
		if err != nil {
			return nil, err
		}
		if addAdditional {
			if cmd.wifi.networkSecurityType == nil {
				securityType, err = cmd.prompter.askInput("Network security type (optional)", "", nil, model.WiFiNetworkSecurityTypeSuggestions()...)
				if err != nil {
					return nil, err
				}
			}
			if cmd.wifi.hidden == nil {
				hidden, err = cmd.prompter.askInput("Hidden network (optional)", "", validateWiFiHiddenValue, "true", "false")
				if err != nil {
					return nil, err
				}
			}
		}
	}
	credential := cxf.WiFi{
		Type:                cxf.CredentialTypeWiFi,
		SSID:                model.UpdateOptionalEditableField(ssid, nil, cxf.FieldTypeString),
		Passphrase:          model.UpdateOptionalEditableField(passphrase, nil, cxf.FieldTypeConcealedString),
		NetworkSecurityType: model.UpdateOptionalEditableField(securityType, nil, cxf.FieldTypeWiFiNetworkSecurityType),
		Hidden:              model.UpdateOptionalEditableField(hidden, nil, cxf.FieldTypeBoolean),
	}
	return model.NewWiFi(cmd.itemName, credential)
}
