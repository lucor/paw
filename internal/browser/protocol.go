// SPDX-FileCopyrightText: 2026 Luca Corbo, Paw contributors
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package browser defines Paw's browser agent extension protocol.
package browser

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"time"
)

const (
	Extension           = "browser@paw"
	ConfirmationTimeout = 2 * time.Minute
	// Authorization needs only a small payload. The SSH agent independently caps
	// incoming frames and outgoing replies at 16 MiB in x/crypto v0.60.0.
	maxPayload                 = 4096
	ActionAuthorize            = "session.authorize"
	CodeInvalidRequest         = "invalid_request"
	CodeUnsupportedAction      = "unsupported_action"
	CodeIntegrationUnavailable = "browser_integration_unavailable"
	CodeNoEligibleVault        = "no_eligible_unlocked_vault"
	CodeAuthorizationDenied    = "authorization_denied"
	CodeAuthorizationCancelled = "authorization_cancelled"
	CodeAuthorizationTimeout   = "authorization_timeout"
	CodeApplicationBusy        = "application_busy"
)

// Request carries one browser operation and its caller-provided identifier.
type Request struct {
	ID     int64          `json:"id"`
	Action string         `json:"action"`
	Params jsontext.Value `json:"params"`
}

// Response contains exactly one authorization result or protocol error.
type Response struct {
	ID     int64          `json:"id"`
	Result *Result        `json:"result,omitempty"`
	Error  *ProtocolError `json:"error,omitempty"`
}

// Result records successful authorization of the current connection.
type Result struct {
	Authorized bool `json:"authorized"`
}

// ProtocolError exposes a stable code without internal error details.
type ProtocolError struct {
	Code string `json:"code"`
}

// Error returns the machine-readable protocol code.
func (e *ProtocolError) Error() string { return e.Code }

var ErrInvalidRequest = errors.New("invalid browser request")

// Decode validates the envelope. A zero ID identifies an undecodable request.
func Decode(data []byte) (Request, error) {
	var request Request
	if len(data) > maxPayload || json.Unmarshal(data, &request, json.RejectUnknownMembers(true)) != nil || request.ID <= 0 {
		return Request{}, ErrInvalidRequest
	}
	if request.Action == "" || request.Params.Kind() != '{' {
		return request, ErrInvalidRequest
	}
	if request.Action == ActionAuthorize {
		var params struct{}
		if json.Unmarshal(request.Params, &params, json.RejectUnknownMembers(true)) != nil {
			return request, ErrInvalidRequest
		}
	}
	return request, nil
}

// EncodeAuthorize constructs the sole supported browser request.
func EncodeAuthorize(id int64) ([]byte, error) {
	if id <= 0 {
		return nil, ErrInvalidRequest
	}
	return json.Marshal(Request{
		ID:     id,
		Action: ActionAuthorize,
		Params: jsontext.Value("{}"),
	})
}

// Encode serializes a protocol response deterministically.
func Encode(response Response) ([]byte, error) {
	if !response.valid() {
		return nil, ErrInvalidRequest
	}
	return json.Marshal(response, json.Deterministic(true))
}

// DecodeResponse validates the response and matches its request identifier.
func DecodeResponse(data []byte, id int64) (Response, error) {
	var response Response
	if len(data) > maxPayload || json.Unmarshal(data, &response, json.RejectUnknownMembers(true)) != nil || response.ID != id || !response.valid() {
		return Response{}, errors.New("invalid browser response")
	}
	return response, nil
}

// valid enforces mutually exclusive outcomes and the finite error vocabulary.
func (r Response) valid() bool {
	if r.Error == nil {
		return r.ID > 0 && r.Result != nil && r.Result.Authorized
	}
	if r.Result != nil || r.ID < 0 || (r.ID == 0 && r.Error.Code != CodeInvalidRequest) {
		return false
	}
	switch r.Error.Code {
	case CodeInvalidRequest, CodeUnsupportedAction, CodeIntegrationUnavailable, CodeNoEligibleVault,
		CodeAuthorizationDenied, CodeAuthorizationCancelled, CodeAuthorizationTimeout, CodeApplicationBusy:
		return true
	default:
		return false
	}
}
