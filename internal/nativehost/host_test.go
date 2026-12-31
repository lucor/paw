// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package nativehost

import (
	"bytes"
	"io"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/paw"
)

// TestRunWithoutRequestsDoesNotInitializeStorage checks the empty host lifecycle.
func TestRunWithoutRequestsDoesNotInitializeStorage(t *testing.T) {
	home := filepath.Join(t.TempDir(), "missing-home")
	t.Setenv(paw.ENV_HOME, home)
	var output bytes.Buffer
	require.NoError(t, Run(bytes.NewReader(nil), &output))
	require.Empty(t, output.Bytes())
	require.NoDirExists(t, home)
}

// TestRunReportsUnavailableAgentOnFirstRequest checks the stable startup response.
func TestRunReportsUnavailableAgentOnFirstRequest(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PAW_HOME cannot isolate the fixed Windows control pipe")
	}
	home := filepath.Join(t.TempDir(), "missing-home")
	t.Setenv(paw.ENV_HOME, home)
	request, err := browser.EncodeAuthorize()
	require.NoError(t, err)
	var input bytes.Buffer
	require.NoError(t, browser.WriteNativeMessage(&input, request))
	var output bytes.Buffer
	require.NoError(t, Run(&input, &output))
	responseFrame, err := browser.ReadNativeMessage(&output)
	require.NoError(t, err)
	response, err := browser.DecodeResponse(responseFrame)
	require.NoError(t, err)
	require.Equal(t, browser.CodeIntegrationUnavailable, response.Error.Code)
	require.NoDirExists(t, home)
	require.ErrorIs(t, func() error { _, err := browser.ReadNativeMessage(&output); return err }(), io.EOF)
}
