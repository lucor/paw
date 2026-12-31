// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package main

import (
	"flag"
	"fmt"
	"os"

	"go.lucor.dev/paw/internal/ui"
)

func main() {
	outputDir := flag.String("output", "", "directory for generated PNG files")
	vault := flag.String("vault", "", "optional path for the synthetic .paw backup")
	flag.Parse()
	if err := run(*outputDir, *vault); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(outputDir, vault string) error {
	if err := ui.GenerateScreenshotGallery(outputDir); err != nil {
		return err
	}
	if vault == "" {
		return nil
	}
	const demoPassword = "paw-gallery"
	if err := ui.ExportGalleryVault(vault, demoPassword); err != nil {
		return err
	}
	fmt.Println("Demo backup password:", demoPassword)
	return nil
}
