// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/paw"
)

// ParseLoginWebsite validates and normalizes an optional HTTPS website without userinfo.
func ParseLoginWebsite(value string) (*paw.LoginURL, error) {
	website := paw.NewLoginURL()
	if err := website.Set(value); err != nil {
		return nil, fmt.Errorf("enter a valid website address")
	}
	if website.URL().User != nil {
		return nil, fmt.Errorf("website must not contain a username or password")
	}
	if value != "" && (website.URL().Scheme != "https" || website.URL().Opaque != "" || website.URL().Hostname() == "") {
		return nil, fmt.Errorf("website must use HTTPS")
	}
	return website, nil
}

// SetLoginWebsites replaces the websites on a login after validating the list.
func (item *Item) SetLoginWebsites(values []string) error {
	if item == nil || item.Metadata.Type != LoginItemType {
		return fmt.Errorf("item must be a login")
	}
	// Retain each matching occurrence as stored, including imported values that
	// would fail current validation. Additional occurrences are new values.
	previousCounts := map[string]int{}
	if item.Scope != nil {
		for _, value := range item.Scope.URLs {
			previousCounts[value]++
		}
	}
	urls := make([]string, 0, len(values))
	retained := map[string]int{}
	keep := make([]bool, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if retained[value] < previousCounts[value] {
			retained[value]++
			keep = append(keep, true)
			urls = append(urls, value)
			continue
		}
		keep = append(keep, false)
		urls = append(urls, value)
	}
	// Compare new values against normalized retained values without rewriting
	// the retained representations or rejecting existing duplicates.
	keys := make(map[string]bool, len(urls))
	for i, value := range urls {
		if !keep[i] {
			continue
		}
		website := paw.NewLoginURL()
		if err := website.Set(value); err == nil {
			keys[website.String()] = true
		} else {
			keys[value] = true
		}
	}
	for i, value := range urls {
		if keep[i] {
			continue
		}
		website, err := ParseLoginWebsite(value)
		if err != nil {
			return err
		}
		value = website.String()
		if keys[value] {
			return fmt.Errorf("duplicate website address")
		}
		keys[value] = true
		urls[i] = value
	}
	if item.Scope == nil {
		if len(urls) == 0 {
			return nil
		}
		if loginWebsiteHostname(urls) != "" {
			item.Metadata.Favicon = nil
		}
		item.Scope = &cxf.CredentialScope{URLs: urls, AndroidApps: []cxf.AndroidAppID{}}
		return nil
	}
	if slices.Equal(urls, item.Scope.URLs) {
		return nil
	}
	previousURLs := item.Scope.URLs
	previousHost := loginWebsiteHostname(previousURLs)
	nextHost := loginWebsiteHostname(urls)
	item.Scope.URLs = urls
	if (len(previousURLs) > 0 && len(urls) == 0) || !strings.EqualFold(previousHost, nextHost) {
		item.Metadata.Favicon = nil
	}
	return nil
}

func loginWebsiteHostname(urls []string) string {
	if len(urls) == 0 {
		return ""
	}
	return LoginWebsiteHostname(urls[0])
}

// LoginWebsiteHostname returns the hostname parsed from a stored website value.
func LoginWebsiteHostname(value string) string {
	website := paw.NewLoginURL()
	if value == "" || website.Set(value) != nil {
		return ""
	}
	return website.URL().Hostname()
}

// NewLogin creates a Paw login item with a new ID and current dates.
func NewLogin(title, username, password string, settings PasswordSettings) (*Item, error) {
	if !utf8.ValidString(username) {
		return nil, fmt.Errorf("cannot create login: invalid UTF-8")
	}
	passwordField, err := newPasswordField(password, settings)
	if err != nil {
		return nil, fmt.Errorf("cannot create login password: %w", err)
	}
	id, err := newID()
	if err != nil {
		return nil, fmt.Errorf("cannot generate login ID: %w", err)
	}
	credential, err := json.Marshal(cxf.BasicAuth{
		Type: cxf.CredentialTypeBasicAuth,
		Username: &cxf.EditableField{
			FieldType: cxf.FieldTypeString,
			Value:     username,
		},
		Password: passwordField,
	}, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("cannot encode login credential")
	}
	created := uint64(time.Now().Unix())
	modified := created
	metadata := ItemMetadata{Type: LoginItemType}
	extension, err := encodeItemExtension(nil, metadata)
	if err != nil {
		return nil, fmt.Errorf("cannot encode login metadata: %w", err)
	}
	item := &Item{
		Item: cxf.Item{
			ID:          id,
			Title:       title,
			CreationAt:  &created,
			ModifiedAt:  &modified,
			Credentials: []jsontext.Value{credential},
			Extensions:  []jsontext.Value{extension},
		},
		Metadata: metadata,
	}
	if err := item.Validate(); err != nil {
		return nil, fmt.Errorf("cannot create login: %w", err)
	}
	return item, nil
}
