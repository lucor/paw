package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
)

func TestNoteEditorRejectsDuplicateRenameWithoutChangingItemOrHistory(t *testing.T) {
	item, err := model.NewNote("Original", "contents")
	require.NoError(t, err)
	a, store, vault, window := openFunctionalEditor(t, item)
	originalAppModified := a.state.Modified
	duplicate, err := model.NewNote("Taken", "other")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, duplicate))
	original := loadFunctionalItem(t, store, vault, item.ID)
	originalHash, err := original.StateHash()
	require.NoError(t, err)
	originalHistory, err := original.History()
	require.NoError(t, err)

	var title *widget.Entry
	var save *widget.Button
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(window.Content()) {
			if entry, ok := object.(*widget.Entry); ok && !entry.MultiLine {
				title = entry
			}
			if button, ok := object.(*widget.Button); ok && button.Text == "Save" {
				save = button
			}
		}
		title.SetText("Taken")
		fynetest.Tap(save)
	})
	var overlay fyne.CanvasObject
	var editor fyne.CanvasObject
	fyne.DoAndWait(func() {
		overlay = window.Canvas().Overlays().Top()
		editor = window.Content()
	})
	require.NotNil(t, overlay, "duplicate rename should show the existing error dialog")
	require.Contains(t, test.ObjectText(t, overlay), "same name already exists")
	require.Contains(t, test.ObjectText(t, editor), "Edit note", "the editor remains open")
	after := loadFunctionalItem(t, store, vault, item.ID)
	afterHash, err := after.StateHash()
	require.NoError(t, err)
	require.Equal(t, originalHash, afterHash)
	afterHistory, err := after.History()
	require.NoError(t, err)
	require.Equal(t, originalHistory, afterHistory)
	require.Equal(t, originalAppModified, a.state.Modified, "rejected rename must not update application state")

	// Close the error dialog and save an available title through the same editor.
	test.TapUI(t, test.FindButton(t, overlay, "OK"))
	fyne.DoAndWait(func() {
		title.SetText("Available")
		fynetest.Tap(save)
	})
	require.Equal(t, "Available", loadFunctionalItem(t, store, vault, item.ID).Title)
}

func TestNoteEditorAllowsUnchangedLegacyDuplicateTitle(t *testing.T) {
	first, err := model.NewNote("Legacy duplicate", "first")
	require.NoError(t, err)
	_, store, vault, window := openFunctionalEditor(t, first)
	second, err := model.NewNote("Legacy duplicate", "second")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, second))

	var note *widget.Entry
	var save *widget.Button
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(window.Content()) {
			if entry, ok := object.(*widget.Entry); ok && entry.MultiLine {
				note = entry
			}
			if button, ok := object.(*widget.Button); ok && button.Text == "Save" {
				save = button
			}
		}
		note.SetText("edited")
		fynetest.Tap(save)
	})
	updated := loadFunctionalItem(t, store, vault, first.ID)
	require.Equal(t, "Legacy duplicate", updated.Title)
	credential, _, err := updated.Note()
	require.NoError(t, err)
	require.Equal(t, "edited", credential.Content.Value)
}

func TestAPIKeyEditorRejectsDuplicateCreation(t *testing.T) {
	application, window, store, vault := newFunctionalVaultApp(t)
	existing, err := model.NewAPIKey("Taken", test.APIKeyCredentialFixture())
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, existing))
	openAPIKeyAddForm(t, application, window)
	form := test.FindForm(t, test.WindowContent(t, window))
	test.SetFormEntry(t, form, "Title", "Taken")
	test.SetFormEntry(t, form, "API key", "secret")
	test.TapUI(t, test.FindButton(t, test.WindowContent(t, window), "Save"))
	require.Contains(t, test.ObjectText(t, test.TopOverlay(t, window)), "same name already exists")
	require.Contains(t, test.WindowText(t, window), "New API key")
	items, err := vault.FilterItems("Taken", model.APIKeyItemType)
	require.NoError(t, err)
	require.Len(t, items, 1)
}
