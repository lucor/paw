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

// NoteCredentialFixture returns a valid note credential with metadata and unknown members.
func NoteCredentialFixture(t testing.TB, value string) jsontext.Value {
	t.Helper()
	encoded, err := json.Marshal(value, json.Deterministic(true))
	require.NoError(t, err)
	return jsontext.Value(`{"type":"note","content":{"id":"YWJj","fieldType":"concealed-string","value":` + string(encoded) + `,"label":"Original label","extensions":[{"name":"example.test/field","data":{"keep":true}}],"futureContent":{"keep":true}},"extensions":[{"name":"example.test/credential","data":{"keep":true}}],"futureCredential":{"keep":true}}`)
}

// AssertNoteMetadata checks known CXF note metadata after an edit.
func AssertNoteMetadata(t testing.TB, note cxf.Note) {
	t.Helper()
	require.Equal(t, cxf.CredentialTypeNote, note.Type)
	require.NotNil(t, note.Content.ID)
	require.Equal(t, "YWJj", *note.Content.ID)
	require.Equal(t, cxf.FieldTypeConcealedString, note.Content.FieldType)
	require.Equal(t, "Original label", note.Content.Label)
	require.Len(t, note.Content.Extensions, 1)
	require.JSONEq(t, `{"name":"example.test/field","data":{"keep":true}}`, string(note.Content.Extensions[0]))
}

// AssertNoteUnknownMembers checks unknown credential and content JSON after an edit.
func AssertNoteUnknownMembers(t testing.TB, got, original jsontext.Value) {
	t.Helper()
	var gotCredential map[string]jsontext.Value
	var originalCredential map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(got, &gotCredential))
	require.NoError(t, json.Unmarshal(original, &originalCredential))
	require.Equal(t, originalCredential["extensions"], gotCredential["extensions"])
	require.Equal(t, originalCredential["futureCredential"], gotCredential["futureCredential"])
	var gotContent map[string]jsontext.Value
	var originalContent map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(gotCredential["content"], &gotContent))
	require.NoError(t, json.Unmarshal(originalCredential["content"], &originalContent))
	require.Equal(t, originalContent["extensions"], gotContent["extensions"])
	require.Equal(t, originalContent["futureContent"], gotContent["futureContent"])
}
