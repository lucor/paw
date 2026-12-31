// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"fmt"

	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
)

// editWiFiFlags applies explicitly supplied Wi-Fi fields.
func (cmd *EditCmd) editWiFiFlags(item *model.Item) error {
	credential, index, err := item.WiFi()
	if err != nil {
		return err
	}
	if cmd.wifi.passphraseStdin {
		value, err := readSecretLine(cmd.input, true)
		if err != nil {
			return fmt.Errorf("read Wi-Fi passphrase from stdin: %w", err)
		}
		credential.Passphrase = updateOptionalField(value, credential.Passphrase, cxf.FieldTypeConcealedString)
	}
	if cmd.wifi.ssid != nil {
		credential.SSID = updateOptionalField(*cmd.wifi.ssid, credential.SSID, cxf.FieldTypeString)
	}
	if cmd.wifi.networkSecurityType != nil {
		credential.NetworkSecurityType = updateOptionalField(*cmd.wifi.networkSecurityType, credential.NetworkSecurityType, cxf.FieldTypeWiFiNetworkSecurityType)
	}
	if cmd.wifi.hidden != nil {
		credential.Hidden = updateOptionalField(*cmd.wifi.hidden, credential.Hidden, cxf.FieldTypeBoolean)
	}
	return item.SetWiFi(index, credential)
}

// editWiFi prompts for changes to the four CXF Wi-Fi fields.
func (cmd *EditCmd) editWiFi(item *model.Item) error {
	credential, index, err := item.WiFi()
	if err != nil {
		return err
	}
	change, err := cmd.prompter.askYesNo("Change passphrase?", false)
	if err != nil {
		return err
	}
	if change {
		value, err := cmd.prompter.askPassword("New passphrase (empty clears it)")
		if err != nil {
			return err
		}
		credential.Passphrase = updateOptionalField(value, credential.Passphrase, cxf.FieldTypeConcealedString)
	}
	ssid, changed, err := cmd.editOptionalFieldValue("SSID", credential.SSID, nil)
	if err != nil {
		return err
	}
	if changed {
		credential.SSID = updateOptionalField(ssid, credential.SSID, cxf.FieldTypeString)
	}
	additional, err := cmd.prompter.askYesNo("Edit additional fields?", false)
	if err != nil || !additional {
		if err != nil {
			return err
		}
		return item.SetWiFi(index, credential)
	}
	securityType, changed, err := cmd.editOptionalFieldValue("Network security type", credential.NetworkSecurityType, nil, model.WiFiNetworkSecurityTypeSuggestions()...)
	if err != nil {
		return err
	}
	if changed {
		credential.NetworkSecurityType = updateOptionalField(securityType, credential.NetworkSecurityType, cxf.FieldTypeWiFiNetworkSecurityType)
	}
	hidden, changed, err := cmd.editOptionalFieldValue("Hidden network", credential.Hidden, validateWiFiHiddenValue, "true", "false")
	if err != nil {
		return err
	}
	if changed {
		credential.Hidden = updateOptionalField(hidden, credential.Hidden, cxf.FieldTypeBoolean)
	}
	return item.SetWiFi(index, credential)
}
