// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package test

import (
	"os"

	"go.lucor.dev/paw/internal/paw"
)

// ProcessEnv isolates the child process's Paw data and home directory.
// exec.Cmd uses the last value for each key, so tests can append overrides.
func ProcessEnv(home string) []string {
	return append(os.Environ(), paw.ENV_HOME+"="+home, "HOME="+home)
}
