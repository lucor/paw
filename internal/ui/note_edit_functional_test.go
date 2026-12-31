// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"encoding/json/jsontext"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
)

// TestLoginNoteEditSavePersistsContentAndCredentialMetadata exercises Login editing through the app Save action.
func TestLoginNoteEditSavePersistsContentAndCredentialMetadata(t *testing.T) {
	for _, testCase := range []struct {
		name           string
		existing       bool
		initial        string
		submitted      string
		wantContent    string
		wantCredential bool
	}{
		{name: "unchanged content with title edit", existing: true, initial: "  first\n\tsecond  \n", submitted: "  first\n\tsecond  \n", wantContent: "  first\n\tsecond  \n", wantCredential: true},
		{name: "modified content", existing: true, initial: "old", submitted: "  changed\nline  \n", wantContent: "  changed\nline  \n", wantCredential: true},
		{name: "cleared content", existing: true, initial: "old", submitted: "", wantCredential: true},
		{name: "empty optional note stays absent", submitted: "", wantCredential: false},
		{name: "non-empty optional note is created", submitted: "new note", wantContent: "new note", wantCredential: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			item, err := model.NewLogin("Account", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			var noteRaw jsontext.Value
			if testCase.existing {
				noteRaw = test.NoteCredentialFixture(t, testCase.initial)
				item.Credentials = append(item.Credentials, noteRaw)
			}
			totp := jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha1","period":30,"digits":6,"future":{"keep":true}}`)
			item.Credentials = append(item.Credentials, totp)
			_, store, vault, window := openFunctionalEditor(t, item)
			setEditorTextAndSave(t, window, item.Title, testCase.submitted, true)

			loaded := loadFunctionalItem(t, store, vault, item.ID)
			require.Equal(t, "Renamed Account", loaded.Title)
			if testCase.name == "unchanged content with title edit" {
				require.Equal(t, noteRaw, loaded.Credentials[1], "an unchanged note retains its exact credential JSON")
			} else if !testCase.existing && testCase.wantCredential {
				note, index, err := loaded.Note()
				require.NoError(t, err)
				require.Equal(t, 2, index)
				require.Equal(t, cxf.FieldTypeString, note.Content.FieldType)
				require.Equal(t, testCase.wantContent, note.Content.Value)
			} else if !testCase.existing {
				_, index, err := loaded.Note()
				require.NoError(t, err)
				require.Equal(t, -1, index)
				require.Equal(t, totp, loaded.Credentials[1], "an absent optional note must leave unrelated credentials in order")
			} else if testCase.existing {
				note, index, err := loaded.Note()
				require.NoError(t, err)
				require.Equal(t, 1, index)
				require.Equal(t, testCase.wantContent, note.Content.Value)
				test.AssertNoteMetadata(t, note)
				test.AssertNoteUnknownMembers(t, loaded.Credentials[index], noteRaw)
			}
			if testCase.wantCredential {
				totpIndex := 1
				if testCase.existing {
					totpIndex = 2
				}
				require.Equal(t, totp, loaded.Credentials[totpIndex], "TOTP ordering and raw JSON remain intact")
				if testCase.wantContent != "" {
					requireDetailShowsContent(t, window, testCase.wantContent)
				}
			}
		})
	}
}

// TestStandaloneNoteEditSaveRetainsCredentialAndDisplaysContent exercises Note editing through the app Save action.
func TestStandaloneNoteEditSaveRetainsCredentialAndDisplaysContent(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		initial   string
		submitted string
		want      string
	}{
		{name: "empty note retains required credential", initial: "", submitted: "", want: ""},
		{name: "changed note metadata remains", initial: "old", submitted: "  updated\ncontent  \n", want: "  updated\ncontent  \n"},
		{name: "cleared note retains credential metadata", initial: "old", submitted: "", want: ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			item, err := model.NewNote("Memo", testCase.initial)
			require.NoError(t, err)
			raw := test.NoteCredentialFixture(t, testCase.initial)
			item.Credentials[0] = raw
			totp := jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha1","period":30,"digits":6}`)
			item.Credentials = append(item.Credentials, totp)
			_, store, vault, window := openFunctionalEditor(t, item)
			setEditorTextAndSave(t, window, item.Title, testCase.submitted, false)

			loaded := loadFunctionalItem(t, store, vault, item.ID)
			require.Equal(t, "Renamed Memo", loaded.Title)
			note, index, err := loaded.Note()
			require.NoError(t, err)
			require.Equal(t, 0, index, "the required note stays ahead of unrelated credentials")
			require.Equal(t, testCase.want, note.Content.Value)
			test.AssertNoteMetadata(t, note)
			require.Equal(t, totp, loaded.Credentials[1])
			if testCase.name == "empty note retains required credential" {
				require.Equal(t, raw, loaded.Credentials[0])
			} else {
				test.AssertNoteUnknownMembers(t, loaded.Credentials[0], raw)
			}
			if testCase.want != "" {
				requireDetailShowsContent(t, window, testCase.want)
			}
		})
	}
}

// openFunctionalEditor stores an item and opens its production edit view.
func openFunctionalEditor(t *testing.T, item *model.Item) (*app, *storage.FileStorage, *model.Vault, fyne.Window) {
	t.Helper()
	fynetest.NewTempApp(t)
	window := test.NewTempWindow(t, nil)
	store, err := storage.NewFileStorage(test.TempDir(t))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVault(t, store, "Personal", model.DefaultVaultAppearance())
	require.NoError(t, store.StoreItem(vault, item))
	a := &app{
		win:           window,
		storage:       store,
		vault:         vault,
		vaultID:       vault.Accounts[0].ID,
		settings:      model.NewDefaultSettings(),
		main:          container.NewScroll(nil),
		filter:        make(map[string]*vaultFilterOptions),
		unlockedVault: make(map[string]*model.Vault),
	}
	t.Cleanup(func() { fyne.DoAndWait(a.closeItemDetail) })
	t.Cleanup(func() { fyne.DoAndWait(a.closeCodesView) })
	fyne.DoAndWait(func() { a.showEditItemView(item, false) })
	return a, store, vault, window
}

// setEditorTextAndSave updates a form and activates its wired Save action on the UI thread.
func setEditorTextAndSave(t *testing.T, window fyne.Window, originalTitle, noteValue string, login bool) {
	t.Helper()
	var save *widget.Button
	var title *widget.Entry
	var note *widget.Entry
	fyne.DoAndWait(func() {
		for _, object := range fynetest.LaidOutObjects(window.Content()) {
			entry, ok := object.(*widget.Entry)
			if ok {
				if entry.MultiLine {
					note = entry
				} else if entry.Text == originalTitle {
					title = entry
				}
			}
			if button, ok := object.(*widget.Button); ok && button.Text == "Save" {
				save = button
			}
		}
	})
	require.NotNil(t, title)
	require.NotNil(t, note)
	require.NotNil(t, save)
	titleValue := "Renamed Memo"
	if login {
		titleValue = "Renamed Account"
	}
	fyne.DoAndWait(func() {
		title.SetText(titleValue)
		note.SetText(noteValue)
		fynetest.Tap(save)
	})
}

// loadFunctionalItem reloads an item from temporary encrypted storage.
func loadFunctionalItem(t *testing.T, store *storage.FileStorage, vault *model.Vault, id string) *model.Item {
	t.Helper()
	loadedVault, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	loaded, err := store.LoadItem(loadedVault, id)
	require.NoError(t, err)
	return loaded
}

// requireDetailShowsContent verifies that saved note content appears in the item detail.
func requireDetailShowsContent(t *testing.T, window fyne.Window, content string) {
	t.Helper()
	var detailText []string
	fyne.DoAndWait(func() { detailText = auditTexts(window.Content()) })
	visibleText := strings.ReplaceAll(strings.Join(detailText, "\n"), "\u00a0", " ")
	require.Contains(t, visibleText, content)
}
