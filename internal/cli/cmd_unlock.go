// SPDX-FileCopyrightText: 2023-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"context"
	"fmt"
	"time"

	urfave "github.com/urfave/cli/v3"

	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
)

// UnlockCmd unlock a vault and starts a session returning its ID
type UnlockCmd struct {
	*command
	vaultName string
	life      time.Duration
}

// newUnlockCommand constructs the vault-unlock command.
func newUnlockCommand(base *command) *urfave.Command {
	cmd := &UnlockCmd{command: base}
	c := &urfave.Command{
		Name:        "unlock",
		Usage:       "Unlock a vault",
		ArgsUsage:   "VAULT",
		Description: vaultReferenceHelp,
		Flags: []urfave.Flag{&urfave.DurationFlag{
			Name:    "lifetime",
			Aliases: []string{"t"},
			Usage:   "Maximum session lifetime (defaults to the AutoLock setting; zero means no expiry)",
			Validator: func(lifetime time.Duration) error {
				if lifetime < 0 {
					return fmt.Errorf("lifetime cannot be negative")
				}
				return nil
			},
		}},
		OnUsageError: onUsageError,
	}
	c.Action = cmd.Run
	c.ArgValidator = completionArgValidator(cmd.Validate)
	c.ShellComplete = base.completeVaults(false)
	return c
}

// Validate checks the vault argument and captures the requested lifetime.
func (cmd *UnlockCmd) Validate(ctx context.Context, c *urfave.Command) (context.Context, error) {
	if err := validateArgs(c, 1, 1); err != nil {
		return ctx, err
	}
	cmd.vaultName = c.Args().First()
	if c.IsSet("lifetime") {
		cmd.life = c.Duration("lifetime")
	} else {
		settings, err := cmd.storage.ReadSettings()
		if err != nil {
			return ctx, fmt.Errorf("load settings: %w", err)
		}
		if settings.AutoLock == model.AutoLockNever {
			cmd.life = 0
		} else {
			life, ok := model.AutoLockDuration(settings.AutoLock)
			if !ok {
				return ctx, fmt.Errorf("unsupported AutoLock setting %q", settings.AutoLock)
			}
			cmd.life = life
		}
	}
	return ctx, nil
}

// Run unlocks the selected vault and restores its agent keys when configured.
func (cmd *UnlockCmd) Run(ctx context.Context, _ *urfave.Command) error {
	base := cmd.command
	s := base.storage
	c, err := base.agentClient(s.SocketPawPath())
	if err != nil {
		return fmt.Errorf("agent not available: %w", err)
	}
	defer c.Close()

	key, err := cmd.loadVaultKey(cmd.vaultName, base.getenv(paw.ENV_SESSION))
	if err != nil {
		return err
	}
	vault, err := base.loadVault(key)
	if err != nil {
		return err
	}
	sessionID, err := c.Unlock(vault.Accounts[0].ID, key, cmd.life)
	if err != nil {
		return err
	}
	err = cmd.addSSHKeysToAgent(c, vault, vault.Accounts[0].ID, sessionID)
	if err != nil {
		if writeErr := base.Warnf("could not load SSH keys for the agent: %v\n", err); writeErr != nil {
			return writeErr
		}
	}
	return base.Printf("%s\n", sessionID)
}

// addSSHKeysToAgent loads configured SSH items and adds their keys to the agent.
func (cmd *UnlockCmd) addSSHKeysToAgent(c agent.PawAgent, vault *model.Vault, vaultID, sessionID string) error {
	summaries, err := vault.SSHAgentItems()
	if err != nil {
		return err
	}
	for _, summary := range summaries {
		item, err := cmd.storage.LoadItem(vault, summary.ID)
		if err != nil {
			if err := cmd.Warnf("could not load SSH key %q: %v\n", summary.Title, err); err != nil {
				return err
			}
			continue
		}
		if !item.Metadata.AddToAgent {
			continue
		}
		credential, err := item.SSHKey()
		if err != nil {
			if err := cmd.Warnf("could not read SSH key %q: %v\n", summary.Title, err); err != nil {
				return err
			}
			continue
		}
		privateKey, _, err := model.ParseSSHKey(credential)
		if err != nil {
			if err := cmd.Warnf("could not parse SSH key %q: %v\n", summary.Title, err); err != nil {
				return err
			}
			continue
		}
		if err := c.AddSSHKey(privateKey, credential.KeyComment, vaultID, sessionID); err != nil {
			if err := cmd.Warnf("could not add SSH key %q to the agent: %v\n", summary.Title, err); err != nil {
				return err
			}
			continue
		}
	}
	return nil
}
