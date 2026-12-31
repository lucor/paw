// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build windows

package test

import (
	"fmt"
	"net"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

// ListenAgentEndpoint listens on a platform-appropriate local agent endpoint.
func ListenAgentEndpoint(path string) (net.Listener, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("get current user SID: %w", err)
	}
	userSID := user.User.Sid.String()
	securityDescriptor := fmt.Sprintf("O:%sD:P(A;;GA;;;%s)", userSID, userSID)
	return winio.ListenPipe(path, &winio.PipeConfig{SecurityDescriptor: securityDescriptor})
}
