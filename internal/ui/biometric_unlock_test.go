// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"errors"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
)

// biometricUnlockAction is the visible fallback authentication button.
const biometricUnlockAction = "Unlock with biometrics"

// biometricUnlockFixture starts Paw through its GUI entry point with real vault files.
func biometricUnlockFixture(t *testing.T, f *fakeBiometrics, enrolled, multiple bool) (fyne.Window, *storage.FileStorage, string) {
	t.Helper()
	f.allowOpen = true
	driver := &biometricTestApp{
		App:     test.NewSerializedTempApp(t),
		service: f,
	}
	fyne.SetCurrentApp(driver)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVaultWithPassword(t, store, "Personal", "test password")
	id := vault.Accounts[0].ID
	if multiple {
		test.CreateVaultWithPassword(t, store, "Work", "work password")
	}
	if enrolled {
		require.NoError(t, store.SaveBiometricIdentity(id, paw.BiometricIdentity{
			KeyID:      "local-test-key",
			Ciphertext: []byte("sealed identity"),
		}))
	}
	if f.plaintext == "" {
		f.plaintext = vault.Key().String()
	}
	window := test.NewTempWindow(t, nil)
	fyne.DoAndWait(func() {
		window.Resize(fyne.NewSize(440, 650))
		content, _ := MakeApp(store, window)
		window.SetContent(content)
		window.Show()
	})
	enterUnlockForeground()
	return window, store, id
}

// enterUnlockForeground delivers the normal foreground event in the Fyne test app.
func enterUnlockForeground() {
	fyne.CurrentApp().Lifecycle().(interface{ OnEnteredForeground() func() }).OnEnteredForeground()()
}

// exitUnlockForeground delivers the normal background event in the Fyne test app.
func exitUnlockForeground() {
	fyne.CurrentApp().Lifecycle().(interface{ OnExitedForeground() func() }).OnExitedForeground()()
}

// waitForVaultAuthentication waits until the current unlock operation publishes its result.
func waitForVaultAuthentication(t *testing.T, window fyne.Window) {
	t.Helper()
	require.Eventually(t, func() bool {
		var idle bool
		fyne.DoAndWait(func() {
			view, _ := window.Content().(*container.Scroll).Content.(*UnlockVault)
			idle = view == nil || view.cancelUnlock == nil
		})
		return idle
	}, 5*time.Second, 10*time.Millisecond)
}

// biometricUnlockControls reads effective visibility through the form and its children.
func biometricUnlockControls(window fyne.Window) (bool, *widget.Button) {
	var form bool
	var biometric *widget.Button
	fyne.DoAndWait(func() {
		view, _ := window.Content().(*container.Scroll).Content.(*UnlockVault)
		form = view != nil && view.form.Visible()
		if form && view.biometricButton.Visible() && view.biometricButton.Text == biometricUnlockAction {
			biometric = view.biometricButton
		}
	})
	return form, biometric
}

// submitVaultPassword submits the visible password entry through the standard Unlock control.
func submitVaultPassword(t *testing.T, window fyne.Window, password string) {
	t.Helper()
	fyne.DoAndWait(func() {
		view := window.Content().(*container.Scroll).Content.(*UnlockVault)
		entry, button := unlockControls(t, view)
		entry.SetText(password)
		test.Tap(button)
	})
	waitForVaultAuthentication(t, window)
}

// requireVaultOpen checks that normal activation reached the vault view.
func requireVaultOpen(t *testing.T, window fyne.Window, store *storage.FileStorage, id string) {
	t.Helper()
	var title string
	fyne.DoAndWait(func() { title = window.Title() })
	require.Equal(t, "Personal - Paw", title)
	require.NotNil(t, uiIconButton(t, test.WindowContent(t, window), "Vault actions"))
	settings, err := store.LoadSettings()
	require.NoError(t, err)
	require.Equal(t, id, settings.LastVaultID)
}

// TestBiometricStartupUnlock exercises startup, activation, locking and a subsequent biometric unlock.
func TestBiometricStartupUnlock(t *testing.T) {
	f := &fakeBiometrics{}
	f.pause()
	window, store, id := biometricUnlockFixture(t, f, true, false)
	f.waitStart(t)
	form, action := biometricUnlockControls(window)
	close(f.resume)
	waitForVaultAuthentication(t, window)
	require.False(t, form)
	require.Nil(t, action)
	requireVaultOpen(t, window, store, id)
	require.Equal(t, []string{"local-test-key"}, f.opened)
	require.Equal(t, []byte("sealed identity"), f.openedCiphertext)
	require.NotEmpty(t, f.openBuffer)
	require.Equal(t, make([]byte, len(f.openBuffer)), f.openBuffer)

	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Vault actions"))
	test.TapMenuItem(t, window, "Lock vault")
	waitForVaultAuthentication(t, window)
	enterUnlockForeground()
	require.Contains(t, test.WindowText(t, window), "Master password")
	require.Len(t, f.opened, 1)
	fyne.DoAndWait(func() { f.started = nil })
	form, action = biometricUnlockControls(window)
	require.True(t, form)
	test.TapUI(t, action)
	waitForVaultAuthentication(t, window)
	requireVaultOpen(t, window, store, id)
	require.Equal(t, []string{"local-test-key", "local-test-key"}, f.opened)
}

// startupBiometricRequest captures the unlock view while its native request is paused.
func startupBiometricRequest(window fyne.Window) *UnlockVault {
	var view *UnlockVault
	fyne.DoAndWait(func() { view = window.Content().(*container.Scroll).Content.(*UnlockVault) })
	return view
}

// TestBiometricAutoLock prompts on foreground entry for either way of detecting expiry.
func TestBiometricAutoLock(t *testing.T) {
	cases := []struct {
		name       string
		timerFires bool
		openErr    error
	}{
		{name: "timer fires in background", timerFires: true},
		{name: "foreground detects timeout"},
		{name: "cancelled prompt", timerFires: true, openErr: fyne.ErrBiometricsCanceled},
		{name: "failed prompt", openErr: errors.New("native failure")},
	}
	for _, tc := range cases {
		// exerciseAutoLock runs the registered lifecycle hooks against a controlled clock.
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeBiometrics{}
			f.pause()
			window, store, id := biometricUnlockFixture(t, f, true, false)
			f.waitStart(t)
			a := startupBiometricRequest(window).app
			close(f.resume)
			waitForVaultAuthentication(t, window)
			requireVaultOpen(t, window, store, id)

			now := time.Now()
			fyne.DoAndWait(func() {
				a.autoLock.now = func() time.Time { return now }
				a.configureAutoLock(model.AutoLockOneMinute)
				f.openErr = tc.openErr
				f.pause()
			})
			t.Cleanup(func() { fyne.DoAndWait(a.autoLock.close) })
			exitUnlockForeground()
			var backgroundView *UnlockVault
			var backgroundWorker *UnlockVault
			fyne.DoAndWait(func() {
				now = now.Add(time.Minute)
				if tc.timerFires {
					a.autoLock.expire(a.autoLock.generation)
				}
				backgroundView, _ = a.main.Content.(*UnlockVault)
				backgroundWorker = a.unlockWorker
			})
			require.Equal(t, tc.timerFires, backgroundView != nil)
			require.Nil(t, backgroundWorker)
			require.Len(t, f.opened, 1)

			enterUnlockForeground()
			f.waitStart(t)
			foregroundView := startupBiometricRequest(window)
			form, _ := biometricUnlockControls(window)
			close(f.resume)
			waitForVaultAuthentication(t, window)
			require.False(t, form)
			if tc.timerFires {
				require.Same(t, backgroundView, foregroundView)
			}
			require.Len(t, f.opened, 2)
			if tc.openErr == nil {
				requireVaultOpen(t, window, store, id)
				return
			}
			enterUnlockForeground()
			form, action := biometricUnlockControls(window)
			require.True(t, form)
			require.NotNil(t, action)
			require.Len(t, f.opened, 2)
		})
	}
}

// TestBiometricAvailabilityCheckFinishesInBackground verifies that a delayed check cannot open a prompt.
func TestBiometricAvailabilityCheckFinishesInBackground(t *testing.T) {
	f := &fakeBiometrics{pauseCheck: true}
	f.pause()
	window, _, _ := biometricUnlockFixture(t, f, true, false)
	f.waitStart(t)
	exitUnlockForeground()
	close(f.resume)
	waitForVaultAuthentication(t, window)
	require.Empty(t, f.opened)
	enterUnlockForeground()
	form, action := biometricUnlockControls(window)
	require.True(t, form)
	require.NotNil(t, action)
}

// TestBiometricReturnFromSettings preserves the cancelled request and both authentication options.
func TestBiometricReturnFromSettings(t *testing.T) {
	cases := []struct {
		name          string
		backWhileBusy bool
		useBiometrics bool
	}{
		{name: "worker still completing, biometric retry", backWhileBusy: true, useBiometrics: true},
		{name: "worker finished, master password"},
	}
	for _, tc := range cases {
		// exerciseSettings leaves a paused native request and returns through the Settings Back control.
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeBiometrics{}
			f.pause()
			window, store, id := biometricUnlockFixture(t, f, true, false)
			ctx := f.waitStart(t)
			view := startupBiometricRequest(window)
			var done chan struct{}
			fyne.DoAndWait(func() {
				done = view.unlockDone
				view.app.showSettingsView()
			})
			require.ErrorIs(t, ctx.Err(), context.Canceled)
			back := uiIconButton(t, test.WindowContent(t, window), "Back")
			if tc.backWhileBusy {
				test.TapUI(t, back)
				form, _ := biometricUnlockControls(window)
				require.True(t, form)
			}
			close(f.resume)
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("late biometric result did not finish")
			}
			if !tc.backWhileBusy {
				test.TapUI(t, back)
			}
			waitForVaultAuthentication(t, window)
			require.Same(t, view, startupBiometricRequest(window))
			form, retry := biometricUnlockControls(window)
			require.True(t, form)
			require.NotNil(t, retry)
			require.Len(t, f.opened, 1)
			settings, err := store.LoadSettings()
			require.NoError(t, err)
			require.Empty(t, settings.LastVaultID)

			if tc.useBiometrics {
				fyne.DoAndWait(func() { f.started = nil })
				test.TapUI(t, retry)
				waitForVaultAuthentication(t, window)
				require.Len(t, f.opened, 2)
			} else {
				submitVaultPassword(t, window, "test password")
				require.Len(t, f.opened, 1)
			}
			requireVaultOpen(t, window, store, id)
		})
	}
}

// TestBiometricInvalidatedKeyRemovesEnrollment verifies ordered cleanup and re-enrollment through Settings.
func TestBiometricInvalidatedKeyRemovesEnrollment(t *testing.T) {
	f := &fakeBiometrics{
		openErr:      fyne.ErrBiometricKeyUnavailable,
		pauseRemoval: true,
	}
	f.pause()
	window, store, id := biometricUnlockFixture(t, f, true, false)
	f.waitStart(t)
	a := startupBiometricRequest(window).app
	require.Equal(t, []string{"local-test-key"}, f.removed)
	record, err := store.LoadBiometricIdentity(id)
	require.NoError(t, err, "the record must survive until native key deletion completes")
	require.Equal(t, "local-test-key", record.KeyID)
	otherVault := test.CreateVaultWithPassword(t, store, "Work", "work password")
	otherID := otherVault.Accounts[0].ID
	otherRecord := paw.BiometricIdentity{
		KeyID:      "other-test-key",
		Ciphertext: []byte("other sealed identity"),
	}
	require.NoError(t, store.SaveBiometricIdentity(otherID, otherRecord))
	close(f.resume)
	waitForVaultAuthentication(t, window)

	form, action := biometricUnlockControls(window)
	require.True(t, form)
	require.Nil(t, action)
	require.Contains(t, test.WindowText(t, window), "Biometric unlock has been disabled. You can enable it again in vault settings.")
	_, err = store.LoadBiometricIdentity(id)
	require.ErrorIs(t, err, storage.ErrBiometricIdentityNotFound)
	gotOther, err := store.LoadBiometricIdentity(otherID)
	require.NoError(t, err)
	require.Equal(t, otherRecord, gotOther)

	submitVaultPassword(t, window, "test password")
	requireVaultOpen(t, window, store, id)
	check := openBiometric(t, a)
	assertBiometric(t, check, false, false)
	fyne.DoAndWait(func() { f.started = nil })
	test.TapUI(t, check)
	submitBiometric(t, a, "test password")
	waitBiometric(t, a)
	assertBiometric(t, check, true, false)
	replacement, err := store.LoadBiometricIdentity(id)
	require.NoError(t, err)
	require.Len(t, f.sealed, 1)
	require.Equal(t, f.sealed[0], replacement.KeyID)
	require.NotEqual(t, record.KeyID, replacement.KeyID)
	require.Equal(t, []string{"local-test-key"}, f.removed)
}

// TestBiometricInvalidatedKeyCleanupRetry verifies that failed native cleanup keeps the record for manual removal.
func TestBiometricInvalidatedKeyCleanupRetry(t *testing.T) {
	f := &fakeBiometrics{
		openErr:   fyne.ErrBiometricKeyUnavailable,
		removeErr: fyne.ErrBiometricsUnavailable,
	}
	window, store, id := biometricUnlockFixture(t, f, true, false)
	waitForVaultAuthentication(t, window)
	a := startupBiometricRequest(window).app
	form, action := biometricUnlockControls(window)
	require.True(t, form)
	require.Nil(t, action)
	require.Contains(t, test.WindowText(t, window), "Could not disable biometric unlock. Try again in vault settings.")
	require.NotContains(t, test.WindowText(t, window), biometricDisabledMessage)
	record, err := store.LoadBiometricIdentity(id)
	require.NoError(t, err)
	require.Equal(t, "local-test-key", record.KeyID)
	require.Equal(t, []byte("sealed identity"), record.Ciphertext)
	require.Equal(t, []string{"local-test-key"}, f.removed)

	submitVaultPassword(t, window, "test password")
	requireVaultOpen(t, window, store, id)
	check := openBiometric(t, a)
	assertBiometric(t, check, true, false)
	f.removeErr = nil
	test.TapUI(t, check)
	waitBiometric(t, a)
	assertBiometric(t, check, false, false)
	_, err = store.LoadBiometricIdentity(id)
	require.ErrorIs(t, err, storage.ErrBiometricIdentityNotFound)
	require.Equal(t, []string{"local-test-key", "local-test-key"}, f.removed)
}

// TestBiometricInvalidatedKeyPreservesReplacement verifies that cleanup is restricted to the attempted key.
func TestBiometricInvalidatedKeyPreservesReplacement(t *testing.T) {
	f := &fakeBiometrics{openErr: fyne.ErrBiometricKeyUnavailable}
	f.pause()
	window, store, id := biometricUnlockFixture(t, f, true, false)
	f.waitStart(t)
	replacement := paw.BiometricIdentity{
		KeyID:      "replacement-key",
		Ciphertext: []byte("replacement identity"),
	}
	require.NoError(t, store.RemoveBiometricIdentity(id))
	require.NoError(t, store.SaveBiometricIdentity(id, replacement))
	close(f.resume)
	waitForVaultAuthentication(t, window)
	require.Empty(t, f.removed)
	require.NotContains(t, test.WindowText(t, window), biometricDisabledMessage)
	got, err := store.LoadBiometricIdentity(id)
	require.NoError(t, err)
	require.Equal(t, replacement, got)
}

// TestBiometricUnlockFallback covers errors that must preserve enrollment.
func TestBiometricUnlockFallback(t *testing.T) {
	cases := []struct {
		name     string
		openErr  error
		plain    string
		wrongKey bool
		feedback string
		canRetry bool
		retry    bool
	}{
		{name: "cancel then password", openErr: fyne.ErrBiometricsCanceled, canRetry: true},
		{name: "context cancellation", openErr: context.Canceled, canRetry: true},
		{name: "authentication failure then retry", openErr: errors.New("native failure"), feedback: "Biometric authentication failed", canRetry: true, retry: true},
		{name: "temporary unavailability", openErr: fyne.ErrBiometricsUnavailable, feedback: "Biometric authentication failed", canRetry: true},
		{name: "lockout", openErr: fyne.ErrBiometricsLockedOut, feedback: "Biometric authentication failed", canRetry: true},
		{name: "no longer enrolled on device", openErr: fyne.ErrBiometricsNotEnrolled, feedback: "Biometric authentication failed", canRetry: true},
		{name: "native service busy", openErr: fyne.ErrBiometricsBusy, feedback: "Biometric authentication failed", canRetry: true},
		{name: "unsupported operation", openErr: fyne.ErrBiometricsUnsupported, feedback: "Biometric authentication failed", canRetry: true},
		{name: "invalid ciphertext", openErr: fyne.ErrInvalidCiphertext, feedback: "Could not recover the biometric identity"},
		{name: "invalid identity", plain: "invalid identity", feedback: "Could not recover the biometric identity"},
		{name: "different vault identity", wrongKey: true, feedback: "Could not unlock this vault with its biometric identity"},
	}
	for _, tc := range cases {
		// exerciseFallback verifies the fallback form, unchanged enrollment and eventual activation.
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeBiometrics{openErr: tc.openErr, plaintext: tc.plain}
			if tc.wrongKey {
				key, err := paw.GenerateKey()
				require.NoError(t, err)
				f.plaintext = key.String()
			}
			window, store, id := biometricUnlockFixture(t, f, true, false)
			waitForVaultAuthentication(t, window)
			enterUnlockForeground()
			visible := test.WindowText(t, window)
			require.Contains(t, visible, "Master password")
			if tc.feedback == "" {
				require.NotContains(t, visible, "failed")
				require.NotContains(t, visible, "cancel")
			} else {
				require.Contains(t, visible, tc.feedback)
			}
			form, action := biometricUnlockControls(window)
			require.True(t, form)
			require.Equal(t, tc.canRetry, action != nil)
			require.Len(t, f.opened, 1)
			settings, err := store.LoadSettings()
			require.NoError(t, err)
			require.Empty(t, settings.LastVaultID)
			record, err := store.LoadBiometricIdentity(id)
			require.NoError(t, err)
			require.Equal(t, "local-test-key", record.KeyID)
			require.Equal(t, []byte("sealed identity"), record.Ciphertext)
			require.Empty(t, f.removed)
			if tc.retry {
				f.openErr = nil
				f.pause()
				fyne.DoAndWait(func() {
					test.Tap(action)
					test.Tap(action)
				})
				f.waitStart(t)
				close(f.resume)
				waitForVaultAuthentication(t, window)
				require.Len(t, f.opened, 2)
			} else {
				submitVaultPassword(t, window, "wrong password")
				require.Contains(t, test.WindowText(t, window), incorrectMasterPasswordMessage)
				require.Len(t, f.opened, 1)
				submitVaultPassword(t, window, "test password")
			}
			requireVaultOpen(t, window, store, id)
		})
	}
}

// TestBiometricUnlockUnavailable checks the password-only behavior for absent enrollment and unavailable devices.
func TestBiometricUnlockUnavailable(t *testing.T) {
	cases := []struct {
		name     string
		enrolled bool
		err      error
	}{
		{name: "disabled"},
		{name: "unsupported platform", enrolled: true, err: fyne.ErrBiometricsUnsupported},
		{name: "no strong biometric", enrolled: true, err: fyne.ErrBiometricsNotEnrolled},
		{name: "unavailable", enrolled: true, err: fyne.ErrBiometricsUnavailable},
		{name: "locked out", enrolled: true, err: fyne.ErrBiometricsLockedOut},
	}
	for _, tc := range cases {
		// exercisePasswordOnly verifies that the standard form works without a native prompt.
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeBiometrics{checkErr: tc.err}
			window, store, id := biometricUnlockFixture(t, f, tc.enrolled, false)
			waitForVaultAuthentication(t, window)
			require.Contains(t, test.WindowText(t, window), "Master password")
			form, action := biometricUnlockControls(window)
			require.True(t, form)
			require.Nil(t, action)
			require.Empty(t, f.opened)
			submitVaultPassword(t, window, "test password")
			requireVaultOpen(t, window, store, id)
		})
	}
}

// TestBiometricUnlockIgnoresLateSuccess verifies that leaving the unlock screen cancels its request.
func TestBiometricUnlockIgnoresLateSuccess(t *testing.T) {
	f := &fakeBiometrics{}
	f.pause()
	window, store, id := biometricUnlockFixture(t, f, true, true)
	infos, err := store.Vaults()
	require.NoError(t, err)
	index := 0
	for i, info := range infos {
		if info.ID == id {
			index = i
		}
	}
	fyne.DoAndWait(func() {
		for _, object := range test.LaidOutObjects(window.Content()) {
			if list, ok := object.(*widget.List); ok {
				list.Select(index)
				return
			}
		}
	})
	ctx := f.waitStart(t)
	var done chan struct{}
	fyne.DoAndWait(func() {
		view := window.Content().(*container.Scroll).Content.(*UnlockVault)
		done = view.unlockDone
		view.retryBiometrics()
		view.unlock()
	})
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Choose another vault"))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	close(f.resume)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("late biometric result did not finish")
	}
	require.Len(t, f.opened, 1)
	settings, err := store.LoadSettings()
	require.NoError(t, err)
	require.Empty(t, settings.LastVaultID)
	var selector bool
	fyne.DoAndWait(func() {
		for _, object := range test.LaidOutObjects(window.Content()) {
			_, selector = object.(*widget.List)
			if selector {
				return
			}
		}
	})
	require.True(t, selector)
}
