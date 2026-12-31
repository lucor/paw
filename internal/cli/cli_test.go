// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	urfave "github.com/urfave/cli/v3"

	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
)

func execute(t *testing.T, args []string, s *storage.FileStorage) (string, error) {
	t.Helper()
	out, _, err := executeWithInput(t, args, s, "")
	return out, err
}

func executeWithInput(t *testing.T, args []string, s *storage.FileStorage, input string) (string, string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := newCommand(s, strings.NewReader(input), &out, &errOut)
	err := cmd.Run(context.Background(), append([]string{cmd.Name}, args...))
	return out.String(), errOut.String(), err
}

func executeSubcommand(t *testing.T, args []string, constructor func(*command) *urfave.Command, base *command, input string) (string, string, error) {
	t.Helper()
	var out, errOut bytes.Buffer
	in := strings.NewReader(input)
	testCommand := *base
	testCommand.out = &out
	testCommand.errOut = &errOut
	if testCommand.prompter == nil {
		testCommand.prompter = newPrompter(in, &errOut)
	}
	cmd := constructor(&testCommand)
	cmd.ExitErrHandler = leaveExitToCaller
	cmd.Reader = in
	cmd.Writer = &out
	cmd.ErrWriter = &errOut
	err := cmd.Run(context.Background(), args)
	return out.String(), errOut.String(), err
}

func TestHelp(t *testing.T) {
	commands := []string{"agent", "add", "attachment", "edit", "history", "init", "ls", "lock", "pwgen", "rm", "show", "sync", "unlock", "version"}
	for _, flag := range []string{"--help", "-h", "-help"} {
		t.Run("root/"+flag, func(t *testing.T) {
			out, err := execute(t, []string{flag}, nil)
			require.NoError(t, err)
			require.Contains(t, out, "paw cli")
			for _, name := range commands {
				require.Contains(t, out, name)
			}
		})
		for _, name := range commands {
			t.Run(name+"/"+flag, func(t *testing.T) {
				out, err := execute(t, []string{name, flag}, nil)
				require.NoError(t, err)
				require.Contains(t, out, "paw cli "+name)
				if name == "unlock" {
					require.Contains(t, out, "VAULT")
					require.Contains(t, out, "VAULT can be a vault name, full ID, or unique ID prefix (at least 7 characters).")
					require.NotContains(t, out, "paw cli session")
				}
			})
		}
	}
	for _, sub := range []string{"start", "sessions"} {
		out, err := execute(t, []string{"agent", sub, "--help"}, nil)
		require.NoError(t, err)
		require.Contains(t, out, "paw cli agent "+sub)
	}
}

func TestUnlockRejectsNegativeLifetime(t *testing.T) {
	_, _, err := executeSubcommand(t, []string{"unlock", "--lifetime", "-1s", "personal"}, newUnlockCommand, &command{}, "")
	require.ErrorContains(t, err, "lifetime cannot be negative")
	var exit interface{ ExitCode() int }
	require.ErrorAs(t, err, &exit)
	require.Equal(t, ExitCodeInvalidArguments, exit.ExitCode())
}

// TestUnlockLifetime checks session lifetimes from defaults, settings and flags.
func TestUnlockLifetime(t *testing.T) {
	for _, tc := range []struct {
		name            string
		setting         string
		args            []string
		wantLife        time.Duration
		missingSettings bool
		wantError       string
	}{
		{name: "inherited", setting: model.AutoLockFiveMinutes, wantLife: 5 * time.Minute},
		{name: "override", setting: model.AutoLockFiveMinutes, args: []string{"--lifetime", "12m"}, wantLife: 12 * time.Minute},
		{name: "explicit zero", setting: model.AutoLockFiveMinutes, args: []string{"-t", "0"}},
		{name: "never", setting: model.AutoLockNever},
		{
			name:            "missing settings use defaults",
			missingSettings: true,
			wantLife:        5 * time.Minute,
		},
		{name: "unsupported setting", setting: "invalid", wantError: "unsupported AutoLock setting \"invalid\""},
		{name: "override unsupported setting", setting: "invalid", args: []string{"--lifetime", "12m"}, wantLife: 12 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store, err := storage.NewFileStorage(t.TempDir())
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, store.Close()) })
			if !tc.missingSettings {
				require.NoError(t, store.UpdateSettings(func(settings *model.Settings) error {
					settings.AutoLock = tc.setting
					return nil
				}))
			}
			base := &command{storage: store}
			unlock := &UnlockCmd{command: base}
			app := &urfave.Command{
				Flags: []urfave.Flag{&urfave.DurationFlag{Name: "lifetime", Aliases: []string{"t"}}},
				Action: func(ctx context.Context, c *urfave.Command) error {
					_, err := unlock.Validate(ctx, c)
					return err
				},
			}
			args := append([]string{"unlock"}, tc.args...)
			args = append(args, "personal")
			err = app.Run(context.Background(), args)
			if tc.wantError != "" {
				require.ErrorContains(t, err, tc.wantError)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.wantLife, unlock.life)
		})
	}
}

func TestCommandGroupHelpAndUnknownSubcommand(t *testing.T) {
	for _, group := range []string{"attachment", "agent", "history"} {
		t.Run(group, func(t *testing.T) {
			out, err := execute(t, []string{group}, nil)
			require.NoError(t, err)
			require.Contains(t, out, "paw cli "+group)
			out, err = execute(t, []string{group, "--help"}, nil)
			require.NoError(t, err)
			require.Contains(t, out, "paw cli "+group)
			_, err = execute(t, []string{group, "unexpected"}, nil)
			require.ErrorContains(t, err, "unknown "+group+" subcommand")
			require.NotContains(t, err.Error(), "No help topic")
		})
	}
	_, err := execute(t, []string{"attachment", "list", "--help"}, nil)
	require.NoError(t, err)
	out, err := execute(t, []string{"history", "list", "--help"}, nil)
	require.NoError(t, err)
	require.Contains(t, out, "paw cli history list")
}

// TestAllCommandHelp checks that every registered command and subcommand renders help.
func TestAllCommandHelp(t *testing.T) {
	paths := [][]string{
		{"attachment"}, {"attachment", "add"}, {"attachment", "list"}, {"attachment", "save"}, {"attachment", "remove"},
		{"agent"}, {"agent", "start"}, {"agent", "sessions"},
		{"add"}, {"add", "login"}, {"add", "password"}, {"add", "note"}, {"add", "ssh-key"}, {"add", "api-key"}, {"add", "wifi"},
		{"edit"}, {"export"}, {"history"}, {"history", "list"}, {"history", "show"}, {"history", "restore"},
		{"init"}, {"ls"}, {"lock"}, {"pwgen"}, {"pwgen", "random"}, {"pwgen", "passphrase"}, {"pwgen", "pin"},
		{"rm"}, {"restore"}, {"show"}, {"sync"}, {"unlock"}, {"version"},
	}
	for _, path := range paths {
		t.Run(strings.Join(path, "/"), func(t *testing.T) {
			args := append(append([]string(nil), path...), "--help")
			out, err := execute(t, args, nil)
			require.NoError(t, err)
			require.Contains(t, out, "USAGE:")
		})
	}
}

func TestInvalidArguments(t *testing.T) {
	type testCase struct {
		args []string
		want string
	}
	cases := []testCase{
		{nil, "a command is required"},
		{[]string{"unknown"}, `unknown command "unknown"`},
		{[]string{"agent", "unknown"}, `unknown agent subcommand "unknown"`},
		{[]string{"agent", "start", "extra"}, "invalid arguments"},
		{[]string{"agent", "sessions", "extra"}, "invalid arguments"},
		{[]string{"ls", "a", "b"}, "invalid arguments"},
		{[]string{"pwgen", "extra"}, "invalid arguments"},
		{[]string{"version", "extra"}, "invalid arguments"},
		{[]string{"unlock", "-t", "invalid", "vault"}, "invalid value"},
		{[]string{"show", "--unknown"}, "flag provided but not defined"},
		{[]string{"show", "--field=", "vault/login/item"}, "--field requires a field name"},
		{[]string{"show", "vault/unknown/item"}, "invalid item type"},
		{[]string{"edit", "--name=", "vault/login/item"}, "--name: title is required"},
		{[]string{"edit", "--name=  ", "vault/login/item"}, "--name: title is required"},
		{[]string{"edit", "--field=", "vault/login/item"}, "--field requires a field name"},
		{[]string{"edit", "--tag=  ", "vault/login/item"}, "--tag requires a tag name"},
		{[]string{"edit", "--type=unknown", "vault/login/item"}, "unsupported custom field type"},
		{[]string{"edit", "--input=", "vault/ssh_key/key"}, "--input requires a file path"},
		{[]string{"edit", "--input=key.pem", "vault/login/item"}, "only supported for SSH key items"},
		{[]string{"edit", "--generate-key", "vault/login/item"}, "only supported for SSH key items"},
		{[]string{"edit", "--generate-key", "--input=key.pem", "vault/ssh_key/key"}, "cannot be combined"},
		{[]string{"edit", "--totp-stdin", "vault/password/item"}, "only supported for login items"},
		{[]string{"edit", "--totp-stdin", "--field=Token", "vault/login/item"}, "stdin-consuming options cannot be combined"},
		{[]string{"edit", "--password-stdin", "--totp-stdin", "vault/login/item"}, "stdin-consuming options cannot be combined"},
		{[]string{"edit", "--password-stdin", "--field=Token", "vault/login/item"}, "stdin-consuming options cannot be combined"},
		{[]string{"edit", "--username=mario", "vault/password/item"}, "only supported for login and API key items"},
		{[]string{"edit", "--password-stdin", "vault/note/item"}, "only supported for login and password items"},
		{[]string{"add", "note", "--tag=", "vault", "item"}, "--tag cannot be empty"},
		{[]string{"add", "note", "--input=", "vault", "item"}, "use --input - to read a note from stdin"},
		{[]string{"add", "ssh-key", "--input=  ", "vault", "item"}, "--input requires a private key file path"},
		{[]string{"add", "vault/note/item"}, "unknown add subcommand"},
		{[]string{"add", "note", "vault"}, "invalid arguments"},
		{[]string{"add", "note", "vault", " \t "}, "title is required"},
		{[]string{"add", "note", "vault", string([]byte{0xff})}, "title must be valid UTF-8"},
		{[]string{"edit", "--name=" + string([]byte{0xff}), "vault/login/item"}, "--name: title must be valid UTF-8"},
		{[]string{"sync"}, "invalid arguments"},
		{[]string{"sync", "vault", "extra"}, "invalid arguments"},
	}
	for _, name := range []string{"edit", "init", "lock", "rm", "show", "unlock"} {
		cases = append(cases,
			testCase{[]string{name}, "invalid arguments"},
			testCase{[]string{name, "a", "b"}, "invalid arguments"},
		)
	}
	for _, name := range []string{"edit", "rm", "show"} {
		for _, path := range []string{"vault", "vault/login", "vault/login/"} {
			cases = append(cases, testCase{[]string{name, path}, "path"})
		}
	}
	for _, tc := range cases {
		t.Run(fmt.Sprint(tc.args), func(t *testing.T) {
			_, err := execute(t, tc.args, nil)
			require.ErrorContains(t, err, tc.want)
			var exit interface{ ExitCode() int }
			require.ErrorAs(t, err, &exit)
			require.Equal(t, ExitCodeInvalidArguments, exit.ExitCode())
		})
	}
}

func TestAddInvalidUTF8TitleIsInvalidArguments(t *testing.T) {
	_, err := execute(t, []string{"add", "note", "Personal", string([]byte{0xff})}, nil)
	require.ErrorContains(t, err, "title must be valid UTF-8")
	var exit interface{ ExitCode() int }
	require.ErrorAs(t, err, &exit)
	require.Equal(t, ExitCodeInvalidArguments, exit.ExitCode())
}

func TestOptionAliases(t *testing.T) {
	cases := []struct {
		name  string
		flags []string
		check func(*testing.T, *urfave.Command)
	}{
		{"show", []string{"-c"}, func(t *testing.T, c *urfave.Command) { require.True(t, c.Bool("clip")) }},
		{"show", []string{"--clip"}, func(t *testing.T, c *urfave.Command) { require.True(t, c.Bool("clip")) }},
		{"unlock", []string{"-t", "15m"}, func(t *testing.T, c *urfave.Command) { require.Equal(t, 15*time.Minute, c.Duration("lifetime")) }},
		{"unlock", []string{"-t", "0"}, func(t *testing.T, c *urfave.Command) { require.Zero(t, c.Duration("lifetime")) }},
		{"unlock", []string{"--lifetime=15m"}, func(t *testing.T, c *urfave.Command) { require.Equal(t, 15*time.Minute, c.Duration("lifetime")) }},
	}
	for _, tc := range cases {
		for _, after := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%v/after=%t", tc.name, tc.flags, after), func(t *testing.T) {
				cmd := newCommand(nil, strings.NewReader(""), io.Discard, io.Discard)
				checked := false
				stop := errors.New("stop before command execution")
				cmd.Command(tc.name).Before = func(ctx context.Context, c *urfave.Command) (context.Context, error) {
					checked = true
					tc.check(t, c)
					require.Equal(t, []string{"vault/login/item"}, c.Args().Slice())
					return ctx, stop
				}
				args := []string{"paw cli", tc.name}
				if after {
					args = append(args, "vault/login/item")
				}
				args = append(args, tc.flags...)
				if !after {
					args = append(args, "vault/login/item")
				}
				require.ErrorIs(t, cmd.Run(context.Background(), args), stop)
				require.True(t, checked)
			})
		}
	}

	t.Run("init flag after positional argument", func(t *testing.T) {
		cmd := newCommand(nil, strings.NewReader(""), io.Discard, io.Discard)
		checked := false
		stop := errors.New("stop before command execution")
		cmd.Command("init").Before = func(ctx context.Context, c *urfave.Command) (context.Context, error) {
			checked = true
			require.Equal(t, []string{"Personal"}, c.Args().Slice())
			require.Equal(t, 19, c.Int("scrypt-work-factor"))
			return ctx, stop
		}
		require.ErrorIs(t, cmd.Run(context.Background(), []string{"paw cli", "init", "Personal", "--scrypt-work-factor", "19"}), stop)
		require.True(t, checked)
	})

	t.Run("interleaved flags for multiple positional arguments", func(t *testing.T) {
		cmd := newCommand(nil, strings.NewReader(""), io.Discard, io.Discard)
		checked := false
		stop := errors.New("stop after parsing")
		note := cmd.Command("add").Command("note")
		note.ArgValidator = func(_ context.Context, c *urfave.Command) error {
			checked = true
			require.Equal(t, []string{"Personal", "Memo"}, c.Args().Slice())
			require.Equal(t, []string{"work", "urgent"}, c.StringSlice("tag"))
			require.Equal(t, "-", c.String("input"))
			return stop
		}
		args := []string{"paw cli", "add", "note", "--tag", "work", "Personal", "--input", "-", "--tag", "urgent", "Memo"}
		require.ErrorIs(t, cmd.Run(context.Background(), args), stop)
		require.True(t, checked)
	})

	t.Run("double dash ends flag parsing", func(t *testing.T) {
		cmd := newCommand(nil, strings.NewReader(""), io.Discard, io.Discard)
		checked := false
		stop := errors.New("stop after parsing")
		show := cmd.Command("show")
		show.ArgValidator = func(_ context.Context, c *urfave.Command) error {
			checked = true
			require.Equal(t, []string{"vault/login/item", "--clip"}, c.Args().Slice())
			require.False(t, c.Bool("clip"))
			return stop
		}
		require.ErrorIs(t, cmd.Run(context.Background(), []string{"paw cli", "show", "--", "vault/login/item", "--clip"}), stop)
		require.True(t, checked)
	})
}

func TestCommandHelpRunsWithoutTerminal(t *testing.T) {
	for _, args := range [][]string{
		{"rm", "--help"},
		{"history", "show", "--help"},
	} {
		t.Run(strings.Join(args, "/"), func(t *testing.T) {
			out, _, err := executeWithInput(t, args, nil, "")
			require.NoError(t, err)
			require.Contains(t, out, "USAGE:")
		})
	}
}

// TestMigratedCommandStaticValidation checks command errors without opening storage.
func TestMigratedCommandStaticValidation(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"export", "--plaintext", "vault", "backup.paw"}, "only valid for .cxf"},
		{[]string{"history", "show", "vault/note/item", "invalid"}, "invalid history index"},
		{[]string{"agent", "sessions", "extra"}, "invalid arguments"},
		{[]string{"attachment", "list", "vault/unknown/item"}, "invalid item type"},
		{[]string{"edit", "--field=Token", "--type=unknown", "vault/login/item"}, "unsupported custom field type"},
		{[]string{"restore"}, "invalid arguments"},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, "/"), func(t *testing.T) {
			_, err := execute(t, tc.args, nil)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

func TestShowRejectsRevealWithClipboard(t *testing.T) {
	_, _, err := executeSubcommand(t, []string{"show", "--reveal", "--clip", "vault/login/item"}, newShowCommand, &command{}, "")
	require.ErrorContains(t, err, "cannot be combined")
}

func TestHelpDoesNotExposeSession(t *testing.T) {
	t.Setenv(paw.ENV_SESSION, "private-session-value")
	for _, name := range []string{"add", "edit", "export", "ls", "rm", "show"} {
		out, err := execute(t, []string{name, "--session=explicit-session-value", "--help"}, nil)
		require.NoError(t, err)
		require.Contains(t, out, "--session")
		require.NotContains(t, out, "private-session-value")
		require.NotContains(t, out, "explicit-session-value")
	}
}

// TestSessionFlag verifies command-line overrides without changing the environment.
func TestSessionFlag(t *testing.T) {
	for _, name := range []string{"add", "edit", "export", "ls", "rm", "show"} {
		for _, tc := range []struct {
			name  string
			flags []string
			want  string
		}{
			{"environment", nil, "environment-session"},
			{"override", []string{"--session=flag-session"}, "flag-session"},
			{"empty override", []string{"--session="}, ""},
		} {
			t.Run(name+"/"+tc.name, func(t *testing.T) {
				t.Setenv(paw.ENV_SESSION, "environment-session")
				cmd := newCommand(nil, strings.NewReader(""), io.Discard, io.Discard)
				stop := errors.New("stop before command execution")
				checked := false
				cmd.Command(name).Before = func(ctx context.Context, c *urfave.Command) (context.Context, error) {
					checked = true
					require.Equal(t, tc.want, c.String("session"))
					return ctx, stop
				}
				args := append([]string{"paw cli", name}, tc.flags...)
				switch name {
				case "edit", "show":
					args = append(args, "vault/login/item")
				case "export":
					args = append(args, "vault", "backup.paw")
				}
				require.ErrorIs(t, cmd.Run(context.Background(), args), stop)
				require.True(t, checked)
				require.Equal(t, "environment-session", os.Getenv(paw.ENV_SESSION))
			})
		}
	}
}

func TestRunRepeatedly(t *testing.T) {
	t.Setenv(paw.ENV_SESSION, "environment-session")
	s, err := storage.NewFileStorage(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, s.Close())
	require.Error(t, Run([]string{"paw", "cli", "ls", "--session=override"}, s))
	require.Equal(t, "environment-session", os.Getenv(paw.ENV_SESSION))
	require.Error(t, Run([]string{"paw", "cli", "ls"}, s))
	require.Error(t, Run([]string{"paw", "cli", "show"}, nil))
	require.NoError(t, Run([]string{"paw", "cli", "version"}, nil))
	for _, args := range [][]string{nil, {"paw"}, {"paw", "gui"}} {
		require.Error(t, Run(args, nil))
	}
}

func TestVersion(t *testing.T) {
	out, err := execute(t, []string{"version"}, nil)
	require.NoError(t, err)
	require.Equal(t, fmt.Sprintf("paw cli version %s\n", paw.Version()), out)
}

func TestCommandConstructorRoutesPromptDiagnostics(t *testing.T) {
	out, diagnostics, err := executeWithInput(t, []string{"pwgen"}, nil, "2\n4\n")
	require.ErrorContains(t, err, "interactive prompt requires stdin to be a terminal")
	require.Empty(t, out)
	require.Empty(t, diagnostics)
}

func TestSSHKeyImportMissingFile(t *testing.T) {
	base := &command{readFile: os.ReadFile, errOut: io.Discard}
	base.out = io.Discard
	base.prompter = testInteractivePrompter(t, "n\n")
	cmd := &AddCmd{command: base, sshKey: addSSHKeyOptions{importPath: filepath.Join(t.TempDir(), "missing-key")}}
	_, err := cmd.newSSHKey()
	require.Error(t, err)
	require.True(t, os.IsNotExist(err))

}
