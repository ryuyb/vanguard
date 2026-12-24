package bitwarden

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"time"

	"vanguard/internal/vault"
)

func fido2ServerRaw(t *testing.T, _ *Session, creds []map[string]any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(creds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func encryptedFido2(t *testing.T, s *Session, fields map[string]string, creationDate string, extra map[string]any) map[string]any {
	t.Helper()
	obj := map[string]any{"creationDate": creationDate}
	for k, v := range fields {
		obj[k] = s.mustEnc(t, v)
	}
	maps.Copy(obj, extra)
	return obj
}

func TestPasskeyWireRoundTripKeepsUnknownFields(t *testing.T) {
	s := encSession(t, "user-1")
	creation := "2026-12-02T12:00:00.000Z"
	first := encryptedFido2(t, s, map[string]string{
		"credentialId":    "11111111-1111-4111-8111-111111111111",
		"keyType":         "public-key",
		"keyAlgorithm":    "ECDSA",
		"keyCurve":        "P-256",
		"keyValue":        "c2VjcmV0LXByaXZhdGUta2V5",
		"rpId":            "github.com",
		"rpName":          "GitHub",
		"userHandle":      "dXNlci1oYW5kbGU",
		"userName":        "avery",
		"userDisplayName": "Avery Chen",
		"counter":         "3",
		"discoverable":    "true",
	}, creation, map[string]any{"futureField": "keep-me"})
	second := encryptedFido2(t, s, map[string]string{
		"credentialId": "22222222-2222-4222-8222-222222222222",
		"keyType":      "public-key",
		"keyAlgorithm": "ECDSA",
		"keyCurve":     "P-384",
		"keyValue":     "YW5vdGhlci1rZXk",
		"rpId":         "example.com",
		"userName":     "other",
		"counter":      "0",
		"discoverable": "false",
	}, creation, map[string]any{"secondExtra": 42})

	rawCipher := map[string]any{
		"id":           "c-1",
		"type":         1,
		"name":         s.mustEnc(t, "GitHub"),
		"revisionDate": "2026-12-01T10:00:00.000000Z",
		"login": map[string]any{
			"username":         s.mustEnc(t, "avery"),
			"password":         s.mustEnc(t, "pw"),
			"uris":             []any{},
			"fido2Credentials": []any{first, second},
			"loginExtra":       "kept",
		},
	}
	rawBytes, _ := json.Marshal(rawCipher)
	var w WireCipher
	if err := json.Unmarshal(rawBytes, &w); err != nil {
		t.Fatal(err)
	}
	c, err := s.decryptCipher(w)
	if err != nil {
		t.Fatalf("decryptCipher: %v", err)
	}
	if len(c.Login.Passkeys) != 2 {
		t.Fatalf("passkeys = %d, want 2", len(c.Login.Passkeys))
	}
	p := c.Login.Passkeys[0]
	if p.CredentialID != "11111111-1111-4111-8111-111111111111" || p.RpID != "github.com" ||
		p.KeyCurve != "P-256" || p.KeyValue != "c2VjcmV0LXByaXZhdGUta2V5" ||
		p.UserHandle != "dXNlci1oYW5kbGU" || p.UserName != "avery" || p.UserDisplayName != "Avery Chen" ||
		p.Counter != 3 || !p.Discoverable || !p.CreatedAt.Equal(time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)) {
		t.Fatalf("decrypted passkey = %+v", p)
	}
	if !strings.Contains(string(p.Raw), `"futureField":"keep-me"`) {
		t.Fatalf("raw unknown field lost on decrypt: %s", p.Raw)
	}

	// Rename the first passkey and delete the second; the first passkey's
	// unknown field and the login's own unknown field must survive.
	p.UserName = "renamed"
	c.Login.Passkeys = []vault.Passkey{p}
	body, err := s.encryptCipher(c)
	if err != nil {
		t.Fatalf("encryptCipher: %v", err)
	}
	bodyJSON, _ := json.Marshal(body)
	if strings.Contains(string(bodyJSON), "renamed") || strings.Contains(string(bodyJSON), "c2VjcmV0LXByaXZhdGUta2V5") {
		t.Fatalf("plaintext passkey data leaked into request body: %s", bodyJSON)
	}
	login, _ := body["login"].(map[string]any)
	if login["loginExtra"] != "kept" {
		t.Fatalf("login unknown field lost: %v", login["loginExtra"])
	}
	fido, ok := login["fido2Credentials"].(json.RawMessage)
	if !ok {
		t.Fatalf("fido2Credentials type = %T", login["fido2Credentials"])
	}
	var rawItems []map[string]json.RawMessage
	if err := json.Unmarshal(fido, &rawItems); err != nil {
		t.Fatalf("decode written fido2Credentials: %v", err)
	}
	if len(rawItems) != 1 {
		t.Fatalf("written credentials = %d, want 1", len(rawItems))
	}
	if got := string(rawItems[0]["futureField"]); got != `"keep-me"` {
		t.Fatalf("first credential's unknown field = %s", got)
	}

	// Saving the request body and syncing it back yields the edited passkey.
	var w2 WireCipher
	if err := json.Unmarshal(bodyJSON, &w2); err != nil {
		t.Fatal(err)
	}
	back, err := s.decryptCipher(w2)
	if err != nil {
		t.Fatalf("decrypt written cipher: %v", err)
	}
	if len(back.Login.Passkeys) != 1 {
		t.Fatalf("decrypted back passkeys = %d", len(back.Login.Passkeys))
	}
	got := back.Login.Passkeys[0]
	if got.UserName != "renamed" || got.RpID != "github.com" || got.KeyValue != "c2VjcmV0LXByaXZhdGUta2V5" {
		t.Fatalf("round-tripped passkey = %+v", got)
	}
	if !strings.Contains(string(got.Raw), `"futureField":"keep-me"`) {
		t.Fatalf("unknown field lost after round trip: %s", got.Raw)
	}
}

// Older fixtures (and the seeded vault) carry plaintext passkey metadata;
// they remain readable while real server fields are encrypted.
func readPasskeys(t *testing.T, s *Session, raw json.RawMessage) ([]vault.Passkey, []json.RawMessage) {
	t.Helper()
	passkeys, unreadable, err := decryptPasskeys(keyPair{enc: s.encKey, mac: s.macKey}, raw)
	if err != nil {
		t.Fatalf("decryptPasskeys: %v", err)
	}
	return passkeys, unreadable
}

func TestPasskeyLegacyPlaintextRead(t *testing.T) {
	s := encSession(t, "user-1")
	raw := json.RawMessage(`[{"rpId":"github.com","userName":"avery","creationDate":"2026-12-02T12:00:00Z"}]`)
	passkeys, unreadable := readPasskeys(t, s, raw)
	if len(unreadable) != 0 {
		t.Fatalf("legacy metadata reported unreadable: %s", unreadable)
	}
	if len(passkeys) != 1 || passkeys[0].RpID != "github.com" || passkeys[0].UserName != "avery" {
		t.Fatalf("legacy passkeys = %+v", passkeys)
	}
	if want := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC); !passkeys[0].CreatedAt.Equal(want) {
		t.Fatalf("created at = %v", passkeys[0].CreatedAt)
	}
}

// Vaultwarden 1.30.5 upper-cases the first letter of every nested key in the
// cipher payload. Passkeys written by that server must decrypt, edit and
// round-trip exactly like lower-camel payloads.
func TestPasskeyPascalCaseWireReadAndSave(t *testing.T) {
	s := encSession(t, "user-1")
	obj := map[string]any{
		"CredentialId":   s.mustEnc(t, "44444444-4444-4444-8444-444444444444"),
		"KeyType":        s.mustEnc(t, "public-key"),
		"KeyAlgorithm":   s.mustEnc(t, "ECDSA"),
		"KeyCurve":       s.mustEnc(t, "P-256"),
		"KeyValue":       s.mustEnc(t, "pGFzY2FsLWtleQ"),
		"RpId":           s.mustEnc(t, "example.com"),
		"RpName":         s.mustEnc(t, "Example"),
		"UserHandle":     s.mustEnc(t, "dXNlci1oYW5kbGU"),
		"UserName":       s.mustEnc(t, "avery"),
		"CreationDate":   "2026-12-02T12:00:00Z",
		"Counter":        s.mustEnc(t, "2"),
		"Discoverable":   s.mustEnc(t, "true"),
		"FutureProperty": "kept",
	}
	raw := fido2ServerRaw(t, s, []map[string]any{obj})
	rawCipher := map[string]any{
		"Id": "c-1", "Type": 1, "Name": s.mustEnc(t, "Site"),
		"RevisionDate": "2026-12-01T10:00:00.000000Z",
		"Login": map[string]any{
			"Username": s.mustEnc(t, "avery"), "password": s.mustEnc(t, "pw"),
			"Fido2Credentials": raw,
			"LoginExtra":       "kept",
		},
	}
	b, _ := json.Marshal(rawCipher)
	var w WireCipher
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	c, err := s.decryptCipher(w)
	if err != nil {
		t.Fatalf("decryptCipher: %v", err)
	}
	if len(c.Login.Passkeys) != 1 || len(c.Login.UnreadablePasskeys) != 0 {
		t.Fatalf("passkeys = %d, unreadable = %d", len(c.Login.Passkeys), len(c.Login.UnreadablePasskeys))
	}
	p := c.Login.Passkeys[0]
	if p.CredentialID != "44444444-4444-4444-8444-444444444444" || p.RpID != "example.com" ||
		p.UserName != "avery" || p.KeyValue != "pGFzY2FsLWtleQ" || p.Counter != 2 || !p.Discoverable {
		t.Fatalf("PascalCase passkey = %+v", p)
	}
	body, err := s.encryptCipher(c)
	if err != nil {
		t.Fatalf("encryptCipher: %v", err)
	}
	if _, stale := body["Login"]; stale {
		t.Fatalf("old PascalCase Login key left beside lowercase login")
	}
	login, _ := body["login"].(map[string]any)
	if login["loginExtra"] != "kept" && login["LoginExtra"] != "kept" {
		t.Fatalf("PascalCase login unknown field lost: %v", login)
	}
	bodyJSON, _ := json.Marshal(body)
	var back WireCipher
	if err := json.Unmarshal(bodyJSON, &back); err != nil {
		t.Fatal(err)
	}
	c2, err := s.decryptCipher(back)
	if err != nil {
		t.Fatal(err)
	}
	if len(c2.Login.Passkeys) != 1 || c2.Login.Passkeys[0].CredentialID != p.CredentialID {
		t.Fatalf("round-tripped PascalCase passkey = %+v", c2.Login.Passkeys)
	}
}

// Deleting every passkey writes an explicit empty array so the deletion
// syncs instead of being mistaken for an untouched login.
func TestPasskeyDeleteAllWritesEmptyArray(t *testing.T) {
	s := encSession(t, "user-1")
	cred := encryptedFido2(t, s, map[string]string{
		"credentialId": "33333333-3333-4333-8333-333333333333",
		"keyType":      "public-key", "keyAlgorithm": "ECDSA", "keyCurve": "P-256",
		"keyValue": "a2V5", "rpId": "example.com", "counter": "0", "discoverable": "true",
	}, "2026-12-02T12:00:00.000Z", nil)
	raw := fido2ServerRaw(t, s, []map[string]any{cred})
	c := vault.Cipher{ID: "c-1", Type: vault.TypeLogin, Name: "Site", Login: &vault.Login{
		Fido2: raw,
	}}
	c.Login.Passkeys, c.Login.UnreadablePasskeys = readPasskeys(t, s, raw)
	c.Login.Passkeys = nil
	body, err := s.encryptCipher(c)
	if err != nil {
		t.Fatal(err)
	}
	login, _ := body["login"].(map[string]any)
	fido, ok := login["fido2Credentials"].(json.RawMessage)
	if !ok || string(fido) != "[]" {
		t.Fatalf("fido2Credentials = %T %s, want []", login["fido2Credentials"], fido)
	}
	var w WireCipher
	b, _ := json.Marshal(body)
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	back, err := s.decryptCipher(w)
	if err != nil {
		t.Fatal(err)
	}
	if len(back.Login.Passkeys) != 0 {
		t.Fatalf("passkeys after delete all = %d", len(back.Login.Passkeys))
	}
}

// One corrupt credential is kept raw and marked unreadable instead of
// failing the cipher, failing sync, or being dropped on the next save.
func TestPasskeyCorruptCredentialIsPreservedRaw(t *testing.T) {
	s := encSession(t, "user-1")
	good := encryptedFido2(t, s, map[string]string{
		"credentialId": "55555555-5555-4555-8555-555555555555",
		"keyType":      "public-key", "keyAlgorithm": "ECDSA", "keyCurve": "P-256",
		"keyValue": "Z29vZC1rZXk", "rpId": "example.com", "counter": "0", "discoverable": "true",
	}, "2026-12-02T12:00:00.000Z", nil)
	bad := map[string]any{"credentialId": "2.AAAA", "rpId": "2.BBBB", "creationDate": "2026-12-02T12:00:00Z", "future": "kept"}
	raw := fido2ServerRaw(t, s, []map[string]any{good, bad})
	c := vault.Cipher{ID: "c-1", Type: vault.TypeLogin, Name: "Site", Login: &vault.Login{Fido2: raw}}
	c.Login.Passkeys, c.Login.UnreadablePasskeys = readPasskeys(t, s, raw)
	if len(c.Login.Passkeys) != 1 || c.Login.Passkeys[0].CredentialID != "55555555-5555-4555-8555-555555555555" {
		t.Fatalf("good passkey = %+v", c.Login.Passkeys)
	}
	if len(c.Login.UnreadablePasskeys) != 1 || !strings.Contains(string(c.Login.UnreadablePasskeys[0]), `"future":"kept"`) {
		t.Fatalf("unreadable passkeys = %s", c.Login.UnreadablePasskeys)
	}
	// Editing the good passkey keeps the unreadable one verbatim.
	c.Login.Passkeys[0].UserName = "renamed"
	body, err := s.encryptCipher(c)
	if err != nil {
		t.Fatalf("encryptCipher: %v", err)
	}
	login, _ := body["login"].(map[string]any)
	fido, _ := login["fido2Credentials"].(json.RawMessage)
	var items []json.RawMessage
	if err := json.Unmarshal(fido, &items); err != nil || len(items) != 2 {
		t.Fatalf("written fido2Credentials = %s (%v)", fido, err)
	}
	if !jsonSemanticEqual(items[1], c.Login.UnreadablePasskeys[0]) {
		t.Fatalf("unreadable credential changed: %s", items[1])
	}
	// Saving the body and reading it back still yields one usable and one raw credential.
	var w WireCipher
	b, _ := json.Marshal(body)
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	c2, err := s.decryptCipher(w)
	if err != nil {
		t.Fatal(err)
	}
	if len(c2.Login.Passkeys) != 1 || c2.Login.Passkeys[0].UserName != "renamed" || len(c2.Login.UnreadablePasskeys) != 1 {
		t.Fatalf("round trip passkeys=%+v unreadable=%d", c2.Login.Passkeys, len(c2.Login.UnreadablePasskeys))
	}
}

// A plaintext private key arriving from the wire (not just a legacy
// metadata fixture) is not trusted as a credential; it is kept raw.
func TestPasskeyPlaintextWireKeyIsUnreadable(t *testing.T) {
	s := encSession(t, "user-1")
	raw := json.RawMessage(`[{"credentialId":"plain-id","keyValue":"cGxhaW4ta2V5","rpId":"example.com"}]`)
	passkeys, unreadable := readPasskeys(t, s, raw)
	if len(passkeys) != 0 || len(unreadable) != 1 {
		t.Fatalf("plaintext key: passkeys=%+v unreadable=%s", passkeys, unreadable)
	}
}

// A legacy metadata-only passkey (no key material) can still be saved: its
// raw object passes through when present, and metadata-only entries can be
// rebuilt when not.
func TestPasskeyLegacyMetadataStillSaves(t *testing.T) {
	s := encSession(t, "user-1")
	creation := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	// With a raw object: passed through unchanged.
	rawObj := json.RawMessage(`{"rpId":"github.com","userName":"avery","creationDate":"2026-12-02T12:00:00Z","legacy":true}`)
	c := vault.Cipher{ID: "c-1", Type: vault.TypeLogin, Name: "Site", Login: &vault.Login{
		Passkeys: []vault.Passkey{{RpID: "github.com", UserName: "avery", CreatedAt: creation, Raw: rawObj}},
	}}
	body, err := s.encryptCipher(c)
	if err != nil {
		t.Fatalf("encryptCipher legacy raw: %v", err)
	}
	login, _ := body["login"].(map[string]any)
	fido, _ := login["fido2Credentials"].(json.RawMessage)
	if !strings.Contains(string(fido), `"legacy":true`) {
		t.Fatalf("legacy raw not preserved: %s", fido)
	}
	// Without raw: metadata-only credential is encrypted and saved rather
	// than failing the whole edit.
	c2 := vault.Cipher{ID: "c-1", Type: vault.TypeLogin, Name: "Site", Login: &vault.Login{
		Passkeys: []vault.Passkey{{RpID: "github.com", UserName: "avery", CreatedAt: creation}},
	}}
	body2, err := s.encryptCipher(c2)
	if err != nil {
		t.Fatalf("encryptCipher legacy metadata: %v", err)
	}
	login2, _ := body2["login"].(map[string]any)
	fido2, _ := login2["fido2Credentials"].(json.RawMessage)
	var items []map[string]json.RawMessage
	if err := json.Unmarshal(fido2, &items); err != nil || len(items) != 1 {
		t.Fatalf("legacy metadata written = %s (%v)", fido2, err)
	}
	plain, unreadable := readPasskeys(t, s, fido2)
	if len(unreadable) != 0 || len(plain) != 1 || plain[0].RpID != "github.com" || plain[0].UserName != "avery" || !plain[0].CreatedAt.Equal(creation) {
		t.Fatalf("legacy metadata round trip = %+v (unreadable %s)", plain, unreadable)
	}
}
