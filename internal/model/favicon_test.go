// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFaviconHasData(t *testing.T) {
	var missing *Favicon
	require.False(t, missing.HasData())
	require.False(t, NewFavicon("example.test", []byte{}, "png").HasData())
	require.True(t, NewFavicon("example.test", []byte("synthetic image data"), "png").HasData())
}
