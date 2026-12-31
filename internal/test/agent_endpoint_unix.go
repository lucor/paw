// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build !windows

package test

import "net"

// ListenAgentEndpoint listens on a platform-appropriate local agent endpoint.
func ListenAgentEndpoint(path string) (net.Listener, error) {
	return net.Listen("unix", path)
}
