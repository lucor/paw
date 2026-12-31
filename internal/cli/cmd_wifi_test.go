// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
)

func wifiCLITestItem(t *testing.T, name string) *model.Item {
	t.Helper()
	item, err := model.NewWiFi(name, cxf.WiFi{
		Type:                cxf.CredentialTypeWiFi,
		SSID:                &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Guest"},
		Passphrase:          &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "old passphrase"},
		NetworkSecurityType: &cxf.EditableField{FieldType: cxf.FieldTypeWiFiNetworkSecurityType, Value: cxf.WiFiNetworkSecurityTypeWPA2Personal},
		Hidden:              &cxf.EditableField{FieldType: cxf.FieldTypeBoolean, Value: "true"},
	})
	require.NoError(t, err)
	return item
}

func TestAddWiFiScriptedAndInteractive(t *testing.T) {
	t.Run("all optional fields omitted", func(t *testing.T) {
		base, vault := addTestCommand(t)
		_, _, err := executeSubcommand(t, []string{"add", "--session", "active", "wifi", "Personal", "Empty"}, newAddCommand, base, "")
		require.NoError(t, err)
		loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
		require.NoError(t, err)
		summary, err := loaded.FindItem("Empty", model.WiFiItemType)
		require.NoError(t, err)
		item, err := base.storage.LoadItem(loaded, summary.ID)
		require.NoError(t, err)
		credential, _, err := item.WiFi()
		require.NoError(t, err)
		require.Nil(t, credential.SSID)
		require.Nil(t, credential.Passphrase)
		require.Nil(t, credential.NetworkSecurityType)
		require.Nil(t, credential.Hidden)
	})
	t.Run("scripted", func(t *testing.T) {
		base, vault := addTestCommand(t)
		_, _, err := executeSubcommand(t, []string{
			"add", "--session", "active", "wifi", "--ssid", "  Guest\tNetwork  ", "--passphrase-stdin",
			"--network-security-type", "vendor-security", "--hidden", "false", "Personal", "Home",
		}, newAddCommand, base, "  exact passphrase  \n")
		require.NoError(t, err)
		loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
		require.NoError(t, err)
		summary, err := loaded.FindItem("Home", model.WiFiItemType)
		require.NoError(t, err)
		item, err := base.storage.LoadItem(loaded, summary.ID)
		require.NoError(t, err)
		credential, _, err := item.WiFi()
		require.NoError(t, err)
		require.Equal(t, "  Guest\tNetwork  ", credential.SSID.Value)
		require.Equal(t, "  exact passphrase  ", credential.Passphrase.Value)
		require.Equal(t, "vendor-security", credential.NetworkSecurityType.Value)
		require.Equal(t, "false", credential.Hidden.Value)
		require.Equal(t, cxf.FieldTypeString, credential.SSID.FieldType)
		require.Equal(t, cxf.FieldTypeConcealedString, credential.Passphrase.FieldType)
		require.Equal(t, cxf.FieldTypeWiFiNetworkSecurityType, credential.NetworkSecurityType.FieldType)
		require.Equal(t, cxf.FieldTypeBoolean, credential.Hidden.FieldType)
	})

	t.Run("interactive", func(t *testing.T) {
		base, vault := addTestCommand(t)
		base.prompter = testInteractivePrompter(t, "1\n7\nHome\nOffice Wi-Fi\ny\nwpa2-personal\ntrue\nn\n")
		base.prompter.readPassword = func() ([]byte, error) { return []byte("interactive passphrase"), nil }
		_, _, err := executeSubcommand(t, []string{"add", "--session", "active"}, newAddCommand, base, "")
		require.NoError(t, err)
		loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
		require.NoError(t, err)
		summary, err := loaded.FindItem("Home", model.WiFiItemType)
		require.NoError(t, err)
		item, err := base.storage.LoadItem(loaded, summary.ID)
		require.NoError(t, err)
		credential, _, err := item.WiFi()
		require.NoError(t, err)
		require.Equal(t, "Office Wi-Fi", credential.SSID.Value)
		require.Equal(t, "interactive passphrase", credential.Passphrase.Value)
		require.Equal(t, cxf.WiFiNetworkSecurityTypeWPA2Personal, credential.NetworkSecurityType.Value)
		require.Equal(t, "true", credential.Hidden.Value)
	})
}

func TestAddWiFiStdinRequiresSessionAndDistinguishesEmptyInput(t *testing.T) {
	for _, session := range []string{"", "invalid", "expired"} {
		t.Run("session/"+session, func(t *testing.T) {
			base, _ := addTestCommand(t)
			base.prompter = testInteractivePrompter(t, "")
			base.prompter.readPassword = func() ([]byte, error) { t.Fatal("unexpected password prompt"); return nil, nil }
			input := "secret\n"
			reader := strings.NewReader(input)
			cmd := newAddCommand(base)
			cmd.ExitErrHandler = leaveExitToCaller
			cmd.Reader = reader
			cmd.Writer = io.Discard
			cmd.ErrWriter = io.Discard
			args := []string{"add"}
			if session != "" {
				args = append(args, "--session", session)
			}
			args = append(args, "wifi", "--passphrase-stdin", "Personal", "Blocked")
			err := cmd.Run(context.Background(), args)
			require.Error(t, err)
			require.Equal(t, len(input), reader.Len(), "session validation happens before reading stdin")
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
	for _, tc := range []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "explicit empty line", input: "\n"},
		{name: "missing input", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			_, _, err := executeSubcommand(t, []string{"add", "--session", "active", "wifi", "--passphrase-stdin", "Personal", "Empty"}, newAddCommand, base, tc.input)
			if tc.wantErr {
				require.Error(t, err)
				loaded, loadErr := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
				require.NoError(t, loadErr)
				_, findErr := loaded.FindItem("Empty", model.WiFiItemType)
				require.Error(t, findErr)
				return
			}
			require.NoError(t, err)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loaded.FindItem("Empty", model.WiFiItemType)
			require.NoError(t, err)
			item, err := base.storage.LoadItem(loaded, summary.ID)
			require.NoError(t, err)
			credential, _, err := item.WiFi()
			require.NoError(t, err)
			require.Nil(t, credential.Passphrase)
		})
	}
}

func TestAddWiFiRejectsSecretArgumentAndInvalidHiddenValues(t *testing.T) {
	for _, args := range [][]string{
		{"add", "--session", "active", "wifi", "--passphrase", "secret", "Personal", "Home"},
		{"add", "--session", "active", "wifi", "--hidden=sometimes", "Personal", "Home"},
	} {
		base, _ := addTestCommand(t)
		_, _, err := executeSubcommand(t, args, newAddCommand, base, "")
		require.Error(t, err)
		require.NotContains(t, err.Error(), "secret")
	}
}

func TestEditWiFiScriptedFieldsPreserveMetadata(t *testing.T) {
	base, vault := addTestCommand(t)
	item := wifiCLITestItem(t, "Home")
	item.Credentials[0] = jsontext.Value(`{"type":"wifi","ssid":{"fieldType":"opaque-ssid","value":"Old","id":"aGVsbG8","label":"Network","extensions":[{"name":"example.test/ssid","keep":true}],"futureField":{"keep":true}},"passphrase":{"fieldType":"opaque-passphrase","value":"old passphrase","label":"Secret"},"networkSecurityType":{"fieldType":"opaque-security","value":"wpa3-personal"},"hidden":{"fieldType":"boolean","value":"true"},"futureCredential":{"keep":true}}`)
	otherCredential := jsontext.Value(`{"type":"note","content":{"fieldType":"string","value":"unrelated"}}`)
	item.Credentials = append(item.Credentials, otherCredential)
	require.NoError(t, base.storage.StoreItem(vault, item))
	args := []string{
		"edit", "--session", "active", "--passphrase-stdin", "--ssid", "  New SSID  ",
		"--network-security-type", "unsecured", "--hidden=false", "Personal/wifi/Home",
	}
	_, _, err := executeSubcommand(t, args, newEditCommand, base, "  updated passphrase  \n")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	credential, _, err := updated.WiFi()
	require.NoError(t, err)
	require.Equal(t, "  New SSID  ", credential.SSID.Value)
	require.Equal(t, "  updated passphrase  ", credential.Passphrase.Value)
	require.Equal(t, "unsecured", credential.NetworkSecurityType.Value)
	require.Equal(t, "false", credential.Hidden.Value)
	require.Equal(t, "opaque-ssid", credential.SSID.FieldType)
	require.Equal(t, "aGVsbG8", *credential.SSID.ID)
	require.Equal(t, "Network", credential.SSID.Label)
	require.Equal(t, "opaque-passphrase", credential.Passphrase.FieldType)
	require.Equal(t, "Secret", credential.Passphrase.Label)
	require.Equal(t, "opaque-security", credential.NetworkSecurityType.FieldType)
	require.Contains(t, string(updated.Credentials[0]), `"futureCredential":{"keep":true}`)
	require.Contains(t, string(updated.Credentials[0]), `"futureField":{"keep":true}`)
	require.Contains(t, string(updated.Credentials[0]), `"extensions":[{"name":"example.test/ssid","keep":true}]`)
	require.Equal(t, otherCredential, updated.Credentials[1])
}

func TestEditWiFiExplicitEmptyFlagsClearFieldsAndNoOpAddsNoHistory(t *testing.T) {
	base, vault := addTestCommand(t)
	item := wifiCLITestItem(t, "Home")
	item.Credentials[0] = jsontext.Value(`{"type":"wifi","ssid":{"fieldType":"string","value":"Guest"},"passphrase":{"fieldType":"concealed-string","value":"secret"},"networkSecurityType":{"fieldType":"wifi-network-security-type","value":"wpa2-personal"},"hidden":{"fieldType":"boolean","value":"false"}}`)
	require.NoError(t, base.storage.StoreItem(vault, item))
	_, _, err := executeSubcommand(t, []string{"edit", "--session", "active", "--ssid=", "--network-security-type=", "--hidden=", "Personal/wifi/Home"}, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	credential, _, err := updated.WiFi()
	require.NoError(t, err)
	require.Nil(t, credential.SSID)
	require.Equal(t, "secret", credential.Passphrase.Value)
	require.Nil(t, credential.NetworkSecurityType)
	require.Nil(t, credential.Hidden)
	history, err := updated.History()
	require.NoError(t, err)
	beforeHistory := len(history.Entries)
	beforeRaw := append(jsontext.Value(nil), updated.Credentials[0]...)
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--hidden=bad", "Personal/wifi/Home"}, newEditCommand, base, "")
	require.ErrorContains(t, err, "invalid boolean")
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--ssid=", "Personal/wifi/Home"}, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err = base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err = base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	history, err = updated.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, beforeHistory)
	require.Equal(t, beforeRaw, updated.Credentials[0])
}

func TestEditWiFiRejectsIncompatibleFlagsAndStdinConsumers(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{args: []string{"--ssid", "Guest", "Personal/login/Example"}, want: "Wi-Fi flags are only supported for Wi-Fi items"},
		{args: []string{"--session", "active", "--passphrase-stdin", "Personal/login/Example"}, want: "Wi-Fi flags are only supported for Wi-Fi items"},
		{args: []string{"--passphrase-stdin", "Personal/wifi/Home"}, want: "requires an active vault session"},
		{args: []string{"--session", "active", "--passphrase-stdin", "--password-stdin", "Personal/wifi/Home"}, want: "stdin-consuming options cannot be combined"},
		{args: []string{"--passphrase-stdin", "--key-stdin", "Personal/wifi/Home"}, want: "stdin-consuming options cannot be combined"},
		{args: []string{"--passphrase-stdin", "--number-stdin", "Personal/wifi/Home"}, want: "stdin-consuming options cannot be combined"},
		{args: []string{"--session", "active", "--passphrase-stdin", "--totp-stdin", "Personal/wifi/Home"}, want: "stdin-consuming options cannot be combined"},
		{args: []string{"--session", "active", "--passphrase-stdin", "--field", "Token", "Personal/wifi/Home"}, want: "stdin-consuming options cannot be combined"},
		{args: []string{"--session", "active", "--passphrase", "secret", "Personal/wifi/Home"}, want: "flag provided but not defined"},
	} {
		base, _ := addTestCommand(t)
		args := append([]string{"edit"}, tc.args...)
		_, _, err := executeSubcommand(t, args, newEditCommand, base, "secret\n")
		require.ErrorContains(t, err, tc.want)
	}
}

func TestEditWiFiPassphraseStdinAllowsCustomFieldRemovalWithoutPrompts(t *testing.T) {
	base, vault := addTestCommand(t)
	item := wifiCLITestItem(t, "Home")
	require.NoError(t, item.AppendCustomFields(cxf.CustomFields{
		Type: cxf.CredentialTypeCustomFields,
		Fields: []cxf.EditableField{{
			FieldType: cxf.FieldTypeString,
			Label:     "Note",
			Value:     "remove me",
		}},
	}))
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "")
	base.prompter.readPassword = func() ([]byte, error) {
		t.Fatal("passphrase stdin must not trigger an interactive prompt")
		return nil, nil
	}

	_, _, err := executeSubcommand(t, []string{
		"edit", "--session", "active", "--passphrase-stdin", "--field", "Note", "--remove", "Personal/wifi/Home",
	}, newEditCommand, base, "replacement passphrase\n")
	require.NoError(t, err)

	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	credential, _, err := updated.WiFi()
	require.NoError(t, err)
	require.Equal(t, "replacement passphrase", credential.Passphrase.Value)
	fields, err := updated.CustomFields()
	require.NoError(t, err)
	require.Len(t, fields, 1)
	require.Empty(t, fields[0].Credential.Fields)
}

func TestEditWiFiRejectsMultipleStdinConsumersBeforeReadingOrSaving(t *testing.T) {
	base, vault := addTestCommand(t)
	item := wifiCLITestItem(t, "Home")
	require.NoError(t, base.storage.StoreItem(vault, item))
	original := append(jsontext.Value(nil), item.Credentials[0]...)
	input := "replacement passphrase\npassword\n"
	reader := strings.NewReader(input)
	cmd := newEditCommand(base)
	cmd.ExitErrHandler = leaveExitToCaller
	cmd.Reader = reader
	cmd.Writer = io.Discard
	cmd.ErrWriter = io.Discard
	err := cmd.Run(t.Context(), []string{
		"edit", "--session", "active", "--passphrase-stdin", "--password-stdin", "Personal/wifi/Home",
	})
	require.ErrorContains(t, err, "stdin-consuming options cannot be combined")
	require.Equal(t, len(input), reader.Len())
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	unchanged, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	require.Equal(t, original, unchanged.Credentials[0])
}

func TestEditWiFiStdinRequiresValidSessionBeforeReading(t *testing.T) {
	for _, session := range []string{"", "invalid", "expired"} {
		t.Run(session, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item := wifiCLITestItem(t, "Home")
			require.NoError(t, base.storage.StoreItem(vault, item))
			input := "new passphrase\n"
			reader := strings.NewReader(input)
			cmd := newEditCommand(base)
			cmd.ExitErrHandler = leaveExitToCaller
			cmd.Reader = reader
			cmd.Writer = io.Discard
			cmd.ErrWriter = io.Discard
			args := []string{"edit"}
			if session != "" {
				args = append(args, "--session", session)
			}
			args = append(args, "--passphrase-stdin", "Personal/wifi/Home")
			err := cmd.Run(t.Context(), args)
			require.Error(t, err)
			require.Equal(t, len(input), reader.Len())
			switch session {
			case "":
				require.ErrorContains(t, err, "--passphrase-stdin requires an active vault session")
			case "invalid":
				require.ErrorContains(t, err, "session invalid")
			default:
				require.ErrorContains(t, err, "session expired")
			}
		})
	}
}

func TestEditWiFiStdinEmptyLineClearsAndMissingInputPreservesPassphrase(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   string
		wantErr bool
	}{
		{name: "empty line clears", input: "\n"},
		{name: "missing input rejects", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item := wifiCLITestItem(t, "Home")
			require.NoError(t, base.storage.StoreItem(vault, item))
			_, _, err := executeSubcommand(t, []string{"edit", "--session", "active", "--passphrase-stdin", "Personal/wifi/Home"}, newEditCommand, base, tc.input)
			if tc.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			updated, err := base.storage.LoadItem(loaded, item.ID)
			require.NoError(t, err)
			credential, _, err := updated.WiFi()
			require.NoError(t, err)
			if tc.wantErr {
				require.Equal(t, "old passphrase", credential.Passphrase.Value)
			} else {
				require.Nil(t, credential.Passphrase)
			}
		})
	}
}

func TestEditWiFiUnsecuredDoesNotChangePassphrase(t *testing.T) {
	base, vault := addTestCommand(t)
	item := wifiCLITestItem(t, "Home")
	passphrase, _, err := item.WiFi()
	require.NoError(t, err)
	wantPassphrase := *passphrase.Passphrase
	require.NoError(t, base.storage.StoreItem(vault, item))
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--network-security-type", "unsecured", "Personal/wifi/Home"}, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	credential, _, err := updated.WiFi()
	require.NoError(t, err)
	require.Equal(t, cxf.WiFiNetworkSecurityTypeUnsecured, credential.NetworkSecurityType.Value)
	require.Equal(t, wantPassphrase, *credential.Passphrase)
}

func TestEditWiFiInteractivePassphraseCanBeCleared(t *testing.T) {
	base, vault := addTestCommand(t)
	item := wifiCLITestItem(t, "Home")
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\n\ny\nGuest\nn\n4\n")
	base.prompter.readPassword = func() ([]byte, error) { return []byte{}, nil }
	_, _, err := executeSubcommand(t, []string{"edit", "--session", "active", "Personal/wifi/Home"}, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	credential, _, err := updated.WiFi()
	require.NoError(t, err)
	require.Nil(t, credential.Passphrase)
}

func TestShowWiFiMaskingFieldsJSONAndClipboard(t *testing.T) {
	base, vault := addTestCommand(t)
	item := wifiCLITestItem(t, "Home")
	item.Credentials[0] = jsontext.Value(`{"type":"wifi","ssid":{"fieldType":"string","value":"  Guest \t\u001b[31m "},"passphrase":{"fieldType":"concealed-string","value":"  private\u001b[31mpassphrase \t "},"networkSecurityType":{"fieldType":"wifi-network-security-type","value":"wpa2-personal"},"hidden":{"fieldType":"boolean","value":"false"}}`)
	require.NoError(t, item.AppendCustomFields(cxf.CustomFields{
		Type: cxf.CredentialTypeCustomFields,
		Fields: []cxf.EditableField{{
			FieldType: cxf.FieldTypeString,
			Label:     "Multiline",
			Value:     "first line\nsecond line\t",
		}},
	}))
	require.NoError(t, base.storage.StoreItem(vault, item))
	path := "Personal/wifi/Home"
	out, stderr, err := executeSubcommand(t, []string{"show", "--session", "active", path}, newShowCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, stderr)
	require.Contains(t, out, "SSID:   Guest \\u0009\\u001b[31m ")
	require.Contains(t, out, "Passphrase: ********")
	require.NotContains(t, out, "private")
	require.Contains(t, out, "Network security type: wpa2-personal")
	require.Contains(t, out, "Hidden network: false")
	out, _, err = executeSubcommand(t, []string{"show", "--session", "active", "--reveal", path}, newShowCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, out, "Passphrase:   private\\u001b[31mpassphrase \\u0009 ")
	require.NotContains(t, out, "\x1b")
	for _, selector := range []struct{ field, want string }{
		{"ssid", "  Guest \t\x1b[31m "}, {"passphrase", "  private\x1b[31mpassphrase \t "}, {"network-security-type", "wpa2-personal"}, {"hidden", "false"},
	} {
		out, _, err := executeSubcommand(t, []string{"show", "--session", "active", "--field", selector.field, path}, newShowCommand, base, "")
		require.NoError(t, err)
		require.Equal(t, selector.want, out)
	}
	out, _, err = executeSubcommand(t, []string{"show", "--session", "active", "--field", "Multiline", path}, newShowCommand, base, "")
	require.NoError(t, err)
	require.Equal(t, "first line\nsecond line\t", out)
	var copied string
	base.clipboard = func(_ context.Context, value []byte) error { copied = string(value); return nil }
	_, _, err = executeSubcommand(t, []string{"show", "--session", "active", "--clip", path}, newShowCommand, base, "")
	require.NoError(t, err)
	require.Equal(t, "  private\x1b[31mpassphrase \t ", copied)
	_, _, err = executeSubcommand(t, []string{"show", "--session", "active", "--clip", "--field", "passphrase", path}, newShowCommand, base, "")
	require.NoError(t, err)
	require.Equal(t, "  private\x1b[31mpassphrase \t ", copied)
	out, _, err = executeSubcommand(t, []string{"show", "--session", "active", "--json", path}, newShowCommand, base, "")
	require.NoError(t, err)
	var output map[string]any
	require.NoError(t, json.Unmarshal([]byte(out), &output))
	wifi, ok := output["wifi"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "  Guest \t\x1b[31m ", wifi["ssid"])
	require.Equal(t, "  private\x1b[31mpassphrase \t ", wifi["passphrase"])
	require.Equal(t, "wpa2-personal", wifi["networkSecurityType"])
	require.Equal(t, "false", wifi["hidden"])
}

func TestWiFiJSONOmitsAbsentAndPreservesEmptyFields(t *testing.T) {
	item, err := model.NewWiFi("Optional", cxf.WiFi{
		Type:   cxf.CredentialTypeWiFi,
		SSID:   &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: ""},
		Hidden: &cxf.EditableField{FieldType: cxf.FieldTypeBoolean, Value: "false"},
	})
	require.NoError(t, err)
	encoded, err := json.Marshal(showJSON{Item: item, itemType: model.WiFiItemType})
	require.NoError(t, err)
	var output map[string]any
	require.NoError(t, json.Unmarshal(encoded, &output))
	wifi, ok := output["wifi"].(map[string]any)
	require.True(t, ok)
	require.Len(t, wifi, 2)
	require.Equal(t, "", wifi["ssid"])
	require.Equal(t, "false", wifi["hidden"])
	_, exists := wifi["passphrase"]
	require.False(t, exists)
	_, exists = wifi["networkSecurityType"]
	require.False(t, exists)
	_, _, err = itemDefaultSecret(item, model.WiFiItemType)
	require.EqualError(t, err, "item has no default copyable secret")
}

func TestWiFiListingCompletionHistoryRestoreAndRemoval(t *testing.T) {
	base, vault := addTestCommand(t)
	item := wifiCLITestItem(t, "Home")
	item.Tags = []string{"guest"}
	require.NoError(t, base.storage.StoreItem(vault, item))
	out, _, err := executeSubcommand(t, []string{"ls", "--session", "active", "Personal/wifi"}, newListCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, out, "wifi\n")
	require.Contains(t, out, "Home\n")
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{args: []string{"ls", "--session", "active", "Personal/wifi/Home"}, want: true},
		{args: []string{"ls", "--session", "active", "Personal/wifi/Missing"}},
		{args: []string{"ls", "--session", "active", "--tag", "guest", "Personal/wifi"}, want: true},
		{args: []string{"ls", "--session", "active", "--tag", "other", "Personal/wifi"}},
	} {
		filtered, _, err := executeSubcommand(t, tc.args, newListCommand, base, "")
		require.NoError(t, err)
		if tc.want {
			require.Contains(t, filtered, "Home\n")
		} else {
			require.Empty(t, filtered)
		}
	}

	path := "Personal/wifi/Home"
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--ssid", "Changed", path}, newEditCommand, base, "")
	require.NoError(t, err)
	history, _, err := executeSubcommand(t, []string{"history", "--session", "active", "list", path}, newHistoryCommand, base, "")
	require.NoError(t, err)
	require.Contains(t, history, "0 ")
	_, _, err = executeSubcommand(t, []string{"history", "--session", "active", "restore", "--yes", path, "0"}, newHistoryCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	credential, _, err := updated.WiFi()
	require.NoError(t, err)
	require.Equal(t, "Guest", credential.SSID.Value)
	_, _, err = executeSubcommand(t, []string{"rm", "--session", "active", "--yes", path}, newRemoveCommand, base, "")
	require.NoError(t, err)
	loaded, err = base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	_, err = loaded.FindItem("Home", model.WiFiItemType)
	require.Error(t, err)
}

func TestEditWiFiInteractivePassphraseAndSuggestions(t *testing.T) {
	for _, tc := range []struct {
		name       string
		security   string
		acceptHint bool
		want       string
	}{
		{name: "standard suggestion", security: "wpa", acceptHint: true, want: cxf.WiFiNetworkSecurityTypeWPAPersonal},
		{name: "custom value", security: "private-network", want: "private-network"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item := wifiCLITestItem(t, "Home")
			credential, index, err := item.WiFi()
			require.NoError(t, err)
			credential.NetworkSecurityType = nil
			require.NoError(t, item.SetWiFi(index, credential))
			require.NoError(t, base.storage.StoreItem(vault, item))
			base.prompter = testInteractivePrompter(t, "1\n\ny\nGuest\ny\nfalse\n4\n")
			base.prompter.readPassword = func() ([]byte, error) { return []byte("new interactive passphrase"), nil }
			runForm := base.prompter.runForm
			seenSuggestion := false
			base.prompter.runForm = func(form *huh.Form) error {
				form.Init()
				if !strings.Contains(form.View(), "Network security type (:clear removes it)") {
					return runForm(form)
				}
				seenSuggestion = true
				form.Update(tea.KeyPressMsg(tea.Key{Text: tc.security}))
				if tc.acceptHint {
					form.Update(tea.KeyPressMsg(tea.Key{Code: 'e', Mod: tea.ModCtrl}))
				}
				form.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
				return nil
			}
			_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/wifi/Home"}, newEditCommand, base, "")
			require.NoError(t, err)
			require.True(t, seenSuggestion)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			updated, err := base.storage.LoadItem(loaded, item.ID)
			require.NoError(t, err)
			credential, _, err = updated.WiFi()
			require.NoError(t, err)
			require.Equal(t, "new interactive passphrase", credential.Passphrase.Value)
			require.Equal(t, tc.want, credential.NetworkSecurityType.Value)
			require.Equal(t, "false", credential.Hidden.Value)
		})
	}
}
