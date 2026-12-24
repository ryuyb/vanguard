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
func TestPasskeyLegacyPlaintextRead(t *testing.T) {
	s := encSession(t, "user-1")
	raw := json.RawMessage(`[{"rpId":"github.com","userName":"avery","creationDate":"2026-12-02T12:00:00Z"}]`)
	passkeys, err := decryptPasskeys(keyPair{enc: s.encKey, mac: s.macKey}, raw)
	if err != nil {
		t.Fatalf("decryptPasskeys: %v", err)
	}
	if len(passkeys) != 1 || passkeys[0].RpID != "github.com" || passkeys[0].UserName != "avery" {
		t.Fatalf("legacy passkeys = %+v", passkeys)
	}
	if want := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC); !passkeys[0].CreatedAt.Equal(want) {
		t.Fatalf("created at = %v", passkeys[0].CreatedAt)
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
	c.Login.Passkeys, _ = decryptPasskeys(keyPair{enc: s.encKey, mac: s.macKey}, raw)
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

// A field that looks like an EncString must decrypt; corrupt ciphertext is
// an error, never silently shown as the passkey's value.
func TestPasskeyCorruptEncryptedFieldFails(t *testing.T) {
	s := encSession(t, "user-1")
	raw := json.RawMessage(`[{"credentialId":"2.AAAA","rpId":"2.BBBB","creationDate":"2026-12-02T12:00:00Z"}]`)
	if _, err := decryptPasskeys(keyPair{enc: s.encKey, mac: s.macKey}, raw); err == nil {
		t.Fatal("corrupt encrypted passkey field decoded without error")
	}
}
