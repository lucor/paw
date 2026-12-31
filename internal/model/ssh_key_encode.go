// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"crypto"
	"crypto/ed25519"
	"encoding/base64"
	"fmt"

	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/sshkey"
)

// EncodeSSHKey stores a private key in CXF's PKCS #8 representation.
func EncodeSSHKey(private crypto.PrivateKey, keyType, comment string) (cxf.SSHKey, error) {
	if key, ok := private.(*ed25519.PrivateKey); ok {
		private = *key
	}
	der, err := sshkey.MarshalPKCS8PrivateKey(private)
	if err != nil {
		return cxf.SSHKey{}, fmt.Errorf("cannot encode SSH private key")
	}
	return cxf.SSHKey{Type: cxf.CredentialTypeSSHKey, KeyType: keyType, KeyComment: comment, PrivateKey: base64.RawURLEncoding.EncodeToString(der)}, nil
}
