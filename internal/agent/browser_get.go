// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

import (
	"context"

	"go.lucor.dev/paw/internal/browser"
)

// BrowserGet reads one current login after checking GUI authorization.
type BrowserGet func(context.Context, uint64, browser.LoginGetParams) (browser.LoginGetResult, string)

// getLoginConnection reads credentials for an authorized connection.
// The GUI callback runs without the agent lock. The epoch is checked before
// replying so Close cannot leave a stale result in the response.
func (c *connectionAgent) getLoginConnection(params browser.LoginGetParams) ([]byte, string, error) {
	epoch, generation, code := c.browserRequestAuthorization()
	if code != "" {
		return nil, code, nil
	}
	ctx, cancel := context.WithTimeout(epoch, requestTimeout)
	defer cancel()
	result, code := c.callbacks.GetLogin(ctx, generation, params)
	if requestCode := c.browserRequestError(epoch, ctx, code); requestCode != "" {
		return nil, requestCode, nil
	}
	var payload []byte
	var err error
	if code == "" {
		payload, err = browser.EncodeLoginGet(result)
	}
	// Encoding can take time for large values, so check the request context again.
	if requestCode := c.browserRequestError(epoch, ctx, code); requestCode != "" {
		return nil, requestCode, nil
	}
	return payload, code, err
}
