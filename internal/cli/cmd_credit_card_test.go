// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/stretchr/testify/require"
	urfave "github.com/urfave/cli/v3"
	"go.lucor.dev/cxf"
	"go.lucor.dev/paw/internal/model"
)

func TestAddCreditCardInteractiveTypeSuggestions(t *testing.T) {
	for _, tc := range []struct {
		name   string
		input  string
		accept bool
		want   string
	}{
		{name: "suggestion", input: "Vis", accept: true, want: "Visa"},
		{name: "arbitrary", input: "  My CARD  ", want: "  My CARD  "},
		{name: "empty", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			base.prompter = testInteractivePrompter(t, "\n\n\nn\n")
			base.prompter.readPassword = func() ([]byte, error) { return nil, nil }
			runForm := base.prompter.runForm
			count := 0
			base.prompter.runForm = func(form *huh.Form) error {
				count++
				if count != 2 {
					return runForm(form)
				}
				form.Init()
				require.Contains(t, form.View(), "Card type")
				form.Update(tea.KeyPressMsg(tea.Key{Text: tc.input}))
				if tc.accept {
					form.Update(tea.KeyPressMsg(tea.Key{Code: 'e', Mod: tea.ModCtrl}))
				}
				form.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
				return nil
			}
			_, _, err := executeSubcommand(t, []string{"add", "--session", "active", "credit-card", "Personal", "Card"}, newAddCommand, base, "")
			require.NoError(t, err)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loaded.FindItem("Card", model.CreditCardItemType)
			require.NoError(t, err)
			item, err := base.storage.LoadItem(loaded, summary.ID)
			require.NoError(t, err)
			card, _, err := item.CreditCard()
			require.NoError(t, err)
			if tc.want == "" {
				require.Nil(t, card.CardType)
			} else {
				require.Equal(t, tc.want, card.CardType.Value)
			}
		})
	}
}

func TestEditCreditCardInteractiveTypeSuggestion(t *testing.T) {
	for _, tc := range []struct {
		name  string
		field *cxf.EditableField
		input string
		want  string
	}{
		{name: "ordinary", field: &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Vis"}, want: "Visa"},
		{name: "absent", input: "Vis", want: "Visa"},
		{name: "concealed", field: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "Vis"}, want: "Visa"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item := creditCardTestItem(t, "Card")
			card, index, err := item.CreditCard()
			require.NoError(t, err)
			card.CardType = tc.field
			require.NoError(t, item.SetCreditCard(index, card))
			require.NoError(t, base.storage.StoreItem(vault, item))
			base.prompter = testInteractivePrompter(t, "1\n\nn\n\n\nn\nn\n4\n")
			runForm := base.prompter.runForm
			seen := false
			base.prompter.runForm = func(form *huh.Form) error {
				form.Init()
				if !strings.Contains(form.View(), "Card type (:clear removes it)") {
					return runForm(form)
				}
				seen = true
				if tc.input != "" {
					form.Update(tea.KeyPressMsg(tea.Key{Text: tc.input}))
				}
				form.Update(tea.KeyPressMsg(tea.Key{Code: 'e', Mod: tea.ModCtrl}))
				form.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
				return nil
			}
			_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "Personal/credit_card/Card"}, newEditCommand, base, "")
			require.NoError(t, err)
			require.True(t, seen)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			updated, err := base.storage.LoadItem(loaded, item.ID)
			require.NoError(t, err)
			card, _, err = updated.CreditCard()
			require.NoError(t, err)
			require.Equal(t, tc.want, card.CardType.Value)
		})
	}
}

func TestEditCreditCardInteractiveType(t *testing.T) {
	for _, tc := range []struct {
		name      string
		fieldType string
		answer    string
		want      string
		clear     bool
	}{
		{name: "keep arbitrary", fieldType: "string", want: "  Private Type  "},
		{name: "replace", fieldType: "string", answer: "Other Card", want: "Other Card"},
		{name: "replace concealed", fieldType: "concealed-string", answer: "Other Card", want: "Other Card"},
		{name: "clear", fieldType: "string", answer: ":clear", clear: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item := creditCardTestItem(t, "Card")
			item.Credentials[0] = jsontext.Value(`{"type":"credit-card","cardType":{"fieldType":"` + tc.fieldType + `","value":"  Private Type  ","label":"Issuer","futureField":{"keep":true}},"futureCredential":{"keep":true}}`)
			require.NoError(t, base.storage.StoreItem(vault, item))
			base.prompter = testInteractivePrompter(t, "1\n\nn\n\n"+tc.answer+"\n\nn\nn\n4\n")
			_, _, err := executeSubcommand(t, []string{"edit", "--session", "active", "Personal/credit_card/Card"}, newEditCommand, base, "")
			require.NoError(t, err)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			updated, err := base.storage.LoadItem(loaded, item.ID)
			require.NoError(t, err)
			card, _, err := updated.CreditCard()
			require.NoError(t, err)
			if tc.clear {
				require.Nil(t, card.CardType)
			} else {
				require.Equal(t, tc.want, card.CardType.Value)
				require.Equal(t, tc.fieldType, card.CardType.FieldType)
				require.Equal(t, "Issuer", card.CardType.Label)
				require.Contains(t, string(updated.Credentials[0]), `"futureField":{"keep":true}`)
			}
			require.Contains(t, string(updated.Credentials[0]), `"futureCredential":{"keep":true}`)
		})
	}
}

func TestAddCreditCardFlagsAndSensitiveStdin(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		args  []string
		input string
		want  cxf.CreditCard
	}{
		{
			name:  "number",
			args:  []string{"add", "--session", "active", "credit-card", "--number-stdin", "Personal", "Card"},
			input: "0012-3400\n",
			want: cxf.CreditCard{
				Type:   cxf.CredentialTypeCreditCard,
				Number: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "00123400"},
			},
		},
		{
			name:  "verification number",
			args:  []string{"add", "--session", "active", "credit-card", "--verification-number-stdin", "Personal", "Card"},
			input: "0012-3400\n",
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "0012-3400"},
			},
		},
		{
			name:  "PIN",
			args:  []string{"add", "--session", "active", "credit-card", "--pin-stdin", "Personal", "Card"},
			input: "0012-3400\n",
			want: cxf.CreditCard{
				Type: cxf.CredentialTypeCreditCard,
				PIN:  &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "0012-3400"},
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			base.prompter = testInteractivePrompter(t, "")
			base.prompter.readPassword = func() ([]byte, error) {
				t.Fatal("unexpected Credit Card prompt")
				return nil, nil
			}
			base.prompter.runForm = func(*huh.Form) error {
				t.Fatal("unexpected interactive form")
				return nil
			}
			_, _, err := executeSubcommand(t, testCase.args, newAddCommand, base, testCase.input)
			require.NoError(t, err)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loaded.FindItem("Card", model.CreditCardItemType)
			require.NoError(t, err)
			item, err := base.storage.LoadItem(loaded, summary.ID)
			require.NoError(t, err)
			card, _, err := item.CreditCard()
			require.NoError(t, err)
			require.Equal(t, testCase.want, card)
		})
	}
}

func TestAddCreditCardStdinSkipsPromptsAndKeepsSuppliedFields(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		input    string
		wantType *cxf.EditableField
	}{
		{
			name:  "card type omitted",
			args:  []string{"add", "--session", "active", "credit-card", "--number-stdin", "--full-name", "Alice", "--expiry-date", "2031-09", "Personal", "Card"},
			input: "00001234\n",
		},
		{
			name:     "arbitrary card type",
			args:     []string{"add", "--session", "active", "credit-card", "--number-stdin", "--full-name", "Alice", "--card-type", "Custom Network", "--expiry-date", "2031-09", "Personal", "Card"},
			input:    "00001234\n",
			wantType: &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Custom Network"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			base.prompter = testInteractivePrompter(t, "")
			base.prompter.readPassword = func() ([]byte, error) {
				t.Fatal("unexpected Credit Card prompt")
				return nil, nil
			}
			base.prompter.runForm = func(*huh.Form) error {
				t.Fatal("unexpected interactive form")
				return nil
			}
			_, _, err := executeSubcommand(t, tc.args, newAddCommand, base, tc.input)
			require.NoError(t, err)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loaded.FindItem("Card", model.CreditCardItemType)
			require.NoError(t, err)
			item, err := base.storage.LoadItem(loaded, summary.ID)
			require.NoError(t, err)
			card, _, err := item.CreditCard()
			require.NoError(t, err)
			require.Equal(t, "00001234", card.Number.Value)
			require.Equal(t, "Alice", card.FullName.Value)
			require.Equal(t, "2031-09", card.ExpiryDate.Value)
			require.Equal(t, tc.wantType, card.CardType)
			require.Nil(t, card.VerificationNumber)
			require.Nil(t, card.PIN)
			require.Nil(t, card.ValidFrom)
		})
	}
}

func TestAddCreditCardAllowsAllFieldsToBeAbsent(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = newPrompter(strings.NewReader(""), io.Discard)
	_, _, err := executeSubcommand(t, []string{"add", "--session", "active", "credit-card", "Personal", "Empty"}, newAddCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Empty", model.CreditCardItemType)
	require.NoError(t, err)
	item, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	card, _, err := item.CreditCard()
	require.NoError(t, err)
	require.Nil(t, card.Number)
	require.Nil(t, card.FullName)
	require.Nil(t, card.CardType)
	require.Nil(t, card.VerificationNumber)
	require.Nil(t, card.PIN)
	require.Nil(t, card.ExpiryDate)
	require.Nil(t, card.ValidFrom)
}

func TestCreditCardScriptedFieldsAndDateValidation(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = newPrompter(strings.NewReader(""), io.Discard)
	_, _, err := executeSubcommand(t, []string{"add", "--session", "active", "credit-card", "--full-name", "Alice", "--card-type", "Visa", "--expiry-date", "2030-07", "--valid-from", "2025-02", "Personal", "Card"}, newAddCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Card", model.CreditCardItemType)
	require.NoError(t, err)
	item, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	card, _, err := item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "Alice", card.FullName.Value)
	require.Equal(t, "Visa", card.CardType.Value)
	require.Equal(t, "2030-07", card.ExpiryDate.Value)
	require.Equal(t, "2025-02", card.ValidFrom.Value)
	require.Equal(t, cxf.FieldTypeString, card.FullName.FieldType)
	require.Equal(t, cxf.FieldTypeString, card.CardType.FieldType)
	require.Equal(t, cxf.FieldTypeYearMonth, card.ExpiryDate.FieldType)
	require.Equal(t, cxf.FieldTypeYearMonth, card.ValidFrom.FieldType)
}

func TestEditCreditCardInvalidDateUpdatesPreservePersistedState(t *testing.T) {
	for _, testCase := range []struct {
		name string
		args []string
	}{
		{
			name: "expiry date",
			args: []string{"edit", "--session", "active", "--expiry-date=2030-13", "Personal/credit_card/Card"},
		},
		{
			name: "valid from",
			args: []string{"edit", "--session", "active", "--valid-from=2030-13", "Personal/credit_card/Card"},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			base.prompter = newPrompter(strings.NewReader(""), io.Discard)
			item := creditCardTestItem(t, "Card")
			require.NoError(t, base.storage.StoreItem(vault, item))
			originalCredential := append(jsontext.Value(nil), item.Credentials[0]...)
			originalModified := *item.ModifiedAt
			originalHistory, err := item.History()
			require.NoError(t, err)
			_, _, err = executeSubcommand(t, testCase.args, newEditCommand, base, "")
			require.ErrorContains(t, err, "invalid year-month")
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			persisted, err := base.storage.LoadItem(loaded, item.ID)
			require.NoError(t, err)
			require.Equal(t, originalCredential, persisted.Credentials[0])
			require.Equal(t, originalModified, *persisted.ModifiedAt)
			updatedHistory, err := persisted.History()
			require.NoError(t, err)
			require.Equal(t, originalHistory.Entries, updatedHistory.Entries)
		})
	}
}

func TestAddCreditCardRejectsInvalidYearMonthDates(t *testing.T) {
	for _, testCase := range []struct {
		name string
		args []string
	}{
		{
			name: "expiry date",
			args: []string{"add", "--session", "active", "credit-card", "--expiry-date=2030-13", "Personal", "Invalid"},
		},
		{
			name: "valid from",
			args: []string{"add", "--session", "active", "credit-card", "--valid-from=2030-13", "Personal", "Invalid"},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			base.prompter = newPrompter(strings.NewReader(""), io.Discard)
			_, _, err := executeSubcommand(t, testCase.args, newAddCommand, base, "")
			require.Error(t, err)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			_, err = loaded.FindItem("Invalid", model.CreditCardItemType)
			require.Error(t, err)
		})
	}
}

func TestAddCreditCardInteractivePrimaryAndAdditionalFields(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = testInteractivePrompter(t, "Alice\nVisa\n2030-07\ny\nPIN\n2029-01\n")
	passwords := []string{"0012-3400", "456", "PIN"}
	base.prompter.readPassword = func() ([]byte, error) {
		value := passwords[0]
		passwords = passwords[1:]
		return []byte(value), nil
	}
	_, _, err := executeSubcommand(t, []string{"add", "--session", "active", "credit-card", "Personal", "Card"}, newAddCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Card", model.CreditCardItemType)
	require.NoError(t, err)
	item, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	card, _, err := item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "00123400", card.Number.Value)
	require.Equal(t, "Alice", card.FullName.Value)
	require.Equal(t, "Visa", card.CardType.Value)
	require.Equal(t, "2030-07", card.ExpiryDate.Value)
	require.Equal(t, "456", card.VerificationNumber.Value)
	require.Equal(t, "PIN", card.PIN.Value)
	require.Equal(t, "2029-01", card.ValidFrom.Value)
	require.Equal(t, cxf.FieldTypeString, card.FullName.FieldType)
	require.Equal(t, cxf.FieldTypeString, card.CardType.FieldType)
	require.Equal(t, cxf.FieldTypeConcealedString, card.Number.FieldType)
	require.Equal(t, cxf.FieldTypeConcealedString, card.VerificationNumber.FieldType)
	require.Equal(t, cxf.FieldTypeConcealedString, card.PIN.FieldType)
	require.Equal(t, cxf.FieldTypeYearMonth, card.ExpiryDate.FieldType)
	require.Equal(t, cxf.FieldTypeYearMonth, card.ValidFrom.FieldType)
}

func TestAddCreditCardExplicitFlagsTakePrecedenceInteractively(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = testInteractivePrompter(t, "Mastercard\nn\n")
	passwords := []string{"001234", "321"}
	base.prompter.readPassword = func() ([]byte, error) {
		value := passwords[0]
		passwords = passwords[1:]
		return []byte(value), nil
	}
	_, _, err := executeSubcommand(t, []string{
		"add", "--session", "active", "credit-card", "--full-name", "Flag name", "--expiry-date", "2031-09", "Personal", "Card",
	}, newAddCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	summary, err := loaded.FindItem("Card", model.CreditCardItemType)
	require.NoError(t, err)
	item, err := base.storage.LoadItem(loaded, summary.ID)
	require.NoError(t, err)
	card, _, err := item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "Flag name", card.FullName.Value)
	require.Equal(t, "Mastercard", card.CardType.Value)
	require.Equal(t, "2031-09", card.ExpiryDate.Value)
}

func TestAddInteractiveSelectionIncludesCreditCard(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = testInteractivePrompter(t, "1\ntest vault password\n6\nCard\n\n\n\nn\n")
	passwords := []string{"", ""}
	base.prompter.readPassword = func() ([]byte, error) {
		value := passwords[0]
		passwords = passwords[1:]
		return []byte(value), nil
	}
	_, _, err := executeSubcommand(t, []string{"add", "--session", "active"}, newAddCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	_, err = loaded.FindItem("Card", model.CreditCardItemType)
	require.NoError(t, err)
}

func TestCreditCardRejectsUnsupportedAndMultipleStdinFlags(t *testing.T) {
	for _, testCase := range []struct {
		name        string
		constructor func(*command) *urfave.Command
		args        []string
		wantErr     string
	}{
		{
			name:        "add sensitive flags are mutually exclusive",
			constructor: newAddCommand,
			args:        []string{"add", "--session", "active", "credit-card", "--number-stdin", "--pin-stdin", "Personal", "Card"},
			wantErr:     "stdin-consuming options cannot be combined",
		},
		{
			name:        "edit sensitive flags are mutually exclusive",
			constructor: newEditCommand,
			args:        []string{"edit", "--session", "active", "--number-stdin", "--verification-number-stdin", "Personal/credit_card/Card"},
			wantErr:     "stdin-consuming options cannot be combined",
		},
		{
			name:        "Credit Card fields reject other item types",
			constructor: newEditCommand,
			args:        []string{"edit", "--session", "active", "--full-name", "Alice", "Personal/login/Item"},
			wantErr:     "Credit Card flags are only supported for Credit Card items",
		},
		{
			name:        "Credit Card stdin rejects other item types",
			constructor: newEditCommand,
			args:        []string{"edit", "--session", "active", "--number-stdin", "Personal/login/Item"},
			wantErr:     "Credit Card flags are only supported for Credit Card items",
		},
		{
			name:        "shared dates reject unsupported item types",
			constructor: newEditCommand,
			args:        []string{"edit", "--session", "active", "--expiry-date", "2030-07", "Personal/password/Item"},
			wantErr:     "--expiry-date and --valid-from are only supported for API key and Credit Card items",
		},
		{
			name:        "password stdin conflict",
			constructor: newEditCommand,
			args:        []string{"edit", "--session", "active", "--number-stdin", "--password-stdin", "Personal/credit_card/Card"},
			wantErr:     "stdin-consuming options cannot be combined",
		},
		{
			name:        "TOTP stdin conflict",
			constructor: newEditCommand,
			args:        []string{"edit", "--session", "active", "--number-stdin", "--totp-stdin", "Personal/credit_card/Card"},
			wantErr:     "stdin-consuming options cannot be combined",
		},
		{
			name:        "Credit Card and API key stdin conflict",
			constructor: newEditCommand,
			args:        []string{"edit", "--session", "active", "--number-stdin", "--key-stdin", "Personal/credit_card/Card"},
			wantErr:     "stdin-consuming options cannot be combined",
		},
		{
			name:        "custom field input conflict",
			constructor: newEditCommand,
			args:        []string{"edit", "--session", "active", "--number-stdin", "--field", "Token", "Personal/credit_card/Card"},
			wantErr:     "stdin-consuming options cannot be combined",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, _ := addTestCommand(t)
			base.prompter = newPrompter(strings.NewReader(""), io.Discard)
			_, _, err := executeSubcommand(t, testCase.args, testCase.constructor, base, "")
			require.ErrorContains(t, err, testCase.wantErr)
		})
	}
}

func creditCardTestItem(t *testing.T, name string) *model.Item {
	t.Helper()
	credential := cxf.CreditCard{
		Type:               cxf.CredentialTypeCreditCard,
		Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
		FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
		CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
		VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
		PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
		ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
		ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
	}
	item, err := model.NewCreditCard(name, credential)
	require.NoError(t, err)
	return item
}

func TestEditCreditCardScriptedFieldsIndependently(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		args  []string
		input string
		want  cxf.CreditCard
	}{
		{
			name:  "number",
			args:  []string{"edit", "--session", "active", "--number-stdin", "Personal/credit_card/Card"},
			input: "000098\n",
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "000098"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
				PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
		{
			name: "full name",
			args: []string{"edit", "--session", "active", "--full-name=Bob", "Personal/credit_card/Card"},
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Bob"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
				PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
		{
			name: "card type",
			args: []string{"edit", "--session", "active", "--card-type=Mastercard", "Personal/credit_card/Card"},
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Mastercard"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
				PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
		{
			name:  "verification number",
			args:  []string{"edit", "--session", "active", "--verification-number-stdin", "Personal/credit_card/Card"},
			input: "789\n",
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "789"},
				PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
		{
			name:  "PIN",
			args:  []string{"edit", "--session", "active", "--pin-stdin", "Personal/credit_card/Card"},
			input: "0123\n",
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
				PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "0123"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
		{
			name: "expiry date",
			args: []string{"edit", "--session", "active", "--expiry-date=2031-12", "Personal/credit_card/Card"},
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
				PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2031-12"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
		{
			name: "valid from",
			args: []string{"edit", "--session", "active", "--valid-from=2026-03", "Personal/credit_card/Card"},
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
				PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2026-03"},
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			base.prompter = testInteractivePrompter(t, "")
			base.prompter.readPassword = func() ([]byte, error) {
				t.Fatal("unexpected interactive credential prompt")
				return nil, nil
			}
			base.prompter.runForm = func(*huh.Form) error {
				t.Fatal("unexpected interactive form")
				return nil
			}
			item := creditCardTestItem(t, "Card")
			require.NoError(t, base.storage.StoreItem(vault, item))
			_, _, err := executeSubcommand(t, testCase.args, newEditCommand, base, testCase.input)
			require.NoError(t, err)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			summary, err := loaded.FindItem("Card", model.CreditCardItemType)
			require.NoError(t, err)
			updated, err := base.storage.LoadItem(loaded, summary.ID)
			require.NoError(t, err)
			card, _, err := updated.CreditCard()
			require.NoError(t, err)
			require.Equal(t, testCase.want, card)
		})
	}
}

func TestEditCreditCardStdinClearsEachSensitiveField(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		args  []string
		input string
		want  cxf.CreditCard
	}{
		{
			name:  "number",
			args:  []string{"edit", "--session", "active", "--number-stdin", "Personal/credit_card/Card"},
			input: "\n",
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
				PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
		{
			name:  "verification number",
			args:  []string{"edit", "--session", "active", "--verification-number-stdin", "Personal/credit_card/Card"},
			input: "\r\n",
			want: cxf.CreditCard{
				Type:       cxf.CredentialTypeCreditCard,
				Number:     &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
				FullName:   &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:   &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				PIN:        &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
				ExpiryDate: &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:  &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
		{
			name:  "PIN",
			args:  []string{"edit", "--session", "active", "--pin-stdin", "Personal/credit_card/Card"},
			input: "\n",
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			base.prompter = newPrompter(strings.NewReader(""), io.Discard)
			item := creditCardTestItem(t, "Card")
			require.NoError(t, base.storage.StoreItem(vault, item))
			_, _, err := executeSubcommand(t, testCase.args, newEditCommand, base, testCase.input)
			require.NoError(t, err)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			updated, err := base.storage.LoadItem(loaded, item.ID)
			require.NoError(t, err)
			card, _, err := updated.CreditCard()
			require.NoError(t, err)
			require.Equal(t, testCase.want, card)
		})
	}
}

func TestEditCreditCardMissingStdinInputDoesNotClear(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = newPrompter(strings.NewReader(""), io.Discard)
	item := creditCardTestItem(t, "Card")
	require.NoError(t, base.storage.StoreItem(vault, item))
	originalCredential := append(jsontext.Value(nil), item.Credentials[0]...)
	_, _, err := executeSubcommand(t, []string{
		"edit", "--session", "active", "--number-stdin", "Personal/credit_card/Card",
	}, newEditCommand, base, "")
	require.EqualError(t, err, "read Credit Card value from stdin: expected one nonempty line")
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	persisted, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	require.Equal(t, originalCredential, persisted.Credentials[0])
}

func TestEditCreditCardMultipleCompatibleFlags(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = newPrompter(strings.NewReader(""), io.Discard)
	item := creditCardTestItem(t, "Card")
	require.NoError(t, base.storage.StoreItem(vault, item))
	_, _, err := executeSubcommand(t, []string{
		"edit", "--session", "active", "--number-stdin", "--full-name", "Bob", "--expiry-date", "2031-02", "--valid-from", "2026-03",
		"Personal/credit_card/Card",
	}, newEditCommand, base, "000098\n")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	card, _, err := updated.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "000098", card.Number.Value)
	require.Equal(t, "Bob", card.FullName.Value)
	require.Equal(t, "Visa", card.CardType.Value)
	require.Equal(t, "123", card.VerificationNumber.Value)
	require.Equal(t, "4567", card.PIN.Value)
	require.Equal(t, "2031-02", card.ExpiryDate.Value)
	require.Equal(t, "2026-03", card.ValidFrom.Value)
}

func TestEditCreditCardExplicitEmptyFlagsClearNonSensitiveFields(t *testing.T) {
	for _, testCase := range []struct {
		name string
		args []string
		want cxf.CreditCard
	}{
		{
			name: "card type",
			args: []string{"edit", "--session", "active", "--card-type=", "Personal/credit_card/Card"},
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
				PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
		{
			name: "expiry date",
			args: []string{"edit", "--session", "active", "--expiry-date=", "Personal/credit_card/Card"},
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
				PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
		{
			name: "valid from",
			args: []string{"edit", "--session", "active", "--valid-from=", "Personal/credit_card/Card"},
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
				PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			base.prompter = newPrompter(strings.NewReader(""), io.Discard)
			item := creditCardTestItem(t, "Card")
			require.NoError(t, base.storage.StoreItem(vault, item))
			_, _, err := executeSubcommand(t, testCase.args, newEditCommand, base, "")
			require.NoError(t, err)
			loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
			require.NoError(t, err)
			updated, err := base.storage.LoadItem(loaded, item.ID)
			require.NoError(t, err)
			card, _, err := updated.CreditCard()
			require.NoError(t, err)
			require.Equal(t, testCase.want, card)
		})
	}
}

func TestEditCreditCardClearsPopulatedFullName(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = newPrompter(strings.NewReader(""), io.Discard)
	item := creditCardTestItem(t, "Card")
	require.NoError(t, base.storage.StoreItem(vault, item))
	_, _, err := executeSubcommand(t, []string{"edit", "--session", "active", "--full-name=", "Personal/credit_card/Card"}, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	card, _, err := updated.CreditCard()
	require.NoError(t, err)
	require.Nil(t, card.FullName)
	require.Equal(t, "Visa", card.CardType.Value)
}

func TestEditCreditCardClearsExistingEmptyFullName(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = newPrompter(strings.NewReader(""), io.Discard)
	item := creditCardTestItem(t, "Card")
	card, index, err := item.CreditCard()
	require.NoError(t, err)
	card.FullName.Value = ""
	require.NoError(t, item.SetCreditCard(index, card))
	require.NoError(t, base.storage.StoreItem(vault, item))
	_, _, err = executeSubcommand(t, []string{"edit", "--session", "active", "--full-name=", "Personal/credit_card/Card"}, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	card, _, err = updated.CreditCard()
	require.NoError(t, err)
	require.Nil(t, card.FullName)
}

func TestEditCreditCardNoOpFlagsPreserveHistory(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = newPrompter(strings.NewReader(""), io.Discard)
	item := creditCardTestItem(t, "Card")
	require.NoError(t, base.storage.StoreItem(vault, item))
	originalModified := *item.ModifiedAt
	_, _, err := executeSubcommand(t, []string{
		"edit", "--session", "active", "--number-stdin", "--full-name", "Alice", "--card-type", "Visa",
		"Personal/credit_card/Card",
	}, newEditCommand, base, "001234\n")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	require.Equal(t, originalModified, *updated.ModifiedAt)
	history, err := updated.History()
	require.NoError(t, err)
	require.Empty(t, history.Entries)
}

func TestEditCreditCardPreservesCXFMetadataAndUnknownProperties(t *testing.T) {
	base, vault := addTestCommand(t)
	base.prompter = newPrompter(strings.NewReader(""), io.Discard)
	item := creditCardTestItem(t, "Card")
	item.Credentials[0] = jsontext.Value(`{"type":"credit-card","number":{"fieldType":"concealed-string","value":"001234","id":"AQ","label":"Primary"},"fullName":{"fieldType":"opaque-name","value":"Alice","label":"Cardholder","futureField":{"keep":true}},"futureCredential":{"keep":true}}`)
	require.NoError(t, base.storage.StoreItem(vault, item))
	_, _, err := executeSubcommand(t, []string{"edit", "--session", "active", "--full-name", "Bob", "Personal/credit_card/Card"}, newEditCommand, base, "")
	require.NoError(t, err)
	loaded, err := base.storage.LoadVault(vault.Accounts[0].ID, vault.Key())
	require.NoError(t, err)
	updated, err := base.storage.LoadItem(loaded, item.ID)
	require.NoError(t, err)
	card, _, err := updated.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "Bob", card.FullName.Value)
	require.Equal(t, "opaque-name", card.FullName.FieldType)
	require.Equal(t, "Cardholder", card.FullName.Label)
	require.Equal(t, "AQ", *card.Number.ID)
	require.Contains(t, string(updated.Credentials[0]), `"futureField":{"keep":true}`)
	require.Contains(t, string(updated.Credentials[0]), `"futureCredential":{"keep":true}`)
}

func TestEditCreditCardInteractiveSensitiveValuesStayHidden(t *testing.T) {
	for _, testCase := range []struct {
		name      string
		passwords []string
		want      cxf.CreditCard
	}{
		{
			name:      "replace",
			passwords: []string{"new-number", "new-verification"},
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "newnumber"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "new-verification"},
				PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
		{
			name:      "clear after confirmation",
			passwords: []string{"", ""},
			want: cxf.CreditCard{
				Type:       cxf.CredentialTypeCreditCard,
				FullName:   &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:   &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				PIN:        &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "4567"},
				ExpiryDate: &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:  &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item := creditCardTestItem(t, "Card")
			require.NoError(t, base.storage.StoreItem(vault, item))
			base.prompter = testInteractivePrompter(t, "y\nAlice\nVisa\n2030-07\ny\nn\n")
			var prompts bytes.Buffer
			base.prompter.output = &prompts
			passwords := append([]string(nil), testCase.passwords...)
			base.prompter.readPassword = func() ([]byte, error) {
				value := passwords[0]
				passwords = passwords[1:]
				return []byte(value), nil
			}
			editor := &EditCmd{command: base}
			require.NoError(t, editor.editCreditCard(item))
			require.Empty(t, passwords)
			require.NotContains(t, prompts.String(), "001234")
			require.NotContains(t, prompts.String(), "123")
			require.NotContains(t, prompts.String(), "4567")
			card, _, err := item.CreditCard()
			require.NoError(t, err)
			require.Equal(t, testCase.want, card)
		})
	}
}

func TestEditCreditCardInteractiveAdditionalPIN(t *testing.T) {
	for _, testCase := range []struct {
		name string
		pin  string
		want cxf.CreditCard
	}{
		{
			name: "replace",
			pin:  "new-pin",
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
				PIN:                &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "new-pin"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
		{
			name: "clear after confirmation",
			want: cxf.CreditCard{
				Type:               cxf.CredentialTypeCreditCard,
				Number:             &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "001234"},
				FullName:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Alice"},
				CardType:           &cxf.EditableField{FieldType: cxf.FieldTypeString, Value: "Visa"},
				VerificationNumber: &cxf.EditableField{FieldType: cxf.FieldTypeConcealedString, Value: "123"},
				ExpiryDate:         &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2030-07"},
				ValidFrom:          &cxf.EditableField{FieldType: cxf.FieldTypeYearMonth, Value: "2025-02"},
			},
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, _ := addTestCommand(t)
			item := creditCardTestItem(t, "Card")
			base.prompter = testInteractivePrompter(t, "n\nAlice\nVisa\n2030-07\nn\ny\ny\n2025-02\n")
			var prompts bytes.Buffer
			base.prompter.output = &prompts
			base.prompter.readPassword = func() ([]byte, error) { return []byte(testCase.pin), nil }
			editor := &EditCmd{command: base}
			require.NoError(t, editor.editCreditCard(item))
			require.NotContains(t, prompts.String(), "4567")
			card, _, err := item.CreditCard()
			require.NoError(t, err)
			require.Equal(t, testCase.want, card)
		})
	}
}

func TestEditCreditCardInteractiveChangesAndClearsOptionalFields(t *testing.T) {
	base, _ := addTestCommand(t)
	item := creditCardTestItem(t, "Card")
	base.prompter = testInteractivePrompter(t, "n\nBob\n:clear\n2031-02\nn\ny\nn\n:clear\n")
	base.prompter.readPassword = func() ([]byte, error) {
		t.Fatal("unexpected sensitive field prompt")
		return nil, nil
	}
	editor := &EditCmd{command: base}
	require.NoError(t, editor.editCreditCard(item))
	card, _, err := item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "Bob", card.FullName.Value)
	require.Nil(t, card.CardType)
	require.Equal(t, "2031-02", card.ExpiryDate.Value)
	require.Nil(t, card.ValidFrom)
	require.Equal(t, "001234", card.Number.Value)
	require.Equal(t, "123", card.VerificationNumber.Value)
	require.Equal(t, "4567", card.PIN.Value)
}

func TestEditCreditCardInteractiveSensitiveChangesDefaultToNo(t *testing.T) {
	base, _ := addTestCommand(t)
	item := creditCardTestItem(t, "Card")
	base.prompter = testInteractivePrompter(t, "\nAlice\nVisa\n2030-07\n\n\n")
	base.prompter.readPassword = func() ([]byte, error) {
		t.Fatal("unexpected sensitive field prompt")
		return nil, nil
	}
	editor := &EditCmd{command: base}
	require.NoError(t, editor.editCreditCard(item))
	card, _, err := item.CreditCard()
	require.NoError(t, err)
	require.Equal(t, "001234", card.Number.Value)
	require.Equal(t, "123", card.VerificationNumber.Value)
	require.Equal(t, "4567", card.PIN.Value)
	require.Equal(t, "Alice", card.FullName.Value)
	require.Equal(t, "Visa", card.CardType.Value)
	require.Equal(t, "2030-07", card.ExpiryDate.Value)
	require.Equal(t, "2025-02", card.ValidFrom.Value)
}

func TestAddCreditCardStdinRequiresValidSessionWithoutReading(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		session string
		wantErr string
	}{
		{
			name:    "missing session",
			wantErr: "an active vault session is required",
		},
		{
			name:    "invalid session",
			session: "invalid",
			wantErr: "session invalid",
		},
		{
			name:    "expired session",
			session: "expired",
			wantErr: "session expired",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, _ := addTestCommand(t)
			base.prompter = testInteractivePrompter(t, "")
			base.prompter.readPassword = func() ([]byte, error) {
				t.Fatal("unexpected vault password prompt")
				return nil, nil
			}
			input := "card-secret\n"
			reader := strings.NewReader(input)
			cmd := newAddCommand(base)
			cmd.ExitErrHandler = leaveExitToCaller
			cmd.Reader = reader
			cmd.Writer = io.Discard
			cmd.ErrWriter = io.Discard
			args := []string{"add"}
			if testCase.session != "" {
				args = append(args, "--session", testCase.session)
			}
			args = append(args, "credit-card", "--number-stdin", "Personal", "Blocked")
			err := cmd.Run(context.Background(), args)
			require.Error(t, err)
			require.Equal(t, len(input), reader.Len())
			require.ErrorContains(t, err, testCase.wantErr)
		})
	}
}

func TestEditCreditCardStdinRequiresValidSessionWithoutReading(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		session string
		wantErr string
	}{
		{
			name:    "missing session",
			wantErr: "requires an active vault session",
		},
		{
			name:    "invalid session",
			session: "invalid",
			wantErr: "session invalid",
		},
		{
			name:    "expired session",
			session: "expired",
			wantErr: "session expired",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			base, vault := addTestCommand(t)
			item := creditCardTestItem(t, "Card")
			require.NoError(t, base.storage.StoreItem(vault, item))
			base.prompter = testInteractivePrompter(t, "")
			base.prompter.readPassword = func() ([]byte, error) {
				t.Fatal("unexpected vault password prompt")
				return nil, nil
			}
			input := "new-number\n"
			reader := strings.NewReader(input)
			cmd := newEditCommand(base)
			cmd.ExitErrHandler = leaveExitToCaller
			cmd.Reader = reader
			cmd.Writer = io.Discard
			cmd.ErrWriter = io.Discard
			args := []string{"edit"}
			if testCase.session != "" {
				args = append(args, "--session", testCase.session)
			}
			args = append(args, "--number-stdin", "Personal/credit_card/Card")
			err := cmd.Run(context.Background(), args)
			require.Error(t, err)
			require.Equal(t, len(input), reader.Len())
			require.ErrorContains(t, err, testCase.wantErr)
		})
	}
}
