// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"charm.land/huh/v2"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/sshkey"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
)

type historyFailingWriter struct{ err error }

func TestCreditCardHistoryUpdateAndRestore(t *testing.T) {
	store, vault, _, base := historyCLIFixture(t)
	item := creditCardTestItem(t, "Card")
	original, _, err := item.CreditCard()
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, item))
	path := storage.FormatVaultID(vault.Accounts[0].ID) + "/credit_card/Card"
	base.agentClient = func(string) (agent.PawAgent, error) { return addTestAgent{key: vault.Key()}, nil }
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--full-name=Bob", "--number-stdin", path}, newEditCommand, base, "999999\n")
	require.NoError(t, err)
	vault, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	current, err := store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	history, err := current.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 1)
	capturedAt := time.Unix(int64(history.Entries[0].CapturedAt), 0).Local().Format(humanTimeLayout)

	listed, err := executeWithHistoryBase(t, base, []string{"history", path})
	require.NoError(t, err)
	require.Contains(t, listed, "0 ")
	require.Contains(t, listed, capturedAt)
	shown, err := executeWithHistoryBase(t, base, []string{"history", "show", path, "0"})
	require.NoError(t, err)
	require.Contains(t, shown, "Alice")
	require.Contains(t, shown, "Card number")
	require.Contains(t, shown, "Verification number")
	require.Contains(t, shown, "PIN")
	require.Contains(t, shown, "Card number: ********")
	require.Contains(t, shown, "Verification number: ********")
	require.Contains(t, shown, "PIN: ********")
	require.NotContains(t, shown, "001234")
	require.NotContains(t, shown, "123")
	require.NotContains(t, shown, "4567")
	_, err = executeWithHistoryBase(t, base, []string{"history", "restore", "--yes", path, "0"})
	require.NoError(t, err)
	vault, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	current, err = store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	card, _, err := current.CreditCard()
	require.NoError(t, err)
	require.Equal(t, original, card)
	history, err = current.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 2)
	previousItem := model.Item{Item: history.Entries[1].Item}
	previous, _, err := previousItem.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "Bob", previous.FullName.Value)
	require.Equal(t, "999999", previous.Number.Value)
}

func (writer historyFailingWriter) Write([]byte) (int, error) { return 0, writer.err }

func TestItemHistoryListAndShow(t *testing.T) {
	store, vault, item, base := historyCLIFixture(t)
	history, err := item.History()
	require.NoError(t, err)
	oldest := *item
	oldest.Title = "Oldest"
	setHistoryNote(t, &oldest, "oldest-secret")
	require.NoError(t, history.AddSnapshot(&oldest, 100))
	newest := *item
	newest.Title = "Newest"
	setHistoryNote(t, &newest, "newest-secret")
	require.NoError(t, history.AddSnapshot(&newest, 200))
	require.NoError(t, item.SetHistory(history))
	require.NoError(t, store.StoreItem(vault, item))
	path := storage.FormatVaultID(vault.Accounts[0].ID) + "/note/Current"

	listed, err := executeWithHistoryBase(t, base, []string{"history", path})
	require.NoError(t, err)
	require.Contains(t, listed, "INDEX")
	require.Contains(t, listed, "CAPTURED AT")
	require.NotContains(t, listed, "|")
	require.Less(t, strings.Index(listed, time.Unix(200, 0).Local().Format(humanTimeLayout)), strings.Index(listed, time.Unix(100, 0).Local().Format(humanTimeLayout)))
	require.NotContains(t, listed, "oldest-secret")
	require.NotContains(t, listed, "newest-secret")

	shown, err := executeWithHistoryBase(t, base, []string{"history", "show", path, "0"})
	require.NoError(t, err)
	require.Contains(t, shown, "History: "+time.Unix(200, 0).Local().Format(humanTimeLayout))
	require.Contains(t, shown, "newest-secret")
	require.NotContains(t, shown, "oldest-secret")
	require.NotContains(t, shown, "current-secret")
	_, err = executeWithHistoryBase(t, base, []string{"history", "show", path, "2"})
	require.ErrorContains(t, err, "out of range")
}

func TestItemHistoryRestoreUsesNewestFirstIndexAndConfirms(t *testing.T) {
	store, vault, item, base := historyCLIFixture(t)
	history, err := item.History()
	require.NoError(t, err)
	oldest := *item
	oldest.Title = "Oldest"
	setHistoryNote(t, &oldest, "oldest-secret")
	require.NoError(t, history.AddSnapshot(&oldest, 100))
	newest := *item
	newest.Title = "Newest"
	setHistoryNote(t, &newest, "newest-secret")
	require.NoError(t, history.AddSnapshot(&newest, 200))
	require.NoError(t, item.SetHistory(history))
	require.NoError(t, store.StoreItem(vault, item))
	path := storage.FormatVaultID(vault.Accounts[0].ID) + "/note/Current"

	base.prompter = historyPrompter(t, "n\n")
	canceled, err := executeWithHistoryBase(t, base, []string{"history", "restore", path, "0"})
	require.NoError(t, err)
	require.Empty(t, canceled)
	current, err := store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	require.Equal(t, "Current", current.Title)
	base.prompter.runForm = func(*huh.Form) error { return errCanceled }
	_, err = executeWithHistoryBase(t, base, []string{"history", "restore", path, "0"})
	require.ErrorIs(t, err, errCanceled)
	current, err = store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	require.Equal(t, "Current", current.Title)

	base.prompter = historyPrompter(t, "y\n")
	base.now = func() time.Time { return time.Unix(300, 0).UTC() }
	settings, err := store.ReadSettings()
	require.NoError(t, err)
	settings.Theme = model.ThemeDark
	require.NoError(t, store.UpdateSettings(func(current *model.Settings) error { current.Theme = settings.Theme; return nil }))
	settingsPath := filepath.Join(store.Root(), "paw.json")
	settingsBefore, err := os.ReadFile(settingsPath)
	require.NoError(t, err)
	restored, diagnostics, err := executeSubcommand(t, []string{"history", "restore", path, "0"}, newHistoryCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, restored)
	require.Empty(t, diagnostics)
	vault, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	current, err = store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	require.Equal(t, "Newest", current.Title)
	currentHistory, err := current.History()
	require.NoError(t, err)
	require.Len(t, currentHistory.Entries, 3)
	require.Equal(t, "Current", currentHistory.Entries[2].Item.Title)
	settingsAfter, err := os.ReadFile(settingsPath)
	require.NoError(t, err)
	require.Equal(t, settingsBefore, settingsAfter, "restoring history must not rewrite settings")
}

func TestHistoryRestoreUpdatesSSHAgentKeys(t *testing.T) {
	for _, testCase := range []struct {
		name            string
		currentEnabled  bool
		restoredEnabled bool
		replaceKey      bool
		sessionID       string
		addErr          error
		wantRestore     bool
		wantRemove      bool
		wantAdd         bool
		wantWarning     string
		commentOnly     bool
	}{
		{name: "replace enabled key", currentEnabled: true, restoredEnabled: true, replaceKey: true, sessionID: "active", wantRestore: true, wantRemove: true, wantAdd: true},
		{name: "enable AddToAgent", restoredEnabled: true, sessionID: "active", wantRestore: true, wantAdd: true},
		{name: "without session only revokes", currentEnabled: true, restoredEnabled: true, replaceKey: true, wantRestore: true, wantRemove: true},
		{name: "expired session is reported", restoredEnabled: true, sessionID: "expired", addErr: errors.New("session expired"), wantRestore: true, wantAdd: true, wantWarning: "could not add SSH key to the agent: session expired"},
		{name: "unchanged restore leaves agent alone", currentEnabled: true, restoredEnabled: true},
		{name: "restore comment only", currentEnabled: true, restoredEnabled: true, commentOnly: true, wantRestore: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			store, vault, _, base := historyCLIFixture(t)
			restoredKey, err := sshkey.GenerateKey()
			require.NoError(t, err)
			restoredCredential, err := model.EncodeSSHKey(restoredKey.PrivateKey(), restoredKey.PublicKey().Type(), "restored-comment")
			require.NoError(t, err)
			restored, err := model.NewSSHKey("Deploy", restoredCredential, "", model.PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			restored.Metadata.AddToAgent = testCase.restoredEnabled

			currentCredential := restoredCredential
			if testCase.commentOnly {
				currentCredential, err = model.EncodeSSHKey(restoredKey.PrivateKey(), restoredKey.PublicKey().Type(), "current-comment")
				require.NoError(t, err)
			}
			if testCase.replaceKey {
				currentKey, err := sshkey.GenerateKey()
				require.NoError(t, err)
				currentCredential, err = model.EncodeSSHKey(currentKey.PrivateKey(), currentKey.PublicKey().Type(), "current-comment")
				require.NoError(t, err)
			}
			current, err := model.NewSSHKey("Deploy", currentCredential, "", model.PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			current.ID = restored.ID
			current.Metadata.AddToAgent = testCase.currentEnabled
			history, err := current.History()
			require.NoError(t, err)
			if err := history.AddSnapshot(restored, 100); err != nil {
				t.Fatal(err)
			}
			require.NoError(t, current.SetHistory(history))
			require.NoError(t, store.StoreItem(vault, current))

			stub := &editSSHKeyAgentStub{vaultKey: vault.Key(), addErr: testCase.addErr}
			agentClientCalls := 0
			base.agentClient = func(string) (agent.PawAgent, error) {
				agentClientCalls++
				return stub, nil
			}
			path := storage.FormatVaultID(vault.Accounts[0].ID) + "/ssh_key/Deploy"
			args := []string{"history", "restore"}
			if testCase.sessionID != "" {
				args = append(args, "--session", testCase.sessionID)
			}
			args = append(args, "--yes", path, "0")
			_, stderr, err := executeSubcommand(t, args, newHistoryCommand, base, "")
			require.NoError(t, err)
			if testCase.wantWarning != "" {
				require.Contains(t, stderr, testCase.wantWarning)
			} else {
				require.Empty(t, stderr)
			}
			require.Equal(t, testCase.wantRemove, len(stub.publicKeys) == 1)
			require.Equal(t, testCase.wantAdd, len(stub.privateKeys) == 1)
			if testCase.commentOnly {
				require.Empty(t, stub.publicKeys)
				require.Empty(t, stub.privateKeys)
				require.Len(t, stub.updated, 1)
				require.Contains(t, stub.updated[0], ":restored-comment")
			}
			if testCase.wantRemove {
				_, currentPublicKey, err := model.ParseSSHKey(currentCredential)
				require.NoError(t, err)
				require.Equal(t, currentPublicKey.Marshal(), stub.publicKeys[0].Marshal())
				require.Equal(t, vault.Accounts[0].ID, stub.vaultIDs[0])
			}
			if testCase.wantAdd {
				registeredCredential, err := model.EncodeSSHKey(stub.privateKeys[0], restoredKey.PublicKey().Type(), stub.comments[0])
				require.NoError(t, err)
				_, registeredPublicKey, err := model.ParseSSHKey(registeredCredential)
				require.NoError(t, err)
				_, restoredPublicKey, err := model.ParseSSHKey(restoredCredential)
				require.NoError(t, err)
				require.Equal(t, restoredPublicKey.Marshal(), registeredPublicKey.Marshal())
				require.Equal(t, vault.Accounts[0].ID, stub.vaultIDs[len(stub.vaultIDs)-1])
				require.Equal(t, []string{testCase.sessionID}, stub.sessionIDs)
			}
			wantAgentClientCalls := 0
			if testCase.sessionID != "" {
				wantAgentClientCalls++
			}
			if testCase.wantRemove {
				wantAgentClientCalls++
			}
			if testCase.wantAdd {
				wantAgentClientCalls++
			}
			if testCase.commentOnly {
				wantAgentClientCalls++
			}
			require.Equal(t, wantAgentClientCalls, agentClientCalls)

			loadedVault, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			loaded, err := store.LoadItem(loadedVault, current.ID)
			require.NoError(t, err)
			require.Equal(t, testCase.restoredEnabled, loaded.Metadata.AddToAgent)
			actualCredential, err := loaded.SSHKey()
			require.NoError(t, err)
			_, actualPublicKey, err := model.ParseSSHKey(actualCredential)
			require.NoError(t, err)
			_, expectedPublicKey, err := model.ParseSSHKey(restoredCredential)
			require.NoError(t, err)
			if testCase.wantRestore {
				require.Equal(t, expectedPublicKey.Marshal(), actualPublicKey.Marshal())
			} else {
				_, unchangedPublicKey, err := model.ParseSSHKey(currentCredential)
				require.NoError(t, err)
				require.Equal(t, unchangedPublicKey.Marshal(), actualPublicKey.Marshal())
			}
		})
	}
}

func TestItemHistoryWithoutEntriesListsEmptyAndRejectsRestore(t *testing.T) {
	_, vault, _, base := historyCLIFixture(t)
	path := storage.FormatVaultID(vault.Accounts[0].ID) + "/note/Current"
	listed, err := executeWithHistoryBase(t, base, []string{"history", path})
	require.NoError(t, err)
	require.Empty(t, listed)
	listed, err = executeWithHistoryBase(t, base, []string{"history", "list", path})
	require.NoError(t, err)
	require.Empty(t, listed)
	_, err = executeWithHistoryBase(t, base, []string{"history", "restore", path, "0"})
	require.ErrorContains(t, err, "no history")
}

func TestItemHistoryListPropagatesWriterError(t *testing.T) {
	store, vault, item, base := historyCLIFixture(t)
	history, err := item.History()
	require.NoError(t, err)
	old := *item
	old.Title = "Old"
	require.NoError(t, history.AddSnapshot(&old, 100))
	require.NoError(t, item.SetHistory(history))
	require.NoError(t, store.StoreItem(vault, item))
	wantErr := errors.New("stdout unavailable")
	base.out = historyFailingWriter{err: wantErr}
	cmd := &historyCmd{command: base, itemPath: itemPath{
		vaultName: storage.FormatVaultID(vault.Accounts[0].ID),
		itemType:  model.NoteItemType,
		itemName:  "Current",
	}}
	require.ErrorIs(t, cmd.list(), wantErr)
}

func TestHistoryRestoreYesSkipsTTYAndRestoreNeedsTTY(t *testing.T) {
	store, vault, item, base := historyCLIFixture(t)
	history, err := item.History()
	require.NoError(t, err)
	old := *item
	old.Title = "Old"
	require.NoError(t, history.AddSnapshot(&old, 100))
	require.NoError(t, item.SetHistory(history))
	require.NoError(t, store.StoreItem(vault, item))
	base.agentClient = func(string) (agent.PawAgent, error) {
		return addTestAgent{key: vault.Key()}, nil
	}
	base.prompter = newPrompter(strings.NewReader("yes\n"), io.Discard)
	path := storage.FormatVaultID(vault.Accounts[0].ID) + "/note/Current"
	_, _, err = executeSubcommand(t, []string{"history", "restore", "--session", "active", path, "0"}, newHistoryCommand, base, "")
	require.ErrorContains(t, err, "requires stdin to be a terminal")
	current, err := store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	require.Equal(t, "Current", current.Title)
	_, _, err = executeSubcommand(t, []string{"history", "restore", "--session", "active", "--yes", path, "0"}, newHistoryCommand, base, "")
	require.NoError(t, err)
	vault, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	current, err = store.LoadItem(vault, item.ID)
	require.NoError(t, err)
	require.Equal(t, "Old", current.Title)
}

func historyCLIFixture(t *testing.T) (*storage.FileStorage, *model.Vault, *model.Item, *command) {
	t.Helper()
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVaultWithPassword(t, store, "Personal", "synthetic-password")
	item, err := model.NewNote("Current", "current-secret")
	require.NoError(t, err)
	require.NoError(t, store.StoreItem(vault, item))
	base := &command{
		storage:  store,
		prompter: historyPrompter(t, ""),
		now:      time.Now,
	}
	return store, vault, item, base
}

func executeWithHistoryBase(t *testing.T, base *command, args []string) (string, error) {
	t.Helper()
	out, _, err := executeSubcommand(t, args, newHistoryCommand, base, "")
	return out, err
}

func historyPrompter(t *testing.T, input string) *prompter {
	t.Helper()
	prompter := testInteractivePrompter(t, input)
	prompter.readPassword = func() ([]byte, error) { return []byte("synthetic-password"), nil }
	return prompter
}

func setHistoryNote(t *testing.T, item *model.Item, value string) {
	t.Helper()
	note, index, err := item.Note()
	require.NoError(t, err)
	note.Content.Value = value
	require.NoError(t, item.SetNote(index, note))
}
