// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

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
	"go.lucor.dev/paw/internal/model"
	sshagent "golang.org/x/crypto/ssh/agent"
)

// TestAuthorizeBrowserRejectsSearchResult prevents an unrelated response from granting consent.
func TestAuthorizeBrowserRejectsSearchResult(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	done := make(chan struct{})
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
		payload, err := browser.EncodeSearch(browser.SearchResult{Logins: []browser.Login{}, Theme: model.DefaultTheme})
		if err != nil {
			return
		}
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
	c := &client{sshclient: sshagent.NewClient(clientConn), conn: clientConn}
	require.ErrorContains(t, c.AuthorizeBrowser(), "invalid browser authorization response")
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
