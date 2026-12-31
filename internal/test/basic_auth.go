// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package test

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
)

// BasicAuthCredentialFixture returns a credential with CXF username metadata.
func BasicAuthCredentialFixture(t testing.TB, username, password string, usernameAbsent bool) jsontext.Value {
	t.Helper()
	passwordValue, err := json.Marshal(password, json.Deterministic(true))
	require.NoError(t, err)
	passwordField := `"password":{"fieldType":"concealed-string","value":` + string(passwordValue) + `}`
	if usernameAbsent {
		return jsontext.Value(`{"type":"basic-auth",` + passwordField + `}`)
	}
	usernameValue, err := json.Marshal(username, json.Deterministic(true))
	require.NoError(t, err)
	return jsontext.Value(`{"type":"basic-auth","username":{"id":"aGVsbG8","fieldType":"opaque-login-name","value":` + string(usernameValue) + `,"label":"Account","extensions":[{"name":"example.test/username","data":{"keep":true}}],"futureField":{"retain":true}},` + passwordField + `,"futureCredential":{"retain":true}}`)
}

// AssertUsernameMetadata checks known and unknown CXF username metadata.
func AssertUsernameMetadata(t testing.TB, field cxf.EditableField, rawCredential jsontext.Value) {
	t.Helper()
	require.Equal(t, "opaque-login-name", field.FieldType)
	require.NotNil(t, field.ID)
	require.Equal(t, "aGVsbG8", *field.ID)
	require.Equal(t, "Account", field.Label)
	require.Len(t, field.Extensions, 1)
	require.JSONEq(t, `{"name":"example.test/username","data":{"keep":true}}`, string(field.Extensions[0]))

	var credentialMembers map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(rawCredential, &credentialMembers))
	require.JSONEq(t, `{"retain":true}`, string(credentialMembers["futureCredential"]))
	var usernameMembers map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(credentialMembers["username"], &usernameMembers))
	require.JSONEq(t, `{"retain":true}`, string(usernameMembers["futureField"]))
}
