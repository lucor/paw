// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

// Requester holds informational metadata about the SSH socket or pipe peer.
// The zero value means unknown. A known PID may have no accessible executable.
// Take the snapshot before serving requests to limit PID reuse. A peer can
// change executables or share its connection after the snapshot.
type Requester struct {
	PID  int
	Path string
}
