// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
)

func TestSummaryMetadataReadsStoredFavicon(t *testing.T) {
	summary := &cxf.Item{Extensions: []jsontext.Value{
		jsontext.Value(`{"name":"paw.pm/item","type":8,"favicon":{"format":"svg","data":"aWNvbg=="},"future":"opaque"}`),
	}}
	metadata, err := SummaryMetadata(summary)
	require.NoError(t, err)
	require.Equal(t, LoginItemType, metadata.Type)
	require.Equal(t, "svg", metadata.Favicon.Format)
	require.Equal(t, []byte("icon"), metadata.Favicon.Data)
	_, err = SummaryMetadata(nil)
	require.Error(t, err)
}

func TestLoginTOTPPeriod(t *testing.T) {
	for _, tt := range []struct {
		name     string
		metadata string
		period   uint16
		indexed  bool
	}{
		{
			name:     "login with TOTP",
			metadata: `{"name":"paw.pm/item","type":8,"totpPeriod":90}`,
			period:   90,
			indexed:  true,
		},
		{
			name:     "login without TOTP",
			metadata: `{"name":"paw.pm/item","type":8,"totpPeriod":0}`,
			indexed:  true,
		},
		{
			name:     "login without an indexed period",
			metadata: `{"name":"paw.pm/item","type":8}`,
		},
		{
			name:     "old boolean does not supply a period",
			metadata: `{"name":"paw.pm/item","type":8,"hasTOTP":false}`,
		},
		{
			name:     "note without a period",
			metadata: `{"name":"paw.pm/item","type":2}`,
			indexed:  true,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			summary := &cxf.Item{Extensions: []jsontext.Value{jsontext.Value(tt.metadata)}}
			period, indexed, err := LoginTOTPPeriod(summary)
			require.NoError(t, err)
			require.Equal(t, tt.period, period)
			require.Equal(t, tt.indexed, indexed)
		})
	}
	_, _, err := LoginTOTPPeriod(&cxf.Item{})
	require.Error(t, err)
}

// TestItemJSONPreservesOpaqueData checks edits retain unknown CXF and Paw data.
func TestItemJSONPreservesOpaqueData(t *testing.T) {
	source := cxf.Item{
		ID:          "AAAAAAAAAAAAAAAAAAAAAA",
		Title:       "Example",
		Credentials: []jsontext.Value{jsontext.Value(`{"type":"future-credential","secret":"opaque"}`)},
		Extensions: []jsontext.Value{
			jsontext.Value(`{"name":"paw.pm/item","type":2,"favicon":{"host":"old.example"},"future":{"counter":9007199254740993}}`),
			jsontext.Value(`{"name":"example.com/future","secret":"opaque"}`),
		},
	}
	encoded, err := json.Marshal(source, json.Deterministic(true))
	require.NoError(t, err)

	var item Item
	require.NoError(t, json.Unmarshal(encoded, &item))
	require.Equal(t, NoteItemType, item.Metadata.Type)
	require.Equal(t, &Favicon{Host: "old.example"}, item.Metadata.Favicon)

	item.Metadata.Type = LoginItemType
	item.Metadata.Favicon = &Favicon{Host: "new.example"}
	item.Metadata.AddToAgent = true
	encoded, err = json.Marshal(&item, json.Deterministic(true))
	require.NoError(t, err)

	var decoded cxf.Item
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	require.Equal(t, source.Credentials, decoded.Credentials)
	require.Len(t, decoded.Extensions, 2)
	require.JSONEq(t, `{"name":"paw.pm/item","type":8,"favicon":{"host":"new.example"},"addToAgent":true,"future":{"counter":9007199254740993}}`, string(decoded.Extensions[0]))
	require.JSONEq(t, string(source.Extensions[1]), string(decoded.Extensions[1]))
}

// TestItemAddToAgentRoundTrip checks the SSH agent flag follows item metadata.
func TestItemAddToAgentRoundTrip(t *testing.T) {
	var item Item
	require.NoError(t, json.Unmarshal([]byte(`{"id":"AQ","title":"Key","credentials":[],"extensions":[{"name":"paw.pm/item","type":16,"future":"keep"}]}`), &item))
	require.False(t, item.Metadata.AddToAgent)
	item.Metadata.AddToAgent = true
	encoded, err := json.Marshal(&item, json.Deterministic(true))
	require.NoError(t, err)
	var decoded Item
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	require.True(t, decoded.Metadata.AddToAgent)
	decoded.Metadata.AddToAgent = false
	encoded, err = json.Marshal(&decoded, json.Deterministic(true))
	require.NoError(t, err)
	require.NotContains(t, string(encoded), `"addToAgent"`)
	require.Contains(t, string(encoded), `"future":"keep"`)
}

// TestItemUnmarshalRejectsInvalidMetadata checks Paw extension requirements.
func TestItemUnmarshalRejectsInvalidMetadata(t *testing.T) {
	for _, test := range []struct {
		name       string
		extensions string
		want       string
	}{
		{name: "missing", want: "missing Paw item metadata"},
		{name: "duplicate", extensions: `[{"name":"paw.pm/item","type":2},{"name":"paw.pm/item","type":2}]`, want: "duplicate Paw item metadata"},
		{name: "invalid type", extensions: `[{"name":"paw.pm/item","type":99}]`, want: "invalid Paw item metadata"},
		{name: "missing type", extensions: `[{"name":"paw.pm/item"}]`, want: "invalid Paw item metadata"},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := `{"id":"AAAAAAAAAAAAAAAAAAAAAA","title":"Example","credentials":[]`
			if test.extensions != "" {
				data += `,"extensions":` + test.extensions
			}
			data += `}`
			var item Item
			err := json.Unmarshal([]byte(data), &item)
			require.ErrorContains(t, err, test.want)
		})
	}
}

// TestItemUnmarshalIsAtomic checks failed decoding leaves the receiver unchanged.
func TestItemUnmarshalIsAtomic(t *testing.T) {
	item := Item{
		Item:     cxf.Item{ID: "AQEBAQEBAQEBAQEBAQEBAQ", Title: "Existing", Credentials: []jsontext.Value{}},
		Metadata: ItemMetadata{Type: NoteItemType},
	}

	err := json.Unmarshal([]byte(`{"id":"AAAAAAAAAAAAAAAAAAAAAA","title":"Changed","credentials":[],"extensions":[{"name":"paw.pm/item","type":99}]}`), &item)

	require.Error(t, err)
	require.Equal(t, "Existing", item.Title)
	require.Equal(t, NoteItemType, item.Metadata.Type)
}

// TestItemMarshalForms checks metadata edits for pointers and maps of pointers.
func TestItemMarshalForms(t *testing.T) {
	for _, existingExtension := range []bool{false, true} {
		item := Item{
			Item:     cxf.Item{ID: "AQ", Title: "Example", Credentials: []jsontext.Value{}},
			Metadata: ItemMetadata{Type: LoginItemType},
		}
		if existingExtension {
			item.Extensions = []jsontext.Value{jsontext.Value(`{"name":"paw.pm/item","type":2}`)}
		}
		for _, test := range []struct {
			name   string
			value  any
			nested bool
		}{
			{name: "pointer", value: &item},
			{name: "map", value: map[string]*Item{"item": &item}, nested: true},
		} {
			t.Run(test.name, func(t *testing.T) {
				encoded, err := json.Marshal(test.value, json.Deterministic(true))
				require.NoError(t, err)
				if test.nested {
					var entries map[string]jsontext.Value
					require.NoError(t, json.Unmarshal(encoded, &entries))
					encoded = entries["item"]
				}
				var decoded Item
				require.NoError(t, json.Unmarshal(encoded, &decoded))
				require.Equal(t, LoginItemType, decoded.Metadata.Type)
			})
		}
		// Encoding must not replace the original raw extension or add one in place.
		if existingExtension {
			require.JSONEq(t, `{"name":"paw.pm/item","type":2}`, string(item.Extensions[0]))
		} else {
			require.Nil(t, item.Extensions)
		}
	}
}

// TestItemFaviconPreservesUnknownFields checks icon edits keep future fields.
func TestItemFaviconPreservesUnknownFields(t *testing.T) {
	for _, test := range []struct {
		name    string
		favicon *Favicon
	}{
		{name: "unchanged", favicon: &Favicon{Host: "example.com", Data: []byte("icon"), Format: "png"}},
		{name: "edited", favicon: &Favicon{Host: "new.example"}},
		{name: "cleared fields", favicon: &Favicon{}},
		{name: "removed"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var item Item
			require.NoError(t, json.Unmarshal([]byte(`{"id":"AQ","title":"Example","credentials":[],"extensions":[{"name":"paw.pm/item","type":2,"favicon":{"host":"example.com","data":"aWNvbg==","format":"png","future":9007199254740993}}]}`), &item))
			item.Metadata.Favicon = test.favicon
			encoded, err := json.Marshal(&item, json.Deterministic(true))
			require.NoError(t, err)

			var decoded Item
			require.NoError(t, json.Unmarshal(encoded, &decoded))
			require.Equal(t, test.favicon, decoded.Metadata.Favicon)
			var extension map[string]jsontext.Value
			require.NoError(t, json.Unmarshal(decoded.Extensions[0], &extension))
			if test.favicon == nil {
				require.NotContains(t, extension, "favicon")
				return
			}
			var fields map[string]jsontext.Value
			require.NoError(t, json.Unmarshal(extension["favicon"], &fields))
			require.Equal(t, "9007199254740993", string(fields["future"]))
			require.Equal(t, test.favicon.Host != "", fields["host"] != nil)
			require.Equal(t, len(test.favicon.Data) != 0, fields["data"] != nil)
			require.Equal(t, test.favicon.Format != "", fields["format"] != nil)
		})
	}
}

// TestItemSummaryProjectsPublicFields checks vault summaries omit credentials and unrelated extensions.
func TestItemSummaryProjectsPublicFields(t *testing.T) {
	creationAt := uint64(10)
	modifiedAt := uint64(20)
	subtitle := "Work account"
	favorite := true
	item := Item{
		Item: cxf.Item{
			ID:         "AAAAAAAAAAAAAAAAAAAAAA",
			CreationAt: &creationAt,
			ModifiedAt: &modifiedAt,
			Title:      "GitHub",
			Subtitle:   &subtitle,
			Favorite:   &favorite,
			Scope: &cxf.CredentialScope{
				URLs:        []string{"https://github.com"},
				AndroidApps: []cxf.AndroidAppID{},
			},
			Credentials: []jsontext.Value{jsontext.Value(`{"type":"note","content":{"fieldType":"string","value":"private content"}}`)},
			Tags:        []string{"work"},
			Extensions: []jsontext.Value{
				jsontext.Value(`{"name":"paw.pm/item","type":4,"private":"extension secret"}`),
				jsontext.Value(`{"name":"example.com/future","secret":"unknown secret"}`),
			},
		},
		Metadata: ItemMetadata{
			Type:    NoteItemType,
			Favicon: &Favicon{Host: "github.com", Data: []byte("icon"), Format: "png"},
		},
	}

	summary, err := item.Summary()
	require.NoError(t, err)
	require.Equal(t, item.ID, summary.ID)
	require.Equal(t, item.CreationAt, summary.CreationAt)
	require.Equal(t, item.ModifiedAt, summary.ModifiedAt)
	require.Equal(t, item.Title, summary.Title)
	require.Equal(t, item.Subtitle, summary.Subtitle)
	require.Equal(t, item.Scope, summary.Scope)
	require.NotNil(t, summary.Credentials)
	require.Empty(t, summary.Credentials)
	require.Nil(t, summary.Favorite)
	require.Equal(t, []string{"work"}, summary.Tags)
	require.Len(t, summary.Extensions, 1)
	require.JSONEq(t, `{"name":"paw.pm/item","type":2,"favicon":{"host":"github.com","data":"aWNvbg==","format":"png"}}`, string(summary.Extensions[0]))

	encoded, err := json.Marshal(summary, json.Deterministic(true))
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "private content")
	require.NotContains(t, string(encoded), "extension secret")
	require.NotContains(t, string(encoded), "unknown secret")
	require.NotContains(t, string(encoded), `"favorite"`)
	require.Contains(t, string(encoded), `"tags":["work"]`)

	item.Title = "GitHub work"
	renamed, err := item.Summary()
	require.NoError(t, err)
	require.Equal(t, summary.ID, renamed.ID)
	require.Equal(t, "GitHub work", renamed.Title)

	summary.Scope.URLs[0] = "https://example.com"
	require.Equal(t, "https://github.com", item.Scope.URLs[0])
}

func TestLoginSummaryDerivesSubtitleFromFirstBasicAuth(t *testing.T) {
	first := jsontext.Value(`{"type":"basic-auth","username":{"fieldType":"string","value":"first-user"}}`)
	second := jsontext.Value(`{"type":"basic-auth","username":{"fieldType":"string","value":"second-user"}}`)
	totp := jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha1","period":30,"digits":6,"username":"totp-user"}`)
	for _, tt := range []struct {
		name        string
		credentials []jsontext.Value
		want        *string
		wantPeriod  uint16
		wantError   string
	}{
		{
			name:        "first BasicAuth username",
			credentials: []jsontext.Value{first, second},
			want:        ptr("first-user"),
		},
		{
			name:        "TOTP before BasicAuth",
			credentials: []jsontext.Value{totp, first, second},
			want:        ptr("first-user"),
			wantPeriod:  30,
		},
		{
			name:        "first BasicAuth username missing",
			credentials: []jsontext.Value{jsontext.Value(`{"type":"basic-auth"}`), second},
		},
		{
			name:        "first BasicAuth username empty",
			credentials: []jsontext.Value{jsontext.Value(`{"type":"basic-auth","username":{"fieldType":"string","value":""}}`), second},
		},
		{
			name:        "no credentials",
			credentials: []jsontext.Value{},
		},
		{
			name:        "TOTP without BasicAuth",
			credentials: []jsontext.Value{totp},
			wantPeriod:  30,
		},
		{
			name:        "invalid TOTP still fails validation",
			credentials: []jsontext.Value{first, totp, jsontext.Value(`{"type":"totp"}`)},
			wantError:   "invalid CXF item",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			originalSubtitle := "Original CXF subtitle"
			item := Item{
				Item: cxf.Item{
					ID:          "AAAAAAAAAAAAAAAAAAAAAA",
					Title:       "Example",
					Subtitle:    &originalSubtitle,
					Credentials: tt.credentials,
				},
				Metadata: ItemMetadata{Type: LoginItemType},
			}
			summary, err := item.Summary()
			if tt.wantError != "" {
				require.ErrorContains(t, err, tt.wantError)
				require.Nil(t, summary)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, summary.Subtitle)
			require.Equal(t, ptr("Original CXF subtitle"), item.Subtitle)
			period, indexed, err := LoginTOTPPeriod(summary)
			require.NoError(t, err)
			require.True(t, indexed)
			require.Equal(t, tt.wantPeriod, period)
		})
	}
}

func TestLoginSummaryIndexesPeriodOfFirstTOTP(t *testing.T) {
	for _, tt := range []struct {
		name   string
		first  jsontext.Value
		period uint16
	}{
		{
			name:   "sha1",
			first:  jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha1","period":30,"digits":6}`),
			period: 30,
		},
		{
			name:   "sha256",
			first:  jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha256","period":45,"digits":8}`),
			period: 45,
		},
		{
			name:   "first period outside editor range",
			first:  jsontext.Value(`{"type":"totp","secret":"jbswy3dpehpk3pxp","algorithm":"sha512","period":90,"digits":8}`),
			period: 90,
		},
		{
			name:  "first period is zero",
			first: jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha1","period":0,"digits":6}`),
		},
		{
			name:  "first algorithm is unsupported",
			first: jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha3","period":30,"digits":6}`),
		},
		{
			name:  "first algorithm is uppercase",
			first: jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"SHA1","period":30,"digits":6}`),
		},
		{
			name:  "first algorithm is mixed case",
			first: jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"Sha256","period":30,"digits":6}`),
		},
		{
			name:  "first digit count is unusable",
			first: jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha1","period":30,"digits":11}`),
		},
		{
			name:  "first secret is empty",
			first: jsontext.Value(`{"type":"totp","secret":"","algorithm":"sha1","period":30,"digits":6}`),
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			second := jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha1","period":45,"digits":6}`)
			item := &Item{
				Item: cxf.Item{
					ID:          "AQ",
					Title:       "Example",
					Credentials: []jsontext.Value{tt.first.Clone(), second.Clone()},
				},
				Metadata: ItemMetadata{Type: LoginItemType},
			}
			before, err := item.StateHash()
			require.NoError(t, err)
			summary, err := item.Summary()
			require.NoError(t, err)
			period, indexed, err := LoginTOTPPeriod(summary)
			require.NoError(t, err)
			require.True(t, indexed)
			require.Equal(t, tt.period, period)
			require.Empty(t, summary.Credentials)
			require.NotContains(t, string(summary.Extensions[0]), "hasTOTP")
			require.Equal(t, []jsontext.Value{tt.first, second}, item.Credentials)
			after, err := item.StateHash()
			require.NoError(t, err)
			require.Equal(t, before, after)
		})
	}

	note, err := NewNote("Note", "Example")
	require.NoError(t, err)
	summary, err := note.Summary()
	require.NoError(t, err)
	require.NotContains(t, string(summary.Extensions[0]), "totpPeriod")
}

// TestItemSummaryRejectsInvalidItem checks invalid items cannot produce summaries.
func TestItemSummaryRejectsInvalidItem(t *testing.T) {
	var item *Item
	summary, err := item.Summary()
	require.ErrorContains(t, err, "item is nil")
	require.Nil(t, summary)
}

func TestItemSummaryCopiesTags(t *testing.T) {
	item, err := NewNote("Example", "body")
	require.NoError(t, err)
	item.Tags = []string{"Work", "personal", "Work"}
	summary, err := item.Summary()
	require.NoError(t, err)
	require.Equal(t, item.Tags, summary.Tags)
	summary.Tags[0] = "changed"
	require.Equal(t, []string{"Work", "personal", "Work"}, item.Tags)

	encoded, err := json.Marshal(summary, json.Deterministic(true))
	require.NoError(t, err)
	var decoded cxf.Item
	require.NoError(t, json.Unmarshal(encoded, &decoded))
	require.Equal(t, []string{"changed", "personal", "Work"}, decoded.Tags)

	item.Tags = nil
	emptySummary, err := item.Summary()
	require.NoError(t, err)
	require.Nil(t, emptySummary.Tags)
}
