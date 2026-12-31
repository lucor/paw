// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package test

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"golang.org/x/crypto/ssh"
)

// NewCompositeSSHKey generates an ML-DSA-44/Ed25519 test key through the SSH package.
func NewCompositeSSHKey(t testing.TB) (*ssh.CompositePrivateKey, ssh.PublicKey) {
	t.Helper()
	private, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	require.NoError(t, err)
	public, err := ssh.NewPublicKey(private.Public())
	require.NoError(t, err)
	return private, public
}

// SSHKeyCredentialFixture returns a valid SSH credential with CXF metadata and unknown members.
func SSHKeyCredentialFixture(t testing.TB, credential cxf.SSHKey) jsontext.Value {
	t.Helper()
	encoded, err := json.Marshal(credential, json.Deterministic(true))
	require.NoError(t, err)
	return jsontext.Value(strings.TrimSuffix(string(encoded), "}") + `,"creationDate":{"fieldType":"date","value":"2020-01-01","extensions":[{"name":"example.test/date","data":{"keep":true,"nested":{"count":1}}}],"futureField":{"nested":{"keep":true}}},"expiryDate":{"fieldType":"date","value":"2030-01-01"},"keyGenerationSource":{"fieldType":"string","value":"original","extensions":[{"name":"example.test/source","data":{"keep":true}}]},"futureCredential":{"keep":true,"nested":{"count":1}}}`)
}
