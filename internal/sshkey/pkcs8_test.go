// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package sshkey_test

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/sshkey"
)

// RFC 10073 Appendix E, id-MLDSA44-Ed25519-SHA512 test vector.
const (
	rfcPrivateKey = "AdjfWRUtikTjmiXmd17xigBEsg5YwsQ0asN8J9FSF2xb6mwkVGF7+0hHnrixO3EamBFrc/fsrDD68d2bT6F9aA=="
	rfcPKCS8      = "MFECAQAwCgYIKwYBBQUHBicEQAHY31kVLYpE45ol5nde8YoARLIOWMLENGrDfCfRUhdsW+psJFRhe/tIR564sTtxGpgRa3P37Kww+vHdm0+hfWg="
	rfcPublicKey  = `FlplaQIgVuYEA04nN9VXyMWK4XDhRhnaGaWO6FqoCtiDr5rL89omEFSIf811X
xbbHpKBJzROqBqKfbPgsrMRZjBdHeRn5Oi4pK7bshdjBkXm7yCqPfMC50PkzKI5CFTsw
13ikA4UmJuBupSxXDzhEchHLCybpQPBdr++Tr4NKh0cEaDi9GFlDdzLsDP/1d9Dh1N57
rHOCPLi/7tjmqPYrCzFspEADbBkKBfwNgPRajzMl8FnQB8qQfMzK5tiO6jKEb+fd0C5U
hwOYe4NXLazpqGtsV82Z0IC1DrQvHXNvePyHT/hOASYQQKM7D8MUSs954UFZPYFqvQrh
1JyRl+87cFioQGOjfn3tt2uhYpMqzyRyeaywjwq8tyJC4ZAGuTTfDqXr76QdvTB4lKX4
2llgyIIdBwc4DBjugWYEiVR/PxGmzwyIBSM9PgXPAW+ijfEkyqayX0cPQRFaqi6JKxhg
0iWADGTssEK8ofZwz4N711co7LRNSqfcRFb+QT9v3aAQS/VZsxyTybLHLpACDsq9qDCc
tewHEKZpVazOFRkTZlTIsp/YBd9avMTFWIgaxRjnuKiaLpMek0Hlx9BdvSQM9b7zFlIM
Gw11HBBtg/R22UfK+x2zNqSZeS3ZN6fylfum2YAm7IrNzn4car8g64DfQ6AMZHePK4eq
l5d5n8iShRAFTRg8jGv6pkaQBM1OaPcWMba1eDicN5pyCaYgwrhYy2yVN3uTOF4/Z1px
Z8XQ3Dx6zkA79f4P7dNhjGdYnlBH1wAnwTdGeP4epk3aF3jR/JJjRx0MxevLEYKN3DrS
E580KWTmGEMM9UQcPz9sJ/+VgNkgRKGRXhw001q8vAzEhriL8mFnZhBaCNvGTbckPTH4
ri3qWHbiDpztzjqKg7/bmZflQ7N7y3eX8wWSZ0g0Yh9KDJqwsIc7maoD20LxQRCr2dQZ
J8mNOjsr+NonCDPBA4usp9i16WU1bBwRb81p+K6MWrax+wG+m2eBn/n/tkXBYYy1r0fB
fiTizFQY6bna0HSzXqHkwwmDYc20ZGo77JE4bBlagKFQ12W74bSe7HwP28DxtvWKW56I
s6lMuqZVkg8GQMW4Iz3hX9SKBe6/tw06PegPDbp/RfFAxzq9vcb5FU9kshMdnvTAY6I7
OjgVGR8FXN4iZARzU5+BBQa4QblkxDUyiPLSjSSAX3oKkWmu9S9LxmrhsHgd2KOqbZL1
9EoZrx+eQyseaLjDuF569Da6V133Nqej46CPTZNp6ojwNSAjPY2ai1D0hZ8GQpTaeTRR
iVcFUps4UHRCsUbBSTC5RJLVoGqj0eORAhib4xp7DGlKf7s1j88ZH1OgOw/rIbFMsyKS
QsKKmI22Bo3FW2iVL/SoPGOKDupMQJvolkieVqK0DjUxsfDLf/VpkrM6fH3FIiw6Dz7v
Sz3CfUIQ0gDfQi/w08WWCP706VHeDwX1rscAvn2Cc6/q3TbP9bMYoEvS04p5LPGeHtvX
/PVyfv9JNqAbrRVmtuTAd1rQhiPNHK5JH5feweblxNOsluNH5iJ2tH70R/3LcbL6jiHS
9DfoxzHPnX3arWpVF1ZZ4aZivePAOX8B9J7zbxdhhdU1eUNFt+sEuGyA6VsTsHf8fZeX
pbPwy1OBRMmNiJ3wG+VQC7guTMjnhs7kljuWlhZ1MlsnGroX7y51x2l78r3ntwiXkpyf
pOBiDezTHPu8kYMNkLaZWeo4bygR04SD75GmjwkYGAXKSvL2XMqT8iCO8wQRrKneIeBg
mQKojolj5EQlQIYptCzHjq0kVVout5a`
)

func TestCompositePKCS8RFC10073(t *testing.T) {
	raw, err := base64.StdEncoding.DecodeString(rfcPrivateKey)
	require.NoError(t, err)
	der, err := base64.StdEncoding.DecodeString(rfcPKCS8)
	require.NoError(t, err)
	public, err := base64.StdEncoding.DecodeString(rfcPublicKey)
	require.NoError(t, err)

	key, err := ssh.NewCompositePrivateKey(ssh.KeyAlgoMLDSA44Ed25519, raw)
	require.NoError(t, err)
	encoded, err := sshkey.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	require.Equal(t, der, encoded)

	decoded, err := sshkey.ParsePKCS8PrivateKey(der)
	require.NoError(t, err)
	composite, ok := decoded.(*ssh.CompositePrivateKey)
	require.True(t, ok, "unexpected decoded key type %T", decoded)
	require.Equal(t, ssh.KeyAlgoMLDSA44Ed25519, composite.Algorithm())
	require.Equal(t, raw, composite.Bytes())
	sshPublic, err := ssh.NewPublicKey(composite.Public())
	require.NoError(t, err)
	require.Equal(t, ssh.Marshal(struct {
		Algorithm string
		Key       []byte
	}{
		Algorithm: ssh.KeyAlgoMLDSA44Ed25519,
		Key:       public,
	}), sshPublic.Marshal())
}

func TestCompositePKCS8RoundTrip(t *testing.T) {
	key, err := ssh.GenerateCompositeKey(ssh.KeyAlgoMLDSA44Ed25519)
	require.NoError(t, err)
	der, err := sshkey.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	again, err := sshkey.MarshalPKCS8PrivateKey(key)
	require.NoError(t, err)
	require.True(t, bytes.Equal(der, again), "composite PKCS #8 encoding changed")
	decoded, err := sshkey.ParsePKCS8PrivateKey(der)
	require.NoError(t, err)
	require.True(t, key.Equal(decoded), "decoded composite key differs from the original")
}

func TestCompositePKCS8RejectsInvalidDER(t *testing.T) {
	der, err := base64.StdEncoding.DecodeString(rfcPKCS8)
	require.NoError(t, err)
	// The RFC vector uses single-byte DER lengths. Adjust the enclosing
	// lengths where needed so each case isolates the condition under test.
	cases := []struct {
		name string
		der  []byte
	}{
		{
			name: "truncated DER",
			der:  der[:len(der)-1],
		},
		{
			name: "trailing data after sequence",
			der:  slices.Concat(der, []byte{0x00}),
		},
		{
			name: "invalid version",
			der:  slices.Replace(slices.Clone(der), 4, 5, byte(0x02)),
		},
		{
			name: "nonminimal integer",
			der:  append([]byte{0x30, 0x52, 0x02, 0x02, 0x00, 0x00}, der[5:]...),
		},
		{
			name: "null parameters",
			der:  slices.Concat([]byte{0x30, 0x53}, der[2:6], []byte{0x0c}, der[7:17], []byte{0x05, 0x00}, der[17:]),
		},
		{
			name: "short key",
			der:  slices.Concat([]byte{0x30, 0x50}, der[2:18], []byte{0x3f}, der[19:len(der)-1]),
		},
		{
			name: "long key",
			der:  slices.Concat([]byte{0x30, 0x52}, der[2:18], []byte{0x41}, der[19:], []byte{0x00}),
		},
		{
			name: "attributes",
			der:  slices.Concat([]byte{0x30, 0x53}, der[2:], []byte{0xa0, 0x00}),
		},
		{
			name: "unexpected sequence field",
			der:  slices.Concat([]byte{0x30, 0x53}, der[2:], []byte{0x05, 0x00}),
		},
		{
			name: "embedded public key",
			der:  slices.Concat([]byte{0x30, 0x55}, der[2:], []byte{0x81, 0x02, 0x00, 0xff}),
		},
		{
			name: "unsupported composite OID",
			der:  slices.Replace(slices.Clone(der), 16, 17, byte(0x30)),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key, err := sshkey.ParsePKCS8PrivateKey(tc.der)
			require.Error(t, err)
			require.Nil(t, key)
		})
	}
}

func TestCompositePKCS8RejectsInvalidKey(t *testing.T) {
	for _, key := range []*ssh.CompositePrivateKey{nil, new(ssh.CompositePrivateKey)} {
		der, err := sshkey.MarshalPKCS8PrivateKey(key)
		require.Error(t, err)
		require.Nil(t, der)
	}
}

func TestPKCS8StandardKeyCompatibility(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	_, ed25519Key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	ecdsaKey, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	require.NoError(t, err)

	keys := map[string]interface{ Equal(crypto.PrivateKey) bool }{
		"RSA":         rsaKey,
		"Ed25519":     ed25519Key,
		"ECDSA P-384": ecdsaKey,
	}
	for name, key := range keys {
		t.Run(name, func(t *testing.T) {
			wantDER, err := x509.MarshalPKCS8PrivateKey(key)
			require.NoError(t, err)
			der, err := sshkey.MarshalPKCS8PrivateKey(key)
			require.NoError(t, err)
			require.True(t, bytes.Equal(wantDER, der), "PKCS #8 encoding differs from crypto/x509")

			decoded, err := sshkey.ParsePKCS8PrivateKey(wantDER)
			require.NoError(t, err)
			require.True(t, key.Equal(decoded), "decoded key differs from the original")
		})
	}
}
