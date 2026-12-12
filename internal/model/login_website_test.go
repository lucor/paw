// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package model

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/paw"
)

func TestSetLoginWebsites(t *testing.T) {
	item, err := NewLogin("Example", "", "", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, item.SetLoginWebsites(nil))
	require.Nil(t, item.Scope)
	require.NoError(t, item.SetLoginWebsites([]string{"", ""}))
	require.Nil(t, item.Scope)
	require.NoError(t, item.SetLoginWebsites([]string{"example.com", "https://example.com/login"}))
	require.Equal(t, []string{"https://example.com", "https://example.com/login"}, item.Scope.URLs)
	require.Error(t, item.SetLoginWebsites([]string{"example.com", "https://example.com"}))
	require.Error(t, item.SetLoginWebsites([]string{"new.example", "%"}))
	require.Equal(t, []string{"https://example.com", "https://example.com/login"}, item.Scope.URLs)
	require.NoError(t, item.SetLoginWebsites(nil))
	require.Empty(t, item.Scope.URLs)
}

func TestSetLoginWebsitesPreservesExistingData(t *testing.T) {
	item, err := NewLogin("Example", "user", "secret", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Scope = &cxf.CredentialScope{
		URLs:        []string{"http://example.com/login", "https://example.com/a b"},
		AndroidApps: []cxf.AndroidAppID{{BundleID: "com.example.app"}},
	}
	item.Credentials = append(item.Credentials, jsontext.Value(`{"type":"example.com/unknown","future":{"value":42}}`))
	item.Extensions = append(item.Extensions, jsontext.Value(`{"name":"example.com/unknown","future":true}`))
	before, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	var expected Item
	require.NoError(t, json.Unmarshal(before, &expected))

	require.NoError(t, item.SetLoginWebsites([]string{"https://example.com/a b", "http://example.com/login", "new.example/path", ""}))
	require.Equal(t, []string{"https://example.com/a b", "http://example.com/login", "https://new.example/path"}, item.Scope.URLs)
	expected.Scope.URLs = append([]string(nil), item.Scope.URLs...)
	require.Equal(t, &expected, item)

	before, err = json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	for _, values := range [][]string{
		{"https://example.com/a b", "https://example.com/a%20b"},
		{"http://example.com/login", "new.example", "%"},
		{"http://new.example"},
	} {
		require.Error(t, item.SetLoginWebsites(values))
		after, err := json.Marshal(item, json.Deterministic(true))
		require.NoError(t, err)
		require.Equal(t, before, after)
	}
	require.NoError(t, item.SetLoginWebsites(nil))
	require.Empty(t, item.Scope.URLs)
	require.Equal(t, expected.Scope.AndroidApps, item.Scope.AndroidApps)
	require.Equal(t, expected.Credentials, item.Credentials)
	require.Equal(t, expected.Extensions, item.Extensions)
}

func TestSetLoginWebsitesPreservesExistingDuplicates(t *testing.T) {
	item, err := NewLogin("Example", "", "", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Scope = &cxf.CredentialScope{
		URLs:        []string{"https://example.com/a b", "https://example.com/a%20b"},
		AndroidApps: []cxf.AndroidAppID{},
	}
	require.NoError(t, item.SetLoginWebsites(item.Scope.URLs))
	require.Error(t, item.SetLoginWebsites([]string{"https://example.com/a b", "https://example.com/a%20b", "https://example.com/a%20b"}))
	require.Equal(t, []string{"https://example.com/a b", "https://example.com/a%20b"}, item.Scope.URLs)
	require.Error(t, item.SetLoginWebsites([]string{"https://example.com/a%20b", "https://example.com/a%20b"}))
	require.NoError(t, item.SetLoginWebsites([]string{"https://example.com/a%20b"}))
	require.Equal(t, []string{"https://example.com/a%20b"}, item.Scope.URLs)
}

func TestSetLoginWebsitesReconcilesFavicon(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		previous    []string
		next        []string
		wantFavicon bool
	}{
		{
			name:        "secondary URL changes",
			previous:    []string{"https://example.com/old", "https://secondary.test"},
			next:        []string{"https://example.com/new", "https://other.test"},
			wantFavicon: true,
		},
		{
			name:        "primary path changes",
			previous:    []string{"https://example.com/old"},
			next:        []string{"https://example.com/new"},
			wantFavicon: true,
		},
		{
			name:        "hostname case changes",
			previous:    []string{"https://Example.COM/old"},
			next:        []string{"https://example.com/new"},
			wantFavicon: true,
		},
		{
			name:     "hostname changes",
			previous: []string{"https://example.com"},
			next:     []string{"https://other.test"},
		},
		{
			name:     "all websites removed",
			previous: []string{"https://example.com"},
		},
		{
			name:     "malformed imported website removed",
			previous: []string{"https://[::1"},
		},
		{
			name:        "no-op preserves favicon",
			previous:    []string{"https://example.com"},
			next:        []string{"https://example.com"},
			wantFavicon: true,
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			item, err := NewLogin("Example", "user", "secret", PasswordSettings{Mode: paw.CustomPassword})
			require.NoError(t, err)
			item.Scope = &cxf.CredentialScope{
				URLs:        testCase.previous,
				AndroidApps: []cxf.AndroidAppID{},
			}
			item.Metadata.Favicon = &Favicon{
				Host:   "example.com",
				Data:   []byte("icon"),
				Format: "png",
			}
			require.NoError(t, item.SetLoginWebsites(testCase.next))
			if testCase.wantFavicon {
				require.Equal(t, &Favicon{
					Host:   "example.com",
					Data:   []byte("icon"),
					Format: "png",
				}, item.Metadata.Favicon)
			} else {
				require.Nil(t, item.Metadata.Favicon)
			}
		})
	}
}

func TestSetLoginWebsitesHistory(t *testing.T) {
	previous, err := NewLogin("Example", "user", "secret", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	previous.Scope = &cxf.CredentialScope{
		URLs:        []string{"http://example.com", "https://example.com/a b"},
		AndroidApps: []cxf.AndroidAppID{},
	}
	history, err := previous.History()
	require.NoError(t, err)
	require.NoError(t, history.AddSnapshot(previous, 20))
	require.NoError(t, previous.SetHistory(history))
	data, err := json.Marshal(previous, json.Deterministic(true))
	require.NoError(t, err)
	var proposed Item
	require.NoError(t, json.Unmarshal(data, &proposed))
	require.NoError(t, proposed.SetLoginWebsites([]string{"http://example.com", "https://example.com/a b"}))
	unchanged, err := json.Marshal(&proposed, json.Deterministic(true))
	require.NoError(t, err)
	require.Equal(t, data, unchanged)
	updated, changed, err := PrepareItemEdit(previous, &proposed, 30, 31)
	require.NoError(t, err)
	require.False(t, changed)
	gotHistory, err := updated.History()
	require.NoError(t, err)
	require.Equal(t, history, gotHistory)
	require.Equal(t, previous.ModifiedAt, updated.ModifiedAt)

	require.NoError(t, proposed.SetLoginWebsites([]string{"http://example.com", "added.example"}))
	updated, changed, err = PrepareItemEdit(previous, &proposed, 30, 31)
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, uint64(31), *updated.ModifiedAt)
	gotHistory, err = updated.History()
	require.NoError(t, err)
	require.Len(t, gotHistory.Entries, 2)
	require.Equal(t, uint64(30), gotHistory.Entries[1].CapturedAt)
	require.Equal(t, previous.Scope.URLs, gotHistory.Entries[1].Item.Scope.URLs)
	require.Equal(t, []string{"http://example.com", "https://added.example"}, updated.Scope.URLs)
}

func TestParseLoginWebsite(t *testing.T) {
	for _, testCase := range []struct {
		value string
		want  string
		err   string
	}{
		{value: "", want: ""},
		{value: "example.com", want: "https://example.com"},
		{value: "https://example.com/login", want: "https://example.com/login"},
		{value: "http://example.com", err: "website must use HTTPS"},
		{value: "https://", err: "website must use HTTPS"},
		{value: "https:///login", err: "website must use HTTPS"},
		{value: "https:example.com", err: "website must use HTTPS"},
		{value: "%", err: "enter a valid website address"},
		{value: "#", err: "website must use HTTPS"},
	} {
		got, err := ParseLoginWebsite(testCase.value)
		if testCase.err != "" {
			require.EqualError(t, err, testCase.err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, testCase.want, got.String())
	}
}

func TestLoginWebsiteHostnamePreservesStoredURLParsing(t *testing.T) {
	require.Equal(t, "example.com", LoginWebsiteHostname("http://example.com/path"))
	require.Equal(t, "EXAMPLE.COM", LoginWebsiteHostname("https://EXAMPLE.COM/path"))
	require.Empty(t, LoginWebsiteHostname("https://"))
	require.Empty(t, LoginWebsiteHostname(""))
}
