// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package storage

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
)

func TestLoadLoginCodesBackfillsLegacySummariesAndSkipsKnownNonTOTP(t *testing.T) {
	store, vault := newItemStoreVault(t)
	login := storeCodeTestLogin(t, store, vault, "GitHub", true)
	plain := storeCodeTestLogin(t, store, vault, "Plain login", false)
	broken := storeCodeTestLogin(t, store, vault, "Unreadable login", false)
	id := vault.Accounts[0].ID
	root, err := store.openVaultRoot(id)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, root.Close()) })

	// Recreate the index written before hasTOTP was introduced.
	hashes := make(map[string]string)
	for index := range vault.Accounts[0].Items {
		summary := &vault.Accounts[0].Items[index]
		hashes[summary.ID] = testSummaryStateHash(t, vault, summary.ID)
		if summary.ID == broken.ID {
			continue
		}
		var metadata map[string]jsontext.Value
		require.NoError(t, json.Unmarshal(summary.Extensions[0], &metadata))
		delete(metadata, "hasTOTP")
		summary.Extensions[0], err = json.Marshal(metadata, json.Deterministic(true))
		require.NoError(t, err)
	}
	require.NoError(t, store.storeEncryptedInRoot(root, vaultFileName, vault.Key(), vault))
	require.NoError(t, root.WriteFile(itemRelativePath(broken.ID, hashes[broken.ID]), []byte("unreadable ciphertext"), 0o600))

	vault, err = store.LoadVault(id, vault.Key())
	require.NoError(t, err)
	for _, itemID := range []string{login.ID, plain.ID} {
		summary, found := vaultItemSummary(vault, itemID)
		require.True(t, found)
		status, err := model.LoginTOTPStatus(&summary)
		require.NoError(t, err)
		require.Equal(t, model.TOTPUnknown, status)
	}
	codes, err := store.LoadLoginCodes(t.Context(), vault)
	require.NoError(t, err, "an unreadable login indexed as having no TOTP must be skipped")
	require.Len(t, codes.Codes, 1)
	require.Equal(t, login.ID, codes.Codes[0].Summary.ID)
	require.NoError(t, store.checkVaultCurrent(vault), "background loading must leave the vault unchanged")
	require.Len(t, codes.discovered, 2)
	require.NoError(t, store.SaveLoginTOTPStatuses(vault, codes))

	vault, err = store.LoadVault(id, vault.Key())
	require.NoError(t, err)
	for _, summary := range vault.Accounts[0].Items {
		status, err := model.LoginTOTPStatus(&summary)
		require.NoError(t, err)
		if summary.ID == login.ID {
			require.Equal(t, model.TOTPPresent, status)
		} else {
			require.Equal(t, model.TOTPAbsent, status)
		}
		require.Empty(t, summary.Credentials)
		require.Equal(t, hashes[summary.ID], testSummaryStateHash(t, vault, summary.ID))
	}

	// An item backfilled as negative is skipped after reopening the vault.
	require.NoError(t, root.Remove(itemRelativePath(plain.ID, hashes[plain.ID])))
	codes, err = store.LoadLoginCodes(t.Context(), vault)
	require.NoError(t, err)
	require.Len(t, codes.Codes, 1)
	require.Equal(t, login.ID, codes.Codes[0].Summary.ID)
}

func TestStoreItemUpdatesLoginTOTPStatusAfterEdit(t *testing.T) {
	store, vault := newItemStoreVault(t)
	login := storeCodeTestLogin(t, store, vault, "GitHub", true)
	codes, err := store.LoadLoginCodes(t.Context(), vault)
	require.NoError(t, err)
	require.Len(t, codes.Codes, 1)

	credentials, err := model.DecodeCredentials(login.Credentials)
	require.NoError(t, err)
	require.GreaterOrEqual(t, credentials.TOTPIndex, 0)
	login.Credentials = slices.Delete(login.Credentials, credentials.TOTPIndex, credentials.TOTPIndex+1)
	require.NoError(t, store.StoreItem(vault, login))

	vault, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, found := vaultItemSummary(vault, login.ID)
	require.True(t, found)
	status, err := model.LoginTOTPStatus(&summary)
	require.NoError(t, err)
	require.Equal(t, model.TOTPAbsent, status)
	codes, err = store.LoadLoginCodes(t.Context(), vault)
	require.NoError(t, err)
	require.Empty(t, codes.Codes)
}

func storeCodeTestLogin(t *testing.T, store *FileStorage, vault *model.Vault, title string, withTOTP bool) *model.Item {
	t.Helper()
	item, err := model.NewLogin(title, "test@example.com", "synthetic-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	if withTOTP {
		require.NoError(t, item.SetTOTP(-1, cxf.TOTP{
			Type:      cxf.CredentialTypeTOTP,
			Secret:    "JBSWY3DPEHPK3PXP",
			Algorithm: "sha1",
			Period:    30,
			Digits:    6,
		}))
	}
	require.NoError(t, store.StoreItem(vault, item))
	return item
}
