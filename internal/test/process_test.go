// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package test

import (
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/paw"
)

// TestProcessEnv checks that child settings override inherited paths without affecting the parent.
func TestProcessEnv(t *testing.T) {
	parent := TempDir(t)
	child := TempDir(t)
	t.Setenv("HOME", parent)
	t.Setenv(paw.ENV_HOME, parent)
	cmd := exec.Command(os.Args[0])
	cmd.Env = ProcessEnv(child)
	env := cmd.Environ()
	for _, key := range []string{"HOME", paw.ENV_HOME} {
		require.Contains(t, env, key+"="+child)
		require.NotContains(t, env, key+"="+parent)
		require.Equal(t, parent, os.Getenv(key))
	}
}
