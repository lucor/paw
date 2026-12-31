// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build !ios

package agent

import (
	"net"

	"github.com/ebitengine/purego"
	"golang.org/x/sys/unix"
)

func identifyRequester(conn net.Conn) Requester {
	var requester Requester
	withPeerSocket(conn, func(fd int) {
		pid, err := unix.GetsockoptInt(fd, unix.SOL_LOCAL, unix.LOCAL_PEERPID)
		if err == nil && pid > 0 {
			requester.PID = pid
		}
	})
	if requester.PID == 0 {
		return requester
	}

	// Compare process start times around the path lookup to discard a
	// result if the numeric PID was reused during identification.
	before, err := unix.SysctlKinfoProc("kern.proc.pid", requester.PID)
	if err != nil {
		return requester
	}
	path := darwinProcessPath(requester.PID)
	if path == "" {
		return requester
	}
	after, err := unix.SysctlKinfoProc("kern.proc.pid", requester.PID)
	if err != nil || before.Proc.P_starttime != after.Proc.P_starttime {
		return requester
	}
	requester.Path = path
	return requester
}

// proc_pidpath provides the actual executable path, unlike kern.procargs2,
// which also exposes arguments and environment variables.
func darwinProcessPath(pid int) string {
	lib, err := purego.Dlopen("/usr/lib/libproc.dylib", purego.RTLD_LAZY|purego.RTLD_LOCAL)
	if err != nil {
		return ""
	}
	defer purego.Dlclose(lib)
	symbol, err := purego.Dlsym(lib, "proc_pidpath")
	if err != nil {
		return ""
	}
	var procPIDPath func(int32, *byte, uint32) int32
	purego.RegisterFunc(&procPIDPath, symbol)
	const procPIDPathMaxSize = 4096 // PROC_PIDPATHINFO_MAXSIZE in sys/proc_info.h.
	var path [procPIDPathMaxSize]byte
	n := procPIDPath(int32(pid), &path[0], uint32(len(path)))
	if n <= 0 || n >= int32(len(path)) {
		return ""
	}
	return string(path[:n])
}
