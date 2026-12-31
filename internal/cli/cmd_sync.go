// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"time"

	urfave "github.com/urfave/cli/v3"
	"golang.org/x/crypto/ssh"
	"rsc.io/qr"

	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/model"
	"go.lucor.dev/paw/internal/paw"
	pawsync "go.lucor.dev/paw/internal/sync"
)

type syncInput struct {
	line string
	err  error
}

var errSyncResponderSelected = errors.New("incoming Sync session selected")

// syncTerminalError escapes terminal control characters in errors from sync.
type syncTerminalError struct{ error }

// Error returns the message safe for terminal output.
func (err syncTerminalError) Error() string { return safeTerminalText(err.error.Error()) }

// Unwrap preserves the underlying error for callers.
func (err syncTerminalError) Unwrap() error { return err.error }

// renderSyncQR renders a QR code as terminal block characters.
func renderSyncQR(code *qr.Code) string {
	const quiet = 4
	var output strings.Builder
	blocks := []rune(" ▀▄█")
	for y := -quiet; y < code.Size+quiet; y += 2 {
		for x := -quiet; x < code.Size+quiet; x++ {
			index := 0
			if code.Black(x, y) {
				index |= 1
			}
			if code.Black(x, y+1) {
				index |= 2
			}
			output.WriteRune(blocks[index])
		}
		output.WriteByte('\n')
	}
	return output.String()
}

// newSyncCommand constructs the vault-synchronization command.
func newSyncCommand(base *command) *urfave.Command {
	cmd := &SyncCmd{command: base}
	c := &urfave.Command{
		Name:        "sync",
		Usage:       "Synchronize a vault with another Paw device",
		ArgsUsage:   "[VAULT]",
		Description: "Interactive command. Use 'sync VAULT' to synchronize an unlocked vault or 'sync --clone' to receive a new vault.",
		Flags: []urfave.Flag{
			&urfave.StringFlag{Name: "link", Usage: "Connect directly using a Paw Sync link"},
			&urfave.BoolFlag{Name: "clone", Usage: "Clone a vault from another device"},
		},
		OnUsageError: onUsageError,
	}
	c.Before = cmd.Validate
	c.Action = cmd.Run
	return c
}

// SyncCmd coordinates one interactive Sync session for an existing unlocked vault.
type SyncCmd struct {
	*command
	vaultName string
	link      string
	clone     bool
}

// Validate checks the sync mode, arguments, and incompatible flags.
func (cmd *SyncCmd) Validate(ctx context.Context, c *urfave.Command) (context.Context, error) {
	if err := validateArgs(c, 0, 1); err != nil {
		return ctx, err
	}
	clone := c.Bool("clone")
	if clone && c.Args().Len() != 0 {
		return ctx, invalidArgumentsError("clone does not accept a vault argument")
	}
	if !clone && c.Args().Len() != 1 {
		return ctx, invalidArgumentsError("invalid arguments: a vault argument is required")
	}
	cmd.vaultName = c.Args().First()
	cmd.link = c.String("link")
	cmd.clone = clone
	return ctx, nil
}

// Run starts vault synchronization and handles incoming or outgoing connections.
func (cmd *SyncCmd) Run(ctx context.Context, _ *urfave.Command) (runErr error) {
	if err := cmd.prompter.checkTerminal(); err != nil {
		return err
	}
	defer func() {
		if runErr != nil && runErr.Error() != safeTerminalText(runErr.Error()) {
			runErr = syncTerminalError{runErr}
		}
	}()
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	if cmd.clone {
		return cmd.runClone(ctx)
	}
	sessionID := cmd.getenv(paw.ENV_SESSION)
	key, err := cmd.loadVaultKey(cmd.vaultName, sessionID)
	if err != nil {
		return fmt.Errorf("unlock vault: %w", err)
	}
	vault, err := cmd.loadVault(key)
	if err != nil {
		return err
	}
	initialSSHKeys, err := pawsync.SSHAgentIdentities(cmd.storage, vault)
	if err != nil {
		return fmt.Errorf("load SSH keys before Sync: %w", err)
	}
	vaultID := vault.Accounts[0].ID
	settings, err := cmd.storage.LoadSettings()
	if err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	host := settings.DeviceName
	manager := &pawsync.Manager{}
	var session *pawsync.Session
	if cmd.link != "" {
		session, err = manager.StartManual(ctx, cmd.storage, vault, host)
	} else {
		session, err = manager.Start(ctx, cmd.storage, vault, host)
	}
	if err != nil {
		return fmt.Errorf("start Sync: %w", err)
	}
	defer func() {
		if errors.Is(runErr, context.Canceled) {
			runErr = nil
		}
		runErr = errors.Join(runErr, manager.Stop())
		runErr = errors.Join(runErr, session.Wait())
		if refreshErr := cmd.refreshSSHAgentIdentities(key, vaultID, sessionID, initialSSHKeys); refreshErr != nil {
			runErr = errors.Join(runErr, cmd.Warnf("could not refresh SSH keys in the agent: %v\n", refreshErr))
		}
	}()

	items := make(chan syncInput, 1)
	inputCtx, stopInput := context.WithCancel(ctx)
	defer stopInput()
	go func() {
		reader := bufio.NewReader(cmd.prompter.input)
		for {
			line, err := reader.ReadString('\n')
			line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
			select {
			case items <- syncInput{line: line, err: err}:
			case <-inputCtx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()

	name, err := vault.Name()
	if err != nil {
		return err
	}
	trusted, err := session.TrustedFingerprints()
	if err != nil {
		return err
	}
	if err := cmd.Infof("Sync — %s\n\nLooking for devices. Ready to be found.\n", safeTerminalText(name)); err != nil {
		return err
	}
	if cmd.link != "" {
		manual, err := pawsync.ParseConnectionLink(cmd.link)
		if err != nil {
			return err
		}
		_, peer, err := session.ConnectLink(ctx, manual)
		if err != nil {
			return err
		}
		return cmd.syncWithPeer(ctx, session, vault, peer, trusted, items)
	}
	link, err := session.ConnectionLink()
	if err != nil {
		return err
	}
	return cmd.waitForSyncConnection(ctx, session, vault, trusted, items, link)
}

// refreshSSHAgentIdentities reconciles the agent with the synchronized vault's SSH identities.
func (cmd *SyncCmd) refreshSSHAgentIdentities(key *paw.Key, vaultID, sessionID string, previous map[string]pawsync.SSHAgentIdentity) error {
	var current map[string]pawsync.SSHAgentIdentity
	var refreshErr error
	vault, err := cmd.storage.LoadVault(vaultID, key)
	if err != nil {
		refreshErr = fmt.Errorf("reload vault after Sync: %w", err)
	} else {
		current, err = pawsync.SSHAgentIdentities(cmd.storage, vault)
		if err != nil {
			refreshErr = fmt.Errorf("load SSH keys after Sync: %w", err)
		}
	}

	var removalClient agent.PawAgent
	for blob, identity := range previous {
		if _, exists := current[blob]; exists {
			continue
		}
		publicKey, err := ssh.ParsePublicKey([]byte(blob))
		if err != nil {
			refreshErr = errors.Join(refreshErr, fmt.Errorf("parse removed SSH key %q: %w", identity.ItemID, err))
			continue
		}
		if removalClient == nil {
			removalClient, err = cmd.agentClient(cmd.storage.SocketPawPath())
			if err != nil {
				refreshErr = errors.Join(refreshErr, fmt.Errorf("connect to agent to remove SSH keys: %w", err))
				break
			}
		}
		if err := removalClient.RemoveSSHKey(publicKey, vaultID); err != nil {
			refreshErr = errors.Join(refreshErr, fmt.Errorf("remove SSH key %q from agent: %w", identity.ItemID, err))
		}
	}
	if removalClient != nil {
		refreshErr = errors.Join(refreshErr, removalClient.Close())
	}

	for blob, identity := range current {
		if old, exists := previous[blob]; exists {
			if old.Comment != identity.Comment {
				publicKey, err := ssh.ParsePublicKey([]byte(blob))
				if err != nil {
					refreshErr = errors.Join(refreshErr, fmt.Errorf("parse SSH key %q: %w", identity.ItemID, err))
					continue
				}
				client, err := cmd.agentClient(cmd.storage.SocketPawPath())
				if err != nil {
					refreshErr = errors.Join(refreshErr, fmt.Errorf("connect to agent to update SSH key comment: %w", err))
					continue
				}
				err = client.UpdateSSHKeyComment(publicKey, identity.Comment, vaultID)
				_ = client.Close()
				if err != nil {
					refreshErr = errors.Join(refreshErr, fmt.Errorf("update SSH key comment %q in agent: %w", identity.ItemID, err))
				}
			}
			continue
		}
		item, err := cmd.storage.LoadItem(vault, identity.ItemID)
		if err != nil {
			refreshErr = errors.Join(refreshErr, fmt.Errorf("load SSH key %q: %w", identity.ItemID, err))
			continue
		}
		if err := cmd.command.registerSSHKey(model.SSHKeyItemType, sessionID, nil, item, vaultID); err != nil {
			refreshErr = errors.Join(refreshErr, fmt.Errorf("register SSH key %q with agent: %w", item.Title, err))
		}
	}
	return refreshErr
}

// waitForSyncConnection handles discovered peers, pairing requests, and pasted links.
func (cmd *SyncCmd) waitForSyncConnection(ctx context.Context, session *pawsync.Session, vault *model.Vault, trusted map[string]bool, items <-chan syncInput, link string) error {
	if err := cmd.showSyncLink(link); err != nil {
		return err
	}
	pairingRequests := session.PairingRequests()
	incomingSyncs := session.IncomingSyncs()
	for {
		select {
		case <-ctx.Done():
			return nil
		case request, ok := <-pairingRequests:
			if !ok {
				pairingRequests = nil
				continue
			}
			selected, err := cmd.handleIncomingPairing(ctx, session, request, items)
			if selected {
				return err
			}
			if err != nil {
				if writeErr := cmd.Warnf("Pairing request failed: %s\n", safeTerminalText(err.Error())); writeErr != nil {
					return writeErr
				}
			}
			if err := cmd.Infof("> "); err != nil {
				return err
			}
		case device, ok := <-incomingSyncs:
			if !ok {
				incomingSyncs = nil
				continue
			}
			if err := cmd.Infof("\nSyncing with %s...\n", safeTerminalText(device)); err != nil {
				return err
			}
			return cmd.waitForSyncOutcome(ctx, session)
		case peer, ok := <-session.Peers():
			if !ok {
				return fmt.Errorf("sync discovery stopped")
			}
			slog.Debug("CLI received discovered peer", "component", "sync.cli", "device", safeTerminalText(peer.Name), "instance", peer.ID, "port", peer.Port)
			if peer.Name == "" {
				peer.Name = "Unknown Paw device"
			}
			if err := cmd.Infof("\n%s\n", formatSyncPeerFound(peer, trusted)); err != nil {
				return err
			}
			confirmed, err := cmd.askSyncYesNo(ctx, session, items, pairingRequests, incomingSyncs, "Connect to "+safeTerminalText(peer.Name)+"? [y/N]")
			if errors.Is(err, errSyncResponderSelected) {
				return nil
			}
			if err != nil {
				return err
			}
			if !confirmed {
				return nil
			}
			return cmd.syncWithPeer(ctx, session, vault, peer, trusted, items)
		case input := <-items:
			if input.err != nil {
				return input.err
			}
			manual, connect, err := cmd.handleSyncLinkInput(ctx, link, input.line)
			if err != nil {
				return err
			}
			if connect {
				if err := cmd.Infof("Connecting...\n"); err != nil {
					return err
				}
				_, peer, err := session.ConnectLink(ctx, manual)
				if err != nil {
					if writeErr := cmd.Warnf("Connection failed: %s\n", safeTerminalText(err.Error())); writeErr != nil {
						return writeErr
					}
				} else {
					return cmd.syncWithPeer(ctx, session, vault, peer, trusted, items)
				}
			}
			if err := cmd.Infof("> "); err != nil {
				return err
			}
		}
	}
}

// showSyncLink displays a synchronization link and its terminal QR code.
func (cmd *SyncCmd) showSyncLink(link string) error {
	return cmd.Infof("\nConnection link:\n%s\n\n  [c] Copy link\n  [v] View QR code\n\nPaste a connection link, or wait:\n> ", link)
}

// handleSyncLinkInput parses a pasted link and reports whether it started pairing.
func (cmd *SyncCmd) handleSyncLinkInput(ctx context.Context, link, input string) (pawsync.ConnectionLink, bool, error) {
	value := strings.TrimSpace(input)
	switch strings.ToLower(value) {
	case "c":
		copyCtx, cancel := context.WithTimeout(ctx, clipboardWriteTimeout)
		defer cancel()
		if err := cmd.clipboard(copyCtx, []byte(link)); err != nil {
			if writeErr := cmd.Warnf("Could not copy connection link: %v\n", err); writeErr != nil {
				return pawsync.ConnectionLink{}, false, writeErr
			}
		} else {
			if err := cmd.Infof("Connection link copied.\n"); err != nil {
				return pawsync.ConnectionLink{}, false, err
			}
		}
	case "v":
		code, err := qr.Encode(link, qr.L)
		if err != nil {
			if writeErr := cmd.Warnf("Could not display QR code: %v\n", err); writeErr != nil {
				return pawsync.ConnectionLink{}, false, writeErr
			}
		} else {
			if err := cmd.Infof("%s\n", renderSyncQR(code)); err != nil {
				return pawsync.ConnectionLink{}, false, err
			}
		}
	default:
		manual, err := pawsync.ParseConnectionLink(value)
		if err == nil {
			return manual, true, nil
		}
		if err := cmd.Infof("Invalid connection link.\n"); err != nil {
			return pawsync.ConnectionLink{}, false, err
		}
	}
	return pawsync.ConnectionLink{}, false, nil
}

// formatSyncPeerFound describes a discovered peer and its trust status.
func formatSyncPeerFound(peer pawsync.Peer, trusted map[string]bool) string {
	status := "New"
	if trusted[peer.Fingerprint] {
		status = "Trusted"
	}
	return fmt.Sprintf("Found: %s (%s)", safeTerminalText(peer.Name), status)
}

// handleIncomingPairing asks whether to accept a peer's pairing request.
func (cmd *SyncCmd) handleIncomingPairing(ctx context.Context, session *pawsync.Session, request pawsync.PairingRequest, input <-chan syncInput) (bool, error) {
	code, err := request.VerificationCode()
	if err != nil {
		_ = request.Decline()
		return false, err
	}
	localVault, _ := session.VaultReferences()
	if err := cmd.Infof("\nPairing request from %s\n\n%s\n\nVerification code: %s\n", safeTerminalText(request.Name), formatPairingVaultReferences(request.Name, localVault, request.Vault), formatSyncCode(code)); err != nil {
		_ = request.Decline()
		return true, err
	}
	accepted, err := cmd.askSyncYesNo(ctx, session, input, nil, nil, "Does this code match the one on "+safeTerminalText(request.Name)+"? Confirm pairing? [y/N]")
	if err != nil {
		_ = request.Decline()
		return true, err
	}
	if !accepted {
		return false, request.Decline()
	}
	if err := request.Accept(); err != nil {
		return false, err
	}
	if err := cmd.Infof("Waiting for %s to continue...\n", safeTerminalText(request.Name)); err != nil {
		return true, err
	}
	if err := request.Wait(ctx); err != nil {
		if !errors.Is(err, context.Canceled) {
			if writeErr := cmd.Warnf("Pairing with %s failed: %s\n", safeTerminalText(request.Name), safeTerminalText(err.Error())); writeErr != nil {
				return true, writeErr
			}
		}
		return true, nil
	}
	return true, cmd.waitForSyncOutcome(ctx, session)
}

// waitForSyncOutcome waits for the active synchronization session to finish.
func (cmd *SyncCmd) waitForSyncOutcome(ctx context.Context, session *pawsync.Session) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-session.SyncConnectionLost():
		return fmt.Errorf("connection lost; sync outcome is unknown")
	case successful := <-session.SyncOutcomes():
		if successful {
			return cmd.Infof("Sync completed.\n")
		}
		if session.SyncOutcomeCancelled() {
			return cmd.Infof("Sync cancelled by the other device.\n")
		}
		return cmd.Infof("Sync did not complete.\n")
	}
}

// askSyncYesNo prompts for confirmation while continuing to handle incoming sync requests.
func (cmd *SyncCmd) askSyncYesNo(ctx context.Context, session *pawsync.Session, input <-chan syncInput, incoming <-chan pawsync.PairingRequest, incomingSync <-chan string, prompt string) (bool, error) {
	for {
		if err := cmd.Infof("%s ", prompt); err != nil {
			return false, err
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case request, ok := <-incoming:
			if !ok {
				incoming = nil
				continue
			}
			selected, err := cmd.handleIncomingPairing(ctx, session, request, input)
			if selected {
				if err != nil {
					return false, err
				}
				return false, errSyncResponderSelected
			}
			if err != nil {
				if writeErr := cmd.Warnf("Pairing request failed: %s\n", safeTerminalText(err.Error())); writeErr != nil {
					return false, writeErr
				}
			}
		case device, ok := <-incomingSync:
			if !ok {
				incomingSync = nil
				continue
			}
			if err := cmd.Infof("\nSyncing with %s...\n", safeTerminalText(device)); err != nil {
				return false, err
			}
			if err := cmd.waitForSyncOutcome(ctx, session); err != nil {
				return false, err
			}
			return false, errSyncResponderSelected
		case answer := <-input:
			if answer.err != nil {
				return false, answer.err
			}
			switch strings.ToLower(strings.TrimSpace(answer.line)) {
			case "y":
				return true, nil
			case "", "n":
				return false, nil
			default:
				if err := cmd.Infof("Please answer y or n.\n"); err != nil {
					return false, err
				}
			}
		}
	}
}

// completedSyncOperations counts plan entries that finished without being skipped.
func completedSyncOperations(entries []pawsync.PlanEntry) int {
	completed := 0
	for _, entry := range entries {
		if entry.Decision != pawsync.Skip {
			completed++
		}
	}
	return completed
}

// formatSyncCode groups a pairing code into readable chunks.
func formatSyncCode(code string) string {
	if len(code) == 6 {
		return code[:3] + " " + code[3:]
	}
	return code
}

// formatVaultReferences formats both vault references for display.
func formatVaultReferences(local, remote pawsync.VaultReference) (string, string) {
	return formatVaultReference(local, shortVaultID(local.ID)), formatVaultReference(remote, shortVaultID(remote.ID))
}

// formatVaultReference formats a vault name and abbreviated ID.
func formatVaultReference(reference pawsync.VaultReference, prefix string) string {
	if prefix == "" {
		return safeTerminalText(reference.Name)
	}
	return fmt.Sprintf("%s (%s)", safeTerminalText(reference.Name), prefix)
}

// formatSyncVaultSummary describes the local and remote vaults in a sync session.
func formatSyncVaultSummary(peerName string, local, remote pawsync.VaultReference) string {
	peerName = safeTerminalText(peerName)
	localReference, remoteReference := formatVaultReferences(local, remote)
	return fmt.Sprintf("\nSync with %s\n\nThis device: %s\n%s: %s\n", peerName, localReference, peerName, remoteReference)
}

// formatPairingVaultReferences describes the vaults involved in a pairing request.
func formatPairingVaultReferences(peerName string, local, remote pawsync.VaultReference) string {
	peerName = safeTerminalText(peerName)
	localReference, remoteReference := formatVaultReferences(local, remote)
	if local.Name == "" {
		localReference = "New vault (created after pairing)"
	}
	if remote.Name == "" {
		remoteReference = "New clone (vault not created yet)"
	}
	return fmt.Sprintf("This device: %s\n%-12s %s", localReference, peerName+":", remoteReference)
}

// syncWithPeer establishes a peer session and synchronizes the selected vault.
func (cmd *SyncCmd) syncWithPeer(ctx context.Context, session *pawsync.Session, vault *model.Vault, peer pawsync.Peer, trusted map[string]bool, input <-chan syncInput) (resultErr error) {
	shouldNotify := false
	successful := false
	defer func() {
		if !shouldNotify {
			return
		}
		notifyCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var err error
		if !successful && (resultErr == nil || errors.Is(resultErr, errCanceled) || errors.Is(resultErr, context.Canceled)) {
			err = session.NotifySyncCancelled(notifyCtx, peer)
		} else {
			err = session.NotifySyncComplete(notifyCtx, peer, successful)
		}
		if err != nil {
			if writeErr := cmd.Warnf("Could not notify %s that Sync ended: %s\n", safeTerminalText(peer.Name), safeTerminalText(err.Error())); writeErr != nil {
				resultErr = errors.Join(resultErr, writeErr)
			}
		}
	}()
	if !trusted[peer.Fingerprint] {
		if err := cmd.Infof("Pairing with %s\n", safeTerminalText(peer.Name)); err != nil {
			return err
		}
		pairing, err := session.RequestPairing(ctx, peer)
		if err != nil {
			return fmt.Errorf("request pairing: %w", err)
		}
		localVault, remoteVault := session.VaultReferences()
		if err := cmd.Infof("\n%s\n\nVerification code: %s\nConfirm this code on %s.\nWaiting for confirmation...\n", formatPairingVaultReferences(peer.Name, localVault, remoteVault), formatSyncCode(pairing.Code()), safeTerminalText(peer.Name)); err != nil {
			return err
		}
		if err := pairing.Confirm(ctx, pairing.Code()); err != nil {
			_ = pairing.Cancel(ctx)
			return fmt.Errorf("confirm pairing: %w", err)
		}
		shouldNotify = true
	}
	local, err := pawsync.BuildManifest(ctx, cmd.storage, vault)
	if err != nil {
		return err
	}
	if trusted[peer.Fingerprint] {
		shouldNotify = true
	}
	remote, err := session.RemoteManifest(ctx, peer)
	if err != nil {
		return err
	}
	if _, err := session.RemoteVaultInfo(ctx); err != nil {
		return err
	}
	diff, err := pawsync.BuildDiff(local, remote)
	if err != nil {
		return err
	}
	plan, err := pawsync.BuildPlan(diff, local, remote)
	if err != nil {
		return err
	}
	if err := plan.RequireDecisions(); err != nil {
		return err
	}
	localVault, remoteVault := session.VaultReferences()
	if err := cmd.Infof("%s", formatSyncVaultSummary(peer.Name, localVault, remoteVault)); err != nil {
		return err
	}
	successful, err = cmd.reviewSyncPlan(ctx, session, peer, local, remote, diff, plan, input)
	return err
}

// reviewSyncPlan presents planned changes and asks the user whether to continue.
func (cmd *SyncCmd) reviewSyncPlan(ctx context.Context, session *pawsync.Session, peer pawsync.Peer, local, remote *pawsync.Manifest, diff []pawsync.Difference, plan *pawsync.Plan, input <-chan syncInput) (bool, error) {
	if len(plan.Entries) == 0 {
		if err := cmd.Infof("No changes to apply.\n"); err != nil {
			return false, err
		}
		return true, nil
	}
	identical, localOnly, remoteOnly, different := syncDiffCounts(diff)
	if err := cmd.Infof("\n  %d identical items\n  %d only on this device\n  %d only on %s\n  %d with different versions\n\n%d items require a decision.\n", identical, localOnly, remoteOnly, safeTerminalText(peer.Name), different, len(plan.Entries)); err != nil {
		return false, err
	}
	for index := range plan.Entries {
		entry := &plan.Entries[index]
		localItem := findManifestItem(local, entry.ItemID)
		remoteItem := findManifestItem(remote, entry.ItemID)
		item := localItem
		if item == nil {
			item = remoteItem
		}
		if err := cmd.Infof("\n[%d/%d] %s\n", index+1, len(plan.Entries), syncItemName(item)); err != nil {
			return false, err
		}
		choice := ""
		switch entry.Kind {
		case pawsync.LocalOnly:
			if err := cmd.Infof("Only on this device\n"); err != nil {
				return false, err
			}
		case pawsync.RemoteOnly:
			if err := cmd.Infof("Only on %s\n", safeTerminalText(peer.Name)); err != nil {
				return false, err
			}
		case pawsync.ContentDifferent, pawsync.StateDifferent:
			if err := cmd.Infof("Different versions\n\n%s\n", formatSyncVersionTimes(localItem, remoteItem, peer.Name)); err != nil {
				return false, err
			}
		}
		for _, option := range syncDecisionMenu(entry.Kind, safeTerminalText(peer.Name)) {
			if err := cmd.Infof("\n  %s", option); err != nil {
				return false, err
			}
		}
		if err := cmd.Infof("\n"); err != nil {
			return false, err
		}
		for choice == "" {
			if err := cmd.Infof("Choice: "); err != nil {
				return false, err
			}
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			case answer := <-input:
				if answer.err != nil {
					return false, answer.err
				}
				decision, quit, err := parseSyncDecision(entry.Kind, answer.line)
				if err != nil {
					if writeErr := cmd.Warnf("%v\n", err); writeErr != nil {
						return false, writeErr
					}
					continue
				}
				if quit {
					return false, errCanceled
				}
				if err := plan.SetDecision(entry.ItemID, decision); err != nil {
					return false, err
				}
				choice = answer.line
			}
		}
	}
	if err := plan.Validate(); err != nil {
		return false, err
	}
	summary := plan.Summary()
	return cmd.executeReviewedSyncPlan(ctx, session, peer, local, remote, plan, summary, input)
}

// syncDiffCounts groups differences by whether items match or exist on either side.
func syncDiffCounts(diff []pawsync.Difference) (identical, localOnly, remoteOnly, different int) {
	for _, item := range diff {
		switch item.Kind {
		case pawsync.Identical:
			identical++
		case pawsync.LocalOnly:
			localOnly++
		case pawsync.RemoteOnly:
			remoteOnly++
		default:
			different++
		}
	}
	return identical, localOnly, remoteOnly, different
}

// executeReviewedSyncPlan runs a plan after user approval and reports its progress.
func (cmd *SyncCmd) executeReviewedSyncPlan(
	ctx context.Context,
	session *pawsync.Session,
	peer pawsync.Peer,
	local, remote *pawsync.Manifest,
	plan *pawsync.Plan,
	summary pawsync.PlanSummary,
	input <-chan syncInput,
) (bool, error) {
	operationCount := summary.CopyLocalToRemote + summary.CopyRemoteToLocal + summary.DeleteLocal + summary.DeleteRemote
	if operationCount == 0 {
		if err := cmd.Infof("No changes to apply.\n"); err != nil {
			return true, err
		}
		return true, nil
	}
	peerName := safeTerminalText(peer.Name)
	if err := cmd.Infof("\nReady to sync with %s\n\n%s", peerName, formatSyncPlanSummary(peerName, summary)); err != nil {
		return false, err
	}
	confirmed, err := cmd.askSyncYesNo(ctx, nil, input, nil, nil, "Proceed? [y/N]")
	if err != nil {
		return false, err
	}
	if !confirmed {
		return false, nil
	}
	if err := cmd.Infof("\nSyncing with %s...\n", peerName); err != nil {
		return false, err
	}
	operation := 0
	progressCtx, cancelProgress := context.WithCancel(ctx)
	defer cancelProgress()
	var writeErr error
	result, err := session.ExecuteWithProgress(progressCtx, peer, plan, func(entry pawsync.PlanEntry, started bool, operationErr error) {
		if writeErr != nil {
			return
		}
		if entry.Decision == pawsync.Skip {
			return
		}
		if started {
			operation++
			writeErr = cmd.Infof("[%d/%d] %s... ", operation, operationCount, syncProgressLabel(entry, syncItemName(manifestItem(local, remote, entry.ItemID)), peerName))
			if writeErr != nil {
				cancelProgress()
			}
			return
		}
		if operationErr == nil {
			writeErr = cmd.Infof("Done\n")
			if writeErr != nil {
				cancelProgress()
			}
			return
		}
		writeErr = cmd.Warnf("Failed\n")
		if writeErr != nil {
			cancelProgress()
		}
	})
	if writeErr != nil {
		return false, writeErr
	}
	if err != nil {
		if writeErr := cmd.Warnf("Sync stopped.\n\n%d operations completed.\n", completedSyncOperations(result.Completed)); writeErr != nil {
			return false, writeErr
		}
		if result.Failed != nil && (result.Failed.Decision == pawsync.CopyLocalToRemote || result.Failed.Decision == pawsync.DeleteRemote) {
			if writeErr := cmd.Warnf("The current operation may have completed on the other device.\n"); writeErr != nil {
				return false, writeErr
			}
		}
		if writeErr := cmd.Warnf("Run Sync again to compare the current vault states.\n"); writeErr != nil {
			return false, writeErr
		}
		return false, err
	}
	return true, nil
}

// syncProgressLabel describes the item and direction of a plan operation.
func syncProgressLabel(entry pawsync.PlanEntry, item, device string) string {
	switch entry.Decision {
	case pawsync.CopyLocalToRemote:
		return item + " → " + device
	case pawsync.CopyRemoteToLocal:
		return item + " → this device"
	case pawsync.DeleteLocal:
		return "Delete " + item + " from this device"
	case pawsync.DeleteRemote:
		return "Delete " + item + " from " + device
	default:
		return item
	}
}

// formatSyncPlanSummary describes the planned changes for a peer.
func formatSyncPlanSummary(device string, summary pawsync.PlanSummary) string {
	var output strings.Builder
	if summary.CopyLocalToRemote > 0 {
		fmt.Fprintf(&output, "  Copy to %s: %d\n", device, summary.CopyLocalToRemote)
	}
	if summary.CopyRemoteToLocal > 0 {
		fmt.Fprintf(&output, "  Copy to this device: %d\n", summary.CopyRemoteToLocal)
	}
	if summary.DeleteLocal > 0 {
		fmt.Fprintf(&output, "  Delete from this device: %d\n", summary.DeleteLocal)
	}
	if summary.DeleteRemote > 0 {
		fmt.Fprintf(&output, "  Delete from %s: %d\n", device, summary.DeleteRemote)
	}
	if summary.Skipped > 0 {
		fmt.Fprintf(&output, "  Skip: %d\n", summary.Skipped)
	}
	return output.String()
}

// manifestItem returns the item for an ID from either manifest.
func manifestItem(local, remote *pawsync.Manifest, id string) *pawsync.ManifestItem {
	item := findManifestItem(local, id)
	if item == nil {
		item = findManifestItem(remote, id)
	}
	return item
}

// findManifestItem looks up an item by ID in a manifest.
func findManifestItem(manifest *pawsync.Manifest, id string) *pawsync.ManifestItem {
	if manifest == nil {
		return nil
	}
	for index := range manifest.Items {
		if manifest.Items[index].ID == id {
			return &manifest.Items[index]
		}
	}
	return nil
}

// syncItemName returns a safe display name for a manifest item.
func syncItemName(item *pawsync.ManifestItem) string {
	if item == nil {
		return "Item"
	}
	title := strings.TrimSpace(item.Title)
	if title == "" {
		title = "Untitled item"
	}
	typeName := item.Type.Label()
	if item.Type.IsZero() {
		typeName = "Item"
	}
	return typeName + " / " + safeTerminalText(title)
}

// formatSyncTimestamp formats an item's modification time for display.
func formatSyncTimestamp(item *pawsync.ManifestItem) string {
	if item == nil || item.ModifiedAt == nil || *item.ModifiedAt == 0 {
		return "Unknown"
	}
	return time.Unix(int64(*item.ModifiedAt), 0).Local().Format(humanTimeLayout)
}

// formatSyncVersionTimes displays the local and remote modification times.
func formatSyncVersionTimes(local, remote *pawsync.ManifestItem, remoteName string) string {
	return fmt.Sprintf("This device: %s\n%-12s %s", formatSyncTimestamp(local), safeTerminalText(remoteName)+":", formatSyncTimestamp(remote))
}
