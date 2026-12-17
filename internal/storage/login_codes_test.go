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

func TestLoadLoginCodesBackfillsPeriodsAndSkipsIndexedZero(t *testing.T) {
	store, vault := newItemStoreVault(t)
	login := storeCodeTestLogin(t, store, vault, "GitHub", 90)
	plain := storeCodeTestLogin(t, store, vault, "Plain login", 0)
	broken := storeCodeTestLogin(t, store, vault, "Unreadable unindexed login", 30)
	skipped := storeCodeTestLogin(t, store, vault, "Unreadable login indexed with zero", 0)
	id := vault.Accounts[0].ID
	root, err := store.openVaultRoot(id)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, root.Close()) })

	hashes := make(map[string]string)
	for index := range vault.Accounts[0].Items {
		summary := &vault.Accounts[0].Items[index]
		hashes[summary.ID] = testSummaryStateHash(t, vault, summary.ID)
		if summary.ID == skipped.ID {
			continue
		}
		var metadata map[string]jsontext.Value
		require.NoError(t, json.Unmarshal(summary.Extensions[0], &metadata))
		delete(metadata, "totpPeriod")
		metadata["hasTOTP"] = jsontext.Value("false")
		metadata["future"] = jsontext.Value(`"preserved"`)
		summary.Extensions[0], err = json.Marshal(metadata, json.Deterministic(true))
		require.NoError(t, err)
	}
	require.NoError(t, store.storeEncryptedInRoot(root, vaultFileName, vault.Key(), vault))
	require.NoError(t, root.WriteFile(itemRelativePath(broken.ID, hashes[broken.ID]), []byte("unreadable ciphertext"), 0o600))
	require.NoError(t, root.WriteFile(itemRelativePath(skipped.ID, hashes[skipped.ID]), []byte("unreadable ciphertext"), 0o600))

	vault, err = store.LoadVault(id, vault.Key())
	require.NoError(t, err)
	for _, itemID := range []string{login.ID, plain.ID, broken.ID} {
		summary, found := vaultItemSummary(vault, itemID)
		require.True(t, found)
		_, indexed, err := model.LoginTOTPPeriod(&summary)
		require.NoError(t, err)
		require.False(t, indexed)
	}
	codes, err := store.LoadLoginCodes(t.Context(), vault)
	require.ErrorContains(t, err, broken.ID)
	require.NotContains(t, err.Error(), skipped.ID)
	require.Len(t, codes.Codes, 1)
	require.Equal(t, login.ID, codes.Codes[0].Summary.ID)
	require.NoError(t, store.checkVaultCurrent(vault), "background loading must leave the vault unchanged")
	require.Len(t, codes.discovered, 2)
	require.NoError(t, store.SaveLoginTOTPPeriods(vault, codes))

	vault, err = store.LoadVault(id, vault.Key())
	require.NoError(t, err)
	for _, summary := range vault.Accounts[0].Items {
		period, indexed, err := model.LoginTOTPPeriod(&summary)
		require.NoError(t, err)
		require.Equal(t, summary.ID != broken.ID, indexed)
		if summary.ID == login.ID {
			require.Equal(t, uint16(90), period)
		} else {
			require.Zero(t, period)
		}
		if summary.ID == login.ID || summary.ID == plain.ID {
			require.NotContains(t, string(summary.Extensions[0]), "hasTOTP")
			require.Contains(t, string(summary.Extensions[0]), `"future":"preserved"`)
		}
		require.Empty(t, summary.Credentials)
		require.Equal(t, hashes[summary.ID], testSummaryStateHash(t, vault, summary.ID))
	}
	reopened, err := store.LoadItem(vault, login.ID)
	require.NoError(t, err)
	require.Equal(t, login.Credentials, reopened.Credentials)

	// An item backfilled as negative is skipped after reopening the vault.
	require.NoError(t, root.Remove(itemRelativePath(plain.ID, hashes[plain.ID])))
	codes, err = store.LoadLoginCodes(t.Context(), vault)
	require.ErrorContains(t, err, broken.ID)
	require.NotContains(t, err.Error(), plain.ID)
	require.Len(t, codes.Codes, 1)
	require.Equal(t, login.ID, codes.Codes[0].Summary.ID)
}

func TestStoreItemUpdatesLoginTOTPPeriodAfterEdit(t *testing.T) {
	store, vault := newItemStoreVault(t)
	login := storeCodeTestLogin(t, store, vault, "GitHub", 30)
	codes, err := store.LoadLoginCodes(t.Context(), vault)
	require.NoError(t, err)
	require.Len(t, codes.Codes, 1)

	credentials, err := model.DecodeCredentials(login.Credentials)
	require.NoError(t, err)
	require.GreaterOrEqual(t, credentials.TOTPIndex, 0)
	credentials.TOTP.Period = 90
	require.NoError(t, login.SetTOTP(credentials.TOTPIndex, *credentials.TOTP))
	require.NoError(t, store.StoreItem(vault, login))

	vault, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, found := vaultItemSummary(vault, login.ID)
	require.True(t, found)
	period, indexed, err := model.LoginTOTPPeriod(&summary)
	require.NoError(t, err)
	require.True(t, indexed)
	require.Equal(t, uint16(90), period)

	login.Credentials = slices.Delete(login.Credentials, credentials.TOTPIndex, credentials.TOTPIndex+1)
	require.NoError(t, store.StoreItem(vault, login))

	vault, err = store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, found = vaultItemSummary(vault, login.ID)
	require.True(t, found)
	period, indexed, err = model.LoginTOTPPeriod(&summary)
	require.NoError(t, err)
	require.True(t, indexed)
	require.Zero(t, period)
	codes, err = store.LoadLoginCodes(t.Context(), vault)
	require.NoError(t, err)
	require.Empty(t, codes.Codes)
}

func TestSaveLoginTOTPPeriodsIgnoresDiscoveryFromChangedItem(t *testing.T) {
	store, vault := newItemStoreVault(t)
	login := storeCodeTestLogin(t, store, vault, "GitHub", 30)
	root, err := store.openVaultRoot(vault.Accounts[0].ID)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, root.Close()) })

	clearPeriod := func() {
		summary := &vault.Accounts[0].Items[0]
		var metadata map[string]jsontext.Value
		require.NoError(t, json.Unmarshal(summary.Extensions[0], &metadata))
		delete(metadata, "totpPeriod")
		summary.Extensions[0], err = json.Marshal(metadata, json.Deterministic(true))
		require.NoError(t, err)
		require.NoError(t, store.storeEncryptedInRoot(root, vaultFileName, vault.Key(), vault))
	}
	clearPeriod()
	codes, err := store.LoadLoginCodes(t.Context(), vault)
	require.NoError(t, err)
	period, found := codes.DiscoveredTOTPPeriod(login.ID)
	require.True(t, found)
	require.Equal(t, uint16(30), period)

	stale, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	login.Title = "Updated login"
	require.NoError(t, store.StoreItem(vault, login))
	require.ErrorIs(t, store.SaveLoginTOTPPeriods(stale, codes), ErrStaleVault)
	clearPeriod()
	_, current := codes.PeriodForSummary(vault.Accounts[0].Items[0])
	require.False(t, current)
	require.NoError(t, store.SaveLoginTOTPPeriods(vault, codes))

	reopened, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, found := vaultItemSummary(reopened, login.ID)
	require.True(t, found)
	_, indexed, err := model.LoginTOTPPeriod(&summary)
	require.NoError(t, err)
	require.False(t, indexed, "an obsolete discovery cannot index the new item version")
}

func TestRestoreItemRegeneratesLoginTOTPPeriod(t *testing.T) {
	store, vault := newItemStoreVault(t)
	login := storeCodeTestLogin(t, store, vault, "GitHub", 30)
	original, err := store.LoadItem(vault, login.ID)
	require.NoError(t, err)
	proposed, err := store.LoadItem(vault, login.ID)
	require.NoError(t, err)
	credentials, err := model.DecodeCredentials(proposed.Credentials)
	require.NoError(t, err)
	credentials.TOTP.Period = 90
	require.NoError(t, proposed.SetTOTP(credentials.TOTPIndex, *credentials.TOTP))
	updated, changed, err := model.PrepareItemEdit(original, proposed, 100, 100)
	require.NoError(t, err)
	require.True(t, changed)
	require.NoError(t, store.StoreItem(vault, updated))
	history, err := updated.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 1)

	restored, changed, err := store.RestoreItem(vault, login.ID, 0, &history.Entries[0], 101)
	require.NoError(t, err)
	require.True(t, changed)
	require.Equal(t, original.Credentials, restored.Credentials)
	reopened, err := store.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, found := vaultItemSummary(reopened, login.ID)
	require.True(t, found)
	period, indexed, err := model.LoginTOTPPeriod(&summary)
	require.NoError(t, err)
	require.True(t, indexed)
	require.Equal(t, uint16(30), period)
}

func storeCodeTestLogin(t *testing.T, store *FileStorage, vault *model.Vault, title string, period uint16) *model.Item {
	t.Helper()
	item, err := model.NewLogin(title, "test@example.com", "synthetic-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	if period != 0 {
		require.NoError(t, item.SetTOTP(-1, cxf.TOTP{
			Type:      cxf.CredentialTypeTOTP,
			Secret:    "JBSWY3DPEHPK3PXP",
			Algorithm: "sha1",
			Period:    period,
			Digits:    6,
		}))
	}
	require.NoError(t, store.StoreItem(vault, item))
	return item
}
