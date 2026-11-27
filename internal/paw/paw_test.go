// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package paw

import (
	json "encoding/json/v2"
	"io"
	"testing"

	"filippo.io/age"
	"github.com/stretchr/testify/require"
)

// TestKeyUnmarshalJSONRejectsX25519Identity ensures keys accept only hybrid identities.
func TestKeyUnmarshalJSONRejectsX25519Identity(t *testing.T) {
	hybrid, err := age.GenerateHybridIdentity()
	require.NoError(t, err)
	hybridJSON, err := json.Marshal(hybrid.String(), json.Deterministic(true))
	require.NoError(t, err)
	var key Key
	require.NoError(t, key.UnmarshalJSON(hybridJSON))
	require.Equal(t, hybrid.String(), key.String())

	identity, err := age.GenerateX25519Identity()
	require.NoError(t, err)
	data, err := json.Marshal(identity.String(), json.Deterministic(true))
	require.NoError(t, err)

	key = Key{}
	require.ErrorContains(t, key.UnmarshalJSON(data), "invalid hybrid age identity")
	require.Equal(t, "unsupported age identity", key.String())

	legacyKey := Key{ageIdentity: identity}
	require.Equal(t, "unsupported age identity", legacyKey.String())
	_, err = legacyKey.Encrypt(io.Discard)
	require.ErrorContains(t, err, "unsupported age identity type")
}
