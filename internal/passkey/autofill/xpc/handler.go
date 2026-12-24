package xpc

import (
	"context"
	"encoding/json"
	"vanguard/internal/passkey"
	"vanguard/internal/passkey/autofill"
	"vanguard/internal/webauthn"
)

// The JSON shapes below mirror the Codable types in the extension's Swift
// package (internal/passkey/autofill/macos/Sources/PasskeyAutoFill/Models.swift)
// and the native module's Swift side (swift/Sources/Xpc/Xpc.swift). Data
// fields are base64 strings in both Swift's JSONEncoder and Go's encoding/json.

type identity struct {
	CipherID        string `json:"cipherID"`
	CipherName      string `json:"cipherName"`
	UserName        string `json:"userName"`
	CredentialID    []byte `json:"credentialID"`
	RPID            string `json:"rpID"`
	UserHandle      []byte `json:"userHandle,omitempty"`
	UserDisplayName string `json:"userDisplayName,omitempty"`
}

type registrationRequest struct {
	RPID                string   `json:"rpID"`
	ClientDataHash      []byte   `json:"clientDataHash"`
	RPName              string   `json:"rpName"`
	CipherID            string   `json:"cipherID"`
	UserName            string   `json:"userName"`
	UserDisplayName     string   `json:"userDisplayName"`
	UserHandle          []byte   `json:"userHandle"`
	SupportedAlgorithms []int64  `json:"supportedAlgorithms"`
	ExcludedCredentials [][]byte `json:"excludedCredentials"`
	UserVerification    string   `json:"userVerification"`
}

type registrationResponse struct {
	RPID              string `json:"rpID"`
	ClientDataHash    []byte `json:"clientDataHash"`
	CredentialID      []byte `json:"credentialID"`
	AttestationObject []byte `json:"attestationObject"`
}

type assertionRequest struct {
	RPID             string   `json:"rpID"`
	ClientDataHash   []byte   `json:"clientDataHash"`
	UserVerification string   `json:"userVerification"`
	AllowCredentials [][]byte `json:"allowCredentials"`
	CredentialID     []byte   `json:"credentialID,omitempty"`
	CipherID         string   `json:"cipherID,omitempty"`
	UserHandle       []byte   `json:"userHandle,omitempty"`
	UserName         string   `json:"userName,omitempty"`
}

type assertionResponse struct {
	RPID              string `json:"rpID"`
	CredentialID      []byte `json:"credentialID"`
	UserHandle        []byte `json:"userHandle"`
	AuthenticatorData []byte `json:"authenticatorData"`
	Signature         []byte `json:"signature"`
}

// Handler builds the function the Listener hands each XPC request to: it
// decodes the operation's JSON, calls the matching autofill.Service method
// and encodes the result. Operations are "listIdentities", "register",
// "assert" (interactive) and "assertWithoutUI" (the silent system path,
// which never prompts or decrypts a locked vault).
func Handler(svc *autofill.Service) func(Request) Response {
	return func(req Request) Response {
		var (
			data []byte
			err  error
		)
		ctx := context.Background()
		switch req.Op {
		case "listIdentities":
			data, err = handleListIdentities(ctx, svc, req.Payload)
		case "register":
			data, err = handleRegister(ctx, svc, req.Payload)
		case "assert":
			data, err = handleAssert(ctx, svc, req.Payload)
		case "assertWithoutUI":
			data, err = handleAssertWithoutUI(ctx, svc, req.Payload)
		default:
			return Response{ErrorCode: "failed"}
		}
		if err != nil {
			return Response{ErrorCode: autofill.SystemErrorCode(err)}
		}
		return Response{Data: data}
	}
}

func handleListIdentities(ctx context.Context, svc *autofill.Service, payload []byte) ([]byte, error) {
	var rpID string
	if err := json.Unmarshal(payload, &rpID); err != nil {
		return nil, autofill.ErrInvalidRequest
	}
	entries, err := svc.ListCandidates(ctx, autofill.AssertionRequest{RPID: rpID})
	if err != nil {
		return nil, err
	}
	out := make([]identity, 0, len(entries))
	for _, e := range entries {
		credID, err := webauthn.ParseCredentialID(e.Passkey.CredentialID)
		if err != nil {
			continue
		}
		id := identity{
			CipherID:        e.CipherID,
			CipherName:      e.CipherName,
			UserName:        e.UserName,
			CredentialID:    credID,
			RPID:            e.Passkey.RpID,
			UserDisplayName: e.Passkey.UserDisplayName,
		}
		if handle, err := passkey.UserHandleBytes(e.Passkey); err == nil && len(handle) > 0 {
			id.UserHandle = handle
		}
		out = append(out, id)
	}
	return json.Marshal(out)
}

func handleRegister(ctx context.Context, svc *autofill.Service, payload []byte) ([]byte, error) {
	var req registrationRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return nil, autofill.ErrInvalidRequest
	}
	resp, err := svc.Register(ctx, autofill.RegistrationRequest{
		RPID:                req.RPID,
		ClientDataHash:      req.ClientDataHash,
		RPName:              req.RPName,
		CipherID:            req.CipherID,
		UserName:            req.UserName,
		UserDisplayName:     req.UserDisplayName,
		UserHandle:          req.UserHandle,
		SupportedAlgorithms: req.SupportedAlgorithms,
		ExcludedCredentials: req.ExcludedCredentials,
		UserVerification:    autofill.UserVerification(req.UserVerification),
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(registrationResponse{
		RPID:              resp.RPID,
		ClientDataHash:    resp.ClientDataHash,
		CredentialID:      resp.CredentialID,
		AttestationObject: resp.AttestationObject,
	})
}

func decodeAssertion(payload []byte) (autofill.AssertionRequest, error) {
	var req assertionRequest
	if err := json.Unmarshal(payload, &req); err != nil {
		return autofill.AssertionRequest{}, autofill.ErrInvalidRequest
	}
	return autofill.AssertionRequest{
		RPID:             req.RPID,
		ClientDataHash:   req.ClientDataHash,
		UserVerification: autofill.UserVerification(req.UserVerification),
		AllowCredentials: req.AllowCredentials,
		CredentialID:     req.CredentialID,
		CipherID:         req.CipherID,
		UserHandle:       req.UserHandle,
		UserName:         req.UserName,
	}, nil
}

func handleAssert(ctx context.Context, svc *autofill.Service, payload []byte) ([]byte, error) {
	req, err := decodeAssertion(payload)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Assert(ctx, req)
	if err != nil {
		return nil, err
	}
	return encodeAssertion(resp)
}

func handleAssertWithoutUI(ctx context.Context, svc *autofill.Service, payload []byte) ([]byte, error) {
	req, err := decodeAssertion(payload)
	if err != nil {
		return nil, err
	}
	resp, err := svc.AssertionWithoutUI(ctx, req)
	if err != nil {
		return nil, err
	}
	return encodeAssertion(resp)
}

func encodeAssertion(resp autofill.AssertionResponse) ([]byte, error) {
	return json.Marshal(assertionResponse{
		RPID:              resp.RPID,
		CredentialID:      resp.CredentialID,
		UserHandle:        resp.UserHandle,
		AuthenticatorData: resp.AuthenticatorData,
		Signature:         resp.Signature,
	})
}
