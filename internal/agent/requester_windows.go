// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

import (
	"net"

	"github.com/Microsoft/go-winio/pkg/process"
	"golang.org/x/sys/windows"
)

func identifyRequester(conn net.Conn) Requester {
	pipe, ok := conn.(interface{ Fd() uintptr })
	if !ok {
		return Requester{}
	}
	var observed windows.Filetime
	windows.GetSystemTimePreciseAsFileTime(&observed)
	var pid uint32
	if err := windows.GetNamedPipeClientProcessId(windows.Handle(pipe.Fd()), &pid); err != nil || pid == 0 {
		return Requester{}
	}
	requester := Requester{PID: int(pid)}

	// Use a single process handle for the entire lookup. No process memory
	// access or elevated rights are needed.
	handle, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return requester
	}
	defer windows.CloseHandle(handle)
	var created, exited, kernel, user windows.Filetime
	// A process created after the pipe PID query began may have reused
	// that PID before OpenProcess obtained the handle.
	if err := windows.GetProcessTimes(handle, &created, &exited, &kernel, &user); err != nil ||
		created.Nanoseconds() > observed.Nanoseconds() {
		return requester
	}
	path, err := process.QueryFullProcessImageName(handle, process.ImageNameFormatWin32Path)
	if err != nil {
		return requester
	}
	// GetProcessTimes leaves the exit time undefined for a live process.
	// A zero-time wait checks liveness on the same handle.
	if status, err := windows.WaitForSingleObject(handle, 0); err == nil && status == uint32(windows.WAIT_TIMEOUT) {
		requester.Path = path
	}
	return requester
}
