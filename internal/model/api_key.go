// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package model

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"time"
	"unicode/utf8"

	"go.lucor.dev/cxf"
)

// NewAPIKey creates a Paw API key item with a new ID and current dates.
func NewAPIKey(title string, credential cxf.APIKey) (*Item, error) {
	if !utf8.ValidString(title) {
		return nil, fmt.Errorf("cannot create API key: invalid UTF-8")
	}
	if err := credential.Validate(); err != nil {
		return nil, fmt.Errorf("cannot create API key: invalid credential: %w", err)
	}
	id, err := newID()
	if err != nil {
		return nil, fmt.Errorf("cannot generate API key ID: %w", err)
	}
	encoded, err := json.Marshal(credential, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("cannot encode API key credential")
	}
	created := uint64(time.Now().Unix())
	modified := created
	metadata := ItemMetadata{Type: APIKeyItemType}
	extension, err := encodeItemExtension(nil, metadata)
	if err != nil {
		return nil, fmt.Errorf("cannot encode API key metadata: %w", err)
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
		return nil, fmt.Errorf("cannot create API key: %w", err)
	}
	return item, nil
}
