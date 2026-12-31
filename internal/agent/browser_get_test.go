// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/browser"
)

// TestBrowserGetRequiresConnectionConsent checks consent ownership and epoch invalidation.
func TestBrowserGetRequiresConnectionConsent(t *testing.T) {
	var getCalls atomic.Int32
	server := NewGUI(GUICallbacks{
		AuthorizeBrowser: func(context.Context, uint64, string) (uint64, string) { return 1, "" },
		GetLogin: func(_ context.Context, _ uint64, _ browser.LoginGetParams) (browser.LoginGetResult, string) {
			getCalls.Add(1)
			return browser.LoginGetResult{Password: "secret"}, ""
		},
	})
	first := &connectionAgent{Agent: server, owner: "first"}
	second := &connectionAgent{Agent: server, owner: "second"}
	request := []byte(`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"copy","fields":["password"]}}`)
	for _, connection := range []*connectionAgent{first, second} {
		payload, err := connection.browserExtension(request)
		require.NoError(t, err)
		response, err := browser.DecodeResponse(payload)
		require.NoError(t, err)
		require.Equal(t, browser.CodeAuthorizationRequired, response.Error.Code)
	}
	_, err := first.browserExtension(mustBrowserRequest(t))
	require.NoError(t, err)
	payload, err := first.browserExtension(request)
	require.NoError(t, err)
	response, err := browser.DecodeResponse(payload)
	require.NoError(t, err)
	require.Equal(t, "secret", response.Result.Get.Password)
	payload, err = second.browserExtension(request)
	require.NoError(t, err)
	response, err = browser.DecodeResponse(payload)
	require.NoError(t, err)
	require.Equal(t, browser.CodeAuthorizationRequired, response.Error.Code)
	require.EqualValues(t, 1, getCalls.Load())

	require.NoError(t, server.Close())
	payload, err = first.browserExtension(request)
	require.NoError(t, err)
	response, err = browser.DecodeResponse(payload)
	require.NoError(t, err)
	require.Equal(t, browser.CodeAuthorizationRequired, response.Error.Code)
	require.EqualValues(t, 1, getCalls.Load())
}

// TestBrowserGetStopsWhenAgentCloses checks cancellation during credential access.
func TestBrowserGetStopsWhenAgentCloses(t *testing.T) {
	started := make(chan struct{}, 1)
	server := NewGUI(GUICallbacks{
		AuthorizeBrowser: func(context.Context, uint64, string) (uint64, string) { return 1, "" },
		GetLogin: func(ctx context.Context, _ uint64, _ browser.LoginGetParams) (browser.LoginGetResult, string) {
			started <- struct{}{}
			<-ctx.Done()
			return browser.LoginGetResult{Password: "secret"}, ""
		},
	})
	connection := &connectionAgent{Agent: server, owner: "owner"}
	_, err := connection.browserExtension(mustBrowserRequest(t))
	require.NoError(t, err)
	request := []byte(`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"copy","fields":["password"]}}`)
	done := make(chan []byte, 1)
	go func() {
		payload, _ := connection.browserExtension(request)
		done <- payload
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("credential callback did not start")
	}
	require.NoError(t, server.Close())
	select {
	case payload := <-done:
		response, err := browser.DecodeResponse(payload)
		require.NoError(t, err)
		require.Equal(t, browser.CodeAuthorizationRequired, response.Error.Code)
	case <-time.After(5 * time.Second):
		t.Fatal("credential callback did not stop after agent close")
	}
}

// TestBrowserGetReportsRequestTimeout separates a request deadline from lost consent.
func TestBrowserGetReportsRequestTimeout(t *testing.T) {
	server := NewGUI(GUICallbacks{
		AuthorizeBrowser: func(context.Context, uint64, string) (uint64, string) { return 1, "" },
		GetLogin: func(ctx context.Context, _ uint64, _ browser.LoginGetParams) (browser.LoginGetResult, string) {
			<-ctx.Done()
			return browser.LoginGetResult{}, browser.CodeRequestTimeout
		},
	})
	connection := &connectionAgent{Agent: server, owner: "owner"}
	_, err := connection.browserExtension(mustBrowserRequest(t))
	require.NoError(t, err)
	request := []byte(`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"copy","fields":["password"]}}`)
	started := time.Now()
	payload, err := connection.browserExtension(request)
	require.NoError(t, err)
	response, err := browser.DecodeResponse(payload)
	require.NoError(t, err)
	require.Equal(t, browser.CodeRequestTimeout, response.Error.Code)
	require.Less(t, time.Since(started), requestTimeout+time.Second)
	require.NoError(t, server.Close())
}
