// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/browser"
)

// TestBrowserVaultOpen checks connection ownership, deadlines and epoch revocation.
func TestBrowserVaultOpen(t *testing.T) {
	calls := 0
	var server *Agent
	server = NewGUI(GUICallbacks{
		AuthorizeBrowser: func(context.Context, uint64, string) (uint64, string) { return 7, "" },
		OpenVault: func(ctx context.Context, generation uint64, params browser.VaultOpenParams) string {
			calls++
			require.EqualValues(t, 7, generation)
			require.Equal(t, "target", params.VaultID)
			switch calls {
			case 2:
				<-ctx.Done()
				require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
			case 3:
				require.NoError(t, server.Close())
				require.ErrorIs(t, ctx.Err(), context.Canceled)
			}
			return ""
		},
	})
	connection := &connectionAgent{Agent: server}
	other := &connectionAgent{Agent: server}
	request := []byte(`{"action":"vault.open","params":{"vault_id":"target"}}`)
	_, err := connection.browserExtension(mustBrowserRequest(t))
	require.NoError(t, err)
	payload, err := other.browserExtension(request)
	require.NoError(t, err)
	require.JSONEq(t, `{"error":{"code":"authorization_required"}}`, string(payload))
	payload, err = connection.browserExtension(request)
	require.NoError(t, err)
	require.JSONEq(t, `{"result":{"opened":true}}`, string(payload))
	response, err := browser.DecodeResponse(payload)
	require.NoError(t, err)
	openRequest, err := browser.Decode(request)
	require.NoError(t, err)
	require.True(t, browserResponseMatches(openRequest, response.Result))
	getRequest, err := browser.Decode([]byte(`{"action":"login.get","params":{"vault_id":"target","item_id":"item","mode":"copy","fields":["username"]}}`))
	require.NoError(t, err)
	require.False(t, browserResponseMatches(getRequest, response.Result))
	for _, expected := range []string{browser.CodeRequestTimeout, browser.CodeAuthorizationRequired, browser.CodeAuthorizationRequired} {
		payload, err = connection.browserExtension(request)
		require.NoError(t, err)
		response, err = browser.DecodeResponse(payload)
		require.NoError(t, err)
		require.Equal(t, expected, response.Error.Code)
	}
	require.Equal(t, 3, calls)
}

// TestBrowserLoginAddWebsite checks consent, stale matches and cancellation on the same connection.
func TestBrowserLoginAddWebsite(t *testing.T) {
	request := []byte(`{"action":"login.add_website","params":{"vault_id":"v","item_id":"i","url":"https://EXAMPLE.org:443"}}`)
	calls := 0
	var server *Agent
	server = NewGUI(GUICallbacks{
		AuthorizeBrowser: func(context.Context, uint64, string) (uint64, string) { return 7, "" },
		AddLoginWebsite: func(ctx context.Context, generation uint64, params browser.LoginAddWebsiteParams) string {
			require.EqualValues(t, 7, generation)
			require.Equal(t, "v", params.VaultID)
			require.Equal(t, "i", params.ItemID)
			require.Equal(t, "https://example.org", params.URL)
			calls++
			switch calls {
			case 1:
				return browser.CodeWebsiteAlreadyAssociated
			case 3:
				<-ctx.Done()
				require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
			case 4:
				require.NoError(t, server.Close())
				require.ErrorIs(t, ctx.Err(), context.Canceled)
			}
			return ""
		},
	})
	connection := &connectionAgent{Agent: server}
	reply, err := connection.browserExtension(request)
	require.NoError(t, err)
	require.JSONEq(t, `{"error":{"code":"authorization_required"}}`, string(reply))
	_, err = connection.browserExtension(mustBrowserRequest(t))
	require.NoError(t, err)
	decoded, err := browser.Decode(request)
	require.NoError(t, err)
	for _, want := range []string{
		`{"error":{"code":"website_already_associated"}}`,
		`{"result":{"opened":true}}`,
		`{"error":{"code":"request_timeout"}}`,
		`{"error":{"code":"authorization_required"}}`,
		`{"error":{"code":"authorization_required"}}`,
	} {
		reply, err := connection.browserExtension(request)
		require.NoError(t, err)
		require.JSONEq(t, want, string(reply))
		response, err := browser.DecodeResponse(reply)
		require.NoError(t, err)
		if response.Result != nil {
			require.True(t, browserResponseMatches(decoded, response.Result))
			require.False(t, browserResponseMatches(decoded, &browser.Result{Get: &browser.LoginGetResult{Password: "secret"}}))
		}
	}
	require.Equal(t, 4, calls)
}

// TestBrowserLoginView checks that only current GUI consent can produce a navigation reply.
func TestBrowserLoginView(t *testing.T) {
	request := []byte(`{"action":"login.view","params":{"vault_id":"target","item_id":"item"}}`)
	for _, server := range []*Agent{NewCLI(), NewGUI(GUICallbacks{})} {
		connection := &connectionAgent{Agent: server}
		reply, err := connection.browserExtension(request)
		require.NoError(t, err)
		require.JSONEq(t, `{"error":{"code":"browser_integration_unavailable"}}`, string(reply))
		require.NoError(t, server.Close())
	}
	calls := 0
	var server *Agent
	server = NewGUI(GUICallbacks{
		AuthorizeBrowser: func(context.Context, uint64, string) (uint64, string) { return 7, "" },
		ViewLogin: func(ctx context.Context, generation uint64, params browser.LoginViewParams) string {
			calls++
			require.EqualValues(t, 7, generation)
			require.Equal(t, "target", params.VaultID)
			require.Equal(t, "item", params.ItemID)
			switch calls {
			case 2:
				return browser.CodeLoginUnavailable
			case 3:
				<-ctx.Done()
				require.ErrorIs(t, ctx.Err(), context.DeadlineExceeded)
			case 4:
				require.NoError(t, server.Close())
				require.ErrorIs(t, ctx.Err(), context.Canceled)
			}
			return ""
		},
	})
	connection := &connectionAgent{Agent: server}
	_, err := connection.browserExtension(mustBrowserRequest(t))
	require.NoError(t, err)
	other := &connectionAgent{Agent: server}
	reply, err := other.browserExtension(request)
	require.NoError(t, err)
	require.JSONEq(t, `{"error":{"code":"authorization_required"}}`, string(reply))
	reply, err = connection.browserExtension(request)
	require.NoError(t, err)
	require.JSONEq(t, `{"result":{"opened":true}}`, string(reply))
	view, err := browser.Decode(request)
	require.NoError(t, err)
	response, err := browser.DecodeResponse(reply)
	require.NoError(t, err)
	require.True(t, browserResponseMatches(view, response.Result))
	require.False(t, browserResponseMatches(view, &browser.Result{Authorized: true}))
	require.False(t, browserResponseMatches(view, &browser.Result{Get: &browser.LoginGetResult{Password: "secret"}}))
	for _, expected := range []string{browser.CodeLoginUnavailable, browser.CodeRequestTimeout, browser.CodeAuthorizationRequired, browser.CodeAuthorizationRequired} {
		reply, err = connection.browserExtension(request)
		require.NoError(t, err)
		require.JSONEq(t, `{"error":{"code":"`+expected+`"}}`, string(reply))
	}
	require.Equal(t, 4, calls)
}
