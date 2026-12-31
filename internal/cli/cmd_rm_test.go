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

	"charm.land/huh/v2"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/sshkey"
	"golang.org/x/crypto/ssh"
)

type removeSSHKeyAgentStub struct {
	agent.PawAgent
	publicKey ssh.PublicKey
	vaultID   string
	err       error
}

func (stub *removeSSHKeyAgentStub) RemoveSSHKey(publicKey ssh.PublicKey, vaultID string) error {
	stub.publicKey = publicKey
	stub.vaultID = vaultID
	return stub.err
}

func (*removeSSHKeyAgentStub) Close() error { return nil }

func TestRemoveWithYesNeedsNoTerminalAndProducesNoOutput(t *testing.T) {
	base, vault := addTestCommand(t)
	item, err := model.NewNote("Memo", "content")
	require.NoError(t, err)
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = newPrompter(strings.NewReader("ignored input"), io.Discard)
	base.prompter.readPassword = func() ([]byte, error) { t.Fatal("unexpected password prompt"); return nil, nil }
	out, stderr, err := executeSubcommand(t, []string{"rm", "--session", "active", "--yes", "Personal/note/Memo"}, newRemoveCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, out)
	require.Empty(t, stderr)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	_, err = loaded.FindItem("Memo", model.NoteItemType)
	require.Error(t, err)
	_, err = os.Stat(filepath.Join(base.storage.Root(), "paw.json"))
	require.True(t, os.IsNotExist(err), "deleting an item must not create settings")
}

func TestRemoveConfirmationAndCancellation(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		answer    string
		cancel    bool
		remaining bool
	}{
		{name: "confirmed", answer: "y\n"},
		{name: "declined", answer: "n\n", remaining: true},
		{name: "cancelled", cancel: true, remaining: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item, err := model.NewNote("Memo", "content")
			require.NoError(t, err)
			require.NoError(t, base.storage.StoreItem(vault, item))
			base.prompter = testInteractivePrompter(t, testCase.answer)
			if testCase.cancel {
				base.prompter.runForm = func(*huh.Form) error { return errCanceled }
			}
			out, stderr, err := executeSubcommand(t, []string{"rm", "--session", "active", "Personal/note/Memo"}, newRemoveCommand, base, "")
			if testCase.cancel {
				require.ErrorIs(t, err, errCanceled)
			} else {
				require.NoError(t, err)
			}
			require.Empty(t, out)
			require.Empty(t, stderr)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			_, err = loaded.FindItem("Memo", model.NoteItemType)
			if testCase.remaining {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestRemoveWithoutYesRequiresTTYAndKeepsItem(t *testing.T) {
	base, vault := addTestCommand(t)
	item, err := model.NewNote("Memo", "content")
	require.NoError(t, err)
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = newPrompter(strings.NewReader("y\n"), io.Discard)
	_, _, err = executeSubcommand(t, []string{"rm", "--session", "active", "Personal/note/Memo"}, newRemoveCommand, base, "")
	require.ErrorContains(t, err, "requires stdin to be a terminal")
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	_, err = loaded.FindItem("Memo", model.NoteItemType)
	require.NoError(t, err)
}

func TestRemoveMissingItemReturnsError(t *testing.T) {
	base, _ := addTestCommand(t)
	_, _, err := executeSubcommand(t, []string{"rm", "--session", "active", "--yes", "Personal/note/Missing"}, newRemoveCommand, base, "")
	require.Error(t, err)
}

func TestRemoveSSHKeyRemovesManagedIdentity(t *testing.T) {
	for _, testCase := range []struct {
		name          string
		agentErr      error
		removeErr     error
		wantWarning   string
		wantAgentCall bool
	}{
		{name: "running agent", wantAgentCall: true},
		{name: "agent unavailable", agentErr: errors.New("agent unavailable"), wantWarning: "could not remove SSH key from the agent: agent unavailable"},
		{name: "agent removal failure", removeErr: errors.New("agent refused removal"), wantWarning: "could not remove SSH key from the agent: agent refused removal", wantAgentCall: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			generated, err := sshkey.GenerateKey()
			require.NoError(t, err)
			credential, err := model.EncodeSSHKey(generated.PrivateKey(), generated.PublicKey().Type(), "managed")
			require.NoError(t, err)
			item, err := model.NewSSHKey("Deploy", credential, "", model.PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			require.False(t, item.Metadata.AddToAgent)
			require.NoError(t, base.storage.StoreItem(vault, item))
			agentStub := &removeSSHKeyAgentStub{err: testCase.removeErr}
			base.prompter = newPrompter(strings.NewReader(""), io.Discard)
			base.prompter.readPassword = func() ([]byte, error) {
				return []byte("test vault password"), nil
			}
			base.agentClient = func(string) (agent.PawAgent, error) {
				if testCase.agentErr != nil {
					return nil, testCase.agentErr
				}
				return agentStub, nil
			}
			out, stderr, err := executeSubcommand(t, []string{"rm", "--yes", "Personal/ssh_key/Deploy"}, newRemoveCommand, base, "")
			require.NoError(t, err)
			require.Empty(t, out)
			if testCase.wantWarning == "" {
				require.Empty(t, stderr)
			} else {
				require.Contains(t, stderr, testCase.wantWarning)
			}
			if testCase.wantAgentCall {
				_, expectedPublicKey, err := model.ParseSSHKey(credential)
				require.NoError(t, err)
				require.NotNil(t, agentStub.publicKey)
				require.Equal(t, expectedPublicKey.Marshal(), agentStub.publicKey.Marshal())
				require.Equal(t, vault.Accounts[0].ID, agentStub.vaultID)
			}
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			_, err = loaded.FindItem("Deploy", model.SSHKeyItemType)
			require.Error(t, err)
		})
	}
}
