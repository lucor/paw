// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package browser

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
)

// TestVaultOpenProtocol requires a single target and an unambiguous acknowledgement.
func TestVaultOpenProtocol(t *testing.T) {
	request, err := Decode([]byte(`{"action":"vault.open","params":{"vault_id":"target"}}`))
	require.NoError(t, err)
	params, err := DecodeVaultOpenParams(request)
	require.NoError(t, err)
	require.Equal(t, "target", params.VaultID)
	for _, invalid := range []string{`{}`, `{"vault_id":null}`, `{"vault_id":1}`, `{"vault_id":""}`, `{"vault_id":"v","extra":false}`, `{"vault_id":"v","vault_id":"w"}`} {
		_, err := Decode([]byte(`{"action":"vault.open","params":` + invalid + `}`))
		require.ErrorIs(t, err, ErrInvalidRequest)
	}
	data, err := Encode(Response{Result: &Result{Opened: true}})
	require.NoError(t, err)
	require.Equal(t, `{"result":{"opened":true}}`, string(data))
	response, err := DecodeResponse(data)
	require.NoError(t, err)
	require.True(t, response.Result.Opened)
	for _, invalid := range []string{`{"opened":false}`, `{"opened":1}`, `{"opened":true,"authorized":false}`, `{"opened":null,"authorized":true}`, `{"opened":true,"password":"extra"}`} {
		_, err := DecodeResponse([]byte(`{"result":` + invalid + `}`))
		require.Error(t, err)
	}
}

// TestSearchProtocol checks search parameters and response size. It also checks
// that results contain no credentials.
func TestSearchProtocol(t *testing.T) {
	request, err := Decode([]byte(`{"action":"login.search","params":{}}`))
	require.NoError(t, err)
	params, err := DecodeSearchParams(request)
	require.NoError(t, err)
	require.Empty(t, params.Query)
	_, err = Decode([]byte(`{"action":"login.search","params":{"extra":true}}`))
	require.ErrorIs(t, err, ErrInvalidRequest)
	_, err = Decode([]byte(`{"action":"login.search","params":{"query":42}}`))
	require.ErrorIs(t, err, ErrInvalidRequest)
	_, err = Decode([]byte(`{"action":"login.search","params":{"url":[]}}`))
	require.ErrorIs(t, err, ErrInvalidRequest)
	_, err = Decode([]byte(`{"action":"login.search","params":{"query":null}}`))
	require.ErrorIs(t, err, ErrInvalidRequest)
	_, err = Decode([]byte(`{"action":"login.search","params":{"url":null}}`))
	require.ErrorIs(t, err, ErrInvalidRequest)
	_, err = Decode([]byte(`{"action":"login.search","params":{"query":"","url":""}}`))
	require.NoError(t, err)
	_, err = Decode([]byte(`{"action":"login.search","params":{"query":"` + strings.Repeat("x", MaxRequestSize) + `"}}`))
	require.ErrorIs(t, err, ErrInvalidRequest)

	request, err = Decode([]byte(`{"action":"login.search","params":{"vault_id":"v"}}`))
	require.NoError(t, err)
	params, err = DecodeSearchParams(request)
	require.NoError(t, err)
	require.Equal(t, "v", params.VaultID)
	for _, invalid := range []string{`""`, "null", "42"} {
		_, err = Decode([]byte(`{"action":"login.search","params":{"vault_id":` + invalid + `}}`))
		require.ErrorIs(t, err, ErrInvalidRequest)
	}

	result := SearchResult{
		Vaults: []Vault{{
			ID:    "v",
			Name:  "Personal",
			Icon:  "paw",
			Color: "none",
		}},
		Logins: []Login{{
			VaultID: "v",
			Title:   "Example",
			URLs:    []string{},
		}},
		Theme: model.DefaultTheme,
	}
	data, err := EncodeSearch(result)
	require.NoError(t, err)
	require.Contains(t, string(data), `"logins"`)
	require.Contains(t, string(data), `"has_totp":false`)
	require.Contains(t, string(data), `"locked":false`)
	require.NotContains(t, string(data), "vault_name")
	for _, invalid := range []string{
		strings.Replace(string(data), `"has_totp":false`, `"has_totp":null`, 1),
		strings.Replace(string(data), `"has_totp":false`, `"has_totp":30`, 1),
		strings.Replace(string(data), `,"has_totp":false`, "", 1),
		strings.Replace(string(data), `"has_totp":false`, `"has_totp":true,"totp":"123456"`, 1),
		strings.Replace(string(data), `"vault_id":"v"`, `"vault_id":"other"`, 1),
		strings.Replace(string(data), `"locked":false`, `"locked":true`, 1),
		strings.Replace(string(data), `"locked":false`, `"locked":null`, 1),
		strings.Replace(string(data), `,"locked":false`, "", 1),
		strings.Replace(string(data), `"paw"`, `"unknown"`, 1),
		strings.Replace(string(data), `"none"`, `"unknown"`, 1),
		strings.Replace(string(data), `"vaults":[`, `"vaults":[{"id":"v","name":"Other","icon":"paw","color":"none","locked":true},`, 1),
		`{"result":{"logins":[],"theme":"system","truncated":false}}`,
	} {
		_, err = DecodeResponse([]byte(invalid))
		require.Error(t, err)
	}
	require.NotContains(t, string(data), `"authorized"`)
	response, err := DecodeResponse(data)
	require.NoError(t, err)
	require.Equal(t, "Example", response.Result.Search.Logins[0].Title)
	result.Logins[0].Favicon = &Favicon{Format: "png", Data: []byte("icon")}
	data, err = EncodeSearch(result)
	require.NoError(t, err)
	require.Contains(t, string(data), `"data":"aWNvbg=="`)

	result.Logins = make([]Login, MaxLoginResults+1)
	for i := range result.Logins {
		result.Logins[i].VaultID = "v"
	}
	data, err = EncodeSearch(result)
	require.NoError(t, err)
	response, err = DecodeResponse(data)
	require.NoError(t, err)
	require.Len(t, response.Result.Search.Logins, MaxLoginResults)
	require.Equal(t, result.Vaults, response.Result.Search.Vaults)
	require.True(t, response.Result.Search.Truncated)

	large := []Login{
		{
			VaultID: "v",
			Title:   strings.Repeat("a", 300000),
			Favicon: &Favicon{
				Format: "png",
				Data:   make([]byte, MaxFaviconSize),
			},
		},
		{
			VaultID: "v",
			Title:   strings.Repeat("b", 220000),
			Favicon: &Favicon{
				Format: "svg",
				Data:   make([]byte, MaxFaviconSize),
			},
		},
	}
	result.Logins = large
	data, err = EncodeSearch(result)
	require.NoError(t, err)
	response, err = DecodeResponse(data)
	require.NoError(t, err)
	require.Len(t, response.Result.Search.Logins, 2)
	require.Nil(t, response.Result.Search.Logins[0].Favicon)
	require.False(t, response.Result.Search.Truncated)
	result.Logins = []Login{{
		VaultID: "v",
		Title:   "icon",
		Favicon: &Favicon{
			Format: "png",
			Data:   make([]byte, MaxFaviconSize+1),
		},
	}}
	data, err = EncodeSearch(result)
	require.NoError(t, err)
	response, err = DecodeResponse(data)
	require.NoError(t, err)
	require.Nil(t, response.Result.Search.Logins[0].Favicon)
	require.False(t, response.Result.Search.Truncated)
	result.Logins = large
	result.Logins[0].Title = strings.Repeat("a", 400000)
	data, err = EncodeSearch(result)
	require.NoError(t, err)
	response, err = DecodeResponse(data)
	require.NoError(t, err)
	require.Len(t, response.Result.Search.Logins, 1)
	require.True(t, response.Result.Search.Truncated)

	result.Logins = result.Logins[:1]
	result.Logins[0].Title = strings.Repeat("x", MaxResponseSize)
	data, err = EncodeSearch(result)
	require.NoError(t, err)
	response, err = DecodeResponse(data)
	require.NoError(t, err)
	require.Equal(t, CodeResponseTooLarge, response.Error.Code)
	result.Logins[0].Title = string([]byte{0xff})
	_, err = EncodeSearch(result)
	require.Error(t, err)
	result.Logins = nil
	result.Vaults[0].Name = strings.Repeat("x", MaxResponseSize)
	data, err = EncodeSearch(result)
	require.NoError(t, err)
	response, err = DecodeResponse(data)
	require.NoError(t, err)
	require.Equal(t, CodeResponseTooLarge, response.Error.Code)
}

// TestDecodeRequest checks valid and invalid browser requests.
func TestDecodeRequest(t *testing.T) {
	request, err := Decode([]byte(`{"action":"session.authorize","params":{}}`))
	require.NoError(t, err)
	require.Equal(t, ActionAuthorize, request.Action)

	for _, input := range []string{
		`{`,
		`{"action":"session.authorize","params":{"unexpected":true}}`,
		`{"action":"session.authorize","params":[]}`,
		`{"action":"session.authorize","params":null}`,
		`{"action":"session.authorize","params":{"x":1}}`,
		`{"action":"session.authorize","params":{},"extra":true}`,
		`{"action":false,"params":{}}`,
		`{"id":1,"action":"session.authorize","params":{}}`,
	} {
		_, err := Decode([]byte(input))
		require.ErrorIs(t, err, ErrInvalidRequest, input)
	}
}

// TestDecodeAuthorizeParams accepts only the supported browser labels and rejects malformed metadata.
func TestDecodeAuthorizeParams(t *testing.T) {
	for _, name := range []string{"Firefox", "Google Chrome", "Microsoft Edge", "Brave", "Ladybird", "Chromium-based browser", DefaultBrowserName, ""} {
		payload := `{"action":"session.authorize","params":{}}`
		want := DefaultBrowserName
		if name != "" {
			payload = `{"action":"session.authorize","params":{"browser_name":"` + name + `"}}`
			want = name
		}
		request, err := Decode([]byte(payload))
		require.NoError(t, err)
		params, err := DecodeAuthorizeParams(request)
		require.NoError(t, err)
		require.Equal(t, want, params.BrowserName)
	}

	for _, params := range []string{
		`{"browser_name":null}`,
		`{"browser_name":42}`,
		`{"browser_name":""}`,
		`{"browser_name":" Firefox"}`,
		`{"browser_name":"Firefox "}`,
		`{"browser_name":"Firefox\nAllow"}`,
		`{"browser_name":"Firefox\u202e"}`,
		`{"browser_name":"Unknown Browser"}`,
		`{"browser_name":"brave"}`,
		`{"browser_name":"ladybird"}`,
		`{"browser_name":"` + strings.Repeat("W", 40) + `"}`,
		`{"browser_name":"Firefox","browser_name":"Browser"}`,
		`{"browser_name":"Firefox","version":"123"}`,
		`{"browser_name":"` + strings.Repeat("W", 41) + `"}`,
	} {
		_, err := Decode([]byte(`{"action":"session.authorize","params":` + params + `}`))
		require.ErrorIs(t, err, ErrInvalidRequest, params)
	}
}

// TestDecodePreservesUnknownAction keeps unknown actions for agent error replies.
func TestDecodePreservesUnknownAction(t *testing.T) {
	request, err := Decode([]byte(`{"action":"future.action","params":{}}`))
	require.NoError(t, err)
	require.Equal(t, "future.action", request.Action)
}

// TestLoginGetProtocol validates typed get requests and prevents credential truncation.
func TestLoginGetProtocol(t *testing.T) {
	valid := `{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"fill","url":"https://example.com/login","fields":["username","password"]}}`
	request, err := Decode([]byte(valid))
	require.NoError(t, err)
	params, err := DecodeLoginGetParams(request)
	require.NoError(t, err)
	require.Equal(t, []string{LoginFieldUsername, LoginFieldPassword}, params.Fields)

	_, err = Decode([]byte(`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"copy","fields":["password"]}}`))
	require.NoError(t, err)

	for _, input := range []string{
		`{"action":"login.get","params":{"item_id":"item","mode":"copy","fields":["password"]}}`,
		`{"action":"login.get","params":{"vault_id":"vault","item_id":"","mode":"copy","fields":["password"]}}`,
		`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"other","fields":["password"]}}`,
		`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"copy","fields":[]}}`,
		`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"copy","fields":["password","password"]}}`,
		`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"copy","url":"https://example.com","fields":["password"]}}`,
		`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"copy","url":"","fields":["password"]}}`,
		`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"copy","url":null,"fields":["password"]}}`,
		`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"fill","fields":["password"]}}`,
		`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"fill","url":"https://example.com","fields":["password","notes"]}}`,
		`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"copy","fields":["password"],"extra":true}}`,
		`{"action":"login.get","params":{"vault_id":null,"item_id":"item","mode":"copy","fields":["password"]}}`,
		`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"copy","fields":null}}`,
		`{"action":"login.get","params":{"vault_id":"vault","item_id":"item","mode":"copy","fields":[null]}}`,
	} {
		_, err := Decode([]byte(input))
		require.ErrorIs(t, err, ErrInvalidRequest, input)
	}

	data, err := EncodeLoginGet(LoginGetResult{Password: "  secret\n"})
	require.NoError(t, err)
	response, err := DecodeResponse(data)
	require.NoError(t, err)
	require.Equal(t, "  secret\n", response.Result.Get.Password)
	_, err = EncodeLoginGet(LoginGetResult{})
	require.ErrorIs(t, err, ErrInvalidRequest)
	_, err = DecodeResponse([]byte(`{"result":{"username":""}}`))
	require.Error(t, err)
	data, err = EncodeLoginGet(LoginGetResult{Password: strings.Repeat("x", MaxResponseSize)})
	require.NoError(t, err)
	response, err = DecodeResponse(data)
	require.NoError(t, err)
	require.Equal(t, CodeResponseTooLarge, response.Error.Code)
	require.NotContains(t, string(data), strings.Repeat("x", 100))
}

// TestResponseRequiresExactlyOneValidOutcome checks that each reply has one
// result or error.
func TestResponseRequiresExactlyOneValidOutcome(t *testing.T) {
	payload, err := Encode(Response{Result: &Result{Authorized: true}})
	require.NoError(t, err)
	response, err := DecodeResponse(payload)
	require.NoError(t, err)
	require.True(t, response.Result.Authorized)

	for _, response := range []Response{
		{},
		{Result: &Result{Authorized: true}, Error: &ProtocolError{Code: CodeAuthorizationDenied}},
		{Result: &Result{Authorized: true, Get: &LoginGetResult{Password: "secret"}}},
		{Error: &ProtocolError{Code: "private detail"}},
	} {
		_, err := Encode(response)
		require.ErrorIs(t, err, ErrInvalidRequest)
	}
	_, err = DecodeResponse([]byte(`{"id":1,"result":{"authorized":true}}`))
	require.Error(t, err, "responses must reject the removed id field")
}

// TestLoginNewProtocol checks optional defaults and the complete encoded limit.
func TestLoginNewProtocol(t *testing.T) {
	// prefix starts a draft request without supplying any optional fields.
	const prefix = `{"action":"login.new","params":{"vault_id":"v"`
	for _, suffix := range []string{"", `,"title":"Login"`, `,"url":"https://example.org"`} {
		_, err := Decode([]byte(prefix + suffix + "}}"))
		require.NoError(t, err)
	}
	request, err := Decode([]byte(prefix + `,"title":" Sign in ","url":"https://EXAMPLE.org:443"}}`))
	require.NoError(t, err)
	params, err := DecodeLoginNewParams(request)
	require.NoError(t, err)
	require.Equal(t, LoginNewParams{
		VaultID: "v",
		Title: " Sign in ",
		URL: "https://example.org",
	}, params)
	for _, fields := range []string{
		``, `"vault_id":""`, `"vault_id":null`, `"vault_id":1`,
		`"vault_id":"v","item_id":"i"`, `"vault_id":"v","title":null`,
		`"vault_id":"v","title":false`, `"vault_id":"v","title":" "`,
		`"vault_id":"v","url":null`, `"vault_id":"v","url":42`,
		`"vault_id":"v","url":""`, `"vault_id":"v","url":"http://example.org"`,
		`"vault_id":"v","url":"https://example.org/login"`,
		`"vault_id":"v","url":"https://example.org?"`,
		`"vault_id":"v","url":"https://example.org#fragment"`,
	} {
		_, err := Decode([]byte(`{"action":"login.new","params":{` + fields + "}}"))
		require.ErrorIs(t, err, ErrInvalidRequest, fields)
	}
	full := prefix + `,"title":"`
	full += strings.Repeat("a", MaxRequestSize-len(full)-3) + `"}}`
	_, err = Decode([]byte(full))
	require.NoError(t, err)
	_, err = Decode([]byte(full + " "))
	require.ErrorIs(t, err, ErrInvalidRequest)
}

// TestLoginAddWebsiteProtocol rejects page URLs and ambiguous authorities.
func TestLoginAddWebsiteProtocol(t *testing.T) {
	// prefix starts a request whose params are supplied by each case.
	const prefix = `{"action":"login.add_website","params":`
	request, err := Decode([]byte(prefix + `{"vault_id":"v","item_id":"i","url":"https://[::ffff:c000:201]:443"}}`))
	require.NoError(t, err)
	params, err := DecodeLoginAddWebsiteParams(request)
	require.NoError(t, err)
	require.Equal(t, "https://[::ffff:192.0.2.1]", params.URL)
	for _, invalid := range []string{
		`{"vault_id":"v","item_id":"i"}`,
		`{"vault_id":"v","url":"https://example.org"}`,
		`{"item_id":"i","url":"https://example.org"}`,
		`{"vault_id":"","item_id":"i","url":"https://example.org"}`,
		`{"vault_id":"v","item_id":"","url":"https://example.org"}`,
		`{"vault_id":"v","item_id":"i","url":"https://example.org","extra":false}`,
	} {
		_, err := Decode([]byte(prefix + invalid + "}"))
		require.ErrorIs(t, err, ErrInvalidRequest)
	}
	for _, invalid := range []string{"", "http://x", "https://x/", "https://x/a", "https://x?", "https://x#", "https://x?q", "https://x#f", "https://user@x", "https://127.1", "https://x:65536"} {
		_, err := Decode([]byte(prefix + `{"vault_id":"v","item_id":"i","url":"` + invalid + `"}}`))
		require.ErrorIs(t, err, ErrInvalidRequest, invalid)
	}
}

// TestLoginViewProtocol checks that navigation accepts only a pair of saved IDs.
func TestLoginViewProtocol(t *testing.T) {
	request, err := Decode([]byte(`{"action":"login.view","params":{"vault_id":"v","item_id":"i"}}`))
	require.NoError(t, err)
	params, err := DecodeLoginViewParams(request)
	require.NoError(t, err)
	require.Equal(t, "v", params.VaultID)
	require.Equal(t, "i", params.ItemID)
	for _, invalid := range []string{
		`null`, `[]`, `{}`, `{"vault_id":"v"}`, `{"item_id":"i"}`,
		`{"vault_id":"","item_id":"i"}`, `{"vault_id":"v","item_id":""}`,
		`{"vault_id":"v","item_id":1}`, `{"vault_id":null,"item_id":"i"}`,
		`{"vault_id":"v","item_id":"i","url":"extra"}`,
		`{"vault_id":"v","item_id":"i","item_id":"j"}`,
	} {
		_, err := Decode([]byte(`{"action":"login.view","params":` + invalid + `}`))
		require.ErrorIs(t, err, ErrInvalidRequest)
	}
}
