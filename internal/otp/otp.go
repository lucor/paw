// SPDX-FileCopyrightText: 2021-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

// Package otp generates one-time password values using the HOTP and TOTP
// algorithms defined in RFC 4226 and RFC 6238.
package otp

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	DefaultInterval = 30
	DefaultDigits   = 6
	MinDigits       = 5
	MaxDigits       = 10
	t0              = 0 // t0 is the Unix time to start counting time steps (default value is 0)
)

// TOTPFromBase32 generates a TOTP (Time-Based One-Time Password) value as
// defined into the RFC6238 from a base32 encoded secret
func TOTPFromBase32(h func() hash.Hash, decodedKey string, t time.Time, interval int, digits int) (string, error) {
	secret, err := DecodeBase32Secret(decodedKey)
	if err != nil {
		return "", err
	}
	return TOTP(h, secret, t, interval, digits)
}

// DecodeBase32Secret decodes a Base32 authenticator secret, accepting lowercase characters and omitted padding.
func DecodeBase32Secret(secret string) ([]byte, error) {
	for len(secret)%8 != 0 {
		secret += "="
	}
	return base32.StdEncoding.DecodeString(strings.ToUpper(secret))
}

// TOTP generates a TOTP (Time-Based One-Time Password) value as defined into the RFC6238
// Note: if the hash function is nil, defaults to SHA1
// Reference: https://datatracker.ietf.org/doc/html/rfc6238
func TOTP(h func() hash.Hash, key []byte, t time.Time, interval int, digits int) (string, error) {
	if interval < 1 {
		return "", errors.New("interval value must be greater than 0. RFC suggests as default 30")
	}

	count := numTimeSteps(t, interval, t0)
	return HOTP(h, key, count, digits)
}

// numTimeSteps the number of time steps between the initial counter time T0 and the current Unix time
func numTimeSteps(t time.Time, interval int, t0 int64) uint64 {
	return uint64(math.Floor(float64(t.Unix()-t0) / float64(interval)))
}

// HOTP generates an HOTP (HMAC-Based One-Time Password) value as defined into the RFC4226
// Note: if the hash function is nil, defaults to SHA1
// Reference: https://datatracker.ietf.org/doc/html/rfc4226
func HOTP(h func() hash.Hash, key []byte, count uint64, digits int) (string, error) {
	if digits < MinDigits || digits > MaxDigits {
		return "", fmt.Errorf("digits must be between %d and %d", MinDigits, MaxDigits)
	}

	// Generate the hash
	hash := hmacGenerator(h, key, count)

	// Generate a 4-byte string
	// offset is the lower 4 bits of the last byte
	offset := hash[len(hash)-1] & 0xf

	// the dynamic binary code is the value of the 4 bytes starting at byte "offset"
	dbc := hash[offset : offset+4]

	// masks the most significant bit of dbc to avoid confusion about signed vs.
	// unsigned modulo computations.
	dbc[0] = dbc[0] & 0x7f

	// dynamic binary code as a 31-bit, unsigned, big-endian integer
	code := binary.BigEndian.Uint32(dbc)

	modulus := uint64(1)
	for range digits {
		modulus *= 10
	}
	otp := uint64(code) % modulus

	// value is the string representation of otp
	value := strconv.FormatUint(otp, 10)
	for digits-len(value) != 0 {
		// otp len must be equal to digits, if shorter prepend 0
		value = "0" + value
	}
	return value, nil
}

// hmacGenerator generates the HMAC for the key and count using the specified algorithm.
// Note: the key and count are hashed high-order byte first, see rfc4226#section-5.2
func hmacGenerator(h func() hash.Hash, key []byte, count uint64) []byte {
	if h == nil {
		h = sha1.New
	}
	mac := hmac.New(h, key)
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, count)
	mac.Write(buf)
	return mac.Sum(nil)
}
