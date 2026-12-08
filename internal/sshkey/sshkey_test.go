// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package sshkey_test

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/sshkey"
	"go.lucor.dev/paw/internal/test"
)

func TestOpenSSHPrivateKeyImport(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	_, ed25519Key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	compositeKey, _ := test.NewCompositeSSHKey(t)
	for _, tc := range []struct {
		algorithm string
		private   crypto.Signer
		pemType   string
	}{
		{
			algorithm: ssh.KeyAlgoRSA,
			private:   rsaKey,
			pemType:   "RSA PRIVATE KEY",
		},
		{
			algorithm: ssh.KeyAlgoED25519,
			private:   ed25519Key,
			pemType:   "OPENSSH PRIVATE KEY",
		},
		{
			algorithm: ssh.KeyAlgoMLDSA44Ed25519,
			private:   compositeKey,
			pemType:   "OPENSSH PRIVATE KEY",
		},
	} {
		t.Run(tc.algorithm, func(t *testing.T) {
			public, err := ssh.NewPublicKey(tc.private.Public())
			require.NoError(t, err)

			t.Run("unencrypted", func(t *testing.T) {
				block, err := ssh.MarshalPrivateKey(tc.private, "import test")
				require.NoError(t, err)
				key, err := sshkey.ParseKey(pem.EncodeToMemory(block))
				require.NoError(t, err)
				require.Equal(t, tc.algorithm, key.PublicKey().Type())
				require.Equal(t, ssh.MarshalAuthorizedKey(public), key.MarshalPublicKey())
				require.Equal(t, ssh.FingerprintSHA256(public), key.Fingerprint())

				serialized := key.MarshalPrivateKey()
				block, rest := pem.Decode(serialized)
				require.NotNil(t, block)
				require.Equal(t, tc.pemType, block.Type)
				require.Empty(t, rest)
				reloaded, err := sshkey.ParseKey(serialized)
				require.NoError(t, err)
				require.Equal(t, key.MarshalPublicKey(), reloaded.MarshalPublicKey())
				signer, err := ssh.NewSignerFromKey(reloaded.PrivateKey())
				require.NoError(t, err)
				message := []byte("SSH private key round trip")
				signature, err := signer.Sign(rand.Reader, message)
				require.NoError(t, err)
				require.NoError(t, public.Verify(message, signature))
			})

			t.Run("passphrase protected", func(t *testing.T) {
				passphrase := []byte("import passphrase")
				block, err := ssh.MarshalPrivateKeyWithPassphrase(tc.private, "import test", passphrase)
				require.NoError(t, err)
				private := pem.EncodeToMemory(block)

				_, err = sshkey.ParseKey(private)
				var missing *ssh.PassphraseMissingError
				require.ErrorAs(t, err, &missing)
				require.Equal(t, public.Marshal(), missing.PublicKey.Marshal())
				_, err = sshkey.ParseKeyWithPassphrase(private, []byte("wrong passphrase"))
				require.ErrorIs(t, err, x509.IncorrectPasswordError)

				key, err := sshkey.ParseKeyWithPassphrase(private, passphrase)
				require.NoError(t, err)
				require.Equal(t, tc.algorithm, key.PublicKey().Type())
				require.Equal(t, ssh.MarshalAuthorizedKey(public), key.MarshalPublicKey())
				require.Equal(t, ssh.FingerprintSHA256(public), key.Fingerprint())
			})
		})
	}
}

func TestOpenSSHPrivateKeyImportRejectsECDSAP384(t *testing.T) {
	private, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	require.NoError(t, err)
	block, err := ssh.MarshalPrivateKey(private, "")
	require.NoError(t, err)
	_, err = sshkey.ParseKey(pem.EncodeToMemory(block))
	require.ErrorContains(t, err, "unsupported type")

	passphrase := []byte("import passphrase")
	block, err = ssh.MarshalPrivateKeyWithPassphrase(private, "", passphrase)
	require.NoError(t, err)
	_, err = sshkey.ParseKeyWithPassphrase(pem.EncodeToMemory(block), passphrase)
	require.ErrorContains(t, err, "unsupported type")
}
