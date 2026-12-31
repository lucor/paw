// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package test

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
)

// WriteUnindexedLogins recreates a vault saved before TOTP periods were indexed.
func WriteUnindexedLogins(t testing.TB, path string, vault *model.Vault, ids ...string) {
	t.Helper()
	for index := range vault.Accounts[0].Items {
		summary := &vault.Accounts[0].Items[index]
		if !slices.Contains(ids, summary.ID) {
			continue
		}
		var metadata map[string]jsontext.Value
		require.NoError(t, json.Unmarshal(summary.Extensions[0], &metadata))
		delete(metadata, "totpPeriod")
		raw, err := json.Marshal(metadata, json.Deterministic(true))
		require.NoError(t, err)
		summary.Extensions[0] = raw
	}
	var encrypted bytes.Buffer
	writer, err := vault.Key().Encrypt(&encrypted)
	require.NoError(t, err)
	require.NoError(t, json.MarshalWrite(writer, vault, json.Deterministic(true)))
	require.NoError(t, writer.Close())
	require.NoError(t, os.WriteFile(path, encrypted.Bytes(), 0o600))
}
