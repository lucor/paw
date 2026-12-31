// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"bytes"
	"crypto"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"charm.land/huh/v2"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/sshkey"
	"go.lucor.dev/paw/internal/storage"
	"go.lucor.dev/paw/internal/test"
)

func TestReadSecretLine(t *testing.T) {
	readerError := errors.New("reader failed")
	for _, tc := range []struct {
		name       string
		input      io.Reader
		allowEmpty bool
		want       string
		wantErr    string
	}{
		{name: "missing", input: strings.NewReader(""), allowEmpty: true, wantErr: "expected one nonempty line"},
		{name: "LF allowed", input: strings.NewReader("\n"), allowEmpty: true},
		{name: "CRLF allowed", input: strings.NewReader("\r\n"), allowEmpty: true},
		{name: "LF rejected", input: strings.NewReader("\n"), wantErr: "expected one nonempty line"},
		{name: "CRLF rejected", input: strings.NewReader("\r\n"), wantErr: "expected one nonempty line"},
		{name: "standalone CR", input: strings.NewReader("\r"), allowEmpty: true, wantErr: "expected one nonempty line"},
		{name: "no terminator", input: strings.NewReader("secret"), want: "secret"},
		{name: "LF", input: strings.NewReader("secret\n"), want: "secret"},
		{name: "CRLF and spaces", input: strings.NewReader("  secret  \r\n"), allowEmpty: true, want: "  secret  "},
		{name: "trailing CR", input: strings.NewReader("secret\r"), want: "secret"},
		{name: "multiline", input: strings.NewReader("secret\nmore\n"), allowEmpty: true, wantErr: "expected one nonempty line"},
		{name: "reader error", input: iotest.ErrReader(readerError), allowEmpty: true, wantErr: "reader failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readSecretLine(tc.input, tc.allowEmpty)
			if tc.wantErr != "" {
				require.EqualError(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tc.want, got)
		})
	}
}

func TestAddSubcommandValidation(t *testing.T) {
	for _, args := range [][]string{
		{"login", "--password-stdin", "--totp-stdin", "vault", "name"},
		{"password", "--generate-password", "--password-stdin", "vault", "name"},
		{"login", "--totp-stdin", "vault", "name"},
		{"login", "--url=http://example.com", "vault", "name"},
		{"login", "--url=%", "vault", "name"},
		{"login", "--password=value", "vault", "name"},
		{"login", "--totp-secret=value", "vault", "name"},
		{"note", "--input", "file", "vault", "name"},
		{"ssh-key", "--input", "-", "vault", "name"},
		{"ssh-key", "--password-stdin", "vault", "name"},
		{"note", "vault", "name", "extra"},
		{"note", "vault", ""},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			out, stderr, err := executeSubcommand(t, append([]string{"add"}, args...), newAddCommand, &command{}, "")
			require.Empty(t, out)
			require.Empty(t, stderr)
			var exit interface{ ExitCode() int }
			require.ErrorAs(t, err, &exit)
			require.Equal(t, ExitCodeInvalidArguments, exit.ExitCode())
		})
	}
}

func TestAddRejectsMultipleStdinConsumersBeforeReadingOrSaving(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		item func(*testing.T) *model.Item
	}{
		{
			name: "login password and TOTP",
			args: []string{"add", "--session", "active", "login", "--password-stdin", "--totp-stdin", "Personal", "Existing"},
			item: func(t *testing.T) *model.Item {
				item, err := model.NewLogin("Existing", "alice", "saved password", model.PasswordSettings{Mode: paw.CustomPassword})
				require.NoError(t, err)
				return item
			},
		},
		{
			name: "Credit Card values",
			args: []string{"add", "--session", "active", "credit-card", "--number-stdin", "--pin-stdin", "Personal", "Existing"},
			item: func(t *testing.T) *model.Item {
				return creditCardTestItem(t, "Existing")
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			original := tc.item(t)
			require.NoError(t, base.storage.StoreItem(vault, original))
			input := "first secret\nsecond secret\n"
			reader := strings.NewReader(input)
			cmd := newAddCommand(base)
			cmd.ExitErrHandler = leaveExitToCaller
			cmd.Reader = reader
			cmd.Writer = io.Discard
			cmd.ErrWriter = io.Discard
			err := cmd.Run(t.Context(), tc.args)
			require.ErrorContains(t, err, "stdin-consuming options cannot be combined")
			require.Equal(t, len(input), reader.Len())

			loadedVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			persisted, err := loadedVault.FindItem("Existing", original.Metadata.Type)
			require.NoError(t, err)
			updated, err := base.storage.LoadItem(loadedVault, persisted.ID)
			require.NoError(t, err)
			require.Equal(t, original.Credentials, updated.Credentials)
		})
	}
}

func TestAddScriptedItems(t *testing.T) {
	base, vault := addTestCommand(t)
	_, ed25519Key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	for _, tc := range []struct {
		name     string
		args     []string
		input    string
		kind     model.ItemType
		imported crypto.Signer
	}{
		{
			name:  "website",
			args:  []string{"login", "--url", "example.com", "--username", "alice", "--generate-password", "--totp-stdin"},
			input: "JBSWY3DPEHPK3PXP\n",
			kind:  model.LoginItemType,
		},
		{
			name:  "raw-totp",
			args:  []string{"login", "--generate-password", "--totp-stdin"},
			input: "jbsw y3dp ehpk 3pxp\r\n",
			kind:  model.LoginItemType,
		},
		{
			name:  "existing",
			args:  []string{"password", "--password-stdin"},
			input: " keep the spaces \r\n",
			kind:  model.PasswordItemType,
		},
		{
			name:  "memo",
			args:  []string{"note", "--input", "-"},
			input: "first line\nsecond line\n",
			kind:  model.NoteItemType,
		},
		{
			name:     "imported-ed25519",
			args:     []string{"ssh-key", "--add-to-agent"},
			kind:     model.SSHKeyItemType,
			imported: ed25519Key,
		},
		{
			name:     "imported-rsa",
			args:     []string{"ssh-key", "--add-to-agent"},
			kind:     model.SSHKeyItemType,
			imported: rsaKey,
		},
		{
			name: "generated",
			args: []string{"ssh-key"},
			kind: model.SSHKeyItemType,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"add", "--session", "active"}, tc.args...)
			if tc.imported != nil {
				block, err := ssh.MarshalPrivateKey(tc.imported, "imported key")
				require.NoError(t, err)
				keyFile := filepath.Join(test.TempDir(t), "key")
				require.NoError(t, os.WriteFile(keyFile, pem.EncodeToMemory(block), 0o600))
				args = append(args, "--input", keyFile)
			}
			args = append(args, "Personal", tc.name, "--tag", "example", "--tag", "second", "--tag", "example")
			out, stderr, err := executeSubcommand(t, args, newAddCommand, base, tc.input)
			require.NoError(t, err)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loaded.FindItem(tc.name, tc.kind)
			require.NoError(t, err)
			require.Equal(t, summary.ID+"\n", out)
			item, err := base.storage.LoadItem(loaded, summary.ID)
			require.NoError(t, err)
			require.Equal(t, []string{"example", "second"}, item.Tags)
			switch tc.kind {
			case model.LoginItemType:
				auth, _, err := item.BasicAuth()
				require.NoError(t, err)
				require.Len(t, auth.Password.Value, paw.RandomPasswordDefaultLength)
				require.Equal(t, paw.RandomPasswordDefaultFormat, model.PasswordSettingsFromField(auth.Password).Format)
				credentials, err := model.DecodeCredentials(item.Credentials)
				require.NoError(t, err)
				require.Equal(t, "JBSWY3DPEHPK3PXP", credentials.TOTP.Secret)
				if tc.name == "website" {
					require.Equal(t, "alice", auth.Username.Value)
					require.Equal(t, []string{"https://example.com"}, item.Scope.URLs)
					require.Empty(t, credentials.TOTP.Issuer)
					require.Empty(t, credentials.TOTP.Username)
					require.Equal(t, strings.ToLower(string(paw.TOTPHashDefault)), credentials.TOTP.Algorithm)
					require.EqualValues(t, paw.TOTPDigitsDefault, credentials.TOTP.Digits)
					require.EqualValues(t, paw.TOTPIntervalDefault, credentials.TOTP.Period)
				}
				require.Empty(t, stderr)
			case model.PasswordItemType:
				auth, _, err := item.BasicAuth()
				require.NoError(t, err)
				require.Equal(t, " keep the spaces ", auth.Password.Value)
				require.Empty(t, stderr)
			case model.NoteItemType:
				note, _, err := item.Note()
				require.NoError(t, err)
				require.Equal(t, tc.input, note.Content.Value)
			case model.SSHKeyItemType:
				require.Equal(t, tc.imported != nil, item.Metadata.AddToAgent)
				credential, err := item.SSHKey()
				require.NoError(t, err)
				private, public, err := model.ParseSSHKey(credential)
				require.NoError(t, err)
				if tc.imported != nil {
					original, err := ssh.NewPublicKey(tc.imported.Public())
					require.NoError(t, err)
					require.Equal(t, original.Type(), credential.KeyType)
					require.Equal(t, original.Marshal(), public.Marshal())
					signer, err := ssh.NewSignerFromKey(private)
					require.NoError(t, err)
					message := []byte("imported key reloaded from vault")
					signature, err := signer.Sign(rand.Reader, message)
					require.NoError(t, err)
					require.NoError(t, original.Verify(message, signature))
				} else {
					require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, credential.KeyType)
					require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, public.Type())
				}
				require.Equal(t, "The key fingerprint is:\n"+ssh.FingerprintSHA256(public)+"\n", stderr)
			}
		})
	}
}

func TestAddGeneratedPasswordsUsePersistedSettingsAndMetadata(t *testing.T) {
	base, vault := addTestCommand(t)
	settings, err := base.storage.ReadSettings()
	require.NoError(t, err)
	settings.Password.Random.DefaultLength = 27
	settings.Password.Random.DefaultFormat = paw.UppercaseFormat | paw.DigitsFormat
	require.NoError(t, base.storage.UpdateSettings(func(current *model.Settings) error {
		current.Password.Random.DefaultLength = settings.Password.Random.DefaultLength
		current.Password.Random.DefaultFormat = settings.Password.Random.DefaultFormat
		return nil
	}))
	settingsPath := filepath.Join(base.storage.Root(), "paw.json")
	settingsBefore, err := os.ReadFile(settingsPath)
	require.NoError(t, err)

	for _, testCase := range []struct {
		name string
		args []string
		kind model.ItemType
	}{
		{name: "password", args: []string{"password", "--generate-password"}, kind: model.PasswordItemType},
		{name: "login", args: []string{"login", "--generate-password", "--username", "alice", "--url", "example.test"}, kind: model.LoginItemType},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			args := append([]string{"add", "--session", "active"}, testCase.args...)
			args = append(args, "Personal", testCase.name)
			_, _, err := executeSubcommand(t, args, newAddCommand, base, "")
			require.NoError(t, err)
			loadedVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loadedVault.FindItem(testCase.name, testCase.kind)
			require.NoError(t, err)
			item, err := base.storage.LoadItem(loadedVault, summary.ID)
			require.NoError(t, err)
			auth, _, err := item.BasicAuth()
			require.NoError(t, err)
			settings := model.PasswordSettingsFromField(auth.Password)
			require.Equal(t, paw.RandomPassword, settings.Mode)
			require.Equal(t, 27, settings.Length)
			require.Equal(t, paw.UppercaseFormat|paw.DigitsFormat, settings.Format)
		})
	}
	settingsAfter, err := os.ReadFile(settingsPath)
	require.NoError(t, err)
	require.Equal(t, settingsBefore, settingsAfter, "adding items must not rewrite settings")
}

func TestEditGeneratedPasswordUsesPersistedSettingsAndMetadata(t *testing.T) {
	base, vault := addTestCommand(t)
	item, err := model.NewPassword("Stored", "old-value", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, base.storage.StoreItem(vault, item))
	settings, err := base.storage.ReadSettings()
	require.NoError(t, err)
	settings.Password.Random.DefaultLength = 31
	settings.Password.Random.DefaultFormat = paw.LowercaseFormat | paw.SymbolsFormat
	require.NoError(t, base.storage.UpdateSettings(func(current *model.Settings) error {
		current.Password.Random.DefaultLength = settings.Password.Random.DefaultLength
		current.Password.Random.DefaultFormat = settings.Password.Random.DefaultFormat
		return nil
	}))
	base.passwordSettings = &settings.Password
	base.prompter = testInteractivePrompter(t, "y\n2\n\n\n")
	cmd := &EditCmd{command: base, itemPath: itemPath{itemType: model.PasswordItemType}}
	err = cmd.editPassword(item)
	require.NoError(t, err)
	require.NoError(t, base.storage.StoreItem(vault, item))
	loadedVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := loadedVault.FindItem("Stored", model.PasswordItemType)
	require.NoError(t, err)
	loaded, err := base.storage.LoadItem(loadedVault, updated.ID)
	require.NoError(t, err)
	auth, _, err := loaded.BasicAuth()
	require.NoError(t, err)
	passwordSettings := model.PasswordSettingsFromField(auth.Password)
	require.Equal(t, paw.RandomPassword, passwordSettings.Mode)
	require.Equal(t, 31, passwordSettings.Length)
	require.Equal(t, paw.LowercaseFormat|paw.SymbolsFormat, passwordSettings.Format)
	require.NotEqual(t, "old-value", auth.Password.Value)
}

func TestAddInteractiveGeneratedPasswordUsesConfiguredDefaultsAndMetadata(t *testing.T) {
	settings := model.NewDefaultSettings().Password
	settings.Random.DefaultLength = 33
	settings.Random.DefaultFormat = paw.UppercaseFormat | paw.SymbolsFormat
	base := &command{
		passwordSettings: &settings,
		prompter:         testInteractivePrompter(t, "alice\n2\n\n\n", "https://example.test"),
	}
	cmd := &AddCmd{command: base, itemPath: itemPath{itemName: "Account", itemType: model.LoginItemType}}
	item, err := cmd.newLogin()
	require.NoError(t, err)
	auth, _, err := item.BasicAuth()
	require.NoError(t, err)
	passwordSettings := model.PasswordSettingsFromField(auth.Password)
	require.Equal(t, paw.RandomPassword, passwordSettings.Mode)
	require.Equal(t, 33, passwordSettings.Length)
	require.Equal(t, paw.UppercaseFormat|paw.SymbolsFormat, passwordSettings.Format)
}

func TestAddSSHKeyRegistersEnabledKeyForSession(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		importKey  bool
		addToAgent bool
		sessionID  string
		addErr     error
	}{
		{name: "imported with session", importKey: true, addToAgent: true, sessionID: "active"},
		{name: "generated with session", addToAgent: true, sessionID: "active"},
		{name: "without session waits until unlock", importKey: true, addToAgent: true},
		{name: "not enabled", sessionID: "active"},
		{name: "agent failure warns but keeps item", importKey: true, addToAgent: true, sessionID: "active", addErr: errors.New("agent rejected key")},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			generated, err := sshkey.GenerateKey()
			require.NoError(t, err)
			base.generateSSHKey = func() (*generatedSSHKey, error) {
				return &generatedSSHKey{PrivateKey: string(generated.MarshalPrivateKey())}, nil
			}
			base.readFile = func(string) ([]byte, error) { return generated.MarshalPrivateKey(), nil }
			calls := &addTestAgentCalls{}
			agentClientCalls := 0
			base.agentClient = func(string) (agent.PawAgent, error) {
				agentClientCalls++
				return addTestAgent{key: vault.Key(), calls: calls, err: testCase.addErr}, nil
			}
			if testCase.sessionID == "" {
				base.prompter = testInteractivePrompter(t, "\n")
				base.prompter.readPassword = func() ([]byte, error) {
					return []byte("test vault password"), nil
				}
			}
			args := []string{"add"}
			if testCase.sessionID != "" {
				args = append(args, "--session", testCase.sessionID)
			}
			args = append(args, "ssh-key")
			args = append(args, "--comment=")
			if testCase.importKey {
				args = append(args, "--input", "imported.key")
			}
			if testCase.addToAgent {
				args = append(args, "--add-to-agent")
			}
			args = append(args, "Personal", "Deploy")
			out, stderr, err := executeSubcommand(t, args, newAddCommand, base, "")
			require.NoError(t, err)
			id := strings.TrimSpace(out)
			require.NotEmpty(t, id)
			if testCase.addErr != nil {
				require.Contains(t, stderr, "could not add SSH key to the agent: agent rejected key")
			} else {
				require.NotContains(t, stderr, "could not add SSH key to the agent")
			}
			wantAddCalls := 0
			if testCase.addToAgent && testCase.sessionID != "" {
				wantAddCalls = 1
			}
			require.Len(t, calls.sshKeys, wantAddCalls)
			wantAgentClientCalls := 0
			if testCase.sessionID != "" {
				wantAgentClientCalls++
			}
			if testCase.addToAgent && testCase.sessionID != "" {
				wantAgentClientCalls++
			}
			require.Equal(t, wantAgentClientCalls, agentClientCalls)

			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loaded.FindItem("Deploy", model.SSHKeyItemType)
			require.NoError(t, err)
			require.Equal(t, id, summary.ID)
			item, err := base.storage.LoadItem(loaded, summary.ID)
			require.NoError(t, err)
			require.Equal(t, testCase.addToAgent, item.Metadata.AddToAgent)
			if len(calls.sshKeys) == 1 {
				credential, err := item.SSHKey()
				require.NoError(t, err)
				_, storedPublicKey, err := model.ParseSSHKey(credential)
				require.NoError(t, err)
				registeredCredential, err := model.EncodeSSHKey(calls.sshKeys[0].privateKey, storedPublicKey.Type(), calls.sshKeys[0].comment)
				require.NoError(t, err)
				_, registeredPublicKey, err := model.ParseSSHKey(registeredCredential)
				require.NoError(t, err)
				require.Equal(t, storedPublicKey.Marshal(), registeredPublicKey.Marshal())
				require.Equal(t, credential.KeyComment, calls.sshKeys[0].comment)
				require.Equal(t, vault.Accounts[0].ID, calls.sshKeys[0].vaultID)
				require.Equal(t, testCase.sessionID, calls.sshKeys[0].sessionID)
			}
		})
	}
}

// TestAddSSHKeyExplicitFalseAgentFlagSkipsPrompt distinguishes an explicit false from an omitted flag.
func TestAddSSHKeyExplicitFalseAgentFlagSkipsPrompt(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		flag        string
		input       string
		wantEnabled bool
	}{
		{name: "omitted flag prompts", input: "\ny\n", wantEnabled: true},
		{name: "explicit false skips prompt", flag: "--add-to-agent=false", input: "\n"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			base.prompter = testInteractivePrompter(t, testCase.input)
			args := []string{"add", "--session", "active", "ssh-key"}
			if testCase.flag != "" {
				args = append(args, testCase.flag)
			}
			args = append(args, "Personal", "Deploy")
			_, _, err := executeSubcommand(t, args, newAddCommand, base, "")
			require.NoError(t, err)

			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loaded.FindItem("Deploy", model.SSHKeyItemType)
			require.NoError(t, err)
			item, err := base.storage.LoadItem(loaded, summary.ID)
			require.NoError(t, err)
			require.Equal(t, testCase.wantEnabled, item.Metadata.AddToAgent)
		})
	}
}

func TestAddInteractiveSelection(t *testing.T) {
	base, vault := addTestCommand(t)
	// Select the first vault and the Note type, then give the item a name.
	base.prompter = testInteractivePrompter(t, "1\ntest vault password\n3\nMemo\nn\n", "  note body  \nsecond line\n")
	out, _, err := executeSubcommand(t, []string{"add", "--session", "active"}, newAddCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Memo", model.NoteItemType)
	require.NoError(t, err)
	require.Equal(t, summary.ID+"\n", out)
	item, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	note, _, err := item.Note()
	require.NoError(t, err)
	require.Equal(t, "  note body  \nsecond line\n", note.Content.Value)
}

func TestAddInteractiveSlashTitle(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = testInteractivePrompter(t, "1\ntest vault password\n3\nMemo/one\nn\n", "body\n")
	_, _, err := executeSubcommand(t, []string{"add", "--session", "active"}, newAddCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	_, err = loaded.FindItem("Memo/one", model.NoteItemType)
	require.NoError(t, err)
}

func TestAddLoginExplicitlyEmptyFieldsSuppressPrompts(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		flags     []string
		input     string
		multiline string
		wantUser  string
		wantURL   string
	}{
		{
			name:      "omitted flags prompt",
			input:     "alice\n",
			multiline: "https://login.example.test",
			wantUser:  "alice",
			wantURL:   "https://login.example.test",
		},
		{
			name:      "prompt normalizes website",
			input:     "alice\n",
			multiline: "login.example.test",
			wantUser:  "alice",
			wantURL:   "https://login.example.test",
		},
		{
			name:     "explicit empty flags skip prompts",
			flags:    []string{"--username=", "--url="},
			wantUser: "",
			wantURL:  "",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			if testCase.multiline == "" {
				base.prompter = testInteractivePrompter(t, testCase.input)
			} else {
				base.prompter = testInteractivePrompter(t, testCase.input, testCase.multiline)
			}
			if testCase.name == "explicit empty flags skip prompts" {
				base.prompter.runForm = func(*huh.Form) error {
					t.Fatal("explicitly empty flags must suppress login prompts")
					return nil
				}
			}
			args := []string{"add", "--session", "active", "login", "--generate-password"}
			args = append(args, testCase.flags...)
			args = append(args, "Personal", "Account")
			_, _, err := executeSubcommand(t, args, newAddCommand, base, "")
			require.NoError(t, err)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loaded.FindItem("Account", model.LoginItemType)
			require.NoError(t, err)
			if testCase.wantUser == "" {
				require.Nil(t, summary.Subtitle)
			} else {
				require.Equal(t, &testCase.wantUser, summary.Subtitle)
			}
			item, err := base.storage.LoadItem(loaded, summary.ID)
			require.NoError(t, err)
			require.Nil(t, item.Subtitle)
			auth, _, err := item.BasicAuth()
			require.NoError(t, err)
			require.Equal(t, testCase.wantUser, auth.Username.Value)
			if testCase.wantURL == "" {
				require.Nil(t, item.Scope)
			} else {
				require.Equal(t, []string{testCase.wantURL}, item.Scope.URLs)
			}
		})
	}
}

func TestAddWizardCancellationDoesNotStoreItem(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = testInteractivePrompter(t, "")
	base.prompter.runForm = func(*huh.Form) error { return errCanceled }
	_, _, err := executeSubcommand(t, []string{"add", "--session", "active"}, newAddCommand, base, "")
	require.ErrorIs(t, err, errCanceled)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	require.Empty(t, loaded.Accounts[0].Items)
}

func TestAddStdinNeverFallsBackToPrompts(t *testing.T) {
	base, _ := addTestCommand(t)
	for _, session := range []string{"", "expired", "active"} {
		t.Run(session, func(t *testing.T) {
			reader := strings.NewReader("secret\n")
			base.prompter = testInteractivePrompter(t, "")
			base.prompter.runForm = nil
			base.prompter.readPassword = func() ([]byte, error) {
				t.Fatal("unexpected password prompt")
				return nil, nil
			}
			var stdout bytes.Buffer
			base.out = &stdout
			base.errOut = io.Discard
			cmd := newAddCommand(base)
			cmd.Reader = reader
			cmd.ExitErrHandler = leaveExitToCaller
			err := cmd.Run(t.Context(), []string{"add", "login", "--session=" + session, "--password-stdin", "Personal", "name"})
			if session == "active" {
				require.NoError(t, err)
				require.NotEmpty(t, stdout.String())
				require.Zero(t, reader.Len())
			} else {
				require.ErrorContains(t, err, "session")
				require.Empty(t, stdout.String())
				require.Equal(t, len("secret\n"), reader.Len())
			}
		})
	}
}

// addTestCommand creates a vault with an in-process agent session.
func addTestCommand(t *testing.T) (*command, *model.Vault) {
	t.Helper()
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVaultWithPassword(t, store, "Personal", "test vault password")
	base := &command{
		storage:  store,
		now:      time.Now,
		readFile: os.ReadFile,
		agentClient: func(string) (agent.PawAgent, error) {
			return addTestAgent{key: vault.Key()}, nil
		},
		generateSSHKey: func() (*generatedSSHKey, error) {
			key, err := sshkey.GenerateKey()
			if err != nil {
				return nil, err
			}
			return &generatedSSHKey{PrivateKey: string(key.MarshalPrivateKey())}, nil
		},
	}
	return base, vault
}

type addTestAgent struct {
	agent.PawAgent
	key   *paw.Key
	calls *addTestAgentCalls
	err   error
}

type addTestAgentCalls struct {
	sshKeys        []addSSHKeyCall
	removedSSHKeys []removeSSHKeyCall
	commentUpdates []updateSSHKeyCommentCall
}

type addSSHKeyCall struct {
	privateKey crypto.PrivateKey
	comment    string
	vaultID    string
	sessionID  string
}

type removeSSHKeyCall struct {
	publicKey ssh.PublicKey
	vaultID   string
}

type updateSSHKeyCommentCall struct {
	publicKey ssh.PublicKey
	comment   string
	vaultID   string
}

// Key returns the test vault key for the active session.
func (a addTestAgent) Key(_ string, session string) (*paw.Key, error) {
	if session == "invalid" {
		return nil, errors.New("session invalid")
	}
	if session != "active" {
		return nil, errors.New("session expired")
	}
	return a.key, nil
}

func (a addTestAgent) AddSSHKey(privateKey crypto.PrivateKey, comment, vaultID, sessionID string) error {
	if a.calls != nil {
		a.calls.sshKeys = append(a.calls.sshKeys, addSSHKeyCall{
			privateKey: privateKey,
			comment:    comment,
			vaultID:    vaultID,
			sessionID:  sessionID,
		})
	}
	return a.err
}

func (a addTestAgent) RemoveSSHKey(publicKey ssh.PublicKey, vaultID string) error {
	if a.calls != nil {
		a.calls.removedSSHKeys = append(a.calls.removedSSHKeys, removeSSHKeyCall{
			publicKey: publicKey,
			vaultID:   vaultID,
		})
	}
	return nil
}

func (a addTestAgent) UpdateSSHKeyComment(publicKey ssh.PublicKey, comment, vaultID string) error {
	if a.calls != nil {
		a.calls.commentUpdates = append(a.calls.commentUpdates, updateSSHKeyCommentCall{
			publicKey: publicKey,
			comment:   comment,
			vaultID:   vaultID,
		})
	}
	return nil
}

func (addTestAgent) Close() error { return nil }
