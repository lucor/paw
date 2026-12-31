// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package storage

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"os"
	"runtime"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/test"
)

func TestLoadVaultMigratesMissingPeriodsAndRetriesUnreadableLogins(t *testing.T) {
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
	brokenPath := itemRelativePath(broken.ID, hashes[broken.ID])
	original, err := root.ReadFile(brokenPath)
	require.NoError(t, err)
	require.NoError(t, root.WriteFile(brokenPath, []byte("unreadable ciphertext"), 0o600))
	require.NoError(t, root.WriteFile(itemRelativePath(skipped.ID, hashes[skipped.ID]), []byte("unreadable ciphertext"), 0o600))

	vault, err = store.ReadVault(id, vault.Key())
	require.NoError(t, err)
	for _, itemID := range []string{login.ID, plain.ID, broken.ID} {
		summary, found := vaultItemSummary(vault, itemID)
		require.True(t, found)
		_, indexed, err := model.LoginTOTPPeriod(&summary)
		require.NoError(t, err)
		require.False(t, indexed)
	}
	codes, err := store.LoadLoginCodes(t.Context(), vault)
	require.NoError(t, err)
	require.Empty(t, codes.Codes, "Codes must not perform the migration")
	require.NoError(t, store.checkVaultCurrent(vault), "background loading must leave the vault unchanged")

	vault, err = store.LoadVault(id, vault.Key())
	require.NoError(t, err)
	require.NoError(t, store.checkVaultCurrent(vault))
	codes, err = store.LoadLoginCodes(t.Context(), vault)
	require.NoError(t, err)
	require.Len(t, codes.Codes, 1)
	require.Equal(t, login.ID, codes.Codes[0].Summary.ID)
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

	require.NoError(t, root.WriteFile(brokenPath, original, 0o600))
	vault, err = store.LoadVault(id, vault.Key())
	require.NoError(t, err)
	require.NoError(t, store.checkVaultCurrent(vault))
	repaired, found := vaultItemSummary(vault, broken.ID)
	require.True(t, found)
	period, indexed, err := model.LoginTOTPPeriod(&repaired)
	require.NoError(t, err)
	require.True(t, indexed)
	require.EqualValues(t, 30, period)

	// An item backfilled as negative is skipped after reopening the vault.
	require.NoError(t, root.Remove(itemRelativePath(plain.ID, hashes[plain.ID])))
	codes, err = store.LoadLoginCodes(t.Context(), vault)
	require.NoError(t, err)
	require.Len(t, codes.Codes, 2)
	require.ElementsMatch(t, []string{login.ID, broken.ID}, []string{codes.Codes[0].Summary.ID, codes.Codes[1].Summary.ID})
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

func TestLoadVaultRetriesTOTPPeriodMigrationAfterWriteFailure(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("vault commit permission failure requires a non-root Unix process")
	}
	store, vault := newItemStoreVault(t)
	id := vault.Accounts[0].ID
	login := storeCodeTestLogin(t, store, vault, "Legacy", 45)
	plain := storeCodeTestLogin(t, store, vault, "Plain", 0)
	path := vaultPath(store, id)
	test.WriteUnindexedLogins(t, path, vault, login.ID, plain.ID)
	before, err := os.ReadFile(path)
	require.NoError(t, err)

	// Leave the storage lock and encrypted items accessible, but prevent
	// the atomic vault writer from staging its replacement in this directory.
	dir := vaultRootPath(store, id)
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { require.NoError(t, os.Chmod(dir, 0o700)) })
	loaded, err := store.LoadVault(id, vault.Key())
	require.NoError(t, err)
	require.NotNil(t, loaded.Key())
	unchanged, err := os.ReadFile(path)
	require.NoError(t, err)
	require.True(t, bytes.Equal(before, unchanged))
	for _, itemID := range []string{login.ID, plain.ID} {
		summary, found := vaultItemSummary(loaded, itemID)
		require.True(t, found)
		period, indexed, err := model.LoginTOTPPeriod(&summary)
		require.NoError(t, err)
		require.False(t, indexed, "a failed write must not publish periods in memory")
		require.Zero(t, period)
	}

	require.NoError(t, os.Chmod(dir, 0o700))
	migrated, err := store.LoadVault(id, loaded.Key())
	require.NoError(t, err)
	require.NoError(t, store.checkVaultCurrent(migrated))
	after, err := os.ReadFile(path)
	require.NoError(t, err)
	require.False(t, bytes.Equal(before, after))
	saved, err := store.ReadVault(id, vault.Key())
	require.NoError(t, err)
	for itemID, want := range map[string]uint16{
		login.ID: 45,
		plain.ID: 0,
	} {
		summary, found := vaultItemSummary(saved, itemID)
		require.True(t, found)
		period, indexed, err := model.LoginTOTPPeriod(&summary)
		require.NoError(t, err)
		require.True(t, indexed, "a zero period must also be persisted")
		require.Equal(t, want, period)
	}
	_, err = store.LoadVault(id, vault.Key())
	require.NoError(t, err)
	reopened, err := os.ReadFile(path)
	require.NoError(t, err)
	require.True(t, bytes.Equal(after, reopened), "an indexed vault must not be rewritten")
}

func TestLoadVaultMigratesOnlyOnceWhenWritable(t *testing.T) {
	store, vault := newItemStoreVault(t)
	id := vault.Accounts[0].ID
	login := storeCodeTestLogin(t, store, vault, "Legacy", 30)
	plain := storeCodeTestLogin(t, store, vault, "Plain", 0)
	root, err := store.openVaultRoot(id)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, root.Close()) })
	test.WriteUnindexedLogins(t, vaultPath(store, id), vault, login.ID, plain.ID)
	before, err := root.ReadFile(vaultFileName)
	require.NoError(t, err)

	lock, err := store.acquireStorageLock()
	require.NoError(t, err)
	busy, err := store.LoadVault(id, vault.Key())
	require.NoError(t, lock.Close())
	require.NoError(t, err)
	require.NoError(t, store.checkVaultCurrent(busy))
	unchanged, err := root.ReadFile(vaultFileName)
	require.NoError(t, err)
	require.True(t, bytes.Equal(before, unchanged))

	migrated, err := store.LoadVault(id, vault.Key())
	require.NoError(t, err)
	require.NoError(t, store.checkVaultCurrent(migrated))
	after, err := root.ReadFile(vaultFileName)
	require.NoError(t, err)
	require.False(t, bytes.Equal(before, after))
	for _, summary := range migrated.Accounts[0].Items {
		period, indexed, err := model.LoginTOTPPeriod(&summary)
		require.NoError(t, err)
		require.True(t, indexed)
		if summary.ID == login.ID {
			require.EqualValues(t, 30, period)
		} else {
			require.Zero(t, period)
		}
	}
	// A stale copy from a read-only unlock cannot replace the migrated vault.
	require.ErrorIs(t, store.migrateLoginTOTPPeriods(root, busy), ErrStaleVault)
	_, err = store.LoadVault(id, vault.Key())
	require.NoError(t, err)
	reopened, err := root.ReadFile(vaultFileName)
	require.NoError(t, err)
	require.True(t, bytes.Equal(after, reopened), "an indexed vault must not be rewritten")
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
