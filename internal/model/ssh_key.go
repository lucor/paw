// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"time"

	"go.lucor.dev/cxf"
	"golang.org/x/crypto/ssh"
)

// NewSSHKey creates a Paw SSH-key item with a new ID and current dates.
func NewSSHKey(title string, key cxf.SSHKey, passphrase string, settings PasswordSettings) (*Item, error) {
	if err := ValidateSSHKeyComment(key.KeyComment); err != nil {
		return nil, err
	}
	if err := key.Validate(); err != nil {
		return nil, fmt.Errorf("cannot create SSH key: invalid CXF credential")
	}
	passphraseField, err := newPasswordField(passphrase, settings)
	if err != nil {
		return nil, fmt.Errorf("cannot create SSH key passphrase: %w", err)
	}
	id, err := newID()
	if err != nil {
		return nil, fmt.Errorf("cannot generate SSH key ID: %w", err)
	}
	keyCredential, err := json.Marshal(key, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("cannot encode SSH key credential")
	}
	passphraseCredential, err := json.Marshal(cxf.BasicAuth{
		Type:     cxf.CredentialTypeBasicAuth,
		Password: passphraseField,
	}, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("cannot encode SSH key passphrase")
	}
	created := uint64(time.Now().Unix())
	modified := created
	metadata := ItemMetadata{Type: SSHKeyItemType}
	extension, err := encodeItemExtension(nil, metadata)
	if err != nil {
		return nil, fmt.Errorf("cannot encode SSH key metadata: %w", err)
	}
	item := &Item{
		Item: cxf.Item{
			ID:          id,
			Title:       title,
			CreationAt:  &created,
			ModifiedAt:  &modified,
			Credentials: []jsontext.Value{keyCredential, passphraseCredential},
			Extensions:  []jsontext.Value{extension},
		},
		Metadata: metadata,
	}
	if err := item.Validate(); err != nil {
		return nil, fmt.Errorf("cannot create SSH key: %w", err)
	}
	return item, nil
}

// SSHKeyCommentChanged returns the updated comment and public key when enabled items have the same public identity and different comments.
// Other item properties may differ without affecting this decision.
func SSHKeyCommentChanged(previous, updated *Item) (ssh.PublicKey, string, error) {
	if previous == nil || updated == nil || previous.Metadata.Type != SSHKeyItemType || updated.Metadata.Type != SSHKeyItemType || !previous.Metadata.AddToAgent || !updated.Metadata.AddToAgent {
		return nil, "", nil
	}
	previousCredential, err := previous.SSHKey()
	if err != nil {
		return nil, "", err
	}
	updatedCredential, err := updated.SSHKey()
	if err != nil {
		return nil, "", err
	}
	if previousCredential.KeyComment == updatedCredential.KeyComment {
		return nil, "", nil
	}
	_, previousKey, err := ParseSSHKey(previousCredential)
	if err != nil {
		return nil, "", err
	}
	_, updatedKey, err := ParseSSHKey(updatedCredential)
	if err != nil {
		return nil, "", err
	}
	if !bytes.Equal(previousKey.Marshal(), updatedKey.Marshal()) {
		return nil, "", nil
	}
	return updatedKey, updatedCredential.KeyComment, nil
}
