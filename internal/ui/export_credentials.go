// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	fynestorage "fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/ui/assets/icons"
)

const (
	// exportPawLabel identifies the default encrypted backup.
	exportPawLabel = "Paw archive (" + storage.PawArchiveSuffix + ")"
	// exportEncryptedLabel identifies password-protected CXF.
	exportEncryptedLabel = "Encrypted CXF (" + storage.EncryptedCXFSuffix + ")"
	// exportPlaintextLabel identifies unencrypted CXF.
	exportPlaintextLabel = "Plaintext CXF (" + storage.PlaintextCXFSuffix + ")"
	// exportTimestampLayout keeps local suggestions sortable to the second.
	exportTimestampLayout = "20060102-150405"
	exportPasswordError   = "Enter an export password and matching confirmation."
	exportConsentError    = "Confirm that you understand the plaintext warning."
)

// exportCredentialsView manages export options and destination selection.
type exportCredentialsView struct {
	android bool
	window  fyne.Window
	store   *storage.FileStorage
	vault   *model.Vault
	back    func()

	View         fyne.CanvasObject
	Mode         *widget.RadioGroup
	Password     *PasswordField
	Confirm      *exportConfirmEntry
	Consent      *widget.Check
	ExportButton *widget.Button
	BackButton   *widget.Button

	description    *widget.Label
	passwordFields *fyne.Container
	confirmError   *widget.Label
	warning        *widget.Label
	errorText      *widget.Label
	busy           bool
	confirmTouched bool
}

// exportConfirmEntry reports when the user leaves the confirmation field.
type exportConfirmEntry struct {
	widget.Entry
	onFocusLost func()
}

// newExportConfirmEntry registers the visible field as the mobile focus target.
func newExportConfirmEntry() *exportConfirmEntry {
	// NewPasswordEntry would bind touch events to the inner entry permanently.
	e := &exportConfirmEntry{}
	e.Password = true
	e.Wrapping = fyne.TextWrap(fyne.TextTruncateClip)
	e.ExtendBaseWidget(e)
	return e
}

// FocusLost triggers confirmation validation after the entry loses focus.
func (e *exportConfirmEntry) FocusLost() {
	e.Entry.FocusLost()
	if e.onFocusLost != nil {
		e.onFocusLost()
	}
}

// ExportCredentialsOptions configures the credentials export view.
type ExportCredentialsOptions struct {
	Back                      func()
	PasswordEstimatorDisabled bool
}

// NewExportCredentialsView builds the dedicated export form for the active vault.
func NewExportCredentialsView(window fyne.Window, store *storage.FileStorage, vault *model.Vault, options ExportCredentialsOptions) fyne.CanvasObject {
	return newExportCredentialsView(window, store, vault, options).View
}

// newExportCredentialsView builds the export form and connects its validation controls.
func newExportCredentialsView(window fyne.Window, store *storage.FileStorage, vault *model.Vault, options ExportCredentialsOptions) *exportCredentialsView {
	v := &exportCredentialsView{
		android:  runtime.GOOS == "android",
		window:   window,
		store:    store,
		vault:    vault,
		back:     options.Back,
		Mode:     widget.NewRadioGroup([]string{exportPawLabel, exportEncryptedLabel, exportPlaintextLabel}, nil),
		Password: NewPasswordField(options.PasswordEstimatorDisabled),
		Confirm:  newExportConfirmEntry(),
	}
	v.Confirm.Validator = func(value string) error {
		if value != "" && value != v.Password.Entry.Text {
			return errors.New("passwords do not match")
		}
		return nil
	}
	v.Password.OnChanged = func(string) {
		if v.confirmTouched {
			v.updateConfirmationError()
		}
		v.updateExportButton()
	}
	v.confirmError = newErrorText("Passwords do not match.")
	v.confirmError.Hide()
	v.Confirm.onFocusLost = func() {
		v.confirmTouched = true
		v.updateConfirmationError()
	}
	v.Confirm.OnChanged = func(string) {
		v.updateConfirmationError()
		v.updateExportButton()
	}
	v.Mode.Horizontal = false
	v.Mode.Required = true
	v.description = newText("", captionStyle)
	v.passwordFields = container.NewVBox(
		newText("Export password", captionStyle),
		v.Password,
		newText("Confirm export password", captionStyle),
		v.Confirm,
		v.confirmError,
	)
	v.warning = newText(storage.PlaintextExportWarning, bodyStyle)
	v.warning.Hide()
	v.Consent = widget.NewCheck("I understand and want to export in plaintext", nil)
	v.Consent.OnChanged = func(bool) { v.updateExportButton() }
	v.Consent.Hide()
	v.errorText = newErrorText("")
	v.errorText.Hide()
	v.ExportButton = widget.NewButton("Export…", v.chooseDestination)
	v.ExportButton.Importance = widget.HighImportance

	v.BackButton = widget.NewButtonWithIcon("", icons.Back, v.leave)
	v.BackButton.Importance = widget.LowImportance
	header := newPageHeader(v.BackButton, newText("Export vault", titleStyle), nil)
	fields := container.NewVBox(v.Mode, v.description, v.passwordFields, v.warning, v.Consent, v.errorText)
	footer := container.NewVBox(v.ExportButton)
	v.View = newSecondaryPage(header, footer, container.NewVScroll(fields))
	v.Mode.OnChanged = v.modeChanged
	v.Mode.SetSelected(exportPawLabel)
	return v
}

func (v *exportCredentialsView) updateConfirmationError() {
	if v.Confirm.Text == "" || v.Confirm.Text == v.Password.Entry.Text {
		v.Confirm.SetValidationError(nil)
		v.confirmError.Hide()
		return
	}
	if v.confirmTouched {
		_ = v.Confirm.Validate()
		v.confirmError.Show()
	}
}

// modeChanged explains the format and resets consent whenever it changes.
func (v *exportCredentialsView) modeChanged(mode string) {
	switch mode {
	case exportPawLabel:
		v.description.SetText("Encrypted backup including attachments and history.")
	case exportEncryptedLabel:
		v.description.SetText("Password-encrypted CXF document. Attachments are not supported.")
	case exportPlaintextLabel:
		v.description.SetText("CXF document without encryption. Attachments are not supported.")
	}
	if mode == exportPlaintextLabel {
		v.passwordFields.Hide()
		v.warning.Show()
		v.Consent.SetChecked(false)
		v.Consent.Show()
	} else {
		v.passwordFields.Show()
		v.warning.Hide()
		v.Consent.Hide()
		v.Consent.SetChecked(false)
	}
	v.setError("")
	v.updateExportButton()
	if v.View != nil {
		v.View.Refresh()
	}
}

func (v *exportCredentialsView) updateExportButton() {
	if v.busy {
		v.ExportButton.Disable()
		v.Mode.Disable()
		v.Password.Entry.Disable()
		v.Confirm.Disable()
		v.Consent.Disable()
		v.BackButton.Disable()
		return
	}
	v.Mode.Enable()
	v.Password.Entry.Enable()
	v.Confirm.Enable()
	v.Consent.Enable()
	v.BackButton.Enable()
	if v.Mode.Selected == exportPlaintextLabel {
		if v.Consent.Checked {
			v.ExportButton.Enable()
		} else {
			v.ExportButton.Disable()
		}
		return
	}
	if v.Password.Entry.Text != "" && v.Password.Entry.Text == v.Confirm.Text {
		v.ExportButton.Enable()
	} else {
		v.ExportButton.Disable()
	}
}

// chooseDestination validates the selected format before opening the system picker.
func (v *exportCredentialsView) chooseDestination() {
	mode := v.Mode.Selected
	plaintext := mode == exportPlaintextLabel
	pawArchive := mode == exportPawLabel
	password := v.Password.Entry.Text
	if plaintext {
		if !v.Consent.Checked {
			v.setError(exportConsentError)
			return
		}
		password = ""
	} else if password == "" || password != v.Confirm.Text {
		v.setError(exportPasswordError)
		return
	}
	if !pawArchive {
		if err := storage.CheckExportSupported(context.Background(), v.store, v.vault); err != nil {
			v.setError(err.Error())
			return
		}
	}
	v.setError("")
	// Android SAF restricts directory access in Download. A single document
	// grant allows streaming there, but providers cannot guarantee atomic publication.
	if pawArchive && !v.android {
		v.choosePawDestination(password)
		return
	}

	// saveSelected uses the writer granted by the picker, including opaque Android document URIs.
	saveSelected := func(writer fyne.URIWriteCloser, err error) {
		if err != nil {
			if writer != nil {
				err = errors.Join(err, writer.Close())
			}
			v.setError(err.Error())
			return
		}
		if writer == nil {
			return
		}
		v.exportSelectedFile(writer, password, mode)
	}
	picker := dialog.NewFileSave(saveSelected, v.window)
	picker.SetFileName(suggestedExportFilename(vaultName(v.vault), mode, time.Now()))
	if pawArchive {
		picker.SetFilter(fynestorage.NewExtensionFileFilter([]string{storage.PawArchiveSuffix}))
	} else {
		picker.SetFilter(exportFileFilter{plaintext: plaintext})
	}
	configureFilePicker(picker)
	picker.Show()
}

func (v *exportCredentialsView) choosePawDestination(password string) {
	picker := dialog.NewFolderOpen(func(folder fyne.ListableURI, err error) {
		if err != nil {
			v.setError(err.Error())
			return
		}
		if folder == nil {
			return
		}
		if folder.Scheme() != "file" || folder.Path() == "" {
			v.setError("Choose a local destination folder.")
			return
		}
		v.showPawFilename(folder.Path(), password)
	}, v.window)
	configureFilePicker(picker)
	picker.Show()
}

// showPawFilename lets desktop users edit the suggested archive name before publication.
func (v *exportCredentialsView) showPawFilename(directory, password string) {
	filename := widget.NewEntry()
	filename.SetText(suggestedExportFilename(vaultName(v.vault), exportPawLabel, time.Now()))
	content := container.NewVBox(newText("Choose a name for the encrypted Paw archive.", bodyStyle), widget.NewForm(widget.NewFormItem("File name", filename)))
	dialog.NewCustomConfirm("Export Paw archive", "Export", "Cancel", content, func(confirm bool) {
		if !confirm {
			return
		}
		name := strings.TrimSpace(filename.Text)
		if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\\`) || filepath.Base(name) != name {
			v.setError("Enter a file name without a path.")
			return
		}
		path := filepath.Join(directory, normalizePawFilename(name))
		v.performPawExport(path, password)
	}, v.window).Show()
}

func (v *exportCredentialsView) performPawExport(path, password string) {
	v.busy = true
	v.ExportButton.SetText("Exporting…")
	v.updateExportButton()
	go func() {
		err := storage.ExportPawFile(context.Background(), v.store, v.vault, path, password)
		fyne.Do(func() {
			v.busy = false
			v.ExportButton.SetText("Export…")
			v.updateExportButton()
			if err != nil {
				v.setError(fmt.Sprintf("Export failed: %v", err))
				return
			}
			fyne.CurrentApp().SendNotification(&fyne.Notification{Title: "Paw", Content: "Paw archive exported successfully."})
			v.leave()
		})
	}()
}

// exportSelectedFile validates a selected document and transfers its writer to the export worker.
func (v *exportCredentialsView) exportSelectedFile(writer fyne.URIWriteCloser, password, mode string) {
	uri := writer.URI()
	if uri == nil {
		err := errors.Join(errors.New("the selected destination is unavailable"), writer.Close())
		v.setError(err.Error())
		return
	}
	if mode == exportPawLabel {
		// SAF may expose only an opaque document ID. Never derive a sibling
		// path or reopen the document when the user chose a different suffix.
		ext := filepath.Ext(uri.Name())
		if !strings.EqualFold(ext, storage.PawArchiveSuffix) && !(uri.Scheme() == "content" && ext == "") {
			err := errors.Join(errors.New("choose a file with the "+storage.PawArchiveSuffix+" extension"), writer.Close())
			v.setError(err.Error())
			return
		}
		v.performExport(writer, password, mode)
		return
	}
	filename := normalizeExportFilename(uri.Name(), mode == exportPlaintextLabel)
	if filename != uri.Name() {
		if err := writer.Close(); err != nil {
			v.setError(err.Error())
			return
		}
		if uri.Scheme() != "file" || uri.Path() == "" {
			v.setError("Choose a local file name with the correct export extension.")
			return
		}
		target := fynestorage.NewFileURI(filepath.Join(filepath.Dir(uri.Path()), filename))
		if err := os.Remove(uri.Path()); err != nil && !os.IsNotExist(err) {
			v.setError(fmt.Sprintf("Prepare export destination: %v", err))
			return
		}
		if exists, _ := fynestorage.Exists(target); exists {
			// overwrite opens the normalized file only after explicit confirmation.
			overwrite := func(ok bool) {
				if !ok {
					return
				}
				next, err := fynestorage.Writer(target)
				if err != nil {
					v.setError(err.Error())
					return
				}
				v.performExport(next, password, mode)
			}
			dialog.ShowConfirm("Overwrite?", "Are you sure you want to overwrite the file\n"+filename+"?", overwrite, v.window)
			return
		}
		next, err := fynestorage.Writer(target)
		if err != nil {
			v.setError(err.Error())
			return
		}
		v.performExport(next, password, mode)
		return
	}
	v.performExport(writer, password, mode)
}

// performExport writes the selected format and closes the document before reporting success.
func (v *exportCredentialsView) performExport(writer fyne.URIWriteCloser, password, mode string) {
	v.busy = true
	v.ExportButton.SetText("Exporting…")
	v.updateExportButton()
	ctx := context.Background()
	uri := writer.URI()
	// writeDocument keeps encryption and storage I/O off the UI thread.
	writeDocument := func() {
		var err error
		message := "Credentials exported successfully."
		if mode == exportPawLabel {
			err = storage.WritePawArchive(ctx, writer, v.store, v.vault, password)
			message = "Paw archive exported successfully."
		} else {
			err = storage.WriteExport(ctx, writer, v.store, v.vault, password, mode == exportPlaintextLabel)
		}
		err = errors.Join(err, writer.Close())
		if err != nil && mode != exportPawLabel && uri != nil && uri.Scheme() == "file" {
			_ = os.Remove(uri.Path())
		}
		// finish updates the form on the UI thread after the document is closed.
		finish := func() {
			v.busy = false
			v.ExportButton.SetText("Export…")
			v.updateExportButton()
			if err != nil {
				v.setError(fmt.Sprintf("Export failed: %v", err))
				return
			}
			fyne.CurrentApp().SendNotification(&fyne.Notification{
				Title:   "Paw",
				Content: message,
			})
			v.leave()
		}
		fyne.Do(finish)
	}
	go writeDocument()
}

func (v *exportCredentialsView) leave() {
	v.Password.Entry.SetText("")
	v.Confirm.SetText("")
	v.confirmTouched = false
	v.confirmError.Hide()
	if v.back != nil {
		v.back()
	}
}

func (v *exportCredentialsView) setError(message string) {
	if message == "" {
		v.errorText.Hide()
		v.errorText.SetText("")
	} else {
		v.errorText.SetText(message)
		v.errorText.Show()
	}
	if v.View != nil {
		v.View.Refresh()
	}
}

func vaultName(vault *model.Vault) string {
	if vault == nil {
		return "vault"
	}
	name, err := vault.Name()
	if err != nil {
		return "vault"
	}
	return name
}

// suggestedExportFilename inserts local time before the normalized extension.
// Names edited in a picker go through normalization alone.
func suggestedExportFilename(vaultName, mode string, now time.Time) string {
	name := sanitizeExportName(vaultName)
	var filename, suffix string
	switch mode {
	case exportPawLabel:
		filename = normalizePawFilename(name)
		suffix = storage.PawArchiveSuffix
	case exportPlaintextLabel:
		filename = normalizeExportFilename(name, true)
		suffix = storage.PlaintextCXFSuffix
	default:
		filename = normalizeExportFilename(name, false)
		suffix = storage.EncryptedCXFSuffix
	}
	return strings.TrimSuffix(filename, suffix) + "-" + now.Format(exportTimestampLayout) + suffix
}

// normalizePawFilename prepares a safe archive name for the desktop picker.
func normalizePawFilename(name string) string {
	name = sanitizeExportName(filepath.Base(name))
	if strings.EqualFold(name, ".") || strings.EqualFold(name, "..") {
		name = ""
	}
	if storage.ExportSuffix(name) == storage.PawArchiveSuffix {
		name = name[:len(name)-len(storage.PawArchiveSuffix)]
	}
	if name == "" {
		name = "vault"
	}
	return name + storage.PawArchiveSuffix
}

func sanitizeExportName(name string) string {
	name = strings.Trim(name, "./\\")
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`<>:"/\\|?*`, r) {
			return '-'
		}
		return r
	}, strings.TrimSpace(name))
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	base := strings.ToUpper(strings.SplitN(name, ".", 2)[0])
	reserved := base == "CON" || base == "PRN" || base == "AUX" || base == "NUL"
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9' {
		reserved = true
	}
	if name == "-" || reserved {
		return ""
	}
	return name
}

// normalizeExportFilename replaces a CXF suffix with the selected format in the picker.
func normalizeExportFilename(name string, plaintext bool) string {
	name = sanitizeExportName(filepath.Base(name))
	if strings.EqualFold(name, ".") || strings.EqualFold(name, "..") {
		name = ""
	}
	suffix := storage.ExportSuffix(name)
	if suffix == storage.EncryptedCXFSuffix || suffix == storage.PlaintextCXFSuffix {
		name = name[:len(name)-len(suffix)]
	}
	if name == "" {
		name = "vault"
	}
	if plaintext {
		return name + storage.PlaintextCXFSuffix
	}
	return name + storage.EncryptedCXFSuffix
}

type exportFileFilter struct{ plaintext bool }

// Matches accepts only the selected CXF format.
func (f exportFileFilter) Matches(uri fyne.URI) bool {
	suffix := storage.ExportSuffix(uri.Name())
	if f.plaintext {
		return suffix == storage.PlaintextCXFSuffix
	}
	return suffix == storage.EncryptedCXFSuffix
}
