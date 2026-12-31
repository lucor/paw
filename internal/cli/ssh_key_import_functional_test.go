// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"charm.land/huh/v2"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/sshkey"
	"go.lucor.dev/paw/internal/test"
)

func TestCompositeSSHKeyCLIImportAndReplacement(t *testing.T) {
	base, vault := addTestCommand(t)
	keyFile := filepath.Join(test.TempDir(t), "deployment.key")
	const title = "Deployment"
	const itemPath = "Personal/ssh_key/" + title
	private, public := test.NewCompositeSSHKey(t)
	block, err := ssh.MarshalPrivateKey(private, "initial key")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(block), 0o600))

	out, stderr, err := executeSubcommand(t,
		[]string{"add", "--session", "active", "ssh-key", "--input", keyFile, "--add-to-agent=false", "Personal", title},
		newAddCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, stderr, ssh.FingerprintSHA256(public))
	id := strings.TrimSpace(out)
	require.NotEmpty(t, id)
	vaultID := vault.Accounts[0].ID
	loaded, err := base.storage.LoadVault(vaultID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem(title, model.SSHKeyItemType)
	require.NoError(t, err)
	require.Equal(t, id, summary.ID)
	item, err := base.storage.LoadItem(loaded, id)
	require.NoError(t, err)
	credential, err := item.SSHKey()
	require.NoError(t, err)
	require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, credential.KeyType)
	stored, storedPublic, err := model.ParseSSHKey(credential)
	require.NoError(t, err)
	require.True(t, private.Equal(stored))
	require.Equal(t, public.Marshal(), storedPublic.Marshal())

	const passphrase = "replacement key passphrase"
	replacement, replacementPublic := test.NewCompositeSSHKey(t)
	block, err = ssh.MarshalPrivateKeyWithPassphrase(replacement, "replacement key", []byte(passphrase))
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(block), 0o600))
	base.prompter = &prompter{
		readPassword: func() ([]byte, error) { return []byte(passphrase), nil },
	}
	agentClient := &editSSHKeyAgentStub{vaultKey: vault.Key()}
	base.agentClient = func(string) (agent.PawAgent, error) { return agentClient, nil }
	out, stderr, err = executeSubcommand(t,
		[]string{"edit", "--session", "active", "--input", keyFile, itemPath},
		newEditCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, out)
	require.Contains(t, stderr, ssh.FingerprintSHA256(replacementPublic))
	require.Len(t, agentClient.publicKeys, 1)
	require.Equal(t, public.Marshal(), agentClient.publicKeys[0].Marshal())

	wrongKey, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	_, err = base.storage.LoadVault(vaultID, wrongKey)
	require.Error(t, err)
	loaded, err = base.storage.LoadVault(vaultID, vault.Key())
	require.NoError(t, err)
	item, err = base.storage.LoadItem(loaded, id)
	require.NoError(t, err)
	auth, _, err := item.BasicAuth()
	require.NoError(t, err)
	require.NotNil(t, auth.Password)
	require.Equal(t, passphrase, auth.Password.Value)

	out, _, err = executeSubcommand(t,
		[]string{"show", "--session", "active", "--field", "public-key", itemPath},
		newShowCommand, base, "")
	require.NoError(t, err)
	parsedPublic, comment, _, rest, err := ssh.ParseAuthorizedKey([]byte(out))
	require.NoError(t, err)
	require.Equal(t, replacementPublic.Marshal(), parsedPublic.Marshal())
	require.Empty(t, comment)
	require.Empty(t, rest)
	out, _, err = executeSubcommand(t,
		[]string{"show", "--session", "active", "--field", "private-key", itemPath},
		newShowCommand, base, "")
	require.NoError(t, err)
	exported, err := ssh.ParseRawPrivateKey([]byte(out))
	require.NoError(t, err)
	require.True(t, replacement.Equal(exported))
}

func TestSSHKeyCommentCLI(t *testing.T) {
	base, vault := addTestCommand(t)
	calls := &addTestAgentCalls{}
	base.agentClient = func(string) (agent.PawAgent, error) {
		return addTestAgent{key: vault.Key(), calls: calls}, nil
	}
	private, public := test.NewCompositeSSHKey(t)
	block, err := ssh.MarshalPrivateKey(private, "embedded comment")
	require.NoError(t, err)
	keyFile := filepath.Join(test.TempDir(t), "key")
	require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(block), 0o600))
	const path = "Personal/ssh_key/Deploy"
	_, _, err = executeSubcommand(t, []string{"add", "--session", "active", "ssh-key", "--input", keyFile, "--comment", "  café 東京  ", "Personal", "Deploy"}, newAddCommand, base, "")
	require.NoError(t, err)
	load := func() *model.Item {
		loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
		require.NoError(t, err)
		summary, err := loaded.FindItem("Deploy", model.SSHKeyItemType)
		require.NoError(t, err)
		item, err := base.storage.LoadItem(loaded, summary.ID)
		require.NoError(t, err)
		return item
	}
	initial := load()
	auth, authIndex, err := initial.BasicAuth()
	require.NoError(t, err)
	auth.Password, err = model.PasswordField("keep passphrase", model.PasswordSettings{Mode: paw.CustomPassword}, auth.Password)
	require.NoError(t, err)
	require.NoError(t, initial.SetBasicAuth(authIndex, auth))
	initial.Metadata.AddToAgent = true
	initial.Credentials[0] = test.SSHKeyCredentialFixture(t, func() cxf.SSHKey {
		key, err := initial.SSHKey()
		require.NoError(t, err)
		return key
	}())
	currentVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	require.NoError(t, base.storage.StoreItem(currentVault, initial))
	key, err := initial.SSHKey()
	require.NoError(t, err)
	require.Equal(t, "  café 東京  ", key.KeyComment)
	output, _, err := executeSubcommand(t, []string{"show", "--session", "active", "--field", "public-key", path}, newShowCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, output, "  café 東京  ")
	base.prompter = testInteractivePrompter(t, "")
	base.prompter.runForm = func(*huh.Form) error {
		t.Fatal("scripted comment edit must not prompt")
		return nil
	}
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--comment", "new comment", path}, newEditCommand, base, "")
	require.NoError(t, err)
	updated := load()
	updatedKey, err := updated.SSHKey()
	require.NoError(t, err)
	require.Equal(t, key.PrivateKey, updatedKey.PrivateKey)
	_, updatedPublic, err := model.ParseSSHKey(updatedKey)
	require.NoError(t, err)
	require.Equal(t, public.Marshal(), updatedPublic.Marshal())
	require.Equal(t, "new comment", updatedKey.KeyComment)
	require.Len(t, calls.commentUpdates, 1)
	require.Equal(t, public.Marshal(), calls.commentUpdates[0].publicKey.Marshal())
	require.Equal(t, vault.Accounts[0].ID, calls.commentUpdates[0].vaultID)
	require.Equal(t, "new comment", calls.commentUpdates[0].comment)
	require.Empty(t, calls.sshKeys)
	require.Empty(t, calls.removedSSHKeys)
	var before, after map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(initial.Credentials[0], &before))
	require.NoError(t, json.Unmarshal(updated.Credentials[0], &after))
	delete(before, "keyComment")
	delete(after, "keyComment")
	require.Equal(t, before, after)
	require.Equal(t, initial.Credentials[1:], updated.Credentials[1:])
	require.Equal(t, initial.Metadata.AddToAgent, updated.Metadata.AddToAgent)
	history, err := updated.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 1)
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--comment", "new comment", path}, newEditCommand, base, "")
	require.NoError(t, err)
	require.Len(t, calls.commentUpdates, 1, "unchanged comments must not update the agent")
	history, err = load().History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 1)
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--comment", "bad\ncomment", path}, newEditCommand, base, "")
	require.Error(t, err)
	require.Equal(t, updated.Credentials, load().Credentials)
	require.Len(t, calls.commentUpdates, 1, "a rejected edit must not update the agent")
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--comment", "", path}, newEditCommand, base, "")
	require.NoError(t, err)
	require.Len(t, calls.commentUpdates, 2)
	require.Equal(t, public.Marshal(), calls.commentUpdates[1].publicKey.Marshal())
	require.Equal(t, vault.Accounts[0].ID, calls.commentUpdates[1].vaultID)
	require.Empty(t, calls.commentUpdates[1].comment)
	require.Empty(t, calls.sshKeys)
	require.Empty(t, calls.removedSSHKeys)
	output, _, err = executeSubcommand(t, []string{"show", "--session", "active", "--field", "comment", path}, newShowCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, strings.TrimSpace(output))
}

func TestEditRejectsInvalidSSHComment(t *testing.T) {
	base, vault := addTestCommand(t)
	key, err := sshkey.GenerateKey()
	require.NoError(t, err)
	credential, err := model.EncodeSSHKey(key.PrivateKey(), key.PublicKey().Type(), "valid comment")
	require.NoError(t, err)
	item, err := model.NewSSHKey("Legacy", credential, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, base.storage.StoreItem(vault, item))
	path := "Personal/ssh_key/Legacy"
	before := slices.Clone(item.Credentials)
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--comment", "bad\ncomment", path}, newEditCommand, base, "")
	require.Error(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Legacy", model.SSHKeyItemType)
	require.NoError(t, err)
	saved, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	require.Equal(t, before, saved.Credentials)
	history, err := saved.History()
	require.NoError(t, err)
	require.Empty(t, history.Entries)
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--comment", "another\ninvalid", path}, newEditCommand, base, "")
	require.Error(t, err)
	loaded, err = base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	saved, err = base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	require.Equal(t, before, saved.Credentials)
	history, err = saved.History()
	require.NoError(t, err)
	require.Empty(t, history.Entries)
}

func TestSSHKeyCommentCreation(t *testing.T) {
	for _, imported := range []bool{false, true} {
		for _, comment := range []string{"", "  café 東京  ", "bad\ncomment"} {
			t.Run(fmt.Sprintf("imported=%t/comment=%q", imported, comment), func(t *testing.T) {
				base, vault := addTestCommand(t)
				base.agentClient = func(string) (agent.PawAgent, error) {
					return &editSSHKeyAgentStub{vaultKey: vault.Key()}, nil
				}
				key, err := sshkey.GenerateKey()
				require.NoError(t, err)
				base.readFile = func(string) ([]byte, error) { return key.MarshalPrivateKey(), nil }
				args := []string{"add", "--session", "active", "ssh-key", "--comment", comment}
				if imported {
					args = append(args, "--input", "key")
				}
				args = append(args, "Personal", "Deploy")
				_, _, err = executeSubcommand(t, args, newAddCommand, base, "")
				if strings.Contains(comment, "\n") {
					require.Error(t, err)
					return
				}
				require.NoError(t, err)
				loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
				require.NoError(t, err)
				summary, err := loaded.FindItem("Deploy", model.SSHKeyItemType)
				require.NoError(t, err)
				item, err := base.storage.LoadItem(loaded, summary.ID)
				require.NoError(t, err)
				credential, err := item.SSHKey()
				require.NoError(t, err)
				require.Equal(t, comment, credential.KeyComment)
			})
		}
	}
}

func TestSSHKeyCommentReplacement(t *testing.T) {
	for _, generated := range []bool{false, true} {
		for _, choice := range []string{"omitted", "explicit", "empty"} {
			t.Run(fmt.Sprintf("generated=%t/%s", generated, choice), func(t *testing.T) {
				base, vault := addTestCommand(t)
				base.agentClient = func(string) (agent.PawAgent, error) {
					return &editSSHKeyAgentStub{vaultKey: vault.Key()}, nil
				}
				key, err := sshkey.GenerateKey()
				require.NoError(t, err)
				base.readFile = func(string) ([]byte, error) { return key.MarshalPrivateKey(), nil }
				_, _, err = executeSubcommand(t, []string{"add", "--session", "active", "ssh-key", "--input", "key", "--comment", "original", "Personal", "Deploy"}, newAddCommand, base, "")
				require.NoError(t, err)
				args := []string{"edit", "--session", "active", "--name", "Renamed"}
				if generated {
					args = append(args, "--generate-key")
				} else {
					args = append(args, "--input", "key")
				}
				want := "original"
				if choice != "omitted" {
					want = "replacement"
					if choice == "empty" {
						want = ""
					}
					args = append(args, "--comment", want)
				}
				args = append(args, "Personal/ssh_key/Deploy")
				_, _, err = executeSubcommand(t, args, newEditCommand, base, "")
				require.NoError(t, err)
				loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
				require.NoError(t, err)
				summary, err := loaded.FindItem("Renamed", model.SSHKeyItemType)
				require.NoError(t, err)
				item, err := base.storage.LoadItem(loaded, summary.ID)
				require.NoError(t, err)
				credential, err := item.SSHKey()
				require.NoError(t, err)
				require.Equal(t, want, credential.KeyComment)
			})
		}
	}
}

func TestSSHKeyCommentInteractiveCreation(t *testing.T) {
	for _, tc := range []struct {
		name  string
		flags []string
		input string
		want  string
	}{
		{name: "prompt", input: "interactive café\n", want: "interactive café"},
		{name: "explicit empty", flags: []string{"--comment="}},
		{name: "explicit value", flags: []string{"--comment=provided"}, want: "provided"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			base.prompter = testInteractivePrompter(t, tc.input)
			if tc.flags != nil {
				base.prompter.runForm = func(*huh.Form) error {
					t.Fatal("explicit comment and agent flag must skip prompts")
					return nil
				}
			}
			args := []string{"add", "--session", "active", "ssh-key", "--add-to-agent=false"}
			args = append(args, tc.flags...)
			args = append(args, "Personal", "Deploy")
			_, _, err := executeSubcommand(t, args, newAddCommand, base, "")
			require.NoError(t, err)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loaded.FindItem("Deploy", model.SSHKeyItemType)
			require.NoError(t, err)
			item, err := base.storage.LoadItem(loaded, summary.ID)
			require.NoError(t, err)
			key, err := item.SSHKey()
			require.NoError(t, err)
			require.Equal(t, tc.want, key.KeyComment)
		})
	}
}

func TestSSHKeyCommentFlagValidation(t *testing.T) {
	for _, args := range [][]string{
		{"edit", "--comment=", "Personal/login/Example"},
		{"edit", "--comment=x", "Personal/password/Example"},
		{"edit", "--comment=", "--remove", "--tag", "tag", "Personal/ssh_key/Example"},
	} {
		_, _, err := executeSubcommand(t, args, newEditCommand, &command{}, "")
		require.Error(t, err)
	}
}

func TestSSHKeyCommentWizard(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = testInteractivePrompter(t, "1\ntest vault password\n4\nDeploy\nwizard comment\nn\nn\n")
	base.prompter.readPassword = func() ([]byte, error) { return []byte("test vault password"), nil }
	_, _, err := executeSubcommand(t, []string{"add"}, newAddCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Deploy", model.SSHKeyItemType)
	require.NoError(t, err)
	item, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	credential, err := item.SSHKey()
	require.NoError(t, err)
	require.Equal(t, "wizard comment", credential.KeyComment)
}

func TestSSHKeyCommentInteractiveEditAndRename(t *testing.T) {
	base, vault := addTestCommand(t)
	_, _, err := executeSubcommand(t, []string{"add", "--session", "active", "ssh-key", "--comment", "original", "Personal", "Deploy"}, newAddCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Deploy", model.SSHKeyItemType)
	require.NoError(t, err)
	item, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	item.Metadata.AddToAgent = true
	require.NoError(t, base.storage.StoreItem(loaded, item))
	credential, err := item.SSHKey()
	require.NoError(t, err)
	_, publicKey, err := model.ParseSSHKey(credential)
	require.NoError(t, err)
	calls := &addTestAgentCalls{}
	base.agentClient = func(string) (agent.PawAgent, error) {
		return addTestAgent{key: vault.Key(), calls: calls}, nil
	}
	for index, tc := range []struct {
		input string
		want  string
	}{
		{input: "1\n\ny\ny\nchanged\nn\n4\n", want: "changed"},
		{input: "1\n\ny\nn\nn\n4\n", want: "changed"},
		{input: "1\n\ny\ny\n\nn\n4\n", want: ""},
	} {
		prompter := testInteractivePrompter(t, tc.input)
		var promptText strings.Builder
		runForm := prompter.runForm
		prompter.runForm = func(form *huh.Form) error {
			form.Init()
			promptText.WriteString(form.GetFocusedField().View())
			return runForm(form)
		}
		base.prompter = prompter
		_, _, err := executeSubcommand(t, []string{"edit", "--session", "active", "Personal/ssh_key/Deploy"}, newEditCommand, base, "")
		require.NoError(t, err)
		if index == 0 {
			require.Contains(t, promptText.String(), "Change comment?")
			require.Contains(t, promptText.String(), "New comment (empty clears it)")
			require.NotContains(t, promptText.String(), "key comment")
		}
		loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
		require.NoError(t, err)
		summary, err := loaded.FindItem("Deploy", model.SSHKeyItemType)
		require.NoError(t, err)
		item, err := base.storage.LoadItem(loaded, summary.ID)
		require.NoError(t, err)
		key, err := item.SSHKey()
		require.NoError(t, err)
		require.Equal(t, tc.want, key.KeyComment)
	}
	require.Equal(t, []string{"changed", ""}, updatedComments(calls.commentUpdates))
	require.Empty(t, calls.sshKeys)
	require.Empty(t, calls.removedSSHKeys)
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--comment", "retained", "Personal/ssh_key/Deploy"}, newEditCommand, base, "")
	require.NoError(t, err)
	require.Equal(t, []string{"changed", "", "retained"}, updatedComments(calls.commentUpdates))
	for _, call := range calls.commentUpdates {
		require.Equal(t, publicKey.Marshal(), call.publicKey.Marshal())
		require.Equal(t, vault.Accounts[0].ID, call.vaultID)
	}
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--name", "Renamed", "Personal/ssh_key/Deploy"}, newEditCommand, base, "")
	require.NoError(t, err)
	require.Equal(t, []string{"changed", "", "retained"}, updatedComments(calls.commentUpdates), "rename-only edits must not update the agent")
	require.Empty(t, calls.sshKeys)
	require.Empty(t, calls.removedSSHKeys)
	output, _, err := executeSubcommand(t, []string{"show", "--session", "active", "--field", "comment", "Personal/ssh_key/Renamed"}, newShowCommand, base, "")
	require.NoError(t, err)
	require.Equal(t, "retained", output)
	base.prompter = testInteractivePrompter(t, "1\n\ny\nn\ny\n4\n")
	base.prompter.readPassword = func() ([]byte, error) { return []byte("passphrase only"), nil }
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/ssh_key/Renamed"}, newEditCommand, base, "")
	require.NoError(t, err)
	require.Equal(t, []string{"changed", "", "retained"}, updatedComments(calls.commentUpdates), "passphrase-only edits must not update the agent comment")
	require.Empty(t, calls.sshKeys)
	require.Empty(t, calls.removedSSHKeys)
}

func updatedComments(calls []updateSSHKeyCommentCall) []string {
	comments := make([]string, len(calls))
	for i, call := range calls {
		comments[i] = call.comment
	}
	return comments
}
