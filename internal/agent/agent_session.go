// SPDX-FileCopyrightText: 2023-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later
// See LICENSE-EXCEPTION for the App Store Exception under Section 7.

package agent

import (
	"crypto/rand"
	jsoncompat "encoding/json"
	json "encoding/json/v2"
	"fmt"
	"time"

	"go.lucor.dev/paw/internal/age/bech32"
	"go.lucor.dev/paw/internal/paw"
	"golang.org/x/crypto/ssh"
)

const (
	// SessionExtension carries Paw vault authorization requests.
	SessionExtension = "session@paw"
	// SessionIDPrefix identifies encoded Paw session IDs.
	SessionIDPrefix = "PAW-SID-"
)

const (
	// SessionActionLock revokes all CLI sessions for a vault.
	SessionActionLock uint8 = iota
	// SessionActionUnlock creates a session for a vault.
	SessionActionUnlock
	// SessionActionKey returns the vault key held by a session.
	SessionActionKey
	// SessionActionList returns CLI-visible sessions.
	SessionActionList
	// SessionActionRevoke revokes one session for a vault.
	SessionActionRevoke
	// SessionActionDeleteVault removes all sessions and managed keys for a vault.
	SessionActionDeleteVault
)

// Session authorizes agent operations for one vault until revoked or expired.
type Session struct {
	// ID identifies this authorization session.
	ID string
	// Lifetime is the session duration; zero means no expiration.
	Lifetime time.Duration
	// Key is available only to sessions that carry a vault key.
	Key *paw.Key
	// Vault identifies the vault authorized by the session.
	Vault string
}

// expireSessionsLocked revokes sessions whose deadline has passed.
// The caller must hold a.mu.
func (a *Agent) expireSessionsLocked(now time.Time) {
	for id, s := range a.sessions {
		if s.expire != nil && !now.Before(*s.expire) {
			a.revokeSessionLocked(id)
		}
	}
}

// revokeSessionLocked removes one session and its key authorizations.
// The caller must hold a.mu.
func (a *Agent) revokeSessionLocked(id string) {
	s, ok := a.sessions[id]
	if !ok {
		return
	}
	if s.timer != nil {
		s.timer.Stop()
	}
	delete(a.sessions, id)
	a.revokeSessionKeysLocked(id, s.vaultName)
}

// processSessionRequest handles one request in the Paw session extension.
func (a *Agent) processSessionRequest(contents []byte) ([]byte, error) {
	if len(contents) == 0 {
		return nil, fmt.Errorf("invalid request")
	}
	action, data := contents[0], contents[1:]
	switch action {
	case SessionActionKey:
		request := &Session{}
		if err := json.Unmarshal(data, request, jsoncompat.FormatDurationAsNano(true)); err != nil {
			return nil, err
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		a.expireSessionsLocked(time.Now())
		s, ok := a.sessions[request.ID]
		if !ok || s.vaultName != request.Vault {
			return nil, fmt.Errorf("session invalid")
		}
		if s.key == nil {
			return nil, fmt.Errorf("session does not expose a vault key")
		}
		return json.Marshal(s.key, json.Deterministic(true), jsoncompat.FormatDurationAsNano(true))
	case SessionActionList:
		a.mu.Lock()
		defer a.mu.Unlock()
		a.expireSessionsLocked(time.Now())
		list := []Session{}
		for _, s := range a.sessions {
			if s.owner != "" {
				continue
			}
			v := Session{ID: s.id, Vault: s.vaultName}
			if s.expire != nil {
				v.Lifetime = time.Until(*s.expire)
			}
			list = append(list, v)
		}
		return json.Marshal(list, json.Deterministic(true), jsoncompat.FormatDurationAsNano(true))
	case SessionActionLock:
		vaultID := string(data)
		if vaultID == "" {
			return nil, fmt.Errorf("invalid request")
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		for id, s := range a.sessions {
			if s.vaultName == vaultID && s.owner == "" {
				a.revokeSessionLocked(id)
			}
		}
		return nil, nil
	case SessionActionUnlock:
		request := &Session{}
		if err := json.Unmarshal(data, request, jsoncompat.FormatDurationAsNano(true)); err != nil {
			return nil, err
		}
		if request.Vault == "" {
			return nil, fmt.Errorf("invalid request")
		}
		if request.Lifetime < 0 {
			return nil, fmt.Errorf("invalid request")
		}
		return a.createSession(request)
	case SessionActionRevoke:
		request := &Session{}
		if err := json.Unmarshal(data, request, jsoncompat.FormatDurationAsNano(true)); err != nil {
			return nil, err
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if s, ok := a.sessions[request.ID]; ok && s.vaultName == request.Vault {
			a.revokeSessionLocked(request.ID)
		}
		return nil, nil
	case SessionActionDeleteVault:
		return nil, a.DeleteVault(string(data))
	}
	return nil, fmt.Errorf("invalid action")
}

// DeleteVault removes every authorization and managed identity for vaultID.
func (a *Agent) DeleteVault(vaultID string) error {
	if vaultID == "" {
		return fmt.Errorf("invalid request")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, s := range a.sessions {
		if s.vaultName == vaultID {
			a.revokeSessionLocked(id)
		}
	}
	for blob, managed := range a.managedKeys {
		if managed.vaultID == vaultID {
			delete(a.managedKeys, blob)
		}
	}
	return nil
}

type managedKeyRequest struct {
	Action     string
	ID         string
	Vault      string
	Comment    string
	PrivateKey []byte
	PublicKey  []byte
}

// createOwnedUnlock creates a session tied to a GUI connection when no key is supplied.
func (a *Agent) createOwnedUnlock(data []byte, owner string) ([]byte, error) {
	request := &Session{}
	if err := json.Unmarshal(data, request, jsoncompat.FormatDurationAsNano(true)); err != nil {
		return nil, err
	}
	if request.Vault == "" || request.Lifetime < 0 {
		return nil, fmt.Errorf("invalid request")
	}
	if request.Key != nil {
		return a.createSession(request)
	}
	return a.createSessionOwned(*request, owner)
}

// processManagedKeyRequest handles managed-key registration, removal, and comment updates.
func (a *Agent) processManagedKeyRequest(contents []byte) ([]byte, error) {
	var request managedKeyRequest
	if err := json.Unmarshal(contents, &request); err != nil {
		return nil, err
	}
	switch request.Action {
	case "add":
		key, err := ssh.ParseRawPrivateKey(request.PrivateKey)
		if err != nil {
			return nil, err
		}
		return nil, a.addManagedKey(key, request.Comment, request.Vault, request.ID)
	case "remove":
		key, err := ssh.ParsePublicKey(request.PublicKey)
		if err != nil {
			return nil, err
		}
		return nil, a.removeManagedKey(key, request.Vault)
	case "update-comment":
		key, err := ssh.ParsePublicKey(request.PublicKey)
		if err != nil {
			return nil, err
		}
		return nil, a.updateManagedKeyComment(key, request.Comment, request.Vault)
	default:
		return nil, fmt.Errorf("invalid managed key action")
	}
}

// createSession creates an unowned session for CLI use.
func (a *Agent) createSession(request *Session) ([]byte, error) {
	return a.createSessionOwned(*request, "")
}

// createSessionOwned records the optional connection owner and starts an expiration timer.
func (a *Agent) createSessionOwned(request Session, owner string) ([]byte, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return nil, err
	}
	id, err := bech32.Encode(SessionIDPrefix, buf)
	if err != nil {
		return nil, err
	}
	s := session{id: id, key: request.Key, vaultName: request.Vault, owner: owner}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.expireSessionsLocked(time.Now())
	if request.Lifetime > 0 {
		t := time.Now().Add(request.Lifetime)
		s.expire = &t
		s.timer = time.AfterFunc(request.Lifetime, func() { a.expireSession(id) })
	}
	a.sessions[id] = s
	return []byte(id), nil
}

// revokeSessionKeysLocked removes a session's access to keys for its vault.
// The caller must hold a.mu.
func (a *Agent) revokeSessionKeysLocked(sessionID, vaultID string) {
	for blob, key := range a.managedKeys {
		if key.vaultID != vaultID || !key.sessions[sessionID] {
			continue
		}
		delete(key.sessions, sessionID)
		if len(key.sessions) == 0 {
			_ = a.keyring.Remove(key.key)
		}
		a.managedKeys[blob] = key
	}
}
