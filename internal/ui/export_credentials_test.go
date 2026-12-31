// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/mobile"
	fynestorage "fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
)

// TestExportCredentialsViewDefaultsAndValidation checks format choices, password controls and consent.
func TestExportCredentialsViewDefaultsAndValidation(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	vault := testExportVault(t, "Personal")
	view := newExportCredentialsView(window, nil, vault, ExportCredentialsOptions{
		Back: func() {},
	})
	window.Resize(fyne.NewSize(400, 640))
	window.SetContent(view.View)

	require.Equal(t, []string{"Paw archive (.paw)", "Encrypted CXF (.cxf.age)", "Plaintext CXF (.cxf)"}, view.Mode.Options)
	require.False(t, view.Mode.Horizontal)
	require.Equal(t, exportPawLabel, view.Mode.Selected)
	require.Contains(t, auditTexts(window.Content()), "Encrypted backup including attachments and history.")
	require.Empty(t, view.Password.actions.Objects)
	require.True(t, view.Password.Entry.Password)
	require.True(t, view.Confirm.Password)
	require.True(t, view.ExportButton.Disabled())
	require.Contains(t, auditTexts(window.Content()), "Export vault")
	require.Nil(t, window.Canvas().Overlays().Top(), "the form is a view, not a modal")

	view.Password.Entry.SetText("export password")
	require.True(t, view.ExportButton.Disabled())
	require.True(t, view.Password.strength.Visible())
	view.Confirm.SetText("wrong")
	require.False(t, view.confirmError.Visible())
	view.Confirm.FocusLost()
	require.ErrorContains(t, view.Confirm.Validate(), "passwords do not match")
	require.True(t, view.confirmError.Visible())
	require.Equal(t, "Passwords do not match.", view.confirmError.Text)
	require.True(t, view.ExportButton.Disabled())
	view.Confirm.SetText("export password")
	require.NoError(t, view.Confirm.Validate(), "matching confirmation clears the error immediately")
	require.False(t, view.confirmError.Visible())
	require.False(t, view.ExportButton.Disabled())

	for _, entry := range []*widget.Entry{view.Password.Entry, &view.Confirm.Entry} {
		reveal, ok := entry.ActionItem.(fyne.Tappable)
		require.True(t, ok)
		test.Tap(reveal)
		require.False(t, entry.Password)
		test.Tap(reveal)
		require.True(t, entry.Password)
	}
	for _, object := range test.LaidOutObjects(window.Content()) {
		_, external := object.(*iconButton)
		require.False(t, external)
	}

	view.Mode.SetSelected(exportPlaintextLabel)
	require.Contains(t, auditTexts(window.Content()), "CXF document without encryption. Attachments are not supported.")
	require.Equal(t, storage.PlaintextExportWarning, view.warning.Text)
	require.False(t, view.passwordFields.Visible())
	require.True(t, view.warning.Visible())
	require.True(t, view.Consent.Visible())
	require.True(t, view.ExportButton.Disabled())
	test.Tap(view.Consent)
	require.False(t, view.ExportButton.Disabled())
	view.Mode.SetSelected(exportEncryptedLabel)
	require.Contains(t, auditTexts(window.Content()), "Password-encrypted CXF document. Attachments are not supported.")
	require.True(t, view.passwordFields.Visible())
	require.False(t, view.ExportButton.Disabled())
	view.Mode.SetSelected(exportPlaintextLabel)
	require.False(t, view.Consent.Checked, "plaintext consent resets when entering that mode")
	require.True(t, view.ExportButton.Disabled())
}

// TestExportCredentialsSavePickerUsesVaultNameAndCancelKeepsForm checks both CXF suggestions and cancellation.
func TestExportCredentialsSavePickerUsesVaultNameAndCancelKeepsForm(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	vault := testExportVault(t, "Personal.CxF.AgE")
	view := newExportCredentialsView(window, nil, vault, ExportCredentialsOptions{
		Back: func() {},
	})
	window.Resize(fyne.NewSize(DefaultWindowWidth, DefaultWindowHeight))
	window.SetContent(view.View)
	view.Mode.SetSelected(exportEncryptedLabel)
	view.Password.Entry.SetText("export password")
	view.Confirm.SetText("export password")
	test.Tap(view.ExportButton)

	picker := window.Canvas().Overlays().Top()
	require.NotNil(t, picker)
	require.Equal(t, fyne.NewSize(DefaultWindowWidth, DefaultWindowHeight), picker.Size())
	var filename *widget.Entry
	var cancel *widget.Button
	var fileLists int
	for _, object := range test.LaidOutObjects(picker) {
		switch object := object.(type) {
		case *widget.List:
			fileLists++
		case *widget.Entry:
			if strings.HasSuffix(object.Text, ".cxf.age") {
				filename = object
			}
		case *widget.Button:
			if object.Text == "Cancel" {
				cancel = object
			}
		}
	}
	require.NotNil(t, filename)
	require.Regexp(t, `^Personal-\d{8}-\d{6}\.cxf\.age$`, filename.Text)
	require.NotNil(t, cancel)
	require.GreaterOrEqual(t, fileLists, 2, "the picker should use list view for favorites and files")
	filename.SetText("renamed.cxf.age")
	test.Tap(cancel)

	require.Nil(t, window.Canvas().Overlays().Top())
	require.Same(t, view.View, window.Content())
	require.Equal(t, "export password", view.Password.Entry.Text)
	require.Equal(t, "export password", view.Confirm.Text)

	view.Mode.SetSelected(exportPlaintextLabel)
	test.Tap(view.Consent)
	test.Tap(view.ExportButton)
	require.Regexp(t, `^Personal-\d{8}-\d{6}\.cxf$`, archivePickerFilename(test.TopOverlay(t, window)))
	tapFilePickerButton(t, window, "Cancel")
	require.Same(t, view.View, window.Content())
}

// TestExportCredentialsRejectsAttachmentsBeforeOpeningPicker checks CXF preflight.
func TestExportCredentialsRejectsAttachmentsBeforeOpeningPicker(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	defer store.Close()
	vault := test.CreateVault(t, store, "Personal")
	item, err := model.NewNote("Note", "content")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, item))
	_, err = store.AddAttachment(vault, item.ID, "file.txt", strings.NewReader("payload"))
	require.NoError(t, err)

	view := newExportCredentialsView(window, store, vault, ExportCredentialsOptions{
		Back: func() {},
	})
	view.Mode.SetSelected(exportEncryptedLabel)
	view.Password.Entry.SetText("export password")
	view.Confirm.SetText("export password")
	test.Tap(view.ExportButton)
	require.Nil(t, window.Canvas().Overlays().Top(), "unsupported export must be rejected before opening a writer dialog")
	require.Contains(t, view.errorText.Text, "cannot include attachment files")
}

// TestPawExportOptionAcceptsAttachmentsAndOpensFolderPicker checks the desktop two-step workflow.
func TestPawExportOptionAcceptsAttachmentsAndOpensFolderPicker(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	defer store.Close()
	vault := test.CreateVault(t, store, "Personal")
	item, err := model.NewNote("Note", "content")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, item))
	_, err = store.AddAttachment(vault, item.ID, "file.txt", strings.NewReader("payload"))
	require.NoError(t, err)

	view := newExportCredentialsView(window, store, vault, ExportCredentialsOptions{
		Back: func() {},
	})
	parent := test.TempDir(t)
	require.NoError(t, os.Mkdir(filepath.Join(parent, "archives"), 0700))
	setFilePickerStartDirectory(t, parent)
	window.SetContent(view.View)
	require.Equal(t, exportPawLabel, view.Mode.Selected)
	view.Password.Entry.SetText("archive password")
	view.Confirm.SetText("archive password")
	var disabled bool
	fyne.DoAndWait(func() { disabled = view.ExportButton.Disabled() })
	require.False(t, disabled)
	test.Tap(view.ExportButton)
	var overlay fyne.CanvasObject
	var message string
	fyne.DoAndWait(func() {
		overlay = window.Canvas().Overlays().Top()
		message = view.errorText.Text
	})
	require.NotNil(t, overlay, "Paw archive export must ask for a folder without creating a file-save writer")
	require.Empty(t, message, "the Paw format preserves attachments")
	selectFilePickerItem(t, window, "archives")
	tapFilePickerButton(t, window, "Open")
	filenameDialog := test.TopOverlay(t, window)
	require.NotNil(t, test.FindButton(t, filenameDialog, "Export"))
	require.Regexp(t, `^Personal-\d{8}-\d{6}\.paw$`, archivePickerFilename(filenameDialog))
	test.TapUI(t, test.FindButton(t, filenameDialog, "Cancel"))
	require.Same(t, view.View, window.Content())
	require.Equal(t, "archive password", view.Password.Entry.Text)
	require.Equal(t, "archive password", view.Confirm.Text)
	files, err := os.ReadDir(filepath.Join(parent, "archives"))
	require.NoError(t, err)
	require.Empty(t, files)
}

// TestAndroidPawExportSavesDocument verifies that one file holds the encrypted vault and attachment.
func TestAndroidPawExportSavesDocument(t *testing.T) {
	test.NewSerializedTempApp(t)
	window := test.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	defer store.Close()
	vault := test.CreateVault(t, store, "Personal")
	item, err := model.NewNote("Note", "content")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, item))
	history, err := store.AddAttachment(vault, item.ID, "old.txt", strings.NewReader("historical"))
	require.NoError(t, err)
	attachment, err := store.AddAttachment(vault, item.ID, "file.txt", strings.NewReader("payload"))
	require.NoError(t, err)
	require.NoError(t, store.RemoveAttachment(vault, item.ID, history.ID))
	directory := test.TempDir(t)
	setFilePickerStartDirectory(t, directory)
	done := make(chan struct{})
	// onBack signals that the writer closed successfully.
	onBack := func() { close(done) }
	view := newExportCredentialsView(window, store, vault, ExportCredentialsOptions{Back: onBack})
	view.android = true
	window.Resize(fyne.NewSize(400, 640))
	window.SetContent(view.View)
	require.Equal(t, exportPawLabel, view.Mode.Selected)
	view.Password.Entry.SetText("archive password")
	view.Confirm.SetText("archive password")
	test.TapUI(t, view.ExportButton)
	picker := test.TopOverlay(t, window)
	require.NotNil(t, picker)
	filename := archivePickerFilename(picker)
	require.Regexp(t, `^Personal-\d{8}-\d{6}\.paw$`, filename)
	tapFilePickerButton(t, window, "Cancel")
	require.Same(t, view.View, window.Content())
	require.Equal(t, "archive password", view.Password.Entry.Text)
	require.Equal(t, "archive password", view.Confirm.Text)
	require.NoFileExists(t, filepath.Join(directory, filename))
	test.TapUI(t, view.ExportButton)
	filename = archivePickerFilename(test.TopOverlay(t, window))
	tapFilePickerButton(t, window, "Save")
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("archive export did not finish")
	}
	file, err := os.Open(filepath.Join(directory, filename))
	require.NoError(t, err)
	defer file.Close()
	backup, err := storage.ReadPawArchive(t.Context(), file, "archive password")
	require.NoError(t, err)
	defer backup.Close()
	require.Equal(t, "Personal", backup.Name)
	destination, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	defer destination.Close()
	restored, err := destination.Restore(t.Context(), backup, "Restored", "master password")
	require.NoError(t, err)
	path := filepath.Join(directory, "restored.txt")
	require.NoError(t, destination.SaveAttachment(restored, item.ID, attachment.ID, path))
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "payload", string(data))
}

// archivePickerFilename reads the suggested name from the save picker or desktop archive dialog.
func archivePickerFilename(picker fyne.CanvasObject) string {
	var filename string
	// readFilename inspects the visible entry on the UI thread.
	readFilename := func() {
		for _, object := range test.LaidOutObjects(picker) {
			if entry, ok := object.(*widget.Entry); ok {
				filename = entry.Text
				break
			}
		}
	}
	fyne.DoAndWait(readFilename)
	return filename
}

// archiveDocument simulates a provider that can fail during writing or closing.
type archiveDocument struct {
	uri      fyne.URI
	writeErr error
	closeErr error
	writes   int
	closes   int
}

// URI identifies the selected document.
func (d *archiveDocument) URI() fyne.URI { return d.uri }

// Write discards archive bytes unless the provider rejects the write.
func (d *archiveDocument) Write(p []byte) (int, error) {
	d.writes++
	if d.writeErr != nil {
		return 0, d.writeErr
	}
	return len(p), nil
}

// Close records each attempt to finalize the document.
func (d *archiveDocument) Close() error {
	d.closes++
	return d.closeErr
}

// TestAndroidPawExportErrorsKeepForm checks that detected failures never complete an export.
func TestAndroidPawExportErrorsKeepForm(t *testing.T) {
	test.NewSerializedTempApp(t)
	window := test.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	defer store.Close()
	vault := test.CreateVault(t, store, "Personal")
	view := newExportCredentialsView(window, store, vault, ExportCredentialsOptions{})
	window.SetContent(view.View)
	view.Mode.SetSelected(exportPawLabel)
	view.Password.Entry.SetText("password")
	view.Confirm.SetText("password")
	path := filepath.Join(test.TempDir(t), "wrong.txt")
	require.NoError(t, os.WriteFile(path, []byte("existing"), 0600))
	wrong := &archiveDocument{uri: fynestorage.NewFileURI(path)}
	view.exportSelectedFile(wrong, "password", exportPawLabel)
	require.Contains(t, view.errorText.Text, ".paw")
	require.Equal(t, 1, wrong.closes)
	require.Zero(t, wrong.writes)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "existing", string(data))
	writeErr := errors.New("write failed")
	closeErr := errors.New("close failed")
	uri, err := fynestorage.ParseURI("content://downloads/document/42")
	require.NoError(t, err)
	require.Equal(t, "content", uri.Scheme())
	for _, doc := range []*archiveDocument{
		{writeErr: writeErr},
		{closeErr: closeErr},
		{
			writeErr: writeErr,
			closeErr: closeErr,
		},
	} {
		doc.uri = uri
		// save starts the same worker as the Android picker.
		save := func() { view.exportSelectedFile(doc, "password", exportPawLabel) }
		fyne.DoAndWait(save)
		var message, password, confirmation string
		var busy bool
		// snapshot reads the result on the UI thread after the worker finishes.
		snapshot := func() {
			busy = view.busy
			message = view.errorText.Text
			password = view.Password.Entry.Text
			confirmation = view.Confirm.Text
		}
		// finished waits for the export controls to become available.
		finished := func() bool {
			fyne.DoAndWait(snapshot)
			return !busy
		}
		require.Eventually(t, finished, 10*time.Second, 10*time.Millisecond)
		require.Positive(t, doc.writes)
		require.Equal(t, 1, doc.closes)
		if doc.closeErr != nil {
			require.Contains(t, message, closeErr.Error())
		}
		if doc.writeErr != nil {
			require.Contains(t, message, writeErr.Error())
		}
		require.Equal(t, "password", password)
		require.Equal(t, "password", confirmation)
	}
}

func TestExportCredentialsBackClearsPasswords(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	vault := testExportVault(t, "Work")
	backCalls := 0
	view := newExportCredentialsView(window, nil, vault, ExportCredentialsOptions{
		Back: func() { backCalls++ },
	})
	view.Password.Entry.SetText("temporary")
	view.Confirm.SetText("temporary")

	view.leave()

	require.Equal(t, 1, backCalls)
	require.Empty(t, view.Password.Entry.Text)
	require.Empty(t, view.Confirm.Text)
}

// TestExportFilenameSanitizesUnsafeNames checks fallback names and normalized extensions.
func TestExportFilenameSanitizesUnsafeNames(t *testing.T) {
	now := time.Date(2026, 12, 26, 16, 9, 0, 0, time.Local)
	require.Equal(t, "vault-20261226-160900.cxf.age", suggestedExportFilename("../", exportEncryptedLabel, now))
	require.Equal(t, "vault-20261226-160900.cxf", suggestedExportFilename("CON", exportPlaintextLabel, now))
	require.Equal(t, "Work- Paw--20261226-160900.cxf.age", suggestedExportFilename("Work: Paw?", exportEncryptedLabel, now))
	require.Equal(t, "vault-20261226-160900.paw", suggestedExportFilename("../", exportPawLabel, now))
	require.Equal(t, "Personal-20261226-160900.paw", suggestedExportFilename("Personal.PAW", exportPawLabel, now))
	require.Equal(t, "Personal-20261226-160900.cxf.age", suggestedExportFilename("Personal.cxf", exportEncryptedLabel, now))
	require.Equal(t, "Personal-20261226-160900.cxf", suggestedExportFilename("Personal.cxf.age", exportPlaintextLabel, now))
	require.Equal(t, "Work-Projects- Paw--20261226-160900.cxf.age", suggestedExportFilename("Work/Projects: Paw?", exportEncryptedLabel, now))
	require.Equal(t, "custom.cxf.age", normalizeExportFilename("custom.cxf", false))
	require.Equal(t, "custom.cxf", normalizeExportFilename("custom.cxf.age", true))
}

// TestExportVaultActionOpensSecondaryView checks export navigation alongside browser settings and mobile password focus.
func TestExportVaultActionOpensSecondaryView(t *testing.T) {
	test.NewSerializedTempApp(t)
	window := test.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	defer store.Close()
	vault := test.CreateVault(t, store, "Personal")
	id := vault.Accounts[0].ID
	a := &app{
		win:     window,
		storage: store,
		vault:   vault,
		vaultID: id,
	}
	window.Resize(fyne.NewSize(320, 640))
	a.makeVaultActions()[0].Action()
	labels := auditTexts(window.Content())
	require.Contains(t, labels, "Security")
	require.Contains(t, labels, "Browser integration")
	require.Less(t, slices.Index(labels, "Browser integration"), slices.Index(labels, "Backup"))
	require.Less(t, slices.Index(labels, "Security"), slices.Index(labels, "Backup"))
	require.Less(t, slices.Index(labels, "Backup"), slices.Index(labels, "Export vault"))
	require.Less(t, slices.Index(labels, "Export vault"), slices.Index(labels, "Danger zone"))
	test.Tap(findNavigationRowButton(t, window.Content(), "Export vault"))
	for _, object := range test.LaidOutObjects(window.Content()) {
		if mode, ok := object.(*widget.RadioGroup); ok {
			mode.SetSelected(exportPlaintextLabel)
		}
	}
	require.Contains(t, auditTexts(window.Content()), storage.PlaintextExportWarning)
	test.TapUI(t, findUnlockBackButton(window.Content()))
	require.Contains(t, auditTexts(window.Content()), "Vault settings")
	require.Same(t, vault, a.vault)
	test.Tap(findNavigationRowButton(t, window.Content(), "Export vault"))
	require.Contains(t, auditTexts(window.Content()), "Encrypted backup including attachments and history.")

	require.Contains(t, auditTexts(window.Content()), "Export vault")
	var password *PasswordField
	var confirm *exportConfirmEntry
	for _, object := range test.LaidOutObjects(window.Content()) {
		_, isNavigation := object.(*Navigation)
		require.False(t, isNavigation, "secondary export view does not show bottom navigation")
		switch field := object.(type) {
		case *PasswordField:
			password = field
		case *exportConfirmEntry:
			confirm = field
		}
	}
	require.NotNil(t, password)
	require.NotNil(t, confirm)
	password.Entry.TouchDown(&mobile.TouchEvent{})
	require.Same(t, password.Entry, window.Canvas().Focused())
	password.Entry.SetText("export password")
	confirm.TouchDown(&mobile.TouchEvent{})
	require.Same(t, confirm, window.Canvas().Focused())
	require.Equal(t, mobile.PasswordKeyboard, confirm.Keyboard())
	confirm.SetText("export password")
	parent := test.TempDir(t)
	directory := filepath.Join(parent, "archives")
	require.NoError(t, os.Mkdir(directory, 0700))
	setFilePickerStartDirectory(t, parent)
	test.TapUI(t, test.FindButton(t, window.Content(), "Export…"))
	selectFilePickerItem(t, window, "archives")
	tapFilePickerButton(t, window, "Open")
	dialog := test.TopOverlay(t, window)
	for _, object := range test.LaidOutObjects(dialog) {
		if form, ok := object.(*widget.Form); ok {
			test.SetFormEntry(t, form, "File name", "custom")
		}
	}
	test.TapUI(t, test.FindButton(t, dialog, "Export"))
	// returned waits for the export worker to restore the settings page.
	returned := func() bool {
		return strings.Contains(test.WindowText(t, window), "Vault settings")
	}
	require.Eventually(t, returned, 10*time.Second, 10*time.Millisecond)
	require.FileExists(t, filepath.Join(directory, "custom.paw"))
	require.Empty(t, password.Entry.Text)
	require.Empty(t, confirm.Text)
	require.Same(t, vault, a.vault)
	require.Equal(t, id, a.settingsVaultID)
	require.Equal(t, id, a.vaultID)
	require.NotNil(t, findNavigationRowButton(t, window.Content(), "Change master password"))
	require.NotNil(t, findNavigationRowButton(t, window.Content(), "Delete vault"))
}

// TestExportFilenameUsesActiveVault checks all three suggestions at the same local time.
func TestExportFilenameUsesActiveVault(t *testing.T) {
	name := vaultName(testExportVault(t, "Personal"))
	now := time.Date(2026, 12, 26, 16, 9, 0, 0, time.Local)
	require.Equal(t, "Personal-20261226-160900.cxf.age", suggestedExportFilename(name, exportEncryptedLabel, now))
	require.Equal(t, "Personal-20261226-160900.cxf", suggestedExportFilename(name, exportPlaintextLabel, now))
	require.Equal(t, "Personal-20261226-160900.paw", suggestedExportFilename(name, exportPawLabel, now))
}

func testExportVault(t *testing.T, name string) *model.Vault {
	t.Helper()
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	vault, err := model.NewVault(key, name)
	require.NoError(t, err)
	return vault
}
