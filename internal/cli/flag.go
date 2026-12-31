// SPDX-FileCopyrightText: 2022-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	urfave "github.com/urfave/cli/v3"

	"go.lucor.dev/paw/internal/paw"
)

// sessionFlag defines the option for selecting an existing agent session.
func sessionFlag() urfave.Flag {
	return &urfave.StringFlag{
		Name:        "session",
		HideDefault: true,
		Usage:       "Session ID to use instead of prompting for the vault password",
		Sources:     urfave.EnvVars(paw.ENV_SESSION),
	}
}
