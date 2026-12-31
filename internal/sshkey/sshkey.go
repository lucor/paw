// SPDX-FileCopyrightText: 2022-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

// Package sshkey generates, parses, and represents SSH keys.
package sshkey

import (
	"crypto"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"

	"golang.org/x/crypto/ssh"
)

// GenerateKey generates an ML-DSA-44/Ed25519 SSH key.
func GenerateKey() (sshkey, error) {
	privateKey, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	if err != nil {
		return sshkey{}, fmt.Errorf("could not generate ML-DSA-44/Ed25519 key: %w", err)
	}
	return newSSHKeyFromPrivateKey(privateKey)
}

// ParseKey parses an unencrypted RSA, Ed25519, or ML-DSA-44/Ed25519 SSH key.
func ParseKey(b []byte) (sshkey, error) {
	k, err := ssh.ParseRawPrivateKey(b)
	if err != nil {
		return sshkey{}, err
	}
	return newSSHKeyFromPrivateKey(k)
}

// ParseKeyWithPassphrase parses a supported SSH key encrypted with a passphrase.
func ParseKeyWithPassphrase(b, passphrase []byte) (sshkey, error) {
	k, err := ssh.ParseRawPrivateKeyWithPassphrase(b, passphrase)
	if err != nil {
		return sshkey{}, err
	}
	return newSSHKeyFromPrivateKey(k)
}

func newSSHKeyFromPrivateKey(key interface{}) (sshkey, error) {
	switch v := key.(type) {
	case *ed25519.PrivateKey:
		return sshkey{privateKey: v, publicKey: v.Public()}, nil
	case *rsa.PrivateKey:
		return sshkey{privateKey: v, publicKey: v.Public()}, nil
	case *ssh.CompositePrivateKey:
		if v != nil && v.Algorithm() == ssh.KeyAlgoMLDSA44Ed25519 {
			return sshkey{privateKey: v, publicKey: v.Public()}, nil
		}
	}
	return sshkey{}, fmt.Errorf("unsupported type %T", key)
}

type sshkey struct {
	privateKey crypto.PrivateKey
	publicKey  crypto.PublicKey
}

func (sk sshkey) PrivateKey() crypto.PrivateKey {
	return sk.privateKey
}

// MarshalPrivateKey returns the private key in PEM format.
func (sk sshkey) MarshalPrivateKey() []byte {
	if key, ok := sk.privateKey.(*rsa.PrivateKey); ok {
		return pem.EncodeToMemory(&pem.Block{
			Type:  "RSA PRIVATE KEY",
			Bytes: x509.MarshalPKCS1PrivateKey(key),
		})
	}
	pemBlock, err := ssh.MarshalPrivateKey(sk.privateKey, "")
	if err != nil {
		panic("could not marshal SSH private key: " + err.Error())
	}
	return pem.EncodeToMemory(pemBlock)
}

func (sk sshkey) PublicKey() ssh.PublicKey {
	sshPublicKey, err := ssh.NewPublicKey(sk.publicKey)
	if err != nil {
		panic("could not generate ssh public key from the crypto public key")
	}
	return sshPublicKey
}

func (sk sshkey) MarshalPublicKey() []byte {
	return ssh.MarshalAuthorizedKey(sk.PublicKey())
}

func (sk sshkey) Fingerprint() string {
	return ssh.FingerprintSHA256(sk.PublicKey())
}
