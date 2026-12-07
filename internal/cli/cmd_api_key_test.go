// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package cli

import (
	"bytes"
	"context"
	json "encoding/json/v2"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/storage"
	test "go.lucor.dev/paw/internal/test"
)

func apiKeyTestItem(t *testing.T, name, key string) *model.Item {
	t.Helper()
	credential := cxf.APIKey{
		Type: cxf.CredentialTypeAPIKey,
	}
	if key != "" {
		credential.Key = &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: key}
	}
	item, err := model.NewAPIKey(name, credential)
	require.NoError(t, err)
	return item
}

func TestAddAPIKeyScriptedAndInteractive(t *testing.T) {
	t.Run("scripted", func(t *testing.T) {
		base, vault := addTestCommand(t)
		base.prompter = newPrompter(strings.NewReader(""), io.Discard)
		args := []string{
			"add", "--session", "active", "api-key", "--key-stdin",
			"--username", "alice", "--key-type", "Bearer", "--url", "https://api.example.test",
			"--valid-from", "2026-01-02", "--expiry-date", "2027-03-04",
			"Personal", "Service", "--tag", "production",
		}
		out, stderr, err := executeSubcommand(t, args, newAddCommand, base, " api-secret \n")
		require.NoError(t, err)
		require.Empty(t, stderr)
		loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
		require.NoError(t, err)
		summary, err := loaded.FindItem("Service", model.APIKeyItemType)
		require.NoError(t, err)
		require.Equal(t, summary.ID+"\n", out)
		item, err := base.storage.LoadItem(loaded, summary.ID)
		require.NoError(t, err)
		credential, _, err := item.APIKey()
		require.NoError(t, err)
		require.Equal(t, " api-secret ", credential.Key.Value)
		require.Equal(t, cxf.FieldTypeConcealedString, credential.Key.FieldType)
		require.Equal(t, "alice", credential.Username.Value)
		require.Equal(t, cxf.FieldTypeString, credential.Username.FieldType)
		require.Equal(t, "Bearer", credential.KeyType.Value)
		require.Equal(t, cxf.FieldTypeString, credential.KeyType.FieldType)
		require.Equal(t, "https://api.example.test", credential.URL.Value)
		require.Equal(t, cxf.FieldTypeString, credential.URL.FieldType)
		require.Equal(t, "2026-01-02", credential.ValidFrom.Value)
		require.Equal(t, cxf.FieldTypeDate, credential.ValidFrom.FieldType)
		require.Equal(t, "2027-03-04", credential.ExpiryDate.Value)
		require.Equal(t, cxf.FieldTypeDate, credential.ExpiryDate.FieldType)
		require.Equal(t, []string{"production"}, item.Tags)
	})

	t.Run("interactive wizard", func(t *testing.T) {
		base, vault := addTestCommand(t)
		base.prompter = testInteractivePrompter(t, "1\n5\nService\nalice\nBearer\nhttps://api.example.test\n2026-01-02\n2027-03-04\nn\n")
		base.prompter.readPassword = func() ([]byte, error) { return []byte("api-secret"), nil }
		out, _, err := executeSubcommand(t, []string{"add", "--session", "active"}, newAddCommand, base, "")
		require.NoError(t, err)
		loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
		require.NoError(t, err)
		summary, err := loaded.FindItem("Service", model.APIKeyItemType)
		require.NoError(t, err)
		item, err := base.storage.LoadItem(loaded, summary.ID)
		require.NoError(t, err)
		credential, _, err := item.APIKey()
		require.NoError(t, err)
		require.Equal(t, "api-secret", credential.Key.Value)
		require.Equal(t, "alice", credential.Username.Value)
		require.Equal(t, summary.ID+"\n", out)
	})

	t.Run("optional fields omitted", func(t *testing.T) {
		base, vault := addTestCommand(t)
		base.prompter = newPrompter(strings.NewReader(""), io.Discard)
		_, _, err := executeSubcommand(t, []string{"add", "--session", "active", "api-key", "Personal", "Empty"}, newAddCommand, base, "")
		require.NoError(t, err)
		loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
		require.NoError(t, err)
		summary, err := loaded.FindItem("Empty", model.APIKeyItemType)
		require.NoError(t, err)
		item, err := base.storage.LoadItem(loaded, summary.ID)
		require.NoError(t, err)
		credential, _, err := item.APIKey()
		require.NoError(t, err)
		require.Nil(t, credential.Key)
		require.Nil(t, credential.Username)
		require.Nil(t, credential.KeyType)
		require.Nil(t, credential.URL)
		require.Nil(t, credential.ValidFrom)
		require.Nil(t, credential.ExpiryDate)
	})
}

func TestAddAPIKeyStdinRequiresSessionWithoutPromptingOrReadingEarly(t *testing.T) {
	for _, session := range []string{"", "invalid", "expired"} {
		t.Run(session, func(t *testing.T) {
			base, _ := addTestCommand(t)
			base.prompter = testInteractivePrompter(t, "")
			base.prompter.readPassword = func() ([]byte, error) {
				t.Fatal("unexpected vault password prompt")
				return nil, nil
			}
			secretInput := "secret\n"
			reader := strings.NewReader(secretInput)
			cmd := newAddCommand(base)
			cmd.ExitErrHandler = leaveExitToCaller
			cmd.Reader = reader
			cmd.Writer = io.Discard
			cmd.ErrWriter = io.Discard
			args := []string{"add"}
			if session != "" {
				args = append(args, "--session", session)
			}
			args = append(args, "api-key", "--key-stdin", "Personal", "Blocked")
			err := cmd.Run(context.Background(), args)
			require.Error(t, err)
			require.Equal(t, len(secretInput), reader.Len())
			if session == "" {
				require.ErrorContains(t, err, "active vault session is required")
			} else if session == "invalid" {
				require.ErrorContains(t, err, "session invalid")
			} else {
				require.ErrorContains(t, err, "session expired")
			}
		})
	}
}

func TestAddAPIKeyStdinDoesNotPromptForOtherFields(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = testInteractivePrompter(t, "")
	base.prompter.readPassword = func() ([]byte, error) {
		t.Fatal("unexpected API key prompt")
		return nil, nil
	}
	out, stderr, err := executeSubcommand(t, []string{"add", "--session", "active", "api-key", "--key-stdin", "Personal", "Service"}, newAddCommand, base, "secret\n")
	require.NoError(t, err)
	require.Empty(t, stderr)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, err)
	require.Equal(t, summary.ID+"\n", out)
	item, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	credential, _, err := item.APIKey()
	require.NoError(t, err)
	require.Equal(t, "secret", credential.Key.Value)
	require.Nil(t, credential.Username)
	require.Nil(t, credential.KeyType)
	require.Nil(t, credential.URL)
	require.Nil(t, credential.ValidFrom)
	require.Nil(t, credential.ExpiryDate)
}

func TestAddAPIKeyDoesNotAcceptSecretArgument(t *testing.T) {
	base, _ := addTestCommand(t)
	_, _, err := executeSubcommand(t, []string{"add", "--session", "active", "api-key", "--key=sensitive-secret", "Personal", "Service"}, newAddCommand, base, "")
	require.Error(t, err)
	require.NotContains(t, err.Error(), "sensitive-secret")
}

func TestShowAPIKeyMasksAndSupportsExplicitAccess(t *testing.T) {
	item := apiKeyTestItem(t, "Service", "sensitive-api-secret")
	credential, index, err := item.APIKey()
	require.NoError(t, err)
	credential.Username = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "alice"}
	credential.KeyType = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Bearer"}
	credential.URL = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "https://api.example.test"}
	credential.ValidFrom = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2026-01-02"}
	credential.ExpiryDate = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2027-03-04"}
	require.NoError(t, item.SetAPIKey(index, credential))
	var output, stderr bytes.Buffer
	cmd := &ShowCmd{command: &command{out: &output, errOut: &stderr}, itemPath: itemPath{itemType: model.APIKeyItemType}}
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), "API key: ********")
	require.NotContains(t, output.String(), "sensitive-api-secret")
	require.Contains(t, output.String(), "Username: alice")
	require.Contains(t, output.String(), "Key type: Bearer")

	cmd.reveal = true
	output.Reset()
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), "API key: sensitive-api-secret")

	for _, field := range []struct{ name, want string }{
		{name: "API key", want: "sensitive-api-secret"},
		{name: "username", want: "alice"},
		{name: "key type", want: "Bearer"},
		{name: "url", want: "https://api.example.test"},
		{name: "valid from", want: "2026-01-02"},
		{name: "expiry date", want: "2027-03-04"},
	} {
		got, err := itemField(item, model.APIKeyItemType, field.name)
		require.NoError(t, err)
		require.Equal(t, field.want, got)
	}
	_, err = itemField(item, model.APIKeyItemType, "key")
	require.ErrorContains(t, err, "was not found")

	var copied string
	cmd.clipboard = true
	cmd.command.clipboard = func(_ context.Context, data []byte) error { copied = string(data); return nil }
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Equal(t, "sensitive-api-secret", copied)

	cmd.json = true
	cmd.clipboard = false
	output.Reset()
	require.NoError(t, cmd.showItem(context.Background(), item))
	var result map[string]any
	require.NoError(t, json.Unmarshal(output.Bytes(), &result))
	apiKey := result["apiKey"].(map[string]any)
	require.Equal(t, "sensitive-api-secret", apiKey["key"])
	require.Equal(t, "alice", apiKey["username"])
	require.Equal(t, "Bearer", apiKey["keyType"])
	require.Equal(t, "https://api.example.test", apiKey["url"])
	require.Equal(t, "2026-01-02", apiKey["validFrom"])
	require.Equal(t, "2027-03-04", apiKey["expiryDate"])
}

func TestShowAPIKeyFieldSelectionRejectsAbsentOptionalFields(t *testing.T) {
	item := apiKeyTestItem(t, "Service", "secret")
	var output, stderr bytes.Buffer
	for _, name := range []string{"username", "key type", "url", "valid from", "expiry date"} {
		cmd := &ShowCmd{
			command:  &command{out: &output, errOut: &stderr},
			itemPath: itemPath{itemType: model.APIKeyItemType},
			field:    name,
		}
		err := cmd.showItem(context.Background(), item)
		require.ErrorContains(t, err, `field "`+name+`" was not found`)
		require.Empty(t, output.String())
	}
}

func TestListAPIKeyItemDoesNotExposeSecret(t *testing.T) {
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	vault := test.CreateVaultWithPassword(t, store, "Personal", "vault-password")
	item := apiKeyTestItem(t, "Service", "sensitive-api-secret")
	require.NoError(t, store.StoreItem(vault, item))
	prompter := newPrompter(strings.NewReader(""), io.Discard)
	prompter.readPassword = func() ([]byte, error) { return []byte("vault-password"), nil }
	base := &command{storage: store, prompter: prompter}
	out, stderr, err := executeSubcommand(t, []string{"ls", "Personal/*"}, newListCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, stderr)
	require.Contains(t, out, "api_key")
	require.Contains(t, out, "Service")
	require.NotContains(t, out, "sensitive-api-secret")
}
