// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"

	"filippo.io/age"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// biometricSetting owns one visit to vault settings. Only the Fyne thread
// changes widgets, dialog ownership and the app-wide operation guard.
type biometricSetting struct {
	app         *app
	id, name    string
	vault       *model.Vault
	view        fyne.CanvasObject
	row         *fyne.Container
	check       *widget.Check
	message     *widget.Label
	prompt      dialog.Dialog
	unavailable bool
}

// newBiometricSetting keeps the row hidden until the platform check returns.
func (a *app) newBiometricSetting(name string) *biometricSetting {
	b := &biometricSetting{
		app:     a,
		id:      a.vaultID,
		name:    name,
		vault:   a.vault,
		row:     container.NewVBox(),
		check:   widget.NewCheck("", nil),
		message: newErrorText(""),
	}
	b.row.Hide()
	b.message.Hide()
	b.check.OnChanged = b.toggle
	a.biometric = b
	return b
}

// closeBiometricSetting cancels confirmation without releasing an in-flight
// operation's guard. A later visit waits for key cleanup before checking.
func (a *app) closeBiometricSetting() {
	b := a.biometric
	a.biometric = nil
	if b != nil && b.prompt != nil {
		b.prompt.Hide()
	}
}

// current rejects completions from a previous visit, even to the same vault.
func (b *biometricSetting) current() bool {
	a := b.app
	return a.biometric == b && a.win.Content() == b.view && a.vault == b.vault &&
		a.vaultID == b.id && a.settingsVaultID == b.id
}

// load queries availability once per visit. Only an absent PEM allows enrollment.
func (b *biometricSetting) load() {
	a := b.app
	if a.biometrics == nil || a.biometricBusy {
		return
	}
	a.biometricBusy = true
	// Check may block on the platform service.
	go func() {
		err := a.biometrics.Check()
		fyne.Do(func() {
			if !b.finish() || errors.Is(err, fyne.ErrBiometricsUnsupported) {
				return
			}
			b.unavailable = err != nil
			b.refreshRecord()
			b.row.Add(settingsRow("Biometric unlock", "Unlock this vault using biometrics on this device.", icons.Fingerprint, b.check))
			b.row.Add(b.message)
			b.row.Show()
		})
	}()
}

// refreshRecord derives the control state from storage without another native check.
func (b *biometricSetting) refreshRecord() {
	_, err := b.app.storage.LoadBiometricIdentity(b.id)
	b.check.Checked = err == nil
	switch {
	case err != nil && !errors.Is(err, storage.ErrBiometricIdentityNotFound):
		b.check.Disable()
		b.report("Could not read the biometric identity.")
	case b.unavailable && !b.check.Checked:
		b.check.Disable()
		b.report("Biometrics are unavailable on this device.")
	default:
		b.check.Enable()
	}
	b.check.Refresh()
}

// finish releases the service and starts any check deferred by navigation.
func (b *biometricSetting) finish() bool {
	b.app.finishBiometricOperation(b)
	return b.current()
}

// finishBiometricOperation releases the service and resumes a deferred settings visit or unlock.
func (a *app) finishBiometricOperation(previous *biometricSetting) {
	a.biometricBusy = false
	if next := a.biometric; next != nil && next != previous && next.current() {
		next.load()
	}
	a.resumeVaultUnlock()
}

// report shows a safe message without exposing platform errors or key material.
func (b *biometricSetting) report(message string) {
	b.message.SetText(message)
	b.message.Show()
}

// toggle rolls back Fyne's optimistic change until storage confirms success.
func (b *biometricSetting) toggle(enable bool) {
	b.check.Checked = !enable
	if !b.current() || b.app.biometricBusy || b.check.Disabled() {
		return
	}
	b.message.Hide()
	b.check.Disable()
	if enable {
		b.confirm()
		return
	}
	b.app.biometricBusy = true
	go b.remove()
}

// remove finishes explicit removal even after navigation.
func (b *biometricSetting) remove() {
	err := b.app.removeBiometricEnrollment(b.id, "")
	fyne.Do(func() {
		if !b.finish() {
			if err != nil {
				slog.Warn("could not disable biometric unlock", "component", "ui")
			}
			return
		}
		if err != nil {
			b.report("Could not disable biometric unlock. Try again.")
			b.check.Enable()
		} else {
			b.refreshRecord()
		}
	})
}

// removeBiometricEnrollment requires the biometric operation guard. An expected
// key restricts automatic cleanup to the record used by the failed unlock.
func (a *app) removeBiometricEnrollment(vaultID, expectedKeyID string) error {
	record, err := a.storage.LoadBiometricIdentity(vaultID)
	if err != nil {
		return err
	}
	if expectedKeyID != "" && record.KeyID != expectedKeyID {
		return errors.New("biometric enrollment changed")
	}
	// Keep the record until native deletion succeeds so either failure can be retried.
	if err := a.biometrics.RemoveKey(record.KeyID); err != nil {
		return err
	}
	return a.storage.RemoveBiometricIdentity(vaultID)
}

// confirm keeps Cancel available throughout verification and the native prompt.
func (b *biometricSetting) confirm() {
	a := b.app
	entry := widget.NewPasswordEntry()
	activity := widget.NewActivity()
	activity.Hide()
	// Reserve one caption line so verification and retry share the same space.
	feedback := newText("", captionStyle)
	status := container.NewBorder(nil, nil, activity, nil, feedback)
	form := widget.NewForm(widget.NewFormItem("Master password", container.NewVBox(entry, status)))
	form.Orientation = widget.Vertical
	d := dialog.NewCustom("Enable biometric unlock", "", form, a.win)
	b.prompt = d
	ctx, cancel := context.WithCancel(context.Background())
	d.SetOnClosed(func() {
		cancel()
		activity.Stop()
		activity.Hide()
		entry.SetText("")
		b.prompt = nil
		if b.current() && !a.biometricBusy {
			b.check.Enable()
		}
	})
	submit := widget.NewButton("Enable", nil)
	submit.Importance = widget.HighImportance
	submit.Disable()
	entry.OnChanged = func(value string) {
		if feedback.Text != "" {
			feedback.SetText("")
		}
		if value == "" {
			submit.Disable()
		} else {
			submit.Enable()
		}
	}
	submit.OnTapped = func() {
		if !b.current() || ctx.Err() != nil || a.biometricBusy || entry.Text == "" {
			return
		}
		a.biometricBusy = true
		password := entry.Text
		entry.SetText("")
		entry.Disable()
		feedback.Importance = widget.MediumImportance
		feedback.SetText("Verifying master password…")
		activity.Show()
		activity.Start()
		go b.verify(ctx, password, entry, feedback, activity)
	}
	entry.OnSubmitted = func(string) { submit.OnTapped() }
	back := widget.NewButton("Cancel", d.Hide)
	back.Importance = widget.LowImportance
	d.SetButtons([]fyne.CanvasObject{container.NewHBox(layout.NewSpacer(), back, submit, layout.NewSpacer())})
	sizeCompactDialog(d, a.win)
	d.Show()
	a.win.Canvas().Focus(entry)
}

// verify checks the password and unlocked identity before handing off to the native prompt.
func (b *biometricSetting) verify(ctx context.Context, password string, entry *widget.Entry, feedback *widget.Label, activity *widget.Activity) {
	a := b.app
	key, err := a.storage.LoadVaultKey(b.id, password)
	password = ""
	verified := err == nil && b.vault.Key() != nil && key.String() == b.vault.Key().String()
	fyne.Do(func() {
		// Stop is idempotent if closing the dialog already stopped the animation.
		activity.Stop()
		if ctx.Err() != nil || !b.current() {
			if b.finish() {
				b.check.Enable()
			}
			return
		}
		activity.Hide()
		if verified {
			feedback.SetText("")
			// Keep the operation guard through sealing and any key cleanup.
			go b.enroll(ctx, key)
			return
		}
		b.finish()
		feedback.Importance = widget.DangerImportance
		var incorrect *age.NoIdentityMatchError
		if errors.As(err, &incorrect) {
			feedback.SetText(incorrectMasterPasswordMessage)
		} else {
			feedback.SetText("Could not verify the vault identity.")
		}
		entry.Enable()
		if a.win.Canvas().Focused() != entry {
			a.win.Canvas().Focus(entry)
		}
	})
}

// enroll seals the verified key and reports the outcome to the active settings view.
func (b *biometricSetting) enroll(ctx context.Context, key *paw.Key) {
	message := b.seal(ctx, key)
	fyne.Do(func() {
		if !b.finish() {
			return
		}
		if b.prompt == nil {
			// Cancel closed the dialog while the worker still owned the guard.
			b.check.Enable()
		} else {
			b.prompt.Hide()
		}
		if message != "" {
			b.report(message)
			b.refreshRecord()
		}
	})
}

// seal owns the fresh key until the current settings view accepts its record.
// Only safe, user-facing errors cross back to the dialog.
func (b *biometricSetting) seal(ctx context.Context, key *paw.Key) string {
	if ctx.Err() != nil {
		return ""
	}
	id := rand.Text()
	plain := []byte(key.String())
	ciphertext, err := b.app.biometrics.Seal(ctx, id, fmt.Sprintf("Enable biometric unlock for %q", b.name), plain)
	clear(plain)
	message := ""
	if err == nil {
		// Check and publish in one UI turn so lock or navigation cannot
		// interleave. The writer lock covers only the local save.
		saved := false
		fyne.DoAndWait(func() {
			if ctx.Err() != nil || !b.current() {
				return
			}
			err := b.app.storage.SaveBiometricIdentity(b.id, paw.BiometricIdentity{
				KeyID:      id,
				Ciphertext: ciphertext,
			})
			if err != nil {
				message = "Could not save biometric unlock."
				return
			}
			saved = true
			b.check.Checked = true
			b.check.Refresh()
		})
		if saved {
			return ""
		}
	} else if ctx.Err() == nil && !errors.Is(err, fyne.ErrBiometricsCanceled) && !errors.Is(err, context.Canceled) {
		message = "Could not enable biometric unlock."
	}
	// Even a canceled prompt can leave a newly created Keystore key.
	if b.app.biometrics.RemoveKey(id) != nil {
		slog.Warn("could not remove the new biometric key", "component", "ui")
		return "Could not remove the new biometric key."
	}
	return message
}
