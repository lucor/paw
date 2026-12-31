// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package model_test

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/test"
)

func TestSSHCommentPreservesCXFMetadataAndKey(t *testing.T) {
	private, public := test.NewCompositeSSHKey(t)
	credential, err := model.EncodeSSHKey(private, ssh.KeyAlgoMLDSA44Ed25519, "initial")
	require.NoError(t, err)
	raw := test.SSHKeyCredentialFixture(t, credential)
	item := &model.Item{Credentials: []jsontext.Value{raw}}
	require.NoError(t, item.SetSSHKeyComment(0, "updated"))
	var before, after map[string]jsontext.Value
	require.NoError(t, json.Unmarshal(raw, &before))
	require.NoError(t, json.Unmarshal(item.Credentials[0], &after))
	delete(before, "keyComment")
	delete(after, "keyComment")
	require.Equal(t, before, after)
	updated, err := item.SSHKey()
	require.NoError(t, err)
	privateText, publicText, fingerprint, err := model.FormatSSHKey(updated)
	require.NoError(t, err)
	parsed, comment, _, rest, err := ssh.ParseAuthorizedKey([]byte(publicText))
	require.NoError(t, err)
	require.Equal(t, public.Marshal(), parsed.Marshal())
	require.Equal(t, "updated", comment)
	require.Empty(t, rest)
	require.Equal(t, ssh.FingerprintSHA256(public), fingerprint)
	parsedPrivate, err := ssh.ParseRawPrivateKey([]byte(privateText))
	require.NoError(t, err)
	require.True(t, private.Equal(parsedPrivate))
}
