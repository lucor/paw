// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package widget

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/test"
)

func TestPasswordRevealerMasksByRune(t *testing.T) {
	test.NewTempApp(t)
	password := "\u00e9\U0001f600\u4e2d"
	revealer := NewPasswordRevealer(password).(*passwordRevealer)
	require.Equal(t, "***", revealer.obfuscated)
	revealer.reveal()
	require.Equal(t, password, revealer.label.Text)
	revealer.reveal()
	require.Equal(t, "***", revealer.label.Text)
	require.Equal(t, password, revealer.password)
}
