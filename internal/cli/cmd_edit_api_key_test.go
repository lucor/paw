// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"io"
	"strings"
	"testing"

	"charm.land/huh/v2"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
)

func TestEditAPIKeyScriptedFieldsPreserveMetadata(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "old-secret")
	item.Credentials[0] = jsontext.Value(`{"type":"api-key","key":{"fieldType":"opaque-key","value":"old-secret","id":"aGVsbG8","label":"Primary","extensions":[{"name":"example.test/field","data":{"keep":true}}],"futureField":{"keep":true}},"username":{"fieldType":"opaque-username","value":"alice","id":"aGVsbG8","label":"Account","extensions":[{"name":"example.test/username","data":{"keep":true}}],"futureField":{"keep":true}},"keyType":{"fieldType":"opaque-key-type","value":"Bearer"},"url":{"fieldType":"opaque-url","value":"https://old.example.test"},"validFrom":{"fieldType":"date","value":"2026-01-02"},"expiryDate":{"fieldType":"date","value":"2027-03-04"},"futureCredential":{"keep":true}}`)
	otherCredential := jsontext.Value(`{"type":"future","private":{"keep":"unchanged"}}`)
	item.Credentials = append(item.Credentials, otherCredential)
	require.NoError(t, base.storage.StoreItem(vault, item))

	args := []string{
		"edit", "--session", "active", "--key-stdin", "--username", "bob", "--key-type", "JWT",
		"--url", "https://new.example.test", "--valid-from", "2026-02-03", "--expiry-date", "2028-04-05",
		"Personal/api_key/Service",
	}
	_, stderr, err := executeSubcommand(t, args, newEditCommand, base, "new-secret\n")
	require.NoError(t, err)
	require.Empty(t, stderr)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	credential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Equal(t, "new-secret", credential.Key.Value)
	require.Equal(t, "bob", credential.Username.Value)
	require.Equal(t, "JWT", credential.KeyType.Value)
	require.Equal(t, "https://new.example.test", credential.URL.Value)
	require.Equal(t, "2026-02-03", credential.ValidFrom.Value)
	require.Equal(t, "2028-04-05", credential.ExpiryDate.Value)
	require.Contains(t, string(updated.Credentials[0]), `"fieldType":"opaque-key"`)
	require.Contains(t, string(updated.Credentials[0]), `"fieldType":"opaque-username"`)
	require.Contains(t, string(updated.Credentials[0]), `"fieldType":"opaque-key-type"`)
	require.Contains(t, string(updated.Credentials[0]), `"fieldType":"opaque-url"`)
	require.Contains(t, string(updated.Credentials[0]), `"id":"aGVsbG8"`)
	require.Contains(t, string(updated.Credentials[0]), `"label":"Primary"`)
	require.Contains(t, string(updated.Credentials[0]), `"label":"Account"`)
	require.Contains(t, string(updated.Credentials[0]), `"extensions":[{"name":"example.test/field","data":{"keep":true}}]`)
	require.Contains(t, string(updated.Credentials[0]), `"extensions":[{"name":"example.test/username","data":{"keep":true}}]`)
	require.Contains(t, string(updated.Credentials[0]), `"futureField":{"keep":true}`)
	require.Contains(t, string(updated.Credentials[0]), `"futureCredential":{"keep":true}`)
	require.Equal(t, otherCredential, updated.Credentials[1])
}

func TestEditAPIKeyExplicitEmptyFlagsClearOptionalFields(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "unchanged-secret")
	credential, index, err := item.APIKey()
	require.NoError(t, err)
	credential.Username = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "alice"}
	credential.KeyType = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Bearer"}
	credential.URL = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "https://api.example.test"}
	credential.ValidFrom = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2026-01-02"}
	credential.ExpiryDate = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2027-03-04"}
	require.NoError(t, item.SetAPIKey(index, credential))
	require.NoError(t, base.storage.StoreItem(vault, item))

	args := []string{"edit", "--session", "active", "--username=", "--key-type=", "--url=", "--valid-from=", "--expiry-date=", "Personal/api_key/Service"}
	_, _, err = executeSubcommand(t, args, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	cleared, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Equal(t, "unchanged-secret", cleared.Key.Value)
	require.Nil(t, cleared.Username)
	require.Nil(t, cleared.KeyType)
	require.Nil(t, cleared.URL)
	require.Nil(t, cleared.ValidFrom)
	require.Nil(t, cleared.ExpiryDate)
}

func TestEditAPIKeyExplicitlyClearsExistingEmptyFieldWithMetadata(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "unchanged-secret")
	item.Credentials[0] = jsontext.Value(`{"type":"api-key","key":{"fieldType":"concealed-string","value":"unchanged-secret"},"username":{"fieldType":"opaque-empty","value":"","id":"ZW1wdHk","label":"Empty account","extensions":[{"name":"example.test/empty","data":{"keep":true}}]}}`)
	require.NoError(t, base.storage.StoreItem(vault, item))

	_, _, err := executeSubcommand(t, []string{"edit", "--session", "active", "--username=", "Personal/api_key/Service"}, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	credential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Nil(t, credential.Username)
}

func TestEditAPIKeyCreatesMissingFieldsWithExpectedTypes(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "unchanged-secret")
	require.NoError(t, base.storage.StoreItem(vault, item))

	args := []string{
		"edit", "--session", "active", "--username", "alice", "--key-type", "Bearer",
		"--url", "https://api.example.test", "--valid-from", "2026-01-02", "--expiry-date", "2027-03-04",
		"Personal/api_key/Service",
	}
	_, _, err := executeSubcommand(t, args, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	credential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Equal(t, cxf.FieldTypeString, credential.Username.FieldType)
	require.Equal(t, cxf.FieldTypeString, credential.KeyType.FieldType)
	require.Equal(t, cxf.FieldTypeString, credential.URL.FieldType)
	require.Equal(t, cxf.FieldTypeDate, credential.ValidFrom.FieldType)
	require.Equal(t, cxf.FieldTypeDate, credential.ExpiryDate.FieldType)
}

func TestEditAPIKeyPreservesUnchangedFields(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "unchanged-secret")
	credential, index, err := item.APIKey()
	require.NoError(t, err)
	credential.Username = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "alice", Label: "Account"}
	credential.KeyType = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Bearer"}
	credential.URL = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "https://api.example.test"}
	credential.ValidFrom = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2026-01-02"}
	emptyFieldID := "aGVsbG8"
	credential.ExpiryDate = &cxf.EditableField{
		ID:        &emptyFieldID,
		FieldType: "opaque-empty-date",
		Value:     "",
		Label:     "Empty expiry",
	}
	require.NoError(t, item.SetAPIKey(index, credential))
	require.NoError(t, base.storage.StoreItem(vault, item))
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--username", "bob", "Personal/api_key/Service"}, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	got, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Equal(t, "unchanged-secret", got.Key.Value)
	require.Equal(t, "bob", got.Username.Value)
	require.Equal(t, "Bearer", got.KeyType.Value)
	require.Equal(t, "https://api.example.test", got.URL.Value)
	require.Equal(t, "2026-01-02", got.ValidFrom.Value)
	require.Equal(t, "", got.ExpiryDate.Value)
	require.Equal(t, "opaque-empty-date", got.ExpiryDate.FieldType)
	require.Equal(t, "Empty expiry", got.ExpiryDate.Label)
	require.Equal(t, &emptyFieldID, got.ExpiryDate.ID)
	require.Equal(t, "Account", got.Username.Label)
}

func TestEditAPIKeyInteractiveStandardFieldsCanClearSecret(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "old-secret")
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\n\ny\nn\n4\n")
	base.prompter.readPassword = func() ([]byte, error) { return nil, nil }
	_, _, err := executeSubcommand(t, []string{"edit", "--session", "active", "Personal/api_key/Service"}, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	credential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Nil(t, credential.Key)
}

func TestEditAPIKeyInteractiveClearUsesClearCommand(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "old-secret")
	credential, index, err := item.APIKey()
	require.NoError(t, err)
	credential.Username = &cxf.EditableField{
		FieldType: cxf.FieldTypeString,
		Value:     "alice",
		Label:     "Account",
	}
	require.NoError(t, item.SetAPIKey(index, credential))
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\n\n\ny\n:clear\n\n\n\n\n4\n")
	var prompts strings.Builder
	runForm := base.prompter.runForm
	base.prompter.runForm = func(form *huh.Form) error {
		form.Init()
		prompts.WriteString(form.View())
		return runForm(form)
	}

	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/api_key/Service"}, newEditCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, prompts.String(), "Valid from (YYYY-MM-DD)")
	require.Contains(t, prompts.String(), "Expiry date (YYYY-MM-DD)")
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	updatedCredential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Nil(t, updatedCredential.Username)
	require.Equal(t, "old-secret", updatedCredential.Key.Value)
}

func TestEditAPIKeyInteractiveDateValidationCanBeCorrected(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "old-secret")
	credential, index, err := item.APIKey()
	require.NoError(t, err)
	credential.ValidFrom = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2026-01-02"}
	credential.ExpiryDate = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2027-01-02"}
	require.NoError(t, item.SetAPIKey(index, credential))
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\n\n\ny\n\n\n\n2026-02-30\n2026-03-01\n\n4\n")
	var promptOutput strings.Builder
	base.prompter.output = &promptOutput

	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/api_key/Service"}, newEditCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, promptOutput.String(), "invalid date")
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	updatedCredential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Equal(t, "2026-03-01", updatedCredential.ValidFrom.Value)
	require.Equal(t, "2027-01-02", updatedCredential.ExpiryDate.Value, "unchanged date default is preserved")
}

func TestEditAPIKeyInvalidFlagDateDoesNotPersist(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "old-secret")
	credential, index, err := item.APIKey()
	require.NoError(t, err)
	credential.ValidFrom = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2026-01-02"}
	require.NoError(t, item.SetAPIKey(index, credential))
	require.NoError(t, base.storage.StoreItem(vault, item))

	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--valid-from", "2026-02-30", "Personal/api_key/Service"}, newEditCommand, base, "")
	require.ErrorContains(t, err, "api-key.validFrom.value: invalid date")
	loaded, loadErr := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, loadErr)
	summary, findErr := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, findErr)
	updated, loadErr := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, loadErr)
	updatedCredential, _, loadErr := updated.APIKey()
	require.NoError(t, loadErr)
	require.Equal(t, "2026-01-02", updatedCredential.ValidFrom.Value)
}

func TestEditAPIKeyInteractiveRejectsUnchangedInvalidDates(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "secret")
	item.Credentials[0] = jsontext.Value(`{"type":"api-key","key":{"fieldType":"concealed-string","value":"secret"},"validFrom":{"fieldType":"string","value":"spring 2026","label":"Start","futureField":{"keep":true}},"expiryDate":{"fieldType":"custom-date","value":"winter 2027","label":"End"},"futureCredential":{"keep":true}}`)
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\n\n\ny\n\n\n\n2026-03-01\n2027-04-02\n4\n")
	var promptOutput strings.Builder
	base.prompter.output = &promptOutput
	_, _, err := executeSubcommand(t, []string{"edit", "--session", "active", "Personal/api_key/Service"}, newEditCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, promptOutput.String(), "Valid from (YYYY-MM-DD)")
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	credential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Equal(t, "2026-03-01", credential.ValidFrom.Value)
	require.Equal(t, "2027-04-02", credential.ExpiryDate.Value)
	require.Equal(t, "Start", credential.ValidFrom.Label)
	require.Equal(t, "End", credential.ExpiryDate.Label)
	require.Contains(t, string(updated.Credentials[0]), `"futureCredential":{"keep":true}`)
}

func TestEditAPIKeyInteractiveClearDate(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "secret")
	credential, index, err := item.APIKey()
	require.NoError(t, err)
	credential.ValidFrom = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2026-01-02", Label: "Start"}
	require.NoError(t, item.SetAPIKey(index, credential))
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\n\n\ny\n\n\n\n:clear\n\n4\n")
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/api_key/Service"}, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	credential, _, err = updated.APIKey()
	require.NoError(t, err)
	require.Nil(t, credential.ValidFrom)
}

func TestEditAPIKeyInteractiveChangesKeyWhileDecliningAdditionalFields(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "old-secret")
	item.Credentials[0] = jsontext.Value(`{"type":"api-key","key":{"fieldType":"concealed-string","value":"old-secret"},"username":{"fieldType":"opaque-username","value":"alice","label":"Account","extensions":[{"name":"example.test/username","data":{"keep":true}}]},"keyType":{"fieldType":"opaque-type","value":"Bearer","label":"Kind"},"url":{"fieldType":"opaque-url","value":"https://api.example.test"},"validFrom":{"fieldType":"date","value":"2026-01-02"},"expiryDate":{"fieldType":"opaque-date","value":"2027-03-04"},"futureCredential":{"keep":true}}`)
	originalCredential := append(jsontext.Value(nil), item.Credentials[0]...)
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\n\ny\nn\n4\n")
	base.prompter.readPassword = func() ([]byte, error) { return []byte("new-secret"), nil }

	_, _, err := executeSubcommand(t, []string{"edit", "--session", "active", "Personal/api_key/Service"}, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	credential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.NotNil(t, credential.Key, string(updated.Credentials[0]))
	require.Equal(t, "new-secret", credential.Key.Value)
	var expected map[string]any
	require.NoError(t, json.Unmarshal(originalCredential, &expected))
	expected["key"].(map[string]any)["value"] = "new-secret"
	var persisted map[string]any
	require.NoError(t, json.Unmarshal(updated.Credentials[0], &persisted))
	require.Equal(t, expected, persisted)
}

func TestEditAPIKeyInteractiveNoOpPreservesEmptyFieldsAndHistory(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		input string
	}{
		{name: "decline additional fields", input: "1\n\nn\nn\n4\n"},
		{name: "accept unchanged additional fields", input: "1\n\nn\ny\n\n\n\n\n\n4\n"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item := apiKeyTestItem(t, "Service", "old-secret")
			item.Credentials[0] = jsontext.Value(`{"type":"api-key","key":{"fieldType":"concealed-string","value":"old-secret"},"username":{"fieldType":"opaque-empty","value":"","id":"aGVsbG8","label":"Empty account","extensions":[{"name":"example.test/empty","data":{"keep":true}}],"futureField":{"keep":true}},"keyType":{"fieldType":"opaque-empty-type","value":"","label":"Empty type"},"futureCredential":{"keep":true}}`)
			require.NoError(t, base.storage.StoreItem(vault, item))
			originalCredential := append(jsontext.Value(nil), item.Credentials[0]...)
			originalModifiedAt := *item.ModifiedAt
			originalHistory, err := item.History()
			require.NoError(t, err)
			require.Empty(t, originalHistory.Entries)
			base.prompter = testInteractivePrompter(t, testCase.input)

			_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/api_key/Service"}, newEditCommand, base, "")
			require.NoError(t, err)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loaded.FindItem("Service", model.APIKeyItemType)
			require.NoError(t, err)
			updated, err := base.storage.LoadItem(loaded, summary.ID)
			require.NoError(t, err)
			require.Equal(t, originalCredential, updated.Credentials[0])
			require.Equal(t, originalModifiedAt, *updated.ModifiedAt)
			updatedHistory, err := updated.History()
			require.NoError(t, err)
			require.Empty(t, updatedHistory.Entries)
		})
	}
}

func TestEditAPIKeyStdinRequiresValidSessionWithoutPromptingOrReadingEarly(t *testing.T) {
	for _, session := range []string{"", "invalid", "expired"} {
		t.Run(session, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item := apiKeyTestItem(t, "Service", "old-secret")
			require.NoError(t, base.storage.StoreItem(vault, item))
			base.prompter = testInteractivePrompter(t, "")
			base.prompter.readPassword = func() ([]byte, error) {
				t.Fatal("unexpected vault password prompt")
				return nil, nil
			}
			secretInput := "new-secret\n"
			reader := strings.NewReader(secretInput)
			cmd := newEditCommand(base)
			cmd.ExitErrHandler = leaveExitToCaller
			cmd.Reader = reader
			cmd.Writer = io.Discard
			cmd.ErrWriter = io.Discard
			args := []string{"edit"}
			if session != "" {
				args = append(args, "--session", session)
			}
			args = append(args, "--key-stdin", "Personal/api_key/Service")
			err := cmd.Run(t.Context(), args)
			require.Error(t, err)
			require.Equal(t, len(secretInput), reader.Len())
			switch session {
			case "":
				require.ErrorContains(t, err, "--key-stdin requires an active vault session")
			case "invalid":
				require.ErrorContains(t, err, "session invalid")
			default:
				require.ErrorContains(t, err, "session expired")
			}
		})
	}
}

func TestEditAPIKeyStdinDoesNotPromptForOtherFields(t *testing.T) {
	base, vault := addTestCommand(t)
	item := apiKeyTestItem(t, "Service", "old-secret")
	credential, index, err := item.APIKey()
	require.NoError(t, err)
	credential.Username = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "alice"}
	require.NoError(t, item.SetAPIKey(index, credential))
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "")
	base.prompter.readPassword = func() ([]byte, error) {
		t.Fatal("unexpected API key or vault password prompt")
		return nil, nil
	}
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--key-stdin", "Personal/api_key/Service"}, newEditCommand, base, "new-secret\n")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	updatedCredential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Equal(t, "new-secret", updatedCredential.Key.Value)
	require.Equal(t, "alice", updatedCredential.Username.Value)
}

func TestEditAPIKeyRejectsIncompatibleAndSecretArgumentFlags(t *testing.T) {
	for _, testCase := range []struct {
		args []string
		want string
	}{
		{args: []string{"--key-stdin", "Personal/api_key/Service"}, want: "requires an active vault session"},
		{args: []string{"--session", "active", "--key-stdin", "--field", "Token", "Personal/api_key/Service"}, want: "stdin-consuming options cannot be combined"},
		{args: []string{"--session", "active", "--key-stdin", "--password-stdin", "Personal/api_key/Service"}, want: "stdin-consuming options cannot be combined"},
		{args: []string{"--session", "active", "--key-stdin", "--totp-stdin", "Personal/api_key/Service"}, want: "stdin-consuming options cannot be combined"},
		{args: []string{"--session", "active", "--key", "secret", "Personal/api_key/Service"}, want: "flag provided but not defined"},
		{args: []string{"--session", "active", "--clear-key", "Personal/api_key/Service"}, want: "flag provided but not defined"},
		{args: []string{"--session", "active", "--key-stdin", "Personal/login/Service"}, want: "API key flags are only supported for API key items"},
		{args: []string{"--session", "active", "--key-type", "Bearer", "Personal/login/Service"}, want: "only supported for API key items"},
	} {
		base, _ := addTestCommand(t)
		args := append([]string{"edit"}, testCase.args...)
		_, _, err := executeSubcommand(t, args, newEditCommand, base, "secret\n")
		require.ErrorContains(t, err, testCase.want)
	}
}
