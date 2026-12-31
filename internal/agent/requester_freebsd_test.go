// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFreeBSDPeerPIDLayouts(t *testing.T) {
	const pid = 12345
	cred32 := make([]byte, 80)
	binary.NativeEndian.PutUint32(cred32[76:], pid)
	require.Equal(t, pid, freeBSDPeerPID(cred32))

	cred64 := make([]byte, 88)
	binary.NativeEndian.PutUint32(cred64[76:], 99) // Alignment padding.
	binary.NativeEndian.PutUint32(cred64[80:], pid)
	binary.NativeEndian.PutUint32(cred64[84:], 42) // Remaining union bytes.
	require.Equal(t, pid, freeBSDPeerPID(cred64))
	require.Zero(t, freeBSDPeerPID(cred64[:84]))

	binary.NativeEndian.PutUint32(cred64[:4], 1)
	require.Zero(t, freeBSDPeerPID(cred64))
	binary.NativeEndian.PutUint32(cred32[76:], ^uint32(0))
	require.Zero(t, freeBSDPeerPID(cred32))
}
