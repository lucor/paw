// SPDX-FileCopyrightText: 2023-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

// Package agent implements Paw's SSH agent and vault authorization sessions.
// Each unlock creates a session that keeps its vault-owned keys available until
// the session is revoked or expires.
package agent

import (
	"context"
	"crypto"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"time"

	"go.lucor.dev/paw/internal/browser"
	"go.lucor.dev/paw/internal/paw"
	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"
)

// ErrOperationUnsupported indicates that an agent operation is unsupported.
var ErrOperationUnsupported = errors.New("operation unsupported")

// Type identifies the mode in which an agent is running.
type Type string

// IsZero reports whether t does not identify an agent mode.
func (t Type) IsZero() bool {
	return t == ""
}

const (
	// ManagedKeyExtension performs vault-scoped operations on managed SSH keys.
	ManagedKeyExtension = "ssh-key@paw"
	// CLI identifies an agent started in CLI mode.
	CLI = "CLI"
	// GUI identifies an agent started in GUI mode.
	GUI = "GUI"
)

// NewCLI creates an agent for command-line use.
func NewCLI() *Agent {
	return &Agent{
		keyring:     sshagent.NewKeyring(),
		lockKeyring: sshagent.NewKeyring(),
		sessions:    make(map[string]session),
		managedKeys: make(map[string]managedKey),
		t:           CLI,
	}
}

// GUICallbacks contains the operations that the GUI provides to the agent.
// Nil UnlockVault disables on-demand vault unlocking. Nil AuthorizeBrowser
// disables browser authorization. Each nil browser callback disables its operation.
type GUICallbacks struct {
	// UnlockVault receives the canonical vault ID and requester metadata. It runs
	// without the agent lock and must authorize the vault and register its managed
	// keys before returning nil. An error rejects the signing request.
	UnlockVault func(vaultID string, requester Requester) error
	// AuthorizeBrowser checks existing consent or asks the user for consent.
	AuthorizeBrowser BrowserAuthorize
	// SearchBrowser returns login summaries after consent.
	SearchBrowser BrowserSearch
	// GetLogin returns requested credentials after consent. It runs without the
	// agent lock and must read GUI state on the Fyne thread.
	GetLogin BrowserGet
	// ViewLogin opens a detail on the Fyne thread after checking consent.
	ViewLogin func(context.Context, uint64, browser.LoginViewParams) string
	// NewLogin opens the normal editor on the Fyne thread.
	NewLogin func(context.Context, uint64, browser.LoginNewParams) string
	// AddLoginWebsite opens an unsaved proposal on the Fyne thread.
	AddLoginWebsite func(context.Context, uint64, browser.LoginAddWebsiteParams) string
	// OpenVault navigates on the Fyne thread after checking the consent generation.
	OpenVault func(context.Context, uint64, browser.VaultOpenParams) string
}

// NewGUI creates an agent for the graphical application.
func NewGUI(callbacks GUICallbacks) *Agent {
	a := &Agent{
		keyring:     sshagent.NewKeyring(),
		lockKeyring: sshagent.NewKeyring(),
		sessions:    make(map[string]session),
		managedKeys: make(map[string]managedKey),
		t:           GUI,
		callbacks:   callbacks,
	}
	return a
}

// Agent implements the SSH agent protocol and Paw's vault session extensions.
type Agent struct {
	t Type

	// keyring holds key material and performs SSH signing operations.
	keyring sshagent.Agent
	// lockKeyring is separate because session cleanup must remove key material
	// even while the agent is locked. It stores the passphrase state without keys.
	lockKeyring sshagent.Agent

	// mu protects sessions, managedKeys, browser invalidation, locked, and
	// operations on both keyrings.
	// It serializes session transitions with their corresponding key changes.
	mu       sync.Mutex
	sessions map[string]session
	// callbacks supplies optional GUI operations to the agent.
	callbacks GUICallbacks
	// The agent owns the epoch under mu. Close cancels it, and each connection
	// retains only the epoch in which it was authorized. The GUI can revoke
	// consent independently by changing its generation.
	browserEpoch       context.Context
	cancelBrowserEpoch context.CancelFunc
	browserShutdown    bool
	// managedKeys retains public identities after session revocation removes
	// private keys, so List can still show keys after their vaults lock.
	managedKeys map[string]managedKey
	locked      bool
}

// managedKey retains public identity and session ownership after key removal.
type managedKey struct {
	key      *sshagent.Key
	vaultID  string
	sessions map[string]bool
}

// session records one vault authorization and its connection or expiration owner.
type session struct {
	expire    *time.Time
	id        string
	key       *paw.Key
	vaultName string
	timer     *time.Timer
	owner     string
}

// Close invalidates browser consent and revokes sessions and their vault keys.
func (a *Agent) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closeLocked()
	return nil
}

// Shutdown permanently rejects browser authorization and revokes agent state.
// Unlike Close, this is used only when the serving process is stopping.
func (a *Agent) Shutdown() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.browserShutdown = true
	a.closeLocked()
	return nil
}

// closeLocked revokes keys and cancels consent while the caller holds mu.
func (a *Agent) closeLocked() {
	if a.cancelBrowserEpoch != nil {
		a.cancelBrowserEpoch()
		a.browserEpoch = nil
		a.cancelBrowserEpoch = nil
	}
	for id := range a.sessions {
		a.revokeSessionLocked(id)
	}
	for id, managed := range a.managedKeys {
		for sessionID := range managed.sessions {
			a.revokeSessionKeysLocked(sessionID, managed.vaultID)
		}
		delete(a.managedKeys, id)
	}
}

/* sshagent.ExtendedAgent implementation */
var _ sshagent.ExtendedAgent = &Agent{}

var errAgentLocked = errors.New("agent: locked")

// Add adds a key that is not managed by a Paw vault.
func (a *Agent) Add(key sshagent.AddedKey) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.locked {
		return errAgentLocked
	}
	signer, err := ssh.NewSignerFromKey(key.PrivateKey)
	if err != nil {
		return err
	}
	if _, managed := a.managedKeys[string(signer.PublicKey().Marshal())]; managed {
		return errors.New("ssh key is Paw-managed")
	}
	return a.keyring.Add(key)
}

// addManagedKey registers a key for an authorized vault session.
func (a *Agent) addManagedKey(key crypto.PrivateKey, comment, vaultID, sessionID string) error {
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		return err
	}
	blob := string(signer.PublicKey().Marshal())
	a.mu.Lock()
	defer a.mu.Unlock()
	a.expireSessionsLocked(time.Now())
	if a.locked {
		return errAgentLocked
	}
	s, ok := a.sessions[sessionID]
	if !ok || s.vaultName != vaultID || (s.expire != nil && !time.Now().Before(*s.expire)) {
		return errors.New("vault authorization is not active")
	}
	if managed, exists := a.managedKeys[blob]; exists {
		if managed.vaultID != vaultID {
			return errors.New("ssh key is managed by another vault")
		}
	} else {
		keys, err := a.keyring.List()
		if err != nil {
			return err
		}
		for _, loaded := range keys {
			if string(loaded.Blob) == blob {
				return errors.New("ssh key is already loaded as an external key")
			}
		}
	}
	if err := a.keyring.Add(sshagent.AddedKey{PrivateKey: key, Comment: comment}); err != nil {
		return err
	}
	managed := a.managedKeys[blob]
	if managed.sessions == nil {
		managed = managedKey{
			key: &sshagent.Key{
				Format:  signer.PublicKey().Type(),
				Blob:    signer.PublicKey().Marshal(),
				Comment: comment,
			},
			vaultID:  vaultID,
			sessions: make(map[string]bool),
		}
	}
	managed.key.Comment = comment
	managed.sessions[sessionID] = true
	a.managedKeys[blob] = managed
	return nil
}

// updateManagedKeyComment changes metadata without changing key material or authorizations.
func (a *Agent) updateManagedKeyComment(key ssh.PublicKey, comment, vaultID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	managed, ok := a.managedKeys[string(key.Marshal())]
	if !ok {
		return nil
	}
	if managed.vaultID != vaultID {
		return errors.New("ssh key belongs to another vault")
	}
	managed.key.Comment = comment
	a.managedKeys[string(key.Marshal())] = managed
	return nil
}

// removeManagedKey removes a vault-owned key after checking its vault owner.
func (a *Agent) removeManagedKey(key ssh.PublicKey, vaultID string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if managed, ok := a.managedKeys[string(key.Marshal())]; ok {
		if managed.vaultID != vaultID {
			return errors.New("ssh key belongs to another vault")
		}
		if len(managed.sessions) > 0 {
			if err := a.keyring.Remove(key); err != nil {
				return err
			}
		}
		delete(a.managedKeys, string(key.Marshal()))
	}
	return nil
}

// List returns available keys and public identities retained after vault sessions end.
func (a *Agent) List() ([]*sshagent.Key, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.locked {
		return nil, nil
	}
	keys, err := a.keyring.List()
	if err != nil {
		return keys, err
	}
	seen := make(map[string]bool)
	for i, key := range keys {
		blob := string(key.Marshal())
		seen[blob] = true
		if managed, ok := a.managedKeys[blob]; ok {
			updated := *key
			updated.Comment = managed.key.Comment
			keys[i] = &updated
		}
	}
	for blob, managed := range a.managedKeys {
		if !seen[blob] {
			updated := *managed.key
			keys = append(keys, &updated)
			seen[blob] = true
		}
	}
	return keys, nil
}

// Lock blocks key operations until Unlock validates the same passphrase.
func (a *Agent) Lock(passphrase []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.lockKeyring.Lock(passphrase); err != nil {
		return err
	}
	a.locked = true
	return nil
}

// Remove removes a key using standard SSH agent semantics without checking vault ownership.
func (a *Agent) Remove(key ssh.PublicKey) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.removeLocked(key)
}

// removeLocked removes a key while the caller holds a.mu.
func (a *Agent) removeLocked(key ssh.PublicKey) error {
	blob := string(key.Marshal())
	managed, ok := a.managedKeys[blob]
	if a.locked {
		return errAgentLocked
	}
	if !ok || len(managed.sessions) > 0 {
		if err := a.keyring.Remove(key); err != nil {
			return err
		}
	}
	delete(a.managedKeys, blob)
	return nil
}

// RemoveAll removes all keys while preserving active vault sessions.
func (a *Agent) RemoveAll() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.locked {
		return errAgentLocked
	}
	if err := a.keyring.RemoveAll(); err != nil {
		return err
	}
	clear(a.managedKeys)
	return nil
}

// Sign signs data with key if it is available and authorized.
func (a *Agent) Sign(key ssh.PublicKey, data []byte) (*ssh.Signature, error) {
	return a.sign(key, data, 0, false, false, Requester{})
}

// sign signs data while checking agent lock state and any managed-key session.
func (a *Agent) sign(key ssh.PublicKey, data []byte, flags sshagent.SignatureFlags, withFlags, managedOnly bool, requester Requester) (*ssh.Signature, error) {
	a.mu.Lock()
	if a.locked {
		a.mu.Unlock()
		return nil, errAgentLocked
	}
	a.expireSessionsLocked(time.Now())
	managed, ok := a.managedKeys[string(key.Marshal())]
	if managedOnly && !ok {
		a.mu.Unlock()
		return nil, errors.New("paw-managed key is not active")
	}
	// Expiration processing removes inactive IDs from managed.sessions.
	if ok && len(managed.sessions) == 0 {
		unlockVault := a.callbacks.UnlockVault
		vaultID := managed.vaultID
		if unlockVault == nil {
			a.mu.Unlock()
			if managedOnly {
				return nil, errors.New("paw-managed key is not active")
			}
			return nil, errors.New("key is locked")
		}
		a.mu.Unlock()
		if err := unlockVault(vaultID, requester); err != nil {
			return nil, err
		}
		a.mu.Lock()
		if a.locked {
			a.mu.Unlock()
			return nil, errAgentLocked
		}
		a.expireSessionsLocked(time.Now())
		managed, ok = a.managedKeys[string(key.Marshal())]
		if !ok || managed.vaultID != vaultID || len(managed.sessions) == 0 {
			a.mu.Unlock()
			if managedOnly {
				return nil, errors.New("paw-managed key is not active")
			}
			return nil, errors.New("key is locked")
		}
	}
	defer a.mu.Unlock()
	if withFlags {
		if v, ok := a.keyring.(sshagent.ExtendedAgent); ok {
			return v.SignWithFlags(key, data, flags)
		}
		return nil, sshagent.ErrExtensionUnsupported
	}
	return a.keyring.Sign(key, data)
}

// Signers returns signers for available keys, guarding managed keys by session.
func (a *Agent) Signers() ([]ssh.Signer, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.locked {
		return nil, errAgentLocked
	}
	signers, err := a.keyring.Signers()
	if err != nil {
		return nil, err
	}
	filtered := make([]ssh.Signer, 0, len(signers))
	for _, signer := range signers {
		if _, managed := a.managedKeys[string(signer.PublicKey().Marshal())]; !managed {
			filtered = append(filtered, signer)
		} else {
			filtered = append(filtered, managedSigner{agent: a, key: signer.PublicKey()})
		}
	}
	return filtered, nil
}

// Unlock allows key operations after validating the passphrase recorded by Lock.
func (a *Agent) Unlock(passphrase []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := a.lockKeyring.Unlock(passphrase); err != nil {
		return err
	}
	a.locked = false
	return nil
}

// SignWithFlags signs data using the requested SSH signature flags.
func (a *Agent) SignWithFlags(key ssh.PublicKey, data []byte, flags sshagent.SignatureFlags) (*ssh.Signature, error) {
	return a.sign(key, data, flags, true, false, Requester{})
}

// managedSigner keeps vault-owned signing subject to the current session state.
type managedSigner struct {
	agent *Agent
	key   ssh.PublicKey
}

// PublicKey returns the signer's public key.
func (s managedSigner) PublicKey() ssh.PublicKey { return s.key }

// Sign signs data only while a vault session still authorizes the key.
func (s managedSigner) Sign(_ io.Reader, data []byte) (*ssh.Signature, error) {
	return s.agent.sign(s.key, data, 0, false, true, Requester{})
}

// SignWithAlgorithm signs data with an explicitly requested SSH algorithm.
func (s managedSigner) SignWithAlgorithm(_ io.Reader, data []byte, algorithm string) (*ssh.Signature, error) {
	switch algorithm {
	case ssh.KeyAlgoRSASHA256:
		return s.agent.sign(s.key, data, sshagent.SignatureFlagRsaSha256, true, true, Requester{})
	case ssh.KeyAlgoRSASHA512:
		return s.agent.sign(s.key, data, sshagent.SignatureFlagRsaSha512, true, true, Requester{})
	case "", s.key.Type():
		return s.agent.sign(s.key, data, 0, false, true, Requester{})
	default:
		return nil, errors.New("unsupported signature algorithm")
	}
}

// expireSession revokes id after its expiration time has passed.
func (a *Agent) expireSession(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if s, ok := a.sessions[id]; ok && s.expire != nil && !time.Now().Before(*s.expire) {
		a.revokeSessionLocked(id)
	}
}

// encodePrivateKey encodes key in OpenSSH format with comment.
func encodePrivateKey(key crypto.PrivateKey, comment string) ([]byte, error) {
	block, err := ssh.MarshalPrivateKey(key, comment)
	if err != nil {
		return nil, err
	}
	return pem.EncodeToMemory(block), nil
}

// Extension dispatches supported Paw protocol extensions.
func (a *Agent) Extension(extensionType string, contents []byte) ([]byte, error) {
	if extensionType == SessionExtension {
		return a.processSessionRequest(contents)
	}
	if extensionType == TypeExtension {
		return a.processTypeRequest(contents)
	}
	if extensionType == ManagedKeyExtension {
		return a.processManagedKeyRequest(contents)
	}
	return nil, sshagent.ErrExtensionUnsupported
}

// serveConn serves one SSH agent connection and revokes its owned sessions on exit.
func (a *Agent) serveConn(c net.Conn) {
	defer c.Close()
	owner := fmt.Sprintf("%p", c)
	if err := sshagent.ServeAgent(&connectionAgent{Agent: a, owner: owner}, c); err != io.EOF {
		log.Println("Agent client connection ended with error:", err)
	}
	a.revokeOwner(owner)
}

// serveSSHConn serves standard SSH agent operations without exposing Paw extensions.
func (a *Agent) serveSSHConn(c net.Conn, requester Requester) {
	defer c.Close()
	if err := sshagent.ServeAgent(sshOnlyAgent{
		Agent:     a,
		requester: requester,
	}, c); err != io.EOF {
		log.Println("SSH agent client connection ended with error:", err)
	}
}

// sshOnlyAgent exposes standard SSH agent operations and rejects extensions.
type sshOnlyAgent struct {
	*Agent
	requester Requester
}

// Sign forwards the connection's requester to the on-demand unlock callback.
func (a sshOnlyAgent) Sign(key ssh.PublicKey, data []byte) (*ssh.Signature, error) {
	return a.Agent.sign(key, data, 0, false, false, a.requester)
}

// SignWithFlags preserves the requester for signing with explicit flags.
func (a sshOnlyAgent) SignWithFlags(key ssh.PublicKey, data []byte, flags sshagent.SignatureFlags) (*ssh.Signature, error) {
	return a.Agent.sign(key, data, flags, true, false, a.requester)
}

// Extension rejects every extension request on an SSH-only connection.
func (sshOnlyAgent) Extension(string, []byte) ([]byte, error) {
	return nil, sshagent.ErrExtensionUnsupported
}

// connectionAgent owns browser consent and GUI-created sessions for one client.
type connectionAgent struct {
	*Agent
	owner                  string
	browserAuthorizedEpoch context.Context
	browserGUIGeneration   uint64
}

// Extension handles Paw operations that require a connection owner.
func (c *connectionAgent) Extension(name string, contents []byte) ([]byte, error) {
	if name == browser.Extension {
		return c.browserExtension(contents)
	}
	if name == SessionExtension && len(contents) > 0 && contents[0] == SessionActionUnlock {
		return c.Agent.createOwnedUnlock(contents[1:], c.owner)
	}
	return c.Agent.Extension(name, contents)
}

// revokeOwner revokes all sessions created by a closed client connection.
func (a *Agent) revokeOwner(owner string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, s := range a.sessions {
		if s.owner == owner {
			a.revokeSessionLocked(id)
		}
	}
}
