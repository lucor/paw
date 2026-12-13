// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"errors"
	"time"

	"go.lucor.dev/paw/internal/browser"
)

// BrowserAuthorize checks an existing GUI generation or obtains fresh consent.
// A zero generation requires consent. The callback runs without the agent lock
// and must marshal GUI reads and dialog operations onto the GUI thread.
type BrowserAuthorize func(ctx context.Context, generation uint64) (uint64, string)

// browserExtension maps one connection-owned request to a protocol response.
func (c *connectionAgent) browserExtension(payload []byte) ([]byte, error) {
	request, err := browser.Decode(payload)
	response := browser.Response{ID: request.ID}
	var code string
	switch {
	case err != nil:
		code = browser.CodeInvalidRequest
	case request.Action != browser.ActionAuthorize:
		code = browser.CodeUnsupportedAction
	case c.t != GUI || c.authorizeBrowser == nil:
		code = browser.CodeIntegrationUnavailable
	default:
		code = c.authorizeBrowserConnection()
	}
	if code != "" {
		response.Error = &browser.ProtocolError{Code: code}
	} else {
		response.Result = &browser.Result{Authorized: true}
	}
	// x/crypto serves these bytes verbatim. The leading JSON '{' cannot be
	// mistaken for an SSH agent failure byte by Extension.
	return browser.Encode(response)
}

// authorizeBrowserConnection snapshots consent and its epoch atomically. The
// GUI callback runs without mu so user interaction cannot block agent cleanup.
// Cancellation is checked under mu before recording any successful result.
func (c *connectionAgent) authorizeBrowserConnection() string {
	c.mu.Lock()
	if c.browserShutdown {
		c.mu.Unlock()
		return browser.CodeIntegrationUnavailable
	}
	if c.browserEpoch == nil {
		c.browserEpoch, c.cancelBrowserEpoch = context.WithCancel(context.Background())
	}
	epoch := c.browserEpoch
	previous := uint64(0)
	if c.browserAuthorizedEpoch == epoch && epoch.Err() == nil {
		previous = c.browserGUIGeneration
	}
	c.mu.Unlock()

	// ServeAgent processes one request at a time and cannot see a peer
	// disconnect during consent. The bounded wait and connection-local state
	// ensure any late response dies with the requesting connection.
	ctx, cancel := context.WithTimeout(epoch, browser.ConfirmationTimeout)
	defer cancel()
	guiGeneration, code := c.authorizeBrowser(ctx, previous)

	c.mu.Lock()
	defer c.mu.Unlock()
	if epoch.Err() != nil || c.browserShutdown {
		return browser.CodeAuthorizationCancelled
	}
	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return browser.CodeAuthorizationTimeout
		}
		return browser.CodeAuthorizationCancelled
	}
	if code != "" {
		return code
	}
	if guiGeneration == 0 {
		return browser.CodeIntegrationUnavailable
	}
	c.browserAuthorizedEpoch = epoch
	c.browserGUIGeneration = guiGeneration
	return ""
}

const browserRequestTimeout = browser.ConfirmationTimeout + 5*time.Second

// BrowserClient authorizes one connection to the Paw control socket.
type BrowserClient interface {
	AuthorizeBrowser(id int64) error
	Close() error
}

// NewBrowserClient opens a connection that starts without browser consent.
func NewBrowserClient(socketPath string) (BrowserClient, error) {
	c, err := dialClient(socketPath)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// AuthorizeBrowser requests consent on this connection without reconnecting.
func (c *client) AuthorizeBrowser(id int64) error {
	payload, err := browser.EncodeAuthorize(id)
	if err != nil {
		return err
	}
	reply, err := c.extensionWithTimeout(browser.Extension, payload, browserRequestTimeout)
	if err != nil {
		return err
	}
	response, err := browser.DecodeResponse(reply, id)
	if err != nil {
		return err
	}
	if response.Error != nil {
		return response.Error
	}
	return nil
}
