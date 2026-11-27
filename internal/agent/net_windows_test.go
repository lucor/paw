// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build windows

package agent

import (
	"errors"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/windows"
)

func TestNamedPipeUsesCurrentUserACL(t *testing.T) {
	path := fmt.Sprintf(`\\.\pipe\paw-security-test-%d`, windows.GetCurrentProcessId())
	listener, err := listen(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	accepted := make(chan net.Conn, 1)
	acceptErrors := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			acceptErrors <- err
			return
		}
		accepted <- conn
	}()

	name, err := windows.UTF16PtrFromString(path)
	require.NoError(t, err)
	deadline := time.Now().Add(5 * time.Second)
	var handle windows.Handle
	for time.Now().Before(deadline) {
		handle, err = windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) && !errors.Is(err, windows.ERROR_PIPE_BUSY) {
			require.NoError(t, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	require.NoError(t, err)
	t.Cleanup(func() { _ = windows.CloseHandle(handle) })

	descriptor, err := windows.GetSecurityInfo(handle, windows.SE_KERNEL_OBJECT, windows.DACL_SECURITY_INFORMATION)
	require.NoError(t, err)
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	require.NoError(t, err)
	require.Equal(t, fmt.Sprintf("D:P(A;;GA;;;%s)", user.User.Sid.String()), descriptor.String())

	select {
	case conn := <-accepted:
		_ = conn.Close()
	case err := <-acceptErrors:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("listener did not accept the security inspection connection")
	}
}

func TestNamedPipeDialExposesHandleAndVerifiesOwner(t *testing.T) {
	path := fmt.Sprintf(`\\.\pipe\paw-owner-test-%d`, windows.GetCurrentProcessId())
	listener, err := listen(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	accepted := make(chan net.Conn, 1)
	acceptErrors := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			acceptErrors <- err
			return
		}
		accepted <- conn
	}()

	conn, err := dialWithTimeout(path, 5*time.Second)
	require.NoError(t, err)
	defer conn.Close()
	pipeHandle, ok := conn.(interface{ Fd() uintptr })
	require.True(t, ok, "go-winio pipe connection must expose Fd")
	descriptor, err := windows.GetSecurityInfo(windows.Handle(pipeHandle.Fd()), windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	require.NoError(t, err)
	ownerSID, _, err := descriptor.Owner()
	require.NoError(t, err)
	require.NotNil(t, ownerSID)
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	require.NoError(t, err)
	require.True(t, ownerSID.Equals(user.User.Sid))

	select {
	case serverConn := <-accepted:
		_ = serverConn.Close()
	case err := <-acceptErrors:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("listener did not accept the ownership-check connection")
	}
}

func TestNamedPipeOwnerMismatchClosesConnection(t *testing.T) {
	path := fmt.Sprintf(`\\.\pipe\paw-owner-mismatch-test-%d`, windows.GetCurrentProcessId())
	listener, err := listen(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	accepted := make(chan net.Conn, 1)
	acceptErrors := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			acceptErrors <- err
			return
		}
		accepted <- conn
	}()

	timeout := 5 * time.Second
	conn, err := winio.DialPipe(path, &timeout)
	require.NoError(t, err)
	wrongSID, err := windows.StringToSid("S-1-0-0")
	require.NoError(t, err)
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	require.NoError(t, err)
	require.False(t, wrongSID.Equals(user.User.Sid))
	require.ErrorContains(t, validateNamedPipeOwner(conn, wrongSID), "does not match current user")
	_, err = conn.Write([]byte("must not reach the agent"))
	require.Error(t, err)

	select {
	case serverConn := <-accepted:
		_ = serverConn.Close()
	case err := <-acceptErrors:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("listener did not accept the owner-mismatch connection")
	}
}

func TestNamedPipeBindingIsExclusiveAndCloseUnblocksAccept(t *testing.T) {
	path := fmt.Sprintf(`\\.\pipe\paw-listener-test-%d`, windows.GetCurrentProcessId())
	listener, err := listen(path)
	require.NoError(t, err)
	_, err = listen(path)
	require.Error(t, err)

	accepted := make(chan error, 1)
	go func() {
		_, err := listener.Accept()
		accepted <- err
	}()

	require.NoError(t, listener.Close())
	select {
	case err := <-accepted:
		require.ErrorIs(t, err, net.ErrClosed)
	case <-time.After(5 * time.Second):
		t.Fatal("closing the listener did not unblock Accept")
	}

	restarted, err := listen(path)
	require.NoError(t, err)
	require.NoError(t, restarted.Close())
}

func TestNamedPipeDialAndAcceptExchangeData(t *testing.T) {
	path := fmt.Sprintf(`\\.\pipe\paw-roundtrip-test-%d`, windows.GetCurrentProcessId())
	listener, err := listen(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })

	accepted := make(chan net.Conn, 1)
	acceptErrors := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			acceptErrors <- err
			return
		}
		accepted <- conn
	}()

	client, err := dialWithTimeout(path, 5*time.Second)
	require.NoError(t, err)
	defer client.Close()
	var server net.Conn
	select {
	case server = <-accepted:
	case err := <-acceptErrors:
		require.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("listener did not accept the client connection")
	}
	defer server.Close()

	_, err = client.Write([]byte("ping"))
	require.NoError(t, err)
	message := make([]byte, 4)
	_, err = io.ReadFull(server, message)
	require.NoError(t, err)
	require.Equal(t, "ping", string(message))
}
