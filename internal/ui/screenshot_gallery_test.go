// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package ui

import (
	"os"
	"path/filepath"
	"testing"

	"go.lucor.dev/paw/internal/test"
)

func TestGenerateScreenshotGalleryCreatesLightAndDarkGalleries(t *testing.T) {
	outputDir := test.TempDir(t)

	if err := GenerateScreenshotGallery(outputDir); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"restore-review-collision-light.png", "restore-review-collision-dark.png"} {
		if _, err := os.Stat(filepath.Join(outputDir, name)); err != nil {
			t.Fatalf("expected screenshot %q: %v", name, err)
		}
	}
}
