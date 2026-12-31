// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	pinnedLucideVersion  = "1.54.0"
	requiredResvgVersion = "0.48.1"
	iconSize             = 64
	maximumSVGSize       = 1 << 20
	maximumLicenseSize   = 2 << 20
	lucideBaseURL        = "https://raw.githubusercontent.com/lucide-icons/lucide"
)

type colorVariant uint8

const (
	light colorVariant = 1 << iota
	dark
	active
	danger
	success
)

// icon describes the source and rendered variants of an interface icon.
type icon struct {
	name     string
	variants colorVariant
	custom   bool
	browser  bool
}

var icons = []icon{
	{
		name:     "archive",
		variants: light | dark,
		browser:  true,
	},
	{name: "archive-restore", variants: light | dark},
	{name: "arrow-left", variants: light | dark},
	{name: "binary", variants: light | dark},
	{
		name:     "briefcase-business",
		variants: light | dark,
		browser:  true,
	},
	{name: "bug", variants: light | dark},
	{name: "check", variants: light | dark},
	{name: "chevron-down", variants: light | dark},
	{name: "chevron-right", variants: light | dark},
	{name: "chevron-up", variants: light | dark},
	{name: "circle-check", variants: success},
	{name: "circle-plus", variants: light | dark | active},
	{name: "circle-x", variants: danger},
	{name: "cloud", variants: light | dark},
	{name: "code", variants: light | dark},
	{name: "code-xml", variants: light | dark},
	{name: "copy", variants: light | dark},
	{name: "copy-plus", variants: light | dark},
	{name: "credit-card", variants: light | dark},
	{name: "dices", variants: light | dark},
	{name: "download", variants: light | dark},
	{
		name:     "ellipsis-vertical",
		variants: light | dark,
		browser:  true,
	},
	{
		name:     "external-link",
		variants: light | dark,
		browser:  true,
	},
	{name: "eye", variants: light | dark},
	{name: "eye-off", variants: light | dark},
	{name: "file", variants: light | dark},
	{name: "file-input", variants: light | dark},
	{name: "file-key", variants: light | dark},
	{name: "file-output", variants: light | dark},
	{name: "file-text", variants: light | dark},
	{
		name:     "fingerprint-pattern",
		variants: light | dark,
	},
	{
		name:     "folder",
		variants: light | dark,
		browser:  true,
	},
	{name: "folder-open", variants: light | dark},
	{name: "form", variants: light | dark},
	{
		name:     "globe",
		variants: light | dark,
		browser:  true,
	},
	{name: "hash", variants: light | dark},
	{
		name:     "house",
		variants: light | dark,
		browser:  true,
	},
	{name: "image", variants: light | dark},
	{name: "info", variants: light | dark},
	{
		name:     "key-round",
		variants: light | dark,
		browser:  true,
	},
	{
		name:     "laptop",
		variants: light | dark,
		browser:  true,
	},
	{name: "link", variants: light | dark},
	{name: "list", variants: light | dark},
	{name: "list-plus", variants: light | dark},
	{name: "lock", variants: light | dark},
	{name: "lock-keyhole", variants: light | dark},
	{name: "lock-open", variants: light | dark},
	{name: "minus", variants: light | dark},
	{
		name:     "otp",
		variants: light | dark | active,
		custom:   true,
		browser:  true,
	},
	{name: "pencil", variants: light | dark},
	{name: "play", variants: light | dark},
	{
		name:     "plus",
		variants: light | dark,
		browser:  true,
	},
	{name: "qr-code", variants: light | dark},
	{name: "refresh-cw", variants: light | dark},
	{name: "rotate-ccw-key", variants: light | dark},
	{name: "scale", variants: light | dark},
	{name: "scroll-text", variants: light | dark},
	{name: "search", variants: light | dark},
	{name: "settings", variants: light | dark | active},
	{name: "settings-2", variants: light | dark},
	{
		name:     "shield",
		variants: light | dark,
		browser:  true,
	},
	{name: "shield-check", variants: light | dark},
	{name: "square-pen", variants: light | dark},
	{name: "sun-moon", variants: light | dark},
	{name: "tag", variants: light | dark},
	{name: "tag-plus", variants: light | dark},
	{name: "terminal", variants: light | dark},
	{name: "timer", variants: light | dark},
	{name: "trash", variants: light | dark | danger},
	{
		name:     "user",
		variants: light | dark,
		browser:  true,
	},
	{
		name:     "vault",
		variants: light | dark | active,
		browser:  true,
	},
	{name: "whole-word", variants: light | dark},
	{name: "wifi", variants: light | dark},
}

var variantOrder = []colorVariant{light, dark, active, danger, success}

type options struct {
	lucideVersion string
	resvgPath     string
	oxipngPath    string
	outputDir     string
	iconNames     []string
	help          bool
}

type toolRunner interface {
	output(context.Context, string, ...string) ([]byte, error)
}

type execToolRunner struct{}

func (execToolRunner) output(ctx context.Context, executable string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, executable, args...)
	output, err := command.CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if message != "" {
			return nil, fmt.Errorf("%s: %w: %s", executable, err, message)
		}
		return nil, fmt.Errorf("%s: %w", executable, err)
	}
	return output, nil
}

// generator renders icons from Lucide and the local artwork catalog.
type generator struct {
	repoRoot   string
	client     *http.Client
	baseURL    string
	toolRunner toolRunner
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// run resolves the icon catalog and generates the requested assets.
func run(args []string) error {
	options, err := parseOptions(args)
	if err != nil {
		return err
	}
	if options.help {
		printUsage(os.Stdout)
		return nil
	}
	selected, err := selectIcons(options.iconNames, options.lucideVersion)
	if err != nil {
		return err
	}
	repoRoot, err := findRepoRoot()
	if err != nil {
		return err
	}
	g := generator{
		repoRoot:   repoRoot,
		client:     &http.Client{Timeout: 15 * time.Second},
		baseURL:    lucideBaseURL,
		toolRunner: execToolRunner{},
	}
	return g.generate(context.Background(), options, selected)
}

func parseOptions(args []string) (options, error) {
	parsed := options{
		lucideVersion: pinnedLucideVersion,
		resvgPath:     "resvg",
		oxipngPath:    "oxipng",
	}
	for index := 0; index < len(args); index++ {
		argument := args[index]
		if argument == "--" {
			parsed.iconNames = append(parsed.iconNames, args[index+1:]...)
			break
		}
		if argument == "-h" || argument == "--help" {
			parsed.help = true
			continue
		}
		name, value, hasValue := strings.Cut(argument, "=")
		switch name {
		case "--version", "--resvg", "--oxipng", "--output-dir":
			if !hasValue {
				index++
				if index >= len(args) {
					return options{}, fmt.Errorf("%s requires a value", name)
				}
				value = args[index]
			}
			switch name {
			case "--version":
				parsed.lucideVersion = strings.TrimPrefix(value, "v")
			case "--resvg":
				parsed.resvgPath = value
			case "--oxipng":
				parsed.oxipngPath = value
			case "--output-dir":
				if value == "" {
					return options{}, errors.New("--output-dir requires a nonempty path")
				}
				parsed.outputDir = value
			}
		default:
			if strings.HasPrefix(argument, "-") {
				return options{}, fmt.Errorf("unknown option %s", argument)
			}
			parsed.iconNames = append(parsed.iconNames, argument)
		}
	}
	return parsed, nil
}

func selectIcons(names []string, lucideVersion string) ([]icon, error) {
	if len(names) == 0 {
		return append([]icon(nil), icons...), nil
	}
	if lucideVersion != pinnedLucideVersion {
		return nil, fmt.Errorf("selective generation requires Lucide %s", pinnedLucideVersion)
	}
	byName := make(map[string]icon, len(icons))
	for _, definition := range icons {
		byName[definition.name] = definition
	}
	selected := make([]icon, 0, len(names))
	seen := make(map[string]struct{}, len(names))
	for _, name := range names {
		definition, ok := byName[name]
		if !ok {
			return nil, fmt.Errorf("unknown icon %q", name)
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		selected = append(selected, definition)
	}
	return selected, nil
}

func (i icon) browserVariants() colorVariant {
	if !i.browser {
		return 0
	}
	return i.variants & (light | dark)
}

func variantsForIcon(definition icon) []colorVariant {
	variants := make([]colorVariant, 0, len(variantOrder))
	for _, variant := range variantOrder {
		if definition.variants&variant != 0 {
			variants = append(variants, variant)
		}
	}
	return variants
}

func colorForVariant(variant colorVariant) (string, error) {
	switch variant {
	case light:
		return "#565656", nil
	case dark:
		return "#F3F3F3", nil
	case active:
		return "#0B8FF3", nil
	case danger:
		return "#E5484D", nil
	case success:
		return "#22C55E", nil
	default:
		return "", fmt.Errorf("unknown color variant %d", variant)
	}
}

func printUsage(writer io.Writer) {
	fmt.Fprintln(writer, `Usage: generate-icons [OPTIONS] [ICON ...]

Generate all GUI and browser extension interface icons, or only the named icons.

Options:
	--version TAG       Lucide release (defaults to 1.54.0; selective mode requires it)
	--resvg PATH        resvg CLI path (must be version 0.48.1)
	--oxipng PATH       oxipng CLI path
	--output-dir PATH   write only the GUI layout under PATH
	-h, --help          show this help

Examples:
	mise run generate-icons
	mise run generate-icons -- globe
	mise run generate-icons -- globe terminal`)
}

func findRepoRoot() (string, error) {
	workingDir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("cannot get working directory: %w", err)
	}
	for directory := workingDir; ; directory = filepath.Dir(directory) {
		moduleFile := filepath.Join(directory, "go.mod")
		content, readErr := os.ReadFile(moduleFile)
		if readErr == nil && bytes.Contains(content, []byte("module go.lucor.dev/paw")) {
			return directory, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			break
		}
	}
	return "", errors.New("cannot find the Paw repository root")
}

// generate renders and validates the selected icons before installing their PNGs.
func (g generator) generate(ctx context.Context, options options, selected []icon) error {
	guiDir := options.outputDir
	browserPublic := ""
	if guiDir == "" {
		guiDir = filepath.Join(g.repoRoot, "internal", "ui", "assets", "icons")
		browserPublic = filepath.Join(g.repoRoot, "browser-extension", "public")
	} else if !filepath.IsAbs(guiDir) {
		guiDir = filepath.Join(g.repoRoot, guiDir)
	}
	if g.client == nil {
		g.client = &http.Client{Timeout: 15 * time.Second}
	}
	if g.baseURL == "" {
		g.baseURL = lucideBaseURL
	}
	if g.toolRunner == nil {
		g.toolRunner = execToolRunner{}
	}
	resvgVersion, err := g.toolRunner.output(ctx, options.resvgPath, "--version")
	if err != nil {
		return fmt.Errorf("cannot check resvg version: %w", err)
	}
	if strings.TrimSpace(string(resvgVersion)) != requiredResvgVersion {
		return fmt.Errorf("expected resvg %s, found %s", requiredResvgVersion, strings.TrimSpace(string(resvgVersion)))
	}
	oxipngOutput, err := g.toolRunner.output(ctx, options.oxipngPath, "--version")
	if err != nil {
		return fmt.Errorf("cannot check oxipng version: %w", err)
	}
	oxipngVersion := reportedOxipngVersion(string(oxipngOutput))

	temporaryDir, err := os.MkdirTemp("", "paw-icons-")
	if err != nil {
		return fmt.Errorf("cannot create temporary icon directory: %w", err)
	}
	defer os.RemoveAll(temporaryDir)
	if err := os.MkdirAll(filepath.Join(temporaryDir, "generated"), 0o755); err != nil {
		return fmt.Errorf("cannot create temporary output directory: %w", err)
	}

	var stagedFiles []stagedFile
	rendered := 0
	for _, definition := range selected {
		source, err := g.iconSource(ctx, options.lucideVersion, definition)
		if err != nil {
			return fmt.Errorf("cannot load icon %s: %w", definition.name, err)
		}
		if err := validateSVG(definition.name, source); err != nil {
			return err
		}
		for _, variant := range variantsForIcon(definition) {
			color, err := colorForVariant(variant)
			if err != nil {
				return err
			}
			colored := bytes.ReplaceAll(source, []byte("currentColor"), []byte(color))
			roundTrip := bytes.ReplaceAll(colored, []byte(color), []byte("currentColor"))
			if !bytes.Equal(source, roundTrip) {
				return fmt.Errorf("stroke replacement changed SVG geometry for %s", definition.name)
			}
			svgPath := filepath.Join(temporaryDir, definition.name+"-"+variant.String()+".svg")
			if err := os.WriteFile(svgPath, colored, 0o600); err != nil {
				return fmt.Errorf("cannot write temporary SVG for %s: %w", definition.name, err)
			}
			variantDir := filepath.Join(temporaryDir, "generated", variant.String())
			if err := os.MkdirAll(variantDir, 0o755); err != nil {
				return fmt.Errorf("cannot create temporary %s output directory: %w", variant.String(), err)
			}
			pngPath := filepath.Join(variantDir, definition.name+".png")
			_, err = g.toolRunner.output(ctx, options.resvgPath,
				"--width", fmt.Sprint(iconSize), "--height", fmt.Sprint(iconSize),
				"--shape-rendering", "geometricPrecision", svgPath, pngPath)
			if err != nil {
				return fmt.Errorf("cannot render %s icon: %w", definition.name, err)
			}
			_, err = g.toolRunner.output(ctx, options.oxipngPath,
				"--opt", "2", "--strip", "safe", "--nb", "--nc", "--quiet", pngPath)
			if err != nil {
				return fmt.Errorf("cannot optimize %s icon: %w", definition.name, err)
			}
			pngData, err := os.ReadFile(pngPath)
			if err != nil {
				return fmt.Errorf("cannot read generated %s icon: %w", definition.name, err)
			}
			if err := validatePNG(pngData); err != nil {
				return fmt.Errorf("invalid generated %s/%s.png: %w", variant.String(), definition.name, err)
			}
			rendered++
			stagedFiles = append(stagedFiles, stagedFile{
				source:      pngPath,
				destination: filepath.Join(guiDir, variant.String(), definition.name+".png"),
			})
			if browserPublic != "" && definition.browserVariants()&variant != 0 {
				stagedFiles = append(stagedFiles, stagedFile{
					source:      pngPath,
					destination: filepath.Join(browserPublic, "icons", "ui", variant.String(), definition.name+".png"),
				})
			}
			fmt.Printf("Generated %s/%s.png (%s)\n", variant.String(), definition.name, color)
		}
	}

	selective := len(options.iconNames) > 0
	if !selective {
		license, err := g.download(ctx, g.licenseURL(options.lucideVersion), maximumLicenseSize)
		if err != nil {
			return fmt.Errorf("cannot download Lucide license: %w", err)
		}
		licensePath := filepath.Join(temporaryDir, "LICENSE")
		if err := os.WriteFile(licensePath, license, 0o600); err != nil {
			return fmt.Errorf("cannot write temporary Lucide license: %w", err)
		}
		readmePath := filepath.Join(temporaryDir, "README.md")
		readme := []byte(readmeContent(options.lucideVersion, oxipngVersion))
		if err := os.WriteFile(readmePath, readme, 0o600); err != nil {
			return fmt.Errorf("cannot write temporary icon README: %w", err)
		}
		stagedFiles = append(stagedFiles, stagedFile{
			source:      licensePath,
			destination: filepath.Join(guiDir, "LICENSE"),
		}, stagedFile{
			source:      readmePath,
			destination: filepath.Join(guiDir, "README.md"),
		})
		if browserPublic != "" {
			// The vault picker also uses the existing application mark. Its
			// original colors must survive both themes without recoloring.
			for _, variant := range []colorVariant{light, dark} {
				mark := filepath.Join(guiDir, variant.String(), "paw.png")
				if _, err := os.Stat(mark); err != nil {
					return fmt.Errorf("cannot locate Paw mark: %w", err)
				}
				stagedFiles = append(stagedFiles, stagedFile{
					source:      mark,
					destination: filepath.Join(browserPublic, "icons", "ui", variant.String(), "paw.png"),
				})
			}
			stagedFiles = append(stagedFiles, stagedFile{
				source:      licensePath,
				destination: filepath.Join(browserPublic, "THIRD_PARTY_LICENSES"),
			})
		}
	}

	if err := removeUnconfiguredVariants(guiDir, selected, false); err != nil {
		return err
	}
	if browserPublic != "" {
		if err := removeUnconfiguredVariants(filepath.Join(browserPublic, "icons", "ui"), selected, true); err != nil {
			return err
		}
	}
	for _, file := range stagedFiles {
		if err := replaceFile(file.source, file.destination); err != nil {
			return fmt.Errorf("cannot replace %s: %w", file.destination, err)
		}
	}
	if selective {
		fmt.Printf("Generated selected icons using resvg %s and oxipng %s\n", requiredResvgVersion, oxipngVersion)
		return nil
	}
	fmt.Printf("Generated %d PNG icons using Lucide %s, resvg %s, and oxipng %s\n", rendered, options.lucideVersion, requiredResvgVersion, oxipngVersion)
	return nil
}

type stagedFile struct {
	source      string
	destination string
}

// iconSource reads Paw artwork from the repository and fetches Lucide icons from the pinned release.
func (g generator) iconSource(ctx context.Context, version string, definition icon) ([]byte, error) {
	if definition.custom {
		return os.ReadFile(filepath.Join(g.repoRoot, "assets", "icons", definition.name+".svg"))
	}
	return g.download(ctx, g.iconURL(version, definition.name), maximumSVGSize)
}

func (g generator) iconURL(version, name string) string {
	return strings.TrimRight(g.baseURL, "/") + "/" + url.PathEscape(version) + "/icons/" + url.PathEscape(name) + ".svg"
}

func (g generator) licenseURL(version string) string {
	return strings.TrimRight(g.baseURL, "/") + "/" + url.PathEscape(version) + "/LICENSE"
}

func (g generator) download(ctx context.Context, address string, limit int64) ([]byte, error) {
	var lastError error
	for attempt := 0; attempt < 4; attempt++ {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return nil, err
		}
		response, err := g.client.Do(request)
		if err != nil {
			lastError = err
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(response.Body, limit+1))
		closeErr := response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return nil, fmt.Errorf("http status %s", response.Status)
		}
		if readErr != nil {
			lastError = readErr
			continue
		}
		if closeErr != nil {
			return nil, closeErr
		}
		if int64(len(data)) > limit {
			return nil, fmt.Errorf("response exceeds %d bytes", limit)
		}
		return data, nil
	}
	return nil, fmt.Errorf("request failed after retries: %w", lastError)
}

func validateSVG(name string, source []byte) error {
	for _, required := range []string{
		"width=\"24\"",
		"height=\"24\"",
		"viewBox=\"0 0 24 24\"",
		"fill=\"none\"",
		"stroke=\"currentColor\"",
		"stroke-width=\"2\"",
		"stroke-linecap=\"round\"",
		"stroke-linejoin=\"round\"",
	} {
		if !bytes.Contains(source, []byte(required)) {
			return fmt.Errorf("unexpected SVG source properties for %s (missing %s)", name, required)
		}
	}
	if !bytes.Contains(source, []byte("currentColor")) {
		return fmt.Errorf("icon %s has no currentColor value", name)
	}
	return nil
}

func validatePNG(data []byte) error {
	if len(data) < 33 || !bytes.Equal(data[:8], []byte{137, 80, 78, 71, 13, 10, 26, 10}) {
		return errors.New("invalid PNG signature or truncated IHDR")
	}
	if binary.BigEndian.Uint32(data[8:12]) != 13 || string(data[12:16]) != "IHDR" {
		return errors.New("missing PNG IHDR")
	}
	if binary.BigEndian.Uint32(data[16:20]) != iconSize || binary.BigEndian.Uint32(data[20:24]) != iconSize {
		return fmt.Errorf("expected %dx%d PNG", iconSize, iconSize)
	}
	if data[24] != 8 || data[25] != 6 {
		return errors.New("PNG is not 8-bit RGBA")
	}
	configuration, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("cannot decode PNG: %w", err)
	}
	if configuration.Width != iconSize || configuration.Height != iconSize {
		return fmt.Errorf("expected %dx%d PNG", iconSize, iconSize)
	}
	return nil
}

func reportedOxipngVersion(output string) string {
	fields := strings.Fields(output)
	if len(fields) > 1 {
		return fields[1]
	}
	if len(fields) == 1 {
		return fields[0]
	}
	return "unknown"
}

// readmeContent describes the artwork sources and how to regenerate the PNG assets.
func readmeContent(version, oxipngVersion string) string {
	return fmt.Sprintf(
		"# Paw interface icons\n\n"+
			"The catalog in `cmd/generate-icons` uses [Lucide](https://github.com/lucide-icons/lucide) SVGs from release `%s` by default.\n"+
			"For original Paw artwork, set `custom: true` and place the SVG in `assets/icons/<name>.svg`. Both sources use the same 24 × 24 view box and `currentColor` stroke. Rendering preserves the paths.\n\n"+
			"Set `browser: true` to share the configured light and dark PNGs with `browser-extension/public/icons/ui/`. Other variants stay in the GUI.\n\n"+
			"Full generation also copies the existing `paw.png` vault marks unchanged to the extension. Application branding is maintained separately.\n\n"+
			"- PNG: 64 x 64 pixels, 8-bit RGBA, transparent background.\n"+
			"- Renderer: [resvg](https://github.com/linebender/resvg) %s with geometric precision.\n"+
			"- Lossless PNG optimization: oxipng %s.\n"+
			"- Light stroke: #565656.\n"+
			"- Dark stroke: #F3F3F3.\n"+
			"- Active stroke: #0B8FF3.\n"+
			"- Danger stroke: #E5484D.\n"+
			"- Success stroke: #22C55E.\n\n"+
			"Run `mise run generate-icons` or `go run ./cmd/generate-icons` from the repository root. Full generation accepts `--version TAG` and updates [LICENSE](LICENSE) and the extension’s `THIRD_PARTY_LICENSES` with the complete Lucide notices.\n\n"+
			"Run `mise run generate-icons -- globe terminal` for selected icons. This uses the pinned release and leaves unrelated icons, this README and licenses unchanged. Use `--output-dir PATH` to write only the GUI layout under that directory. Commit generated assets with catalog changes.\n",
		version, requiredResvgVersion, oxipngVersion,
	)
}

func removeUnconfiguredVariants(outputDir string, selected []icon, browser bool) error {
	for _, definition := range selected {
		configured := definition.variants
		if browser {
			configured = definition.browserVariants()
		}
		for _, variant := range variantOrder {
			if configured&variant != 0 {
				continue
			}
			path := filepath.Join(outputDir, variant.String(), definition.name+".png")
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("cannot remove stale icon %s: %w", path, err)
			}
		}
	}
	return nil
}

func replaceFile(source, destination string) error {
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		return err
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(destination), ".generate-icons-*")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Chmod(0o644); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, destination); err != nil {
		if _, statErr := os.Stat(destination); statErr != nil {
			return err
		}
		if removeErr := os.Remove(destination); removeErr != nil {
			return err
		}
		return os.Rename(temporaryPath, destination)
	}
	return nil
}

func (v colorVariant) String() string {
	switch v {
	case light:
		return "light"
	case dark:
		return "dark"
	case active:
		return "active"
	case danger:
		return "danger"
	case success:
		return "success"
	default:
		return "unknown"
	}
}
