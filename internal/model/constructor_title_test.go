// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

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
	for _, kind := range []string{"note", "password", "login", "ssh", "api", "card"} {
		for _, titleCase := range []struct {
			name  string
			title string
		}{
			{name: "empty", title: ""},
			{name: "whitespace-only", title: " \t\n"},
			{name: "invalid-utf8", title: string([]byte{0xff})},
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
				}
				if title == "  Valid title  " {
					require.NoError(t, err)
					require.Equal(t, title, item.Title)
					require.NoError(t, item.Validate())
				} else {
					require.Error(t, err)
					require.Nil(t, item)
				}
			})
		}
	}
}
