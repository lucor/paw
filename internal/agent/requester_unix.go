// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build (linux && !android) || (darwin && !ios) || freebsd

package agent

import (
	"net"
	"syscall"
)

// withPeerSocket keeps the descriptor valid during the kernel credential query.
func withPeerSocket(conn net.Conn, query func(int)) {
	socket, ok := conn.(syscall.Conn)
	if !ok {
		return
	}
	raw, err := socket.SyscallConn()
	if err != nil {
		return
	}
	_ = raw.Control(func(fd uintptr) { query(int(fd)) })
}
