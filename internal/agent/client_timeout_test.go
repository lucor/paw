// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

import (
	"encoding/binary"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/browser"
	sshagent "golang.org/x/crypto/ssh/agent"
)

// TestBrowserRequestMatchesResponse checks that only matching responses reach the host.
func TestBrowserRequestMatchesResponse(t *testing.T) {
	copyUsername := `{"action":"login.get","params":{"vault_id":"v","item_id":"i","mode":"copy","fields":["username"]}}`
	fill := `{"action":"login.get","params":{"vault_id":"v","item_id":"i","mode":"fill","url":"https://example.com","fields":["username","password","totp"]}}`
	search := `{"action":"login.search","params":{}}`
	selected := `{"action":"login.search","params":{"vault_id":"v"}}`
	catalog := `{"id":"v","name":"Selected","icon":"paw","color":"none","locked":false},{"id":"vault","name":"Other","icon":"paw","color":"none","locked":false},{"id":"locked","name":"Locked","icon":"paw","color":"none","locked":true}`
	searchStart := `{"result":{"vaults":[` + catalog + `],"theme":"system","truncated":false,"logins":[`
	searchEnd := `]}}`
	first := `{"vault_id":"v","item_id":"i","title":"First","urls":[],"matches_origin":false,"has_totp":false}`
	second := `{"vault_id":"vault","item_id":"j","title":"Second","urls":[],"matches_origin":false,"has_totp":false}`
	for _, tc := range []struct {
		name     string
		request  string
		response string
		wantErr  string
	}{
		{
			name:     "unrelated success cannot authorize",
			request:  string(mustBrowserRequest(t)),
			response: searchStart + searchEnd,
			wantErr:  "invalid browser authorization response",
		},
		{
			name:     "exact requested credentials",
			request:  fill,
			response: `{"result": {"username":"  Jöhn\n","password":"  pass 🔐\n","totp":"001234"}}`,
		},
		{
			name:     "partial credentials",
			request:  fill,
			response: `{"result": {"username":"  Jöhn\n","totp":"001234"}}`,
		},
		{
			name:     "unrequested credential",
			request:  copyUsername,
			response: `{"result":{"password":"secret"}}`,
			wantErr:  "invalid browser response for requested action",
		},
		{
			name:     "requested and unrequested credentials",
			request:  copyUsername,
			response: `{"result":{"username":"user","password":"secret"}}`,
			wantErr:  "invalid browser response for requested action",
		},
		{
			name:     "empty credentials",
			request:  copyUsername,
			response: `{"result":{"username":""}}`,
			wantErr:  "invalid browser response",
		},
		{
			name:     "selected vault with complete catalog",
			request:  selected,
			response: searchStart + first + searchEnd,
		},
		{
			name:     "different unlocked vault",
			request:  selected,
			response: searchStart + second + searchEnd,
			wantErr:  "invalid browser response for requested action",
		},
		{
			name:     "mixed results with a selected vault",
			request:  selected,
			response: searchStart + first + "," + second + searchEnd,
			wantErr:  "invalid browser response for requested action",
		},
		{
			name:     "mixed results without a vault filter",
			request:  search,
			response: searchStart + first + "," + second + searchEnd,
		},
		{
			name:     "empty search results",
			request:  selected,
			response: searchStart + searchEnd,
		},
	} {
		// Check the reply and connection state through the host's client API.
		t.Run(tc.name, func(t *testing.T) {
			serverConn, clientConn := net.Pipe()
			done := make(chan struct{})
			// Reply once, then keep the peer open so only the client can end the connection.
			go func() {
				defer close(done)
				defer serverConn.Close()
				var size [4]byte
				if _, err := io.ReadFull(serverConn, size[:]); err != nil {
					return
				}
				if _, err := io.CopyN(io.Discard, serverConn, int64(binary.BigEndian.Uint32(size[:]))); err != nil {
					return
				}
				payload := []byte(tc.response)
				binary.BigEndian.PutUint32(size[:], uint32(len(payload)))
				_, _ = serverConn.Write(size[:])
				_, _ = serverConn.Write(payload)
				_, _ = io.Copy(io.Discard, serverConn)
			}()
			t.Cleanup(func() {
				_ = clientConn.Close()
				_ = serverConn.Close()
				<-done
			})
			c := &client{
				sshclient: sshagent.NewClient(clientConn),
				conn:      clientConn,
			}
			reply, err := c.BrowserRequest([]byte(tc.request))
			if tc.wantErr == "" {
				require.NoError(t, err)
				require.Equal(t, tc.response, string(reply))
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
			require.Nil(t, reply)
			_, err = c.Type()
			require.ErrorIs(t, err, ErrConnection, "an invalid response must close the client connection")
		})
	}
}

// TestBrowserRequestAllowsAgentTimeoutResponse leaves time for the server's protocol error.
func TestBrowserRequestAllowsAgentTimeoutResponse(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	trackedConn := &deadlineTrackingConn{Conn: clientConn}
	serverDone := make(chan struct{})
	// Keep the pipe open until cleanup so the client can clear its deadline.
	go func() {
		defer close(serverDone)
		var size [4]byte
		if _, err := io.ReadFull(serverConn, size[:]); err != nil {
			return
		}
		if _, err := io.CopyN(io.Discard, serverConn, int64(binary.BigEndian.Uint32(size[:]))); err != nil {
			return
		}
		deadlines, _, _ := trackedConn.snapshot()
		if len(deadlines) == 0 {
			return
		}
		responseTime := deadlines[0].Add(-browserTransportAllowance / 2)
		if wait := time.Until(responseTime); wait > 0 {
			timer := time.NewTimer(wait)
			defer timer.Stop()
			<-timer.C
		}
		payload, err := browser.Encode(browser.Response{
			Error: &browser.ProtocolError{Code: browser.CodeRequestTimeout},
		})
		if err != nil {
			return
		}
		binary.BigEndian.PutUint32(size[:], uint32(len(payload)))
		_, _ = serverConn.Write(size[:])
		_, _ = serverConn.Write(payload)
	}()
	t.Cleanup(func() {
		_ = trackedConn.Close()
		_ = serverConn.Close()
		<-serverDone
	})
	c := &client{
		sshclient: sshagent.NewClient(trackedConn),
		conn:      trackedConn,
	}
	request := []byte(`{"action":"login.search","params":{}}`)
	started := time.Now()
	reply, err := c.BrowserRequest(request)
	require.NoError(t, err)
	require.Greater(t, time.Since(started), requestTimeout)
	deadlines, _, _ := trackedConn.snapshot()
	require.NotEmpty(t, deadlines)
	require.Greater(t, deadlines[0].Sub(started), requestTimeout)
	response, err := browser.DecodeResponse(reply)
	require.NoError(t, err)
	require.Equal(t, browser.CodeRequestTimeout, response.Error.Code)
}

// TestBrowserRequestClosesOnMalformedAgentResponse rejects invalid JSON from the agent.
func TestBrowserRequestClosesOnMalformedAgentResponse(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		defer serverConn.Close()
		var size [4]byte
		if _, err := io.ReadFull(serverConn, size[:]); err != nil {
			return
		}
		if _, err := io.CopyN(io.Discard, serverConn, int64(binary.BigEndian.Uint32(size[:]))); err != nil {
			return
		}
		response := []byte("not json")
		binary.BigEndian.PutUint32(size[:], uint32(len(response)))
		_, _ = serverConn.Write(size[:])
		_, _ = serverConn.Write(response)
	}()
	t.Cleanup(func() {
		_ = clientConn.Close()
		_ = serverConn.Close()
		<-serverDone
	})
	c := &client{
		sshclient: sshagent.NewClient(clientConn),
		conn:      clientConn,
	}
	_, err := c.BrowserRequest([]byte(`{"action":"login.search","params":{}}`))
	require.Error(t, err)
	_, err = c.Type()
	require.ErrorIs(t, err, ErrConnection, "an invalid agent response must close the client connection")
}

func TestExtensionTimeoutClosesConnectionAndClassifiesConnectionError(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	requestReceived := make(chan struct{})
	serverDone := make(chan struct{})
	go func() {
		defer close(serverDone)
		defer serverConn.Close()
		var size [4]byte
		if _, err := io.ReadFull(serverConn, size[:]); err != nil {
			return
		}
		if _, err := io.CopyN(io.Discard, serverConn, int64(binary.BigEndian.Uint32(size[:]))); err != nil {
			return
		}
		close(requestReceived)
		_, _ = io.Copy(io.Discard, serverConn)
	}()
	t.Cleanup(func() {
		_ = clientConn.Close()
		_ = serverConn.Close()
		<-serverDone
	})
	c := &client{sshclient: sshagent.NewClient(clientConn), conn: clientConn}

	started := time.Now()
	_, err := c.Type()
	elapsed := time.Since(started)
	require.ErrorIs(t, err, ErrConnection)
	require.True(t, IsConnectionError(err))
	require.GreaterOrEqual(t, elapsed, requestTimeout-time.Second)
	require.Less(t, elapsed, requestTimeout+time.Second)
	select {
	case <-requestReceived:
	default:
		t.Fatal("the unresponsive agent did not receive the request")
	}
	select {
	case <-serverDone:
	case <-time.After(time.Second):
		t.Fatal("the timed out request did not close the connection")
	}
}

// TestExtensionClearsDeadlineBetweenConcurrentHealthyRequests keeps later calls usable.
func TestExtensionClearsDeadlineBetweenConcurrentHealthyRequests(t *testing.T) {
	server := NewGUI(GUICallbacks{})
	serverConn, clientSide := net.Pipe()
	trackedConn := &deadlineTrackingConn{Conn: clientSide}
	serverDone := make(chan struct{})
	go func() {
		server.serveConn(serverConn)
		close(serverDone)
	}()
	t.Cleanup(func() {
		_ = trackedConn.Close()
		<-serverDone
	})
	c := &client{sshclient: sshagent.NewClient(trackedConn), conn: trackedConn}

	results := make(chan error, 2)
	go func() {
		_, err := c.Type()
		results <- err
	}()
	go func() {
		_, err := c.Sessions()
		results <- err
	}()
	for range 2 {
		require.NoError(t, <-results)
	}

	deadlines, overlapped, active := trackedConn.snapshot()
	require.Len(t, deadlines, 4)
	require.False(t, overlapped, "request deadlines must not overlap")
	require.False(t, active, "successful requests must clear their deadlines")
	for index, deadline := range deadlines {
		if index%2 == 0 {
			require.False(t, deadline.IsZero(), "each request must set a deadline")
			remaining := time.Until(deadline)
			require.Greater(t, remaining, requestTimeout-time.Second)
			require.LessOrEqual(t, remaining, requestTimeout)
			continue
		}
		require.True(t, deadline.IsZero(), "each successful request must clear its deadline")
	}
}

type deadlineTrackingConn struct {
	net.Conn
	mu         sync.Mutex
	deadlines  []time.Time
	active     bool
	overlapped bool
}

func (c *deadlineTrackingConn) SetDeadline(deadline time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if deadline.IsZero() {
		c.active = false
	} else {
		if c.active {
			c.overlapped = true
		}
		c.active = true
	}
	c.deadlines = append(c.deadlines, deadline)
	return c.Conn.SetDeadline(deadline)
}

func (c *deadlineTrackingConn) snapshot() ([]time.Time, bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]time.Time(nil), c.deadlines...), c.overlapped, c.active
}
