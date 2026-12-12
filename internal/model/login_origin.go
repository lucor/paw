package model

import (
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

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

func parseLoginOrigin(raw string) (loginOrigin, bool) {
	if !utf8.ValidString(raw) || strings.ContainsFunc(raw, func(r rune) bool {
		return r == '\\' || r == ' ' || unicode.IsControl(r)
	}) {
		return loginOrigin{}, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Opaque != "" || u.Host == "" || u.User != nil {
		return loginOrigin{}, false
	}

	// Check the authority before net/url's unescaping can hide encoded host
	// characters. An explicit empty port is also invalid.
	_, authority, _ := strings.Cut(raw, "://")
	if end := strings.IndexAny(authority, "/?#"); end >= 0 {
		authority = authority[:end]
	}
	if strings.Contains(authority, "%") || strings.HasSuffix(authority, ":") {
		return loginOrigin{}, false
	}
	// net/url leaves query escapes unchecked.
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

func canonicalLoginHost(host string, bracketed bool) (string, bool) {
	if addr, err := netip.ParseAddr(host); err == nil {
		// Brackets are required for IPv6 and forbidden for IPv4.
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
	lastLabel := name[strings.LastIndexByte(name, '.')+1:]
	if numericHostLabel.MatchString(lastLabel) {
		return "", false
	}
	return ascii, true
}
