// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
)

// TestEditNoteCommandPreservesRawCredentialWhenUnchanged checks the command's no-op path.
func TestEditNoteCommandPreservesRawCredentialWhenUnchanged(t *testing.T) {
	base, vault := addTestCommand(t)
	item, err := model.NewNote("Memo", "note body")
	require.NoError(t, err)
	raw := test.NoteCredentialFixture(t, "note body")
	item.Credentials[0] = raw
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\nMemo\nn\n4\n")

	path := "Personal/note/Memo"
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", path}, newEditCommand, base, "")
	require.NoError(t, err)

	loadedVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	loaded, err := base.storage.LoadItem(loadedVault, item.ID)
	require.NoError(t, err)
	require.Equal(t, raw, loaded.Credentials[0])
	history, err := loaded.History()
	require.NoError(t, err)
	require.Empty(t, history.Entries, "an unchanged edit must not add history")
}

// TestEditNoteCommandExplicitlySubmitsUnchangedContent checks an unchanged note submission with a title edit.
func TestEditNoteCommandExplicitlySubmitsUnchangedContent(t *testing.T) {
	base, vault := addTestCommand(t)
	settings, err := base.storage.ReadSettings()
	require.NoError(t, err)
	settings.Theme = model.ThemeDark
	require.NoError(t, base.storage.UpdateSettings(func(current *model.Settings) error { current.Theme = settings.Theme; return nil }))
	settingsPath := filepath.Join(base.storage.Root(), "paw.json")
	settingsBefore, err := os.ReadFile(settingsPath)
	require.NoError(t, err)
	item, err := model.NewNote("Memo", "note body")
	require.NoError(t, err)
	raw := test.NoteCredentialFixture(t, "note body")
	item.Credentials[0] = raw
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\nRenamed memo\ny\n4\n", "note body")

	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/note/Memo"}, newEditCommand, base, "")
	require.NoError(t, err)

	loadedVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	loaded, err := base.storage.LoadItem(loadedVault, item.ID)
	require.NoError(t, err)
	require.Equal(t, "Renamed memo", loaded.Title)
	require.Equal(t, raw, loaded.Credentials[0])
	settingsAfter, err := os.ReadFile(settingsPath)
	require.NoError(t, err)
	require.Equal(t, settingsBefore, settingsAfter, "editing an item must not rewrite settings")
}

// TestEditNoteCommandChangesAndClearsContentPreservingMetadata checks note edits through the command.
func TestEditNoteCommandChangesAndClearsContentPreservingMetadata(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		value   string
		content string
	}{
		{name: "multiline whitespace", value: "  first line \n    second line  \n", content: "  first line \n    second line  \n"},
		{name: "clear", value: "", content: ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item, err := model.NewNote("Memo", "old content")
			require.NoError(t, err)
			raw := test.NoteCredentialFixture(t, "old content")
			item.Credentials[0] = raw
			unrelated := jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha256","period":45,"digits":8,"future":{"keep":true}}`)
			item.Credentials = append(item.Credentials, unrelated)
			require.NoError(t, base.storage.StoreItem(vault, item))
			base.prompter = testInteractivePrompter(t, "1\nMemo\ny\n4\n", testCase.value)

			_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/note/Memo"}, newEditCommand, base, "")
			require.NoError(t, err)
			loadedVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			loaded, err := base.storage.LoadItem(loadedVault, item.ID)
			require.NoError(t, err)
			note, index, err := loaded.Note()
			require.NoError(t, err)
			require.Equal(t, 0, index)
			require.Equal(t, testCase.content, note.Content.Value)
			test.AssertNoteMetadata(t, note)
			test.AssertNoteUnknownMembers(t, loaded.Credentials[index], raw)
			require.Equal(t, unrelated, loaded.Credentials[1])
		})
	}
}

// TestEditStandaloneNoteCreatesMissingEmptyCredential preserves the required credential behavior.
func TestEditStandaloneNoteCreatesMissingEmptyCredential(t *testing.T) {
	item, err := model.NewNote("Empty", "")
	require.NoError(t, err)
	item.Credentials = nil
	cmd := &EditCmd{command: &command{prompter: testInteractivePrompter(t, "y\n", "")}}
	require.NoError(t, cmd.editNote(item))
	note, index, err := item.Note()
	require.NoError(t, err)
	require.Equal(t, 0, index)
	require.Equal(t, cxf.FieldTypeString, note.Content.FieldType)
	require.Empty(t, note.Content.Value)
}

// TestEditLoginCommandCreatesOptionalNoteAndCompletesTOTPEdit checks note and TOTP prompts in sequence.
func TestEditLoginCommandCreatesOptionalNoteAndCompletesTOTPEdit(t *testing.T) {
	base, vault := addTestCommand(t)
	item, err := model.NewLogin("Account", "alice", "password", model.PasswordSettings{})
	require.NoError(t, err)
	totp := jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha1","period":30,"digits":6,"issuer":"Old issuer","future":{"keep":true}}`)
	item.Credentials = append(item.Credentials, totp)
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\n\n\nn\ny\ny\nJBSWY3DPEHPK3PXP\ny\n\n\n45\n4\n", "", "  new note\n    line  \n")

	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/login/Account"}, newEditCommand, base, "")
	require.NoError(t, err)
	loadedVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	loaded, err := base.storage.LoadItem(loadedVault, item.ID)
	require.NoError(t, err)
	note, noteIndex, err := loaded.Note()
	require.NoError(t, err)
	require.Equal(t, cxf.FieldTypeString, note.Content.FieldType)
	require.Equal(t, "  new note\n    line  \n", note.Content.Value)
	require.Equal(t, 2, noteIndex)
	require.NotEqual(t, totp, loaded.Credentials[1], "the TOTP settings edit must update its credential")
	credentials, err := model.DecodeCredentials(loaded.Credentials)
	require.NoError(t, err)
	require.Equal(t, "JBSWY3DPEHPK3PXP", credentials.TOTP.Secret)
	require.Equal(t, "sha1", credentials.TOTP.Algorithm)
	require.Equal(t, uint16(45), credentials.TOTP.Period)
	summary, err := loadedVault.FindItem(item.Title, model.LoginItemType)
	require.NoError(t, err)
	period, indexed, err := model.LoginTOTPPeriod(summary)
	require.NoError(t, err)
	require.True(t, indexed)
	require.Equal(t, uint16(45), period)
	require.Equal(t, uint16(6), credentials.TOTP.Digits)
	require.Equal(t, "Old issuer", credentials.TOTP.Issuer, "the TOTP editor remains reachable after note editing")
	var savedTOTP map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(loaded.Credentials[1], &savedTOTP))
	require.Equal(t, jsontext.Value(`{"keep":true}`), savedTOTP["future"])
}

// TestEditStandaloneEmptyNoteRetainsCredentialAndNonInteractivePromptFailsCleanly checks empty and noninteractive paths.
func TestEditStandaloneEmptyNoteRetainsCredentialAndNonInteractivePromptFailsCleanly(t *testing.T) {
	base, vault := addTestCommand(t)
	item, err := model.NewNote("Empty", "")
	require.NoError(t, err)
	raw := test.NoteCredentialFixture(t, "")
	item.Credentials[0] = raw
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\nEmpty\ny\n4\n", "")
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/note/Empty"}, newEditCommand, base, "")
	require.NoError(t, err)
	loadedVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	loaded, err := base.storage.LoadItem(loadedVault, item.ID)
	require.NoError(t, err)
	require.Equal(t, raw, loaded.Credentials[0])

	base.prompter = nil
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/note/Empty"}, newEditCommand, base, "")
	require.ErrorContains(t, err, "interactive prompt requires stdin to be a terminal")
}

// TestEditLoginCommandKeepsAbsentNoteWhenInteractiveContentIsEmpty checks the optional Login note behavior.
func TestEditLoginCommandKeepsAbsentNoteWhenInteractiveContentIsEmpty(t *testing.T) {
	base, vault := addTestCommand(t)
	item, err := model.NewLogin("Account", "alice", "password", model.PasswordSettings{})
	require.NoError(t, err)
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\n\n\nn\ny\nn\n4\n", "", "")

	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/login/Account"}, newEditCommand, base, "")
	require.NoError(t, err)

	loadedVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	loaded, err := base.storage.LoadItem(loadedVault, item.ID)
	require.NoError(t, err)
	note, index, err := loaded.Note()
	require.NoError(t, err)
	require.Equal(t, -1, index)
	require.Empty(t, note.Content.Value)
}

func TestEditLoginWebsitePersistsNormalizedURL(t *testing.T) {
	base, vault := addTestCommand(t)
	item, err := model.NewLogin("Account", "alice", "password", model.PasswordSettings{})
	require.NoError(t, err)
	item.Scope = &cxf.CredentialScope{
		URLs:        []string{"https://old.example", "https://other.example"},
		AndroidApps: []cxf.AndroidAppID{},
	}
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\n\n\nn\nn\nn\n4\n", "https://new.example/login\nhttps://other.example")
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/login/Account"}, newEditCommand, base, "")
	require.NoError(t, err)
	loadedVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	loaded, err := base.storage.LoadItem(loadedVault, item.ID)
	require.NoError(t, err)
	require.Equal(t, []string{"https://new.example/login", "https://other.example"}, loaded.Scope.URLs)
}
