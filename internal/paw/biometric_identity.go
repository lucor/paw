// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package paw

import (
	"bytes"
	"encoding/pem"
	"errors"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"
)

// biometricIdentityType identifies the single supported PEM block.
const biometricIdentityType = "PAW BIOMETRIC IDENTITY"

// BiometricIdentity holds opaque ciphertext and its local key identifier.
// Comment is optional display text and must never guide key selection.
type BiometricIdentity struct {
	KeyID      string
	Comment    string
	Ciphertext []byte
}

// validate rejects header injection and values that PEM would silently trim.
func (id BiometricIdentity) validate() error {
	if id.KeyID == "" || len(id.Ciphertext) == 0 {
		return errors.New("biometric identity requires a key ID and ciphertext")
	}
	for _, value := range []string{id.KeyID, id.Comment} {
		if !utf8.ValidString(value) || strings.TrimSpace(value) != value || strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return errors.New("invalid biometric identity header")
		}
	}
	return nil
}

// WritePEM validates the protected identity before writing a single PEM block.
func (id BiometricIdentity) WritePEM(w io.Writer) error {
	if err := id.validate(); err != nil {
		return err
	}
	headers := map[string]string{"Key-ID": id.KeyID}
	if id.Comment != "" {
		headers["Comment"] = id.Comment
	}
	return pem.Encode(w, &pem.Block{
		Type:    biometricIdentityType,
		Headers: headers,
		Bytes:   id.Ciphertext,
	})
}

// LoadBiometricIdentity reads exactly one protected identity, allowing outer whitespace.
func LoadBiometricIdentity(r io.Reader) (BiometricIdentity, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return BiometricIdentity{}, err
	}
	data = bytes.ReplaceAll(bytes.TrimSpace(data), []byte("\r\n"), []byte("\n"))
	// Decode skips leading junk, including malformed blocks before a valid one.
	if !bytes.HasPrefix(data, []byte("-----BEGIN "+biometricIdentityType+"-----\n")) ||
		bytes.Contains(data, []byte("\n-----BEGIN ")) {
		return BiometricIdentity{}, errors.New("expected a single biometric identity block")
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != biometricIdentityType || len(rest) != 0 {
		return BiometricIdentity{}, errors.New("invalid biometric identity PEM")
	}
	// Decode merges duplicate headers. Each header must occupy one line before the blank separator.
	headers, _, separated := bytes.Cut(data, []byte("\n\n"))
	if !separated || bytes.Count(headers, []byte("\n")) != len(block.Headers) {
		return BiometricIdentity{}, errors.New("invalid biometric identity headers")
	}
	for name := range block.Headers {
		if name != "Key-ID" && name != "Comment" {
			return BiometricIdentity{}, errors.New("unexpected biometric identity header")
		}
	}
	id := BiometricIdentity{
		KeyID:      block.Headers["Key-ID"],
		Comment:    block.Headers["Comment"],
		Ciphertext: block.Bytes,
	}
	if err := id.validate(); err != nil {
		return BiometricIdentity{}, err
	}
	return id, nil
}
