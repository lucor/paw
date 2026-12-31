// SPDX-FileCopyrightText: 2023-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

import (
	"bytes"
	"crypto"
	jsoncompat "encoding/json"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"

	"go.lucor.dev/paw/internal/paw"
	"golang.org/x/crypto/ssh"
	sshagent "golang.org/x/crypto/ssh/agent"
)

const (
	dialTimeout    = 100 * time.Millisecond
	requestTimeout = 5 * time.Second
)

// ErrConnection marks failures caused by a broken agent connection.
var ErrConnection = errors.New("agent connection failed")

// IsConnectionError reports whether err was caused by a broken agent connection.
func IsConnectionError(err error) bool {
	return errors.Is(err, ErrConnection)
}

// PawAgent combines SSH key operations, Paw session extensions and client cleanup.
type PawAgent interface {
	SSHAgent
	PawSessionExtendedAgent
	PawTypeExtendedAgent
	Close() error
}

// SSHAgent provides Paw's vault-scoped SSH key operations.
type SSHAgent interface {
	// AddSSHKey registers a private key for an authorized vault session.
	AddSSHKey(key crypto.PrivateKey, comment, vaultID, sessionID string) error
	// RemoveSSHKey removes a managed SSH identity owned by the vault.
	RemoveSSHKey(key ssh.PublicKey, vaultID string) error
	// UpdateSSHKeyComment updates a managed SSH identity's comment for the vault.
	UpdateSSHKeyComment(key ssh.PublicKey, comment, vaultID string) error
}

// PawSessionExtendedAgent provides Paw's vault session operations.
type PawSessionExtendedAgent interface {
	Key(vaultName string, sessionID string) (*paw.Key, error)
	Lock(vaultName string) error
	Sessions() ([]Session, error)
	Unlock(vaultName string, key *paw.Key, lifetime time.Duration) (string, error)
	Revoke(vaultID, sessionID string) error
	DeleteVault(vaultID string) error
}

// PawTypeExtendedAgent reports the mode of a Paw agent.
type PawTypeExtendedAgent interface {
	Type() (Type, error)
}

var _ PawAgent = &client{}

// client holds one connection to a Paw agent.
type client struct {
	sshclient sshagent.ExtendedAgent
	conn      net.Conn
	mu        sync.Mutex
}

// NewClient connects to a Paw agent over the SSH agent protocol.
func NewClient(socketPath string) (PawAgent, error) {
	c, err := dialClient(socketPath)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// dialClient opens a connection for an SSH or browser agent client.
func dialClient(socketPath string) (*client, error) {
	a, err := dialWithTimeout(socketPath, dialTimeout)
	if err != nil {
		return nil, err
	}

	c := &client{
		sshclient: sshagent.NewClient(a),
		conn:      a,
	}

	return c, nil
}

// Close closes the connection to the agent.
func (c *client) Close() error { return c.conn.Close() }

// extension sends one request and marks transport failures for reconnection.
func (c *client) extension(name string, payload []byte) ([]byte, error) {
	return c.extensionWithTimeout(name, payload, requestTimeout)
}

// extensionWithTimeout serializes a request and sets a maximum time for the peer to respond.
func (c *client) extensionWithTimeout(name string, payload []byte, timeout time.Duration) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	deadline := time.Now().Add(timeout)
	if err := c.conn.SetDeadline(deadline); err != nil {
		_ = c.conn.Close()
		return nil, fmt.Errorf("%w: set request deadline: %v", ErrConnection, err)
	}
	response, err := c.sshclient.Extension(name, payload)
	if clearErr := c.conn.SetDeadline(time.Time{}); clearErr != nil {
		_ = c.conn.Close()
		return nil, fmt.Errorf("%w: clear request deadline: %v", ErrConnection, clearErr)
	}
	if err == nil {
		return response, nil
	}
	var networkError net.Error
	if strings.HasPrefix(err.Error(), "agent: client error:") || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) || errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET) || errors.As(err, &networkError) {
		_ = c.conn.Close()
		return nil, fmt.Errorf("%w: %v", ErrConnection, err)
	}
	return response, err
}

// AddSSHKey registers a private key for an authorized vault session.
func (c *client) AddSSHKey(key crypto.PrivateKey, comment, vaultID, sessionID string) error {
	if vaultID == "" || sessionID == "" {
		return errors.New("vault authorization is required")
	}
	privateKey, err := encodePrivateKey(key, comment)
	if err != nil {
		return err
	}
	return c.managedKeyRequest(managedKeyRequest{Action: "add", ID: sessionID, Vault: vaultID, Comment: comment, PrivateKey: privateKey})
}

// RemoveSSHKey removes a vault-owned public key.
func (c *client) RemoveSSHKey(key ssh.PublicKey, vaultID string) error {
	return c.managedKeyRequest(managedKeyRequest{Action: "remove", Vault: vaultID, PublicKey: key.Marshal()})
}

// UpdateSSHKeyComment updates the comment on a vault-owned managed identity.
func (c *client) UpdateSSHKeyComment(key ssh.PublicKey, comment, vaultID string) error {
	return c.managedKeyRequest(managedKeyRequest{Action: "update-comment", Vault: vaultID, Comment: comment, PublicKey: key.Marshal()})
}

// managedKeyRequest sends a vault-scoped key operation to the agent.
func (c *client) managedKeyRequest(request managedKeyRequest) error {
	payload, err := json.Marshal(request)
	if err != nil {
		return err
	}
	_, err = c.extension(ManagedKeyExtension, payload)
	return err
}

// Sessions returns CLI-visible active sessions.
func (c *client) Sessions() ([]Session, error) {
	request := bytes.Buffer{}
	request.WriteByte(SessionActionList)

	response, err := c.extension(SessionExtension, request.Bytes())
	if err != nil {
		return nil, err
	}
	sessions := []Session{}
	err = json.Unmarshal(response, &sessions, jsoncompat.FormatDurationAsNano(true))
	return sessions, err
}

// Lock revokes CLI sessions for vaultName while preserving GUI sessions.
func (c *client) Lock(vaultName string) error {
	request := bytes.Buffer{}
	request.WriteByte(SessionActionLock)
	request.WriteString(vaultName)
	_, err := c.extension(SessionExtension, request.Bytes())
	return err
}

// Key returns the vault key held by the matching session.
func (c *client) Key(vaultName string, sessionID string) (*paw.Key, error) {
	session := &Session{
		ID:    sessionID,
		Vault: vaultName,
	}
	payload, err := json.Marshal(session, json.Deterministic(true), jsoncompat.FormatDurationAsNano(true))
	if err != nil {
		return nil, err
	}
	request := bytes.Buffer{}
	request.WriteByte(SessionActionKey)
	request.Write(payload)

	response, err := c.extension(SessionExtension, request.Bytes())
	if err != nil {
		return nil, err
	}

	key := &paw.Key{}
	err = json.Unmarshal(response, key, jsoncompat.FormatDurationAsNano(true))
	return key, err
}

// Unlock creates a session for vaultName; a zero lifetime does not expire.
func (c *client) Unlock(vaultName string, key *paw.Key, lifetime time.Duration) (string, error) {
	session := &Session{
		Lifetime: lifetime,
		Key:      key,
		Vault:    vaultName,
	}
	payload, err := json.Marshal(session, json.Deterministic(true), jsoncompat.FormatDurationAsNano(true))
	if err != nil {
		return "", err
	}
	request := bytes.Buffer{}
	request.WriteByte(SessionActionUnlock)
	request.Write(payload)

	response, err := c.extension(SessionExtension, request.Bytes())
	if err != nil {
		return "", err
	}
	return string(response), err
}

// Revoke removes one session and its access to managed keys.
func (c *client) Revoke(vaultID, sessionID string) error {
	request := &Session{ID: sessionID, Vault: vaultID}
	payload, err := json.Marshal(request, jsoncompat.FormatDurationAsNano(true))
	if err != nil {
		return err
	}
	message := append([]byte{SessionActionRevoke}, payload...)
	_, err = c.extension(SessionExtension, message)
	return err
}

// DeleteVault removes all sessions and managed keys for vaultID.
func (c *client) DeleteVault(vaultID string) error {
	request := append([]byte{SessionActionDeleteVault}, []byte(vaultID)...)
	_, err := c.extension(SessionExtension, request)
	return err
}

// Type returns the mode reported by the connected agent.
func (c *client) Type() (Type, error) {
	response, err := c.extension(TypeExtension, nil)
	if err != nil {
		return "", err
	}
	return Type(response), err
}
