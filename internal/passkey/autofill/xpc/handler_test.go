package xpc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"testing"
	"time"
	"vanguard/internal/passkey"
	"vanguard/internal/passkey/autofill"
	"vanguard/internal/vault"
	"vanguard/internal/webauthn"
)

type fakeEnv struct {
	locked bool
	events []string
	logins []autofill.Login
}

func (f *fakeEnv) Locked() bool { return f.locked }

func (f *fakeEnv) Authorize(context.Context, string) error {
	f.events = append(f.events, "authorize")
	if f.locked {
		f.locked = false
	}
	return nil
}

func (f *fakeEnv) Logins(context.Context) ([]autofill.Login, error) {
	f.events = append(f.events, "logins")
	out := make([]autofill.Login, len(f.logins))
	for i := range f.logins {
		out[i] = f.logins[i]
		out[i].Passkeys = make([]vault.Passkey, len(f.logins[i].Passkeys))
		for j := range f.logins[i].Passkeys {
			out[i].Passkeys[j] = f.logins[i].Passkeys[j].Clone()
		}
	}
	return out, nil
}

func (f *fakeEnv) SavePasskey(_ context.Context, cipherID string, p vault.Passkey) (vault.Passkey, error) {
	for i := range f.logins {
		if f.logins[i].CipherID == cipherID {
			f.logins[i].Passkeys = append(f.logins[i].Passkeys, p)
		}
	}
	return p, nil
}

func (f *fakeEnv) UpdatePasskeyCounter(_ context.Context, cipherID string, p vault.Passkey, counter uint32) error {
	for i := range f.logins {
		if f.logins[i].CipherID != cipherID {
			continue
		}
		for j := range f.logins[i].Passkeys {
			if f.logins[i].Passkeys[j].CredentialID == p.CredentialID {
				f.logins[i].Passkeys[j].Counter = counter
			}
		}
	}
	return nil
}

func makePasskey(t *testing.T, rpID, username string) vault.Passkey {
	t.Helper()
	reg, err := passkey.Create(passkey.CreateOptions{
		RPID: rpID, Origin: "https://" + rpID, Challenge: bytes.Repeat([]byte{1}, 32),
		UserName: username, UserDisplayName: username, RPName: "Site",
		UserVerified: true, Discoverable: true,
		Now: time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("create passkey: %v", err)
	}
	return reg.Passkey
}

func hashFor(t *testing.T, origin string) []byte {
	t.Helper()
	cd, err := webauthn.ClientDataJSON("webauthn.get", bytes.Repeat([]byte{9}, 32), origin)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(cd)
	return sum[:]
}

func mustID(t *testing.T, stored string) []byte {
	t.Helper()
	id, err := webauthn.ParseCredentialID(stored)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestHandlerListIdentities(t *testing.T) {
	p := makePasskey(t, "example.com", "avery")
	env := &fakeEnv{logins: []autofill.Login{{CipherID: "c-1", Name: "Example", UserName: "avery", Passkeys: []vault.Passkey{p}}}}
	h := Handler(autofill.NewService(env))
	payload, _ := json.Marshal("example.com")
	resp := h(Request{Op: "listIdentities", Payload: payload})
	if resp.ErrorCode != "" {
		t.Fatalf("err code = %q", resp.ErrorCode)
	}
	var ids []identity
	if err := json.Unmarshal(resp.Data, &ids); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(ids) != 1 || ids[0].CipherID != "c-1" || ids[0].RPID != "example.com" {
		t.Fatalf("identities = %+v", ids)
	}
	if !bytes.Equal(ids[0].CredentialID, mustID(t, p.CredentialID)) {
		t.Fatal("credential ID does not round-trip as base64")
	}
}

func TestHandlerAssertAndErrorCode(t *testing.T) {
	p := makePasskey(t, "example.com", "avery")
	env := &fakeEnv{logins: []autofill.Login{{CipherID: "c-1", Passkeys: []vault.Passkey{p}}}}
	h := Handler(autofill.NewService(env))
	req, _ := json.Marshal(assertionRequest{
		RPID: "example.com", ClientDataHash: hashFor(t, "https://example.com"),
		UserVerification: "preferred", AllowCredentials: [][]byte{mustID(t, p.CredentialID)},
	})
	resp := h(Request{Op: "assert", Payload: req})
	if resp.ErrorCode != "" {
		t.Fatalf("err code = %q", resp.ErrorCode)
	}
	var out assertionResponse
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.Signature) == 0 || out.RPID != "example.com" {
		t.Fatalf("assertion = %+v", out)
	}

	// An unknown relying party has no matching credential.
	bad, _ := json.Marshal(assertionRequest{RPID: "other.example.org", ClientDataHash: hashFor(t, "https://other.example.org")})
	if r := h(Request{Op: "assert", Payload: bad}); r.ErrorCode != "credentialIdentityNotFound" {
		t.Fatalf("unknown RP error code = %q", r.ErrorCode)
	}
	// A malformed payload is an invalid request.
	if r := h(Request{Op: "register", Payload: []byte("{")}); r.ErrorCode != "failed" {
		t.Fatalf("malformed payload error code = %q", r.ErrorCode)
	}
}

func TestHandlerSilentPathNeverPrompts(t *testing.T) {
	p := makePasskey(t, "example.com", "avery")
	env := &fakeEnv{locked: true, logins: []autofill.Login{{CipherID: "c-1", Passkeys: []vault.Passkey{p}}}}
	h := Handler(autofill.NewService(env))
	req, _ := json.Marshal(assertionRequest{
		RPID: "example.com", ClientDataHash: hashFor(t, "https://example.com"),
		AllowCredentials: [][]byte{mustID(t, p.CredentialID)},
	})
	resp := h(Request{Op: "assertWithoutUI", Payload: req})
	if resp.ErrorCode != "userInteractionRequired" {
		t.Fatalf("silent locked assertion error code = %q", resp.ErrorCode)
	}
	if len(env.events) != 0 {
		t.Fatalf("silent path prompted: %v", env.events)
	}
}

func TestHandlerRegister(t *testing.T) {
	env := &fakeEnv{logins: []autofill.Login{{CipherID: "c-1", Name: "Example", UserName: "avery"}}}
	h := Handler(autofill.NewService(env))
	req, _ := json.Marshal(registrationRequest{
		RPID: "example.com", ClientDataHash: hashFor(t, "https://example.com"),
		CipherID: "c-1", UserName: "avery", UserHandle: []byte("handle"),
		SupportedAlgorithms: []int64{webauthn.AlgES256}, UserVerification: "preferred",
	})
	resp := h(Request{Op: "register", Payload: req})
	if resp.ErrorCode != "" {
		t.Fatalf("err code = %q", resp.ErrorCode)
	}
	var out registrationResponse
	if err := json.Unmarshal(resp.Data, &out); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(out.CredentialID) == 0 || len(out.AttestationObject) == 0 || out.RPID != "example.com" {
		t.Fatalf("registration = %+v", out)
	}
	if len(env.logins[0].Passkeys) != 1 {
		t.Fatalf("passkey not saved: %+v", env.logins[0].Passkeys)
	}
}

func TestHandlerUnknownOp(t *testing.T) {
	h := Handler(autofill.NewService(&fakeEnv{}))
	if r := h(Request{Op: "nope"}); r.ErrorCode != "failed" {
		t.Fatalf("unknown op error code = %q", r.ErrorCode)
	}
}
