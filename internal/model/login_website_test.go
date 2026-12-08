// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseLoginWebsite(t *testing.T) {
	for _, testCase := range []struct {
		value string
		want  string
		err   string
	}{
		{value: "", want: ""},
		{value: "example.com", want: "https://example.com"},
		{value: "https://example.com/login", want: "https://example.com/login"},
		{value: "http://example.com", err: "website must use HTTPS"},
		{value: "%", err: "enter a valid website address"},
		{value: "#", err: "website must use HTTPS"},
	} {
		got, err := ParseLoginWebsite(testCase.value)
		if testCase.err != "" {
			require.EqualError(t, err, testCase.err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, testCase.want, got.String())
	}
}
