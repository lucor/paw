// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"crypto"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.lucor.dev/cxf"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/sshkey"
)

// ValidateSSHKeyComment checks that a comment can safely appear on one line.
func ValidateSSHKeyComment(comment string) error {
	if !utf8.ValidString(comment) {
		return fmt.Errorf("invalid SSH key comment")
	}
	for _, r := range comment {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return fmt.Errorf("invalid SSH key comment")
		}
	}
	return nil
}

// ParseSSHKey decodes an SSH private key for the agent operations.
func ParseSSHKey(credential cxf.SSHKey) (crypto.PrivateKey, ssh.PublicKey, error) {
	der, err := base64.RawURLEncoding.DecodeString(credential.PrivateKey)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid SSH private key")
	}
	key, err := sshkey.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid SSH private key")
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		return nil, nil, fmt.Errorf("unsupported SSH private key")
	}
	return key, signer.PublicKey(), nil
}

// FormatSSHKey decodes an SSH key and derives its OpenSSH display values.
func FormatSSHKey(credential cxf.SSHKey) (string, string, string, error) {
	key, publicKey, err := ParseSSHKey(credential)
	if err != nil {
		return "", "", "", err
	}
	private, err := ssh.MarshalPrivateKey(key, credential.KeyComment)
	if err != nil {
		return "", "", "", fmt.Errorf("cannot encode SSH private key")
	}
	public := string(ssh.MarshalAuthorizedKey(publicKey))
	if credential.KeyComment != "" && ValidateSSHKeyComment(credential.KeyComment) == nil {
		public = strings.TrimSuffix(public, "\n") + " " + credential.KeyComment + "\n"
	}
	return string(pem.EncodeToMemory(private)), public, ssh.FingerprintSHA256(publicKey), nil
}
