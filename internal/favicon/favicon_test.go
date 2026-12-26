// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package favicon

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/test"
)

// TestDownloadBitmapFaviconPreservesTransparency checks that a 256-pixel ICO survives download and resizing.
func TestDownloadBitmapFaviconPreservesTransparency(t *testing.T) {
	const width, height = 256, 64
	const directorySize, headerSize = 22, 40
	const pixelBytes = width * height * 4
	const maskBytes = width / 8 * height
	icon := make([]byte, directorySize+headerSize+pixelBytes+maskBytes)
	icon[2] = 1 // Icon type.
	icon[4] = 1 // One directory entry.
	icon[6] = 0 // The directory encodes 256 pixels as zero.
	icon[7] = height
	icon[10] = 1
	icon[12] = 32
	binary.LittleEndian.PutUint32(icon[14:], headerSize+pixelBytes+maskBytes)
	icon[18] = directorySize

	dib := icon[directorySize:]
	dib[0] = headerSize
	binary.LittleEndian.PutUint32(dib[4:], width)
	// The DIB height includes the color bitmap and the AND mask.
	binary.LittleEndian.PutUint32(dib[8:], 2*height)
	dib[12] = 1
	dib[14] = 32
	pixels := dib[headerSize : headerSize+pixelBytes]
	for y := 0; y < height; y++ {
		for x := 0; x < width/2; x++ {
			pixels[(y*width+x)*4+3] = 0xff
		}
	}

	dir := test.TempDir(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "favicon.ico"), icon, 0o600))
	server := httptest.NewTLSServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(server.Close)
	pageURL, err := url.Parse(server.URL)
	require.NoError(t, err)
	data, format, err := Download(t.Context(), pageURL, Options{Client: server.Client()})
	require.NoError(t, err)
	require.Equal(t, "png", format)
	raster, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, storedRasterSize, storedRasterSize), raster.Bounds())
	_, _, _, left := raster.At(storedRasterSize/4, storedRasterSize/2).RGBA()
	_, _, _, right := raster.At(3*storedRasterSize/4, storedRasterSize/2).RGBA()
	require.EqualValues(t, 0xffff, left)
	require.Zero(t, right)
}

// TestDownloadResolvesRelativeFaviconURLs checks link resolution and rejects invisible icons.
func TestDownloadResolvesRelativeFaviconURLs(t *testing.T) {
	var iconData bytes.Buffer
	iconImage := image.NewRGBA(image.Rect(0, 0, 16, 16))
	iconImage.Set(8, 8, color.RGBA{
		R: 0xff,
		A: 0xff,
	})
	require.NoError(t, png.Encode(&iconData, iconImage))

	var requestedPaths []string
	client := &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		requestedPaths = append(requestedPaths, request.URL.Path)
		var body []byte
		header := make(http.Header)
		switch request.URL.Path {
		case "/account/login":
			header.Set("Content-Type", "text/html")
			body = []byte(`<html><head><link rel="icon" href="assets/favicon.png"></head></html>`)
		case "/account/assets/favicon.png":
			header.Set("Content-Type", "image/png")
			body = iconData.Bytes()
		default:
			return nil, fmt.Errorf("unexpected request path %q", request.URL.Path)
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     header,
			Body:       io.NopCloser(bytes.NewReader(body)),
			Request:    request,
		}, nil
	})}

	pageURL, err := url.Parse("https://example.test/account/login")
	require.NoError(t, err)
	data, format, err := Download(context.Background(), pageURL, Options{Client: client})
	require.NoError(t, err)
	require.Equal(t, []string{"/account/login", "/account/assets/favicon.png"}, requestedPaths)
	require.Equal(t, "png", format)
	require.NotEmpty(t, data)
	_, err = png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	require.NoError(t, err)
	require.Equal(t, image.Pt(storedRasterSize, storedRasterSize), image.Pt(config.Width, config.Height))

	iconData.Reset()
	iconImage.Set(8, 8, color.Transparent)
	require.NoError(t, png.Encode(&iconData, iconImage))
	data, _, err = Download(context.Background(), pageURL, Options{Client: client})
	require.ErrorContains(t, err, "transparent")
	require.Empty(t, data)
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return fn(request)
}
