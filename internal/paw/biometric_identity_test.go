// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package paw_test

import (
	"bytes"
	"encoding/pem"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/paw"
)

// TestBiometricIdentityPEM checks the wire format independently of the parser.
func TestBiometricIdentityPEM(t *testing.T) {
	for _, comment := range []string{"", "Local device: test"} {
		id := paw.BiometricIdentity{
			KeyID:      "test-key",
			Comment:    comment,
			Ciphertext: []byte{0, 255, 10, 0},
		}
		var buf bytes.Buffer
		require.NoError(t, id.WritePEM(&buf))
		block, rest := pem.Decode(buf.Bytes())
		require.NotNil(t, block)
		require.Empty(t, rest)
		require.Equal(t, "PAW BIOMETRIC IDENTITY", block.Type)
		headers := map[string]string{"Key-ID": id.KeyID}
		if comment != "" {
			headers["Comment"] = comment
		}
		require.Equal(t, headers, block.Headers)
		require.Equal(t, id.Ciphertext, block.Bytes)
		got, err := paw.LoadBiometricIdentity(strings.NewReader(" \n" + buf.String() + "\t "))
		require.NoError(t, err)
		require.Equal(t, id, got)
	}
}

// TestBiometricIdentityRejectsMalformedPEM covers ambiguous inputs accepted by pem.Decode.
func TestBiometricIdentityRejectsMalformedPEM(t *testing.T) {
	// valid exercises CRLF input with the key identifier before the comment.
	const valid = "-----BEGIN PAW BIOMETRIC IDENTITY-----\r\nKey-ID: test\r\nComment: local\r\n\r\nAQID\r\n-----END PAW BIOMETRIC IDENTITY-----"
	_, err := paw.LoadBiometricIdentity(strings.NewReader(valid))
	require.NoError(t, err)
	for _, data := range []string{
		"", "not PEM", valid + valid, valid + "\n" + valid, "junk\n" + valid, valid + "\njunk",
		strings.ReplaceAll(valid, "PAW BIOMETRIC IDENTITY", "OTHER"),
		strings.Replace(valid, "AQID", "", 1),
		strings.Replace(valid, "AQID", "!", 1),
		strings.Replace(valid, "AQID", "!", 1) + "\n" + valid,
		strings.Replace(valid, "Key-ID: test\r\n", "", 1),
		strings.Replace(valid, "test", "   ", 1),
		strings.Replace(valid, "test", "a\x00b", 1),
		strings.Replace(valid, "test", "\xff", 1),
		strings.Replace(valid, "test", "a\r\nKey-ID: b", 1),
		strings.Replace(valid, "Comment", "Algorithm", 1),
		strings.Replace(valid, "\r\n\r\n", "\r\n", 1),
	} {
		_, err := paw.LoadBiometricIdentity(strings.NewReader(data))
		require.Error(t, err, "%q", data)
	}
}

// TestBiometricIdentityRejectsInvalidWrites checks validation before any output.
func TestBiometricIdentityRejectsInvalidWrites(t *testing.T) {
	var buf bytes.Buffer
	record := paw.BiometricIdentity{
		KeyID:      "local",
		Ciphertext: []byte{1},
	}
	for _, key := range []string{"", " ", " padded", "x\r", "x\nComment: injected", "a\x00b"} {
		bad := record
		bad.KeyID = key
		require.Error(t, bad.WritePEM(&buf))
	}
	require.Error(t, paw.BiometricIdentity{KeyID: "local"}.WritePEM(&buf))
	bad := record
	bad.Comment = "x\nKey-ID: injected"
	require.Error(t, bad.WritePEM(&buf))
	require.Empty(t, buf.Bytes())
}
