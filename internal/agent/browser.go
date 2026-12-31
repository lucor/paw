// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

import (
	"context"
	"errors"
	"slices"
	"time"

	"go.lucor.dev/paw/internal/browser"
)

// BrowserAuthorize checks an existing GUI generation or asks for consent.
// A zero generation requires consent. The callback runs without the agent lock
// and must run GUI reads and dialogs on the Fyne thread. The name is display only.
type BrowserAuthorize func(ctx context.Context, generation uint64, browserName string) (uint64, string)

// BrowserSearch checks the GUI generation and searches on the Fyne thread.
// It does not ask for consent.
type BrowserSearch func(context.Context, uint64, browser.SearchParams) (browser.SearchResult, string)

// browserExtension handles one request from a control connection. The socket
// serializes requests, so its reply does not need a request ID.
func (c *connectionAgent) browserExtension(payload []byte) ([]byte, error) {
	request, err := browser.Decode(payload)
	response := browser.Response{}
	var code string
	switch {
	case err != nil:
		code = browser.CodeInvalidRequest
	case request.Action != browser.ActionAuthorize && request.Action != browser.ActionLoginSearch && request.Action != browser.ActionLoginGet &&
		request.Action != browser.ActionVaultOpen && request.Action != browser.ActionLoginView &&
		request.Action != browser.ActionLoginNew && request.Action != browser.ActionLoginAddWebsite:
		code = browser.CodeUnsupportedAction
	case c.t != GUI:
		code = browser.CodeIntegrationUnavailable
	case request.Action == browser.ActionAuthorize && c.callbacks.AuthorizeBrowser != nil:
		params, _ := browser.DecodeAuthorizeParams(request)
		code = c.authorizeBrowserConnection(params.BrowserName)
	case request.Action == browser.ActionVaultOpen && c.callbacks.OpenVault != nil,
		request.Action == browser.ActionLoginNew && c.callbacks.NewLogin != nil,
		request.Action == browser.ActionLoginView && c.callbacks.ViewLogin != nil,
		request.Action == browser.ActionLoginAddWebsite && c.callbacks.AddLoginWebsite != nil:
		code = c.navigateBrowserConnection(request)
		if code == "" {
			return browser.Encode(browser.Response{Result: &browser.Result{Opened: true}})
		}
	case request.Action == browser.ActionLoginSearch && c.callbacks.SearchBrowser != nil:
		params, _ := browser.DecodeSearchParams(request)
		result, searchCode, searchErr := c.searchBrowserConnection(params)
		if searchErr != nil {
			return nil, searchErr
		}
		if searchCode == "" {
			return result, nil
		}
		code = searchCode
	case request.Action == browser.ActionLoginGet && c.callbacks.GetLogin != nil:
		params, _ := browser.DecodeLoginGetParams(request)
		result, getCode, getErr := c.getLoginConnection(params)
		if getErr != nil {
			return nil, getErr
		}
		if getCode == "" {
			return result, nil
		}
		code = getCode
	default:
		code = browser.CodeIntegrationUnavailable
	}
	if code != "" {
		response.Error = &browser.ProtocolError{Code: code}
	} else {
		response.Result = &browser.Result{Authorized: true}
	}
	// x/crypto returns these bytes directly. Starting with '{' keeps the reply
	// from being read as an SSH agent failure byte.
	return browser.Encode(response)
}

// navigateBrowserConnection limits navigation to the lifetime of this connection's consent.
func (c *connectionAgent) navigateBrowserConnection(request browser.Request) string {
	epoch, generation, code := c.browserRequestAuthorization()
	if code != "" {
		return code
	}
	ctx, cancel := context.WithTimeout(epoch, requestTimeout)
	defer cancel()
	switch request.Action {
	case browser.ActionLoginNew:
		params, _ := browser.DecodeLoginNewParams(request)
		code = c.callbacks.NewLogin(ctx, generation, params)
	case browser.ActionLoginAddWebsite:
		params, _ := browser.DecodeLoginAddWebsiteParams(request)
		code = c.callbacks.AddLoginWebsite(ctx, generation, params)
	case browser.ActionLoginView:
		params, _ := browser.DecodeLoginViewParams(request)
		code = c.callbacks.ViewLogin(ctx, generation, params)
	case browser.ActionVaultOpen:
		params, _ := browser.DecodeVaultOpenParams(request)
		code = c.callbacks.OpenVault(ctx, generation, params)
	}
	if requestCode := c.browserRequestError(epoch, ctx, code); requestCode != "" {
		return requestCode
	}
	return code
}

// searchBrowserConnection checks consent and the agent epoch before and after
// the GUI search. It releases the agent lock before the callback so shutdown
// can cancel the request.
func (c *connectionAgent) searchBrowserConnection(params browser.SearchParams) ([]byte, string, error) {
	epoch, generation, code := c.browserRequestAuthorization()
	if code != "" {
		return nil, code, nil
	}
	ctx, cancel := context.WithTimeout(epoch, requestTimeout)
	defer cancel()
	result, code := c.callbacks.SearchBrowser(ctx, generation, params)
	if requestCode := c.browserRequestError(epoch, ctx, code); requestCode != "" {
		return nil, requestCode, nil
	}
	var payload []byte
	var err error
	if code == "" {
		payload, err = browser.EncodeSearch(result)
	}
	if requestCode := c.browserRequestError(epoch, ctx, code); requestCode != "" {
		return nil, requestCode, nil
	}
	return payload, code, err
}

// browserRequestError checks authorization and timeout state around a request.
// Lost authorization takes priority over a timeout, including an authorization
// error returned by the GUI callback.
func (c *connectionAgent) browserRequestError(epoch, ctx context.Context, operationCode string) string {
	if !c.browserRequestCurrent(epoch) || operationCode == browser.CodeAuthorizationRequired {
		return browser.CodeAuthorizationRequired
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return browser.CodeRequestTimeout
	}
	if ctx.Err() != nil {
		return browser.CodeAuthorizationRequired
	}
	return ""
}

// browserRequestAuthorization reads the consent epoch and GUI generation under the agent lock.
// It returns both so the caller can release the lock before calling Fyne.
func (c *connectionAgent) browserRequestAuthorization() (context.Context, uint64, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	epoch := c.browserEpoch
	if c.browserShutdown || epoch == nil || epoch.Err() != nil || c.browserAuthorizedEpoch != epoch || c.browserGUIGeneration == 0 {
		return nil, 0, browser.CodeAuthorizationRequired
	}
	return epoch, c.browserGUIGeneration, ""
}

// browserRequestCurrent checks consent state under the agent lock after GUI work ends.
func (c *connectionAgent) browserRequestCurrent(epoch context.Context) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return epoch.Err() == nil && !c.browserShutdown && c.browserEpoch == epoch && c.browserAuthorizedEpoch == epoch
}

// authorizeBrowserConnection reads consent and its epoch under the mutex. The
// GUI callback runs without the mutex so a dialog cannot block agent cleanup.
// It checks cancellation before recording a successful result.
func (c *connectionAgent) authorizeBrowserConnection(browserName string) string {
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

	// ServeAgent handles one request at a time, so it cannot notice a disconnect
	// while consent is open. A timeout and connection-local state keep a late
	// reply from authorizing another connection.
	ctx, cancel := context.WithTimeout(epoch, browser.ConfirmationTimeout)
	defer cancel()
	guiGeneration, code := c.callbacks.AuthorizeBrowser(ctx, previous, browserName)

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

// browserRequestTimeout extends the consent deadline by the existing agent
// transport allowance so its timeout response can reach the browser.
const browserRequestTimeout = browser.ConfirmationTimeout + 5*time.Second

// browserTransportAllowance lets ordinary browser operations return the agent's
// request_timeout response before the client deadline expires.
const browserTransportAllowance = time.Second

// BrowserClient sends browser requests over one Paw control socket connection.
type BrowserClient interface {
	// BrowserRequest sends one browser protocol request.
	BrowserRequest(payload []byte) ([]byte, error)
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

// BrowserRequest sends and validates one browser request on this connection.
func (c *client) BrowserRequest(payload []byte) ([]byte, error) {
	request, requestErr := browser.Decode(payload)
	timeout := requestTimeout + browserTransportAllowance
	if requestErr == nil && request.Action == browser.ActionAuthorize {
		timeout = browserRequestTimeout
	}
	reply, err := c.extensionWithTimeout(browser.Extension, payload, timeout)
	if err != nil {
		return nil, err
	}
	response, err := browser.DecodeResponse(reply)
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	if response.Error == nil {
		if requestErr != nil || !browserResponseMatches(request, response.Result) {
			_ = c.Close()
			if request.Action == browser.ActionAuthorize {
				return nil, errors.New("invalid browser authorization response")
			}
			return nil, errors.New("invalid browser response for requested action")
		}
	}
	return reply, nil
}

// browserResponseMatches checks that a validated result matches the request's action and parameters.
func browserResponseMatches(request browser.Request, result *browser.Result) bool {
	switch request.Action {
	case browser.ActionAuthorize:
		return result.Authorized
	case browser.ActionVaultOpen, browser.ActionLoginView, browser.ActionLoginAddWebsite, browser.ActionLoginNew:
		return result.Opened
	case browser.ActionLoginSearch:
		params, err := browser.DecodeSearchParams(request)
		if err != nil || result.Search == nil {
			return false
		}
		if params.VaultID != "" {
			for _, login := range result.Search.Logins {
				if login.VaultID != params.VaultID {
					return false
				}
			}
		}
		return true
	case browser.ActionLoginGet:
		params, err := browser.DecodeLoginGetParams(request)
		if err != nil || result.Get == nil {
			return false
		}
		return (result.Get.Username == "" || slices.Contains(params.Fields, browser.LoginFieldUsername)) &&
			(result.Get.Password == "" || slices.Contains(params.Fields, browser.LoginFieldPassword)) &&
			(result.Get.TOTP == "" || slices.Contains(params.Fields, browser.LoginFieldTOTP))
	default:
		return false
	}
}
