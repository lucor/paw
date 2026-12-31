// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/paw"
)

// TestLoginWebsiteOrigin checks that serialization preserves exact matches.
func TestLoginWebsiteOrigin(t *testing.T) {
	for input, want := range map[string]string{
		"https://EXAMPLE.com.:443/a?q=x#part": "https://example.com.",
		"https://bücher.example:8443/path":    "https://xn--bcher-kva.example:8443",
		"https://192.0.2.1:443":               "https://192.0.2.1",
		"https://[2001:0db8::1]:443":          "https://[2001:db8::1]",
		"https://[::ffff:c000:201]:8443":      "https://[::ffff:192.0.2.1]:8443",
	} {
		got, ok := LoginWebsiteOrigin(input)
		require.True(t, ok)
		require.Equal(t, want, got)
		require.True(t, LoginWebsitesMatchOrigin([]string{got}, input))
	}
	for _, invalid := range []string{"example.com", "https://127.1", "https://@example.org", "https://example.org:", "http://example.org"} {
		_, ok := LoginWebsiteOrigin(invalid)
		require.False(t, ok)
	}
}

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

// TestSetLoginWebsitesPreservesExistingData checks that edits preserve retained imported data.
func TestSetLoginWebsitesPreservesExistingData(t *testing.T) {
	const imported = "HTTPS://user:url-password@EXAMPLE.com:443/Login"
	item, err := NewLogin("Example", "user", "secret", PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Scope = &cxf.CredentialScope{
		URLs:        []string{"http://example.com/login", imported, "https://example.com/a b"},
		AndroidApps: []cxf.AndroidAppID{{BundleID: "com.example.app"}},
	}
	item.Credentials = append(item.Credentials, jsontext.Value(`{"type":"example.com/unknown","future":{"value":42}}`))
	item.Extensions = append(item.Extensions, jsontext.Value(`{"name":"example.com/unknown","future":true}`))
	before, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	var expected Item
	require.NoError(t, json.Unmarshal(before, &expected))
	require.NoError(t, item.SetLoginWebsites(slices.Clone(item.Scope.URLs)))
	require.Equal(t, &expected, item)

	require.NoError(t, item.SetLoginWebsites([]string{imported, "https://example.com/a b", "http://example.com/login", "new.example/path", ""}))
	require.Equal(t, []string{imported, "https://example.com/a b", "http://example.com/login", "https://new.example/path"}, item.Scope.URLs)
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
	require.EqualError(t, item.SetLoginWebsites([]string{"new.example/replacement", imported, imported}), "website must not contain a username or password")
	after, err := json.Marshal(item, json.Deterministic(true))
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.NoError(t, item.SetLoginWebsites([]string{"example.com/replacement", "http://example.com/login"}))
	require.Equal(t, []string{"https://example.com/replacement", "http://example.com/login"}, item.Scope.URLs)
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

// TestParseLoginWebsite checks normalization and errors that omit the input.
func TestParseLoginWebsite(t *testing.T) {
	const userinfoError = "website must not contain a username or password"
	for _, testCase := range []struct {
		value string
		want  string
		err   string
	}{
		{value: "", want: ""},
		{value: "example.com", want: "https://example.com"},
		{value: "https://example.com/login", want: "https://example.com/login"},
		{
			value: "https://example.com/login%20page?next=%2Fhome#form",
			want:  "https://example.com/login%20page?next=%2Fhome#form",
		},
		{value: "https://user@example.com", err: userinfoError},
		{value: "https://user:synthetic-password@example.com", err: userinfoError},
		{value: "https://:synthetic-password@example.com", err: userinfoError},
		{value: "https://@example.com", err: userinfoError},
		{value: "user@example.com/login", err: userinfoError},
		{value: "@example.com/login", err: userinfoError},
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

func TestLoginWebsitesMatchOrigin(t *testing.T) {
	for _, tt := range []struct {
		name     string
		websites []string
		page     string
		want     bool
	}{
		{
			name:     "exact",
			websites: []string{"https://example.com"},
			page:     "https://example.com",
			want:     true,
		},
		{
			name:     "path query and fragment",
			websites: []string{"https://example.com/login?lang=en#form"},
			page:     "https://example.com/account%20home?next=%2F#top",
			want:     true,
		},
		{
			name:     "case and default port",
			websites: []string{"HTTPS://EXAMPLE.Com:443"},
			page:     "https://example.com",
			want:     true,
		},
		{
			name:     "explicit default page port",
			websites: []string{"https://example.com"},
			page:     "https://example.com:443",
			want:     true,
		},
		{
			name:     "same nondefault port",
			websites: []string{"https://example.com:08443"},
			page:     "https://example.com:8443",
			want:     true,
		},
		{
			name:     "different nondefault ports",
			websites: []string{"https://example.com:8443"},
			page:     "https://example.com:9443",
		},
		{
			name:     "default and nondefault ports",
			websites: []string{"https://example.com:8443"},
			page:     "https://example.com",
		},
		{
			name:     "maximum port",
			websites: []string{"https://example.com:65535"},
			page:     "https://example.com:65535",
			want:     true,
		},
		{
			name:     "secondary website",
			websites: []string{"https://primary.test", "https://secondary.test/login"},
			page:     "https://secondary.test/home",
			want:     true,
		},
		{
			name:     "invalid stored values before match",
			websites: []string{"http://bücher.example", "bücher.example", "HTTPS://BÜCHER.example:443/login"},
			page:     "https://xn--bcher-kva.example",
			want:     true,
		},
		{
			name:     "Unicode page hostname",
			websites: []string{"https://XN--BCHER-KVA.example"},
			page:     "https://bücher.example",
			want:     true,
		},
		{
			name:     "different domains",
			websites: []string{"https://example.com"},
			page:     "https://another.com",
		},
		{
			name:     "sibling subdomains",
			websites: []string{"https://login.example.com"},
			page:     "https://admin.example.com",
		},
		{
			name:     "parent domain",
			websites: []string{"https://login.example.com"},
			page:     "https://example.com",
		},
		{
			name:     "subdomain",
			websites: []string{"https://example.com"},
			page:     "https://login.example.com",
		},
		{
			name:     "deceptive suffix",
			websites: []string{"https://example.com"},
			page:     "https://notexample.com",
		},
		{
			name:     "deceptive prefix",
			websites: []string{"https://example.com"},
			page:     "https://example.com.attacker.test",
		},
		{
			name:     "localhost",
			websites: []string{"https://LOCALHOST:3000"},
			page:     "https://localhost:3000",
			want:     true,
		},
		{
			name:     "IPv4",
			websites: []string{"https://192.0.2.1:443"},
			page:     "https://192.0.2.1",
			want:     true,
		},
		{
			name:     "IPv6 equivalent spellings",
			websites: []string{"https://[2001:0DB8:0:0:0:0:0:1]:8443"},
			page:     "https://[2001:db8::1]:8443",
			want:     true,
		},
		{
			name:     "IPv6 with embedded IPv4",
			websites: []string{"https://[::ffff:192.0.2.1]"},
			page:     "https://[::ffff:c000:201]",
			want:     true,
		},
		{
			name:     "mapped IPv6 and IPv4 are distinct",
			websites: []string{"https://[::ffff:192.0.2.1]"},
			page:     "https://192.0.2.1",
		},
		{
			name:     "matching root dots",
			websites: []string{"https://EXAMPLE.COM."},
			page:     "https://example.com./",
			want:     true,
		},
		{
			name:     "trailing dot distinction",
			websites: []string{"https://example.com."},
			page:     "https://example.com/",
		},
		{
			name:     "empty list",
			websites: []string{},
			page:     "https://example.com",
		},
		{
			name: "nil list",
			page: "https://example.com",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			original := slices.Clone(tt.websites)
			require.Equal(t, tt.want, LoginWebsitesMatchOrigin(tt.websites, tt.page))
			require.Equal(t, original, tt.websites)
		})
	}
}

// TestLoginWebsitesMatchOriginRejectsInvalidURLs checks rejection for matching and export.
func TestLoginWebsitesMatchOriginRejectsInvalidURLs(t *testing.T) {
	const valid = "https://example.com"
	for _, tt := range []struct {
		name string
		url  string
	}{
		{name: "HTTP", url: "http://example.com"},
		{name: "unsupported scheme", url: "ftp://example.com"},
		{name: "host without scheme", url: "example.com"},
		{name: "scheme relative", url: "//example.com"},
		{name: "relative path", url: "/example.com"},
		{name: "empty URL", url: ""},
		{name: "empty host", url: "https://"},
		{name: "empty host with port", url: "https://:443"},
		{name: "path without host", url: "https:///example.com"},
		{name: "opaque", url: "https:example.com"},
		{name: "malformed path escape", url: "https://example.com/%zz"},
		{name: "malformed query escape", url: "https://example.com/?q=%zz"},
		{name: "malformed fragment escape", url: "https://example.com/#%zz"},
		{name: "userinfo", url: "https://user:password@example.com"},
		{name: "empty userinfo", url: "https://@example.com"},
		{name: "misleading authority", url: "https://example.com@attacker.test"},
		{name: "encoded ASCII host", url: "https://%65xample.com"},
		{name: "encoded Unicode host", url: "https://b%C3%BCcher.example"},
		{name: "invalid port", url: "https://example.com:bad"},
		{name: "signed port", url: "https://example.com:+443"},
		{name: "empty port", url: "https://example.com:"},
		{name: "out of range port", url: "https://example.com:65536"},
		{name: "duplicate port", url: "https://example.com:443:443"},
		{name: "unclosed IPv6", url: "https://[::1"},
		{name: "unbracketed IPv6", url: "https://2001:db8::1:443"},
		{name: "bracketed IPv4", url: "https://[192.0.2.1]"},
		{name: "bracketed DNS name", url: "https://[example.com]"},
		{name: "scoped IPv6", url: "https://[fe80::1%25en0]"},
		{name: "dotted short IPv4", url: "https://127.1"},
		{name: "decimal integer IPv4", url: "https://2130706433"},
		{name: "octal IPv4", url: "https://0177.0.0.1"},
		{name: "hexadecimal IPv4", url: "https://0x7F000001"},
		{name: "dotted hexadecimal IPv4", url: "https://0x7f.0x0.0x0.0x1"},
		{name: "IPv4 with trailing dot", url: "https://127.0.0.1."},
		{name: "non-ASCII IPv4", url: "https://１２７.０.０.１"},
		{name: "invalid IPv4", url: "https://999.0.0.1"},
		{name: "decimal final label", url: "https://example.09"},
		{name: "hexadecimal final label", url: "https://example.0x"},
		{name: "wildcard", url: "https://*.example.com"},
		{name: "underscore", url: "https://login_site.example.com"},
		{name: "empty DNS label", url: "https://example..com"},
		{name: "only root dot", url: "https://."},
		{name: "multiple trailing dots", url: "https://example.com.."},
		{name: "overlong DNS label", url: "https://" + strings.Repeat("a", 64) + ".test"},
		{name: "overlong DNS name", url: "https://" + strings.Repeat(strings.Repeat("a", 63)+".", 4) + "test"},
		{name: "invalid UTF-8", url: "https://example.com/\xff"},
		{name: "raw space", url: "https://example.com/a b"},
		{name: "control in host", url: "https://exam\tple.com"},
		{name: "control in fragment", url: "https://example.com/#\n"},
		{name: "Unicode control", url: "https://example.com/\u0085"},
		{name: "backslash in authority", url: `https://example.com\@attacker.test`},
		{name: "backslash in path", url: `https://example.com/login\form`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.False(t, LoginWebsitesMatchOrigin([]string{tt.url}, tt.url))
			require.False(t, LoginWebsitesMatchOrigin([]string{tt.url}, valid))
			require.False(t, LoginWebsitesMatchOrigin([]string{valid}, tt.url))
			require.False(t, LoginWebsiteCanExport(tt.url))
		})
	}
}
