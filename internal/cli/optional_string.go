// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import "github.com/urfave/cli/v3"

// optionalStringFlag preserves whether a string flag was explicitly supplied.
// The pointer distinguishes an omitted flag from an explicit empty value.
func optionalStringFlag(command *cli.Command, name string) *string {
	if !command.IsSet(name) {
		return nil
	}
	value := command.String(name)
	return &value
}
