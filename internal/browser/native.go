// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package browser

import (
	"encoding/binary"
	"errors"
	"io"
	"unicode/utf8"
)

// ErrInvalidNativeMessage reports an invalid Native Messaging frame.
var ErrInvalidNativeMessage = errors.New("invalid native messaging frame")

// ReadNativeMessage reads one UTF-8 request frame within the protocol size limit.
func ReadNativeMessage(reader io.Reader) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil {
		return nil, err
	}

	// NativeEndian matches the browser framing format. The length comes from
	// stdin, so check the protocol limit before using it as an allocation size.
	length := binary.NativeEndian.Uint32(header[:])
	if length == 0 || length > MaxRequestSize {
		return nil, ErrInvalidNativeMessage
	}
	payload := make([]byte, int(length))
	if _, err := io.ReadFull(reader, payload); err != nil {
		if err == io.EOF {
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
	if !utf8.Valid(payload) {
		return nil, ErrInvalidNativeMessage
	}
	return payload, nil
}

// WriteNativeMessage writes one UTF-8 response frame within the protocol size
// limit. It matches the browser protocol's response limit.
func WriteNativeMessage(writer io.Writer, payload []byte) error {
	if len(payload) == 0 || len(payload) > MaxResponseSize || !utf8.Valid(payload) {
		return ErrInvalidNativeMessage
	}
	var header [4]byte
	binary.NativeEndian.PutUint32(header[:], uint32(len(payload)))
	written, err := writer.Write(header[:])
	if err != nil {
		return err
	}
	if written != len(header) {
		return io.ErrShortWrite
	}
	written, err = writer.Write(payload)
	if err != nil {
		return err
	}
	if written != len(payload) {
		return io.ErrShortWrite
	}
	return nil
}
