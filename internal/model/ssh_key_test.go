// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	json "encoding/json/v2"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/paw"
)

// TestNewSSHKeyBuildsCredentials checks SSH and passphrase credentials.
func TestNewSSHKeyBuildsCredentials(t *testing.T) {
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	privateDER, err := x509.MarshalPKCS8PrivateKey(privateKey)
	require.NoError(t, err)
	for _, mode := range []paw.PasswordMode{paw.CustomPassword, paw.RandomPassword, paw.PassphrasePassword, paw.PinPassword} {
		t.Run(mode.String(), func(t *testing.T) {
			settings := PasswordSettings{Mode: mode, Length: 16, Format: paw.RandomPasswordDefaultFormat}
			item, err := NewSSHKey("Deploy key", cxf.SSHKey{
				Type: cxf.CredentialTypeSSHKey, KeyType: "ssh-ed25519",
				PrivateKey: base64.RawURLEncoding.EncodeToString(privateDER), KeyComment: "deploy@example",
			}, "secret passphrase", settings)
			require.NoError(t, err)
			require.Equal(t, SSHKeyItemType, item.Metadata.Type)
			require.Len(t, item.Credentials, 2)

			var key cxf.SSHKey
			require.NoError(t, json.Unmarshal(item.Credentials[0], &key))
			require.Equal(t, "ssh-ed25519", key.KeyType)
			require.Equal(t, "deploy@example", key.KeyComment)
			var passphrase cxf.BasicAuth
			require.NoError(t, json.Unmarshal(item.Credentials[1], &passphrase))
			require.Nil(t, passphrase.Username)
			require.Equal(t, "secret passphrase", passphrase.Password.Value)
			var extension passwordExtension
			require.NoError(t, json.Unmarshal(passphrase.Password.Extensions[0], &extension))
			require.Equal(t, settings, extension.PasswordSettings)
		})
	}
}

// TestNewSSHKeyRejectsInvalidData checks invalid keys and modes fail safely.
func TestNewSSHKeyRejectsInvalidData(t *testing.T) {
	invalidComment := validTestSSHKey(t)
	invalidComment.KeyComment = string([]byte{0xff})
	item, err := NewSSHKey("Key", invalidComment, "", PasswordSettings{Mode: paw.CustomPassword})
	require.Error(t, err)
	require.Nil(t, item)

	for _, test := range []struct {
		name string
		key  cxf.SSHKey
		mode paw.PasswordMode
	}{
		{name: "invalid key", key: cxf.SSHKey{Type: cxf.CredentialTypeSSHKey, KeyType: "ssh-ed25519", PrivateKey: "bad"}},
		{name: "unsupported mode", key: validTestSSHKey(t), mode: paw.PasswordMode(4)},
	} {
		t.Run(test.name, func(t *testing.T) {
			item, err := NewSSHKey("Key", test.key, "do-not-report", PasswordSettings{Mode: test.mode})
			require.Error(t, err)
			require.Nil(t, item)
			require.NotContains(t, err.Error(), "do-not-report")
		})
	}
}

func TestNewSSHKeyValidatesComments(t *testing.T) {
	for _, test := range []struct {
		name    string
		comment string
		wantErr bool
	}{
		{name: "empty"},
		{name: "unicode", comment: "部署 鍵 🔑"},
		{name: "invalid UTF-8", comment: string([]byte{0xff}), wantErr: true},
		{name: "tab", comment: "bad\tcomment", wantErr: true},
		{name: "newline", comment: "bad\ncomment", wantErr: true},
		{name: "control character", comment: "bad\x00comment", wantErr: true},
		{name: "delete control", comment: "bad\x7fcomment", wantErr: true},
		{name: "C1 control", comment: "bad\u0085comment", wantErr: true},
		{name: "line separator", comment: "bad\u2028comment", wantErr: true},
		{name: "paragraph separator", comment: "bad\u2029comment", wantErr: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			credential := validTestSSHKey(t)
			credential.KeyComment = test.comment
			item, err := NewSSHKey("", credential, "", PasswordSettings{Mode: paw.CustomPassword})
			if test.wantErr {
				require.Error(t, err)
				require.Nil(t, item)
				return
			}
			require.NoError(t, err)
			require.Empty(t, item.Title, "blank temporary item titles remain valid")
			stored, err := item.SSHKey()
			require.NoError(t, err)
			require.Equal(t, test.comment, stored.KeyComment)
		})
	}
}

func TestSSHKeyCommentChangedUsesPublicIdentityAndAgentPreference(t *testing.T) {
	credential := validTestSSHKey(t)
	credential.KeyComment = "old"
	previous, err := NewSSHKey("old title", credential, "one", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	previous.Metadata.AddToAgent = true
	credential.KeyComment = "  新しい 🔑  "
	updated, err := NewSSHKey("new title", credential, "two", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	updated.Metadata.AddToAgent = true

	publicKey, comment, err := SSHKeyCommentChanged(previous, updated)
	require.NoError(t, err)
	require.NotNil(t, publicKey)
	require.Equal(t, "  新しい 🔑  ", comment)

	updated.Metadata.AddToAgent = false
	publicKey, comment, err = SSHKeyCommentChanged(previous, updated)
	require.NoError(t, err)
	require.Nil(t, publicKey)
	require.Empty(t, comment)

	unchangedCredential := validTestSSHKey(t)
	unchangedCredential.KeyComment = "old"
	unchangedComment, err := NewSSHKey("different title", unchangedCredential, "different passphrase", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	unchangedComment.Metadata.AddToAgent = true
	publicKey, comment, err = SSHKeyCommentChanged(previous, unchangedComment)
	require.NoError(t, err, "unchanged comments do not require key parsing")
	require.Nil(t, publicKey)
	require.Empty(t, comment)
}

// validTestSSHKey returns a synthetic CXF SSH credential.
func validTestSSHKey(t *testing.T) cxf.SSHKey {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	der, err := x509.MarshalPKCS8PrivateKey(privateKey)
	require.NoError(t, err)
	return cxf.SSHKey{Type: cxf.CredentialTypeSSHKey, KeyType: "ssh-ed25519", PrivateKey: base64.RawURLEncoding.EncodeToString(der)}
}

func TestCompositeSSHKeyCXFRoundTrip(t *testing.T) {
	key, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	require.NoError(t, err)
	wantPublic, err := ssh.NewPublicKey(key.Public())
	require.NoError(t, err)

	const comment = "deploy@example"
	credential, err := EncodeSSHKey(key, ssh.KeyAlgoMLDSA44Ed25519, comment)
	require.NoError(t, err)
	require.NoError(t, credential.Validate())
	require.Equal(t, cxf.CredentialTypeSSHKey, credential.Type)
	require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, credential.KeyType)
	require.Equal(t, comment, credential.KeyComment)
	_, err = base64.RawURLEncoding.Strict().DecodeString(credential.PrivateKey)
	require.NoError(t, err)

	encoded, err := json.Marshal(credential)
	require.NoError(t, err)
	var stored cxf.SSHKey
	require.NoError(t, json.Unmarshal(encoded, &stored))
	require.Equal(t, comment, stored.KeyComment)

	decoded, public, err := ParseSSHKey(stored)
	require.NoError(t, err)
	require.True(t, key.Equal(decoded), "CXF private key differs from the original")
	require.Equal(t, wantPublic.Marshal(), public.Marshal())

	privatePEM, authorizedKey, fingerprint, err := FormatSSHKey(stored)
	require.NoError(t, err)
	parsed, parsedComment, _, rest, err := ssh.ParseAuthorizedKey([]byte(authorizedKey))
	require.NoError(t, err)
	require.Equal(t, wantPublic.Marshal(), parsed.Marshal())
	require.Equal(t, comment, parsedComment)
	require.Empty(t, rest)
	require.Equal(t, ssh.FingerprintSHA256(wantPublic), fingerprint)
	openSSHKey, err := ssh.ParseRawPrivateKey([]byte(privatePEM))
	require.NoError(t, err)
	require.True(t, key.Equal(openSSHKey), "OpenSSH private key differs from the original")
}

func TestSSHKeyCommentFormatting(t *testing.T) {
	key := validTestSSHKey(t)
	private, _, fingerprint, err := FormatSSHKey(key)
	require.NoError(t, err)
	wantKey, err := ssh.ParseRawPrivateKey([]byte(private))
	require.NoError(t, err)
	for _, comment := range []string{"", "deploy@example", "部署 鍵", "bad\nline", "bad\u2028line", string([]byte{0xff})} {
		key.KeyComment = comment
		original := key
		gotPrivate, public, gotFingerprint, err := FormatSSHKey(key)
		require.NoError(t, err)
		require.Equal(t, original, key)
		require.Equal(t, 1, strings.Count(public, "\n"))
		require.True(t, strings.HasSuffix(public, "\n"))
		_, gotComment, _, rest, err := ssh.ParseAuthorizedKey([]byte(public))
		require.NoError(t, err)
		if ValidateSSHKeyComment(comment) != nil {
			require.Empty(t, gotComment)
		} else {
			require.Equal(t, comment, gotComment)
		}
		require.Empty(t, rest)
		require.Equal(t, fingerprint, gotFingerprint)
		parsedPrivate, err := ssh.ParseRawPrivateKey([]byte(gotPrivate))
		require.NoError(t, err)
		require.Equal(t, wantKey, parsedPrivate)
	}
	key.KeyComment = "  deployment !  "
	_, public, _, err := FormatSSHKey(key)
	require.NoError(t, err)
	require.True(t, strings.HasSuffix(public, "   deployment !  \n"))
}

func TestValidateSSHKeyComment(t *testing.T) {
	for _, comment := range []string{"", "  punctuation !@#  ", "部署\u00a0鍵", strings.Repeat("a", 10000)} {
		require.NoError(t, ValidateSSHKeyComment(comment))
	}
	for _, comment := range []string{"a\tb", "a\nb", "a\rb", "a\x00b", "a\x7fb", "a\u0085b", "a\u2028b", "a\u2029b", string([]byte{0xff})} {
		err := ValidateSSHKeyComment(comment)
		require.Error(t, err)
		require.NotContains(t, err.Error(), comment)
	}
}
