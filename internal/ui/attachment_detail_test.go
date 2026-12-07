// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json/jsontext"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynestorage "fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
)

func TestAttachmentDetailDisplaysEmptyAndMultipleFiles(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)

	empty := newAttachmentDetailSection(window, attachmentDetailActions{})
	window.SetContent(empty)
	require.Contains(t, strings.Join(auditTexts(empty), "\n"), "Attachments · 0")
	require.Contains(t, strings.Join(auditTexts(empty), "\n"), "No attachments")
	require.NotNil(t, detailButton(empty, "Add"))

	files := []cxf.File{testAttachmentFile("same name.txt", 12), testAttachmentFile("same name.txt", 1024)}
	require.NotEqual(t, files[0].ID, files[1].ID)
	view := newAttachmentDetailSection(window, attachmentDetailActions{
		files:  files,
		save:   func(cxf.File) {},
		remove: func(cxf.File) {},
	})
	window.SetContent(view)
	texts := strings.Join(auditTexts(view), "\n")
	require.Contains(t, texts, "Attachments · 2")
	require.Contains(t, texts, "12 B")
	require.Contains(t, texts, "1.0 KiB")
	require.NotNil(t, detailIconButton(view, "Save same name.txt"))
	require.NotNil(t, detailIconButton(view, "Remove same name.txt"))
}

// TestApplicationItemDetailAttachments exercises attachment actions through the application item detail entry point.
func TestApplicationItemDetailAttachments(t *testing.T) {
	for _, kind := range []string{"login", "note"} {
		t.Run(kind, func(t *testing.T) {
			item := detailItemFixture(t, kind)
			application, window, store, vault := newAttachmentApplication(t, item)
			storedItem, err := store.LoadItem(vault, item.ID)
			require.NoError(t, err)

			view := showAttachmentItem(t, application, window, storedItem)
			texts := attachmentWindowText(t, window)
			require.Contains(t, texts, "Attachments · 0")
			require.Contains(t, texts, "No attachments")
			addButton := attachmentButton(t, view, "Add")
			require.NotNil(t, addButton)

			tapAttachmentObject(t, addButton)
			picker := attachmentPicker(t, window)
			require.NotNil(t, picker, "Add opens the attachment file picker")
			require.NotNil(t, attachmentButton(t, picker, "Cancel"))
			tapAttachmentObject(t, attachmentButton(t, picker, "Cancel"))
			files, err := store.ListAttachments(vault, item.ID)
			require.NoError(t, err)
			require.Empty(t, files, "cancelling Add leaves persisted attachments unchanged")

			const attachmentName = "account export.txt"
			_, err = store.AddAttachment(vault, item.ID, attachmentName, strings.NewReader("persisted attachment"))
			require.NoError(t, err)
			storedItem, err = store.LoadItem(vault, item.ID)
			require.NoError(t, err)
			view = showAttachmentItem(t, application, window, storedItem)
			texts = attachmentWindowText(t, window)
			require.Contains(t, texts, "Attachments · 1")
			require.Contains(t, texts, attachmentName)
			require.Contains(t, texts, "20 B")
			saveButton := attachmentIconButton(t, view, "Save "+attachmentName)
			require.NotNil(t, saveButton)
			removeButton := attachmentIconButton(t, view, "Remove "+attachmentName)
			require.NotNil(t, removeButton)

			tapAttachmentObject(t, saveButton)
			picker = attachmentPicker(t, window)
			require.NotNil(t, picker, "Save opens the attachment destination picker")
			require.NotNil(t, attachmentButton(t, picker, "Cancel"))
			tapAttachmentObject(t, attachmentButton(t, picker, "Cancel"))
			files, err = store.ListAttachments(vault, item.ID)
			require.NoError(t, err)
			require.Len(t, files, 1, "cancelling Save preserves the persisted attachment")

			tapAttachmentObject(t, removeButton)
			confirmation := attachmentPicker(t, window)
			require.Contains(t, attachmentObjectText(t, confirmation), "Remove attachment?")
			tapAttachmentObject(t, attachmentButton(t, confirmation, "Cancel"))
			files, err = store.ListAttachments(vault, item.ID)
			require.NoError(t, err)
			require.Len(t, files, 1, "cancelling removal preserves the persisted attachment")

			tapAttachmentObject(t, attachmentIconButton(t, view, "Remove "+attachmentName))
			confirmation = attachmentPicker(t, window)
			tapAttachmentObject(t, attachmentButton(t, confirmation, "Remove attachment"))
			files, err = store.ListAttachments(vault, item.ID)
			require.NoError(t, err)
			require.Empty(t, files, "confirming removal updates storage")
			texts = attachmentWindowText(t, window)
			require.Contains(t, texts, "Attachments · 0")
			require.Contains(t, texts, "No attachments")
		})
	}
}

// TestApplicationItemDetailAddsAttachmentThroughPicker verifies adding a real file from the item detail view.
func TestApplicationItemDetailAddsAttachmentThroughPicker(t *testing.T) {
	const attachmentName = "gui source.bin"
	attachmentContents := []byte{0x00, 0x01, 0x7f, 0x80, 0xff, 'P', 'a', 'w'}
	sourceDirectory := t.TempDir()
	sourcePath := filepath.Join(sourceDirectory, attachmentName)
	require.NoError(t, os.WriteFile(sourcePath, attachmentContents, 0o600))

	item := detailFixture(t)
	application, window, store, vault := newAttachmentApplication(t, item)
	item, err := store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	view := showAttachmentItem(t, application, window, item)
	setAttachmentPickerStartDirectory(t, sourceDirectory)
	addButton := attachmentButton(t, view, "Add")
	require.NotNil(t, addButton)
	tapAttachmentObject(t, addButton)
	picker := attachmentPicker(t, window)
	require.NotNil(t, picker)
	require.Contains(t, attachmentObjectText(t, picker), attachmentName)
	selectAttachmentPickerItem(t, window, attachmentName)
	tapAttachmentPickerButton(t, window, "Open")

	waitForAttachmentDetail(t, window, "Attachments · 1", "Adding attachment…")
	detailText := attachmentWindowText(t, window)
	require.Contains(t, detailText, attachmentName)
	require.Contains(t, detailText, formatAttachmentSize(uint64(len(attachmentContents))))

	files, err := store.ListAttachments(vault, item.ID)
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.Equal(t, attachmentName, files[0].Name)
	require.EqualValues(t, len(attachmentContents), files[0].DecryptedSize)
	decryptedDirectory, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	decryptedPath := filepath.Join(decryptedDirectory, "persisted attachment.bin")
	require.NoError(t, store.SaveAttachment(vault, item.ID, files[0].ID, decryptedPath))
	persistedContents, err := os.ReadFile(decryptedPath)
	require.NoError(t, err)
	require.Equal(t, attachmentContents, persistedContents)
}

// TestApplicationItemDetailSavesAttachmentThroughPicker verifies the Save action writes the exact attachment bytes to the chosen folder.
func TestApplicationItemDetailSavesAttachmentThroughPicker(t *testing.T) {
	const attachmentName = "saved attachment.bin"
	attachmentContents := []byte{0x00, 0x11, 0x7f, 0x80, 0xfe, 'P', 'a', 'w'}
	item := detailFixture(t)
	application, window, store, vault := newAttachmentApplication(t, item)
	_, err := store.AddAttachment(vault, item.ID, attachmentName, bytes.NewReader(attachmentContents))
	require.NoError(t, err)
	storedItem, err := store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	view := showAttachmentItem(t, application, window, storedItem)
	filesBefore, err := store.ListAttachments(vault, item.ID)
	require.NoError(t, err)
	require.Len(t, filesBefore, 1)

	destinationParent, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	destinationDirectory := filepath.Join(destinationParent, "chosen folder")
	require.NoError(t, os.Mkdir(destinationDirectory, 0o700))
	setAttachmentPickerStartDirectory(t, destinationParent)
	saveButton := attachmentIconButton(t, view, "Save "+attachmentName)
	require.NotNil(t, saveButton)
	tapAttachmentObject(t, saveButton)
	picker := attachmentPicker(t, window)
	require.NotNil(t, picker)
	require.Contains(t, attachmentObjectText(t, picker), filepath.Base(destinationDirectory))
	selectAttachmentPickerItem(t, window, filepath.Base(destinationDirectory))
	tapAttachmentPickerButton(t, window, "Open")
	filenameDialog := attachmentPicker(t, window)
	require.NotNil(t, filenameDialog)
	var filename string
	fyne.DoAndWait(func() {
		for _, object := range test.LaidOutObjects(filenameDialog) {
			if entry, ok := object.(*widget.Entry); ok {
				filename = entry.Text
				break
			}
		}
	})
	require.Equal(t, attachmentName, filename)
	tapAttachmentObject(t, attachmentButton(t, filenameDialog, "Save"))

	waitForAttachmentDetail(t, window, "Attachments · 1", "Saving attachment…")
	detailText := attachmentWindowText(t, window)
	require.Contains(t, detailText, item.Title)
	require.Contains(t, detailText, attachmentName)
	savedContents, err := os.ReadFile(filepath.Join(destinationDirectory, attachmentName))
	require.NoError(t, err)
	require.Equal(t, attachmentContents, savedContents)

	filesAfter, err := store.ListAttachments(vault, item.ID)
	require.NoError(t, err)
	require.Equal(t, filesBefore, filesAfter, "saving leaves the persisted attachment metadata unchanged")
}

// TestApplicationItemDetailUnsupportedAttachmentActions verifies unsupported items have no attachment controls in the application view.
func TestApplicationItemDetailUnsupportedAttachmentActions(t *testing.T) {
	for _, kind := range []string{"password", "ssh", "api_key"} {
		t.Run(kind, func(t *testing.T) {
			var item *model.Item
			switch kind {
			case "api_key":
				item = apiKeyEditorFixture(t)
			default:
				item = detailItemFixture(t, kind)
			}
			application, window, store, vault := newAttachmentApplication(t, item)
			storedItem, err := store.LoadItem(vault, item.ID)
			require.NoError(t, err)
			view := showAttachmentItem(t, application, window, storedItem)
			texts := attachmentWindowText(t, window)
			require.Contains(t, texts, storedItem.Title)
			require.NotContains(t, texts, "Attachments")
			require.Nil(t, attachmentButton(t, view, "Add"))
			require.Nil(t, attachmentIconButton(t, view, "Save account export.txt"))
			require.Nil(t, attachmentIconButton(t, view, "Remove account export.txt"))
		})
	}
}

// TestApplicationHistoricalDetailHasNoAttachmentActions exercises read-only attachment behavior through the history entry point.
func TestApplicationHistoricalDetailHasNoAttachmentActions(t *testing.T) {
	item := detailFixture(t)
	application, window, store, vault := newAttachmentApplication(t, item)
	_, err := store.AddAttachment(vault, item.ID, "historical attachment.txt", strings.NewReader("history payload"))
	require.NoError(t, err)
	storedItem, err := store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	history := addHistorySnapshotForUI(t, storedItem)
	require.NoError(t, store.StoreItem(vault, storedItem))
	expected := history.Entries[len(history.Entries)-1]
	historicalItem := model.Item{Item: expected.Item}
	historicalFiles, err := historicalItem.Files()
	require.NoError(t, err)
	require.Len(t, historicalFiles, 1, "the historical item contains attachment metadata")
	fyne.DoAndWait(func() {
		application.showHistoricalItemDetail(item.ID, len(history.Entries)-1, expected, nil)
	})
	view := attachmentWindowContent(t, window)
	texts := attachmentObjectText(t, view)
	require.Contains(t, texts, expected.Item.Title)
	require.Contains(t, texts, "History · "+formatDetailTimestamp(expected.CapturedAt))
	require.NotNil(t, attachmentButton(t, view, "Restore"))
	require.NotContains(t, texts, "Attachments")
	require.NotContains(t, texts, "historical attachment.txt")
	require.Nil(t, attachmentButton(t, view, "Add"))
	require.Nil(t, attachmentIconButton(t, view, "Save historical attachment.txt"))
	require.Nil(t, attachmentIconButton(t, view, "Remove historical attachment.txt"))
}

// newAttachmentApplication stores an item and opens a test app connected to its temporary vault.
func newAttachmentApplication(t *testing.T, item *model.Item) (*app, fyne.Window, *storage.FileStorage, *model.Vault) {
	t.Helper()
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	vault := test.CreateVault(t, store, "Personal")
	require.NoError(t, store.StoreItem(vault, item))
	application := &app{
		win:           window,
		main:          container.NewVScroll(widget.NewLabel("Vault")),
		state:         &model.AppState{Settings: model.NewDefaultSettings()},
		storage:       store,
		unlockedVault: map[string]*model.Vault{vault.Accounts[0].ID: vault},
		vault:         vault,
		vaultID:       vault.Accounts[0].ID,
		filter:        map[string]*vaultFilterOptions{},
	}
	t.Cleanup(func() {
		application.closeItemDetail()
		require.NoError(t, store.Close())
	})
	return application, window, store, vault
}

// showAttachmentItem opens a persisted item through the application's GUI entry point.
func showAttachmentItem(t *testing.T, application *app, window fyne.Window, item *model.Item) fyne.CanvasObject {
	t.Helper()
	var view fyne.CanvasObject
	fyne.DoAndWait(func() {
		application.showItemView(item)
		view = window.Content()
	})
	return view
}

// attachmentWindowContent captures the current window content on the Fyne UI thread.
func attachmentWindowContent(t *testing.T, window fyne.Window) fyne.CanvasObject {
	t.Helper()
	var content fyne.CanvasObject
	fyne.DoAndWait(func() { content = window.Content() })
	return content
}

// attachmentObjectText collects visible labels on the Fyne UI thread.
func attachmentObjectText(t *testing.T, object fyne.CanvasObject) string {
	t.Helper()
	var text string
	fyne.DoAndWait(func() { text = strings.Join(auditTexts(object), "\n") })
	return text
}

// attachmentWindowText returns the visible text in the current window content.
func attachmentWindowText(t *testing.T, window fyne.Window) string {
	t.Helper()
	return attachmentObjectText(t, attachmentWindowContent(t, window))
}

// attachmentButton finds a text button in a Fyne view on the UI thread.
func attachmentButton(t *testing.T, view fyne.CanvasObject, label string) *widget.Button {
	t.Helper()
	var button *widget.Button
	fyne.DoAndWait(func() { button = detailButton(view, label) })
	return button
}

// attachmentIconButton finds an icon button by its accessible label on the UI thread.
func attachmentIconButton(t *testing.T, view fyne.CanvasObject, label string) *iconButton {
	t.Helper()
	var button *iconButton
	fyne.DoAndWait(func() { button = detailIconButton(view, label) })
	return button
}

// tapAttachmentObject sends a Fyne test tap on the UI thread.
func tapAttachmentObject(t *testing.T, object fyne.Tappable) {
	t.Helper()
	require.NotNil(t, object)
	fyne.DoAndWait(func() { test.Tap(object) })
}

// attachmentPicker returns the top overlay from the current Fyne window.
func attachmentPicker(t *testing.T, window fyne.Window) fyne.CanvasObject {
	t.Helper()
	var picker fyne.CanvasObject
	fyne.DoAndWait(func() { picker = window.Canvas().Overlays().Top() })
	return picker
}

// setAttachmentPickerStartDirectory makes the Fyne picker open in a test-owned folder.
func setAttachmentPickerStartDirectory(t *testing.T, directory string) {
	t.Helper()
	fyne.CurrentApp().Preferences().SetString("fyne:fileDialogLastFolder", fynestorage.NewFileURI(directory).String())
}

// selectAttachmentPickerItem selects a row in the production Fyne file picker.
func selectAttachmentPickerItem(t *testing.T, window fyne.Window, name string) {
	t.Helper()
	var matches int
	fyne.DoAndWait(func() {
		picker := window.Canvas().Overlays().Top()
		for _, object := range test.LaidOutObjects(picker) {
			list, ok := object.(*widget.List)
			if !ok {
				continue
			}
			for index := 0; index < list.Length(); index++ {
				item := list.CreateItem()
				list.UpdateItem(index, item)
				for _, label := range auditTexts(item) {
					if label == name {
						matches++
						list.Select(index)
					}
				}
			}
		}
	})
	require.Equal(t, 1, matches, "the picker has one matching item")
}

// tapAttachmentPickerButton taps a button in the current file picker or confirmation dialog.
func tapAttachmentPickerButton(t *testing.T, window fyne.Window, label string) {
	t.Helper()
	picker := attachmentPicker(t, window)
	tapAttachmentObject(t, attachmentButton(t, picker, label))
}

// waitForAttachmentDetail waits for an asynchronous attachment transfer to return to the item detail.
func waitForAttachmentDetail(t *testing.T, window fyne.Window, expected, progress string) {
	t.Helper()
	require.Eventually(t, func() bool {
		text := attachmentWindowText(t, window)
		return strings.Contains(text, expected) && !strings.Contains(text, progress)
	}, 5*time.Second, 10*time.Millisecond)
}

func TestAttachmentDetailRowFitsNarrowWindow(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	window.Resize(fyne.NewSize(320, 640))
	filename := strings.Repeat("long-", 20) + ".txt"
	view := newAttachmentDetailSection(window, attachmentDetailActions{
		files: []cxf.File{testAttachmentFile(filename, 1024)},
	})
	window.SetContent(view)

	var name, size *widget.Label
	for _, object := range test.LaidOutObjects(view) {
		label, ok := object.(*widget.Label)
		if !ok {
			continue
		}
		switch label.Text {
		case filename:
			name = label
		case "1.0 KiB":
			size = label
		}
	}
	require.NotNil(t, name)
	require.NotNil(t, size)
	require.Equal(t, fyne.TextTruncateEllipsis, name.Truncation)
	require.Less(t, name.Position().Y, size.Position().Y)
}

func TestAttachmentDetailActionsAndRemoveConfirmation(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	file := testAttachmentFile("report.pdf", 4)
	var added bool
	var saved, removed string
	view := newAttachmentDetailSection(window, attachmentDetailActions{
		files: []cxf.File{file},
		add:   func() { added = true },
		save:  func(selected cxf.File) { saved = selected.ID },
		remove: func(selected cxf.File) {
			removed = selected.ID
		},
	})
	window.SetContent(view)
	window.Resize(fyne.NewSize(420, 640))
	test.Tap(detailButton(view, "Add"))
	require.True(t, added)
	test.Tap(detailIconButton(view, "Save report.pdf"))
	require.Equal(t, file.ID, saved)
	test.Tap(detailIconButton(view, "Remove report.pdf"))
	require.Contains(t, strings.Join(auditTexts(window.Canvas().Overlays().Top()), "\n"), "Remove attachment?")
	test.Tap(detailButton(window.Canvas().Overlays().Top(), "Cancel"))
	require.Empty(t, removed)
	test.Tap(detailIconButton(view, "Remove report.pdf"))
	test.Tap(detailButton(window.Canvas().Overlays().Top(), "Remove attachment"))
	require.Equal(t, file.ID, removed)
}

func TestAttachmentSaveFilenameRejectsPaths(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	saved := ""
	showAttachmentFilename(window, t.TempDir(), "report.pdf", func(path string) { saved = path })
	form := window.Canvas().Overlays().Top()
	var filename *widget.Entry
	for _, object := range test.LaidOutObjects(form) {
		if entry, ok := object.(*widget.Entry); ok {
			filename = entry
		}
	}
	require.NotNil(t, filename)
	filename.SetText("../outside.pdf")
	test.Tap(detailButton(form, "Save"))
	require.Empty(t, saved)
	require.NotNil(t, window.Canvas().Overlays().Top(), "invalid names must show an error")
}

func TestAttachmentPickersCanBeCancelled(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	selected := false
	chooseAttachmentFile(window, func(fyne.URIReadCloser) { selected = true })
	test.Tap(detailButton(window.Canvas().Overlays().Top(), "Cancel"))
	require.False(t, selected)

	saved := false
	chooseAttachmentDestination(window, testAttachmentFile("report.pdf", 1), func(string) { saved = true })
	test.Tap(detailButton(window.Canvas().Overlays().Top(), "Cancel"))
	require.False(t, saved)
}

func TestAttachmentDetailActionsAreLimitedToNoteAndLogin(t *testing.T) {
	application := &app{}
	for _, kind := range []string{"note", "login"} {
		actions, err := application.attachmentDetailActions(detailItemFixture(t, kind), func() {})
		require.NoError(t, err)
		require.NotNil(t, actions)
	}
	for _, kind := range []string{"password", "ssh"} {
		actions, err := application.attachmentDetailActions(detailItemFixture(t, kind), func() {})
		require.NoError(t, err)
		require.Nil(t, actions)
	}
}

func TestAttachmentRemoveFailureIsReported(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	vault := test.CreateVault(t, store, "Personal")
	item := detailFixture(t)
	require.NoError(t, store.StoreItem(vault, item))
	_, err = store.AddAttachment(vault, item.ID, "report.pdf", strings.NewReader("content"))
	require.NoError(t, err)
	item, err = store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	application := &app{win: window, storage: store, vault: vault}
	actions, err := application.attachmentDetailActions(item, func() {})
	require.NoError(t, err)
	require.NoError(t, store.Close())

	view := newAttachmentDetailSection(window, *actions)
	window.SetContent(view)
	test.Tap(detailIconButton(view, "Remove report.pdf"))
	test.Tap(detailButton(window.Canvas().Overlays().Top(), "Remove attachment"))
	message := strings.Join(auditTexts(window.Canvas().Overlays().Top()), "\n")
	require.Contains(t, message, "storage.lock")
	require.Contains(t, message, "file already closed")
}

func TestAttachmentTransferDefersVaultLockUntilTransferCompletes(t *testing.T) {
	test.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	defer store.Close()
	vault := test.CreateVault(t, store, "Personal")
	application := &app{
		win:           window,
		main:          container.NewVScroll(widget.NewLabel("vault")),
		storage:       store,
		vault:         vault,
		vaultID:       vault.Accounts[0].ID,
		unlockedVault: map[string]*model.Vault{vault.Accounts[0].ID: vault},
	}
	application.beginAttachmentTransfer("Adding attachment…")
	var busyText string
	fyne.DoAndWait(func() { busyText = strings.Join(auditTexts(window.Content()), "\n") })
	require.Contains(t, busyText, "Adding attachment…")
	application.lockVault()
	require.Same(t, vault, application.vault, "the active vault remains available to the in-flight storage operation")
	require.True(t, application.pendingLock)
	require.True(t, application.finishAttachmentTransfer())
	require.Nil(t, application.vault)
	var content fyne.CanvasObject
	var unlocked bool
	fyne.DoAndWait(func() {
		content = window.Content()
		_, unlocked = application.main.Content.(*UnlockVault)
	})
	require.Same(t, application.main, content)
	require.True(t, unlocked, "a deferred lock must return to the locked vault screen")
}

func TestFormatAttachmentSize(t *testing.T) {
	require.Equal(t, "0 B", formatAttachmentSize(0))
	require.Equal(t, "1023 B", formatAttachmentSize(1023))
	require.Equal(t, "1.0 KiB", formatAttachmentSize(1024))
	require.Equal(t, "1.0 MiB", formatAttachmentSize(1<<20))
}

func TestSavingStaleEditorPreservesAttachmentsAddedLater(t *testing.T) {
	a, _, store, item := newHistoryAppFixture(t)
	proposed := *item
	proposed.Title = "Edited title"
	_, err := store.AddAttachment(a.vault, item.ID, "new attachment.txt", strings.NewReader("content"))
	require.NoError(t, err)

	a.saveEditedItem(&proposed, false)
	updated, err := store.LoadItem(a.vault, item.ID)
	require.NoError(t, err)
	require.Equal(t, "Edited title", updated.Title)
	files, err := updated.Files()
	require.NoError(t, err)
	require.Len(t, files, 1)
	require.Equal(t, "new attachment.txt", files[0].Name)
}

func TestSavingUnchangedEditorKeepsCredentialOrderAndHistory(t *testing.T) {
	a, _, store, item := newHistoryAppFixture(t)
	_, err := store.AddAttachment(a.vault, item.ID, "file.txt", strings.NewReader("content"))
	require.NoError(t, err)
	current, err := store.LoadItem(a.vault, item.ID)
	require.NoError(t, err)
	current.Credentials = append(current.Credentials, jsontext.Value(`{"type":"note","content":{"fieldType":"string","value":"additional note"}}`))
	require.NoError(t, store.StoreItem(a.vault, current))
	before, err := current.StateHash()
	require.NoError(t, err)
	proposed := *current
	a.saveEditedItem(&proposed, false)
	stored, err := store.LoadItem(a.vault, item.ID)
	require.NoError(t, err)
	after, err := stored.StateHash()
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Equal(t, current.Credentials, stored.Credentials)
}

func testAttachmentFile(name string, size uint64) cxf.File {
	digest := sha256.Sum256(nil)
	idBytes := make([]byte, 16)
	for index := range idBytes {
		idBytes[index] = byte(size >> (uint(index) * 8))
	}
	return cxf.File{
		Type:          cxf.CredentialTypeFile,
		ID:            base64.RawURLEncoding.EncodeToString(idBytes),
		Name:          name,
		DecryptedSize: size,
		IntegrityHash: base64.RawURLEncoding.EncodeToString(digest[:]),
	}
}
