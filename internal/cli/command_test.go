// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"charm.land/huh/v2"
	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/sshkey"
	"go.lucor.dev/paw/internal/storage"
)

func TestCommandOutputMethodsSeparateStreams(t *testing.T) {
	var stdout, stderr bytes.Buffer
	base := &command{out: &stdout, errOut: &stderr}
	require.NoError(t, base.Printf("result %d\n", 7))
	require.NoError(t, base.Infof("info\n"))
	require.NoError(t, base.Warnf("warning\n"))
	require.Equal(t, "result 7\n", stdout.String())
	require.Equal(t, "info\nwarning\n", stderr.String())
}

func TestValidateStdinConsumers(t *testing.T) {
	for _, tc := range []struct {
		name      string
		consumers []bool
		wantError bool
	}{
		{name: "zero consumers"},
		{name: "one consumer", consumers: []bool{false, true, false}},
		{name: "multiple consumers", consumers: []bool{true, false, true}, wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validateStdinConsumers(tc.consumers...)
			if tc.wantError {
				require.EqualError(t, err, "stdin-consuming options cannot be combined")
				return
			}
			require.NoError(t, err)
		})
	}
}

func TestEditPasswordInteractivelyThroughStandardFields(t *testing.T) {
	base, vault := addTestCommand(t)
	item, err := model.NewPassword("Standalone", "old-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "1\n\ny\n1\n4\n")
	base.prompter.readPassword = func() ([]byte, error) { return []byte("replacement-password"), nil }

	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/password/Standalone"}, newEditCommand, base, "")
	require.NoError(t, err)
	loadedVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	loaded, err := base.storage.LoadItem(loadedVault, item.ID)
	require.NoError(t, err)
	auth, _, err := loaded.BasicAuth()
	require.NoError(t, err)
	require.Equal(t, "replacement-password", auth.Password.Value)
}

func TestAddLoginSharesPromptInputWithPasswordGenerator(t *testing.T) {
	var prompts strings.Builder
	p := testInteractivePrompter(t, "alice\n4\n4\nn\n", "https://example.com\nhttps://auth.example.com")
	p.output = &prompts
	base := &command{prompter: p}
	item, err := (&AddCmd{command: base, itemPath: itemPath{itemName: "account"}}).newLogin()
	require.NoError(t, err)
	auth, _, err := item.BasicAuth()
	require.NoError(t, err)
	note, _, err := item.Note()
	require.NoError(t, err)
	require.Equal(t, "alice", auth.Username.Value)
	require.Equal(t, []string{"https://example.com", "https://auth.example.com"}, item.Scope.URLs)
	require.Empty(t, note.Content.Value)
	require.Len(t, auth.Password.Value, 4)
	require.Contains(t, prompts.String(), "Username")
	require.Contains(t, prompts.String(), "Pin length")
}

func TestEditItemPromptsRequireTTY(t *testing.T) {
	t.Run("login", func(t *testing.T) {
		item, err := model.NewLogin("account", "alice", "old-password", model.PasswordSettings{Mode: paw.CustomPassword})
		require.NoError(t, err)
		item.Scope = &cxf.CredentialScope{URLs: []string{"https://example.com"}, AndroidApps: []cxf.AndroidAppID{}}
		cmd := &EditCmd{command: &command{prompter: newPrompter(strings.NewReader("https://new.example.com\nalice-new\n"), io.Discard)}}
		require.ErrorContains(t, cmd.editLogin(item), "requires stdin to be a terminal")
		require.Equal(t, []string{"https://example.com"}, item.Scope.URLs)
	})
	t.Run("password", func(t *testing.T) {
		item, err := model.NewPassword("account", "old-value", model.PasswordSettings{Mode: paw.CustomPassword})
		require.NoError(t, err)
		cmd := &EditCmd{command: &command{prompter: newPrompter(strings.NewReader("3\n\n"), io.Discard)}}
		require.ErrorContains(t, cmd.editPassword(item), "requires stdin to be a terminal")
		auth, _, err := item.BasicAuth()
		require.NoError(t, err)
		require.Equal(t, "old-value", auth.Password.Value)
	})
	t.Run("SSH key", func(t *testing.T) {
		item := &model.Item{}
		cmd := &EditCmd{command: &command{prompter: newPrompter(strings.NewReader("y\nn\n"), io.Discard)}}
		require.ErrorContains(t, cmd.editSSHKey(item), "requires stdin to be a terminal")
		require.False(t, item.Metadata.AddToAgent)
	})
}

func TestInteractiveLoginEditCanKeepPassword(t *testing.T) {
	item, err := model.NewLogin("account", "alice", "saved password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Scope = &cxf.CredentialScope{URLs: []string{"https://example.com"}}
	p := testInteractivePrompter(t, "\n\nn\nn\nn\n", "https://example.com")
	cmd := &EditCmd{command: &command{prompter: p}}
	require.NoError(t, cmd.editLogin(item))
	credential, _, err := item.BasicAuth()
	require.NoError(t, err)
	require.Equal(t, "saved password", credential.Password.Value)
}

func TestInteractiveLoginEditPreservesUnchangedWebsitesAndCanClearAll(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		initial  []string
		websites string
		wantURLs []string
	}{
		{
			name:     "unchanged imported representation",
			initial:  []string{"http://imported.example/login"},
			websites: "http://imported.example/login",
			wantURLs: []string{"http://imported.example/login"},
		},
		{
			name:     "clear all websites",
			initial:  []string{"https://example.com", "https://auth.example.com"},
			websites: "",
			wantURLs: []string{},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			item, err := model.NewLogin("account", "alice", "saved password", model.PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			item.Scope = &cxf.CredentialScope{
				URLs:        testCase.initial,
				AndroidApps: []cxf.AndroidAppID{},
			}
			p := testInteractivePrompter(t, "\n\nn\nn\nn\n", testCase.websites)
			cmd := &EditCmd{command: &command{prompter: p}}
			require.NoError(t, cmd.editLogin(item))
			require.Equal(t, testCase.wantURLs, item.Scope.URLs)
		})
	}
}

func TestInteractivePasswordEditCanKeepCurrentSecret(t *testing.T) {
	item, err := model.NewPassword("account", "saved password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	p := testInteractivePrompter(t, "n\n")
	cmd := &EditCmd{command: &command{prompter: p}}
	require.NoError(t, cmd.editPassword(item))
	credential, _, err := item.BasicAuth()
	require.NoError(t, err)
	require.Equal(t, "saved password", credential.Password.Value)
}

func TestEditTOTPSecretPreservesSettingsAndCanRemoveCredential(t *testing.T) {
	item, err := model.NewLogin("account", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	original := cxf.TOTP{
		Type:      cxf.CredentialTypeTOTP,
		Secret:    "JBSWY3DPEHPK3PXP",
		Algorithm: "sha256",
		Period:    45,
		Digits:    8,
		Issuer:    "Example",
	}
	require.NoError(t, item.SetTOTP(-1, original))
	item.Credentials[1] = jsontext.Value(`{ "type":"totp", "secret":"JBSWY3DPEHPK3PXP", "algorithm":"sha256", "period":45, "digits":8, "issuer":"Example", "username":"alice", "future":{"keep":true} }`)
	originalJSON := append(jsontext.Value(nil), item.Credentials[1]...)
	p := testInteractivePrompter(t, "y\nn\n")
	p.readPassword = func() ([]byte, error) { return []byte("jbsw-y3dp-ehpk3pxp"), nil }
	cmd := &EditCmd{command: &command{prompter: p}}
	require.NoError(t, cmd.editTOTP(item))
	decoded, err := model.DecodeCredentials(item.Credentials)
	require.NoError(t, err)
	require.Equal(t, "JBSWY3DPEHPK3PXP", decoded.TOTP.Secret)
	require.Equal(t, "sha256", decoded.TOTP.Algorithm)
	require.Equal(t, uint16(45), decoded.TOTP.Period)
	require.Equal(t, uint16(8), decoded.TOTP.Digits)
	require.Equal(t, "Example", decoded.TOTP.Issuer)
	require.Equal(t, "alice", decoded.TOTP.Username)
	require.Equal(t, originalJSON, item.Credentials[1], "equivalent secret input must retain original JSON")

	p = testInteractivePrompter(t, "y\n")
	p.readPassword = func() ([]byte, error) { return []byte(":clear"), nil }
	cmd.prompter = p
	require.NoError(t, cmd.editTOTP(item))
	decoded, err = model.DecodeCredentials(item.Credentials)
	require.NoError(t, err)
	require.Nil(t, decoded.TOTP)

	p = testInteractivePrompter(t, "y\nn\n")
	p.readPassword = func() ([]byte, error) { return []byte("jbswy3dpehpk3pxp"), nil }
	cmd.prompter = p
	require.NoError(t, cmd.editTOTP(item))
	decoded, err = model.DecodeCredentials(item.Credentials)
	require.NoError(t, err)
	require.Equal(t, "JBSWY3DPEHPK3PXP", decoded.TOTP.Secret)
	require.Equal(t, "sha1", decoded.TOTP.Algorithm)
	require.Equal(t, uint16(paw.TOTPIntervalDefault), decoded.TOTP.Period)
	require.Equal(t, uint16(paw.TOTPDigitsDefault), decoded.TOTP.Digits)
}

func TestEditTOTPStdinAllowsCustomFieldAndTagRemoval(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
	}{
		{name: "custom field", args: []string{"--field", "Token", "--remove"}},
		{name: "tag", args: []string{"--tag", "legacy", "--remove"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item, err := model.NewLogin("Account", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			item.Tags = []string{"legacy"}
			require.NoError(t, item.AppendCustomFields(cxf.CustomFields{
				Type: cxf.CredentialTypeCustomFields,
				Fields: []cxf.EditableField{{
					FieldType: cxf.FieldTypeString,
					Label:     "Token",
					Value:     "remove me",
				}},
			}))
			require.NoError(t, base.storage.StoreItem(vault, item))

			args := []string{"edit", "--session", "active", "--totp-stdin"}
			args = append(args, tc.args...)
			args = append(args, "Personal/login/Account")
			_, _, err = executeSubcommand(t, args, newEditCommand, base, "JBSWY3DPEHPK3PXP\n")
			require.NoError(t, err)

			loadedVault, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			updated, err := base.storage.LoadItem(loadedVault, item.ID)
			require.NoError(t, err)
			credentials, err := model.DecodeCredentials(updated.Credentials)
			require.NoError(t, err)
			require.Equal(t, "JBSWY3DPEHPK3PXP", credentials.TOTP.Secret)
			if tc.name == "custom field" {
				fields, err := updated.CustomFields()
				require.NoError(t, err)
				require.Len(t, fields, 1)
				require.Empty(t, fields[0].Credential.Fields)
				require.Equal(t, []string{"legacy"}, updated.Tags)
				return
			}
			require.Empty(t, updated.Tags)
			fields, err := updated.CustomFields()
			require.NoError(t, err)
			require.Len(t, fields[0].Credential.Fields, 1)
		})
	}
}

func TestEditTOTPSecretReplacementDropsMetadataAndRetainsSettings(t *testing.T) {
	item, err := model.NewLogin("account", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Credentials = append(item.Credentials, jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha256","period":45,"digits":8,"issuer":"Old issuer","username":"old user","future":{"keep":true}}`))
	p := testInteractivePrompter(t, "y\nn\n")
	p.readPassword = func() ([]byte, error) { return []byte("MZXW6YTBOI======"), nil }
	cmd := &EditCmd{command: &command{prompter: p}}
	require.NoError(t, cmd.editTOTP(item))
	decoded, err := model.DecodeCredentials(item.Credentials)
	require.NoError(t, err)
	require.Equal(t, "MZXW6YTBOI======", decoded.TOTP.Secret)
	require.Equal(t, "sha256", decoded.TOTP.Algorithm)
	require.Equal(t, uint16(45), decoded.TOTP.Period)
	require.Equal(t, uint16(8), decoded.TOTP.Digits)
	require.Empty(t, decoded.TOTP.Issuer)
	require.Empty(t, decoded.TOTP.Username)
	var saved map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(item.Credentials[1], &saved))
	require.NotContains(t, saved, "future")
}

func TestAddTOTPUsesDefaultsAndRejectsDuplicateCredentials(t *testing.T) {
	item, err := model.NewLogin("account", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	p := testInteractivePrompter(t, "y\n4\nn\n5\n")
	p.readPassword = func() ([]byte, error) { return []byte("jbsw-y3dp-ehpk3pxp"), nil }
	cmd := &AddCmd{
		command:  &command{prompter: p},
		itemPath: itemPath{itemType: model.LoginItemType},
	}
	require.NoError(t, cmd.addOptionalData(item, &model.Vault{}))
	credentials, err := model.DecodeCredentials(item.Credentials)
	require.NoError(t, err)
	require.Equal(t, "JBSWY3DPEHPK3PXP", credentials.TOTP.Secret)
	require.Equal(t, "sha1", credentials.TOTP.Algorithm)
	require.Equal(t, uint16(paw.TOTPIntervalDefault), credentials.TOTP.Period)
	require.Equal(t, uint16(paw.TOTPDigitsDefault), credentials.TOTP.Digits)
	require.ErrorContains(t, cmd.addTOTP(item), "already has an authenticator")
}

func TestReadCustomFieldUsesHuhTypeSelection(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		selection string
		wantType  string
		wantValue string
	}{
		{name: "text", selection: "1\n", wantType: cxf.FieldTypeString, wantValue: "value"},
		{name: "hidden", selection: "2\n", wantType: cxf.FieldTypeConcealedString, wantValue: "sensitive"},
		{name: "multiline", selection: "3\n", wantType: cxf.FieldTypeString, wantValue: " first line \nsecond line\n"},
		{name: "hidden multiline", selection: "4\n", wantType: cxf.FieldTypeConcealedString, wantValue: "sensitive\nsecond secret"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			input := "Token\n" + testCase.selection + "value\n"
			var multiline []string
			if testCase.name == "multiline" {
				multiline = []string{testCase.wantValue}
			}
			p := testInteractivePrompter(t, input, multiline...)
			var output strings.Builder
			p.output = &output
			passwords := []string{"sensitive", "second secret", "."}
			p.readPassword = func() ([]byte, error) {
				password := passwords[0]
				passwords = passwords[1:]
				return []byte(password), nil
			}
			cmd := &AddCmd{command: &command{prompter: p}}
			field, err := cmd.readCustomField(false, cxf.EditableField{})
			require.NoError(t, err)
			require.Equal(t, testCase.wantType, field.FieldType)
			require.Equal(t, testCase.wantValue, field.Value)
			if testCase.wantType == cxf.FieldTypeConcealedString {
				require.NotContains(t, output.String(), "sensitive")
				require.NotContains(t, output.String(), "second secret")
			}
		})
	}
}

func TestEditTOTPChangesSettingsWithoutReplacingSecret(t *testing.T) {
	item, err := model.NewLogin("account", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	original := cxf.TOTP{
		Type:      cxf.CredentialTypeTOTP,
		Secret:    "JBSWY3DPEHPK3PXP",
		Algorithm: "sha1",
		Period:    30,
		Digits:    6,
	}
	require.NoError(t, item.SetTOTP(-1, original))
	item.Credentials[1] = jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha1","period":30,"digits":6,"issuer":"Example","username":"alice","future":{"keep":true}}`)
	p := testInteractivePrompter(t, "n\ny\nSHA512\n9\n47\n")
	cmd := &EditCmd{command: &command{prompter: p}}
	require.NoError(t, cmd.editTOTP(item))
	credentials, err := model.DecodeCredentials(item.Credentials)
	require.NoError(t, err)
	require.Equal(t, original.Secret, credentials.TOTP.Secret)
	require.Equal(t, "sha512", credentials.TOTP.Algorithm)
	require.Equal(t, uint16(9), credentials.TOTP.Digits)
	require.Equal(t, uint16(47), credentials.TOTP.Period)
	require.Equal(t, "Example", credentials.TOTP.Issuer)
	require.Equal(t, "alice", credentials.TOTP.Username)
	var saved map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(item.Credentials[1], &saved))
	require.Contains(t, string(saved["future"]), `"keep":true`)
}

func TestConfigureTOTPUsesSharedLimits(t *testing.T) {
	for _, algorithm := range []string{"SHA1", "SHA256", "SHA512"} {
		prompter := testInteractivePrompter(t, fmt.Sprintf("y\n%s\n6\n30\n", algorithm))
		var credential cxf.TOTP
		require.NoError(t, configureTOTP(prompter, &credential))
		require.Equal(t, strings.ToLower(algorithm), credential.Algorithm)
	}
	for _, digits := range []int{paw.TOTPDigitsMinimum, paw.TOTPDigitsMaximum} {
		for _, interval := range []int{paw.TOTPIntervalMinimum, paw.TOTPIntervalMaximum} {
			prompter := testInteractivePrompter(t, fmt.Sprintf("y\n%s\n%d\n%d\n", paw.SHA1, digits, interval))
			credential := cxf.TOTP{Algorithm: "sha1", Digits: uint16(paw.TOTPDigitsDefault), Period: uint16(paw.TOTPIntervalDefault)}
			require.NoError(t, configureTOTP(prompter, &credential))
			require.Equal(t, uint16(digits), credential.Digits)
			require.Equal(t, uint16(interval), credential.Period)
		}
	}
	for _, input := range []string{
		fmt.Sprintf("y\nSHA1\n%d\n30\n", paw.TOTPDigitsMinimum-1),
		fmt.Sprintf("y\nSHA1\n%d\n30\n", paw.TOTPDigitsMaximum+1),
		fmt.Sprintf("y\nSHA1\n6\n%d\n", paw.TOTPIntervalMinimum-1),
		fmt.Sprintf("y\nSHA1\n6\n%d\n", paw.TOTPIntervalMaximum+1),
	} {
		prompter := testInteractivePrompter(t, input)
		credential := cxf.TOTP{Algorithm: "sha1", Digits: uint16(paw.TOTPDigitsDefault), Period: uint16(paw.TOTPIntervalDefault)}
		require.Error(t, configureTOTP(prompter, &credential))
	}
}

// TestEditTOTPFromStdinAddsAndReplacesWithoutPrintingSecret verifies persisted settings and secret redaction.
func TestEditTOTPFromStdinAddsAndReplacesWithoutPrintingSecret(t *testing.T) {
	for _, testCase := range []struct {
		name          string
		previous      string
		input         string
		wantSecret    string
		wantExactJSON bool
		wantMetadata  bool
		wantUnknown   bool
	}{
		{name: "add", input: "JBSWY3DPEHPK3PXP", wantSecret: "JBSWY3DPEHPK3PXP"},
		{
			name:          "equivalent default settings preserve exact JSON",
			previous:      `{ "type":"totp", "secret":"jbswy3dpehpk3pxp", "algorithm":"sha1", "period":30, "digits":6, "issuer":"Issuer", "username":"alice", "future":{"keep":true} }`,
			input:         "jbsw-y3dp-ehpk3pxp",
			wantSecret:    "jbswy3dpehpk3pxp",
			wantExactJSON: true,
			wantMetadata:  true,
			wantUnknown:   true,
		},
		{
			name:          "equivalent secret preserves exact JSON with nondefault settings",
			previous:      `{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha256","period":45,"digits":8,"issuer":"Issuer","username":"alice","future":{"keep":true}}`,
			input:         "jbsw y3dp-ehpk3pxp",
			wantSecret:    "JBSWY3DPEHPK3PXP",
			wantExactJSON: true,
			wantMetadata:  true,
			wantUnknown:   true,
		},
		{
			name:       "different secret retains settings and removes inherited metadata",
			previous:   `{"type":"totp","secret":"GEZDGNBVGY3TQOJQ","algorithm":"sha256","period":45,"digits":8,"issuer":"Issuer","username":"alice","future":{"keep":true}}`,
			input:      "jbsw-y3dp ehpk3pxp",
			wantSecret: "JBSWY3DPEHPK3PXP",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item, err := model.NewLogin("account", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			if testCase.previous != "" {
				item.Credentials = append(item.Credentials, jsontext.Value(testCase.previous),
					jsontext.Value(`{"type":"totp","secret":"MZXW6YTBOI======","algorithm":"sha512","period":47,"digits":9,"future":{"keep":true}}`))
			}
			require.NoError(t, base.storage.StoreItem(vault, item))
			vault, err = base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			item, err = base.storage.LoadItem(vault, item.ID)
			require.NoError(t, err)
			path := storage.FormatVaultID(vault.Accounts[0].ID) + "/login/account"
			originalCredential := append(jsontext.Value(nil), item.Credentials[0]...)
			var want cxf.TOTP
			if testCase.previous == "" {
				want = model.NewTOTP()
			} else {
				require.NoError(t, json.Unmarshal(item.Credentials[1], &want))
			}
			out, stderr, err := executeSubcommand(t, []string{"edit", "--session", "active", "--totp-stdin", path}, newEditCommand, base, testCase.input+"\n")
			require.NoError(t, err)
			for _, secret := range []string{testCase.input, testCase.wantSecret, model.NormalizeTOTPSecret(testCase.input), want.Secret} {
				if secret != "" {
					require.NotContains(t, out, secret)
					require.NotContains(t, stderr, secret)
				}
			}
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			updated, err := base.storage.LoadItem(loaded, item.ID)
			require.NoError(t, err)
			credentials, err := model.DecodeCredentials(updated.Credentials)
			require.NoError(t, err)
			require.Equal(t, testCase.wantSecret, credentials.TOTP.Secret)
			require.Equal(t, want.Algorithm, credentials.TOTP.Algorithm)
			require.Equal(t, want.Digits, credentials.TOTP.Digits)
			require.Equal(t, want.Period, credentials.TOTP.Period)
			require.Equal(t, originalCredential, updated.Credentials[0], "the login credential remains unchanged")
			require.Equal(t, 1, credentials.TOTPIndex)
			if testCase.previous == "" {
				require.Len(t, updated.Credentials, 2)
			} else {
				require.Len(t, updated.Credentials, 3)
				require.Equal(t, item.Credentials[2], updated.Credentials[2])
			}
			if testCase.wantExactJSON {
				require.Equal(t, item.Credentials[1], updated.Credentials[1])
			}
			if testCase.wantMetadata {
				require.Equal(t, "Issuer", credentials.TOTP.Issuer)
				require.Equal(t, "alice", credentials.TOTP.Username)
			} else {
				require.Empty(t, credentials.TOTP.Issuer)
				require.Empty(t, credentials.TOTP.Username)
			}
			var saved map[string]jsontext.Value
			require.NoError(t, json.Unmarshal(updated.Credentials[1], &saved))
			require.Equal(t, testCase.wantUnknown, saved["future"] != nil)
		})
	}
}

// TestEditTOTPFromStdinRejectsInvalidSettings verifies that a valid secret cannot mask an invalid stored period.
func TestEditTOTPFromStdinRejectsInvalidSettings(t *testing.T) {
	original := `{"type":"totp","secret":"GEZDGNBVGY3TQOJQ","algorithm":"sha256","period":0,"digits":8}`
	item := &model.Item{Credentials: []jsontext.Value{jsontext.Value(original)}}
	cmd := &EditCmd{input: strings.NewReader("JBSWY3DPEHPK3PXP\n")}

	err := cmd.editTOTPFromStdin(item)
	require.EqualError(t, err, "invalid authenticator credential")
	require.Equal(t, original, string(item.Credentials[0]))
}

// TestEditTOTPFromStdinRejectsInvalidSecretsWithoutEcho checks that invalid input leaves stored credentials intact.
func TestEditTOTPFromStdinRejectsInvalidSecretsWithoutEcho(t *testing.T) {
	for _, secret := range []string{"", "not base32!", "otpauth://totp/example?secret=JBSWY3DPEHPK3PXP"} {
		t.Run(secret, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item, err := model.NewLogin("account", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			item.Credentials = append(item.Credentials, jsontext.Value(`{"type":"totp","secret":"GEZDGNBVGY3TQOJQ","algorithm":"sha256","period":45,"digits":8,"future":{"keep":true}}`))
			require.NoError(t, base.storage.StoreItem(vault, item))
			path := storage.FormatVaultID(vault.Accounts[0].ID) + "/login/account"
			out, stderr, err := executeSubcommand(t, []string{"edit", "--session", "active", "--totp-stdin", path}, newEditCommand, base, secret+"\n")
			require.Error(t, err)
			require.Empty(t, out)
			for _, value := range []string{secret, model.NormalizeTOTPSecret(secret), "JBSWY3DPEHPK3PXP", "GEZDGNBVGY3TQOJQ"} {
				if value != "" {
					require.NotContains(t, stderr, value)
					require.NotContains(t, err.Error(), value)
				}
			}
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			updated, err := base.storage.LoadItem(loaded, item.ID)
			require.NoError(t, err)
			require.Equal(t, item.Credentials, updated.Credentials)
		})
	}
}

func TestEditCanImportReplacementSSHKey(t *testing.T) {
	oldKey, err := sshkey.GenerateKey()
	require.NoError(t, err)
	oldCredential, err := model.EncodeSSHKey(oldKey.PrivateKey(), oldKey.PublicKey().Type(), "old")
	require.NoError(t, err)
	item, err := model.NewSSHKey("Deployment", oldCredential, "old passphrase", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Credentials[0] = jsontext.Value(strings.TrimSuffix(string(item.Credentials[0]), "}") + `,"futureCredential":{"keep":true},"creationDate":{"fieldType":"date","value":"2020-01-01"}}`)
	newKey, err := sshkey.GenerateKey()
	require.NoError(t, err)
	base := &command{
		prompter: newPrompter(strings.NewReader(""), io.Discard),
		readFile: func(string) ([]byte, error) { return newKey.MarshalPrivateKey(), nil },
		errOut:   io.Discard,
	}
	cmd := &EditCmd{command: base, sshKey: editSSHKeyOptions{importPath: "replacement.key"}}
	require.NoError(t, cmd.replaceSSHKey(item))
	credential, err := item.SSHKey()
	require.NoError(t, err)
	_, _, fingerprint, err := model.FormatSSHKey(credential)
	require.NoError(t, err)
	require.Equal(t, newKey.Fingerprint(), fingerprint)
	var saved map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(item.Credentials[0], &saved))
	require.NotContains(t, saved, "futureCredential")
	require.NotContains(t, saved, "creationDate")
	auth, _, err := item.BasicAuth()
	require.NoError(t, err)
	require.Empty(t, auth.Password.Value)
	item.Credentials[0] = jsontext.Value(strings.TrimSuffix(string(item.Credentials[0]), "}") + `,"futureCredential":{"keep":true},"creationDate":{"fieldType":"date","value":"2020-01-01"}}`)
	generatedKey, err := sshkey.GenerateKey()
	require.NoError(t, err)
	base.generateSSHKey = func() (*generatedSSHKey, error) {
		return &generatedSSHKey{
			PrivateKey:  string(generatedKey.MarshalPrivateKey()),
			PublicKey:   string(generatedKey.MarshalPublicKey()),
			Fingerprint: generatedKey.Fingerprint(),
		}, nil
	}
	cmd.sshKey.importPath = ""
	cmd.sshKey.generateKey = true
	require.NoError(t, cmd.replaceSSHKey(item))
	credential, err = item.SSHKey()
	require.NoError(t, err)
	_, _, fingerprint, err = model.FormatSSHKey(credential)
	require.NoError(t, err)
	require.Equal(t, generatedKey.Fingerprint(), fingerprint)
	require.NoError(t, json.Unmarshal(item.Credentials[0], &saved))
	require.NotContains(t, saved, "futureCredential")
	require.NotContains(t, saved, "creationDate")
}

func TestEditSSHKeyCanChangePassphraseWithoutReplacingKey(t *testing.T) {
	key, err := sshkey.GenerateKey()
	require.NoError(t, err)
	credential, err := model.EncodeSSHKey(key.PrivateKey(), key.PublicKey().Type(), "key")
	require.NoError(t, err)
	item, err := model.NewSSHKey("Deployment", credential, "old passphrase", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	originalCredential := item.Credentials[0]
	p := testInteractivePrompter(t, "n\nn\ny\n")
	p.readPassword = func() ([]byte, error) { return []byte("new passphrase"), nil }
	cmd := &EditCmd{command: &command{prompter: p}}
	require.NoError(t, cmd.editSSHKey(item))
	auth, _, err := item.BasicAuth()
	require.NoError(t, err)
	require.Equal(t, "new passphrase", auth.Password.Value)
	updated, err := item.SSHKey()
	require.NoError(t, err)
	_, _, fingerprint, err := model.FormatSSHKey(updated)
	require.NoError(t, err)
	require.Equal(t, key.Fingerprint(), fingerprint)
	require.Equal(t, originalCredential, item.Credentials[0], "passphrase-only edits must preserve SSH credential JSON")
}

func TestEditSSHKeyCommentInteractive(t *testing.T) {
	key, err := sshkey.GenerateKey()
	require.NoError(t, err)
	for _, tc := range []struct {
		name  string
		input string
		want  string
	}{
		{name: "decline", input: "n\nn\nn\n", want: "old"},
		{name: "change", input: "n\ny\nnew café\nn\n", want: "new café"},
		{name: "clear", input: "n\ny\n\nn\n", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			credential, err := model.EncodeSSHKey(key.PrivateKey(), key.PublicKey().Type(), "old")
			require.NoError(t, err)
			item, err := model.NewSSHKey("Deploy", credential, "passphrase", model.PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			cmd := &EditCmd{command: &command{prompter: testInteractivePrompter(t, tc.input)}}
			require.NoError(t, cmd.editSSHKey(item))
			updated, err := item.SSHKey()
			require.NoError(t, err)
			require.Equal(t, tc.want, updated.KeyComment)
			require.Equal(t, credential.PrivateKey, updated.PrivateKey)
		})
	}
}

func TestReplaceSSHKeyPreservesValidComment(t *testing.T) {
	oldKey, err := sshkey.GenerateKey()
	require.NoError(t, err)
	credential, err := model.EncodeSSHKey(oldKey.PrivateKey(), oldKey.PublicKey().Type(), "legacy comment 🔑")
	require.NoError(t, err)
	item, err := model.NewSSHKey("Deploy", credential, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	newKey, err := sshkey.GenerateKey()
	require.NoError(t, err)
	cmd := &EditCmd{command: &command{
		prompter: newPrompter(strings.NewReader(""), io.Discard),
		readFile: func(string) ([]byte, error) { return newKey.MarshalPrivateKey(), nil },
		errOut:   io.Discard,
	}, sshKey: editSSHKeyOptions{importPath: "key"}}
	require.NoError(t, cmd.replaceSSHKey(item))
	updated, err := item.SSHKey()
	require.NoError(t, err)
	require.Equal(t, "legacy comment 🔑", updated.KeyComment)
}

func TestInteractiveEditCanFinishWithoutOpeningStandardFields(t *testing.T) {
	item, err := model.NewLogin("GitHub", "developer", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	var output strings.Builder
	p := testInteractivePrompter(t, "2\n8\n4\n")
	p.output = &output
	cmd := &EditCmd{command: &command{prompter: p, errOut: &output}}
	require.NoError(t, cmd.editInteractive(item, &model.Vault{}))
	require.Contains(t, output.String(), "Add field")
	require.NotContains(t, output.String(), "Password:")
}

func TestInteractiveEditRenamesNote(t *testing.T) {
	item, err := model.NewNote("Old title", "old note")
	require.NoError(t, err)
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	vault, err := model.NewVault(key, "Personal")
	require.NoError(t, err)
	summary, err := item.Summary()
	require.NoError(t, err)
	vault.Accounts[0].Items = append(vault.Accounts[0].Items, *summary)
	input := "1\nNew title\ny\n4\n"
	var output strings.Builder
	p := testInteractivePrompter(t, input, "updated note\n")
	p.output = &output
	cmd := &EditCmd{
		command:  &command{prompter: p, errOut: &output},
		itemPath: itemPath{itemType: model.NoteItemType},
	}
	require.NoError(t, cmd.editInteractive(item, vault))
	require.Equal(t, "New title", item.Title)
	note, _, err := item.Note()
	require.NoError(t, err)
	require.Equal(t, "updated note\n", note.Content.Value)
}

func TestInteractiveEditRenamesNoteWithSlash(t *testing.T) {
	item, err := model.NewNote("Old title", "old note")
	require.NoError(t, err)
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	vault, err := model.NewVault(key, "Personal")
	require.NoError(t, err)
	summary, err := item.Summary()
	require.NoError(t, err)
	vault.Accounts[0].Items = append(vault.Accounts[0].Items, *summary)
	p := testInteractivePrompter(t, "1\nNew/title\ny\n4\n", "updated note\n")
	cmd := &EditCmd{
		command:  &command{prompter: p, errOut: io.Discard},
		itemPath: itemPath{itemType: model.NoteItemType},
	}
	require.NoError(t, cmd.editInteractive(item, vault))
	require.Equal(t, "New/title", item.Title)
}

func TestInteractiveEditReturnsStandardFieldErrors(t *testing.T) {
	item, err := model.NewNote("Title", "note")
	require.NoError(t, err)
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	vault, err := model.NewVault(key, "Personal")
	require.NoError(t, err)
	summary, err := item.Summary()
	require.NoError(t, err)
	vault.Accounts[0].Items = append(vault.Accounts[0].Items, *summary)
	p := newPrompter(strings.NewReader("1\nRenamed\ny\n"), io.Discard)
	cmd := &EditCmd{
		command:  &command{prompter: p, errOut: io.Discard},
		itemPath: itemPath{itemType: model.NoteItemType},
	}
	require.ErrorContains(t, cmd.editInteractive(item, vault), "requires stdin to be a terminal")
}

func TestInteractiveNoteEditSupportsMultilineAndClear(t *testing.T) {
	item, err := model.NewNote("Title", "original note")
	require.NoError(t, err)
	p := testInteractivePrompter(t, "y\n", "first line\nsecond line\n")
	cmd := &EditCmd{command: &command{prompter: p}}
	require.NoError(t, cmd.editNote(item))
	note, _, err := item.Note()
	require.NoError(t, err)
	require.Equal(t, "first line\nsecond line\n", note.Content.Value)

	p = testInteractivePrompter(t, "y\n", "")
	cmd.prompter = p
	require.NoError(t, cmd.editNote(item))
	note, _, err = item.Note()
	require.NoError(t, err)
	require.Empty(t, note.Content.Value)
}

func TestPasswordGeneratorRequiresTTYForPrompts(t *testing.T) {
	out, prompts, err := executeSubcommand(t, []string{"pwgen"}, newPwGenCommand, &command{}, "2\n4\n")
	require.ErrorContains(t, err, "requires stdin to be a terminal")
	require.Empty(t, out)
	require.Empty(t, prompts)
}

func TestPasswordGeneratorModes(t *testing.T) {
	modes := []paw.PasswordMode{paw.CustomPassword, paw.RandomPassword, paw.PassphrasePassword, paw.PinPassword}
	for _, tc := range []struct {
		name, input string
		mode        paw.PasswordMode
		length      int
		invalidWant string
	}{
		{"random minimum after rejecting 7", "2\n7\n8\ny\n", paw.RandomPassword, paw.RandomPasswordMinLength, "enter a number between 8 and 120"},
		{"random maximum after rejecting 121", "2\n121\n120\ny\n", paw.RandomPassword, paw.RandomPasswordMaxLength, "enter a number between 8 and 120"},
		{"pin minimum after rejecting 2", "4\n2\n3\n", paw.PinPassword, paw.PinPasswordMinLength, "enter a number between 3 and 10"},
		{"pin maximum after rejecting 11", "4\n11\n10\n", paw.PinPassword, paw.PinPasswordMaxLength, "enter a number between 3 and 10"},
		{"passphrase minimum after rejecting 2", "3\n2\n3\n", paw.PassphrasePassword, paw.PassphrasePasswordMinLength, "enter a number between 3 and 12"},
		{"passphrase maximum after rejecting 13", "3\n13\n12\n", paw.PassphrasePassword, paw.PassphrasePasswordMaxLength, "enter a number between 3 and 12"},
		{"custom", "1\n", paw.CustomPassword, 13, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testInteractivePrompter(t, tc.input)
			var prompts bytes.Buffer
			p.output = &prompts
			p.readPassword = func() ([]byte, error) { return []byte("custom-secret"), nil }
			password, err := (&PwGenCmd{command: &command{prompter: p}}).Pwgen(modes, paw.RandomPassword)
			require.NoError(t, err)
			if tc.invalidWant != "" {
				require.Contains(t, prompts.String(), tc.invalidWant)
			}
			require.Equal(t, tc.mode, password.Mode)
			switch tc.mode {
			case paw.PassphrasePassword:
				require.Len(t, strings.Split(password.Value, "-"), tc.length)
			case paw.PinPassword:
				require.Len(t, password.Value, tc.length)
				require.Regexp(t, `^\d+$`, password.Value)
			case paw.CustomPassword:
				require.Equal(t, "custom-secret", password.Value)
			default:
				require.Len(t, password.Value, tc.length)
				require.NotZero(t, password.Format&paw.SymbolsFormat)
			}
		})
	}
}

func TestSSHKeyOperationsAreInjected(t *testing.T) {
	generated, err := sshkey.GenerateKey()
	require.NoError(t, err)
	var stdout, stderr bytes.Buffer
	prompter := testInteractivePrompter(t, "\nn\nn\n")
	var promptText strings.Builder
	runForm := prompter.runForm
	prompter.runForm = func(form *huh.Form) error {
		form.Init()
		promptText.WriteString(form.GetFocusedField().View())
		return runForm(form)
	}
	base := &command{prompter: prompter, out: &stdout, errOut: &stderr}
	base.generateSSHKey = func() (*generatedSSHKey, error) {
		return &generatedSSHKey{PrivateKey: string(generated.MarshalPrivateKey()), PublicKey: string(generated.MarshalPublicKey()), Fingerprint: generated.Fingerprint()}, nil
	}
	cmd := &AddCmd{command: base, itemPath: itemPath{itemName: "key"}}
	item, err := cmd.newSSHKey()
	require.NoError(t, err)
	credential, err := item.SSHKey()
	require.NoError(t, err)
	_, _, fingerprint, err := model.FormatSSHKey(credential)
	require.NoError(t, err)
	require.Equal(t, generated.Fingerprint(), fingerprint)
	require.Contains(t, promptText.String(), "Comment (optional)")
	require.NotContains(t, promptText.String(), "Key comment")
	require.Empty(t, stdout.String())
	require.Equal(t, "The key fingerprint is:\n"+fingerprint+"\n", stderr.String())
	failure := errors.New("file read failed")
	base.readFile = func(name string) ([]byte, error) {
		require.Equal(t, "virtual-key", name)
		return nil, failure
	}
	cmd.sshKey.importPath = "virtual-key"
	cmd.sshKey.comment = nil
	item, err = cmd.newSSHKey()
	require.ErrorIs(t, err, failure)
	require.Nil(t, item)
}

func TestSSHKeyGenerationFailuresAreReturned(t *testing.T) {
	failure := errors.New("key generation failed")
	base := &command{generateSSHKey: func() (*generatedSSHKey, error) { return nil, failure }}
	item, err := (&AddCmd{command: base}).newSSHKey()
	require.ErrorIs(t, err, failure)
	require.Nil(t, item)
}
