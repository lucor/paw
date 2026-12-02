// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"strings"
	"testing"

	fynetest "fyne.io/fyne/v2/test"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
)

func TestPasswordFieldClearsStrengthBeyondEstimatorLimit(t *testing.T) {
	fynetest.NewTempApp(t)
	field := NewPasswordField(false)
	fynetest.NewTempWindow(t, field)
	field.Entry.SetText("this password can be estimated")
	require.True(t, field.strength.Visible())

	password := strings.Repeat("x", 257)
	field.Entry.SetText(password)

	require.Equal(t, password, field.Entry.Text)
	require.False(t, field.strength.Visible())
	require.Empty(t, field.strength.label.Text)
}

func TestPasswordEditorSavesPasswordBeyondEstimatorLimit(t *testing.T) {
	fynetest.NewTempApp(t)
	editor, err := NewPasswordEditor(passwordEditorFixture(t), false, false)
	require.NoError(t, err)
	password := strings.Repeat("x", 257)
	editor.Password.Entry.SetText(password)
	require.False(t, editor.Password.strength.Visible())

	updated, err := editor.UpdatedItem()
	require.NoError(t, err)
	credentials, err := model.DecodeCredentials(updated.Credentials)
	require.NoError(t, err)
	require.Equal(t, password, credentials.BasicAuth.Password.Value)
}
