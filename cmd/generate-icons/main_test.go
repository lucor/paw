// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/test"
)

func TestIconDefinitionsAreSortedAndUnique(t *testing.T) {
	names := make([]string, len(icons))
	seen := make(map[string]bool)
	for index, definition := range icons {
		names[index] = definition.name
		if seen[definition.name] {
			t.Fatalf("duplicate icon %q", definition.name)
		}
		seen[definition.name] = true
		if definition.variants == 0 {
			t.Errorf("icon %q has no variants", definition.name)
		}
	}
	if !sort.StringsAreSorted(names) {
		for index := 1; index < len(names); index++ {
			if names[index-1] > names[index] {
				t.Fatalf("icon names %q and %q are out of order", names[index-1], names[index])
			}
		}
	}
}

// TestCredentialIconAssets checks shared and GUI-only credential icons.
func TestCredentialIconAssets(t *testing.T) {
	gui := "../../internal/ui/assets/icons"
	browser := "../../browser-extension/public/icons/ui"
	for _, name := range []string{"user", "key-round", "otp", "copy", "timer", "plus"} {
		definition := findIcon(name)
		want := light | dark
		if name == "otp" {
			want |= active
		}
		require.Equal(t, want, definition.variants, name)
		require.Equal(t, name == "otp", definition.custom, name)
		require.Equal(t, name != "copy" && name != "timer", definition.browser, name)
		for _, variant := range variantOrder {
			path := filepath.Join(variant.String(), name+".png")
			if want&variant == 0 {
				require.NoFileExists(t, filepath.Join(gui, path))
			} else {
				require.NoError(t, validatePNG(readFixture(t, filepath.Join(gui, path))), path)
			}
			if definition.browserVariants()&variant == 0 {
				require.NoFileExists(t, filepath.Join(browser, path))
			} else {
				require.Equal(t, readFixture(t, filepath.Join(gui, path)), readFixture(t, filepath.Join(browser, path)), path)
			}
		}
	}
}

// TestOTPArtwork checks that the catalog uses local artwork for all Codes states.
func TestOTPArtwork(t *testing.T) {
	selected, err := selectIcons([]string{"otp"}, pinnedLucideVersion)
	if err != nil {
		t.Fatal(err)
	}
	if len(selected) != 1 || !selected[0].custom || selected[0].variants != light|dark|active {
		t.Fatalf("unexpected OTP icon definition: %+v", selected)
	}
	root, err := findRepoRoot()
	if err != nil {
		t.Fatal(err)
	}
	source, err := (generator{repoRoot: root}).iconSource(t.Context(), pinnedLucideVersion, selected[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := validateSVG("otp", source); err != nil {
		t.Fatal(err)
	}
}

func TestSelectIcons(t *testing.T) {
	selected, err := selectIcons([]string{"wifi", "trash", "wifi"}, pinnedLucideVersion)
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{selected[0].name, selected[1].name}; !slices.Equal(got, []string{"wifi", "trash"}) {
		t.Fatalf("selected %v", got)
	}
	if _, err := selectIcons([]string{"missing"}, pinnedLucideVersion); err == nil {
		t.Fatal("expected unknown icon error")
	}
	if _, err := selectIcons([]string{"globe"}, "1.53.0"); err == nil {
		t.Fatal("expected selective version restriction")
	}
	all, err := selectIcons(nil, "1.53.0")
	if err != nil || len(all) != len(icons) {
		t.Fatalf("full generation selection: got %d icons, err %v", len(all), err)
	}
}

func TestVariantsForIcon(t *testing.T) {
	tests := []struct {
		name string
		want []colorVariant
	}{
		{name: "circle-plus", want: []colorVariant{light, dark, active}},
		{name: "trash", want: []colorVariant{light, dark, danger}},
		{name: "circle-x", want: []colorVariant{danger}},
		{name: "circle-check", want: []colorVariant{success}},
		{name: "code-xml", want: []colorVariant{light, dark}},
		{name: "credit-card", want: []colorVariant{light, dark}},
		{name: "wifi", want: []colorVariant{light, dark}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			definition := findIcon(test.name)
			if got := variantsForIcon(definition); !slices.Equal(got, test.want) {
				t.Fatalf("variants = %v, want %v", got, test.want)
			}
		})
	}
}

func TestValidateSVG(t *testing.T) {
	svg := []byte(`<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M1 1"/></svg>`)
	if err := validateSVG("globe", svg); err != nil {
		t.Fatal(err)
	}
	if err := validateSVG("globe", bytes.Replace(svg, []byte(`stroke-width="2"`), []byte(`stroke-width="1"`), 1)); err == nil {
		t.Fatal("expected invalid SVG error")
	}
}

func TestValidatePNG(t *testing.T) {
	valid := encodedPNG(t, 64, 64)
	if err := validatePNG(valid); err != nil {
		t.Fatal(err)
	}
	if err := validatePNG(encodedPNG(t, 32, 64)); err == nil {
		t.Fatal("expected dimension error")
	}
	if err := validatePNG([]byte("not a png")); err == nil {
		t.Fatal("expected format error")
	}
}

const fixtureSVG = `<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M1 1"/></svg>`

func fixtureGenerator(t *testing.T, tools *fakeTools) generator {
	t.Helper()
	return generator{
		repoRoot:   test.TempDir(t),
		client:     &http.Client{Transport: fixtureTransport{body: []byte(fixtureSVG)}},
		baseURL:    "http://fixtures.invalid",
		toolRunner: tools,
	}
}

func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return data
}

func TestGenerateCustomIcon(t *testing.T) {
	tools := &fakeTools{}
	g := fixtureGenerator(t, tools)
	opts, err := parseOptions([]string{"local"})
	require.NoError(t, err)
	selected := []icon{{
		name:     "local",
		variants: light | active,
		custom:   true,
		browser:  true,
	}}
	source := filepath.Join(g.repoRoot, "assets/icons/local.svg")
	require.ErrorIs(t, g.generate(t.Context(), opts, selected), os.ErrNotExist)
	writeFixture(t, source, []byte("<svg/>"))
	require.ErrorContains(t, g.generate(t.Context(), opts, selected), "unexpected SVG")
	writeFixture(t, source, []byte(fixtureSVG))
	require.NoError(t, g.generate(t.Context(), opts, selected))
	require.Equal(t, 2, tools.renders)
	require.Equal(t, 2, tools.optimizations)
	gui := filepath.Join(g.repoRoot, "internal/ui/assets/icons")
	ui := filepath.Join(g.repoRoot, "browser-extension/public/icons/ui")
	require.Equal(t, readFixture(t, filepath.Join(gui, "light/local.png")), readFixture(t, filepath.Join(ui, "light/local.png")))
	require.FileExists(t, filepath.Join(gui, "active/local.png"))
	require.NoFileExists(t, filepath.Join(ui, "active/local.png"))
	require.NoFileExists(t, filepath.Join(ui, "dark/local.png"))
}

func TestGenerateSharedIcons(t *testing.T) {
	tools := &fakeTools{}
	g := fixtureGenerator(t, tools)
	gui := filepath.Join(g.repoRoot, "internal/ui/assets/icons")
	public := filepath.Join(g.repoRoot, "browser-extension/public")
	ui := filepath.Join(public, "icons/ui")
	for _, theme := range []string{"light", "dark"} {
		writeFixture(t, filepath.Join(gui, theme, "paw.png"), []byte(theme+" mark"))
	}
	writeFixture(t, filepath.Join(public, "icons/16.png"), []byte("branding"))
	writeFixture(t, filepath.Join(ui, "active/vault.png"), []byte("stale"))
	opts, err := parseOptions(nil)
	require.NoError(t, err)
	require.NoError(t, g.generate(t.Context(), opts, []icon{findIcon("vault"), findIcon("wifi")}))
	require.Equal(t, 5, tools.renders)
	require.Equal(t, 5, tools.optimizations)
	for _, theme := range []string{"light", "dark"} {
		for _, name := range []string{"vault.png", "paw.png"} {
			require.Equal(t, readFixture(t, filepath.Join(gui, theme, name)), readFixture(t, filepath.Join(ui, theme, name)))
		}
		require.NoFileExists(t, filepath.Join(ui, theme, "wifi.png"))
	}
	require.FileExists(t, filepath.Join(gui, "active/vault.png"))
	require.NoFileExists(t, filepath.Join(ui, "active/vault.png"))
	require.Equal(t, "branding", string(readFixture(t, filepath.Join(public, "icons/16.png"))))
	require.Equal(t, fixtureLicense, string(readFixture(t, filepath.Join(gui, "LICENSE"))))
	require.Equal(t, fixtureLicense, string(readFixture(t, filepath.Join(public, "THIRD_PARTY_LICENSES"))))
}

func TestGenerateSelectiveBrowserAndOverride(t *testing.T) {
	g := fixtureGenerator(t, &fakeTools{})
	public := filepath.Join(g.repoRoot, "browser-extension/public")
	ui := filepath.Join(public, "icons/ui")
	writeFixture(t, filepath.Join(ui, "light/archive.png"), []byte("unrelated"))
	writeFixture(t, filepath.Join(public, "THIRD_PARTY_LICENSES"), []byte("existing"))
	opts, err := parseOptions([]string{"--", "globe"})
	require.NoError(t, err)
	selected, err := selectIcons(opts.iconNames, opts.lucideVersion)
	require.NoError(t, err)
	require.NoError(t, g.generate(t.Context(), opts, selected))
	for _, theme := range []string{"light", "dark"} {
		require.FileExists(t, filepath.Join(ui, theme, "globe.png"))
	}
	require.Equal(t, "unrelated", string(readFixture(t, filepath.Join(ui, "light/archive.png"))))
	require.Equal(t, "existing", string(readFixture(t, filepath.Join(public, "THIRD_PARTY_LICENSES"))))

	writeFixture(t, filepath.Join(ui, "light/globe.png"), []byte("keep"))
	opts, err = parseOptions([]string{"--output-dir=preview"})
	require.NoError(t, err)
	require.NoError(t, g.generate(t.Context(), opts, selected))
	require.FileExists(t, filepath.Join(g.repoRoot, "preview/light/globe.png"))
	require.FileExists(t, filepath.Join(g.repoRoot, "preview/LICENSE"))
	require.NoFileExists(t, filepath.Join(g.repoRoot, "internal/ui/assets/icons/LICENSE"))
	require.Equal(t, "keep", string(readFixture(t, filepath.Join(ui, "light/globe.png"))))
	require.Equal(t, "existing", string(readFixture(t, filepath.Join(public, "THIRD_PARTY_LICENSES"))))
}

func TestGenerateFailurePreservesExistingAssets(t *testing.T) {
	generator := fixtureGenerator(t, &fakeTools{failRender: 3})
	outputDir := filepath.Join(generator.repoRoot, "internal/ui/assets/icons")
	public := filepath.Join(generator.repoRoot, "browser-extension/public")
	writeFixture(t, filepath.Join(public, "icons/ui/light/globe.png"), []byte("old browser"))
	writeFixture(t, filepath.Join(public, "THIRD_PARTY_LICENSES"), []byte("old notices"))
	writeFixture(t, filepath.Join(outputDir, "light", "globe.png"), []byte("old globe"))
	writeFixture(t, filepath.Join(outputDir, "light", "archive.png"), []byte("unrelated"))
	writeFixture(t, filepath.Join(outputDir, "LICENSE"), []byte("old license"))
	writeFixture(t, filepath.Join(outputDir, "README.md"), []byte("old readme"))
	selected, err := selectIcons([]string{"globe", "terminal"}, pinnedLucideVersion)
	if err != nil {
		t.Fatal(err)
	}
	options, err := parseOptions(nil)
	require.NoError(t, err)
	require.ErrorContains(t, generator.generate(t.Context(), options, selected), "injected render failure")
	require.Equal(t, "old browser", string(readFixture(t, filepath.Join(public, "icons/ui/light/globe.png"))))
	require.Equal(t, "old notices", string(readFixture(t, filepath.Join(public, "THIRD_PARTY_LICENSES"))))
	require.NoFileExists(t, filepath.Join(public, "icons/ui/dark/globe.png"))
	for path, want := range map[string]string{
		"light/globe.png":   "old globe",
		"light/archive.png": "unrelated",
		"LICENSE":           "old license",
		"README.md":         "old readme",
	} {
		got, err := os.ReadFile(filepath.Join(outputDir, path))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, err %v; want %q", path, got, err, want)
		}
	}
}

func TestGenerateSelectedIconsLeavesUnrelatedFilesUnchanged(t *testing.T) {
	outputDir := test.TempDir(t)
	writeFixture(t, filepath.Join(outputDir, "light", "globe.png"), []byte("old globe"))
	writeFixture(t, filepath.Join(outputDir, "light", "archive.png"), []byte("unrelated"))
	writeFixture(t, filepath.Join(outputDir, "LICENSE"), []byte("old license"))
	writeFixture(t, filepath.Join(outputDir, "README.md"), []byte("old readme"))
	generator := fixtureGenerator(t, &fakeTools{})
	selected, err := selectIcons([]string{"circle-x"}, pinnedLucideVersion)
	if err != nil {
		t.Fatal(err)
	}
	options := options{lucideVersion: pinnedLucideVersion, resvgPath: "resvg", oxipngPath: "oxipng", outputDir: outputDir, iconNames: []string{"circle-x"}}
	if err := generator.generate(context.Background(), options, selected); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"light/archive.png": "unrelated",
		"LICENSE":           "old license",
		"README.md":         "old readme",
	} {
		got, err := os.ReadFile(filepath.Join(outputDir, path))
		if err != nil || string(got) != want {
			t.Errorf("%s = %q, err %v; want %q", path, got, err, want)
		}
	}
	if _, err := os.Stat(filepath.Join(outputDir, "danger", "circle-x.png")); err != nil {
		t.Errorf("selected danger icon was not generated: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outputDir, "light", "circle-x.png")); !os.IsNotExist(err) {
		t.Errorf("unexpected light variant: stat error %v", err)
	}
}

func findIcon(name string) icon {
	for _, definition := range icons {
		if definition.name == name {
			return definition
		}
	}
	return icon{}
}

func encodedPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	imageData := image.NewRGBA(image.Rect(0, 0, width, height))
	imageData.Set(0, 0, color.RGBA{R: 255, A: 255})
	var output bytes.Buffer
	if err := png.Encode(&output, imageData); err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func writeFixture(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

type fakeTools struct {
	failRender    int
	renders       int
	optimizations int
}

const fixtureLicense = "Lucide notices\n\nFeather notices\n"

type fixtureTransport struct {
	body []byte
}

func (transport fixtureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	if request.URL.Path == "/"+pinnedLucideVersion+"/LICENSE" {
		transport.body = []byte(fixtureLicense)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewReader(transport.body)),
		Request:    request,
	}, nil
}

func (tools *fakeTools) output(_ context.Context, executable string, args ...string) ([]byte, error) {
	if len(args) == 1 && args[0] == "--version" {
		if executable == "resvg" {
			return []byte(requiredResvgVersion), nil
		}
		return []byte("oxipng 10.2.1"), nil
	}
	if executable == "oxipng" {
		tools.optimizations++
	}
	if executable == "resvg" {
		tools.renders++
		if tools.renders == tools.failRender {
			return nil, fmt.Errorf("injected render failure")
		}
		if err := os.WriteFile(args[len(args)-1], encodedPNGForTool(), 0o644); err != nil {
			return nil, err
		}
	}
	return nil, nil
}

func encodedPNGForTool() []byte {
	var output bytes.Buffer
	imageData := image.NewRGBA(image.Rect(0, 0, 64, 64))
	imageData.Set(0, 0, color.RGBA{R: 255, A: 255})
	_ = png.Encode(&output, imageData)
	return output.Bytes()
}
