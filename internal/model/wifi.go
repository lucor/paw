// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"go.lucor.dev/cxf"
)

// WiFiNetworkSecurityTypeSuggestions returns the standard CXF Wi-Fi security types.
func WiFiNetworkSecurityTypeSuggestions() []string {
	return []string{
		cxf.WiFiNetworkSecurityTypeUnsecured,
		cxf.WiFiNetworkSecurityTypeWPAPersonal,
		cxf.WiFiNetworkSecurityTypeWPA2Personal,
		cxf.WiFiNetworkSecurityTypeWPA3Personal,
		cxf.WiFiNetworkSecurityTypeWEP,
	}
}

// NewWiFi creates a Paw Wi-Fi item with a new ID and current dates.
func NewWiFi(title string, credential cxf.WiFi) (*Item, error) {
	if err := credential.Validate(); err != nil {
		return nil, fmt.Errorf("cannot create Wi-Fi: invalid credential: %w", err)
	}
	id, err := newID()
	if err != nil {
		return nil, fmt.Errorf("cannot generate Wi-Fi ID: %w", err)
	}
	encoded, err := json.Marshal(credential, json.Deterministic(true))
	if err != nil {
		return nil, errors.New("cannot encode Wi-Fi credential")
	}
	created := uint64(time.Now().Unix())
	modified := created
	metadata := ItemMetadata{Type: WiFiItemType}
	extension, err := encodeItemExtension(nil, metadata)
	if err != nil {
		return nil, fmt.Errorf("cannot encode Wi-Fi metadata: %w", err)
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
		return nil, fmt.Errorf("cannot create Wi-Fi: %w", err)
	}
	return item, nil
}

// WiFi reads the first Wi-Fi credential and its position.
func (item *Item) WiFi() (cxf.WiFi, int, error) {
	decoded, err := DecodeCredentials(item.Credentials)
	if decoded.WiFi == nil {
		return cxf.WiFi{}, -1, err
	}
	return *decoded.WiFi, decoded.WiFiIndex, err
}

// SetWiFi replaces or appends a Wi-Fi credential.
func (item *Item) SetWiFi(index int, credential cxf.WiFi) error {
	if index < -1 || index >= len(item.Credentials) {
		return errors.New("credential index out of range")
	}
	if err := credential.Validate(); err != nil {
		return fmt.Errorf("invalid Wi-Fi credential: %w", err)
	}
	encoded, err := json.Marshal(credential, json.Deterministic(true))
	if err != nil {
		return errors.New("cannot encode Wi-Fi credential")
	}
	if index < 0 {
		item.Credentials = append(item.Credentials, encoded)
		return nil
	}
	typeName, err := cxf.CredentialTypeOf(item.Credentials[index])
	if err != nil {
		return err
	}
	if typeName != cxf.CredentialTypeWiFi {
		return errors.New("credential at index is not Wi-Fi")
	}
	var previous cxf.WiFi
	if err := json.Unmarshal(item.Credentials[index], &previous); err != nil {
		return err
	}
	previousEncoded, err := json.Marshal(previous, json.Deterministic(true))
	if err != nil {
		return errors.New("cannot encode existing Wi-Fi credential")
	}
	if string(previousEncoded) == string(encoded) {
		return nil
	}
	encoded, err = preserveCredentialUnknown(item.Credentials[index], encoded, []string{
		"type", "ssid", "passphrase", "networkSecurityType", "hidden",
	})
	if err != nil {
		return fmt.Errorf("cannot preserve Wi-Fi properties: %w", err)
	}
	item.Credentials[index] = encoded
	return nil
}
