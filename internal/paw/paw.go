// SPDX-FileCopyrightText: 2021-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

// Package paw provides shared helpers for keys, URLs, passwords, and TOTP.
package paw

import (
	json "encoding/json/v2"
	"fmt"
	"io"
	"runtime/debug"
	"strconv"
	"strings"

	"filippo.io/age"
	"filippo.io/age/armor"
)

const (
	ID            = "dev.lucor.paw"
	ServicePrefix = "paw/"
	// ScryptWorkFactorMin is the minimum supported age scrypt work factor.
	ScryptWorkFactorMin = 18
	// ScryptWorkFactorDefault is Paw's default age scrypt work factor.
	ScryptWorkFactorDefault = 18
	// ScryptWorkFactorMax is the maximum supported age scrypt work factor.
	ScryptWorkFactorMax = 22
	// UserAgentFaviconDownloader is the UserAgent user by the favicon downloader
	UserAgentFaviconDownloader = "Paw/1.0 (+https://paw.pm/paw-favicon-downloader)"
)

// ValidateScryptWorkFactor reports whether workFactor is within Paw's supported range.
func ValidateScryptWorkFactor(workFactor int) error {
	if workFactor < ScryptWorkFactorMin || workFactor > ScryptWorkFactorMax {
		return fmt.Errorf("scrypt work factor must be between %d and %d", ScryptWorkFactorMin, ScryptWorkFactorMax)
	}
	return nil
}

// NewScryptRecipient creates an age scrypt recipient with a validated work factor.
func NewScryptRecipient(password string, workFactor int) (*age.ScryptRecipient, error) {
	if err := ValidateScryptWorkFactor(workFactor); err != nil {
		return nil, err
	}
	recipient, err := age.NewScryptRecipient(password)
	if err != nil {
		return nil, err
	}
	recipient.SetWorkFactor(workFactor)
	return recipient, nil
}

// ReadScryptWorkFactor reads the scrypt work factor from an armored age file header.
// The extracted value is unauthenticated metadata and must not be trusted as proof
// that the header is valid or decryptable.
func ReadScryptWorkFactor(r io.Reader) (int, error) {
	header, err := age.ExtractHeader(armor.NewReader(r))
	if err != nil {
		return 0, fmt.Errorf("read age header: %w", err)
	}
	var stanzaLine string
	stanzaCount := 0
	for _, line := range strings.Split(string(header), "\n") {
		if strings.HasPrefix(line, "-> ") {
			stanzaCount++
			stanzaLine = line
		}
	}
	if stanzaCount != 1 {
		return 0, fmt.Errorf("expected one age recipient stanza, found %d", stanzaCount)
	}
	args := strings.Fields(strings.TrimPrefix(stanzaLine, "-> "))
	if len(args) != 3 || args[0] != "scrypt" {
		return 0, fmt.Errorf("invalid scrypt recipient stanza")
	}
	workFactor, err := strconv.Atoi(args[2])
	if err != nil || workFactor < 1 || workFactor > ScryptWorkFactorMax || strconv.Itoa(workFactor) != args[2] {
		return 0, fmt.Errorf("invalid scrypt work factor")
	}
	return workFactor, nil
}

var (
	// BuildVersion allow to set the version at link time
	BuildVersion string
)

type Key struct {
	ageIdentity age.Identity
}

// GenerateKey generates a hybrid age key for a Paw vault.
func GenerateKey() (*Key, error) {
	identity, err := age.GenerateHybridIdentity()
	if err != nil {
		return nil, fmt.Errorf("paw: generate key: %w", err)
	}
	return &Key{ageIdentity: identity}, nil
}

// MakeOneTimeKey generates a hybrid age key for encrypted temporary data.
func MakeOneTimeKey() (*Key, error) { return GenerateKey() }

// MakeKey generates a hybrid age secret key protected by the provided password.
func MakeKey(password string, w io.Writer) (key *Key, err error) {
	key, err = GenerateKey()
	if err != nil {
		return nil, err
	}
	if err := key.WriteWrapped(w, password); err != nil {
		return nil, fmt.Errorf("paw: protect key: %w", err)
	}
	return key, nil
}

// LoadKey decrypts a hybrid age identity from the reader using the provided password.
func LoadKey(password string, r io.Reader) (key *Key, err error) {
	return loadKey(password, r)
}

func loadKey(password string, r io.Reader) (key *Key, err error) {

	wrapErr := func(err error) error {
		return fmt.Errorf("paw: loadkey error: %w", err)
	}

	ageScryptIdentity, ierr := age.NewScryptIdentity(password)
	if ierr != nil {
		err = wrapErr(ierr)
		return
	}

	a := armor.NewReader(r)
	d, ierr := age.Decrypt(a, ageScryptIdentity)
	if ierr != nil {
		err = wrapErr(ierr)
		return
	}

	ageIdentities, ierr := age.ParseIdentities(d)
	if ierr != nil {
		err = wrapErr(ierr)
		return
	}

	if len(ageIdentities) != 1 {
		err = wrapErr(fmt.Errorf("only one identity per file is supported, found %d", len(ageIdentities)))
		return
	}
	switch identity := ageIdentities[0].(type) {
	case *age.HybridIdentity:
		return &Key{
			ageIdentity: identity,
		}, nil
	}
	return nil, wrapErr(fmt.Errorf("hybrid age identity required"))
}

// Decrypt decrypts the message
func (k *Key) Decrypt(src io.Reader) (io.Reader, error) {
	return age.Decrypt(src, k.ageIdentity)
}

// Encrypt a message
func (k *Key) Encrypt(dst io.Writer) (io.WriteCloser, error) {
	switch identity := k.ageIdentity.(type) {
	case *age.HybridIdentity:
		return age.Encrypt(dst, identity.Recipient())
	default:
		return nil, fmt.Errorf("unsupported age identity type")
	}
}

func (k *Key) MarshalJSON() ([]byte, error) {
	return json.Marshal(k.String(), json.Deterministic(true))
}

// UnmarshalJSON decodes the serialized Hybrid identity into the receiver.
func (k *Key) UnmarshalJSON(data []byte) error {
	var v string
	err := json.Unmarshal(data, &v)
	if err != nil {
		return err
	}
	key, err := ParseKey(v)
	if err != nil {
		return err
	}
	*k = *key
	return nil
}

// ParseKey recovers a Hybrid key from its serialized identity.
func ParseKey(value string) (*Key, error) {
	identity, err := age.ParseHybridIdentity(value)
	if err != nil {
		return nil, fmt.Errorf("invalid hybrid age identity: %w", err)
	}
	return &Key{ageIdentity: identity}, nil
}

// WriteWrapped protects the existing identity with a password without generating a new key.
func (k *Key) WriteWrapped(w io.Writer, password string) error {
	if password == "" {
		return fmt.Errorf("master password is required")
	}
	recipient, err := age.NewScryptRecipient(password)
	if err != nil {
		return err
	}
	return k.WriteEncrypted(w, recipient)
}

// WriteEncrypted serializes this key protected for the supplied age recipient.
func (k *Key) WriteEncrypted(w io.Writer, recipient age.Recipient) error {
	if k == nil || recipient == nil {
		return fmt.Errorf("key and recipient are required")
	}
	armored := armor.NewWriter(w)
	encrypted, err := age.Encrypt(armored, recipient)
	if err != nil {
		return err
	}
	if _, err = io.WriteString(encrypted, k.String()+"\n"); err != nil {
		return err
	}
	if err = encrypted.Close(); err != nil {
		return err
	}
	return armored.Close()
}

func (k *Key) String() string {
	switch identity := k.ageIdentity.(type) {
	case *age.HybridIdentity:
		return identity.String()
	default:
		return "unsupported age identity"
	}
}

// Version returns the Paw's version
func Version() string {
	if BuildVersion != "" {
		return BuildVersion
	}

	info, ok := debug.ReadBuildInfo()
	if ok {
		return info.Main.Version
	}
	return "(unknown)"
}

// ServiceVersion returns the Paw's service version
func ServiceVersion() string {
	return ServicePrefix + Version()
}
