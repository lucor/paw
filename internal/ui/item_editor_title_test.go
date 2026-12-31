// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package ui

import (
	"context"
	"testing"

	fynetest "fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
)

func TestItemEditorsRequireTitleBeforeSave(t *testing.T) {
	fynetest.NewTempApp(t)
	settings := model.NewDefaultSettings()
	settings.FaviconDownloader.Disabled = true
	passwordSettings := model.PasswordSettings{Mode: paw.CustomPassword}
	login, err := model.NewLogin("Existing login", "name@example.com", "secret", passwordSettings)
	require.NoError(t, err)
	password, err := model.NewPassword("Existing password", "secret", passwordSettings)
	require.NoError(t, err)
	note, err := model.NewNote("Existing note", "note")
	require.NoError(t, err)
	ssh, err := model.NewSSHKey("Existing SSH key", sshDetailFixtureKey(t), "", passwordSettings)
	require.NoError(t, err)
	apiKey, err := model.NewAPIKey("Existing API key", cxf.APIKey{Type: cxf.CredentialTypeAPIKey})
	require.NoError(t, err)
	creditCard, err := model.NewCreditCard("Existing credit card", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard})
	require.NoError(t, err)
	wifi, err := model.NewWiFi("Existing Wi-Fi", cxf.WiFi{Type: cxf.CredentialTypeWiFi})
	require.NoError(t, err)

	editors := []struct {
		name   string
		typeID model.ItemType
		item   *model.Item
		new    func(*model.Item, bool) (*EditorTitleState, error)
	}{
		{name: "login", typeID: model.LoginItemType, item: login, new: func(item *model.Item, isNew bool) (*EditorTitleState, error) {
			e, err := NewLoginEditor(context.Background(), item, LoginEditorOptions{
				IsNew:             isNew,
				FaviconDownloader: settings.FaviconDownloader,
			})
			if err != nil {
				return nil, err
			}
			return &EditorTitleState{e.Title, e.SaveButton, e.UpdatedItem, e.HasValidationErrors}, nil
		}},
		{name: "password", typeID: model.PasswordItemType, item: password, new: func(item *model.Item, isNew bool) (*EditorTitleState, error) {
			e, err := NewPasswordEditor(item, PasswordEditorOptions{
				IsNew: isNew,
			})
			if err != nil {
				return nil, err
			}
			return &EditorTitleState{e.Title, e.SaveButton, e.UpdatedItem, e.HasValidationErrors}, nil
		}},
		{name: "note", typeID: model.NoteItemType, item: note, new: func(item *model.Item, isNew bool) (*EditorTitleState, error) {
			e, err := NewNoteEditor(item, isNew)
			if err != nil {
				return nil, err
			}
			return &EditorTitleState{e.Title, e.SaveButton, e.UpdatedItem, e.HasValidationErrors}, nil
		}},
		{name: "ssh", typeID: model.SSHKeyItemType, item: ssh, new: func(item *model.Item, isNew bool) (*EditorTitleState, error) {
			e, err := NewSSHKeyEditor(item, isNew)
			if err != nil {
				return nil, err
			}
			return &EditorTitleState{e.Title, e.SaveButton, e.UpdatedItem, e.HasValidationErrors}, nil
		}},
		{name: "api key", typeID: model.APIKeyItemType, item: apiKey, new: func(item *model.Item, isNew bool) (*EditorTitleState, error) {
			e, err := NewAPIKeyEditor(item, isNew)
			if err != nil {
				return nil, err
			}
			return &EditorTitleState{e.Title, e.SaveButton, e.UpdatedItem, e.HasValidationErrors}, nil
		}},
		{name: "credit card", typeID: model.CreditCardItemType, item: creditCard, new: func(item *model.Item, isNew bool) (*EditorTitleState, error) {
			e, err := NewCreditCardEditor(item, isNew)
			if err != nil {
				return nil, err
			}
			return &EditorTitleState{e.Title, e.SaveButton, e.UpdatedItem, e.HasValidationErrors}, nil
		}},
		{name: "Wi-Fi", typeID: model.WiFiItemType, item: wifi, new: func(item *model.Item, isNew bool) (*EditorTitleState, error) {
			e, err := NewWiFiEditor(item, isNew)
			if err != nil {
				return nil, err
			}
			return &EditorTitleState{e.Title, e.SaveButton, e.UpdatedItem, e.HasValidationErrors}, nil
		}},
	}
	for _, tc := range editors {
		t.Run(tc.name, func(t *testing.T) {
			template, err := newItemTemplate(tc.typeID)
			require.NoError(t, err)
			require.Empty(t, template.Title)
			created, err := tc.new(template, true)
			require.NoError(t, err)
			require.Empty(t, created.title.Text)
			require.True(t, created.save.Disabled())
			_, err = created.saveItem()
			require.EqualError(t, err, "title is required")
			require.True(t, created.hasErrors())
			created.title.SetText(" \t ")
			require.True(t, created.save.Disabled())
			require.True(t, created.hasErrors())
			created.title.SetText(" /New//item/ ")
			require.False(t, created.save.Disabled())
			require.False(t, created.hasErrors())
			updated, err := created.saveItem()
			require.NoError(t, err)
			require.Equal(t, " /New//item/ ", updated.Title)

			edited, err := tc.new(tc.item, false)
			require.NoError(t, err)
			require.Equal(t, tc.item.Title, edited.title.Text)
			require.False(t, edited.save.Disabled())
		})
	}
}

func TestNewItemEditorStartsWithTitleFocused(t *testing.T) {
	driver := fynetest.NewApp()
	t.Cleanup(driver.Quit)
	window := driver.NewWindow("Paw")
	t.Cleanup(window.Close)
	item, err := newItemTemplate(model.NoteItemType)
	require.NoError(t, err)
	a := &app{win: window}
	a.showEditItemView(item, true)
	var title *widget.Entry
	for _, object := range fynetest.LaidOutObjects(window.Content()) {
		if entry, ok := object.(*widget.Entry); ok && !entry.MultiLine {
			title = entry
			break
		}
	}
	require.NotNil(t, title)
	require.Equal(t, title, window.Canvas().Focused())
}

type EditorTitleState struct {
	title     *widget.Entry
	save      *widget.Button
	saveItem  func() (*model.Item, error)
	hasErrors func() bool
}
