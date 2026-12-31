// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

	"filippo.io/age"
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

// UnlockVault displays and handles unlocking one stored vault.
type UnlockVault struct {
	widget.BaseWidget
	info              model.VaultInfo
	store             *storage.FileStorage
	onUnlocked        func(*model.Vault)
	password          *widget.Entry
	passwordError     *widget.Label
	incorrectPassword bool
	button            *widget.Button
	activity          *widget.Activity
	message           *widget.Label
	contextPanel      *fyne.Container
	content           fyne.CanvasObject
	unlockDone        chan struct{}
	app               *app
	cancelUnlock      context.CancelFunc
	biometricStarted  bool
	biometricManual   bool
	biometricEnrolled bool
	biometricButton   *widget.Button
	form              *fyne.Container
}

// incorrectMasterPasswordMessage is the inline feedback for password mismatch.
const incorrectMasterPasswordMessage = "Incorrect master password. Try again."

// UnlockVaultOptions provides callbacks for unlocking and navigation.
type UnlockVaultOptions struct {
	OnUnlocked    func(*model.Vault)
	Back          func()
	AddVault      func()
	ChooseAnother func()
	sshRequester  *agent.Requester
}

// NewUnlockVault creates a vault unlock view with navigation to Add vault.
func NewUnlockVault(info model.VaultInfo, store *storage.FileStorage, options UnlockVaultOptions) *UnlockVault {
	u := &UnlockVault{info: info, store: store, onUnlocked: options.OnUnlocked}
	u.password = widget.NewPasswordEntry()
	u.password.Validator = func(value string) error {
		if u.incorrectPassword {
			return fmt.Errorf("%s", incorrectMasterPasswordMessage)
		}
		if value == "" {
			return errors.New("master password is required")
		}
		return nil
	}
	u.passwordError = newErrorText(incorrectMasterPasswordMessage)
	u.passwordError.Hide()
	u.button = widget.NewButton("Unlock", u.unlock)
	u.button.Importance = widget.HighImportance
	u.button.Disable()
	u.activity = widget.NewActivity()
	u.activity.Hide()
	u.password.OnChanged = func(value string) {
		if u.incorrectPassword {
			u.incorrectPassword = false
			u.password.SetValidationError(nil)
		}
		if u.passwordError.Visible() {
			u.passwordError.Hide()
			u.Refresh()
		}
		if value == "" || u.password.Disabled() {
			u.button.Disable()
		} else {
			u.button.Enable()
		}
	}
	u.password.OnSubmitted = func(string) {
		if !u.button.Disabled() {
			u.unlock()
		}
	}
	u.message = newText("", bodyStyle)
	u.message.Wrapping = fyne.TextWrapWord
	u.message.Hide()
	u.biometricButton = widget.NewButtonWithIcon("Unlock with biometrics", icons.Fingerprint, u.retryBiometrics)
	u.biometricButton.Hide()
	u.form = container.NewVBox(
		newText("Master password", captionStyle),
		u.password,
		container.NewThemeOverride(u.passwordError, compactTextTheme{}),
		container.NewStack(u.button),
		u.biometricButton,
	)
	contextTitle := newText("SSH authentication request", itemTitleStyle)
	contextBody := newText("Unlock this vault to continue.", bodyStyle)
	contextIcon := widget.NewIcon(icons.SSH)
	contextDetails := container.NewVBox(contextBody)
	if options.sshRequester != nil {
		contextDetails.Add(newSSHRequesterDetails(*options.sshRequester))
	}
	contextText := container.NewThemeOverride(container.NewBorder(contextTitle, nil, nil, nil, contextDetails), compactTextTheme{})
	contextContent := container.NewBorder(nil, nil, container.NewVBox(contextIcon), nil, contextText)
	padding := theme.Size(theme.SizeNamePadding)
	inset := 2 * padding
	background := canvas.NewRectangle(theme.Color(theme.ColorNameInputBackground))
	background.CornerRadius = padding
	panel := container.NewStack(background, container.New(layout.NewCustomPaddedLayout(inset, inset, inset, inset), contextContent))
	u.contextPanel = container.New(layout.NewCustomPaddedLayout(0, 0, padding, padding), panel)
	if options.sshRequester == nil {
		u.contextPanel.Hide()
	}
	back := u.clearPasswordWhenLeaving(options.Back)
	addVault := u.clearPasswordWhenLeaving(options.AddVault)
	chooseAnother := u.clearPasswordWhenLeaving(options.ChooseAnother)
	u.content = unlockVaultContent(info, u.form, u.activity, u.message, u.contextPanel, back, addVault, chooseAnother)
	u.ExtendBaseWidget(u)
	return u
}

func newSSHRequesterDetails(requester agent.Requester) fyne.CanvasObject {
	name := "Unknown process"
	if requester.Path != "" {
		name = processDisplayText(filepath.Base(requester.Path))
	}
	title := newText(name, bodyStyle)
	title.Wrapping = fyne.TextWrapBreak
	details := container.NewVBox(title)
	if requester.PID > 0 {
		details.Add(newText(fmt.Sprintf("PID: %d", requester.PID), captionStyle))
	}
	if requester.Path != "" {
		path := newText(processDisplayText(requester.Path), captionStyle)
		path.Wrapping = fyne.TextWrapBreak
		details.Add(path)
	}
	return container.NewBorder(nil, nil, container.NewVBox(widget.NewIcon(icons.Laptop)), nil, details)
}

// Keep control characters, invisible formatting, and line separators
// in filenames from changing how the unlock panel reads.
func processDisplayText(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return '\uFFFD'
		}
		return r
	}, text)
}

func (u *UnlockVault) clearPasswordWhenLeaving(action func()) func() {
	if action == nil {
		return nil
	}
	return func() {
		u.ClearPassword()
		action()
	}
}

// ClearPassword cancels authentication and clears sensitive input when this view is left.
func (u *UnlockVault) ClearPassword() {
	if u.cancelUnlock != nil {
		u.cancelUnlock()
		u.biometricStarted = false
		u.biometricManual = true
	}
	u.form.Show()
	u.activity.Stop()
	u.activity.Hide()
	u.password.Enable()
	u.biometricButton.Enable()
	u.incorrectPassword = false
	u.password.SetText("")
	u.password.SetValidationError(nil)
	u.passwordError.Hide()
	u.message.Hide()
	u.button.Disable()
	u.Refresh()
}

// unlock starts the password path independently of the biometric record.
func (u *UnlockVault) unlock() {
	if u.button.Disabled() || u.password.Text == "" || !u.canStartUnlock() ||
		(u.app != nil && !u.app.isCurrentUnlock(u)) {
		return
	}
	password := u.password.Text
	// authenticate loads the password-protected key and recognizes a wrong password.
	authenticate := func(context.Context) unlockResult {
		key, err := u.store.LoadVaultKey(u.info.ID, password)
		password = ""
		var invalidPassword *age.NoIdentityMatchError
		return unlockResult{
			key:               key,
			err:               err,
			incorrectPassword: errors.As(err, &invalidPassword),
		}
	}
	u.startUnlock("Unlocking vault…", authenticate)
}

// unlockResult carries a recovered key or safe feedback back to the unlock view.
type unlockResult struct {
	key               *paw.Key
	err               error
	incorrectPassword bool
	biometric         bool
	retryBiometrics   bool
	biometricMessage  string
}

// canStartUnlock serializes requests even when a cancelled worker is still returning.
func (u *UnlockVault) canStartUnlock() bool {
	return u.cancelUnlock == nil && (u.app == nil ||
		(u.app.unlockWorker == nil && u.app.cancelAgentUnlock == nil))
}

// startUnlock runs authentication and the shared vault loading path off the UI thread.
func (u *UnlockVault) startUnlock(status string, authenticate func(context.Context) unlockResult) {
	ctx, cancel := context.WithCancel(context.Background())
	u.cancelUnlock = cancel
	if u.app != nil {
		u.app.unlockWorker = u
	}
	u.unlockDone = make(chan struct{})
	done := u.unlockDone
	u.password.Disable()
	u.button.Disable()
	u.biometricButton.Disable()
	u.passwordError.Hide()
	u.message.Hide()
	u.activity.Show()
	u.activity.Start()
	u.message.Importance = widget.MediumImportance
	u.message.SetText(status)
	u.message.Show()
	u.Refresh()

	// Keep the guard until the worker has finished, even after cancellation.
	go func() {
		defer close(done)
		result := authenticate(ctx)
		var vault *model.Vault
		if ctx.Err() == nil && result.key != nil && result.err == nil {
			vault, result.err = u.store.LoadVault(u.info.ID, result.key)
			if result.biometric && result.err != nil {
				result.biometricMessage = "Could not unlock this vault with its biometric identity."
				result.retryBiometrics = false
			}
		}
		fyne.DoAndWait(func() {
			u.cancelUnlock = nil
			if u.app != nil {
				u.app.unlockWorker = nil
				if result.biometric {
					defer u.app.finishBiometricOperation(nil)
				} else {
					defer u.app.resumeVaultUnlock()
				}
			}
			cancelled := ctx.Err() != nil
			cancel()
			if cancelled || (u.app != nil && !u.app.isCurrentUnlock(u)) {
				return
			}
			u.finishUnlock(result, vault)
		})
	}()
}

// finishUnlock either activates the vault or restores the authentication controls.
func (u *UnlockVault) finishUnlock(result unlockResult, vault *model.Vault) {
	u.activity.Stop()
	u.activity.Hide()
	u.message.Hide()
	u.password.Enable()
	u.biometricButton.Enable()
	if u.password.Text != "" {
		u.button.Enable()
	}
	if vault != nil {
		u.ClearPassword()
		if u.onUnlocked != nil {
			u.onUnlocked(vault)
		}
		return
	}
	u.form.Show()
	if result.biometric {
		if result.retryBiometrics {
			u.biometricButton.Show()
		} else {
			u.biometricButton.Hide()
		}
	}
	switch {
	case result.incorrectPassword:
		u.showIncorrectPassword()
	case result.biometricMessage == biometricDisabledMessage:
		u.message.SetText(result.biometricMessage)
		u.message.Importance = widget.MediumImportance
		u.message.Show()
	case result.biometricMessage != "":
		u.showBiometricError(result.biometricMessage)
	case result.err != nil:
		u.showError(result.err)
	}
	u.Refresh()
}

// showIncorrectPassword marks the password field and focuses it for retry.
func (u *UnlockVault) showIncorrectPassword() {
	u.activity.Stop()
	u.activity.Hide()
	u.message.Hide()
	u.password.Enable()
	u.incorrectPassword = true
	u.password.SetValidationError(fmt.Errorf("%s", incorrectMasterPasswordMessage))
	u.passwordError.Show()
	if u.password.Text == "" {
		u.button.Disable()
	} else {
		u.button.Enable()
	}
	if canvas := fyne.CurrentApp().Driver().CanvasForObject(u.password); canvas != nil {
		canvas.Focus(u.password)
	}
	u.Refresh()
}

// showError displays a storage or identity error from password authentication.
func (u *UnlockVault) showError(err error) {
	u.activity.Stop()
	u.activity.Hide()
	u.incorrectPassword = false
	u.password.SetText("")
	u.password.SetValidationError(nil)
	u.password.Enable()
	u.message.SetText(err.Error())
	u.message.Importance = widget.DangerImportance
	u.message.Show()
	u.Refresh()
}

func (u *UnlockVault) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(u.content)
}

// unlockVaultContent lays out navigation, the authentication form and feedback.
func unlockVaultContent(info model.VaultInfo, form *fyne.Container, activity *widget.Activity, message *widget.Label, contextPanel *fyne.Container, back, addVault, chooseAnother func()) fyne.CanvasObject {
	heading := newText("Unlock "+info.Name, headingStyle)
	heading.Alignment = fyne.TextAlignCenter
	var navigation fyne.CanvasObject
	if back != nil {
		button := widget.NewButtonWithIcon("", icons.Back, back)
		button.Importance = widget.LowImportance
		navigation = button
	}
	var more fyne.CanvasObject
	if addVault != nil {
		more = newVaultOptions(addVault)
	}
	header := newPageHeader(navigation, nil, more)
	badge := newVaultIcon(info.Appearance, vaultIconLarge)
	var chooseAnotherAction fyne.CanvasObject
	if chooseAnother != nil {
		button := widget.NewButton("Choose another vault", chooseAnother)
		button.Importance = widget.LowImportance
		chooseAnotherAction = container.NewCenter(button)
	}
	fields := []fyne.CanvasObject{
		container.New(layout.NewCustomPaddedLayout(pawSize(pawSizeNamePagePadding), pawSize(pawSizeNamePagePadding), 0, 0), container.NewCenter(badge)),
		heading,
		contextPanel,
		form,
	}
	if chooseAnotherAction != nil {
		fields = append(fields, chooseAnotherAction)
	}
	fields = append(fields, container.NewBorder(nil, nil, activity, nil, message))
	content := container.NewVBox(fields...)
	return newSecondaryPage(header, nil, container.NewVScroll(content))
}

// newVaultOptions provides the shared menu for opening the Add vault page.
func newVaultOptions(addVault func()) *widget.Button {
	more := widget.NewButtonWithIcon("", icons.More, nil)
	more.Importance = widget.LowImportance
	menu := fyne.NewMenu("", fyne.NewMenuItem("Add vault", addVault))
	more.OnTapped = func() {
		widget.ShowPopUpMenuAtRelativePosition(menu, fyne.CurrentApp().Driver().CanvasForObject(more),
			fyne.NewPos(0, more.Size().Height), more)
	}
	return more
}
