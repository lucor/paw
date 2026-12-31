// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

// Package browser defines Paw's browser agent extension protocol.
package browser

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"strings"
	"time"

	"go.lucor.dev/paw/internal/model"
)

const (
	Extension           = "browser@paw"
	ConfirmationTimeout = 2 * time.Minute
	// MaxRequestSize limits encoded browser requests. The SSH agent accepts
	// messages up to 16 MiB, so Paw uses the smaller request limit.
	MaxRequestSize = 4096
	// MaxResponseSize limits the encoded reply, including base64 expansion.
	MaxResponseSize = 512 * 1024
	// MaxLoginResults limits the number of ordered login summaries in one reply.
	MaxLoginResults = 100
	// MaxFaviconSize limits raw stored image data before base64 encoding.
	MaxFaviconSize    = 32 * 1024
	ActionAuthorize   = "session.authorize"
	ActionLoginSearch = "login.search"
	ActionLoginGet    = "login.get"
	// ActionLoginView opens a login in Paw without returning credentials.
	ActionLoginView = "login.view"
	// ActionLoginAddWebsite proposes an HTTPS origin for review in the login editor.
	ActionLoginAddWebsite = "login.add_website"
	// ActionLoginNew opens an unsaved login in an unlocked vault.
	ActionLoginNew = "login.new"
	// CodeWebsiteAlreadyAssociated reports a stale non-matching search result.
	CodeWebsiteAlreadyAssociated = "website_already_associated"
	// ActionVaultOpen requests navigation without unlocking a vault.
	ActionVaultOpen = "vault.open"
	// CodeVaultUnavailable hides whether a vault exists or allows browser access.
	CodeVaultUnavailable = "vault_unavailable"
	// LoginFieldUsername names the username value that login.get can return.
	LoginFieldUsername = "username"
	// LoginFieldPassword names the password value that login.get can return.
	LoginFieldPassword = "password"
	// LoginFieldTOTP names the one-time code value that login.get can return.
	LoginFieldTOTP = "totp"
	// LoginModeCopy requests one credential for explicit copying.
	LoginModeCopy = "copy"
	// LoginModeFill requests credentials for a matching website.
	LoginModeFill              = "fill"
	CodeInvalidRequest         = "invalid_request"
	CodeUnsupportedAction      = "unsupported_action"
	CodeIntegrationUnavailable = "browser_integration_unavailable"
	CodeNoEligibleVault        = "no_eligible_unlocked_vault"
	CodeAuthorizationDenied    = "authorization_denied"
	CodeAuthorizationCancelled = "authorization_cancelled"
	CodeAuthorizationTimeout   = "authorization_timeout"
	CodeApplicationBusy        = "application_busy"
	CodeAuthorizationRequired  = "authorization_required"
	// CodeRequestTimeout reports that a browser request exceeded its deadline.
	CodeRequestTimeout        = "request_timeout"
	CodeResponseTooLarge      = "response_too_large"
	CodeLoginUnavailable      = "login_unavailable"
	CodeCredentialUnavailable = "credential_unavailable"
	CodeOriginMismatch        = "origin_mismatch"
)

// Request carries one browser operation.
type Request struct {
	Action string         `json:"action"`
	Params jsontext.Value `json:"params"`
}

// Response contains either an operation result or a protocol error.
type Response struct {
	Result *Result        `json:"result,omitempty"`
	Error  *ProtocolError `json:"error,omitempty"`
}

// Result contains the outcome for one action.
type Result struct {
	Authorized bool            `json:"authorized,omitzero"`
	Opened     bool            `json:"opened,omitzero"`
	Search     *SearchResult   `json:",embed"`
	Get        *LoginGetResult `json:",embed"`
}

// LoginViewParams identifies one login independently of the current page.
type LoginViewParams struct {
	VaultID string `json:"vault_id"`
	ItemID  string `json:"item_id"`
}

// LoginNewParams identifies the destination and optional editor defaults.
type LoginNewParams struct {
	VaultID string `json:"vault_id"`
	Title   string `json:"title,omitempty"`
	URL     string `json:"url,omitempty"`
}

// LoginAddWebsiteParams identifies a saved login and the proposed HTTPS origin.
type LoginAddWebsiteParams struct {
	VaultID string `json:"vault_id"`
	ItemID  string `json:"item_id"`
	URL     string `json:"url"`
}

// VaultOpenParams identifies the requested vault in the current catalog.
type VaultOpenParams struct {
	VaultID string `json:"vault_id"`
}

// LoginGetParams holds one credential request from a browser connection.
type LoginGetParams struct {
	VaultID string   `json:"vault_id"`
	ItemID  string   `json:"item_id"`
	Mode    string   `json:"mode"`
	URL     string   `json:"url,omitempty"`
	Fields  []string `json:"fields"`
}

// LoginGetResult contains only requested credentials that are available.
type LoginGetResult struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	TOTP     string `json:"totp,omitempty"`
}

// SearchParams holds an optional text query and the page URL. Matching origins
// appear first, but other logins remain in the results.
type SearchParams struct {
	VaultID string `json:"vault_id,omitempty"`
	Query   string `json:"query,omitempty"`
	URL     string `json:"url,omitempty"`
}

// SearchResult contains browser-enabled vaults, unlocked login summaries, and
// current application state.
type SearchResult struct {
	Vaults    []Vault `json:"vaults"`
	Logins    []Login `json:"logins"`
	Theme     string  `json:"theme"`
	Truncated bool    `json:"truncated"`
}

// Vault describes a browser-enabled vault without exposing local preferences.
type Vault struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	Color  string `json:"color"`
	Locked bool   `json:"locked"`
}

// UnmarshalJSON requires an explicit lock state for each vault.
func (v *Vault) UnmarshalJSON(data []byte) error {
	// metadata decodes the vault fields without calling UnmarshalJSON again.
	type metadata Vault
	var wire struct {
		metadata
		Locked *bool `json:"locked"`
	}
	if err := json.Unmarshal(data, &wire, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if wire.Locked == nil {
		return errors.New("missing vault lock state")
	}
	*v = Vault(wire.metadata)
	v.Locked = *wire.Locked
	return nil
}

// Login contains search display metadata, which may include usernames and
// other sensitive text. It has no dedicated password or OTP value fields.
// Explicit credential retrieval uses login.get.
type Login struct {
	VaultID       string   `json:"vault_id"`
	ItemID        string   `json:"item_id"`
	Title         string   `json:"title"`
	Subtitle      string   `json:"subtitle,omitempty"`
	URLs          []string `json:"urls"`
	MatchesOrigin bool     `json:"matches_origin"`
	HasTOTP       bool     `json:"has_totp"`
	Favicon       *Favicon `json:"favicon,omitempty"`
}

// UnmarshalJSON distinguishes explicit false from missing or null availability.
func (l *Login) UnmarshalJSON(data []byte) error {
	type summary Login
	var wire struct {
		summary
		HasTOTP *bool `json:"has_totp"`
	}
	if err := json.Unmarshal(data, &wire, json.RejectUnknownMembers(true)); err != nil {
		return err
	}
	if wire.HasTOTP == nil {
		return errors.New("missing TOTP availability")
	}
	*l = Login(wire.summary)
	l.HasTOTP = *wire.HasTOTP
	return nil
}

// Favicon holds image data, including SVG, that JSON encodes as base64. Display
// the data as an image. Never insert it as inline SVG or HTML.
type Favicon struct {
	Format string `json:"format"`
	Data   []byte `json:"data"`
}

// ProtocolError contains a stable code without internal error details.
type ProtocolError struct {
	Code string `json:"code"`
}

// Error returns the machine-readable protocol code.
func (e *ProtocolError) Error() string { return e.Code }

var ErrInvalidRequest = errors.New("invalid browser request")

// DefaultBrowserName labels a request that does not identify a browser.
const DefaultBrowserName = "Browser"

// validBrowserName matches the display labels allowed by the extension protocol.
func validBrowserName(name string) bool {
	switch name {
	case "Firefox", "Google Chrome", "Microsoft Edge", "Brave", "Ladybird", "Chromium-based browser", DefaultBrowserName:
		return true
	default:
		return false
	}
}

// AuthorizeParams carries a self-reported browser label for the consent dialog.
type AuthorizeParams struct {
	BrowserName string `json:"browser_name"`
}

// errResponseTooLarge distinguishes response size errors from JSON encoding errors.
var errResponseTooLarge = errors.New("browser response exceeds size limit")

// Decode checks a request and rejects fields the protocol does not define.
func Decode(data []byte) (Request, error) {
	var request Request
	if len(data) > MaxRequestSize || json.Unmarshal(data, &request, json.RejectUnknownMembers(true)) != nil {
		return Request{}, ErrInvalidRequest
	}
	if request.Action == "" || request.Params.Kind() != '{' {
		return request, ErrInvalidRequest
	}
	if request.Action == ActionAuthorize {
		if _, err := DecodeAuthorizeParams(request); err != nil {
			return request, ErrInvalidRequest
		}
	}
	if request.Action == ActionLoginSearch {
		if _, err := DecodeSearchParams(request); err != nil {
			return request, ErrInvalidRequest
		}
	}
	if request.Action == ActionLoginGet {
		if _, err := DecodeLoginGetParams(request); err != nil {
			return request, ErrInvalidRequest
		}
	}
	if request.Action == ActionLoginView {
		if _, err := DecodeLoginViewParams(request); err != nil {
			return request, ErrInvalidRequest
		}
	}
	if request.Action == ActionLoginNew {
		if _, err := DecodeLoginNewParams(request); err != nil {
			return request, ErrInvalidRequest
		}
	}
	if request.Action == ActionLoginAddWebsite {
		if _, err := DecodeLoginAddWebsiteParams(request); err != nil {
			return request, ErrInvalidRequest
		}
	}
	if request.Action == ActionVaultOpen {
		if _, err := DecodeVaultOpenParams(request); err != nil {
			return request, ErrInvalidRequest
		}
	}
	return request, nil
}

// DecodeLoginNewParams distinguishes omitted defaults from explicit nulls.
func DecodeLoginNewParams(request Request) (LoginNewParams, error) {
	var params LoginNewParams
	var fields map[string]jsontext.Value
	if request.Action != ActionLoginNew || json.Unmarshal(request.Params, &params, json.RejectUnknownMembers(true)) != nil ||
		params.VaultID == "" || json.Unmarshal(request.Params, &fields) != nil {
		return LoginNewParams{}, ErrInvalidRequest
	}
	if title, ok := fields["title"]; ok && (title.Kind() != '"' || strings.TrimSpace(params.Title) == "") {
		return LoginNewParams{}, ErrInvalidRequest
	}
	if _, supplied := fields["url"]; supplied {
		origin, ok := loginOrigin(params.URL)
		if !ok {
			return LoginNewParams{}, ErrInvalidRequest
		}
		params.URL = origin
	}
	return params, nil
}

// DecodeLoginAddWebsiteParams accepts an origin without any page-specific suffix.
func DecodeLoginAddWebsiteParams(request Request) (LoginAddWebsiteParams, error) {
	var params LoginAddWebsiteParams
	if request.Action != ActionLoginAddWebsite || json.Unmarshal(request.Params, &params, json.RejectUnknownMembers(true)) != nil || params.VaultID == "" || params.ItemID == "" {
		return LoginAddWebsiteParams{}, ErrInvalidRequest
	}
	origin, ok := loginOrigin(params.URL)
	if !ok {
		return LoginAddWebsiteParams{}, ErrInvalidRequest
	}
	params.URL = origin
	return params, nil
}

// loginOrigin rejects page suffixes, including empty queries and fragments.
// Equivalent IPv6 spellings need not serialize identically in Go and the browser.
func loginOrigin(url string) (string, bool) {
	_, authority, found := strings.Cut(url, "://")
	if !found || strings.ContainsAny(authority, "/?#") {
		return "", false
	}
	return model.LoginWebsiteOrigin(url)
}

// DecodeLoginViewParams accepts only the two required identifiers.
func DecodeLoginViewParams(request Request) (LoginViewParams, error) {
	var params LoginViewParams
	if request.Action != ActionLoginView || json.Unmarshal(request.Params, &params, json.RejectUnknownMembers(true)) != nil || params.VaultID == "" || params.ItemID == "" {
		return LoginViewParams{}, ErrInvalidRequest
	}
	return params, nil
}

// DecodeVaultOpenParams requires exactly one nonempty vault ID.
func DecodeVaultOpenParams(request Request) (VaultOpenParams, error) {
	var params VaultOpenParams
	if request.Action != ActionVaultOpen || json.Unmarshal(request.Params, &params, json.RejectUnknownMembers(true)) != nil || params.VaultID == "" {
		return VaultOpenParams{}, ErrInvalidRequest
	}
	return params, nil
}

// DecodeAuthorizeParams validates display metadata and accepts older requests without a name.
func DecodeAuthorizeParams(request Request) (AuthorizeParams, error) {
	var params AuthorizeParams
	var fields map[string]jsontext.Value
	if request.Action != ActionAuthorize || request.Params.Kind() != '{' || json.Unmarshal(request.Params, &fields) != nil || json.Unmarshal(request.Params, &params, json.RejectUnknownMembers(true)) != nil {
		return AuthorizeParams{}, ErrInvalidRequest
	}
	value, present := fields["browser_name"]
	if !present {
		params.BrowserName = DefaultBrowserName
	} else if value.Kind() != '"' || !validBrowserName(params.BrowserName) {
		return AuthorizeParams{}, ErrInvalidRequest
	}
	return params, nil
}

// DecodeLoginGetParams validates typed login.get parameters and their field list.
func DecodeLoginGetParams(request Request) (LoginGetParams, error) {
	var params LoginGetParams
	var fields map[string]jsontext.Value
	if request.Action != ActionLoginGet || request.Params.Kind() != '{' || json.Unmarshal(request.Params, &fields) != nil || json.Unmarshal(request.Params, &params, json.RejectUnknownMembers(true)) != nil {
		return LoginGetParams{}, ErrInvalidRequest
	}
	for _, key := range []string{"vault_id", "item_id", "mode", "fields"} {
		if _, ok := fields[key]; !ok {
			return LoginGetParams{}, ErrInvalidRequest
		}
	}
	if fields["vault_id"].Kind() != '"' || fields["item_id"].Kind() != '"' || fields["mode"].Kind() != '"' || fields["fields"].Kind() != '[' || params.VaultID == "" || params.ItemID == "" {
		return LoginGetParams{}, ErrInvalidRequest
	}
	if value, ok := fields["url"]; ok && value.Kind() != '"' {
		return LoginGetParams{}, ErrInvalidRequest
	}
	if len(params.Fields) == 0 {
		return LoginGetParams{}, ErrInvalidRequest
	}
	seen := make(map[string]bool, len(params.Fields))
	for _, field := range params.Fields {
		if field != LoginFieldUsername && field != LoginFieldPassword && field != LoginFieldTOTP || seen[field] {
			return LoginGetParams{}, ErrInvalidRequest
		}
		seen[field] = true
	}
	switch params.Mode {
	case LoginModeCopy:
		if _, hasURL := fields["url"]; len(params.Fields) != 1 || hasURL {
			return LoginGetParams{}, ErrInvalidRequest
		}
	case LoginModeFill:
		if params.URL == "" {
			return LoginGetParams{}, ErrInvalidRequest
		}
	default:
		return LoginGetParams{}, ErrInvalidRequest
	}
	return params, nil
}

// EncodeAuthorize constructs an authorization request.
func EncodeAuthorize() ([]byte, error) {
	return json.Marshal(Request{
		Action: ActionAuthorize,
		Params: jsontext.Value("{}"),
	})
}

// DecodeSearchParams decodes the search parameters into typed values.
func DecodeSearchParams(request Request) (SearchParams, error) {
	var params SearchParams
	var fields map[string]jsontext.Value
	if request.Action != ActionLoginSearch || request.Params.Kind() != '{' || json.Unmarshal(request.Params, &fields) != nil || json.Unmarshal(request.Params, &params, json.RejectUnknownMembers(true)) != nil {
		return SearchParams{}, ErrInvalidRequest
	}
	// JSON null decodes to an empty Go string, so check the JSON type first.
	for _, value := range fields {
		if value.Kind() != '"' {
			return SearchParams{}, ErrInvalidRequest
		}
	}
	if _, present := fields["vault_id"]; present && params.VaultID == "" {
		return SearchParams{}, ErrInvalidRequest
	}
	return params, nil
}

// Encode serializes a protocol response in a stable order.
func Encode(response Response) ([]byte, error) {
	if !response.valid() {
		return nil, ErrInvalidRequest
	}
	data, err := json.Marshal(response, json.Deterministic(true))
	if err == nil && len(data) > MaxResponseSize {
		return nil, errResponseTooLarge
	}
	return data, err
}

// EncodeSearch keeps the response under the maximum size. It drops favicons
// before dropping login summaries when needed.
func EncodeSearch(result SearchResult) ([]byte, error) {
	loginCount := len(result.Logins)
	if loginCount > MaxLoginResults {
		loginCount = MaxLoginResults
		result.Truncated = true
	}
	result.Logins = append([]Login{}, result.Logins[:loginCount]...)
	for i := range result.Logins {
		if result.Logins[i].Favicon != nil && len(result.Logins[i].Favicon.Data) > MaxFaviconSize {
			result.Logins[i].Favicon = nil
		}
	}
	response := Response{Result: &Result{Search: &result}}
	data, err := Encode(response)
	if err == nil {
		return data, nil
	}
	if !errors.Is(err, errResponseTooLarge) {
		return nil, err
	}
	// Drop every optional favicon before reducing the ordered login list.
	for i := range result.Logins {
		result.Logins[i].Favicon = nil
	}
	logins := result.Logins
	baseTruncated := result.Truncated
	low, high := 0, len(logins)
	bestCount := -1
	var bestData []byte
	for low <= high {
		count := low + (high-low)/2
		result.Logins = logins[:count]
		result.Truncated = baseTruncated || count < len(logins)
		response.Result.Search = &result
		data, err = Encode(response)
		if err == nil {
			bestCount = count
			bestData = data
			low = count + 1
			continue
		}
		if !errors.Is(err, errResponseTooLarge) {
			return nil, err
		}
		high = count - 1
	}
	if bestCount < 0 || (bestCount == 0 && len(logins) > 0) {
		return Encode(Response{Error: &ProtocolError{Code: CodeResponseTooLarge}})
	}
	return bestData, nil
}

// EncodeLoginGet encodes every requested credential without truncating values.
func EncodeLoginGet(result LoginGetResult) ([]byte, error) {
	data, err := Encode(Response{Result: &Result{Get: &result}})
	if errors.Is(err, errResponseTooLarge) {
		return Encode(Response{Error: &ProtocolError{Code: CodeResponseTooLarge}})
	}
	return data, err
}

// DecodeResponse checks a response and rejects fields the protocol does not define.
func DecodeResponse(data []byte) (Response, error) {
	var response Response
	if len(data) > MaxResponseSize || json.Unmarshal(data, &response, json.RejectUnknownMembers(true)) != nil || !response.valid() {
		return Response{}, errors.New("invalid browser response")
	}
	// Check presence because false and null otherwise disappear into zero values.
	if response.Result != nil {
		var wire map[string]map[string]jsontext.Value
		if json.Unmarshal(data, &wire) != nil {
			return Response{}, errors.New("invalid browser response")
		}
		if _, present := wire["result"]["opened"]; present && (!response.Result.Opened || len(wire) != 1 || len(wire["result"]) != 1) {
			return Response{}, errors.New("invalid navigation response")
		}
	}
	if response.Result != nil && response.Result.Search != nil {
		search := response.Result.Search
		if search.Vaults == nil || search.Logins == nil {
			return Response{}, errors.New("invalid browser search arrays")
		}
	}
	return response, nil
}

// valid checks vault metadata, login count, and login vault availability.
func (s SearchResult) valid() bool {
	if len(s.Logins) > MaxLoginResults {
		return false
	}
	locked := make(map[string]bool, len(s.Vaults))
	for _, vault := range s.Vaults {
		appearance := model.VaultAppearance{
			Icon:  vault.Icon,
			Color: vault.Color,
		}
		if _, exists := locked[vault.ID]; vault.ID == "" || exists || vault.Name == "" || model.NormalizeVaultAppearance(appearance) != appearance {
			return false
		}
		locked[vault.ID] = vault.Locked
	}
	for _, login := range s.Logins {
		if isLocked, exists := locked[login.VaultID]; !exists || isLocked {
			return false
		}
	}
	return true
}

// valid checks for one outcome and a known error code.
func (r Response) valid() bool {
	if r.Error == nil {
		if r.Result == nil {
			return false
		}
		if result := r.Result.Get; result != nil && result.Username == "" && result.Password == "" && result.TOTP == "" {
			return false
		}
		count := 0
		if r.Result.Opened {
			count++
		}
		if r.Result.Authorized {
			count++
		}
		if r.Result.Search != nil {
			if !r.Result.Search.valid() {
				return false
			}
			count++
		}
		if r.Result.Get != nil {
			count++
		}
		return count == 1
	}
	if r.Result != nil {
		return false
	}
	switch r.Error.Code {
	case CodeInvalidRequest, CodeUnsupportedAction, CodeIntegrationUnavailable, CodeNoEligibleVault,
		CodeAuthorizationDenied, CodeAuthorizationCancelled, CodeAuthorizationTimeout, CodeApplicationBusy,
		CodeAuthorizationRequired, CodeRequestTimeout, CodeResponseTooLarge,
		CodeLoginUnavailable, CodeCredentialUnavailable, CodeOriginMismatch, CodeVaultUnavailable, CodeWebsiteAlreadyAssociated:
		return true
	default:
		return false
	}
}
