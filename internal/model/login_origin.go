// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

// LoginWebsiteCanExport reports whether a stored website is an unambiguous HTTPS destination for the browser.
func LoginWebsiteCanExport(website string) bool {
	_, ok := parseLoginOrigin(website)
	return ok
}

// LoginWebsiteOrigin returns the canonical HTTPS origin used for exact matching.
func LoginWebsiteOrigin(value string) (string, bool) {
	origin, ok := parseLoginOrigin(value)
	if !ok {
		return "", false
	}
	host := origin.host
	if origin.port != 443 {
		host = net.JoinHostPort(host, strconv.FormatUint(origin.port, 10))
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return "https://" + host, true
}

// LoginWebsitesMatchOrigin reports whether any website shares the page's HTTPS origin.
func LoginWebsitesMatchOrigin(websites []string, pageURL string) bool {
	if len(websites) == 0 {
		return false
	}
	page, ok := parseLoginOrigin(pageURL)
	if !ok {
		return false
	}
	for _, website := range websites {
		if origin, ok := parseLoginOrigin(website); ok && origin == page {
			return true
		}
	}
	return false
}

type loginOrigin struct {
	host string
	port uint64
}

// Browsers interpret a decimal or hexadecimal final label as a candidate IPv4
// address. Only IPv4 literals parsed directly by netip are accepted.
var numericHostLabel = regexp.MustCompile(`^(?:[0-9]+|0x[0-9a-f]*)$`)

// parseLoginOrigin extracts the comparison host and port from an explicit
// HTTPS URL. It returns false for invalid or ambiguous inputs.
func parseLoginOrigin(raw string) (loginOrigin, bool) {
	// Browsers can discard some whitespace and controls or treat backslashes
	// as path separators. Reject these before parsing to avoid those rewrites.
	if !utf8.ValidString(raw) || strings.ContainsFunc(raw, func(r rune) bool {
		return r == '\\' || r == ' ' || unicode.IsControl(r)
	}) {
		return loginOrigin{}, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.Host == "" || u.User != nil {
		return loginOrigin{}, false
	}

	// Inspect the raw authority because net/url decodes some host escapes
	// and URL.Port returns an empty string for both absent and empty ports.
	_, authority, _ := strings.Cut(raw, "://")
	if end := strings.IndexAny(authority, "/?#"); end >= 0 {
		authority = authority[:end]
	}
	if strings.Contains(authority, "%") || strings.HasSuffix(authority, ":") {
		return loginOrigin{}, false
	}
	// net/url leaves query escapes unchecked. Reject malformed escapes even
	// though the query is ignored when comparing origins.
	if _, err := url.QueryUnescape(u.RawQuery); err != nil {
		return loginOrigin{}, false
	}

	port := uint64(443)
	if explicitPort := u.Port(); explicitPort != "" {
		port, err = strconv.ParseUint(explicitPort, 10, 16)
		if err != nil {
			return loginOrigin{}, false
		}
	}
	host, ok := canonicalLoginHost(u.Hostname(), strings.HasPrefix(authority, "["))
	if !ok {
		return loginOrigin{}, false
	}
	return loginOrigin{
		host: host,
		port: port,
	}, true
}

// canonicalLoginHost returns a comparison form for an IP literal or DNS name.
// bracketed records the original URL syntax because URL.Hostname strips brackets.
func canonicalLoginHost(host string, bracketed bool) (string, bool) {
	if addr, err := netip.ParseAddr(host); err == nil {
		// Brackets are reserved for IPv6. Zone identifiers refer to local
		// interfaces, so scoped literals are excluded from origin matching.
		if bracketed == addr.Is6() && addr.Zone() == "" {
			return addr.String(), true
		}
		return "", false
	}
	if bracketed {
		return "", false
	}

	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return "", false
	}
	// Exclude the root dot from DNS length and label checks, while keeping it
	// in the returned host so it remains significant to origin comparison.
	name := strings.TrimSuffix(ascii, ".")
	if len(name) > 253 {
		return "", false
	}
	for label := range strings.SplitSeq(name, ".") {
		if len(label) == 0 || len(label) > 63 {
			return "", false
		}
	}
	// Check after IDNA mapping so compatibility characters that become
	// ASCII digits cannot make a nonstandard IP literal pass as a DNS name.
	lastLabel := name[strings.LastIndexByte(name, '.')+1:]
	if numericHostLabel.MatchString(lastLabel) {
		return "", false
	}
	return ascii, true
}
