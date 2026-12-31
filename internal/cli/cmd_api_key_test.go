// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"context"
	json "encoding/json/v2"
	"io"
	"strings"
	"testing"

	"charm.land/huh/v2"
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
		base.prompter = testInteractivePrompter(t, "1\n5\nService\ny\nalice\nBearer\nhttps://api.example.test\n2026-01-02\n2027-03-04\nn\n")
		var prompts strings.Builder
		runForm := base.prompter.runForm
		base.prompter.runForm = func(form *huh.Form) error {
			form.Init()
			prompts.WriteString(form.View())
			return runForm(form)
		}
		base.prompter.readPassword = func() ([]byte, error) { return []byte("api-secret"), nil }
		out, _, err := executeSubcommand(t, []string{"add", "--session", "active"}, newAddCommand, base, "")
		require.NoError(t, err)
		require.Contains(t, prompts.String(), "Valid from (YYYY-MM-DD)")
		require.Contains(t, prompts.String(), "Expiry date (YYYY-MM-DD)")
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
		require.Equal(t, "Bearer", credential.KeyType.Value)
		require.Equal(t, "https://api.example.test", credential.URL.Value)
		require.Equal(t, "2026-01-02", credential.ValidFrom.Value)
		require.Equal(t, "2027-03-04", credential.ExpiryDate.Value)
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

	t.Run("interactive additional fields declined while explicit flags are honored", func(t *testing.T) {
		base, vault := addTestCommand(t)
		base.prompter = testInteractivePrompter(t, "n\n")
		base.prompter.readPassword = func() ([]byte, error) { return []byte("exact-api-key"), nil }
		_, _, err := executeSubcommand(t, []string{"add", "--session", "active", "api-key", "--username", "flag-user", "Personal", "Service"}, newAddCommand, base, "")
		require.NoError(t, err)
		loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
		require.NoError(t, err)
		summary, err := loaded.FindItem("Service", model.APIKeyItemType)
		require.NoError(t, err)
		item, err := base.storage.LoadItem(loaded, summary.ID)
		require.NoError(t, err)
		credential, _, err := item.APIKey()
		require.NoError(t, err)
		require.Equal(t, "exact-api-key", credential.Key.Value)
		require.Equal(t, "flag-user", credential.Username.Value)
		require.Nil(t, credential.KeyType)
		require.Nil(t, credential.URL)
		require.Nil(t, credential.ValidFrom)
		require.Nil(t, credential.ExpiryDate)
	})

	t.Run("accepted additional fields skip explicitly supplied empty flags", func(t *testing.T) {
		base, vault := addTestCommand(t)
		base.prompter = testInteractivePrompter(t, "y\nPrivate scheme\n2026-01-02\n2027-03-04\n")
		base.prompter.readPassword = func() ([]byte, error) { return []byte("created-secret"), nil }
		args := []string{
			"add", "--session", "active", "api-key", "--username=", "--url=",
			"Personal", "Service",
		}
		_, _, err := executeSubcommand(t, args, newAddCommand, base, "")
		require.NoError(t, err)
		loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
		require.NoError(t, err)
		summary, err := loaded.FindItem("Service", model.APIKeyItemType)
		require.NoError(t, err)
		item, err := base.storage.LoadItem(loaded, summary.ID)
		require.NoError(t, err)
		credential, _, err := item.APIKey()
		require.NoError(t, err)
		require.Equal(t, "created-secret", credential.Key.Value)
		require.Nil(t, credential.Username)
		require.Equal(t, "Private scheme", credential.KeyType.Value)
		require.Nil(t, credential.URL)
		require.Equal(t, "2026-01-02", credential.ValidFrom.Value)
		require.Equal(t, "2027-03-04", credential.ExpiryDate.Value)
	})

	t.Run("all optional flags skip confirmation", func(t *testing.T) {
		base, vault := addTestCommand(t)
		base.prompter = testInteractivePrompter(t, "")
		base.prompter.runForm = func(*huh.Form) error {
			t.Fatal("unexpected prompt when all optional fields are supplied")
			return nil
		}
		base.prompter.readPassword = func() ([]byte, error) { return []byte("all-flags-secret"), nil }
		args := []string{
			"add", "--session", "active", "api-key", "--username=", "--key-type=", "--url=",
			"--valid-from=", "--expiry-date=", "Personal", "Service",
		}
		_, _, err := executeSubcommand(t, args, newAddCommand, base, "")
		require.NoError(t, err)
		loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
		require.NoError(t, err)
		summary, err := loaded.FindItem("Service", model.APIKeyItemType)
		require.NoError(t, err)
		item, err := base.storage.LoadItem(loaded, summary.ID)
		require.NoError(t, err)
		credential, _, err := item.APIKey()
		require.NoError(t, err)
		require.Equal(t, "all-flags-secret", credential.Key.Value)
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
			switch session {
			case "":
				require.ErrorContains(t, err, "active vault session is required")
			case "invalid":
				require.ErrorContains(t, err, "session invalid")
			default:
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
	base.prompter.runForm = func(*huh.Form) error {
		t.Fatal("unexpected interactive form")
		return nil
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
	for _, tc := range []struct {
		name     string
		textType string
		dateType string
		want     []string
	}{
		{name: "native", textType: cxf.FieldTypeString, dateType: cxf.FieldTypeDate, want: []string{"Username: alice", "Key type: Bearer", "URL: https://api.example.test", "Valid from: 2026-01-02", "Expiry date: 2027-03-04"}},
		{name: "concealed", textType: cxf.FieldTypeConcealedString, dateType: cxf.FieldTypeConcealedString, want: []string{"Username: alice", "Key type: Bearer", "URL: https://api.example.test", "Valid from: 2026-01-02", "Expiry date: 2027-03-04"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			secret := "  sensitive-api-secret  "
			secretWithoutPadding := strings.TrimSpace(secret)
			item := apiKeyTestItem(t, "Service", secret)
			credential, index, err := item.APIKey()
			require.NoError(t, err)
			credential.Username = &cxf.EditableField{FieldType: tc.textType, Value: "alice"}
			credential.KeyType = &cxf.EditableField{FieldType: tc.textType, Value: "Bearer"}
			credential.URL = &cxf.EditableField{FieldType: tc.textType, Value: "https://api.example.test"}
			credential.ValidFrom = &cxf.EditableField{FieldType: tc.dateType, Value: "2026-01-02"}
			credential.ExpiryDate = &cxf.EditableField{FieldType: tc.dateType, Value: "2027-03-04"}
			require.NoError(t, item.SetAPIKey(index, credential))
			require.NoError(t, base.storage.StoreItem(vault, item))
			path := "Personal/api_key/Service"
			out, stderr, err := executeSubcommand(t, []string{"show", "--session", "active", path}, newShowCommand, base, "")
			require.NoError(t, err)
			require.Contains(t, out, "API key: ********")
			require.NotContains(t, out, secret)
			require.NotContains(t, out, secretWithoutPadding)
			require.NotContains(t, stderr, secret)
			require.NotContains(t, stderr, secretWithoutPadding)
			for _, want := range tc.want {
				require.Contains(t, out, want)
			}

			out, stderr, err = executeSubcommand(t, []string{"show", "--session", "active", "--reveal", path}, newShowCommand, base, "")
			require.NoError(t, err)
			require.Contains(t, out, "API key: "+secret+"\n")
			require.Empty(t, stderr)

			for _, field := range []struct{ name, want string }{
				{name: "api-key", want: secret},
				{name: "username", want: "alice"},
				{name: "key-type", want: "Bearer"},
				{name: "url", want: "https://api.example.test"},
				{name: "valid-from", want: "2026-01-02"},
				{name: "expiry-date", want: "2027-03-04"},
			} {
				got, diagnostics, err := executeSubcommand(t, []string{"show", "--session", "active", "--field", field.name, path}, newShowCommand, base, "")
				require.NoError(t, err)
				require.Empty(t, diagnostics)
				require.Equal(t, field.want, got)
			}
			_, _, err = executeSubcommand(t, []string{"show", "--session", "active", "--field", "key", path}, newShowCommand, base, "")
			require.ErrorContains(t, err, "was not found")

			var copied string
			base.clipboard = func(_ context.Context, data []byte) error { copied = string(data); return nil }
			out, stderr, err = executeSubcommand(t, []string{"show", "--session", "active", "--clip", path}, newShowCommand, base, "")
			require.NoError(t, err)
			require.Equal(t, secret, copied)
			require.Empty(t, out)
			require.NotContains(t, stderr, secret)
			require.NotContains(t, stderr, secretWithoutPadding)

			out, stderr, err = executeSubcommand(t, []string{"show", "--session", "active", "--json", path}, newShowCommand, base, "")
			require.NoError(t, err)
			require.Empty(t, stderr)
			var result map[string]any
			require.NoError(t, json.Unmarshal([]byte(out), &result))
			apiKey := result["apiKey"].(map[string]any)
			require.Equal(t, secret, apiKey["key"])
			require.Equal(t, "alice", apiKey["username"])
			require.Equal(t, "Bearer", apiKey["keyType"])
			require.Equal(t, "https://api.example.test", apiKey["url"])
			require.Equal(t, "2026-01-02", apiKey["validFrom"])
			require.Equal(t, "2027-03-04", apiKey["expiryDate"])
		})
	}
}

func TestShowAPIKeyOmitsAbsentAndEmptyOptionalFields(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "")
	credential, index, err := item.APIKey()
	require.NoError(t, err)
	credential.Username = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: ""}
	credential.KeyType = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "  "}
	credential.URL = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: ""}
	credential.ValidFrom = &cxf.EditableField{FieldType: "opaque-date", Value: ""}
	// ExpiryDate remains absent to cover both missing and explicitly empty fields.
	require.NoError(t, item.SetAPIKey(index, credential))
	require.NoError(t, base.storage.StoreItem(vault, item))

	output, stderr, err := executeSubcommand(t, []string{"show", "--session", "active", "Personal/api_key/Service"}, newShowCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, stderr)
	require.Contains(t, output, "API key: \n")
	require.Contains(t, output, "Key type:   \n", "whitespace is a populated underlying value")
	for _, label := range []string{"Username:", "URL:", "Valid from:", "Expiry date:"} {
		require.NotContains(t, output, label)
	}
}

func TestAddAPIKeyInteractiveDateValidationCanBeCorrected(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = testInteractivePrompter(t, "1\n5\nService\ny\nalice\nBearer\nhttps://api.example.test\n\n2026-02-30\n2026-03-01\nn\n")
	base.prompter.readPassword = func() ([]byte, error) { return []byte("api-secret"), nil }
	var promptOutput strings.Builder
	base.prompter.output = &promptOutput
	_, _, err := executeSubcommand(t, []string{"add", "--session", "active"}, newAddCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, promptOutput.String(), "invalid date")
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, err)
	item, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	credential, _, err := item.APIKey()
	require.NoError(t, err)
	require.Nil(t, credential.ValidFrom, "empty optional date is accepted")
	require.Equal(t, "2026-03-01", credential.ExpiryDate.Value)
}

func TestAddAPIKeyInvalidFlagDateDoesNotPersist(t *testing.T) {
	base, vault := addTestCommand(t)
	_, _, err := executeSubcommand(t, []string{"add", "--session", "active", "api-key", "--valid-from", "2026-02-30", "Personal", "Invalid"}, newAddCommand, base, "")
	require.ErrorContains(t, err, "api-key.validFrom.value: invalid date")
	loaded, loadErr := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, loadErr)
	_, findErr := loaded.FindItem("Invalid", model.APIKeyItemType)
	require.Error(t, findErr)
}

func TestShowAPIKeyFieldSelectionRejectsAbsentOptionalFields(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "secret")
	require.NoError(t, base.storage.StoreItem(vault, item))
	path := "Personal/api_key/Service"
	for _, name := range []string{"username", "key-type", "url", "valid-from", "expiry-date"} {
		output, stderr, err := executeSubcommand(t, []string{"show", "--session", "active", "--field", name, path}, newShowCommand, base, "")
		require.ErrorContains(t, err, `field "`+name+`" was not found`)
		require.Empty(t, output)
		require.NotContains(t, stderr, "secret")
	}
}

func TestAPIKeyHistoryRestoreAndRemoveThroughCommands(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "old-secret")
	credential, index, err := item.APIKey()
	require.NoError(t, err)
	credential.Username = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "old-user"}
	require.NoError(t, item.SetAPIKey(index, credential))
	require.NoError(t, base.storage.StoreItem(vault, item))
	path := storage.FormatVaultID(vault.Accounts[0].ID) + "/api_key/Service"

	_, stderr, err := executeSubcommand(t, []string{"edit", "--session", "active", "--key-stdin", "--username", "new-user", path}, newEditCommand, base, "new-secret\n")
	require.NoError(t, err)
	require.Empty(t, stderr)

	listed, _, err := executeSubcommand(t, []string{"history", "--session", "active", "list", path}, newHistoryCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, listed, "INDEX")
	require.NotContains(t, listed, "old-secret")
	require.NotContains(t, listed, "new-secret")
	shown, _, err := executeSubcommand(t, []string{"history", "--session", "active", "show", path, "0"}, newHistoryCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, shown, "API key: ********")
	require.NotContains(t, shown, "old-secret")
	require.NotContains(t, shown, "new-secret")

	_, stderr, err = executeSubcommand(t, []string{"history", "--session", "active", "restore", "--yes", path, "0"}, newHistoryCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, stderr)
	loadedVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	loaded, err := base.storage.LoadItem(loadedVault, item.ID)
	require.NoError(t, err)
	restored, _, err := loaded.APIKey()
	require.NoError(t, err)
	require.Equal(t, "old-secret", restored.Key.Value)
	require.Equal(t, "old-user", restored.Username.Value)
	history, err := loaded.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 2)
	var newest cxf.APIKey
	require.NoError(t, json.Unmarshal(history.Entries[1].Item.Credentials[0], &newest))
	require.Equal(t, "new-secret", newest.Key.Value)
	require.Equal(t, "new-user", newest.Username.Value)
	restoredHistoryShow, _, err := executeSubcommand(t, []string{"history", "--session", "active", "show", path, "0"}, newHistoryCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, restoredHistoryShow, "API key: ********")
	require.NotContains(t, restoredHistoryShow, "new-secret")
	require.NotContains(t, restoredHistoryShow, "old-secret")

	_, stderr, err = executeSubcommand(t, []string{"rm", "--session", "active", "--yes", path}, newRemoveCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, stderr)
	loadedVault, err = base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	for _, storedItem := range loadedVault.Accounts[0].Items {
		require.NotEqual(t, item.ID, storedItem.ID)
	}
	_, err = base.storage.LoadItem(loadedVault, item.ID)
	require.ErrorContains(t, err, "item is not in the vault")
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
