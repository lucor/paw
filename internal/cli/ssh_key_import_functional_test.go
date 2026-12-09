// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package cli

import (
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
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
		[]string{"show", "--session", "active", "--field", "public key", itemPath},
		newShowCommand, base, "")
	require.NoError(t, err)
	parsedPublic, comment, _, rest, err := ssh.ParseAuthorizedKey([]byte(out))
	require.NoError(t, err)
	require.Equal(t, replacementPublic.Marshal(), parsedPublic.Marshal())
	require.Equal(t, "Deployment", comment)
	require.Empty(t, rest)
	out, _, err = executeSubcommand(t,
		[]string{"show", "--session", "active", "--field", "private key", itemPath},
		newShowCommand, base, "")
	require.NoError(t, err)
	exported, err := ssh.ParseRawPrivateKey([]byte(out))
	require.NoError(t, err)
	require.True(t, replacement.Equal(exported))
}
