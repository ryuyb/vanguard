package bitwarden

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"vanguard/internal/passkey"
	"vanguard/internal/vault"
)

// TestRemotePasskeyRoundTrip drives passkey create, sync, rename, counter
// update and deletion against a real Vaultwarden server. The CI matrix runs
// it against both the newest (1.37.5) and oldest (1.30.5) supported servers;
// both store login.fido2Credentials inside the cipher's encrypted login JSON.
func TestRemotePasskeyRoundTrip(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()
	sess, _ := e2eAccount(t, server)

	reg, err := passkey.Create(passkey.CreateOptions{
		RPID: "example.com", Origin: "https://example.com",
		Challenge: bytes.Repeat([]byte{7}, 32),
		UserName:  "avery@example.com", UserDisplayName: "Avery Chen", RPName: "Example",
		UserVerified: true, Discoverable: true, Now: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("create passkey: %v", err)
	}
	c := vault.Cipher{
		Type: vault.TypeLogin, Name: "Vanguard E2E Passkey",
		Login: &vault.Login{Username: "avery@example.com"},
	}
	c.Login.Passkeys = []vault.Passkey{reg.Passkey}
	stored, err := sess.CreateCipher(ctx, c)
	if err != nil {
		t.Fatalf("createCipher with passkey: %v", err)
	}
	defer func() { _ = sess.DeleteCipher(context.Background(), stored.ID) }()
	if stored.Login == nil || len(stored.Login.Passkeys) != 1 {
		t.Fatalf("stored passkeys = %+v", stored.Login)
	}
	got := stored.Login.Passkeys[0]
	if got.CredentialID != reg.Passkey.CredentialID || got.KeyValue != reg.Passkey.KeyValue ||
		got.RpID != "example.com" || got.UserName != "avery@example.com" ||
		got.RpName != "Example" || got.UserDisplayName != "Avery Chen" ||
		got.UserHandle != reg.Passkey.UserHandle || got.KeyCurve != "P-256" ||
		got.KeyAlgorithm != "ECDSA" || got.KeyType != "public-key" ||
		!got.Discoverable || got.Counter != 0 || got.CreatedAt.IsZero() {
		t.Fatalf("round-tripped passkey = %+v", got)
	}

	// A fresh sync returns the same credential.
	synced, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	fromSync := synced.ByID(stored.ID)
	if len(fromSync.Login.Passkeys) != 1 || fromSync.Login.Passkeys[0].CredentialID != got.CredentialID ||
		fromSync.Login.Passkeys[0].KeyValue != got.KeyValue {
		t.Fatalf("synced passkeys = %+v", fromSync.Login.Passkeys)
	}

	// Rename only the labels; the credential material must survive.
	renamed := stored
	renamed.Login = cloneLoginForTest(stored.Login)
	renamed.Login.Passkeys[0].UserName = "renamed@example.com"
	renamed.Login.Passkeys[0].UserDisplayName = "Renamed"
	renamed.Login.Passkeys[0].RpName = "Renamed Site"
	renamed.Login.Passkeys[0].Counter = 4
	updated, err := sess.UpdateCipher(ctx, renamed)
	if err != nil {
		t.Fatalf("updateCipher: %v", err)
	}
	if len(updated.Login.Passkeys) != 1 {
		t.Fatalf("updated passkeys = %+v", updated.Login.Passkeys)
	}
	up := updated.Login.Passkeys[0]
	if up.UserName != "renamed@example.com" || up.UserDisplayName != "Renamed" || up.RpName != "Renamed Site" ||
		up.Counter != 4 || up.KeyValue != got.KeyValue || up.RpID != "example.com" {
		t.Fatalf("updated passkey = %+v", up)
	}

	synced, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after rename: %v", err)
	}
	if p := synced.ByID(stored.ID).Login.Passkeys; len(p) != 1 || p[0].UserName != "renamed@example.com" || p[0].Counter != 4 {
		t.Fatalf("synced renamed passkey = %+v", p)
	}

	// Deleting the last passkey sends an empty array and persists it.
	cleared := updated
	cleared.Login = cloneLoginForTest(updated.Login)
	cleared.Login.Passkeys = nil
	if _, err := sess.UpdateCipher(ctx, cleared); err != nil {
		t.Fatalf("updateCipher clear: %v", err)
	}
	synced, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after clear: %v", err)
	}
	if p := synced.ByID(stored.ID).Login.Passkeys; len(p) != 0 {
		t.Fatalf("passkeys after clear = %+v", p)
	}
}

// Vaultwarden 1.30.5 upper-cases the first letter of every nested JSON key.
// Simulate that server in a unit test so the create/update passkey path is
// covered without needing the container.
func TestPasskeyServerPascalCaseRoundTrip(t *testing.T) {
	s := encSession(t, "user-1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/config":
			_, _ = w.Write([]byte(`{"environment":{"api":"` + "http://" + r.Host + `/api"}}`))
		case (r.Method == http.MethodPost && r.URL.Path == "/api/ciphers") || (r.Method == http.MethodPut && r.URL.Path == "/api/ciphers/c-1"):
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			body["id"] = "c-1"
			body["revisionDate"] = FormatWireTime(time.Now())
			body["creationDate"] = FormatWireTime(time.Now())
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(upcaseJSONKeys(body))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s.API = NewClient(srv.URL)
	s.API.SetTokens("access", "refresh")

	reg, err := passkey.Create(passkey.CreateOptions{
		RPID: "example.com", Origin: "https://example.com",
		Challenge: bytes.Repeat([]byte{9}, 32), UserName: "avery", UserVerified: true, Discoverable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	c := vault.Cipher{Type: vault.TypeLogin, Name: "Site", Login: &vault.Login{
		Username: "avery", Passkeys: []vault.Passkey{reg.Passkey},
	}}
	stored, err := s.CreateCipher(context.Background(), c)
	if err != nil {
		t.Fatalf("CreateCipher against PascalCase server: %v", err)
	}
	if len(stored.Login.Passkeys) != 1 || stored.Login.Passkeys[0].CredentialID != reg.Passkey.CredentialID ||
		stored.Login.Passkeys[0].KeyValue != reg.Passkey.KeyValue || stored.Login.Passkeys[0].RpID != "example.com" {
		t.Fatalf("created passkeys = %+v", stored.Login.Passkeys)
	}
	stored.Login.Passkeys[0].UserName = "renamed"
	updated, err := s.UpdateCipher(context.Background(), stored)
	if err != nil {
		t.Fatalf("UpdateCipher against PascalCase server: %v", err)
	}
	if len(updated.Login.Passkeys) != 1 || updated.Login.Passkeys[0].UserName != "renamed" ||
		updated.Login.Passkeys[0].KeyValue != reg.Passkey.KeyValue {
		t.Fatalf("updated passkeys = %+v", updated.Login.Passkeys)
	}
}

func upcaseJSONKeys(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if k == "" {
				out[k] = upcaseJSONKeys(val)
				continue
			}
			out[strings.ToUpper(k[:1])+k[1:]] = upcaseJSONKeys(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, item := range x {
			out[i] = upcaseJSONKeys(item)
		}
		return out
	default:
		return v
	}
}

func cloneLoginForTest(l *vault.Login) *vault.Login {
	if l == nil {
		return nil
	}
	cp := *l
	cp.Passkeys = make([]vault.Passkey, len(l.Passkeys))
	for i, p := range l.Passkeys {
		cp.Passkeys[i] = p.Clone()
	}
	cp.Fido2 = append(json.RawMessage(nil), l.Fido2...)
	return &cp
}

// A server that silently drops login.fido2Credentials must produce an error
// instead of the app believing the passkey was saved.
func TestPasskeyServerUnsupportedIsReported(t *testing.T) {
	s := encSession(t, "user-1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/config":
			_, _ = w.Write([]byte(`{"environment":{"api":"` + "http://" + r.Host + `/api"}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/ciphers/c-1":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			// Simulate an older/minimal server dropping the passkeys.
			if login, ok := body["login"].(map[string]any); ok {
				delete(login, "fido2Credentials")
			}
			body["id"] = "c-1"
			body["revisionDate"] = FormatWireTime(time.Now())
			body["creationDate"] = FormatWireTime(time.Now())
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s.API = NewClient(srv.URL)
	s.API.SetTokens("access", "refresh")

	reg, err := passkey.Create(passkey.CreateOptions{
		RPID: "example.com", Origin: "https://example.com",
		Challenge: bytes.Repeat([]byte{8}, 32), UserName: "u", UserVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	c := vault.Cipher{ID: "c-1", Type: vault.TypeLogin, Name: "Site", Login: &vault.Login{
		Username: "u", Passkeys: []vault.Passkey{reg.Passkey},
	}}
	if _, err := s.UpdateCipher(context.Background(), c); !errors.Is(err, ErrPasskeyNotSupported) {
		t.Fatalf("UpdateCipher err = %v, want ErrPasskeyNotSupported", err)
	}

	// A server that preserves the passkeys succeeds.
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/config":
			_, _ = w.Write([]byte(`{"environment":{"api":"` + "http://" + r.Host + `/api"}}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/ciphers/c-1":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			body["id"] = "c-1"
			body["revisionDate"] = FormatWireTime(time.Now())
			body["creationDate"] = FormatWireTime(time.Now())
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv2.Close()
	s2 := encSession(t, "user-1")
	s2.API = NewClient(srv2.URL)
	s2.API.SetTokens("access", "refresh")
	out, err := s2.UpdateCipher(context.Background(), c)
	if err != nil {
		t.Fatalf("UpdateCipher supported server: %v", err)
	}
	if len(out.Login.Passkeys) != 1 || out.Login.Passkeys[0].CredentialID != reg.Passkey.CredentialID ||
		out.Login.Passkeys[0].KeyValue != reg.Passkey.KeyValue {
		t.Fatalf("supported server passkeys = %+v", out.Login.Passkeys)
	}
}
