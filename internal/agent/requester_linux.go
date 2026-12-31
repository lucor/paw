// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build !android

package agent

import (
	"net"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

func identifyRequester(conn net.Conn) Requester {
	var requester Requester
	pidfd := -1
	var pidfdErr error
	withPeerSocket(conn, func(fd int) {
		cred, err := unix.GetsockoptUcred(fd, unix.SOL_SOCKET, unix.SO_PEERCRED)
		if err != nil || cred.Pid <= 0 {
			return
		}
		requester.PID = int(cred.Pid)
		// Linux 6.5+ can return a descriptor for the actual socket peer,
		// even if its numeric PID has since been reused.
		peer, err := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_PEERPIDFD)
		if err == nil {
			pidfd = peer
		}
		pidfdErr = err
	})
	if requester.PID == 0 {
		return requester
	}
	if pidfd >= 0 {
		defer unix.Close(pidfd)
		if !peerAlive(pidfd) {
			return requester
		}
	} else if pidfdErr != unix.ENOPROTOOPT {
		return requester
	}

	// The socket PID is relative to Paw's namespace. A procfs mounted
	// for a different namespace can resolve that number to another process.
	if self, err := os.Readlink("/proc/self"); err != nil || self != strconv.Itoa(os.Getpid()) {
		return requester
	}
	// Opening the proc directory anchors the lookup to one process rather
	// than resolving the numeric PID again after a possible exit. Older
	// kernels can still reuse the PID before this open.
	dir, err := unix.Open("/proc/"+strconv.Itoa(requester.PID), unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return requester
	}
	defer unix.Close(dir)
	var path [4096]byte
	n, err := unix.Readlinkat(dir, "exe", path[:])
	if pidfd >= 0 && !peerAlive(pidfd) {
		return requester
	}
	if err == nil && n > 0 && n < len(path) {
		requester.Path = string(path[:n])
	}
	return requester
}

// A readable peer pidfd means the original process has exited.
func peerAlive(fd int) bool {
	peer := unix.PollFd{
		Fd:     int32(fd),
		Events: unix.POLLIN,
	}
	n, err := unix.Poll([]unix.PollFd{peer}, 0)
	return err == nil && n == 0
}
