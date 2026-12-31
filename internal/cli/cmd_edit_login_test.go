// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"context"
	"encoding/json/jsontext"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/stretchr/testify/require"
	urfave "github.com/urfave/cli/v3"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/test"
)

func TestRepeatedURLFlagCommandLifecycle(t *testing.T) {
	var got []string
	var present bool
	cmd := &urfave.Command{
		Name: "example",
		Flags: []urfave.Flag{&repeatedStringFlag{
			Name: "url",
		}},
		Action: func(_ context.Context, command *urfave.Command) error {
			present = command.IsSet("url")
			got = append([]string(nil), command.StringSlice("url")...)
			return nil
		},
	}
	for _, testCase := range []struct {
		args []string
		want []string
		set  bool
	}{
		{args: []string{"example", "--url", "first,a", "--url", "second,b"}, want: []string{"first,a", "second,b"}, set: true},
		{args: []string{"example"}},
		{args: []string{"example", "--url="}, want: []string{""}, set: true},
		{args: []string{"example", "--url", "last,c"}, want: []string{"last,c"}, set: true},
	} {
		require.NoError(t, cmd.Run(t.Context(), testCase.args))
		require.Equal(t, testCase.set, present)
		require.Equal(t, testCase.want, got)
	}
}

func TestAddLoginWebsitePromptCancellationDoesNotStore(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = testInteractivePrompter(t, "", "")
	base.prompter.runForm = func(*huh.Form) error { return errCanceled }
	_, _, err := executeSubcommand(t, []string{
		"add", "--session", "active", "login", "--generate-password", "--username", "alice", "Personal", "Cancelled",
	}, newAddCommand, base, "")
	require.ErrorIs(t, err, errCanceled)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	_, err = loaded.FindItem("Cancelled", model.LoginItemType)
	require.Error(t, err)
}

func TestEditLoginWebsitePromptCancellationDoesNotPersist(t *testing.T) {
	base, vault := addTestCommand(t)
	item := newCLIWebsiteLogin(t, "Example")
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "")
	formCount := 0
	base.prompter.runForm = func(form *huh.Form) error {
		formCount++
		if formCount == 1 {
			form.Init()
			form.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
			return nil
		}
		return errCanceled
	}
	_, _, err := executeSubcommand(t, []string{"edit", "--session", "active", "Personal/login/Example"}, newEditCommand, base, "")
	require.ErrorIs(t, err, errCanceled)
	updated := loadLoginForCLI(t, base, vault, "Example")
	require.Equal(t, item.Scope.URLs, updated.Scope.URLs)
	require.Equal(t, item.Credentials, updated.Credentials)
	require.Equal(t, item.ModifiedAt, updated.ModifiedAt)
}

func TestEditLoginInteractiveUsernamePresence(t *testing.T) {
	for _, testCase := range []struct {
		name           string
		initial        string
		submitted      string
		usernameAbsent bool
	}{
		{
			name:           "leave absent username empty",
			usernameAbsent: true,
		},
		{
			name: "leave existing empty username unchanged",
		},
		{
			name:           "fill absent username",
			submitted:      "alice",
			usernameAbsent: true,
		},
		{
			name:      "change existing username",
			initial:   "alice",
			submitted: "bob",
		},
		{
			name:    "clear existing username",
			initial: "alice",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item := newCLIWebsiteLogin(t, "Example")
			item.Credentials[0] = test.BasicAuthCredentialFixture(t, testCase.initial, "old-password", testCase.usernameAbsent)
			original, _, err := item.BasicAuth()
			require.NoError(t, err)
			totp := jsontext.Value(`{"type":"totp","secret":"JBSWY3DPEHPK3PXP","algorithm":"sha256","period":45,"digits":8,"future":{"keep":true}}`)
			item.Credentials = append(item.Credentials, totp)
			require.NoError(t, base.storage.StoreItem(vault, item))

			// Edit item details, decline password, note, TOTP secret and TOTP settings changes, then save.
			base.prompter = testInteractivePrompter(t, "1\n\nn\nn\nn\nn\n4\n", "https://changed.example")
			runForm := base.prompter.runForm
			usernamePromptSeen := false
			base.prompter.runForm = func(form *huh.Form) error {
				form.Init()
				if !strings.Contains(form.View(), "Username") {
					return runForm(form)
				}
				usernamePromptSeen = true
				form.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnd}))
				for range testCase.initial {
					form.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyBackspace}))
				}
				if testCase.submitted != "" {
					form.Update(tea.PasteMsg{Content: testCase.submitted})
				}
				form.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
				return nil
			}
			_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/login/Example"}, newEditCommand, base, "")
			require.NoError(t, err)
			require.True(t, usernamePromptSeen)

			updated := loadLoginForCLI(t, base, vault, "Example")
			require.Equal(t, []string{"https://changed.example"}, loginURLs(updated))
			require.Len(t, updated.Credentials, 2)
			require.Equal(t, totp, updated.Credentials[1])
			credential, index, err := updated.BasicAuth()
			require.NoError(t, err)
			require.Equal(t, original.Password, credential.Password)
			if testCase.usernameAbsent && testCase.submitted == "" {
				require.Nil(t, credential.Username)
				return
			}
			require.NotNil(t, credential.Username)
			require.Equal(t, testCase.submitted, credential.Username.Value)
			if testCase.usernameAbsent {
				require.Equal(t, cxf.FieldTypeString, credential.Username.FieldType)
			} else {
				test.AssertUsernameMetadata(t, *credential.Username, updated.Credentials[index])
			}
		})
	}
}

func TestEditLoginExplicitEmptyURLSuppressesPrompt(t *testing.T) {
	base, vault := addTestCommand(t)
	item := newCLIWebsiteLogin(t, "Example")
	require.NoError(t, base.storage.StoreItem(vault, item))
	base.prompter = testInteractivePrompter(t, "")
	base.prompter.runForm = func(*huh.Form) error {
		t.Fatal("an explicit --url flag must suppress the interactive edit")
		return nil
	}
	_, _, err := executeSubcommand(t, []string{"edit", "--session", "active", "--url=", "Personal/login/Example"}, newEditCommand, base, "")
	require.NoError(t, err)
	updated := loadLoginForCLI(t, base, vault, "Example")
	require.Empty(t, loginURLs(updated))
}

func TestAddLoginStoresRepeatedWebsiteURLs(t *testing.T) {
	base, vault := addTestCommand(t)
	args := []string{
		"add", "--session", "active", "login", "--generate-password",
		"--url", "example.com/path,part", "--url", "auth.example.com",
		"--username", "alice", "Personal", "Example", "--tag", "one,two",
	}
	_, _, err := executeSubcommand(t, args, newAddCommand, base, "")
	require.NoError(t, err)
	item := loadLoginForCLI(t, base, vault, "Example")
	require.Equal(t, []string{"https://example.com/path,part", "https://auth.example.com"}, item.Scope.URLs)
	require.Equal(t, []string{"one", "two"}, item.Tags)
}

// TestAddLoginRejectsWebsiteUserinfo checks that invalid flags leave the vault untouched.
func TestAddLoginRejectsWebsiteUserinfo(t *testing.T) {
	base, vault := addTestCommand(t)
	const website = "https://url-user:synthetic-url-password@example.com"
	_, _, err := executeSubcommand(t, []string{
		"add", "--session", "active", "login", "--generate-password",
		"--url", "example.com", "--url", website, "--username", "alice", "Personal", "Example",
	}, newAddCommand, base, "")
	require.ErrorContains(t, err, "website must not contain a username or password")
	require.NotContains(t, err.Error(), "synthetic-url-password")
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	_, err = loaded.FindItem("Example", model.LoginItemType)
	require.Error(t, err)
}

func TestLoginWebsiteFlagsUseStandardCLIHelp(t *testing.T) {
	for _, testCase := range []struct {
		name string
		args []string
	}{
		{
			name: "add login",
			args: []string{"add", "login", "--help"},
		},
		{
			name: "edit",
			args: []string{"edit", "--help"},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			output, _, err := executeSubcommand(t, testCase.args, func(base *command) *urfave.Command {
				if testCase.name == "add login" {
					return newAddCommand(base)
				}
				return newEditCommand(base)
			}, &command{}, "")
			require.NoError(t, err)
			require.Contains(t, output, "--url string")
			require.Contains(t, output, "repeat")
		})
	}
}

// TestEditLoginWebsiteFlagsReplaceClearAndPreserve checks persisted edits to imported websites.
func TestEditLoginWebsiteFlagsReplaceClearAndPreserve(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		flags      []string
		wantURLs   []string
		wantUser   string
		stdin      string
		wantSecret string
	}{
		{
			name:       "omitted preserves",
			flags:      []string{"--username", "bob"},
			wantURLs:   []string{"http://imported.example/login", importedCLIWebsite, "https://secondary.example"},
			wantUser:   "bob",
			wantSecret: "old-password",
		},
		{
			name:       "replace with commas and password",
			flags:      []string{"--url", "example.com/a,b", "--url", "login.example.com", "--username", "bob", "--password-stdin"},
			wantURLs:   []string{"https://example.com/a,b", "https://login.example.com"},
			wantUser:   "bob",
			wantSecret: "new-password",
			stdin:      "new-password\n",
		},
		{
			name:       "clear explicitly",
			flags:      []string{"--url="},
			wantURLs:   []string{},
			wantUser:   "alice",
			wantSecret: "old-password",
		},
		{
			name:       "unchanged imported URLs",
			flags:      []string{"--url", "http://imported.example/login", "--url", importedCLIWebsite, "--url", "https://secondary.example"},
			wantURLs:   []string{"http://imported.example/login", importedCLIWebsite, "https://secondary.example"},
			wantUser:   "alice",
			wantSecret: "old-password",
		},
		{
			name:       "reordered imported URLs",
			flags:      []string{"--url", importedCLIWebsite, "--url", "https://secondary.example", "--url", "http://imported.example/login"},
			wantURLs:   []string{importedCLIWebsite, "https://secondary.example", "http://imported.example/login"},
			wantUser:   "alice",
			wantSecret: "old-password",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item := newCLIWebsiteLogin(t, "Example")
			require.NoError(t, base.storage.StoreItem(vault, item))
			args := append([]string{"edit", "--session", "active"}, testCase.flags...)
			args = append(args, "Personal/login/Example")
			_, _, err := executeSubcommand(t, args, newEditCommand, base, testCase.stdin)
			require.NoError(t, err)
			updated := loadLoginForCLI(t, base, vault, "Example")
			require.Equal(t, testCase.wantURLs, loginURLs(updated))
			credential, _, err := updated.BasicAuth()
			require.NoError(t, err)
			require.Equal(t, testCase.wantUser, credential.Username.Value)
			require.Equal(t, testCase.wantSecret, credential.Password.Value)
		})
	}
}

// TestEditLoginWebsiteErrorsDoNotPersist checks that invalid website edits leave the stored item unchanged.
func TestEditLoginWebsiteErrorsDoNotPersist(t *testing.T) {
	for _, testCase := range []struct {
		name string
		urls []string
		err  string
	}{
		{
			name: "HTTP",
			urls: []string{"http://new.example"},
			err:  "website must use HTTPS",
		},
		{
			name: "duplicate",
			urls: []string{"example.com", "https://example.com"},
			err:  "duplicate website address",
		},
		{
			name: "malformed URL",
			urls: []string{"new.example", "%"},
			err:  "enter a valid website address",
		},
		{
			name: "additional imported occurrence",
			urls: []string{importedCLIWebsite, importedCLIWebsite},
			err:  "website must not contain a username or password",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item := newCLIWebsiteLogin(t, "Example")
			require.NoError(t, base.storage.StoreItem(vault, item))
			before := loadLoginForCLI(t, base, vault, "Example")
			args := []string{"edit", "--session", "active", "--username", "unsaved"}
			for _, url := range testCase.urls {
				args = append(args, "--url", url)
			}
			args = append(args, "Personal/login/Example")
			_, _, err := executeSubcommand(t, args, newEditCommand, base, "")
			require.EqualError(t, err, testCase.err)
			updated := loadLoginForCLI(t, base, vault, "Example")
			require.Equal(t, before, updated)
		})
	}
}

func TestEditLoginWebsiteDoesNotPersistWhenPasswordInputFails(t *testing.T) {
	base, vault := addTestCommand(t)
	item := newCLIWebsiteLogin(t, "Example")
	require.NoError(t, base.storage.StoreItem(vault, item))
	_, _, err := executeSubcommand(t, []string{
		"edit", "--session", "active", "--url", "new.example", "--password-stdin", "Personal/login/Example",
	}, newEditCommand, base, "")
	require.Error(t, err)
	updated := loadLoginForCLI(t, base, vault, "Example")
	require.Equal(t, item.Scope.URLs, updated.Scope.URLs)
	require.Equal(t, item.Credentials, updated.Credentials)
}

func TestEditLoginWebsiteNoOpDoesNotCreateHistory(t *testing.T) {
	base, vault := addTestCommand(t)
	item, err := model.NewLogin("Example", "alice", "old-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, item.SetLoginWebsites([]string{"example.com", "secondary.example"}))
	require.NoError(t, base.storage.StoreItem(vault, item))
	_, _, err = executeSubcommand(t, []string{
		"edit", "--session", "active", "--url", "https://example.com", "--url", "https://secondary.example",
		"Personal/login/Example",
	}, newEditCommand, base, "")
	require.NoError(t, err)
	updated := loadLoginForCLI(t, base, vault, "Example")
	history, err := updated.History()
	require.NoError(t, err)
	require.Empty(t, history.Entries)

	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--url", "https://changed.example", "Personal/login/Example"}, newEditCommand, base, "")
	require.NoError(t, err)
	updated = loadLoginForCLI(t, base, vault, "Example")
	history, err = updated.History()
	require.NoError(t, err)
	require.Len(t, history.Entries, 1)
	require.Equal(t, []string{"https://example.com", "https://secondary.example"}, history.Entries[0].Item.Scope.URLs)
}

func TestEditURLRejectsUnsupportedItemsAndPreservesAPIKeyComma(t *testing.T) {
	base, vault := addTestCommand(t)
	password, err := model.NewPassword("Secret", "value", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	require.NoError(t, base.storage.StoreItem(vault, password))
	_, _, err = executeSubcommand(t, []string{"edit", "--url", "https://example.test", "Personal/password/Secret"}, newEditCommand, base, "")
	require.ErrorContains(t, err, "--url is only supported")

	apiKey := apiKeyTestItem(t, "Service", "key")
	require.NoError(t, base.storage.StoreItem(vault, apiKey))
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--url", "https://ignored.example", "--url", "https://api.example.test/a,b", "Personal/api_key/Service"}, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Service", model.APIKeyItemType)
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	credential, _, err := updated.APIKey()
	require.NoError(t, err)
	require.Equal(t, "https://api.example.test/a,b", credential.URL.Value)
}

// importedCLIWebsite is a retained website that authoring validation would reject.
const importedCLIWebsite = "HTTPS://url-user:url-password@IMPORTED.example:443/Login"

// newCLIWebsiteLogin creates a login with imported and current website values.
func newCLIWebsiteLogin(t *testing.T, name string) *model.Item {
	t.Helper()
	item, err := model.NewLogin(name, "alice", "old-password", model.PasswordSettings{Mode: paw.CustomPassword})
	require.NoError(t, err)
	item.Scope = &cxf.CredentialScope{
		URLs:        []string{"http://imported.example/login", importedCLIWebsite, "https://secondary.example"},
		AndroidApps: []cxf.AndroidAppID{},
	}
	return item
}

func loadLoginForCLI(t *testing.T, base *command, vault *model.Vault, name string) *model.Item {
	t.Helper()
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem(name, model.LoginItemType)
	require.NoError(t, err)
	item, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	return item
}

func loginURLs(item *model.Item) []string {
	if item.Scope == nil {
		return nil
	}
	return item.Scope.URLs
}
