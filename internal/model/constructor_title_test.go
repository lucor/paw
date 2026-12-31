// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/paw"
)

func TestConstructorsValidateTitle(t *testing.T) {
	key := validTestSSHKey(t)
	settings := PasswordSettings{Mode: paw.CustomPassword}
	for _, kind := range []string{"note", "password", "login", "ssh", "api", "card", "wifi"} {
		for _, titleCase := range []struct {
			name          string
			title         string
			wantCreateErr bool
			wantTitleErr  bool
		}{
			{name: "empty", title: "", wantTitleErr: true},
			{name: "whitespace-only", title: " \t\n", wantTitleErr: true},
			{name: "invalid-utf8", title: string([]byte{0xff}), wantCreateErr: true, wantTitleErr: true},
			{name: "valid-with-surrounding-whitespace", title: "  Valid title  "},
		} {
			t.Run(kind+"/"+titleCase.name, func(t *testing.T) {
				title := titleCase.title
				var item *Item
				var err error
				switch kind {
				case "note":
					item, err = NewNote(title, "")
				case "password":
					item, err = NewPassword(title, "", settings)
				case "login":
					item, err = NewLogin(title, "", "", settings)
				case "ssh":
					item, err = NewSSHKey(title, key, "", settings)
				case "api":
					item, err = NewAPIKey(title, cxf.APIKey{Type: cxf.CredentialTypeAPIKey})
				case "card":
					item, err = NewCreditCard(title, cxf.CreditCard{Type: cxf.CredentialTypeCreditCard})
				case "wifi":
					item, err = NewWiFi(title, cxf.WiFi{Type: cxf.CredentialTypeWiFi})
				}
				if titleCase.wantCreateErr {
					require.Error(t, err)
					require.Nil(t, item)
				} else {
					require.NoError(t, err)
					require.Equal(t, title, item.Title)
					require.NoError(t, item.Validate())
				}
				if titleCase.wantTitleErr {
					require.Error(t, ValidateItemTitle(title))
				} else {
					require.NoError(t, ValidateItemTitle(title))
				}
			})
		}
	}
}
