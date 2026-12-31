// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package devicename

import (
	"go/build"
	"slices"
	"strings"
	"testing"
)

// TestIOSDeviceNameSelection guards against invoking macOS scutil on iOS.
func TestIOSDeviceNameSelection(t *testing.T) {
	ctx := build.Default
	ctx.GOOS = "ios"
	ctx.GOARCH = "arm64"
	pkg, err := ctx.ImportDir(".", 0)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(pkg.GoFiles, "name_darwin.go") || !slices.Contains(pkg.GoFiles, "name_other.go") {
		t.Fatalf("unexpected iOS device name sources: %v", pkg.GoFiles)
	}
}

func TestNames(t *testing.T) {
	for _, tc := range []struct {
		name string
		want string
	}{
		{
			name: " Pixel 5 \n",
			want: "Pixel 5",
		},
		{
			name: " LOCALHOST ",
			want: "",
		},
		{
			name: "localhost.localdomain",
			want: "",
		},
		{
			name: " \t",
			want: "",
		},
	} {
		if got := normalizedHostname(tc.name); got != tc.want {
			t.Errorf("normalizedHostname(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
	for _, value := range []string{"", " ", "LOCALHOST", strings.Repeat("a", 201)} {
		if Validate(value) == nil {
			t.Errorf("Validate(%q) succeeded", value)
		}
	}
	if err := Validate("Pixel 5"); err != nil {
		t.Fatal(err)
	}
}
