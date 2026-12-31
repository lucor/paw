// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

import (
	"encoding/binary"
	"net"
	"unsafe"

	"golang.org/x/sys/unix"
)

func identifyRequester(conn net.Conn) Requester {
	var requester Requester
	withPeerSocket(conn, func(fd int) {
		// x/sys's Xucred leaves the trailing union unnamed and does not
		// expose the returned length. A 32-bit process can receive either
		// layout, depending on the kernel's FreeBSD32 compatibility code.
		var cred [88]byte
		size := uint32(len(cred))
		_, _, errno := unix.Syscall6(unix.SYS_GETSOCKOPT, uintptr(fd),
			unix.SOL_LOCAL, unix.LOCAL_PEERCRED, uintptr(unsafe.Pointer(&cred[0])),
			uintptr(unsafe.Pointer(&size)), 0)
		if errno == 0 && size <= uint32(len(cred)) {
			requester.PID = freeBSDPeerPID(cred[:size])
		}
	})
	if requester.PID > 0 {
		requester.Path, _ = unix.SysctlArgs("kern.proc.pathname", requester.PID)
	}
	return requester
}

func freeBSDPeerPID(cred []byte) int {
	// The first 76 bytes end at cr_groups. The final union is pointer
	// aligned, but its cr_pid member is always a native-endian int32.
	var offset int
	switch len(cred) {
	case 80:
		offset = 76
	case 88:
		offset = 80
	default:
		return 0
	}
	const xucredVersion = 0
	if binary.NativeEndian.Uint32(cred[:4]) != xucredVersion {
		return 0
	}
	pid := int32(binary.NativeEndian.Uint32(cred[offset : offset+4]))
	return max(0, int(pid))
}
