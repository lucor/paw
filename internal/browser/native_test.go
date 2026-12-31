// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package browser

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestNativeMessageRoundTrip checks native-endian framing and UTF-8 byte lengths.
func TestNativeMessageRoundTrip(t *testing.T) {
	var stream bytes.Buffer
	payload := []byte(`{"title":"café 🐾"}`)
	require.NoError(t, WriteNativeMessage(&stream, payload))
	require.Equal(t, uint32(len(payload)), binary.NativeEndian.Uint32(stream.Bytes()[:4]))
	decoded, err := ReadNativeMessage(&stream)
	require.NoError(t, err)
	require.Equal(t, payload, decoded)
	require.ErrorIs(t, func() error { _, err := ReadNativeMessage(&stream); return err }(), io.EOF)
}

// TestNativeMessageSequentialAndFragmentedReads checks repeated frames over short reads.
func TestNativeMessageSequentialAndFragmentedReads(t *testing.T) {
	var stream bytes.Buffer
	require.NoError(t, WriteNativeMessage(&stream, []byte(`{"action":"session.authorize","params":{}}`)))
	require.NoError(t, WriteNativeMessage(&stream, []byte(`{"action":"login.search","params":{}}`)))
	reader := &fragmentReader{
		reader:   &stream,
		fragment: 2,
	}
	first, err := ReadNativeMessage(reader)
	require.NoError(t, err)
	require.Contains(t, string(first), "session.authorize")
	second, err := ReadNativeMessage(reader)
	require.NoError(t, err)
	require.Contains(t, string(second), "login.search")
}

// TestNativeMessageRejectsInvalidAndIncompleteFrames checks frame validation before use.
func TestNativeMessageRejectsInvalidAndIncompleteFrames(t *testing.T) {
	tests := []struct {
		name string
		data []byte
		want error
	}{
		{
			name: "zero length",
			data: nativeHeader(0),
			want: ErrInvalidNativeMessage,
		},
		{
			name: "oversized request",
			data: nativeHeader(MaxRequestSize + 1),
			want: ErrInvalidNativeMessage,
		},
		{
			name: "short header",
			data: []byte{1, 0},
			want: io.ErrUnexpectedEOF,
		},
		{
			name: "short payload",
			data: append(nativeHeader(2), 'x'),
			want: io.ErrUnexpectedEOF,
		},
		{
			name: "header followed by EOF",
			data: nativeHeader(2),
			want: io.ErrUnexpectedEOF,
		},
		{
			name: "invalid UTF-8",
			data: append(nativeHeader(1), 0xff),
			want: ErrInvalidNativeMessage,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := ReadNativeMessage(bytes.NewReader(testCase.data))
			require.ErrorIs(t, err, testCase.want)
		})
	}
}

// TestWriteNativeMessageRejectsInvalidAndOversizedPayloads checks response size limits.
func TestWriteNativeMessageRejectsInvalidAndOversizedPayloads(t *testing.T) {
	for _, payload := range [][]byte{
		nil,
		{0xff},
		bytes.Repeat([]byte("x"), MaxResponseSize+1),
	} {
		require.ErrorIs(t, WriteNativeMessage(io.Discard, payload), ErrInvalidNativeMessage)
	}
	writer := &failingWriter{err: errors.New("write failed")}
	require.ErrorIs(t, WriteNativeMessage(writer, []byte("{}")), writer.err)
	payloadWriter := &failingWriter{
		err:              writer.err,
		successfulWrites: 1,
	}
	require.ErrorIs(t, WriteNativeMessage(payloadWriter, []byte("{}")), writer.err)
	shortWriter := &failingWriter{}
	require.ErrorIs(t, WriteNativeMessage(shortWriter, []byte("{}")), io.ErrShortWrite)
}

// nativeHeader encodes a Native Messaging frame length for tests.
func nativeHeader(length uint32) []byte {
	var header [4]byte
	binary.NativeEndian.PutUint32(header[:], length)
	return header[:]
}

// fragmentReader limits each read to exercise io.ReadFull behavior.
type fragmentReader struct {
	reader   io.Reader
	fragment int
}

// Read returns at most the configured number of bytes.
func (r *fragmentReader) Read(data []byte) (int, error) {
	if len(data) > r.fragment {
		data = data[:r.fragment]
	}
	return r.reader.Read(data)
}

// failingWriter returns successful writes before its configured error or short write.
type failingWriter struct {
	err              error
	successfulWrites int
}

// Write follows the test configuration for successful and failing writes.
func (w *failingWriter) Write(data []byte) (int, error) {
	if w.successfulWrites > 0 {
		w.successfulWrites--
		return len(data), nil
	}
	if w.err != nil {
		return 0, w.err
	}
	return 0, nil
}
