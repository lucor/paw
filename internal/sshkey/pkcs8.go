// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package sshkey

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"

	"golang.org/x/crypto/ssh"
)

// RFC 10073, Sections 4.2 and 6.
const compositePrivateKeySize = 64

var oidMLDSA44Ed25519 = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 6, 39}

type privateKeyInfo struct {
	Version    int
	Algorithm  pkix.AlgorithmIdentifier
	PrivateKey []byte
	// encoding/asn1 otherwise ignores extra elements inside a SEQUENCE.
	Extra asn1.RawValue `asn1:"optional"`
}

// MarshalPKCS8PrivateKey encodes a private key as PKCS #8 DER.
// It adds RFC 10073 support for ssh-mldsa44-ed25519 and delegates other key types
// to crypto/x509, following the extension pattern of filippo.io/mldsa/x509.
func MarshalPKCS8PrivateKey(key any) ([]byte, error) {
	composite, ok := key.(*ssh.CompositePrivateKey)
	if !ok {
		return x509.MarshalPKCS8PrivateKey(key)
	}
	if composite == nil || composite.Algorithm() != ssh.KeyAlgoMLDSA44Ed25519 {
		return nil, errors.New("unsupported composite SSH private key")
	}
	return asn1.Marshal(privateKeyInfo{
		Algorithm: pkix.AlgorithmIdentifier{
			Algorithm: oidMLDSA44Ed25519,
		},
		PrivateKey: composite.Bytes(),
	})
}

// ParsePKCS8PrivateKey decodes an unencrypted PKCS #8 DER private key.
// For ssh-mldsa44-ed25519 it accepts only version 0 with absent algorithm
// parameters and rejects optional attributes and embedded public keys.
// Other key types follow crypto/x509 parsing rules.
func ParsePKCS8PrivateKey(der []byte) (any, error) {
	var info privateKeyInfo
	rest, err := asn1.Unmarshal(der, &info)
	if err != nil || !info.Algorithm.Algorithm.Equal(oidMLDSA44Ed25519) {
		return x509.ParsePKCS8PrivateKey(der)
	}
	if len(rest) != 0 || len(info.Extra.FullBytes) != 0 {
		return nil, errors.New("unexpected data in composite PKCS #8 private key")
	}
	if info.Version != 0 {
		return nil, errors.New("invalid composite PKCS #8 version")
	}
	if len(info.Algorithm.Parameters.FullBytes) != 0 {
		return nil, errors.New("unexpected composite PKCS #8 algorithm parameters")
	}
	if len(info.PrivateKey) != compositePrivateKeySize {
		return nil, errors.New("invalid composite PKCS #8 private key length")
	}
	key, err := ssh.NewCompositePrivateKey(ssh.KeyAlgoMLDSA44Ed25519, info.PrivateKey)
	if err != nil {
		return nil, err
	}
	return key, nil
}
