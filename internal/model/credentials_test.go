// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/paw"
	"golang.org/x/crypto/ssh"
)

// TestNewTOTP verifies that each authenticator starts with independent defaults.
func TestNewTOTP(t *testing.T) {
	first := NewTOTP()
	second := NewTOTP()
	first.Secret = "OBQXO"
	first.Digits++

	require.Equal(t, cxf.TOTP{
		Type:      cxf.CredentialTypeTOTP,
		Algorithm: strings.ToLower(string(paw.TOTPHashDefault)),
		Digits:    paw.TOTPDigitsDefault,
		Period:    paw.TOTPIntervalDefault,
	}, second)
	require.NotEqual(t, first, second)
}

func TestValidateTOTP(t *testing.T) {
	for _, tt := range []struct {
		algorithm string
		hashSize  int
	}{
		{
			algorithm: "sha1",
			hashSize:  20,
		},
		{
			algorithm: "sha256",
			hashSize:  32,
		},
		{
			algorithm: "sha512",
			hashSize:  64,
		},
	} {
		t.Run(tt.algorithm, func(t *testing.T) {
			credential := cxf.TOTP{
				Secret:    "obqxo",
				Period:    75,
				Digits:    6,
				Algorithm: tt.algorithm,
			}
			hasher, key, err := ValidateTOTP(credential)
			require.NoError(t, err)
			require.Equal(t, []byte("paw"), key)
			require.Equal(t, tt.hashSize, hasher().Size())
			require.Equal(t, uint16(75), UsableTOTPPeriod(credential))
		})
	}

	for _, tt := range []struct {
		secret    string
		period    uint16
		digits    uint16
		algorithm string
		wantError string
	}{
		{
			period:    30,
			digits:    6,
			algorithm: "sha1",
			wantError: "secret is empty",
		},
		{
			secret:    "!!!!!!!!",
			period:    30,
			digits:    6,
			algorithm: "sha1",
			wantError: "illegal base32 data at input byte 0",
		},
		{
			secret:    "obqxo",
			digits:    6,
			algorithm: "sha1",
			wantError: "period must be greater than zero",
		},
		{
			secret:    "obqxo",
			period:    30,
			digits:    4,
			algorithm: "sha1",
			wantError: "digit count must be between 5 and 10",
		},
		{
			secret:    "obqxo",
			period:    30,
			digits:    6,
			algorithm: "SHA1",
			wantError: `unsupported algorithm "SHA1"`,
		},
		{
			secret:    "obqxo",
			period:    30,
			digits:    6,
			algorithm: "Sha256",
			wantError: `unsupported algorithm "Sha256"`,
		},
		{
			secret:    "obqxo",
			period:    30,
			digits:    6,
			algorithm: "md5",
			wantError: `unsupported algorithm "md5"`,
		},
	} {
		t.Run(tt.wantError, func(t *testing.T) {
			credential := cxf.TOTP{
				Secret:    tt.secret,
				Period:    tt.period,
				Digits:    tt.digits,
				Algorithm: tt.algorithm,
			}
			hasher, key, err := ValidateTOTP(credential)
			require.EqualError(t, err, tt.wantError)
			require.Nil(t, hasher)
			require.Nil(t, key)
			require.Zero(t, UsableTOTPPeriod(credential))
		})
	}
}

func TestUpdateOptionalEditableField(t *testing.T) {
	previous := &cxf.EditableField{
		ID:        ptr("aGVsbG8"),
		FieldType: "opaque-field-type",
		Value:     "before",
		Label:     "Account",
		Extensions: []jsontext.Value{
			jsontext.Value(`{"name":"example.test/field","data":{"keep":true}}`),
		},
	}
	emptyPrevious := &cxf.EditableField{
		ID:        ptr("ZW1wdHk"),
		FieldType: "opaque-empty",
		Value:     "",
		Label:     "Empty account",
	}

	tests := []struct {
		name      string
		value     string
		previous  *cxf.EditableField
		fieldType string
		want      *cxf.EditableField
		wantSame  bool
	}{
		{name: "absent empty", value: "", fieldType: cxf.FieldTypeString},
		{name: "absent nonempty", value: "new", fieldType: cxf.FieldTypeString, want: &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "new"}},
		{name: "unchanged", value: "before", previous: previous, fieldType: cxf.FieldTypeString, want: previous, wantSame: true},
		{name: "changed", value: "after", previous: previous, fieldType: cxf.FieldTypeString, want: &cxf.EditableField{ID: ptr("aGVsbG8"), FieldType: "opaque-field-type", Value: "after", Label: "Account", Extensions: previous.Extensions}},
		{name: "cleared", value: "", previous: previous, fieldType: cxf.FieldTypeString},
		{name: "unchanged empty", value: "", previous: emptyPrevious, fieldType: cxf.FieldTypeString, want: emptyPrevious, wantSame: true},
		{name: "exact content", value: "  new\nvalue\t", fieldType: cxf.FieldTypeDate, want: &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "  new\nvalue\t"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var before cxf.EditableField
			if test.previous != nil {
				before = *test.previous
			}
			got := UpdateOptionalEditableField(test.value, test.previous, test.fieldType)
			require.Equal(t, test.want, got)
			if test.wantSame {
				require.Same(t, test.previous, got)
			}
			if test.previous != nil {
				require.Equal(t, before, *test.previous, "the previous field must not be mutated")
			}
		})
	}
}

func TestUpdateEditableField(t *testing.T) {
	previous := &cxf.EditableField{
		ID:        ptr("aGVsbG8"),
		FieldType: "opaque-field-type",
		Value:     "before",
		Label:     "Account",
		Extensions: []jsontext.Value{
			jsontext.Value(`{"name":"example.test/field","data":{"keep":true}}`),
		},
	}
	emptyPrevious := &cxf.EditableField{FieldType: "opaque-empty", Value: ""}
	tests := []struct {
		name      string
		value     string
		previous  *cxf.EditableField
		fieldType string
		want      *cxf.EditableField
		wantSame  bool
	}{
		{name: "absent empty", value: "", fieldType: cxf.FieldTypeString, want: &cxf.EditableField{FieldType: cxf.FieldTypeString}},
		{name: "absent nonempty", value: "new", fieldType: cxf.FieldTypeString, want: &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "new"}},
		{name: "unchanged", value: "before", previous: previous, fieldType: cxf.FieldTypeString, want: previous, wantSame: true},
		{name: "changed", value: "after", previous: previous, fieldType: cxf.FieldTypeString, want: &cxf.EditableField{ID: ptr("aGVsbG8"), FieldType: "opaque-field-type", Value: "after", Label: "Account", Extensions: previous.Extensions}},
		{name: "cleared", value: "", previous: previous, fieldType: cxf.FieldTypeString, want: &cxf.EditableField{ID: ptr("aGVsbG8"), FieldType: "opaque-field-type", Label: "Account", Extensions: previous.Extensions}},
		{name: "unchanged empty", value: "", previous: emptyPrevious, fieldType: cxf.FieldTypeString, want: emptyPrevious, wantSame: true},
		{name: "exact supplied string", value: "  new\nvalue\t", fieldType: cxf.FieldTypeDate, want: &cxf.EditableField{FieldType: cxf.FieldTypeDate, Value: "  new\nvalue\t"}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var before cxf.EditableField
			if test.previous != nil {
				before = *test.previous
			}
			got := UpdateEditableField(test.value, test.previous, test.fieldType)
			require.NotNil(t, got)
			require.Equal(t, test.want, got)
			if test.wantSame {
				require.Same(t, test.previous, got)
			}
			if test.previous != nil {
				require.Equal(t, before, *test.previous, "the previous field must not be mutated")
			}
		})
	}
}

func TestCredentialAccessAndUpdates(t *testing.T) {
	item, err := NewLogin("Example", "alice", "saved", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	note := cxf.Note{Type: cxf.CredentialTypeNote, Content: cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "original"}}
	require.NoError(t, item.SetNote(-1, note))
	firstNote := append(jsontext.Value(nil), item.Credentials[1]...)
	require.NoError(t, item.SetNote(-1, cxf.Note{Type: cxf.CredentialTypeNote, Content: cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "second"}}))
	decoded, err := DecodeCredentials(item.Credentials)
	require.NoError(t, err)
	require.Equal(t, 0, decoded.BasicAuthIndex)
	require.Equal(t, 1, decoded.NoteIndex)
	require.Equal(t, "original", decoded.Note.Content.Value)
	auth, index, err := item.BasicAuth()
	require.NoError(t, err)
	auth.Password.Value = "updated"
	require.NoError(t, item.SetBasicAuth(index, auth))
	require.Equal(t, firstNote, item.Credentials[1])
	require.Len(t, item.Credentials, 3)
	note, index, err = item.Note()
	require.NoError(t, err)
	require.Equal(t, "original", note.Content.Value)
	require.Equal(t, 1, index)
	before, err := json.Marshal(item.Credentials, json.Deterministic(true))
	require.NoError(t, err)
	require.Error(t, item.SetBasicAuth(5, auth))
	require.Error(t, item.SetNote(-2, note))
	after, err := json.Marshal(item.Credentials, json.Deterministic(true))
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestBasicAuthAndNoteRejectInvalidUpdates(t *testing.T) {
	item, err := NewLogin("Example", "alice", "saved", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	note := cxf.Note{
		Type: cxf.CredentialTypeNote,
		Content: cxf.EditableField{
			FieldType: cxf.FieldTypeString,
			Value:     "note",
		},
	}
	require.NoError(t, item.SetNote(-1, note))
	auth, _, err := item.BasicAuth()
	require.NoError(t, err)
	before, err := json.Marshal(item.Credentials, json.Deterministic(true))
	require.NoError(t, err)

	require.ErrorContains(t, item.SetBasicAuth(1, auth), "not basic-auth")
	require.ErrorContains(t, item.SetNote(0, note), "not a note")
	require.Error(t, item.SetBasicAuth(-1, cxf.BasicAuth{}))
	require.Error(t, item.SetBasicAuth(0, cxf.BasicAuth{}))
	require.Error(t, item.SetNote(-1, cxf.Note{}))
	require.Error(t, item.SetNote(1, cxf.Note{}))
	invalidAuth := auth
	invalidAuth.Username = &cxf.EditableField{
		FieldType: cxf.FieldTypeBoolean,
		Value:     "invalid",
	}
	require.Error(t, item.SetBasicAuth(0, invalidAuth))
	invalidNote := note
	invalidNote.Content = cxf.EditableField{
		FieldType: cxf.FieldTypeBoolean,
		Value:     "invalid",
	}
	require.Error(t, item.SetNote(1, invalidNote))
	after, err := json.Marshal(item.Credentials, json.Deterministic(true))
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestBasicAuthUpdatePreservesUnknownCredentialAndFieldMembers(t *testing.T) {
	item, err := NewLogin("Example", "alice", "saved", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Credentials[0] = jsontext.Value(`{"type":"basic-auth","username":{"fieldType":"string","value":"alice","futureField":{"keep":true}},"password":{"fieldType":"concealed-string","value":"saved","futureField":{"keep":true}},"futureCredential":{"retain":true}}`)
	credential, index, err := item.BasicAuth()
	require.NoError(t, err)
	credential.Password.Value = "updated"
	require.NoError(t, item.SetBasicAuth(index, credential))
	var saved map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(item.Credentials[0], &saved))
	require.Contains(t, string(saved["futureCredential"]), `"retain":true`)
	require.Contains(t, string(saved["password"]), `"futureField":{"keep":true}`)
	require.Contains(t, string(saved["username"]), `"futureField":{"keep":true}`)
}

func TestTOTPUpdatePreservesUnknownCredentialMembers(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{
		jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha1","period":30,"digits":6,"issuer":"Example","username":"alice","futureCredential":{"keep":true}}`),
	}}
	decoded, err := DecodeCredentials(item.Credentials)
	require.NoError(t, err)
	decoded.TOTP.Digits = 8
	require.NoError(t, item.SetTOTP(decoded.TOTPIndex, *decoded.TOTP))
	var saved map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(item.Credentials[0], &saved))
	require.Contains(t, string(saved["futureCredential"]), `"keep":true`)
	require.Contains(t, string(saved["issuer"]), "Example")
	require.Contains(t, string(saved["username"]), "alice")
	require.Contains(t, string(saved["digits"]), "8")
}

func TestSetTOTPAppendUnchangedAndEquivalentSecret(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{jsontext.Value(`{"type":"note","content":"keep"}`)}}
	other := append(jsontext.Value(nil), item.Credentials[0]...)
	require.NoError(t, item.SetTOTP(-1, cxf.TOTP{
		Type: cxf.CredentialTypeTOTP, Secret: "JBSWY3DPEHPK3PXP", Algorithm: "sha1", Period: 30, Digits: 6,
	}))
	require.Len(t, item.Credentials, 2)
	require.Equal(t, other, item.Credentials[0])
	original := jsontext.Value(`{ "type" : "totp", "secret" : "mzxw6ytboi", "algorithm":"sha1", "period":30, "digits":6, "issuer":"Example", "username":"alice", "future":{"keep":true} }`)
	item.Credentials[1] = original
	require.NoError(t, item.SetTOTP(1, cxf.TOTP{
		Type: cxf.CredentialTypeTOTP, Secret: "MZXW6YTBOI======", Algorithm: "sha1", Period: 30, Digits: 6,
		Issuer: "Example", Username: "alice",
	}))
	require.Equal(t, original, item.Credentials[1], "equivalent key material and settings preserve exact JSON")
}

func TestSetTOTPReplacementDropsInheritedMetadata(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{
		jsontext.Value(`{"type":"note","content":"before"}`),
		jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha1","period":30,"digits":6,"issuer":"Old issuer","username":"old user","future":{"keep":true}}`),
		jsontext.Value(`{"type":"note","content":"after"}`),
	}}
	before := append(jsontext.Value(nil), item.Credentials[0]...)
	after := append(jsontext.Value(nil), item.Credentials[2]...)
	require.NoError(t, item.SetTOTP(1, cxf.TOTP{
		Type: cxf.CredentialTypeTOTP, Secret: "MZXW6YTBOI======", Algorithm: "sha512", Period: 47, Digits: 9,
		Issuer: "supplied issuer", Username: "supplied user",
	}))
	var saved map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(item.Credentials[1], &saved))
	require.NotContains(t, saved, "future")
	require.NotContains(t, saved, "issuer")
	require.NotContains(t, saved, "username")
	var replacement cxf.TOTP
	require.NoError(t, json.Unmarshal(item.Credentials[1], &replacement))
	require.Equal(t, "sha512", replacement.Algorithm)
	require.Equal(t, uint16(47), replacement.Period)
	require.Equal(t, uint16(9), replacement.Digits)
	require.Equal(t, before, item.Credentials[0])
	require.Equal(t, after, item.Credentials[2])
}

func TestSetTOTPRejectsInvalidPreviousSecret(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{
		jsontext.Value(`{"type":"totp","secret":"invalid!","algorithm":"sha1","period":30,"digits":6,"issuer":"Old issuer","username":"old user","future":{"keep":true}}`),
	}}
	before := append(jsontext.Value(nil), item.Credentials[0]...)
	err := item.SetTOTP(0, cxf.TOTP{
		Type: cxf.CredentialTypeTOTP, Secret: "JBSWY3DPEHPK3PXP", Algorithm: "sha256", Period: 40, Digits: 7,
	})
	require.EqualError(t, err, "cannot decode previous TOTP credential")
	require.Equal(t, before, item.Credentials[0])
}

func TestSetTOTPRejectsMalformedPreviousCredential(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{
		jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha1","period":"wrong","digits":6}`),
	}}
	before := append(jsontext.Value(nil), item.Credentials[0]...)
	replacement := cxf.TOTP{Type: cxf.CredentialTypeTOTP, Secret: "MZXW6YTBOI======", Algorithm: "sha256", Period: 40, Digits: 7}
	err := item.SetTOTP(0, replacement)
	require.EqualError(t, err, "cannot decode previous TOTP credential")
	require.Equal(t, before, item.Credentials[0])
}

func TestSetTOTPValidatesIndexAndCredential(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{jsontext.Value(`{"type":"note","content":"keep"}`)}}
	before := append(jsontext.Value(nil), item.Credentials[0]...)
	valid := cxf.TOTP{Type: cxf.CredentialTypeTOTP, Secret: "JBSWY3DPEHPK3PXP", Algorithm: "sha1", Period: 30, Digits: 6}
	require.ErrorContains(t, item.SetTOTP(-2, valid), "index out of range")
	require.ErrorContains(t, item.SetTOTP(1, valid), "index out of range")
	require.ErrorContains(t, item.SetTOTP(0, valid), "not TOTP")
	invalid := valid
	invalid.Secret = "invalid!"
	require.ErrorContains(t, item.SetTOTP(-1, invalid), "invalid TOTP credential")
	require.Equal(t, before, item.Credentials[0])
}

func TestNormalizeTOTPSecret(t *testing.T) {
	require.Equal(t, "JBSWY3DPEHPK3PXP", NormalizeTOTPSecret("jbsw \ty3dp\r\nehpk3pxp"))
	require.Equal(t, "JBSW0Y3DPEHPK3PXP!", NormalizeTOTPSecret("jbsw0y3dpehpk3pxp!"))
	credential := cxf.TOTP{Type: cxf.CredentialTypeTOTP, Secret: NormalizeTOTPSecret("JBSW0Y3DPEHPK3PXP!"), Algorithm: "sha1", Period: 30, Digits: 6}
	require.Error(t, credential.Validate(), "normalization must preserve invalid characters for validation")
}

func TestSSHKeyReplacementDoesNotInheritCredentialProperties(t *testing.T) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	credential, err := EncodeSSHKey(private, "ssh-ed25519", "updated")
	require.NoError(t, err)
	credential.KeyComment = "replacement 🔑"
	credential.CreationDate = &cxf.EditableField{
		FieldType: cxf.FieldTypeDate,
		Value:     "2026-01-02",
	}
	item := &Item{Credentials: []jsontext.Value{
		jsontext.Value(`{"type":"note","content":"before"}`),
		jsontext.Value(`{"type":"ssh-key","keyType":"ssh-ed25519","privateKey":"` + credential.PrivateKey + `","keyComment":"original","creationDate":{"fieldType":"date","value":"2020-01-01"},"expiryDate":{"fieldType":"date","value":"2030-01-01"},"keyGenerationSource":"old","futureCredential":{"keep":true}}`),
		jsontext.Value(`{"type":"note","content":"after"}`),
	}}
	before, after := item.Credentials[0], item.Credentials[2]
	require.NoError(t, item.ReplaceSSHKey(1, credential))
	var saved map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(item.Credentials[1], &saved))
	require.NotContains(t, saved, "futureCredential")
	require.NotContains(t, saved, "expiryDate")
	require.NotContains(t, saved, "keyGenerationSource")
	require.Contains(t, string(saved["keyComment"]), "replacement 🔑")
	require.Contains(t, string(saved["creationDate"]), "2026-01-02")
	require.Equal(t, before, item.Credentials[0])
	require.Equal(t, after, item.Credentials[2])
	require.EqualError(t, item.ReplaceSSHKey(3, credential), "credential index out of range")
	require.EqualError(t, item.ReplaceSSHKey(-2, credential), "credential index out of range")
	require.ErrorContains(t, item.ReplaceSSHKey(0, credential), "not an SSH key")
	require.ErrorContains(t, item.ReplaceSSHKey(1, cxf.SSHKey{}), "invalid SSH key credential")
	appended := &Item{}
	require.NoError(t, appended.ReplaceSSHKey(-1, credential))
	require.Len(t, appended.Credentials, 1)
}

func TestReplaceSSHKeyValidatesCommentsWithoutChangingItem(t *testing.T) {
	for _, test := range []struct {
		name    string
		comment string
	}{
		{name: "invalid UTF-8", comment: string([]byte{0xff})},
		{name: "tab", comment: "bad\tcomment"},
		{name: "newline", comment: "bad\ncomment"},
		{name: "NUL control", comment: "bad\x00comment"},
		{name: "delete control", comment: "bad\x7fcomment"},
		{name: "C1 control", comment: "bad\u0085comment"},
		{name: "line separator", comment: "bad\u2028comment"},
		{name: "paragraph separator", comment: "bad\u2029comment"},
	} {
		t.Run(test.name, func(t *testing.T) {
			item, err := NewSSHKey("Key", validTestSSHKey(t), "", PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			before := append([]jsontext.Value(nil), item.Credentials...)
			credential, err := item.SSHKey()
			require.NoError(t, err)
			credential.KeyComment = test.comment
			require.Error(t, item.ReplaceSSHKey(0, credential))
			require.Equal(t, before, item.Credentials)
		})
	}
}

func TestSetSSHKeyCommentPreservesCredential(t *testing.T) {
	item := &Item{Credentials: []jsontext.Value{
		jsontext.Value(`{"type":"note","content":"keep"}`),
		jsontext.Value(`{ "type":"ssh-key", "keyComment":"old", "privateKey":"key", "creationDate":{"value":"date","future":true}, "extensions":[{"x":1}], "future":{"nested":true} }`),
	}}
	original := append(jsontext.Value(nil), item.Credentials[1]...)
	require.NoError(t, item.SetSSHKeyComment(1, "old"))
	require.Equal(t, original, item.Credentials[1])
	for _, invalid := range []string{
		"bad\tline",
		"bad\nline",
		"bad\r",
		"bad\x00",
		"bad\x7f",
		"bad\u0085",
		"bad\u2028",
		"bad\u2029",
		string([]byte{0xff}),
	} {
		err := item.SetSSHKeyComment(1, invalid)
		require.Error(t, err)
		require.NotContains(t, err.Error(), invalid)
		require.Equal(t, original, item.Credentials[1])
	}
	require.Error(t, item.SetSSHKeyComment(-1, "x"))
	require.Error(t, item.SetSSHKeyComment(2, "x"))
	require.Error(t, item.SetSSHKeyComment(0, "x"))
	for _, comment := range []string{"new", "部署 key", ""} {
		require.NoError(t, item.SetSSHKeyComment(1, comment))
		var before, after map[string]jsontext.Value
		require.NoError(t, json.Unmarshal(original, &before))
		require.NoError(t, json.Unmarshal(item.Credentials[1], &after))
		var got string
		require.NoError(t, json.Unmarshal(after["keyComment"], &got))
		require.Equal(t, comment, got)
		delete(before, "keyComment")
		delete(after, "keyComment")
		require.Equal(t, before, after)
		require.Equal(t, jsontext.Value(`{"type":"note","content":"keep"}`), item.Credentials[0])
	}
	item.Credentials[1] = jsontext.Value(`{"type":"ssh-key","keyComment":"legacy\ncomment"}`)
	legacy := append(jsontext.Value(nil), item.Credentials[1]...)
	require.Error(t, item.SetSSHKeyComment(1, "legacy\ncomment"))
	require.Equal(t, legacy, item.Credentials[1])
	item.Credentials[1] = jsontext.Value(`{"type":"ssh-key","privateKey":"key"}`)
	require.NoError(t, item.SetSSHKeyComment(1, "first"))
	var saved map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(item.Credentials[1], &saved))
	require.JSONEq(t, `"first"`, string(saved["keyComment"]))
}

func TestCredentialMissingAndMalformed(t *testing.T) {
	item := &Item{}
	groups, err := item.CustomFields()
	require.NoError(t, err)
	require.Empty(t, groups)
	_, index, err := item.BasicAuth()
	require.NoError(t, err)
	require.Equal(t, -1, index)
	_, index, err = item.Note()
	require.NoError(t, err)
	require.Equal(t, -1, index)
	_, err = item.SSHKey()
	require.ErrorContains(t, err, "missing")
	_, err = DecodeCredentials([]jsontext.Value{jsontext.Value(`{`)})
	require.Error(t, err)
}

func TestCustomFieldsAccessAndMutationPreserveItemData(t *testing.T) {
	item, err := NewLogin("Example", "alice", "saved", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Subtitle = ptr("login subtitle")
	item.Scope = &cxf.CredentialScope{URLs: []string{"https://example.test"}, AndroidApps: []cxf.AndroidAppID{}}
	first := cxf.CustomFields{
		Type: cxf.CredentialTypeCustomFields,
		ID:   ptr("Z3JvdXAx"), Label: "Repeated",
		Fields: []cxf.EditableField{
			{ID: ptr("ZmllbGQx"), FieldType: cxf.FieldTypeConcealedString, Value: "secret", Label: "Token", Extensions: []jsontext.Value{jsontext.Value(`{"name":"example.test/field","data":1}`)}},
			{FieldType: "future-field", Value: "opaque", Extensions: []jsontext.Value{jsontext.Value(`{"name":"example.test/value"}`)}},
		},
		Extensions: []jsontext.Value{jsontext.Value(`{"name":"example.test/group","enabled":true}`)},
	}
	second := cxf.CustomFields{Type: cxf.CredentialTypeCustomFields, Fields: []cxf.EditableField{}}
	require.NoError(t, item.AppendCustomFields(first))
	item.Credentials[1] = jsontext.Value(`{"type":"custom-fields","id":"Z3JvdXAx","label":"Repeated","fields":[{"id":"ZmllbGQx","fieldType":"concealed-string","value":"secret","label":"Token","extensions":[{"name":"example.test/field","data":1}],"futureField":{"keep":true}},{"fieldType":"future-field","value":"opaque","extensions":[{"name":"example.test/value"}]}],"extensions":[{"name":"example.test/group","enabled":true}],"futureGroup":{"retain":{"x":1}}}`)
	unknown := jsontext.Value(`{"type":"future-credential","opaque":{"keep":true}}`)
	item.Credentials = append(item.Credentials, unknown)
	require.NoError(t, item.AppendCustomFields(second))
	groups, err := item.CustomFields()
	require.NoError(t, err)
	require.Len(t, groups, 2)
	require.Equal(t, 1, groups[0].Index)
	require.Equal(t, 3, groups[1].Index)
	require.Equal(t, "Repeated", groups[0].Credential.Label)
	require.Empty(t, groups[1].Credential.Label)
	require.Equal(t, first, groups[0].Credential)
	require.NoError(t, item.Validate())

	beforeUnrelated := append(jsontext.Value(nil), item.Credentials[0]...)
	replacement := first
	replacement.Label = "Updated"
	replacement.Fields = append([]cxf.EditableField(nil), first.Fields...)
	replacement.Fields[0].Value = "updated-secret"
	require.NoError(t, item.ReplaceCustomFields(groups[0].Index, replacement, []int{0, 1}))
	require.Equal(t, beforeUnrelated, item.Credentials[0])
	require.Equal(t, unknown, item.Credentials[2])
	var raw map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(item.Credentials[1], &raw))
	require.JSONEq(t, `{"retain":{"x":1}}`, string(raw["futureGroup"]))
	var rawFields []map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(raw["fields"], &rawFields))
	require.JSONEq(t, `{"keep":true}`, string(rawFields[0]["futureField"]))
	require.NoError(t, item.Validate())

	unchanged := append(jsontext.Value(nil), item.Credentials[1]...)
	groups, err = item.CustomFields()
	require.NoError(t, err)
	require.NoError(t, item.ReplaceCustomFields(groups[0].Index, groups[0].Credential, []int{0, 1}))
	require.Equal(t, unchanged, item.Credentials[1], "unchanged values retain their original JSON")
	require.NoError(t, item.RemoveCustomFields(groups[0].Index))
	require.Equal(t, unknown, item.Credentials[1])
	groups, err = item.CustomFields()
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, 2, groups[0].Index)
	require.NoError(t, item.Validate())

	encoded, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	var restored Item
	require.NoError(t, json.Unmarshal(encoded, &restored))
	require.Equal(t, item.Metadata.Type, restored.Metadata.Type)
	require.Equal(t, item.Title, restored.Title)
	require.Equal(t, item.Subtitle, restored.Subtitle)
	require.Equal(t, item.Scope, restored.Scope)
	require.Equal(t, item.Credentials, restored.Credentials)
}

func TestCustomFieldsOperationsValidateGroupsAndIndices(t *testing.T) {
	item, err := NewNote("Example", "body")
	require.NoError(t, err)
	valid := cxf.CustomFields{Type: cxf.CredentialTypeCustomFields, Fields: []cxf.EditableField{}}
	require.Error(t, item.AppendCustomFields(cxf.CustomFields{Type: cxf.CredentialTypeCustomFields}))
	require.NoError(t, item.AppendCustomFields(valid))
	require.Error(t, item.ReplaceCustomFields(0, valid, nil), "note credential is not a custom-fields group")
	require.Error(t, item.ReplaceCustomFields(4, valid, nil))
	require.Error(t, item.RemoveCustomFields(0))
	require.Error(t, item.RemoveCustomFields(4))
	groups, err := item.CustomFields()
	require.NoError(t, err)
	require.Len(t, groups, 1)
	require.Equal(t, 1, groups[0].Index)
	require.NoError(t, item.Validate())
}

func TestReplaceCustomFieldsPreservesUnknownPropertiesOfRemainingField(t *testing.T) {
	item, err := NewNote("Example", "body")
	require.NoError(t, err)
	item.Credentials = append(item.Credentials, jsontext.Value(`{"type":"custom-fields","fields":[{"id":"ZmllbGQx","fieldType":"string","value":"remove","future":{"owner":"removed"}},{"id":"ZmllbGQy","fieldType":"string","value":"keep","future":{"owner":"kept"}}]}`))

	groups, err := item.CustomFields()
	require.NoError(t, err)
	replacement := groups[0].Credential
	replacement.Fields = []cxf.EditableField{{ID: ptr("ZmllbGQy"), FieldType: cxf.FieldTypeString, Value: "updated"}}
	require.NoError(t, item.ReplaceCustomFields(groups[0].Index, replacement, []int{1}))

	var raw map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(item.Credentials[1], &raw))
	var fields []map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(raw["fields"], &fields))
	require.Len(t, fields, 1)
	require.JSONEq(t, `{"owner":"kept"}`, string(fields[0]["future"]))
}

func ptr(value string) *string { return &value }

func TestPasswordFieldPreservesOtherExtensions(t *testing.T) {
	previous := &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "original", Extensions: []jsontext.Value{
		jsontext.Value(`{"name":"example.org/field","value":"keep"}`),
		jsontext.Value(`{"name":"paw.pm/password","mode":0,"future":"keep"}`),
	}}
	settings := PasswordSettings{Mode: paw.RandomPassword, Length: 24, Format: paw.DigitsFormat}
	updated, err := PasswordField("replacement", settings, previous)
	require.NoError(t, err)
	require.Equal(t, settings, PasswordSettingsFromField(updated))
	require.Equal(t, previous.Extensions[0], updated.Extensions[0])
	require.Len(t, updated.Extensions, 2)
	var extension map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(updated.Extensions[1], &extension))
	require.JSONEq(t, `"keep"`, string(extension["future"]))
	require.Equal(t, "original", previous.Value)
	require.Equal(t, PasswordSettings{Mode: paw.CustomPassword}, PasswordSettingsFromField(nil))
	_, err = PasswordField("value", PasswordSettings{Mode: 99}, previous)
	require.Error(t, err)
	_, err = PasswordField("bad\xff", settings, previous)
	require.Error(t, err)
}

func TestSSHCredentialConversion(t *testing.T) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	for _, key := range []any{private, &private} {
		credential, err := EncodeSSHKey(key, "ssh-ed25519", "example")
		require.NoError(t, err)
		parsed, public, err := ParseSSHKey(credential)
		require.NoError(t, err)
		require.Equal(t, private, parsed)
		privateText, publicText, fingerprint, err := FormatSSHKey(credential)
		require.NoError(t, err)
		parsedPublic, comment, _, rest, err := ssh.ParseAuthorizedKey([]byte(publicText))
		require.NoError(t, err)
		require.Equal(t, public.Marshal(), parsedPublic.Marshal())
		require.Equal(t, "example", comment)
		require.Empty(t, rest)
		require.Equal(t, ssh.FingerprintSHA256(public), fingerprint)
		reparsed, err := ssh.ParseRawPrivateKey([]byte(privateText))
		require.NoError(t, err)
		require.Equal(t, private, *reparsed.(*ed25519.PrivateKey))
	}
	for _, value := range []string{"invalid!", "bm90LWRlcg"} {
		_, _, err := ParseSSHKey(cxf.SSHKey{PrivateKey: value})
		require.Error(t, err)
		require.NotContains(t, err.Error(), value)
	}
}

func TestMoveCustomFieldPreservesRawCXFProperties(t *testing.T) {
	item, err := NewLogin("Example", "alice", "saved", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Credentials = append(item.Credentials,
		jsontext.Value(`{"type":"custom-fields","label":"Source","fields":[{"fieldType":"string","value":"keep","label":"Name","futureField":{"retain":true}}],"futureGroup":{"source":true}}`),
		jsontext.Value(`{"type":"custom-fields","label":"Destination","fields":[],"futureGroup":{"destination":true}}`),
	)
	require.NoError(t, item.MoveCustomField(1, 0, "Destination"))
	require.Contains(t, string(item.Credentials[1]), `"futureGroup":{"source":true}`)
	require.Contains(t, string(item.Credentials[2]), `"futureGroup":{"destination":true}`)
	require.Contains(t, string(item.Credentials[2]), `"futureField":{"retain":true}`)
	groups, err := item.CustomFields()
	require.NoError(t, err)
	require.Len(t, groups[0].Credential.Fields, 0)
	require.Equal(t, "Destination", groups[1].Credential.Label)
	require.Equal(t, "keep", groups[1].Credential.Fields[0].Value)
}

func TestFindItemUsesTitleAndCategory(t *testing.T) {
	key, err := paw.MakeOneTimeKey()
	require.NoError(t, err)
	vault, err := NewVault(key, "Personal")
	require.NoError(t, err)
	login, err := NewLogin("Example", "alice", "saved", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	note, err := NewNote("Example", "text")
	require.NoError(t, err)
	for _, item := range []*Item{login, note} {
		summary, err := item.Summary()
		require.NoError(t, err)
		vault.Accounts[0].Items = append(vault.Accounts[0].Items, *summary)
	}
	found, err := vault.FindItem("Example", LoginItemType)
	require.NoError(t, err)
	require.Equal(t, login.ID, found.ID)
	_, err = vault.FindItem("Missing", LoginItemType)
	require.ErrorContains(t, err, "does not exist")
	vault.Accounts[0].Items = append(vault.Accounts[0].Items, *found)
	_, err = vault.FindItem("Example", LoginItemType)
	require.ErrorContains(t, err, "ambiguous")
	_, err = (&Vault{}).FindItem("Example", LoginItemType)
	require.Error(t, err)
}
