// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

// Package nativehost bridges browser Native Messaging frames to Paw's agent.
package nativehost

import (
	"errors"
	"io"

	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/storage"
)

// Run serves framed requests until EOF or a terminal transport failure. One
// agent connection keeps consent scoped to this host lifetime. Any transport
// or invalid-response error ends the loop because another request could be
// confused with a late reply. A synchronous host may not detect browser
// disconnection until the current request finishes or reaches its timeout.
func Run(reader io.Reader, writer io.Writer) error {
	var client agent.BrowserClient
	defer func() {
		if client != nil {
			_ = client.Close()
		}
	}()

	for {
		request, err := browser.ReadNativeMessage(reader)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if client == nil {
			socketPath, pathErr := storage.DefaultPawSocketPath()
			if pathErr != nil {
				return writeUnavailable(writer)
			}
			client, err = agent.NewBrowserClient(socketPath)
			if err != nil {
				return writeUnavailable(writer)
			}
		}

		response, err := client.BrowserRequest(request)
		if err != nil {
			return err
		}
		if err := browser.WriteNativeMessage(writer, response); err != nil {
			return err
		}
	}
}

// writeUnavailable returns a stable protocol error when Paw's agent is absent.
func writeUnavailable(writer io.Writer) error {
	response, err := browser.Encode(browser.Response{
		Error: &browser.ProtocolError{Code: browser.CodeIntegrationUnavailable},
	})
	if err != nil {
		return err
	}
	return browser.WriteNativeMessage(writer, response)
}
