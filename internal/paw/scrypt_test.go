// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package paw_test

import (
	"bytes"
	"fmt"
	"testing"

	"filippo.io/age"
	"filippo.io/age/armor"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/paw"
)

func TestValidateScryptWorkFactor(t *testing.T) {
	for _, workFactor := range []int{paw.ScryptWorkFactorMin, paw.ScryptWorkFactorDefault, paw.ScryptWorkFactorMax} {
		require.NoError(t, paw.ValidateScryptWorkFactor(workFactor))
	}
	for _, workFactor := range []int{paw.ScryptWorkFactorMin - 1, paw.ScryptWorkFactorMax + 1} {
		require.Error(t, paw.ValidateScryptWorkFactor(workFactor))
	}
}

func TestNewScryptRecipient(t *testing.T) {
	recipient, err := paw.NewScryptRecipient("password", paw.ScryptWorkFactorDefault)
	require.NoError(t, err)
	require.IsType(t, (*age.ScryptRecipient)(nil), recipient)

	_, err = paw.NewScryptRecipient("password", paw.ScryptWorkFactorMax+1)
	require.Error(t, err)
	_, err = paw.NewScryptRecipient("", paw.ScryptWorkFactorDefault)
	require.Error(t, err)
}

func TestReadScryptWorkFactor(t *testing.T) {
	tests := []struct {
		name       string
		header     string
		wantFactor int
		wantError  bool
		wantErr    string
	}{
		{name: "minimum", header: staticScryptHeader("18"), wantFactor: 18},
		{name: "lower boundary", header: staticScryptHeader("1"), wantFactor: 1},
		{name: "existing low work factor", header: staticScryptHeader("10"), wantFactor: 10},
		{name: "maximum", header: staticScryptHeader("22"), wantFactor: 22},
		{name: "missing argument", header: staticScryptHeaderWithStanza("scrypt AAAAAAAAAAAAAAAAAAAAAA"), wantError: true},
		{name: "extra argument", header: staticScryptHeaderWithStanza("scrypt AAAAAAAAAAAAAAAAAAAAAA 18 extra"), wantError: true},
		{name: "malformed integer", header: staticScryptHeader("eighteen"), wantError: true},
		{name: "noncanonical integer", header: staticScryptHeader("018"), wantError: true},
		{name: "zero", header: staticScryptHeader("0"), wantError: true},
		{name: "negative", header: staticScryptHeader("-1"), wantError: true},
		{name: "above upper boundary", header: staticScryptHeader("23"), wantError: true},
		{name: "wrong recipient type", header: staticScryptHeaderWithStanza("x25519 key"), wantError: true},
		{name: "ambiguous recipients", header: staticScryptHeaderWithStanza("scrypt AAAAAAAAAAAAAAAAAAAAAA 18\nAA\n-> scrypt AAAAAAAAAAAAAAAAAAAAAA 18"), wantError: true, wantErr: "expected one age recipient stanza, found 2"},
		{name: "malformed age header", header: armorStaticHeader("not an age header\n"), wantError: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			factor, err := paw.ReadScryptWorkFactor(bytes.NewBufferString(tt.header))
			if tt.wantError {
				if tt.wantErr != "" {
					require.ErrorContains(t, err, tt.wantErr)
				} else {
					require.Error(t, err)
				}
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.wantFactor, factor)
		})
	}
}

// staticScryptHeader returns a static, unauthenticated age header fixture for a factor.
func staticScryptHeader(workFactor string) string {
	return staticScryptHeaderWithStanza("scrypt AAAAAAAAAAAAAAAAAAAAAA " + workFactor)
}

func staticScryptHeaderWithStanza(stanza string) string {
	return armorStaticHeader(fmt.Sprintf("age-encryption.org/v1\n-> %s\nAA\n--- AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA\n", stanza))
}

func armorStaticHeader(header string) string {
	var armored bytes.Buffer
	writer := armor.NewWriter(&armored)
	_, _ = writer.Write([]byte(header))
	_ = writer.Close()
	return armored.String()
}
