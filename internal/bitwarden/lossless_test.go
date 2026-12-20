package bitwarden

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"vanguard/internal/vault"
)

// An edit patches the server's own JSON: a field this version does not
// model (a per-item key, a newer server's property on the login object)
// survives the save, and the revision the copy came from goes back as
// lastKnownRevisionDate.
func TestCipherEditPreservesUnknownFields(t *testing.T) {
	s := encSession(t, "user-1")
	enc := func(v string) string {
		t.Helper()
		e, err := s.Enc(v)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	// The server's cipher, with a per-item key, a newer property on the
	// login object and a top-level property this version does not know.
	raw := map[string]any{
		"id":             "c-1",
		"type":           1,
		"name":           enc("GitHub"),
		"revisionDate":   "2026-12-01T10:00:00.000000Z",
		"creationDate":   "2026-01-01T00:00:00.000000Z",
		"key":            "2.key-material",
		"favorite":       false,
		"reprompt":       0,
		"futureProperty": map[string]any{"kept": true},
		"login": map[string]any{
			"username":        enc("avery"),
			"password":        enc("old-pw"),
			"totp":            nil,
			"uris":            []any{},
			"passkeyProperty": "kept",
		},
	}
	rawBytes, _ := json.Marshal(raw)
	var w WireCipher
	if err := json.Unmarshal(rawBytes, &w); err != nil {
		t.Fatal(err)
	}
	c, err := s.decryptCipher(w)
	if err != nil {
		t.Fatalf("decryptCipher: %v", err)
	}
	if c.RevisionDate != "2026-12-01T10:00:00.000000Z" || len(c.Raw) == 0 {
		t.Fatalf("cipher did not keep its raw/revision: %q raw=%d", c.RevisionDate, len(c.Raw))
	}
	if c.Login.Password != "old-pw" {
		t.Fatalf("password = %q", c.Login.Password)
	}

	// The user changes the password and saves.
	c.Login.Password = "new-pw"
	body, err := s.encryptCipher(c)
	if err != nil {
		t.Fatalf("encryptCipher: %v", err)
	}
	if body["key"] != "2.key-material" {
		t.Fatalf("per-item key lost: %v", body["key"])
	}
	if fp, ok := body["futureProperty"].(map[string]any); !ok || fp["kept"] != true {
		t.Fatalf("futureProperty lost: %v", body["futureProperty"])
	}
	login, ok := body["login"].(map[string]any)
	if !ok || login["passkeyProperty"] != "kept" {
		t.Fatalf("login's unknown property lost: %v", body["login"])
	}
	if body["lastKnownRevisionDate"] != "2026-12-01T10:00:00.000000Z" {
		t.Fatalf("lastKnownRevisionDate = %v", body["lastKnownRevisionDate"])
	}
	rawBody, _ := json.Marshal(body)
	var check struct {
		Login struct {
			Password string `json:"password"`
		} `json:"login"`
	}
	_ = json.Unmarshal(rawBody, &check)
	if pw, err := s.Dec(check.Login.Password); err != nil || pw != "new-pw" {
		t.Fatalf("password not re-encrypted to new-pw: %q %v", pw, err)
	}

	// A new item (no raw) has no lastKnownRevisionDate to send.
	fresh, err := s.encryptCipher(vault.Cipher{Type: vault.TypeNote, Name: "New", Notes: "n"})
	if err != nil {
		t.Fatal(err)
	}
	if fresh["lastKnownRevisionDate"] != nil {
		t.Fatalf("new item sent lastKnownRevisionDate = %v", fresh["lastKnownRevisionDate"])
	}
}

// The v2 `data` blob is dropped from the body: sent back unchanged it
// would win over the fields just edited.
func TestCipherEditDropsStaleDataBlob(t *testing.T) {
	s := encSession(t, "user-1")
	raw := map[string]any{
		"id": "c-1", "type": 1, "name": s.mustEnc(t, "Site"), "revisionDate": "2026-12-01T10:00:00.000000Z",
		"data":  "old-sealed-blob",
		"login": map[string]any{"username": s.mustEnc(t, "u"), "password": s.mustEnc(t, "p")},
	}
	b, _ := json.Marshal(raw)
	var w WireCipher
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	c, err := s.decryptCipher(w)
	if err != nil {
		t.Fatal(err)
	}
	body, err := s.encryptCipher(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, present := body["data"]; present {
		t.Fatalf("body still carries the stale data blob")
	}
}

// A type newer than this version is read-only: decrypt keeps its common
// fields and raw JSON, and encryptCipher refuses with ErrUnsupportedType.
func TestUnsupportedCipherTypeReadOnly(t *testing.T) {
	s := encSession(t, "user-1")
	raw := map[string]any{
		"id": "c-bank", "type": 6, "name": s.mustEnc(t, "Bank account"),
		"revisionDate": "2026-12-01T10:00:00.000000Z",
		"bankAccount":  map[string]any{"iban": s.mustEnc(t, "DE00")},
	}
	b, _ := json.Marshal(raw)
	var w WireCipher
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	c, err := s.decryptCipher(w)
	if err != nil {
		t.Fatalf("decryptCipher unsupported type: %v", err)
	}
	if c.Type != vault.CipherType(6) || c.Name != "Bank account" {
		t.Fatalf("cipher = %+v", c)
	}
	if !c.ReadOnly() {
		t.Fatal("type 6 cipher is not ReadOnly")
	}
	if len(c.Raw) == 0 {
		t.Fatal("unsupported cipher lost its raw JSON")
	}
	if _, err := s.encryptCipher(c); err == nil {
		t.Fatal("encryptCipher accepted an unsupported type")
	} else if !isUnsupportedType(err) {
		t.Fatalf("encryptCipher error = %v, want ErrUnsupportedType", err)
	}
}

func isUnsupportedType(err error) bool {
	for e := err; e != nil; {
		if errors.Is(e, ErrUnsupportedType) {
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := e.(unwrapper)
		if !ok {
			return false
		}
		e = u.Unwrap()
	}
	return false
}

func (s *Session) mustEnc(t *testing.T, v string) string {
	t.Helper()
	e, err := s.Enc(v)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// The cached snapshot keeps the raw JSON exactly: decoding it after
// marshal gives back every field, including one this version does not
// model, so an offline unlock followed by an edit is still lossless.
func TestSnapshotRoundTripKeepsRaw(t *testing.T) {
	s := encSession(t, "user-1")
	raw := map[string]any{
		"id": "c-1", "type": 1, "name": s.mustEnc(t, "Site"),
		"revisionDate": "2026-12-01T10:00:00.000000Z",
		"extra":        "kept",
		"login":        map[string]any{"username": s.mustEnc(t, "u"), "password": s.mustEnc(t, "p")},
	}
	b, _ := json.Marshal(raw)
	snap := VaultSnapshot{Version: 1, UserID: "user-1", Ciphers: []WireCipher{}}
	var w WireCipher
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	snap.Ciphers = append(snap.Ciphers, w)

	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var back VaultSnapshot
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Ciphers) != 1 || len(back.Ciphers[0].Raw) == 0 {
		t.Fatalf("raw lost through snapshot round trip")
	}
	c, err := s.decryptCipher(back.Ciphers[0])
	if err != nil {
		t.Fatal(err)
	}
	body, err := s.encryptCipher(c)
	if err != nil {
		t.Fatal(err)
	}
	if body["extra"] != "kept" {
		t.Fatalf("unknown field lost after cache round trip: %v", body["extra"])
	}
}

// IsStaleEdit recognises the server refusing an edit made from an
// out-of-date copy, in both the message and the 412 shapes.
func TestIsStaleEdit(t *testing.T) {
	stale := &APIError{Status: 400, Message: "The client copy of this cipher is out of date. Resync the client and try again."}
	if !IsStaleEdit(stale) {
		t.Fatal("400 out-of-date message not recognised")
	}
	if !IsStaleEdit(&APIError{Status: 412}) {
		t.Fatal("412 not recognised")
	}
	if IsStaleEdit(&APIError{Status: 400, Message: "Something else"}) {
		t.Fatal("unrelated 400 treated as stale")
	}
	if IsStaleEdit(context.DeadlineExceeded) {
		t.Fatal("non-API error treated as stale")
	}
}
