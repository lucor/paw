// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package sshkey_test

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/fips140"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/sshkey"
	"go.lucor.dev/paw/internal/test"
)

func TestGenerateKey(t *testing.T) {
	key, err := sshkey.GenerateKey()
	if fips140.Version() == "v1.0.0" {
		require.ErrorIs(t, err, errors.ErrUnsupported)
		require.Nil(t, key.PrivateKey())
		return
	}
	require.NoError(t, err)
	private, ok := key.PrivateKey().(*ssh.CompositePrivateKey)
	require.True(t, ok)
	require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, private.Algorithm())
	public := key.PublicKey()
	require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, public.Type())
	derivedPublic, err := ssh.NewPublicKey(private.Public())
	require.NoError(t, err)
	require.Equal(t, derivedPublic.Marshal(), public.Marshal())
	require.Equal(t, ssh.FingerprintSHA256(derivedPublic), key.Fingerprint())

	reloaded, err := sshkey.ParseKey(key.MarshalPrivateKey())
	require.NoError(t, err)
	require.True(t, private.Equal(reloaded.PrivateKey()))
	require.Equal(t, key.MarshalPublicKey(), reloaded.MarshalPublicKey())
	signer, err := ssh.NewSignerFromKey(reloaded.PrivateKey())
	require.NoError(t, err)
	message := []byte("generated SSH key round trip")
	signature, err := signer.Sign(rand.Reader, message)
	require.NoError(t, err)
	require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, signature.Format)
	require.NoError(t, public.Verify(message, signature))
}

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
