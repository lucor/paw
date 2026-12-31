// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"strings"
	"testing"

	"charm.land/huh/v2"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/sshkey"
	"go.lucor.dev/paw/internal/test"
	"golang.org/x/crypto/ssh"
)

type editSSHKeyAgentStub struct {
	agent.PawAgent
	publicKeys  []ssh.PublicKey
	vaultIDs    []string
	privateKeys []crypto.PrivateKey
	comments    []string
	sessionIDs  []string
	vaultKey    *paw.Key
	err         error
	addErr      error
	updated     []string
	updateErr   error
}

func (stub *editSSHKeyAgentStub) Key(string, string) (*paw.Key, error) { return stub.vaultKey, nil }

func (stub *editSSHKeyAgentStub) RemoveSSHKey(publicKey ssh.PublicKey, vaultID string) error {
	stub.publicKeys = append(stub.publicKeys, publicKey)
	stub.vaultIDs = append(stub.vaultIDs, vaultID)
	return stub.err
}

func (stub *editSSHKeyAgentStub) AddSSHKey(privateKey crypto.PrivateKey, comment, vaultID, sessionID string) error {
	stub.privateKeys = append(stub.privateKeys, privateKey)
	stub.comments = append(stub.comments, comment)
	stub.vaultIDs = append(stub.vaultIDs, vaultID)
	stub.sessionIDs = append(stub.sessionIDs, sessionID)
	return stub.addErr
}

func (stub *editSSHKeyAgentStub) UpdateSSHKeyComment(publicKey ssh.PublicKey, comment, vaultID string) error {
	stub.updated = append(stub.updated, vaultID+":"+ssh.FingerprintSHA256(publicKey)+":"+comment)
	return stub.updateErr
}

func (*editSSHKeyAgentStub) Close() error { return nil }

func TestEditScriptedLoginFieldsWithoutTTY(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = newPrompter(strings.NewReader(""), base.errOut)
	item, err := model.NewLogin("GitHub", "old-user", "old-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, base.storage.StoreItem(vault, item))
	path := "Personal/login/GitHub"
	out, stderr, err := executeSubcommand(t, []string{"edit", "--session", "active", "--name", "GitHub New", "--username", "mario", "--password-stdin", path}, newEditCommand, base, "new-password\n")
	require.NoError(t, err)
	require.Empty(t, out)
	require.Empty(t, stderr)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := loaded.FindItem("GitHub New", model.LoginItemType)
	require.NoError(t, err)
	got, err := base.storage.LoadItem(loaded, updated.ID)
	require.NoError(t, err)
	login, _, err := got.BasicAuth()
	require.NoError(t, err)
	require.Equal(t, "mario", login.Username.Value)
	require.Equal(t, "new-password", login.Password.Value)
}

// TestEditScriptedLoginUsernamePresence preserves or clears the username based on flag presence.
func TestEditScriptedLoginUsernamePresence(t *testing.T) {
	for _, testCase := range []struct {
		name              string
		flags             []string
		input             string
		usernameAbsent    bool
		credentialAbsent  bool
		wantTitle         string
		wantUsername      string
		wantUsernameField bool
		wantFieldType     string
		wantError         bool
	}{
		{name: "omitted username", flags: []string{"--password-stdin"}, input: "new-password\n", wantUsername: "old-user", wantUsernameField: true, wantFieldType: cxf.FieldTypeString},
		{name: "clear existing username", flags: []string{"--username="}, wantUsernameField: true, wantFieldType: cxf.FieldTypeString},
		{name: "set username when field is absent", flags: []string{"--username=mario"}, usernameAbsent: true, wantUsername: "mario", wantUsernameField: true, wantFieldType: cxf.FieldTypeString},
		{name: "explicitly empty username when field is absent", flags: []string{"--username="}, usernameAbsent: true, wantUsernameField: true, wantFieldType: cxf.FieldTypeString},
		{name: "omit username when field is absent", flags: []string{"--name=GitHub Updated"}, usernameAbsent: true, wantTitle: "GitHub Updated"},
		{name: "preserve existing username metadata", flags: []string{"--username=mario"}, wantUsername: "mario", wantUsernameField: true, wantFieldType: "opaque-login-name"},
		{name: "missing BasicAuth credential", flags: []string{"--username=mario"}, credentialAbsent: true, wantError: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			base.prompter = newPrompter(strings.NewReader(""), base.errOut)
			item, err := model.NewLogin("GitHub", "old-user", "old-password", model.PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			originalSubtitle := "Imported account"
			item.Subtitle = &originalSubtitle
			if testCase.credentialAbsent {
				item.Credentials = item.Credentials[:0]
			} else if testCase.usernameAbsent {
				credential, index, err := item.BasicAuth()
				require.NoError(t, err)
				credential.Username = nil
				require.NoError(t, item.SetBasicAuth(index, credential))
			} else if testCase.name == "preserve existing username metadata" {
				item.Credentials[0] = test.BasicAuthCredentialFixture(t, "old-user", "old-password", false)
			}
			if !testCase.credentialAbsent {
				require.NoError(t, item.SetNote(-1, cxf.Note{
					Type: cxf.CredentialTypeNote,
					Content: cxf.EditableField{
						FieldType: cxf.FieldTypeString,
						Value:     "unrelated credential",
					},
				}))
			}
			require.NoError(t, base.storage.StoreItem(vault, item))

			args := []string{"edit", "--session", "active"}
			args = append(args, testCase.flags...)
			args = append(args, "Personal/login/GitHub")
			_, _, err = executeSubcommand(t, args, newEditCommand, base, testCase.input)
			if testCase.wantError {
				require.ErrorContains(t, err, "basic-auth credential is missing")
			} else {
				require.NoError(t, err)
			}

			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			wantTitle := testCase.wantTitle
			if wantTitle == "" {
				wantTitle = "GitHub"
			}
			summary, err := loaded.FindItem(wantTitle, model.LoginItemType)
			require.NoError(t, err)
			if testCase.wantUsername == "" {
				require.Nil(t, summary.Subtitle)
			} else {
				require.Equal(t, &testCase.wantUsername, summary.Subtitle)
			}
			updated, err := base.storage.LoadItem(loaded, summary.ID)
			require.NoError(t, err)
			require.Equal(t, &originalSubtitle, updated.Subtitle)
			if testCase.credentialAbsent {
				require.Empty(t, updated.Credentials)
				return
			}
			login, _, err := updated.BasicAuth()
			require.NoError(t, err)
			if testCase.wantUsernameField {
				require.NotNil(t, login.Username)
				require.Equal(t, testCase.wantUsername, login.Username.Value)
				require.Equal(t, testCase.wantFieldType, login.Username.FieldType)
				if testCase.name == "preserve existing username metadata" {
					test.AssertUsernameMetadata(t, *login.Username, updated.Credentials[0])
				}
			} else {
				require.Nil(t, login.Username)
			}
			if testCase.name == "omitted username" {
				require.Equal(t, "new-password", login.Password.Value)
			} else {
				require.Equal(t, "old-password", login.Password.Value)
			}
			note, _, err := updated.Note()
			require.NoError(t, err)
			require.Equal(t, "unrelated credential", note.Content.Value)
		})
	}
}

func TestEditSSHKeyRevokesPreviousManagedIdentity(t *testing.T) {
	legacyKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	legacyPublic, err := ssh.NewPublicKey(legacyKey.Public())
	require.NoError(t, err)
	legacyPEM, err := ssh.MarshalPrivateKey(legacyKey, "previous-comment")
	require.NoError(t, err)
	for _, testCase := range []struct {
		name        string
		addToAgent  bool
		action      string
		removeErr   error
		wantRemove  bool
		wantEnabled bool
		wantTitle   string
		wantWarning string
		sessionID   string
		wantAdd     bool
		addErr      error
		updateErr   error
		wantComment string
		wantUpdate  bool
	}{
		{name: "replace key", action: "replace", wantRemove: true, wantTitle: "Deploy"},
		{name: "replace key with agent enabled", addToAgent: true, action: "replace", wantRemove: true, wantEnabled: true, wantTitle: "Deploy"},
		{name: "replace key with CLI session", addToAgent: true, action: "replace", wantRemove: true, wantEnabled: true, wantTitle: "Deploy", sessionID: "active", wantAdd: true},
		{name: "generate replacement for RSA key", addToAgent: true, action: "generate", wantRemove: true, wantEnabled: true, wantTitle: "Deploy", sessionID: "active", wantAdd: true},
		{name: "disable agent", addToAgent: true, action: "disable", wantRemove: true, wantTitle: "Deploy"},
		{name: "enable agent with CLI session", action: "enable", wantEnabled: true, wantTitle: "Deploy", sessionID: "active", wantAdd: true},
		{name: "enable agent without CLI session", action: "enable", wantEnabled: true, wantTitle: "Deploy"},
		{name: "expired CLI session", action: "enable", wantEnabled: true, wantTitle: "Deploy", sessionID: "expired", wantAdd: true, addErr: errors.New("session expired"), wantWarning: "could not add SSH key to the agent: session expired"},
		{name: "same public key with changed comment", addToAgent: true, action: "reimport", wantEnabled: true, wantTitle: "Deploy", sessionID: "active"},
		{name: "comment only password operation", addToAgent: true, action: "comment", wantEnabled: true, wantTitle: "Deploy", wantComment: "  nouveau 🔑  ", wantUpdate: true},
		{name: "comment only session operation", addToAgent: true, action: "comment", wantEnabled: true, wantTitle: "Deploy", wantComment: "session comment", sessionID: "active", wantUpdate: true},
		{name: "cleared comment", addToAgent: true, action: "comment", wantEnabled: true, wantTitle: "Deploy", wantComment: "", wantUpdate: true},
		{name: "disabled comment edit", action: "comment", wantTitle: "Deploy", wantComment: "disabled item"},
		{name: "comment update warning", addToAgent: true, action: "comment", wantEnabled: true, wantTitle: "Deploy", wantComment: "updated", wantUpdate: true, updateErr: errors.New("agent unavailable"), wantWarning: "could not update SSH key comment in the agent: agent unavailable"},
		{name: "unrelated rename", addToAgent: true, action: "rename", wantEnabled: true, wantTitle: "Renamed", sessionID: "active"},
		{name: "reports removal failure", action: "replace", removeErr: errors.New("agent refused removal"), wantRemove: true, wantTitle: "Deploy", wantWarning: "could not remove SSH key from the agent: agent refused removal"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			previousCredential, err := model.EncodeSSHKey(legacyKey, legacyPublic.Type(), "previous-comment")
			require.NoError(t, err)
			item, err := model.NewSSHKey("Deploy", previousCredential, "", model.PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			item.Metadata.AddToAgent = testCase.addToAgent
			require.NoError(t, base.storage.StoreItem(vault, item))

			replacementKey, err := sshkey.GenerateKey()
			require.NoError(t, err)
			stub := &editSSHKeyAgentStub{err: testCase.removeErr, addErr: testCase.addErr, updateErr: testCase.updateErr, vaultKey: vault.Key()}
			agentClientCalls := 0
			base.agentClient = func(string) (agent.PawAgent, error) {
				agentClientCalls++
				return stub, nil
			}
			base.prompter = newPrompter(strings.NewReader(""), base.errOut)
			base.prompter.readPassword = func() ([]byte, error) {
				return []byte("test vault password"), nil
			}
			args := []string{"edit"}
			if testCase.sessionID != "" {
				args = append(args, "--session", testCase.sessionID)
			}
			switch testCase.action {
			case "replace":
				base.readFile = func(string) ([]byte, error) { return replacementKey.MarshalPrivateKey(), nil }
				args = append(args, "--input", "replacement.key")
			case "generate":
				args = append(args, "--generate-key")
			case "disable":
				base.prompter = testInteractivePrompter(t, "1\n\nn\nn\nn\n4\n")
				base.prompter.readPassword = func() ([]byte, error) {
					return []byte("test vault password"), nil
				}
			case "enable":
				base.prompter = testInteractivePrompter(t, "1\n\ny\nn\nn\n4\n")
				base.prompter.readPassword = func() ([]byte, error) {
					return []byte("test vault password"), nil
				}
			case "reimport":
				base.readFile = func(string) ([]byte, error) { return pem.EncodeToMemory(legacyPEM), nil }
				args = append(args, "--input", "same.key")
			case "rename":
				args = append(args, "--name", "Renamed")
			case "comment":
				args = append(args, "--comment", testCase.wantComment)
			}
			args = append(args, "Personal/ssh_key/Deploy")
			out, stderr, err := executeSubcommand(t, args, newEditCommand, base, "")
			require.NoError(t, err)
			require.Empty(t, out)
			if testCase.wantWarning != "" {
				require.Contains(t, stderr, testCase.wantWarning)
			}
			if testCase.action == "replace" || testCase.action == "reimport" || testCase.action == "generate" {
				require.Contains(t, stderr, "Replacement key fingerprint")
			} else if testCase.wantWarning == "" {
				require.Empty(t, stderr)
			}
			if testCase.wantRemove {
				require.Equal(t, 1, len(stub.publicKeys))
				_, expectedPublicKey, err := model.ParseSSHKey(previousCredential)
				require.NoError(t, err)
				require.Equal(t, expectedPublicKey.Marshal(), stub.publicKeys[0].Marshal())
				require.Equal(t, vault.Accounts[0].ID, stub.vaultIDs[0])
			} else {
				require.Empty(t, stub.publicKeys)
			}
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loaded.FindItem(testCase.wantTitle, model.SSHKeyItemType)
			require.NoError(t, err)
			updated, err := base.storage.LoadItem(loaded, summary.ID)
			require.NoError(t, err)
			require.Equal(t, testCase.wantEnabled, updated.Metadata.AddToAgent)
			if testCase.wantUpdate {
				credential, err := updated.SSHKey()
				require.NoError(t, err)
				require.Equal(t, testCase.wantComment, credential.KeyComment)
				require.Empty(t, stub.publicKeys)
				require.Empty(t, stub.privateKeys)
				require.Empty(t, stub.sessionIDs)
				require.Len(t, stub.updated, 1)
				_, expectedPublic, err := model.ParseSSHKey(credential)
				require.NoError(t, err)
				require.Equal(t, vault.Accounts[0].ID+":"+ssh.FingerprintSHA256(expectedPublic)+":"+testCase.wantComment, stub.updated[0])
			} else {
				require.Empty(t, stub.updated)
			}

			expectedPublic := legacyPublic
			expectedComment := "previous-comment"
			switch testCase.action {
			case "replace":
				expectedPublic = replacementKey.PublicKey()
			case "generate":
				credential, err := updated.SSHKey()
				require.NoError(t, err)
				require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, credential.KeyType)
				_, expectedPublic, err = model.ParseSSHKey(credential)
				require.NoError(t, err)
				require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, expectedPublic.Type())
				require.Contains(t, stderr, "Replacement key fingerprint: "+ssh.FingerprintSHA256(expectedPublic))
				history, err := updated.History()
				require.NoError(t, err)
				require.Len(t, history.Entries, 1)
				require.Equal(t, item.Credentials, history.Entries[0].Item.Credentials)
			}
			if testCase.wantAdd {
				require.Len(t, stub.privateKeys, 1)
				signer, err := ssh.NewSignerFromKey(stub.privateKeys[0])
				require.NoError(t, err)
				require.Equal(t, expectedComment, stub.comments[0])
				require.Equal(t, expectedPublic.Marshal(), signer.PublicKey().Marshal())
				require.Equal(t, vault.Accounts[0].ID, stub.vaultIDs[len(stub.vaultIDs)-1])
				require.Equal(t, testCase.sessionID, stub.sessionIDs[0])
			} else {
				require.Empty(t, stub.privateKeys)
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
			if testCase.wantUpdate {
				wantAgentClientCalls++
			}
			require.Equal(t, wantAgentClientCalls, agentClientCalls)
		})
	}
}

func TestEditPasswordFromStdinDoesNotSavePartialChanges(t *testing.T) {
	base, vault := addTestCommand(t)
	item, err := model.NewLogin("GitHub", "old-user", "old-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, base.storage.StoreItem(vault, item))
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--name", "Renamed", "--username", "mario", "--password-stdin", "Personal/login/GitHub"}, newEditCommand, base, "\n")
	require.Error(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	unchanged, err := loaded.FindItem("GitHub", model.LoginItemType)
	require.NoError(t, err)
	got, err := base.storage.LoadItem(loaded, unchanged.ID)
	require.NoError(t, err)
	login, _, err := got.BasicAuth()
	require.NoError(t, err)
	require.Equal(t, "old-user", login.Username.Value)
	require.Equal(t, "old-password", login.Password.Value)
}

func TestEditCustomFieldCancellationDoesNotSavePartialChanges(t *testing.T) {
	base, vault := addTestCommand(t)
	item, err := model.NewNote("Memo", "content")
	require.NoError(t, err)
	require.NoError(t, item.AppendCustomFields(cxf.CustomFields{Type: cxf.CredentialTypeCustomFields, Fields: []cxf.EditableField{
		{FieldType: cxf.FieldTypeString, Label: "Existing", Value: "keep"},
	}}))
	require.NoError(t, base.storage.StoreItem(vault, item))

	prompts := testInteractivePrompter(t, "2\n1\nNew field\n")
	formCount := 0
	prompts.runForm = func(form *huh.Form) error {
		formCount++
		if formCount == 4 {
			return errCanceled
		}
		return form.WithAccessible(true).Run()
	}
	base.prompter = prompts
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/note/Memo"}, newEditCommand, base, "")
	require.ErrorIs(t, err, errCanceled)

	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Memo", model.NoteItemType)
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	groups, err := updated.CustomFields()
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, "Existing", groups[0].Credential.Fields[0].Label)
	require.Equal(t, "keep", groups[0].Credential.Fields[0].Value)
	require.Len(t, groups[0].Credential.Fields, 1)
}
