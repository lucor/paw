// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"encoding/base32"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
)

func TestUnlockVaultWrapsDetailedStorageErrors(t *testing.T) {
	fynetest.NewTempApp(t)
	view := NewUnlockVault(model.VaultInfo{
		ID:   "AAAAAAAAAAAAAAAAAAAAAA",
		Name: "Personal",
	}, nil, UnlockVaultOptions{})
	window := fynetest.NewTempWindow(t, view)
	window.Resize(fyne.NewSize(360, 640))
	window.Show()
	message := "could not migrate vault item storage: verify legacy Item: Item version StateHash mismatch"
	view.showError(errors.New(message))
	require.Equal(t, message, view.message.Text)
	require.Equal(t, fyne.TextWrapWord, view.message.Wrapping)
	require.Less(t, view.message.Size().Width, window.Canvas().Size().Width)
	require.Greater(t, view.message.MinSize().Height, view.password.MinSize().Height)
}

func TestUnlockVaultViewReportsPasswordErrorAndAllowsRetry(t *testing.T) {
	app := fynetest.NewApp()
	t.Cleanup(app.Quit)
	window := app.NewWindow("Unlock")
	t.Cleanup(window.Close)

	view := NewUnlockVault(model.VaultInfo{
		ID:   "personal",
		Name: "Personal",
	}, nil, UnlockVaultOptions{
		AddVault:      func() {},
		ChooseAnother: func() {},
	})
	window.SetContent(view)
	window.Resize(fyne.NewSize(440, 650))
	window.Show()

	var password *widget.Entry
	var unlock *widget.Button
	var chooseAnother *widget.Button
	foundHeading := false
	foundPasswordLabel := false
	for _, object := range fynetest.LaidOutObjects(view) {
		switch control := object.(type) {
		case *widget.Entry:
			if control.Password {
				password = control
			}
		case *widget.Button:
			if control.Text == "Unlock" {
				unlock = control
			}
			if control.Text == "Choose another vault" {
				chooseAnother = control
			}
		case *widget.Label:
			if control.Text == "Master password" {
				foundPasswordLabel = true
			}
			if control.Text == "Unlock Personal" {
				foundHeading = true
				require.Equal(t, fyne.TextAlignCenter, control.Alignment)
			}
		}
	}
	require.NotNil(t, password)
	require.True(t, foundHeading)
	require.True(t, foundPasswordLabel)
	require.Empty(t, password.PlaceHolder)
	require.NotNil(t, password.ActionItem)
	require.NotNil(t, unlock)
	require.True(t, unlock.Disabled())

	password.SetText("wrong password")
	view.showIncorrectPassword()
	require.Equal(t, "wrong password", password.Text, "preserve the entered password after an error")
	require.False(t, view.activity.Visible(), "hide the activity indicator after an error")
	require.Nil(t, window.Canvas().Overlays().Top(), "unlock feedback stays in the view")
	require.Equal(t, incorrectMasterPasswordMessage, view.passwordError.Text)
	require.True(t, view.passwordError.Visible())
	require.Equal(t, widget.DangerImportance, view.passwordError.Importance)
	require.True(t, password.Password, "the password remains masked")
	require.EqualError(t, password.Validate(), incorrectMasterPasswordMessage, "the Entry keeps its native validation state")
	require.False(t, unlock.Disabled(), "retry remains enabled with the preserved password")
	require.NotNil(t, chooseAnother)
	require.False(t, chooseAnother.Disabled(), "Choose another vault remains available")
	fynetest.LaidOutObjects(window.Content())
	passwordTop := app.Driver().AbsolutePositionForObject(password).Y
	errorTop := app.Driver().AbsolutePositionForObject(view.passwordError).Y
	unlockTop := app.Driver().AbsolutePositionForObject(unlock).Y
	require.GreaterOrEqual(t, errorTop, passwordTop+password.Size().Height)
	require.Greater(t, unlockTop, errorTop)
	require.Same(t, password, window.Canvas().Focused(), "focus returns to the password field")

	password.SetText("correct password")
	require.False(t, view.passwordError.Visible(), "editing the password clears the error")
	require.NoError(t, password.Validate())
}

func TestUnlockVaultChooseAnotherClearsPassword(t *testing.T) {
	fynetest.NewTempApp(t)
	chosen := false
	view := NewUnlockVault(model.VaultInfo{
		ID:   "personal",
		Name: "Personal",
	}, nil, UnlockVaultOptions{
		ChooseAnother: func() { chosen = true },
	})
	window := fynetest.NewTempWindow(t, view)
	window.Show()
	view.password.SetText("previous vault password")

	var chooseAnother *widget.Button
	for _, object := range fynetest.LaidOutObjects(view) {
		if button, ok := object.(*widget.Button); ok && button.Text == "Choose another vault" {
			chooseAnother = button
			break
		}
	}
	require.NotNil(t, chooseAnother)
	fynetest.Tap(chooseAnother)
	require.True(t, chosen)
	require.Empty(t, view.password.Text, "leaving for the vault selector clears the previous password")
}

func TestUnlockVaultUnrelatedFailureDoesNotShowIncorrectPassword(t *testing.T) {
	fynetest.NewTempApp(t)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, store.Close())
	view := NewUnlockVault(model.VaultInfo{
		ID:   "AAAAAAAAAAAAAAAAAAAAAA",
		Name: "Personal",
	}, store, UnlockVaultOptions{})
	window := fynetest.NewTempWindow(t, view)
	window.Show()
	view.password.SetText("master password")
	fynetest.Tap(view.button)
	waitForUnlock(t, view)
	require.True(t, view.message.Visible())
	require.NotEmpty(t, view.message.Text)
	require.False(t, view.passwordError.Visible())
	require.Empty(t, view.password.Text, "unrelated failures keep the existing clear-on-error behavior")
}

func TestUnlockVaultShowsUnsupportedLegacyIdentityError(t *testing.T) {
	fynetest.NewTempApp(t)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	id := "AAAAAAAAAAAAAAAAAAAAAA"
	directory := strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(make([]byte, 16)))
	vaultRoot := filepath.Join(store.Root(), "storage", directory)
	require.NoError(t, os.MkdirAll(vaultRoot, 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(vaultRoot, "key.age"), []byte("legacy"), 0o600))
	view := NewUnlockVault(model.VaultInfo{
		ID:   id,
		Name: "Personal",
	}, store, UnlockVaultOptions{})
	view.password.SetText("password")

	var status string
	fyne.DoAndWait(func() {
		view.unlock()
		status = view.message.Text
	})
	require.Equal(t, "Unlocking vault…", status)
	waitForUnlock(t, view)
	require.Contains(t, view.message.Text, "Paw v0.34.0")
}

func waitForUnlock(t *testing.T, view *UnlockVault) {
	t.Helper()
	select {
	case <-view.unlockDone:
	case <-time.After(15 * time.Second):
		t.Fatal("unlock UI update did not complete")
	}
}

func TestUnlockVaultContentStaysAboveViewportCenter(t *testing.T) {
	fynetest.NewTempApp(t)
	window := fynetest.NewTempWindow(t, nil)
	window.Resize(fyne.NewSize(440, 800))
	view := NewUnlockVault(model.VaultInfo{
		ID:   "personal",
		Name: "Personal",
	}, nil, UnlockVaultOptions{
		Back: func() {},
	})
	window.SetContent(view)
	window.Show()

	var unlock *widget.Button
	for _, object := range fynetest.LaidOutObjects(view) {
		if button, ok := object.(*widget.Button); ok && button.Text == "Unlock" {
			unlock = button
			break
		}
	}
	require.NotNil(t, unlock)

	position := fyne.CurrentApp().Driver().AbsolutePositionForObject(unlock)
	require.Less(t, position.Y+unlock.Size().Height/2, window.Canvas().Size().Height/2,
		"the unlock form should stay in the upper portion of a tall window")
}

func unlockViewText(t *testing.T, view fyne.CanvasObject) string {
	t.Helper()
	var text []string
	for _, object := range fynetest.LaidOutObjects(view) {
		if label, ok := object.(*widget.Label); ok && label.Text != "" {
			text = append(text, label.Text)
		}
	}
	return strings.Join(text, "\n")
}
