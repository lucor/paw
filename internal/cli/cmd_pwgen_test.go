// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
)

func TestPwgenNonInteractiveModes(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		pattern    string
		wantLength int
	}{
		{name: "random default", args: []string{"pwgen", "random"}, wantLength: paw.RandomPasswordDefaultLength},
		{name: "random minimum", args: []string{"pwgen", "random", "--length", "8"}, wantLength: 8},
		{name: "random maximum", args: []string{"pwgen", "random", "--length", "120"}, wantLength: 120},
		{name: "random above previous maximum", args: []string{"pwgen", "random", "--length", "65"}, wantLength: 65},
		{name: "random custom without symbols", args: []string{"pwgen", "random", "--length", "24", "--no-symbols"}, pattern: `^[A-Za-z0-9]+$`, wantLength: 24},
		{name: "passphrase default", args: []string{"pwgen", "passphrase"}, wantLength: paw.PassphrasePasswordDefaultLength},
		{name: "passphrase minimum", args: []string{"pwgen", "passphrase", "--words", "3"}, wantLength: 3},
		{name: "passphrase maximum", args: []string{"pwgen", "passphrase", "--words", "12"}, wantLength: 12},
		{name: "passphrase custom", args: []string{"pwgen", "passphrase", "--words", "5"}, wantLength: 5},
		{name: "pin default", args: []string{"pwgen", "pin"}, pattern: `^\d{4}$`, wantLength: paw.PinPasswordDefaultLength},
		{name: "pin minimum", args: []string{"pwgen", "pin", "--length", "3"}, wantLength: 3},
		{name: "pin maximum", args: []string{"pwgen", "pin", "--length", "10"}, wantLength: 10},
		{name: "pin custom", args: []string{"pwgen", "pin", "--length", "6"}, pattern: `^\d{6}$`, wantLength: 6},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			out, stderr, err := executeWithInput(t, test.args, nil, "")
			require.NoError(t, err)
			require.Empty(t, stderr)
			lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
			require.Len(t, lines, 1)
			require.Regexp(t, regexp.MustCompile(test.pattern), lines[0])
			if strings.HasPrefix(test.name, "random") || strings.HasPrefix(test.name, "pin") {
				require.Len(t, lines[0], test.wantLength)
			}
			if strings.HasPrefix(test.name, "passphrase") {
				require.Len(t, strings.Split(lines[0], "-"), test.wantLength)
			}
		})
	}
}

func TestPwgenSubcommandValidation(t *testing.T) {
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"pwgen", "random", "--length", "6"}, "--length must be between 8 and 120"},
		{[]string{"pwgen", "random", "--length", "7"}, "--length must be between 8 and 120"},
		{[]string{"pwgen", "random", "--length", "121"}, "--length must be between 8 and 120"},
		{[]string{"pwgen", "random", "--length", "invalid"}, "invalid value"},
		{[]string{"pwgen", "random", "--length", "7", "--length", "8"}, "--length must be between 8 and 120"},
		{[]string{"pwgen", "random", "--words", "5"}, "flag provided but not defined: -words"},
		{[]string{"pwgen", "random", "extra"}, "unexpected arguments"},
		{[]string{"pwgen", "passphrase", "--words", "2"}, "--words must be between 3 and 12"},
		{[]string{"pwgen", "passphrase", "--words", "13"}, "--words must be between 3 and 12"},
		{[]string{"pwgen", "passphrase", "--length", "5"}, "flag provided but not defined: -length"},
		{[]string{"pwgen", "passphrase", "extra"}, "unexpected arguments"},
		{[]string{"pwgen", "pin", "--length", "2"}, "--length must be between 3 and 10"},
		{[]string{"pwgen", "pin", "--length", "11"}, "--length must be between 3 and 10"},
		{[]string{"pwgen", "pin", "--words", "4"}, "flag provided but not defined: -words"},
		{[]string{"pwgen", "pin", "extra"}, "unexpected arguments"},
		{[]string{"pwgen", "custom"}, "unexpected arguments"},
	}
	for _, test := range tests {
		t.Run(strings.Join(test.args, "_"), func(t *testing.T) {
			out, stderr, err := executeWithInput(t, test.args, nil, "")
			require.Error(t, err)
			require.Contains(t, err.Error(), test.want)
			var exit interface{ ExitCode() int }
			require.ErrorAs(t, err, &exit)
			require.Equal(t, ExitCodeInvalidArguments, exit.ExitCode())
			require.Empty(t, out)
			require.Empty(t, stderr)
		})
	}
}

func TestPwgenHelpShowsPasswordLengthLimits(t *testing.T) {
	for _, test := range []struct {
		args []string
		want string
	}{
		{args: []string{"pwgen", "random", "--help"}, want: "Length must be between 8 and 120."},
		{args: []string{"pwgen", "passphrase", "--help"}, want: "The word count must be between 3 and 12."},
		{args: []string{"pwgen", "pin", "--help"}, want: "Length must be between 3 and 10."},
	} {
		t.Run(strings.Join(test.args, "_"), func(t *testing.T) {
			out, stderr, err := executeWithInput(t, test.args, nil, "")
			require.NoError(t, err)
			require.Contains(t, out, test.want)
			require.Empty(t, stderr)
		})
	}
}

func TestPwgenWriteError(t *testing.T) {
	writeErr := errors.New("stdout unavailable")
	base := &command{out: failingPwgenWriter{err: writeErr}, errOut: io.Discard}
	cmd := newPwGenCommand(base)
	cmd.ExitErrHandler = leaveExitToCaller
	cmd.Reader = strings.NewReader("")
	cmd.Writer = base.out
	cmd.ErrWriter = base.errOut
	err := cmd.Run(context.Background(), []string{"pwgen", "pin"})
	require.ErrorIs(t, err, writeErr)
}

func TestPwgenInteractiveFlowStillUsesHuh(t *testing.T) {
	out, stderr, err := executeWithInput(t, []string{"pwgen"}, nil, "2\n4\n")
	require.ErrorContains(t, err, "requires stdin to be a terminal")
	require.Empty(t, out)
	require.Empty(t, stderr)
}

func TestPwgenRandomGeneratorUsesDefaultFormat(t *testing.T) {
	password, err := generateRandomPassword(paw.RandomPasswordDefaultLength, paw.RandomPasswordDefaultFormat)
	require.NoError(t, err)
	require.Equal(t, paw.RandomPassword, password.Mode)
	require.Equal(t, paw.RandomPasswordDefaultFormat, password.Format)
	require.Len(t, password.Value, paw.RandomPasswordDefaultLength)
}

func TestPwgenUsesPersistedDefaultsAndExplicitFlags(t *testing.T) {
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	settings := model.NewDefaultSettings()
	settings.Password.Random.DefaultLength = 21
	settings.Password.Random.DefaultFormat = paw.LowercaseFormat | paw.DigitsFormat
	settings.Password.Passphrase.DefaultLength = 6
	settings.Password.Pin.DefaultLength = 7
	require.NoError(t, store.UpdateSettings(func(current *model.Settings) error {
		current.Password = settings.Password
		return nil
	}))

	for _, testCase := range []struct {
		name       string
		args       []string
		wantLength int
		wantChars  paw.Format
	}{
		{name: "random preferences", args: []string{"pwgen", "random"}, wantLength: 21, wantChars: paw.LowercaseFormat | paw.DigitsFormat},
		{name: "random explicit length", args: []string{"pwgen", "random", "--length", "19"}, wantLength: 19, wantChars: paw.LowercaseFormat | paw.DigitsFormat},
		{name: "random explicit symbols true", args: []string{"pwgen", "random", "--no-symbols=false"}, wantLength: 21, wantChars: paw.LowercaseFormat | paw.DigitsFormat | paw.SymbolsFormat},
		{name: "passphrase preferences", args: []string{"pwgen", "passphrase"}, wantLength: 6},
		{name: "passphrase explicit words", args: []string{"pwgen", "passphrase", "--words", "5"}, wantLength: 5},
		{name: "pin preferences", args: []string{"pwgen", "pin"}, wantLength: 7},
		{name: "pin explicit length", args: []string{"pwgen", "pin", "--length", "8"}, wantLength: 8},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			out, stderr, err := executeWithInput(t, testCase.args, store, "")
			require.NoError(t, err)
			require.Empty(t, stderr)
			value := strings.TrimSuffix(out, "\n")
			if testCase.name == "passphrase preferences" || testCase.name == "passphrase explicit words" {
				require.Len(t, strings.Split(value, "-"), testCase.wantLength)
				return
			}
			require.Len(t, value, testCase.wantLength)
			format := testCase.wantChars
			if strings.HasPrefix(testCase.name, "pin") {
				format = paw.DigitsFormat
			}
			rule, err := paw.NewRule(testCase.wantLength, format)
			require.NoError(t, err)
			allowed, err := rule.Template()
			require.NoError(t, err)
			for _, char := range value {
				require.Contains(t, allowed, string(char))
			}
		})
	}
}

func TestPwgenNoSymbolsFlagPreservesConfiguredCharacterClasses(t *testing.T) {
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	settings := model.NewDefaultSettings()
	settings.Password.Random.DefaultLength = 24
	settings.Password.Random.DefaultFormat = paw.UppercaseFormat | paw.SymbolsFormat
	require.NoError(t, store.UpdateSettings(func(current *model.Settings) error {
		current.Password.Random.DefaultLength = settings.Password.Random.DefaultLength
		current.Password.Random.DefaultFormat = settings.Password.Random.DefaultFormat
		return nil
	}))

	for _, testCase := range []struct {
		name string
		flag string
		want paw.Format
	}{
		{name: "omitted", want: paw.UppercaseFormat | paw.SymbolsFormat},
		{name: "true", flag: "--no-symbols", want: paw.UppercaseFormat},
		{name: "false", flag: "--no-symbols=false", want: paw.UppercaseFormat | paw.SymbolsFormat},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			args := []string{"pwgen", "random"}
			if testCase.flag != "" {
				args = append(args, testCase.flag)
			}
			out, _, err := executeWithInput(t, args, store, "")
			require.NoError(t, err)
			value := strings.TrimSuffix(out, "\n")
			require.Len(t, value, 24)
			rule, err := paw.NewRule(24, testCase.want)
			require.NoError(t, err)
			allowed, err := rule.Template()
			require.NoError(t, err)
			for _, char := range value {
				require.Contains(t, allowed, string(char))
			}
		})
	}
}

func TestPwgenRejectsFormatWithoutSupportedCharacters(t *testing.T) {
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	settings := model.NewDefaultSettings()
	settings.Password.Random.DefaultFormat = paw.SymbolsFormat
	require.NoError(t, store.UpdateSettings(func(current *model.Settings) error {
		current.Password.Random.DefaultFormat = settings.Password.Random.DefaultFormat
		return nil
	}))
	_, _, err = executeWithInput(t, []string{"pwgen", "random", "--no-symbols"}, store, "")
	require.ErrorContains(t, err, "password character set cannot be empty")
}

func TestPwgenWithoutStateUsesFactoryDefaultsAndDoesNotCreateState(t *testing.T) {
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	for _, args := range [][]string{{"pwgen", "random"}, {"pwgen", "passphrase"}, {"pwgen", "pin"}} {
		out, stderr, err := executeWithInput(t, args, store, "")
		require.NoError(t, err)
		require.Empty(t, stderr)
		value := strings.TrimSuffix(out, "\n")
		switch args[1] {
		case "random":
			require.Len(t, value, paw.RandomPasswordDefaultLength)
		case "passphrase":
			require.Len(t, strings.Split(value, "-"), paw.PassphrasePasswordDefaultLength)
		case "pin":
			require.Len(t, value, paw.PinPasswordDefaultLength)
		}
	}
	_, err = os.Stat(filepath.Join(store.Root(), "paw.json"))
	require.True(t, os.IsNotExist(err))
}

func TestPwgenReadOnlyDoesNotModifyExistingApplicationState(t *testing.T) {
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	settings := model.NewDefaultSettings()
	settings.DeviceName = ""
	settings.Password.Random.DefaultLength = 23
	settings.Password.Random.DefaultFormat = paw.LowercaseFormat | paw.DigitsFormat
	require.NoError(t, store.UpdateSettings(func(current *model.Settings) error {
		current.DeviceName = settings.DeviceName
		current.Password.Random.DefaultLength = settings.Password.Random.DefaultLength
		current.Password.Random.DefaultFormat = settings.Password.Random.DefaultFormat
		return nil
	}))
	statePath := filepath.Join(store.Root(), "paw.json")
	before, err := os.ReadFile(statePath)
	require.NoError(t, err)
	_, _, err = executeWithInput(t, []string{"pwgen", "random"}, store, "")
	require.NoError(t, err)
	after, err := os.ReadFile(statePath)
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestPwgenHelpCompletionAndInvalidInputDoNotReadSettings(t *testing.T) {
	store, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	require.NoError(t, os.WriteFile(filepath.Join(store.Root(), "paw.json"), []byte(`{"settings":`), 0600))

	for _, args := range [][]string{
		{"pwgen", "--help"},
		{"pwgen", "random", "--help"},
		{"pwgen", "random", "--generate-shell-completion"},
	} {
		_, _, err := executeWithInput(t, args, store, "")
		require.NoError(t, err, args)
	}
	_, _, err = executeWithInput(t, []string{"pwgen", "random", "--length", "7"}, store, "")
	require.ErrorContains(t, err, "--length must be between")
}

func TestPwgenInteractivePromptsUseConfiguredDefaults(t *testing.T) {
	for _, testCase := range []struct {
		name   string
		format paw.Format
	}{
		{name: "symbols disabled", format: paw.UppercaseFormat | paw.DigitsFormat},
		{name: "symbols enabled", format: paw.LowercaseFormat | paw.SymbolsFormat},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			settings := model.NewDefaultSettings().Password
			settings.Random.DefaultLength = 29
			settings.Random.DefaultFormat = testCase.format
			base := &command{
				passwordSettings: &settings,
				prompter:         testInteractivePrompter(t, "2\n\n\n"),
			}
			password, err := (&PwGenCmd{command: base}).Pwgen(
				[]paw.PasswordMode{paw.CustomPassword, paw.RandomPassword, paw.PassphrasePassword, paw.PinPassword},
				paw.RandomPassword,
			)
			require.NoError(t, err)
			require.Equal(t, 29, password.Length)
			require.Equal(t, testCase.format, password.Format)
		})
	}
}

func TestPwgenClipboardForAllModes(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		match *regexp.Regexp
	}{
		{name: "random long flag", args: []string{"pwgen", "random", "--clip"}, match: regexp.MustCompile(`^.{16}$`)},
		{name: "passphrase inherited short flag", args: []string{"pwgen", "-c", "passphrase"}, match: regexp.MustCompile(`^[^-]+(-[^-]+){3}$`)},
		{name: "pin short flag", args: []string{"pwgen", "pin", "-c"}, match: regexp.MustCompile(`^\d{4}$`)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var copied string
			base := &command{clipboard: func(_ context.Context, data []byte) error {
				copied = string(data)
				return nil
			}}
			out, stderr, err := executeSubcommand(t, test.args, newPwGenCommand, base, "")
			require.NoError(t, err)
			require.Empty(t, out)
			require.Equal(t, "Password copied to clipboard\n", stderr)
			require.Regexp(t, test.match, copied)
		})
	}
}

func TestPwgenInteractiveClipboard(t *testing.T) {
	var copied string
	base := &command{
		prompter: testInteractivePrompter(t, "1\n16\ny\n"),
		clipboard: func(_ context.Context, data []byte) error {
			copied = string(data)
			return nil
		},
	}
	out, stderr, err := executeSubcommand(t, []string{"pwgen", "--clip"}, newPwGenCommand, base, "")
	require.NoError(t, err)
	require.Empty(t, out)
	require.Equal(t, "Password copied to clipboard\n", stderr)
	require.Len(t, copied, paw.RandomPasswordDefaultLength)
}

func TestPwgenClipboardErrorsAreReturned(t *testing.T) {
	clipboardErr := errors.New("clipboard unavailable")
	clipboard := func(context.Context, []byte) error { return clipboardErr }
	base := &command{clipboard: clipboard}
	out, stderr, err := executeSubcommand(t, []string{"pwgen", "random", "--clip"}, newPwGenCommand, base, "")
	require.ErrorIs(t, err, clipboardErr)
	require.Empty(t, out)
	require.Empty(t, stderr)

	t.Run("interactive", func(t *testing.T) {
		base := &command{
			prompter:  testInteractivePrompter(t, "1\n16\ny\n"),
			clipboard: clipboard,
		}
		out, stderr, err := executeSubcommand(t, []string{"pwgen", "--clip"}, newPwGenCommand, base, "")
		require.ErrorIs(t, err, clipboardErr)
		require.Empty(t, out)
		require.Empty(t, stderr)
	})
}

type failingPwgenWriter struct {
	err error
}

// Write returns the configured error for password output tests.
func (writer failingPwgenWriter) Write([]byte) (int, error) {
	return 0, writer.err
}
