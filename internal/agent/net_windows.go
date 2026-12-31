// SPDX-FileCopyrightText: 2024-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build windows

package agent

import (
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

// dialWithTimeout dials the named pipe with a timeout.
func dialWithTimeout(socketPath string, timeout time.Duration) (net.Conn, error) {
	conn, err := winio.DialPipe(socketPath, &timeout)
	if err != nil {
		return nil, err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("get current user SID: %w", err)
	}
	if err := validateNamedPipeOwner(conn, user.User.Sid); err != nil {
		return nil, err
	}
	return conn, nil
}

// validateNamedPipeOwner checks the connected pipe owner and closes invalid connections.
func validateNamedPipeOwner(conn net.Conn, expectedSID *windows.SID) error {
	pipeHandle, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		_ = conn.Close()
		return errors.New("named pipe connection does not expose its handle")
	}
	ownerDescriptor, err := windows.GetSecurityInfo(windows.Handle(pipeHandle.Fd()), windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("get named pipe owner: %w", err)
	}
	ownerSID, _, err := ownerDescriptor.Owner()
	if err != nil {
		_ = conn.Close()
		return fmt.Errorf("read named pipe owner: %w", err)
	}
	if ownerSID == nil || !ownerSID.Equals(expectedSID) {
		_ = conn.Close()
		return errors.New("named pipe owner does not match current user")
	}
	return nil
}

// listen listens on a current-user-only named pipe that rejects remote clients.
func listen(socketPath string) (net.Listener, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("get current user SID: %w", err)
	}
	userSID := user.User.Sid.String()
	// Set the owner explicitly so elevated tokens create pipes owned by the user SID.
	securityDescriptor := fmt.Sprintf("O:%sD:P(A;;GA;;;%s)", userSID, userSID)
	return winio.ListenPipe(socketPath, &winio.PipeConfig{
		SecurityDescriptor: securityDescriptor,
	})
}
