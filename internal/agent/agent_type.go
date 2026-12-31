// SPDX-FileCopyrightText: 2023-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

const (
	// TypeExtension identifies the Paw agent type request.
	TypeExtension = "type@paw"
)

// processTypeRequest returns the agent mode. The SSH agent server maps extension
// errors to a generic protocol failure, so this request has no failure path.
func (a *Agent) processTypeRequest(contents []byte) ([]byte, error) {
	return []byte(a.t), nil
}
