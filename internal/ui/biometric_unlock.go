// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
)

// biometricDisabledMessage confirms removal of an invalidated enrollment.
const biometricDisabledMessage = "Biometric unlock has been disabled. You can enable it again in vault settings."

// isCurrentUnlock checks that the ordinary unlock request still owns the screen.
func (a *app) isCurrentUnlock(u *UnlockVault) bool {
	return !a.unlockClosed && a.main != nil && a.main.Content == u && a.win.Content() == a.main
}

// resumeVaultUnlock starts any availability check deferred by another operation.
func (a *app) resumeVaultUnlock() {
	// Auto-lock can replace the screen while the native activity is backgrounded.
	if a.main == nil || !a.biometricForeground() {
		return
	}
	if u, ok := a.main.Content.(*UnlockVault); ok && u.app == a && a.isCurrentUnlock(u) {
		u.prepareBiometrics()
	}
}

// biometricForeground reports whether Paw can start an interactive biometric request.
func (a *app) biometricForeground() bool {
	return a.autoLock == nil || a.autoLock.started.IsZero()
}

// loadBiometricEnrollment stages the first prompt before the unlock view is shown.
func (u *UnlockVault) loadBiometricEnrollment() {
	if u.app.biometrics == nil {
		return
	}
	_, u.biometricEnrolled = u.readBiometricEnrollment()
	if u.biometricEnrolled {
		u.form.Hide()
	}
}

// readBiometricEnrollment reads the current enrollment and restores the fallback when it is absent or unreadable.
func (u *UnlockVault) readBiometricEnrollment() (paw.BiometricIdentity, bool) {
	record, err := u.store.LoadBiometricIdentity(u.info.ID)
	if err == nil {
		return record, true
	}
	u.form.Show()
	u.biometricButton.Hide()
	if errors.Is(err, storage.ErrBiometricIdentityNotFound) {
		return record, false
	}
	u.showBiometricError("Could not read the biometric identity for this vault.")
	return record, false
}

// prepareBiometrics starts at most one automatic prompt for this view.
func (u *UnlockVault) prepareBiometrics() {
	if u.biometricStarted || !u.biometricEnrolled || u.app.biometricBusy || !u.canStartUnlock() {
		return
	}
	u.biometricStarted = true
	record, enrolled := u.readBiometricEnrollment()
	if enrolled {
		u.startBiometrics(record, !u.biometricManual)
	}
}

// retryBiometrics starts a new native prompt only after an explicit button tap.
func (u *UnlockVault) retryBiometrics() {
	if u.app == nil || !u.app.biometricForeground() || !u.app.isCurrentUnlock(u) || !u.biometricButton.Visible() ||
		u.biometricButton.Disabled() || u.app.biometricBusy || !u.canStartUnlock() {
		return
	}
	record, enrolled := u.readBiometricEnrollment()
	if enrolled {
		u.startBiometrics(record, true)
	}
}

// startBiometrics checks the device before optionally recovering the enrolled identity.
func (u *UnlockVault) startBiometrics(record paw.BiometricIdentity, prompt bool) {
	u.app.biometricBusy = true
	service := u.app.biometrics
	// authenticate holds the ordinary unlock guard through native authentication and vault loading.
	authenticate := func(ctx context.Context) unlockResult {
		result := unlockResult{biometric: true}
		if ctx.Err() != nil || service.Check() != nil {
			return result
		}
		result.retryBiometrics = true
		if !prompt || ctx.Err() != nil {
			return result
		}
		// The availability check can finish after the application has been backgrounded.
		var canPrompt bool
		fyne.DoAndWait(func() {
			canPrompt = ctx.Err() == nil && u.app.biometricForeground() && u.app.isCurrentUnlock(u)
		})
		if !canPrompt {
			return result
		}
		plain, err := service.Open(ctx, record.KeyID, fmt.Sprintf("Unlock %q", u.info.Name), record.Ciphertext)
		defer clear(plain)
		switch {
		case ctx.Err() != nil:
			return result
		case errors.Is(err, fyne.ErrBiometricsCanceled), errors.Is(err, context.Canceled):
			result.retryBiometrics = service.Check() == nil
			return result
		case errors.Is(err, fyne.ErrBiometricKeyUnavailable):
			result.retryBiometrics = false
			if err := u.app.removeBiometricEnrollment(u.info.ID, record.KeyID); err != nil {
				slog.Warn("could not remove invalidated biometric enrollment", "component", "ui")
				result.biometricMessage = "Could not disable biometric unlock. Try again in vault settings."
			} else {
				result.biometricMessage = biometricDisabledMessage
			}
		case errors.Is(err, fyne.ErrInvalidCiphertext):
			result.retryBiometrics = false
			result.biometricMessage = "Could not recover the biometric identity for this vault."
		case err != nil:
			result.retryBiometrics = service.Check() == nil
			result.biometricMessage = "Biometric authentication failed. Try again or use your master password."
			if !result.retryBiometrics {
				result.biometricMessage = "Biometrics are unavailable. Use your master password."
			}
		default:
			result.key, err = paw.ParseKey(string(plain))
			if err != nil {
				result.retryBiometrics = false
				result.biometricMessage = "Could not recover the biometric identity for this vault."
			}
		}
		return result
	}
	status := "Checking biometrics…"
	if prompt {
		status = "Unlocking vault…"
	}
	u.startUnlock(status, authenticate)
}

// showBiometricError displays safe feedback without changing the password input.
func (u *UnlockVault) showBiometricError(message string) {
	u.message.SetText(message)
	u.message.Importance = widget.DangerImportance
	u.message.Show()
	u.Refresh()
}
