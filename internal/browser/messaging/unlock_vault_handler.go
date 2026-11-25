// SPDX-FileCopyrightText: 2021-2025 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

package messaging

import (
	json "encoding/json/v2"
	"fmt"

	"go.lucor.dev/paw/internal/agent"
	"go.lucor.dev/paw/internal/storage"
)

// Declare conformity to Handler interface
var _ Handler = (*UnlockVaultHandler)(nil)

type UnlockVaultHandler struct {
	Storage *storage.FileStorage
}

// Action implements browser.Handler.
func (h *UnlockVaultHandler) Action() uint32 {
	return UnlockVaultAction
}

type UnlockVaultHandlerRequestPayload struct {
	Vault  string `json:"vault"`
	Secret string `json:"secret"`
}

type UnlockVaultHandlerResponsePayload struct {
	SessionID string `json:"session_id"`
}

// Serve implements browser.Handler.
func (h *UnlockVaultHandler) Serve(res *Response, req *Request) {
	if req.Action != h.Action() {
		res.Error = &ActionHandlerMismatchError{ReqAction: req.Action, HandlerAction: h.Action()}
		return
	}
	res.Action = h.Action()

	v := &UnlockVaultHandlerRequestPayload{}
	err := json.Unmarshal(req.Payload, v)
	if err != nil {
		res.Error = &InvalidRequestPayloadError{Got: req.Payload, Expected: v}
		return
	}
	s := h.Storage
	info, err := resolveVault(s, v.Vault)
	if err != nil {
		res.Error = err
		return
	}
	c, err := agent.NewClient(s.SocketAgentPath())
	if err != nil {
		res.Error = fmt.Errorf("paw agent not available: %w", err)
		return
	}
	defer c.Close()

	key, err := s.LoadVaultKey(info.ID, v.Secret)
	if err != nil {
		res.Error = fmt.Errorf("unable to load vault key: %w", err)
		return
	}

	sessionID, err := c.Unlock(info.ID, key, sessionLifetime)
	if err != nil {
		res.Error = fmt.Errorf("unable to unlock session: %w", err)
		return
	}

	res.Payload = &UnlockVaultHandlerResponsePayload{SessionID: sessionID}
}
