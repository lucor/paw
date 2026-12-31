// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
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

// fakeBiometrics can delay a native result until after cancellation.
type fakeBiometrics struct {
	checkErr, sealErr, removeErr, openErr error
	checks                                int
	sealed, removed                       []string
	opened                                []string
	openedCiphertext                      []byte
	openBuffer                            []byte
	allowOpen                             bool
	pauseCheck                            bool
	pauseRemoval                          bool
	reason, plaintext                     string
	buffer                                []byte
	started                               chan context.Context
	resume                                chan struct{}
}

// Check reports the configured device state without prompting.
func (f *fakeBiometrics) Check() error {
	f.checks++
	if f.pauseCheck {
		f.started <- nil
		<-f.resume
	}
	return f.checkErr
}

// Seal retains the test buffer to verify that Paw clears it on return.
func (f *fakeBiometrics) Seal(ctx context.Context, id, reason string, plain []byte) ([]byte, error) {
	f.sealed = append(f.sealed, id)
	f.reason = reason
	f.plaintext = string(plain)
	f.buffer = plain
	if f.started != nil {
		f.started <- ctx
		<-f.resume
	}
	return []byte("opaque test ciphertext"), f.sealErr
}

// Open returns a fresh plaintext buffer and can simulate a late native result.
func (f *fakeBiometrics) Open(ctx context.Context, id, _ string, ciphertext []byte) ([]byte, error) {
	if !f.allowOpen {
		panic("unexpected biometric unlock")
	}
	f.opened = append(f.opened, id)
	f.openedCiphertext = ciphertext
	f.openBuffer = []byte(f.plaintext)
	if f.started != nil && !f.pauseRemoval {
		f.started <- ctx
		<-f.resume
	}
	return f.openBuffer, f.openErr
}

// RemoveKey records every attempt, including idempotent retries.
func (f *fakeBiometrics) RemoveKey(id string) error {
	f.removed = append(f.removed, id)
	if f.started != nil {
		f.started <- nil
		<-f.resume
	}
	return f.removeErr
}

// pause blocks the next platform operation until the test releases it.
func (f *fakeBiometrics) pause() {
	f.started = make(chan context.Context, 1)
	f.resume = make(chan struct{})
}

// waitStart waits for a blocked platform call with a bounded timeout.
func (f *fakeBiometrics) waitStart(t *testing.T) context.Context {
	t.Helper()
	select {
	case ctx := <-f.started:
		return ctx
	case <-time.After(5 * time.Second):
		t.Fatal("expected a platform call")
		return nil
	}
}

// biometricApp provides an unlocked vault with real local identity files.
func biometricApp(t *testing.T) (*app, *fakeBiometrics, string) {
	t.Helper()
	test.NewSerializedTempApp(t)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVaultWithPassword(t, store, "Personal", "test password")
	id := vault.Accounts[0].ID
	f := &fakeBiometrics{}
	a := &app{
		filter:        make(map[string]*vaultFilterOptions),
		win:           test.NewTempWindow(t, nil),
		main:          container.NewVScroll(container.NewVBox()),
		storage:       store,
		vault:         vault,
		vaultID:       id,
		unlockedVault: map[string]*model.Vault{id: vault},
		biometrics:    f,
	}
	fyne.DoAndWait(func() { a.win.Resize(fyne.NewSize(400, 650)) })
	paths, err := filepath.Glob(filepath.Join(store.Root(), "storage", "*", "identities", "scrypt.age"))
	require.NoError(t, err)
	require.Len(t, paths, 1)
	return a, f, filepath.Dir(paths[0])
}

// waitBiometric waits for the UI to acknowledge all pending platform work.
func waitBiometric(t *testing.T, a *app) {
	t.Helper()
	require.Eventually(t, func() bool {
		var busy bool
		fyne.DoAndWait(func() { busy = a.biometricBusy })
		return !busy
	}, 5*time.Second, 10*time.Millisecond)
}

// openBiometric enters settings through the vault action menu.
func openBiometric(t *testing.T, a *app) *widget.Check {
	t.Helper()
	var check *widget.Check
	fyne.DoAndWait(func() {
		for _, action := range a.makeVaultActions() {
			if action.Label == "Vault settings" {
				action.Action()
				check = a.biometric.check
				break
			}
		}
	})
	require.NotNil(t, check)
	waitBiometric(t, a)
	return check
}

// assertBiometric verifies both the selected state and availability.
func assertBiometric(t *testing.T, check *widget.Check, checked, disabled bool) {
	t.Helper()
	var selected, blocked bool
	fyne.DoAndWait(func() {
		selected = check.Checked
		blocked = check.Disabled()
	})
	require.Equal(t, checked, selected)
	require.Equal(t, disabled, blocked)
}

// submitBiometric uses the visible password form and its Enable button.
func submitBiometric(t *testing.T, a *app, password string) *widget.Entry {
	t.Helper()
	view := test.TopOverlay(t, a.win)
	entry := test.FindFormEntry(t, test.FindForm(t, view), "Master password")
	button := test.FindButton(t, view, "Enable")
	require.NotNil(t, button)
	var cleared bool
	fyne.DoAndWait(func() {
		entry.SetText(password)
		test.Tap(button)
		cleared = entry.Text == "" && entry.Disabled() && button.Disabled()
	})
	require.True(t, cleared)
	return entry
}

// TestBiometricAvailability distinguishes unsupported, unavailable and corrupt state.
func TestBiometricAvailability(t *testing.T) {
	a, f, dir := biometricApp(t)
	f.checkErr = fyne.ErrBiometricsUnsupported
	openBiometric(t, a)
	require.NotContains(t, test.WindowText(t, a.win), "Biometric unlock")
	f.checkErr = fyne.ErrBiometricsNotEnrolled
	check := openBiometric(t, a)
	assertBiometric(t, check, false, true)
	require.Contains(t, test.WindowText(t, a.win), "Biometrics are unavailable")
	fyne.DoAndWait(func() { a.win.Content().Refresh() })
	require.Equal(t, 2, f.checks)

	f.checkErr = nil
	path := filepath.Join(dir, "biometrics.pem")
	require.NoError(t, os.WriteFile(path, []byte("malformed"), 0600))
	check = openBiometric(t, a)
	assertBiometric(t, check, false, true)
	require.Contains(t, test.WindowText(t, a.win), "Could not read the biometric identity")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "malformed", string(data))
	require.Empty(t, f.removed)
}

// TestBiometricEnrollment exercises retry, identity protection and vault isolation.
func TestBiometricEnrollment(t *testing.T) {
	a, f, dir := biometricApp(t)
	fyne.DoAndWait(func() { a.win.Resize(fyne.NewSize(320, 540)) })
	other := test.CreateVault(t, a.storage, "Other")
	otherID := other.Accounts[0].ID
	original := paw.BiometricIdentity{
		KeyID:      "other-key",
		Ciphertext: []byte("other ciphertext"),
	}
	require.NoError(t, a.storage.SaveBiometricIdentity(otherID, original))
	path := filepath.Join(dir, "scrypt.age")
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	check := openBiometric(t, a)
	require.Contains(t, test.WindowText(t, a.win), "Unlock this vault using biometrics on this device.")
	test.TapUI(t, check)
	assertBiometric(t, check, false, true)
	view := test.TopOverlay(t, a.win)
	content := test.ObjectText(t, view)
	require.Contains(t, content, "Enable biometric unlock")
	require.NotContains(t, content, "Confirm your master password")
	button := test.FindButton(t, view, "Enable")
	require.NotNil(t, button)
	var initial, retry fyne.Position
	fyne.DoAndWait(func() { initial = fyne.CurrentApp().Driver().AbsolutePositionForObject(button) })
	entry := submitBiometric(t, a, "wrong")
	waitBiometric(t, a)
	require.Contains(t, test.ObjectText(t, view), incorrectMasterPasswordMessage)
	require.NotContains(t, test.ObjectText(t, view), "Verifying master password…")
	var ready bool
	fyne.DoAndWait(func() {
		retry = fyne.CurrentApp().Driver().AbsolutePositionForObject(button)
		ready = !entry.Disabled() && a.win.Canvas().Focused() == entry
	})
	require.True(t, ready)
	require.Positive(t, initial.Y)
	require.Equal(t, initial, retry)
	require.Empty(t, f.sealed)
	submitBiometric(t, a, "test password")
	waitBiometric(t, a)
	assertBiometric(t, check, true, false)
	require.Len(t, f.sealed, 1)
	require.NotEmpty(t, f.sealed[0])
	require.Contains(t, f.reason, "Personal")
	require.True(t, a.vault.Key().String() == f.plaintext)
	require.Equal(t, make([]byte, len(f.buffer)), f.buffer)
	record, err := a.storage.LoadBiometricIdentity(a.vaultID)
	require.NoError(t, err)
	require.Equal(t, f.sealed[0], record.KeyID)
	require.Equal(t, []byte("opaque test ciphertext"), record.Ciphertext)
	require.Empty(t, record.Comment)
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, before, after)
	// Exercise the existing password screen while the biometric PEM is present.
	var unlocked *model.Vault
	var done chan struct{}
	fyne.DoAndWait(func() {
		a.showCurrentVaultView()
		view := NewUnlockVault(model.VaultInfo{
			ID:   a.vaultID,
			Name: "Personal",
		}, a.storage, UnlockVaultOptions{
			OnUnlocked: func(vault *model.Vault) { unlocked = vault },
		})
		a.win.SetContent(view)
		view.password.SetText("test password")
		test.Tap(view.button)
		done = view.unlockDone
	})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("password unlock did not finish")
	}
	require.NotNil(t, unlocked)
	require.True(t, unlocked.Key().String() == f.plaintext)

	f.checkErr = fyne.ErrBiometricsUnavailable
	check = openBiometric(t, a)
	assertBiometric(t, check, true, false)
	test.TapUI(t, check)
	waitBiometric(t, a)
	assertBiometric(t, check, false, true)
	require.Contains(t, test.WindowText(t, a.win), "Biometrics are unavailable")
	require.NotNil(t, a.vault)
	require.Equal(t, f.sealed, f.removed)
	require.Len(t, f.sealed, 1)
	_, err = a.storage.LoadBiometricIdentity(a.vaultID)
	require.ErrorIs(t, err, storage.ErrBiometricIdentityNotFound)
	unchanged, err := a.storage.LoadBiometricIdentity(otherID)
	require.NoError(t, err)
	require.Equal(t, original, unchanged)
}

// TestBiometricSealFailure verifies cancellation, cleanup errors and fresh IDs.
func TestBiometricSealFailure(t *testing.T) {
	a, f, _ := biometricApp(t)
	check := openBiometric(t, a)
	for _, failure := range []error{fyne.ErrBiometricsCanceled, fyne.ErrBiometricsUnavailable, context.Canceled} {
		f.sealErr = failure
		if failure == context.Canceled {
			f.removeErr = fyne.ErrBiometricKeyUnavailable
		}
		test.TapUI(t, check)
		submitBiometric(t, a, "test password")
		waitBiometric(t, a)
		assertBiometric(t, check, false, false)
		_, err := a.storage.LoadBiometricIdentity(a.vaultID)
		require.ErrorIs(t, err, storage.ErrBiometricIdentityNotFound)
		text := test.WindowText(t, a.win)
		switch failure {
		case fyne.ErrBiometricsCanceled:
			require.NotContains(t, text, "Could not")
		case context.Canceled:
			require.Contains(t, text, "Could not remove the new biometric key")
		default:
			require.Contains(t, text, "Could not enable")
		}
	}
	require.Len(t, f.sealed, 3)
	require.NotEqual(t, f.sealed[0], f.sealed[1])
	require.NotEqual(t, f.sealed[1], f.sealed[2])
	require.Equal(t, f.sealed, f.removed)
}

// TestBiometricPersistenceConflict preserves a record created during the native prompt.
func TestBiometricPersistenceConflict(t *testing.T) {
	a, f, _ := biometricApp(t)
	f.pause()
	check := openBiometric(t, a)
	test.TapUI(t, check)
	submitBiometric(t, a, "test password")
	f.waitStart(t)
	existing := paw.BiometricIdentity{
		KeyID:      "existing",
		Ciphertext: []byte("original"),
	}
	require.NoError(t, a.storage.SaveBiometricIdentity(a.vaultID, existing))
	close(f.resume)
	waitBiometric(t, a)
	require.Equal(t, f.sealed, f.removed)
	require.NotEqual(t, "existing", f.removed[0])
	got, err := a.storage.LoadBiometricIdentity(a.vaultID)
	require.NoError(t, err)
	require.Equal(t, existing, got)
	assertBiometric(t, check, true, false)
	require.Contains(t, test.WindowText(t, a.win), "Could not save")
}

// TestBiometricWrongVault rejects a valid password for a different identity.
func TestBiometricWrongVault(t *testing.T) {
	a, f, _ := biometricApp(t)
	a.vault = test.CreateVault(t, a.storage, "Different")
	check := openBiometric(t, a)
	test.TapUI(t, check)
	submitBiometric(t, a, "test password")
	waitBiometric(t, a)
	require.Empty(t, f.sealed)
	view := test.TopOverlay(t, a.win)
	require.Contains(t, test.ObjectText(t, view), "Could not verify the vault identity")
	entry := test.FindFormEntry(t, test.FindForm(t, view), "Master password")
	fyne.DoAndWait(func() { entry.SetText("discard me") })
	test.TapUI(t, test.FindButton(t, view, "Cancel"))
	var cleared bool
	fyne.DoAndWait(func() { cleared = entry.Text == "" })
	require.True(t, cleared)
	assertBiometric(t, check, false, false)
}

// biometricTestApp supplies the native service through MakeApp's production entry point.
type biometricTestApp struct {
	fyne.App
	service fyne.Biometrics
}

// Biometrics returns the test device for this application.
func (a biometricTestApp) Biometrics() fyne.Biometrics {
	return a.service
}

// TestBiometricWindowClose checks that shutdown clears an unsubmitted password.
func TestBiometricWindowClose(t *testing.T) {
	f := &fakeBiometrics{}
	driver := &biometricTestApp{
		App:     test.NewSerializedTempApp(t),
		service: f,
	}
	fyne.SetCurrentApp(driver)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	test.CreateVaultWithPassword(t, store, "Personal", "test password")
	// The test closes this window explicitly, so it must have a single owner.
	var window fyne.Window
	var done chan struct{}
	fyne.DoAndWait(func() {
		window = driver.NewWindow(AppTitle)
		window.Resize(fyne.NewSize(400, 650))
		content, _ := MakeApp(store, window)
		window.SetContent(content)
		window.Show()
		view := content.(*container.Scroll).Content.(*UnlockVault)
		view.password.SetText("test password")
		test.Tap(view.button)
		done = view.unlockDone
	})
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("password unlock did not finish")
	}
	test.TapUI(t, uiIconButton(t, test.WindowContent(t, window), "Vault actions"))
	test.TapMenuItem(t, window, "Vault settings")
	require.Eventually(t, func() bool {
		return strings.Contains(test.WindowText(t, window), "Biometric unlock")
	}, 5*time.Second, 10*time.Millisecond)
	fyne.DoAndWait(func() {
		// Biometric unlock precedes browser integration in Security.
		for _, object := range test.LaidOutObjects(window.Content()) {
			if check, ok := object.(*widget.Check); ok {
				test.Tap(check)
				break
			}
		}
	})
	form := test.FindForm(t, test.TopOverlay(t, window))
	entry := test.FindFormEntry(t, form, "Master password")
	var cleared bool
	fyne.DoAndWait(func() {
		entry.SetText("discard me")
		window.Close()
		cleared = entry.Text == "" && window.Canvas().Overlays().Top() == nil
	})
	require.True(t, cleared)
	require.Empty(t, f.sealed)
}

// TestBiometricVerificationCancel closes the dialog before the worker can publish its result.
func TestBiometricVerificationCancel(t *testing.T) {
	for _, exit := range []string{"cancel", "lock", "navigate"} {
		t.Run(exit, func(t *testing.T) {
			a, f, _ := biometricApp(t)
			check := openBiometric(t, a)
			test.TapUI(t, check)
			view := test.TopOverlay(t, a.win)
			entry := test.FindFormEntry(t, test.FindForm(t, view), "Master password")
			enable := test.FindButton(t, view, "Enable")
			cancel := test.FindButton(t, view, "Cancel")
			require.NotNil(t, enable)
			require.NotNil(t, cancel)
			var progress, spinning, controls, dismissed bool
			var before, during fyne.Position
			// One serialized UI turn makes cancellation deterministic even with fast test scrypt.
			fyne.DoAndWait(func() {
				entry.SetText("test password")
				before = fyne.CurrentApp().Driver().AbsolutePositionForObject(enable)
				test.Tap(enable)
				var activity *widget.Activity
				for _, object := range test.LaidOutObjects(view) {
					switch item := object.(type) {
					case *widget.Activity:
						activity = item
					case *widget.Label:
						if item.Text == "Verifying master password…" && item.Visible() {
							progress = true
						}
					}
				}
				during = fyne.CurrentApp().Driver().AbsolutePositionForObject(enable)
				spinning = activity != nil && activity.Visible()
				controls = entry.Disabled() && enable.Disabled() && !cancel.Disabled()
				switch exit {
				case "cancel":
					test.Tap(cancel)
				case "lock":
					a.lockVault()
				case "navigate":
					a.showCurrentVaultView()
				}
				dismissed = activity != nil && !activity.Visible() && a.win.Canvas().Overlays().Top() == nil
			})
			waitBiometric(t, a)
			require.True(t, progress)
			require.True(t, spinning)
			require.True(t, controls)
			require.Positive(t, before.Y)
			require.Equal(t, before, during)
			require.True(t, dismissed)
			require.Empty(t, f.sealed)
			if exit == "cancel" {
				assertBiometric(t, check, false, false)
			}
		})
	}
}

// TestBiometricDetailCleanup keeps the settings dialog independent of entry cleanup.
func TestBiometricDetailCleanup(t *testing.T) {
	a, f, _ := biometricApp(t)
	f.pause()
	check := openBiometric(t, a)
	test.TapUI(t, check)
	submitBiometric(t, a, "test password")
	ctx := f.waitStart(t)
	view := test.TopOverlay(t, a.win)
	require.NotContains(t, test.ObjectText(t, view), "Verifying master password…")
	var visible bool
	fyne.DoAndWait(func() {
		for _, object := range test.LaidOutObjects(view) {
			if activity, ok := object.(*widget.Activity); ok {
				visible = activity.Visible()
			}
		}
	})
	fyne.DoAndWait(a.closeItemDetail)
	cancelErr := ctx.Err()
	close(f.resume)
	waitBiometric(t, a)
	require.NoError(t, cancelErr)
	require.False(t, visible)
	assertBiometric(t, check, true, false)
	require.Empty(t, f.removed)
}

// TestBiometricStaleCompletion simulates a platform returning success after cancellation.
func TestBiometricStaleCompletion(t *testing.T) {
	for _, exit := range []string{"lock", "lock all", "switch", "reopen", "settings", "new vault", "about", "cancel", "stale view"} {
		t.Run(exit, func(t *testing.T) {
			a, f, _ := biometricApp(t)
			id := a.vaultID
			f.pause()
			check := openBiometric(t, a)
			test.TapUI(t, check)
			view := test.TopOverlay(t, a.win)
			button := test.FindButton(t, view, "Enable")
			entry := submitBiometric(t, a, "test password")
			ctx := f.waitStart(t)
			assertBiometric(t, check, false, true)
			fyne.DoAndWait(func() {
				test.Tap(button)
				entry.OnSubmitted("")
				test.Tap(check)
			})
			switch exit {
			case "lock":
				fyne.DoAndWait(a.lockVault)
			case "lock all":
				fyne.DoAndWait(a.lockAllVaults)
			case "switch":
				other := test.CreateVault(t, a.storage, "Work")
				otherID := other.Accounts[0].ID
				fyne.DoAndWait(func() {
					a.unlockedVault[otherID] = other
					a.setVaultViewByInfo(model.VaultInfo{ID: otherID}, nil, nil)
				})
				require.NoError(t, ctx.Err(), "a rejected switch keeps settings active")
				fyne.DoAndWait(func() { a.setVaultView(other, otherID) })
			case "settings":
				fyne.DoAndWait(a.showSettingsView)
			case "new vault":
				fyne.DoAndWait(a.showCreateVaultView)
			case "about":
				fyne.DoAndWait(func() { a.showAboutPawView(a.win.Content()) })
				require.Contains(t, test.WindowText(t, a.win), aboutPageTitle)
				test.TapUI(t, uiIconButton(t, test.WindowContent(t, a.win), "Back"))
			case "reopen":
				fyne.DoAndWait(a.showCurrentVaultView)
				fyne.DoAndWait(a.showVaultSettingsView)
				fyne.DoAndWait(a.showVaultSettingsView)
				require.Equal(t, 1, f.checks)
			case "cancel":
				test.TapUI(t, test.FindButton(t, view, "Cancel"))
			case "stale view":
				// Bypass normal navigation to exercise the final publication guard.
				fyne.DoAndWait(func() { a.win.SetContent(a.main) })
			}
			cancelErr := ctx.Err()
			close(f.resume)
			waitBiometric(t, a)
			if exit != "stale view" {
				require.ErrorIs(t, cancelErr, context.Canceled)
			}
			require.Len(t, f.sealed, 1)
			require.Equal(t, f.sealed, f.removed)
			_, err := a.storage.LoadBiometricIdentity(id)
			require.ErrorIs(t, err, storage.ErrBiometricIdentityNotFound)
			if exit == "reopen" || exit == "about" {
				require.Equal(t, 2, f.checks)
				require.Contains(t, test.WindowText(t, a.win), "Biometric unlock")
			}
			fyne.DoAndWait(a.closeBiometricSetting)
		})
	}
}

// TestBiometricRemovalRetry preserves the record through either failure and
// finishes the explicit removal after the user navigates away.
func TestBiometricRemovalRetry(t *testing.T) {
	a, f, _ := biometricApp(t)
	record := paw.BiometricIdentity{
		KeyID:      "local",
		Ciphertext: []byte("opaque"),
	}
	require.NoError(t, a.storage.SaveBiometricIdentity(a.vaultID, record))
	check := openBiometric(t, a)
	f.removeErr = fyne.ErrBiometricsUnavailable
	test.TapUI(t, check)
	waitBiometric(t, a)
	assertBiometric(t, check, true, false)
	got, err := a.storage.LoadBiometricIdentity(a.vaultID)
	require.NoError(t, err)
	require.Equal(t, record, got)
	require.Contains(t, test.WindowText(t, a.win), "Could not disable")

	f.removeErr = nil
	f.pause()
	test.TapUI(t, check)
	f.waitStart(t)
	assertBiometric(t, check, true, true)
	got, err = a.storage.LoadBiometricIdentity(a.vaultID)
	require.NoError(t, err)
	require.Equal(t, record, got)
	// Block only the storage writer, leaving the original record readable.
	lock := filepath.Join(a.storage.Root(), "storage", "storage.lock")
	require.NoError(t, os.Rename(lock, lock+".saved"))
	require.NoError(t, os.Mkdir(lock, 0700))
	close(f.resume)
	waitBiometric(t, a)
	assertBiometric(t, check, true, false)
	require.Contains(t, test.WindowText(t, a.win), "Could not disable")
	got, err = a.storage.LoadBiometricIdentity(a.vaultID)
	require.NoError(t, err)
	require.Equal(t, record, got)
	require.NoError(t, os.Remove(lock))
	require.NoError(t, os.Rename(lock+".saved", lock))

	f.pause()
	test.TapUI(t, check)
	f.waitStart(t)
	fyne.DoAndWait(a.showCurrentVaultView)
	close(f.resume)
	waitBiometric(t, a)
	require.Equal(t, []string{"local", "local", "local"}, f.removed)
	require.Empty(t, f.sealed)
	require.Equal(t, 1, f.checks)
	_, err = a.storage.LoadBiometricIdentity(a.vaultID)
	require.ErrorIs(t, err, storage.ErrBiometricIdentityNotFound)
}
