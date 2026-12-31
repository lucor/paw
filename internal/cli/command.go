// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	urfave "github.com/urfave/cli/v3"

	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	"go.lucor.dev/paw/internal/storage"
)

const humanTimeLayout = "2006-01-02 15:04:05 MST"

const clipboardWriteTimeout = time.Second

// command provides the shared runtime used by CLI command implementations.
// Constructors capture it in closures; urfave owns argument parsing and streams.
type command struct {
	storage          *storage.FileStorage
	passwordSettings *model.PasswordGeneratorSettings
	vaultID          string
	prompter         *prompter
	out              io.Writer
	errOut           io.Writer
	agentClient      func(string) (agent.PawAgent, error)
	startAgent       func(*storage.FileStorage) error
	clipboard        func(context.Context, []byte) error
	readFile         func(string) ([]byte, error)
	getenv           func(string) string
	now              func() time.Time
	generateSSHKey   func() (*generatedSSHKey, error)
}

type generatedSSHKey struct {
	PrivateKey  string
	PublicKey   string
	Fingerprint string
}

func (base *command) generatorSettings() (model.PasswordGeneratorSettings, error) {
	if base.passwordSettings != nil {
		settings := model.Settings{Password: *base.passwordSettings}
		model.NormalizePasswordGeneratorDefaults(&settings)
		return settings.Password, nil
	}
	if base.storage == nil {
		return model.NewDefaultSettings().Password, nil
	}
	settings, err := base.storage.ReadSettings()
	if err != nil {
		return model.PasswordGeneratorSettings{}, err
	}
	return settings.Password, nil
}

type pawCommand interface {
	Validate(context.Context, *urfave.Command) (context.Context, error)
	Run(context.Context, *urfave.Command) error
}

var (
	_ pawCommand = (*AddCmd)(nil)
	_ pawCommand = (*AgentCmd)(nil)
	_ pawCommand = (*AttachmentCmd)(nil)
	_ pawCommand = (*EditCmd)(nil)
	_ pawCommand = (*ExportCmd)(nil)
	_ pawCommand = (*HistoryCommand)(nil)
	_ pawCommand = (*InitCmd)(nil)
	_ pawCommand = (*ListCmd)(nil)
	_ pawCommand = (*LockCmd)(nil)
	_ pawCommand = (*PwGenCmd)(nil)
	_ pawCommand = (*RemoveCmd)(nil)
	_ pawCommand = (*RestoreCmd)(nil)
	_ pawCommand = (*ShowCmd)(nil)
	_ pawCommand = (*SyncCmd)(nil)
	_ pawCommand = (*UnlockCmd)(nil)
	_ pawCommand = (*VersionCmd)(nil)
)

// validateArgs checks that the number of positional arguments is within bounds.
func validateArgs(c *urfave.Command, min, max int) error {
	if n := c.Args().Len(); n < min {
		return invalidArgumentsError("invalid arguments: missing required arguments: %s\nUsage: %s %s", strings.TrimSpace(c.ArgsUsage), c.FullName(), strings.TrimSpace(c.ArgsUsage))
	} else if n > max {
		return invalidArgumentsError("invalid arguments: unexpected arguments; usage: %s %s", c.FullName(), strings.TrimSpace(c.ArgsUsage))
	}
	return nil
}

// validateStdinConsumers ensures that at most one operation reads from stdin.
func validateStdinConsumers(consumers ...bool) error {
	count := 0
	for _, consumer := range consumers {
		if consumer {
			count++
		}
		if count > 1 {
			return invalidArgumentsError("stdin-consuming options cannot be combined")
		}
	}
	return nil
}

// Printf writes result output to stdout.
func (base *command) Printf(format string, args ...any) error {
	_, err := fmt.Fprintf(base.out, format, args...)
	return err
}

// Stdout returns the command's result writer.
func (base *command) Stdout() io.Writer {
	return base.out
}

// Infof writes operational information to stderr.
func (base *command) Infof(format string, args ...any) error {
	_, err := fmt.Fprintf(base.errOut, format, args...)
	return err
}

// Warnf writes a warning to stderr.
func (base *command) Warnf(format string, args ...any) error {
	_, err := fmt.Fprintf(base.errOut, format, args...)
	return err
}

// copyValue writes a value to the clipboard and schedules its removal.
func (base *command) copyValue(ctx context.Context, value string) error {
	ctx, cancel := context.WithTimeout(ctx, clipboardWriteTimeout)
	defer cancel()
	return base.clipboard(ctx, []byte(value))
}

// loadVault loads the selected vault.
func (base *command) loadVault(key *paw.Key) (*model.Vault, error) {
	return base.storage.LoadVault(base.vaultID, key)
}
