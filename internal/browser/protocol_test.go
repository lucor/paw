// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package browser

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestDecodeRequest checks valid and malformed browser envelopes.
func TestDecodeRequest(t *testing.T) {
	request, err := Decode([]byte(`{"id":1,"action":"session.authorize","params":{}}`))
	require.NoError(t, err)
	require.Equal(t, int64(1), request.ID)
	require.Equal(t, ActionAuthorize, request.Action)

	for _, input := range []string{
		`{`,
		`{"id":0,"action":"session.authorize","params":{}}`,
		`{"id":1,"action":"session.authorize","params":{"unexpected":true}}`,
		`{"id":1,"action":"session.authorize","params":[]}`,
		`{"id":1,"action":"session.authorize","params":null}`,
		`{"id":1,"action":"session.authorize","params":{"x":1}}`,
		`{"id":1,"action":"session.authorize","params":{},"extra":true}`,
		`{"id":1,"action":false,"params":{}}`,
	} {
		_, err := Decode([]byte(input))
		require.ErrorIs(t, err, ErrInvalidRequest, input)
	}
}

// TestDecodePreservesValidRequestIDAndUnknownAction leaves dispatch to the agent.
func TestDecodePreservesValidRequestIDAndUnknownAction(t *testing.T) {
	request, err := Decode([]byte(`{"id":42,"action":"future.action","params":{}}`))
	require.NoError(t, err)
	require.Equal(t, int64(42), request.ID)
	require.Equal(t, "future.action", request.Action)
}

// TestResponseRequiresExactlyOneValidOutcome rejects ambiguous protocol replies.
func TestResponseRequiresExactlyOneValidOutcome(t *testing.T) {
	payload, err := Encode(Response{ID: 1, Result: &Result{Authorized: true}})
	require.NoError(t, err)
	response, err := DecodeResponse(payload, 1)
	require.NoError(t, err)
	require.True(t, response.Result.Authorized)

	for _, response := range []Response{
		{ID: 1},
		{ID: 1, Result: &Result{Authorized: true}, Error: &ProtocolError{Code: CodeAuthorizationDenied}},
		{ID: 1, Error: &ProtocolError{Code: "private detail"}},
	} {
		_, err := Encode(response)
		require.ErrorIs(t, err, ErrInvalidRequest)
	}
}
