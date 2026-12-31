// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package paw_test

import (
	json "encoding/json/v2"
	"testing"

	"filippo.io/age"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/test"
)

// TestKeyUnmarshalJSONRejectsX25519Identity ensures keys accept only hybrid identities.
func TestKeyUnmarshalJSONRejectsX25519Identity(t *testing.T) {
	hybrid, err := age.GenerateHybridIdentity()
	require.NoError(t, err)
	hybridJSON, err := json.Marshal(hybrid.String(), json.Deterministic(true))
	require.NoError(t, err)
	var key paw.Key
	require.NoError(t, key.UnmarshalJSON(hybridJSON))
	require.Equal(t, hybrid.String(), key.String())

	data, err := json.Marshal(test.LegacyAgeIdentity, json.Deterministic(true))
	require.NoError(t, err)

	key = paw.Key{}
	require.ErrorContains(t, key.UnmarshalJSON(data), "invalid hybrid age identity")
	require.Equal(t, "unsupported age identity", key.String())
}
