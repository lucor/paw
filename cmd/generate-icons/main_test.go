// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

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
	"reflect"
	"sort"
	"testing"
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
	if got := []string{selected[0].name, selected[1].name}; !reflect.DeepEqual(got, []string{"wifi", "trash"}) {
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
			if got := variantsForIcon(definition); !reflect.DeepEqual(got, test.want) {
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

func TestGenerateFailurePreservesExistingAssets(t *testing.T) {
	outputDir := t.TempDir()
	writeFixture(t, filepath.Join(outputDir, "light", "globe.png"), []byte("old globe"))
	writeFixture(t, filepath.Join(outputDir, "light", "archive.png"), []byte("unrelated"))
	writeFixture(t, filepath.Join(outputDir, "LICENSE"), []byte("old license"))
	writeFixture(t, filepath.Join(outputDir, "README.md"), []byte("old readme"))
	client := &http.Client{Transport: fixtureTransport{body: []byte(`<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M1 1"/></svg>`)}}
	generator := generator{client: client, baseURL: "http://fixtures.invalid", toolRunner: fakeTools{failRender: true}}
	selected, err := selectIcons([]string{"globe", "terminal"}, pinnedLucideVersion)
	if err != nil {
		t.Fatal(err)
	}
	options := options{lucideVersion: pinnedLucideVersion, resvgPath: "resvg", oxipngPath: "oxipng", outputDir: outputDir, iconNames: []string{"globe", "terminal"}}
	if err := generator.generate(context.Background(), options, selected); err == nil {
		t.Fatal("expected rendering failure")
	}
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
	outputDir := t.TempDir()
	writeFixture(t, filepath.Join(outputDir, "light", "globe.png"), []byte("old globe"))
	writeFixture(t, filepath.Join(outputDir, "light", "archive.png"), []byte("unrelated"))
	writeFixture(t, filepath.Join(outputDir, "LICENSE"), []byte("old license"))
	writeFixture(t, filepath.Join(outputDir, "README.md"), []byte("old readme"))
	client := &http.Client{Transport: fixtureTransport{body: []byte(`<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M1 1"/></svg>`)}}
	generator := generator{client: client, baseURL: "http://fixtures.invalid", toolRunner: fakeTools{}}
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
	failRender bool
}

type fixtureTransport struct {
	body []byte
}

func (transport fixtureTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Status:     "200 OK",
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewReader(transport.body)),
		Request:    request,
	}, nil
}

func (tools fakeTools) output(_ context.Context, executable string, args ...string) ([]byte, error) {
	if len(args) == 1 && args[0] == "--version" {
		if executable == "resvg" {
			return []byte(requiredResvgVersion), nil
		}
		return []byte("oxipng 10.2.1"), nil
	}
	if executable == "resvg" {
		if tools.failRender {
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
