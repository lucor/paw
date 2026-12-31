// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/sshkey"
)

func TestShowMasksSecretsAndAllowsExplicitFieldOutput(t *testing.T) {
	item, err := model.NewLogin("GitHub", "developer", "login-secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Scope = &cxf.CredentialScope{URLs: []string{"https://github.com"}}
	require.NoError(t, item.AppendCustomFields(cxf.CustomFields{Type: cxf.CredentialTypeCustomFields, Label: "API", Fields: []cxf.EditableField{
		{FieldType: cxf.FieldTypeConcealedString, Label: "Token", Value: "api-secret"},
		{FieldType: cxf.FieldTypeString, Label: "Description", Value: "first line\nsecond line"},
	}}))
	var output, stderr bytes.Buffer
	cmd := &ShowCmd{command: &command{out: &output, errOut: &stderr}, itemPath: itemPath{itemType: model.LoginItemType}}
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), "ID: "+item.ID+" ("+item.ID[:7]+")\nName: GitHub\nType: login\n")
	require.Contains(t, output.String(), "Password: ********")
	require.Contains(t, output.String(), "Token: ********")
	require.NotContains(t, output.String(), "login-secret")
	require.NotContains(t, output.String(), "api-secret")
	require.Contains(t, output.String(), "Description: first line\nsecond line")

	output.Reset()
	cmd.reveal = true
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), "Password: login-secret")
	require.Contains(t, output.String(), "Token: api-secret")

	output.Reset()
	cmd.reveal = false
	cmd.field = "API/Token"
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Equal(t, "api-secret", output.String())
	require.NotContains(t, output.String(), "ID:")
	require.Empty(t, stderr.String())
}

func TestShowFullItemIncludesIDForEachItemType(t *testing.T) {
	password, err := model.NewPassword("Wi-Fi", "synthetic-secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	note, err := model.NewNote("Secure note", "note content")
	require.NoError(t, err)
	key, err := sshkey.GenerateKey()
	require.NoError(t, err)
	credential, err := model.EncodeSSHKey(key.PrivateKey(), key.PublicKey().Type(), "key")
	require.NoError(t, err)
	sshItem, err := model.NewSSHKey("Deployment", credential, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)

	for _, testCase := range []struct {
		name     string
		item     *model.Item
		itemType model.ItemType
	}{
		{name: "password", item: password, itemType: model.PasswordItemType},
		{name: "note", item: note, itemType: model.NoteItemType},
		{name: "SSH key", item: sshItem, itemType: model.SSHKeyItemType},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			var output bytes.Buffer
			cmd := &ShowCmd{
				command:  &command{out: &output},
				itemPath: itemPath{itemType: testCase.itemType},
			}
			require.NoError(t, cmd.showItem(context.Background(), testCase.item))
			shortID := testCase.item.ID[:7]
			wantHeader := "ID: " + testCase.item.ID + " (" + shortID + ")\nName: " + testCase.item.Title + "\nType: " + testCase.itemType.String() + "\n"
			require.True(t, strings.HasPrefix(output.String(), wantHeader))
			require.NotContains(t, output.String(), "Custom fields:")
			require.NotContains(t, output.String(), "Tags:")
			require.NotContains(t, output.String(), "Attachments:")
			require.NotContains(t, output.String(), "History:")
			switch testCase.itemType {
			case model.PasswordItemType:
				require.Contains(t, output.String(), "Password: ********\n")
			case model.NoteItemType:
				require.Contains(t, output.String(), "Note:\nnote content\n")
			case model.SSHKeyItemType:
				require.Contains(t, output.String(), "Private key: ********\n")
				require.Contains(t, output.String(), "Public key: ")
				require.Contains(t, output.String(), "\nFingerprint: ")
			}
		})
	}
}

func TestShowPrintsMultilineNoteAfterLabelOnNewLine(t *testing.T) {
	item, err := model.NewNote("Note", "kdsakl\ndsakldslakdsal\ndksaldksa;dksaldksa\ndsakldslakdsal")
	require.NoError(t, err)
	var output bytes.Buffer
	cmd := &ShowCmd{command: &command{out: &output}, itemPath: itemPath{itemType: model.NoteItemType}}

	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), "Note:\nkdsakl\ndsakldslakdsal\ndksaldksa;dksaldksa\ndsakldslakdsal\n")
}

func TestShowUsesFixedSevenCharacterIDPrefixOnCollision(t *testing.T) {
	first, err := model.NewNote("First", "content")
	require.NoError(t, err)
	second, err := model.NewNote("Second", "content")
	require.NoError(t, err)
	first.ID = "abcdefgfirst"
	second.ID = "abcdefgsecond"

	for _, item := range []*model.Item{first, second} {
		var output bytes.Buffer
		cmd := &ShowCmd{command: &command{out: &output}, itemPath: itemPath{itemType: model.NoteItemType}}
		require.NoError(t, cmd.showItem(context.Background(), item))
		require.Contains(t, output.String(), "ID: "+item.ID+" (abcdefg)\n")
	}
}

func TestShowPrintsCreatedBeforeModified(t *testing.T) {
	item, err := model.NewNote("Note", "content")
	require.NoError(t, err)
	created := uint64(1795455520)
	modified := uint64(1795480900)
	item.CreationAt = &created
	item.ModifiedAt = &modified
	var output bytes.Buffer
	cmd := &ShowCmd{command: &command{out: &output}, itemPath: itemPath{itemType: model.NoteItemType}}

	require.NoError(t, cmd.showItem(context.Background(), item))
	result := output.String()
	require.Less(t, strings.Index(result, "Created:"), strings.Index(result, "Modified:"))
	require.Contains(t, result, "Created: "+time.Unix(int64(created), 0).Local().Format(humanTimeLayout)+"\n")
	require.Contains(t, result, "Modified: "+time.Unix(int64(modified), 0).Local().Format(humanTimeLayout)+"\n")
}

func TestShowClipboardWritesOnlyDiagnosticToStderr(t *testing.T) {
	item, err := model.NewPassword("Wi-Fi", "synthetic-secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	var output, stderr bytes.Buffer
	var copied string
	base := &command{out: &output, errOut: &stderr, clipboard: func(_ context.Context, value []byte) error { copied = string(value); return nil }}
	cmd := &ShowCmd{command: base, itemPath: itemPath{itemType: model.PasswordItemType}, clipboard: true}
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Equal(t, "synthetic-secret", copied)
	require.Empty(t, output.String())
	require.Equal(t, "Password copied to clipboard\n", stderr.String())
	require.NotContains(t, stderr.String(), "synthetic-secret")
	require.NotContains(t, stderr.String(), "[✓]")
}

func TestShowPropagatesOutputWriteErrors(t *testing.T) {
	item, err := model.NewPassword("Wi-Fi", "synthetic-secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	writeErr := errors.New("stdout unavailable")
	writer := &failingShowWriter{err: writeErr}
	cmd := &ShowCmd{
		command: &command{
			out: writer,
		},
		itemPath: itemPath{itemType: model.PasswordItemType},
	}
	require.ErrorIs(t, cmd.showItem(context.Background(), item), writeErr)
	require.Equal(t, 1, writer.writes)
}

type failingShowWriter struct {
	err    error
	writes int
}

func (writer *failingShowWriter) Write([]byte) (int, error) {
	writer.writes++
	return 0, writer.err
}

// TestShowOTPHelp checks the description and flag exposed by the show command.
func TestShowOTPHelp(t *testing.T) {
	output, err := execute(t, []string{"show", "--help"}, nil)
	require.NoError(t, err)
	require.Contains(t, output, "--totp")
	require.Contains(t, output, "Generate and display the current OTP")
}

// TestShowTOTPSecretIsMaskedAndExplicitlySelectable checks masked and revealed OTP output.
func TestShowTOTPSecretIsMaskedAndExplicitlySelectable(t *testing.T) {
	item, err := model.NewLogin("GitHub", "developer", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Credentials = append(item.Credentials, []byte(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","period":30,"digits":6,"algorithm":"sha1","issuer":"GitHub"}`))
	var output bytes.Buffer
	cmd := &ShowCmd{command: &command{out: &output}, itemPath: itemPath{itemType: model.LoginItemType}}
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), "\nOTP: configured\n")
	require.NotContains(t, output.String(), "OTP secret:")
	require.NotContains(t, output.String(), "JBSWY3DPEHPK3PXP")
	value, err := itemField(item, model.LoginItemType, "totp-secret")
	require.NoError(t, err)
	require.Equal(t, "JBSWY3DPEHPK3PXP", value)
	cmd.reveal = true
	output.Reset()
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), "\nOTP:\n  Secret: JBSWY3DPEHPK3PXP\n  Algorithm: SHA1\n  Digits: 6\n  Period: 30 seconds\n")
}

func TestGenerateTOTPCodeValidatesSupportedParameters(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	for _, digits := range []uint16{paw.TOTPDigitsMinimum, paw.TOTPDigitsMaximum} {
		for _, period := range []uint16{paw.TOTPIntervalMinimum, paw.TOTPIntervalMaximum, 47, 61} {
			for _, algorithm := range []string{"sha1", "sha256", "sha512"} {
				code, err := model.GenerateTOTPCode(cxf.TOTP{
					Secret:    "JBSWY3DPEHPK3PXP",
					Algorithm: algorithm,
					Digits:    digits,
					Period:    period,
				}, now)
				require.NoError(t, err)
				require.Len(t, code, int(digits))
			}
		}
	}
	for _, digits := range []uint16{0, paw.TOTPDigitsMinimum - 1, paw.TOTPDigitsMaximum + 1} {
		_, err := model.GenerateTOTPCode(cxf.TOTP{
			Secret:    "JBSWY3DPEHPK3PXP",
			Algorithm: "sha1",
			Digits:    digits,
			Period:    30,
		}, now)
		require.EqualError(t, err, fmt.Sprintf("digit count must be between %d and %d", paw.TOTPDigitsMinimum, paw.TOTPDigitsMaximum))
	}
	credential := cxf.TOTP{
		Secret:    "JBSWY3DPEHPK3PXP",
		Algorithm: "sha1",
		Digits:    6,
	}
	_, err := model.GenerateTOTPCode(credential, now)
	require.EqualError(t, err, "period must be greater than zero")
	credential.Period = 30
	credential.Secret = ""
	_, err = model.GenerateTOTPCode(credential, now)
	require.EqualError(t, err, "secret is empty")
	credential.Secret = "!!!!!!!!"
	_, err = model.GenerateTOTPCode(credential, now)
	require.EqualError(t, err, "illegal base32 data at input byte 0")
}

// TestShowJSONIncludesSecretsAndSelectedTOTP checks JSON fields and generation errors.
func TestShowJSONIncludesSecretsAndSelectedTOTP(t *testing.T) {
	item, err := model.NewLogin("Example", "alice", "password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Credentials = append(item.Credentials, []byte(`{"type":"totp","secret":"obqxo","period":30,"digits":6,"algorithm":"sha1"}`))
	var output bytes.Buffer
	cmd := &ShowCmd{
		command:  &command{out: &output, now: func() time.Time { return time.Date(2024, 2, 9, 23, 3, 59, 0, time.UTC) }},
		itemPath: itemPath{itemType: model.LoginItemType},
		json:     true,
	}
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), `"password":"password"`)
	require.Contains(t, output.String(), `"secret":"obqxo"`)
	require.NotContains(t, output.String(), "003475")
	output.Reset()
	cmd.field = "totp"
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Equal(t, "\"003475\"\n", output.String())
	for _, algorithm := range []string{"SHA1", "Sha256", "md5"} {
		item.Credentials[1] = jsontext.Value(fmt.Sprintf(`{"type":"totp","secret":"OBQXO","period":30,"digits":6,"algorithm":%q}`, algorithm))
		output.Reset()
		require.EqualError(t, cmd.showItem(context.Background(), item), fmt.Sprintf("could not generate OTP: unsupported algorithm %q", algorithm))
		require.Empty(t, output.String())
	}
}

func TestShowJSONUsesCXFValuesAndOmitsUnknownExtensions(t *testing.T) {
	item, err := model.NewLogin("Example", "alice", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Tags = []string{"personal"}
	require.NoError(t, item.AppendCustomFields(cxf.CustomFields{
		Type:  cxf.CredentialTypeCustomFields,
		ID:    stringPointer("Z3JvdXA"),
		Label: "API",
		Fields: []cxf.EditableField{{
			ID:        stringPointer("ZmllbGQ"),
			FieldType: cxf.FieldTypeConcealedString,
			Label:     "Token",
			Value:     "custom-secret",
		}},
	}))
	item.Credentials = append(item.Credentials,
		jsontext.Value(`{"type":"unknown","secret":"unknown-secret"}`),
		jsontext.Value(`{"type":"custom-fields","fields":[],"extensions":[{"name":"example.com/unknown","secret":"extension-secret"}]}`),
	)
	var output bytes.Buffer
	cmd := &ShowCmd{
		command:  &command{out: &output},
		itemPath: itemPath{itemType: model.LoginItemType},
		json:     true,
	}
	require.NoError(t, cmd.showItem(context.Background(), item))
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(output.Bytes(), &decoded))
	require.Equal(t, item.ID, decoded["id"])
	require.NotContains(t, decoded, "shortId")
	require.Equal(t, "secret", decoded["password"])
	require.Equal(t, []any{"personal"}, decoded["tags"])
	require.NotContains(t, output.String(), "unknown-secret")
	require.NotContains(t, output.String(), "extension-secret")
	require.Contains(t, output.String(), "custom-secret")
}

func TestShowRejectsIncompatibleSelectors(t *testing.T) {
	for _, testCase := range []struct {
		args []string
		want string
	}{
		{[]string{"show", "--username", "--password", "Personal/login/example"}, "select only one field"},
		{[]string{"show", "--totp", "--field", "username", "Personal/login/example"}, "select only one field"},
		{[]string{"show", "--reveal", "--password", "Personal/login/example"}, "--reveal cannot be combined with a field selector"},
		{[]string{"show", "--json", "--clip", "Personal/login/example"}, "--json cannot be combined with --clip"},
	} {
		_, _, err := executeSubcommand(t, testCase.args, newShowCommand, &command{}, "")
		require.ErrorContains(t, err, testCase.want)
	}
}

func TestShowSSHPrivateKeyAndPassphraseAreMasked(t *testing.T) {
	generated, err := sshkey.GenerateKey()
	require.NoError(t, err)
	credential, err := model.EncodeSSHKey(generated.PrivateKey(), generated.PublicKey().Type(), "synthetic-key")
	require.NoError(t, err)
	credential.CreationDate = &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "2024-01-01"}
	credential.ExpiryDate = &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "2030-01-01"}
	credential.KeyGenerationSource = &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "generated"}
	item, err := model.NewSSHKey("Deployment", credential, "synthetic-passphrase", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	var output bytes.Buffer
	cmd := &ShowCmd{command: &command{out: &output}, itemPath: itemPath{itemType: model.SSHKeyItemType}}
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), "Private key: ********")
	require.Contains(t, output.String(), "Passphrase: ********")
	require.Contains(t, output.String(), "Comment: synthetic-key")
	for _, want := range []string{"Key creation date: 2024-01-01", "Key expiry date: 2030-01-01", "Key generation source: generated"} {
		require.Contains(t, output.String(), want)
	}
	output.Reset()
	cmd.field = "comment"
	cmd.json = true
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Equal(t, "\"synthetic-key\"\n", output.String())
	var copied string
	cmd.json = false
	cmd.clipboard = true
	cmd.command.errOut = io.Discard
	cmd.command.clipboard = func(_ context.Context, value []byte) error {
		copied = string(value)
		return nil
	}
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Equal(t, "synthetic-key", copied)
	require.NotContains(t, output.String(), "synthetic-passphrase")
	value, err := itemField(item, model.SSHKeyItemType, "private-key")
	require.NoError(t, err)
	require.Contains(t, value, "BEGIN OPENSSH PRIVATE KEY")
	require.NotContains(t, value, "********")
}

func TestShowSSHKeyUnicodeComment(t *testing.T) {
	generated, err := sshkey.GenerateKey()
	require.NoError(t, err)
	credential, err := model.EncodeSSHKey(generated.PrivateKey(), generated.PublicKey().Type(), "部署 🔑")
	require.NoError(t, err)
	item, err := model.NewSSHKey("Deployment", credential, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	var output bytes.Buffer
	cmd := &ShowCmd{command: &command{out: &output}, itemPath: itemPath{itemType: model.SSHKeyItemType}}
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), "Comment: 部署 🔑\n")
}

func TestShowSSHKeyUnsafeCommentIsEscaped(t *testing.T) {
	generated, err := sshkey.GenerateKey()
	require.NoError(t, err)
	credential, err := model.EncodeSSHKey(generated.PrivateKey(), generated.PublicKey().Type(), "")
	require.NoError(t, err)
	item, err := model.NewSSHKey("Deployment", credential, "", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)

	var serializedCredential map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(item.Credentials[0], &serializedCredential))
	unsafeComment, err := json.Marshal("bad\n\x1b[31m\u2028line")
	require.NoError(t, err)
	serializedCredential["keyComment"] = unsafeComment
	item.Credentials[0], err = json.Marshal(serializedCredential, json.Deterministic(true))
	require.NoError(t, err)

	var output bytes.Buffer
	cmd := &ShowCmd{command: &command{out: &output}, itemPath: itemPath{itemType: model.SSHKeyItemType}}
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), "Comment: bad\\u000a\\u001b[31m\\u2028line\n")
	require.NotContains(t, output.String(), "\x1b")
}

func TestItemFieldRejectsDuplicateNames(t *testing.T) {
	item, err := model.NewLogin("GitHub", "developer", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, item.AppendCustomFields(cxf.CustomFields{Type: cxf.CredentialTypeCustomFields, Fields: []cxf.EditableField{{FieldType: cxf.FieldTypeString, Label: "Username", Value: "other"}}}))
	_, err = itemField(item, model.LoginItemType, "username")
	require.ErrorContains(t, err, "ambiguous")
}

func TestItemFieldTreatsMultipleURLsAsAmbiguous(t *testing.T) {
	item, err := model.NewLogin("GitHub", "developer", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Scope = &cxf.CredentialScope{URLs: []string{"https://github.com", "https://git.example"}}
	_, err = itemField(item, model.LoginItemType, "url")
	require.ErrorContains(t, err, "ambiguous")
}

func TestItemFieldReportsMissingOptionalStandardField(t *testing.T) {
	item, err := model.NewLogin("GitHub", "", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	auth, index, err := item.BasicAuth()
	require.NoError(t, err)
	auth.Username = nil
	require.NoError(t, item.SetBasicAuth(index, auth))
	_, err = itemField(item, model.LoginItemType, "username")
	require.ErrorContains(t, err, "not found")
}

func TestItemFieldUsesCanonicalBuiltInSelectorsAndRejectsLegacyNames(t *testing.T) {
	login, err := model.NewLogin("Login", "alice", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	login.Scope = &cxf.CredentialScope{URLs: []string{"https://example.test"}}
	for selector, want := range map[string]string{"USERNAME": "alice", "Password": "secret", "URL": "https://example.test"} {
		value, err := itemField(login, model.LoginItemType, selector)
		require.NoError(t, err)
		require.Equal(t, want, value)
	}

	totpLogin, err := model.NewLogin("TOTP", "alice", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	totpLogin.Credentials = append(totpLogin.Credentials, []byte(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","period":30,"digits":6,"algorithm":"sha1"}`))
	value, err := itemField(totpLogin, model.LoginItemType, "totp-secret")
	require.NoError(t, err)
	require.Equal(t, "JBSWY3DPEHPK3PXP", value)
	_, err = itemField(totpLogin, model.LoginItemType, "totp secret")
	require.ErrorContains(t, err, "not found")

	password, err := model.NewPassword("Password", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	value, err = itemField(password, model.PasswordItemType, "PASSWORD")
	require.NoError(t, err)
	require.Equal(t, "secret", value)
	note, err := model.NewNote("Note", "body")
	require.NoError(t, err)
	value, err = itemField(note, model.NoteItemType, "NOTE")
	require.NoError(t, err)
	require.Equal(t, "body", value)

	generated, err := sshkey.GenerateKey()
	require.NoError(t, err)
	sshCredential, err := model.EncodeSSHKey(generated.PrivateKey(), generated.PublicKey().Type(), "comment")
	require.NoError(t, err)
	sshCredential.CreationDate = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2024-01-02"}
	sshCredential.ExpiryDate = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2027-03-04"}
	sshCredential.KeyGenerationSource = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "imported"}
	sshItem, err := model.NewSSHKey("SSH", sshCredential, "passphrase", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	for selector, want := range map[string]string{
		"private-key":           "BEGIN OPENSSH PRIVATE KEY",
		"public-key":            generated.PublicKey().Type(),
		"key-creation-date":     "2024-01-02",
		"key-expiry-date":       "2027-03-04",
		"key-generation-source": "imported",
	} {
		value, err := itemField(sshItem, model.SSHKeyItemType, selector)
		require.NoError(t, err, selector)
		require.Contains(t, value, want)
	}
	for _, obsolete := range []string{"private key", "public key", "key comment", "key creation date", "key expiry date", "key generation source"} {
		_, err := itemField(sshItem, model.SSHKeyItemType, obsolete)
		require.ErrorContains(t, err, "not found", obsolete)
	}
	value, err = itemField(sshItem, model.SSHKeyItemType, "CoMmEnT")
	require.NoError(t, err)
	require.Equal(t, "comment", value)
	apiItem := apiKeyTestItem(t, "API", "api-secret")
	apiCredential, apiIndex, err := apiItem.APIKey()
	require.NoError(t, err)
	apiCredential.KeyType = &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Bearer"}
	apiCredential.ValidFrom = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2026-01-02"}
	apiCredential.ExpiryDate = &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "2027-03-04"}
	require.NoError(t, apiItem.SetAPIKey(apiIndex, apiCredential))
	for selector, want := range map[string]string{
		"api-key":     "api-secret",
		"key-type":    "Bearer",
		"valid-from":  "2026-01-02",
		"expiry-date": "2027-03-04",
	} {
		value, err := itemField(apiItem, model.APIKeyItemType, selector)
		require.NoError(t, err, selector)
		require.Equal(t, want, value)
	}
	for _, obsolete := range []string{"api key", "key type", "valid from", "expiry date"} {
		_, err := itemField(apiItem, model.APIKeyItemType, obsolete)
		require.ErrorContains(t, err, "not found", obsolete)
	}
}

func TestItemFieldPreservesCustomNamesAndAmbiguity(t *testing.T) {
	item, err := model.NewLogin("Login", "alice", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, item.AppendCustomFields(cxf.CustomFields{
		Type:  cxf.CredentialTypeCustomFields,
		Label: "API Section",
		Fields: []cxf.EditableField{
			{FieldType: cxf.FieldTypeString, Label: "some field", Value: "space"},
			{FieldType: cxf.FieldTypeString, Label: "some-field", Value: "hyphen"},
			{FieldType: cxf.FieldTypeString, Label: "雪", Value: "unicode"},
			{FieldType: cxf.FieldTypeString, Label: "key comment", Value: "legacy custom"},
			{FieldType: cxf.FieldTypeString, Label: "username", Value: "custom username"},
		},
	}))
	for selector, want := range map[string]string{
		"some field":             "space",
		"SOME FIELD":             "space",
		"some-field":             "hyphen",
		"雪":                      "unicode",
		"API Section/some field": "space",
		"key comment":            "legacy custom",
	} {
		value, err := itemField(item, model.LoginItemType, selector)
		require.NoError(t, err, selector)
		require.Equal(t, want, value)
	}
	_, err = itemField(item, model.LoginItemType, "some-field ")
	require.ErrorContains(t, err, "not found")
	_, err = itemField(item, model.LoginItemType, "username")
	require.ErrorContains(t, err, "ambiguous")
}

func TestSafeTerminalTextEscapesControlsAndKeepsMultilineContent(t *testing.T) {
	require.Equal(t, "line one\nline two\\u001b[31m", safeTerminalText("line one\nline two\x1b[31m"))
}

func TestShowCreditCardOutput(t *testing.T) {
	item := creditCardTestItem(t, "Card")
	var output bytes.Buffer
	cmd := &ShowCmd{command: &command{out: &output}, itemPath: itemPath{itemType: model.CreditCardItemType}}
	require.NoError(t, cmd.showItem(context.Background(), item))
	for _, want := range []string{"Card number: ********", "Full name: Alice", "Card type: Visa", "Expiry date: 2030-07", "Verification number: ********", "PIN: ********", "Valid from: 2025-02"} {
		require.Contains(t, output.String(), want)
	}
	previous := -1
	for _, label := range []string{"Card number:", "Full name:", "Card type:", "Expiry date:", "Verification number:", "PIN:", "Valid from:"} {
		position := strings.Index(output.String(), label)
		require.Greater(t, position, previous, label)
		previous = position
	}
	output.Reset()
	cmd.reveal = true
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), "Card number: 001234")
	require.Contains(t, output.String(), "Verification number: 123")
	require.Contains(t, output.String(), "PIN: 4567")
}

func TestShowCreditCardOmitsAbsentOptionalFields(t *testing.T) {
	item, err := model.NewCreditCard("Card", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard,
		Number: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
	})
	require.NoError(t, err)
	var output bytes.Buffer
	cmd := &ShowCmd{command: &command{out: &output}, itemPath: itemPath{itemType: model.CreditCardItemType}}
	require.NoError(t, cmd.showItem(context.Background(), item))
	for _, absent := range []string{"Full name:", "Card type:", "Expiry date:", "Verification number:", "PIN:", "Valid from:"} {
		require.NotContains(t, output.String(), absent)
	}
}

func TestShowJSONCreditCardIncludesAllFields(t *testing.T) {
	encoded, err := json.Marshal(showJSON{Item: creditCardTestItem(t, "Card"), itemType: model.CreditCardItemType})
	require.NoError(t, err)
	var output map[string]any
	require.NoError(t, json.Unmarshal(encoded, &output))
	card, ok := output["creditCard"].(map[string]any)
	require.True(t, ok)
	want := map[string]string{"number": "001234", "fullName": "Alice", "cardType": "Visa", "expiryDate": "2030-07", "verificationNumber": "123", "pin": "4567", "validFrom": "2025-02"}
	require.Len(t, card, len(want))
	for name, value := range want {
		require.Equal(t, value, card[name], name)
	}
}

func TestCreditCardJSONOmitsAbsentAndPreservesEmptyValues(t *testing.T) {
	item, err := model.NewCreditCard("Card", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard,
		FullName: &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
	})
	require.NoError(t, err)
	cardCredential, err := json.Marshal(cxf.CreditCard{Type: cxf.CredentialTypeCreditCard,
		Number:   &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: ""},
		FullName: &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
	})
	require.NoError(t, err)
	item.Credentials[0] = jsontext.Value(cardCredential)
	encoded, err := json.Marshal(showJSON{Item: item, itemType: model.CreditCardItemType})
	require.NoError(t, err)
	var output map[string]any
	require.NoError(t, json.Unmarshal(encoded, &output))
	card, ok := output["creditCard"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "", card["number"])
	require.Equal(t, "Alice", card["fullName"])
	for _, absent := range []string{"cardType", "expiryDate", "verificationNumber", "pin", "validFrom"} {
		_, exists := card[absent]
		require.False(t, exists, absent)
	}
	value, err := itemField(item, model.CreditCardItemType, "number")
	require.NoError(t, err)
	require.Empty(t, value)
}

func TestCreditCardSensitiveMaskingAndTerminalEscaping(t *testing.T) {
	card := cxf.CreditCard{Type: cxf.CredentialTypeCreditCard,
		Number:             &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "001234\x1b[31m"},
		FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "Alice"},
		CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "Visa"},
		ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "2030-01"},
		ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "2024-01"},
		VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "123"},
		PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "4567"},
	}
	item, err := model.NewCreditCard("Card", card)
	require.NoError(t, err)
	var output bytes.Buffer
	cmd := &ShowCmd{command: &command{out: &output}, itemPath: itemPath{itemType: model.CreditCardItemType}}
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), "Card number: ********")
	require.Contains(t, output.String(), "Verification number: ********")
	require.Contains(t, output.String(), "PIN: ********")
	require.Contains(t, output.String(), "Full name: Alice")
	for _, want := range []string{"Card type: Visa", "Expiry date: 2030-01", "Valid from: 2024-01"} {
		require.Contains(t, output.String(), want)
	}
	for _, value := range []string{"001234", "123", "4567"} {
		require.NotContains(t, output.String(), value)
	}
	cmd.reveal = true
	output.Reset()
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Contains(t, output.String(), "Card number: 001234\\u001b[31m")
	require.Contains(t, output.String(), "Verification number: 123")
	require.Contains(t, output.String(), "PIN: 4567")
	require.Contains(t, output.String(), "Full name: Alice")
	require.NotContains(t, output.String(), "\x1b")
}

func TestCreditCardFieldSelection(t *testing.T) {
	item := creditCardTestItem(t, "Card")
	for _, testCase := range []struct{ selector, want string }{
		{"number", "001234"}, {"FULL-NAME", "Alice"}, {"card-type", "Visa"}, {"expiry-date", "2030-07"},
		{"verification-number", "123"}, {"pin", "4567"}, {"valid-from", "2025-02"},
	} {
		value, err := itemField(item, model.CreditCardItemType, testCase.selector)
		require.NoError(t, err, testCase.selector)
		require.Equal(t, testCase.want, value, testCase.selector)
	}
	for _, testCase := range []struct{ selector, wantError string }{{"missing", "not found"}, {"unknown", "not found"}} {
		_, err := itemField(item, model.CreditCardItemType, testCase.selector)
		require.ErrorContains(t, err, testCase.wantError, testCase.selector)
	}
	partial, err := model.NewCreditCard("Partial", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard,
		Number: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "0099"},
	})
	require.NoError(t, err)
	for _, testCase := range []struct{ selector, wantError string }{
		{"full-name", "not found"}, {"card-type", "not found"}, {"expiry-date", "not found"},
		{"verification-number", "not found"}, {"pin", "not found"}, {"valid-from", "not found"},
	} {
		_, err := itemField(partial, model.CreditCardItemType, testCase.selector)
		require.ErrorContains(t, err, testCase.wantError, testCase.selector)
	}
	qualified := creditCardTestItem(t, "Custom")
	require.NoError(t, qualified.AppendCustomFields(cxf.CustomFields{Type: cxf.CredentialTypeCustomFields, Label: "More", Fields: []cxf.EditableField{{FieldType: cxf.FieldTypeString, Label: "number", Value: "custom"}}}))
	_, err = itemField(qualified, model.CreditCardItemType, "number")
	require.ErrorContains(t, err, "ambiguous")
	value, err := itemField(qualified, model.CreditCardItemType, "More/number")
	require.NoError(t, err)
	require.Equal(t, "custom", value)
}

func TestCreditCardClipboardCopy(t *testing.T) {
	item := creditCardTestItem(t, "Card")
	var copied string
	cmd := &ShowCmd{command: &command{out: io.Discard, errOut: io.Discard, clipboard: func(_ context.Context, value []byte) error { copied = string(value); return nil }}, itemPath: itemPath{itemType: model.CreditCardItemType}, clipboard: true}
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Equal(t, "001234", copied)
	cmd.field = "pin"
	require.NoError(t, cmd.showItem(context.Background(), item))
	require.Equal(t, "4567", copied)
	empty, err := model.NewCreditCard("Absent", cxf.CreditCard{Type: cxf.CredentialTypeCreditCard})
	require.NoError(t, err)
	absentCard, _, err := empty.CreditCard()
	require.NoError(t, err)
	require.Nil(t, absentCard.Number)
	_, _, err = itemDefaultSecret(empty, model.CreditCardItemType)
	require.EqualError(t, err, "item has no default copyable secret")

	emptyNumber := cxf.CreditCard{Type: cxf.CredentialTypeCreditCard,
		Number: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: ""},
	}
	emptyCredential, err := json.Marshal(emptyNumber)
	require.NoError(t, err)
	empty.Credentials[0] = jsontext.Value(emptyCredential)
	presentEmptyCard, _, err := empty.CreditCard()
	require.NoError(t, err)
	require.NotNil(t, presentEmptyCard.Number)
	require.Empty(t, presentEmptyCard.Number.Value)
	_, _, err = itemDefaultSecret(empty, model.CreditCardItemType)
	require.EqualError(t, err, "item has no default copyable secret")
}

func TestCreditCardClipboardDefaultLabel(t *testing.T) {
	secret, label, err := itemDefaultSecret(creditCardTestItem(t, "Card"), model.CreditCardItemType)
	require.NoError(t, err)
	require.Equal(t, "001234", secret)
	require.Equal(t, "card number", label)
}

func TestEditCustomFieldPreservesWhitespaceTypeAndSectionOnRemoval(t *testing.T) {
	item, err := model.NewLogin("GitHub", "developer", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, item.AppendCustomFields(cxf.CustomFields{Type: cxf.CredentialTypeCustomFields, Label: "API", Fields: []cxf.EditableField{{FieldType: cxf.FieldTypeConcealedString, Label: "Token", Value: "old"}, {FieldType: cxf.FieldTypeString, Label: "Note", Value: "keep"}}}))
	cmd := &EditCmd{command: &command{}, field: "API/Token", input: strings.NewReader("  new token\n")}
	require.NoError(t, cmd.editCustomAndTags(item))
	groups, err := item.CustomFields()
	require.NoError(t, err)
	require.Equal(t, cxf.FieldTypeConcealedString, groups[0].Credential.Fields[0].FieldType)
	require.Equal(t, "  new token\n", groups[0].Credential.Fields[0].Value)

	cmd = &EditCmd{command: &command{}, field: "API/Token", remove: true}
	require.NoError(t, cmd.editCustomAndTags(item))
	groups, err = item.CustomFields()
	require.NoError(t, err)
	require.Equal(t, "API", groups[0].Credential.Label)
	require.Equal(t, []cxf.EditableField{{FieldType: cxf.FieldTypeString, Label: "Note", Value: "keep"}}, groups[0].Credential.Fields)
}

func TestChooseCustomFieldSelectsDuplicateLabelByPosition(t *testing.T) {
	item, err := model.NewNote("Note", "content")
	require.NoError(t, err)
	require.NoError(t, item.AppendCustomFields(cxf.CustomFields{Type: cxf.CredentialTypeCustomFields, Fields: []cxf.EditableField{
		{FieldType: cxf.FieldTypeString, Label: "Duplicate", Value: "first"},
		{FieldType: cxf.FieldTypeString, Label: "Duplicate", Value: "second"},
	}}))
	groups, err := item.CustomFields()
	require.NoError(t, err)
	cmd := &EditCmd{command: &command{prompter: testInteractivePrompter(t, "2\n")}}

	groupIndex, fieldIndex, ok, err := cmd.chooseCustomField(groups)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, 0, groupIndex)
	require.Equal(t, 1, fieldIndex)
}

func TestManageSectionsSelectsDuplicateLabelByPosition(t *testing.T) {
	item, err := model.NewNote("Note", "content")
	require.NoError(t, err)
	for range 2 {
		require.NoError(t, item.AppendCustomFields(cxf.CustomFields{Type: cxf.CredentialTypeCustomFields, Label: "Duplicate", Fields: []cxf.EditableField{}}))
	}
	prompts := testInteractivePrompter(t, "2\n2\nRenamed\n")
	cmd := &EditCmd{command: &command{prompter: prompts}}

	require.NoError(t, cmd.manageSections(item))
	groups, err := item.CustomFields()
	require.NoError(t, err)
	require.Equal(t, "Duplicate", groups[0].Credential.Label)
	require.Equal(t, "Renamed", groups[1].Credential.Label)
}

func TestEditCustomFieldTypeAndTagAssociation(t *testing.T) {
	item, err := model.NewLogin("GitHub", "developer", "secret", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	cmd := &EditCmd{command: &command{}, field: "API/Description", typeName: "hidden-multiline", input: strings.NewReader("secret\nvalue")}
	require.NoError(t, cmd.editCustomAndTags(item))
	groups, err := item.CustomFields()
	require.NoError(t, err)
	require.Equal(t, cxf.FieldTypeConcealedString, groups[0].Credential.Fields[0].FieldType)
	cmd = &EditCmd{command: &command{}, field: "API/Refresh", input: strings.NewReader("")}
	require.NoError(t, cmd.editCustomAndTags(item))
	groups, err = item.CustomFields()
	require.NoError(t, err)
	require.Len(t, groups, 1, "new fields in an existing section keep its group")
	require.Len(t, groups[0].Credential.Fields, 2)
	require.NoError(t, cmd.editCustomAndTags(item))

	cmd = &EditCmd{command: &command{}, tag: "development"}
	require.NoError(t, cmd.editCustomAndTags(item))
	require.NoError(t, cmd.editCustomAndTags(item))
	require.Equal(t, []string{"development"}, item.Tags)
	cmd.remove = true
	require.NoError(t, cmd.editCustomAndTags(item))
	require.Empty(t, item.Tags)
}

func TestEditCustomFieldKeepsDuplicateSectionsAmbiguous(t *testing.T) {
	item, err := model.NewNote("Note", "content")
	require.NoError(t, err)
	for range 2 {
		require.NoError(t, item.AppendCustomFields(cxf.CustomFields{Type: cxf.CredentialTypeCustomFields, Label: "API", Fields: []cxf.EditableField{}}))
	}
	cmd := &EditCmd{
		command: &command{},
		field:   "API/Token",
		tag:     "development",
		input:   strings.NewReader("secret"),
	}

	require.ErrorContains(t, cmd.editCustomAndTags(item), "section \"API\" is ambiguous")
	require.Empty(t, item.Tags)
	groups, err := item.CustomFields()
	require.NoError(t, err)
	require.Len(t, groups, 2)
	for _, group := range groups {
		require.Empty(t, group.Credential.Fields)
	}
}

type failedFieldReader struct{}

func (failedFieldReader) Read([]byte) (int, error) { return 0, errors.New("stdin failed") }

func TestFailedFieldInputDoesNotApplyTagOrChangeField(t *testing.T) {
	item, err := model.NewNote("Secure note", "content")
	require.NoError(t, err)
	require.NoError(t, item.AppendCustomFields(cxf.CustomFields{Type: cxf.CredentialTypeCustomFields, Fields: []cxf.EditableField{{FieldType: cxf.FieldTypeString, Label: "Description", Value: "original"}}}))
	cmd := &EditCmd{command: &command{}, field: "Description", tag: "development", input: failedFieldReader{}}
	require.ErrorContains(t, cmd.editCustomAndTags(item), "stdin failed")
	require.Empty(t, item.Tags)
	groups, err := item.CustomFields()
	require.NoError(t, err)
	require.Equal(t, "original", groups[0].Credential.Fields[0].Value)
}

func TestAddOptionalDataCanCreateSectionAndAssociateTag(t *testing.T) {
	item, err := model.NewNote("Secure note", "content")
	require.NoError(t, err)
	prompts := testInteractivePrompter(t, "y\n2\nAPI\n3\ndevelopment\n\n4\n")
	prompts.output = &bytes.Buffer{}
	cmd := &AddCmd{command: &command{prompter: prompts}}
	require.NoError(t, cmd.addOptionalData(item, &model.Vault{}))
	groups, err := item.CustomFields()
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, "API", groups[0].Credential.Label)
	require.Empty(t, groups[0].Credential.Fields)
	require.Equal(t, []string{"development"}, item.Tags)
}

func TestSectionRemovalConfirmsAndMovesFieldsWithoutDeletingThem(t *testing.T) {
	item, err := model.NewNote("Secure note", "content")
	require.NoError(t, err)
	require.NoError(t, item.AppendCustomFields(cxf.CustomFields{Type: cxf.CredentialTypeCustomFields, Label: "API", Fields: []cxf.EditableField{{ID: stringPointer("ZmllbGQx"), FieldType: cxf.FieldTypeString, Label: "Token", Value: "kept"}}}))
	prompts := testInteractivePrompter(t, "3\n1\ny\n")
	prompts.output = &bytes.Buffer{}
	cmd := &EditCmd{command: &command{prompter: prompts, errOut: &bytes.Buffer{}}}
	require.NoError(t, cmd.manageSections(item))
	groups, err := item.CustomFields()
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Empty(t, groups[0].Credential.Label)
	require.Equal(t, "kept", groups[0].Credential.Fields[0].Value)
	require.Equal(t, "ZmllbGQx", *groups[0].Credential.Fields[0].ID)
}

func stringPointer(value string) *string { return &value }
