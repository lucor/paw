// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

//go:build (!linux && !darwin && !windows && !freebsd) || android || ios

package agent

import "net"

func identifyRequester(net.Conn) Requester {
	return Requester{}
}
