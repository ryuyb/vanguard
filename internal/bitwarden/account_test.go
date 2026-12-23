package bitwarden

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"vanguard/internal/crypto"
)

type accountAPIRequest struct {
	Method string
	Path   string
	Body   map[string]any
}

type accountAPIServer struct {
	t              *testing.T
	srv            *httptest.Server
	mu             sync.Mutex
	requests       []accountAPIRequest
	fail           *APIError
	tokenChallenge bool
}

func newAccountAPIServer(t *testing.T) *accountAPIServer {
	t.Helper()
	s := &accountAPIServer{t: t}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		s.mu.Lock()
		s.requests = append(s.requests, accountAPIRequest{Method: r.Method, Path: r.URL.Path, Body: body})
		fail := s.fail
		challenge := s.tokenChallenge
		s.mu.Unlock()
		if r.URL.Path == "/identity/connect/token" {
			if challenge {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = io.WriteString(w, `{"error":"invalid_grant","TwoFactorProviders":["0"]}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"access_token":"fresh-access","expires_in":3600,"token_type":"Bearer","refresh_token":"fresh-refresh"}`)
			return
		}
		if fail != nil {
			w.WriteHeader(fail.Status)
			fmt.Fprintf(w, `{"message":%q}`, fail.Message)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *accountAPIServer) lastRequest() accountAPIRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.requests) == 0 {
		s.t.Fatal("no request recorded")
	}
	return s.requests[len(s.requests)-1]
}

func (s *accountAPIServer) lastRequestFor(path string) accountAPIRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, req := range slices.Backward(s.requests) {
		if req.Path == path {
			return req
		}
	}
	s.t.Fatalf("no %s request recorded", path)
	return accountAPIRequest{}
}

func (s *accountAPIServer) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.requests)
}

func (s *accountAPIServer) setFail(code int, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if code == 0 {
		s.fail = nil
		return
	}
	s.fail = &APIError{Status: code, Message: msg}
}

func newAccountTestSession(t *testing.T, apiURL, version, email, password string) *Session {
	t.Helper()
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	userKey, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, _, mk, err := crypto.WrapUserKey(password, email, kdf, userKey)
	if err != nil {
		t.Fatal(err)
	}
	clear(mk)
	api := NewClientWith(apiURL, "device-account-test", Endpoints{})
	api.serverVersion = version
	sess := NewSession(api, email, kdf, wrapped, "access-test", "refresh-test", "user-account-test")
	sess.KeyBindingHash = "binding-hash-original"
	if err := sess.UnlockWith(password); err != nil {
		t.Fatal(err)
	}
	return sess
}

func bodyString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestAccountKeyChangeRequestShapesByServerVersion(t *testing.T) {
	versions := []struct {
		name       string
		apiVersion string
		wantNew    bool
	}{
		{"current", "2026.6.0", true},
		{"legacy", "2023.9.1", false},
	}
	for _, tc := range versions {
		t.Run(tc.name, func(t *testing.T) {
			srv := newAccountAPIServer(t)
			sess := newAccountTestSession(t, srv.srv.URL, tc.apiVersion, "avery@example.com", "correct-horse-pass")
			ctx := context.Background()

			if err := sess.ChangeMasterPassword(ctx, "correct-horse-pass", "another-strong-pass"); err != nil {
				t.Fatalf("ChangeMasterPassword: %v", err)
			}
			req := srv.lastRequestFor("/api/accounts/password")
			if req.Method != http.MethodPost || req.Path != "/api/accounts/password" {
				t.Fatalf("change password request = %s %s", req.Method, req.Path)
			}
			_, hasAuth := req.Body["authenticationData"]
			_, hasUnlock := req.Body["unlockData"]
			if hasAuth != tc.wantNew || hasUnlock != tc.wantNew {
				t.Fatalf("request body = %s, want authenticationData/unlockData %v", bodyString(req.Body), tc.wantNew)
			}
			if !tc.wantNew {
				if req.Body["newMasterPasswordHash"] == "" || req.Body["key"] == "" || req.Body["masterPasswordHash"] == "" {
					t.Fatalf("legacy body missing flat fields: %s", bodyString(req.Body))
				}
			} else {
				auth := req.Body["authenticationData"].(map[string]any)
				unlock := req.Body["unlockData"].(map[string]any)
				if auth["salt"] != "avery@example.com" || unlock["salt"] != "avery@example.com" ||
					auth["masterPasswordAuthenticationHash"] == "" || unlock["masterKeyWrappedUserKey"] == "" {
					t.Fatalf("new shape fields = %s", bodyString(req.Body))
				}
				kdf := unlock["kdf"].(map[string]any)
				if kdf["kdf"] != float64(crypto.KDFPBKDF2) || kdf["kdfIterations"] != float64(1000) {
					t.Fatalf("new shape kdf = %v", kdf)
				}
			}
			if sess.Locked() {
				t.Fatal("session locked after password change")
			}
			if sess.KeyBindingHash != "binding-hash-original" {
				t.Fatalf("binding hash changed to %q", sess.KeyBindingHash)
			}
			if sess.ReauthNeeded() || sess.Token() != "fresh-access" || sess.RefreshToken != "fresh-refresh" {
				t.Fatalf("session tokens after change: reauth=%v access=%q refresh=%q", sess.ReauthNeeded(), sess.Token(), sess.RefreshToken)
			}
			if sess.SealedTokens() == "" {
				t.Fatal("renewed tokens were not sealed for persistence")
			}
			tokenReq := srv.lastRequestFor("/identity/connect/token")
			if tokenReq.Method != http.MethodPost {
				t.Fatalf("renewal request = %s %s", tokenReq.Method, tokenReq.Path)
			}
			if err := sess.VerifyMasterPassword("another-strong-pass"); err != nil {
				t.Fatalf("new password does not unwrap the user key: %v", err)
			}
			if err := sess.VerifyMasterPassword("correct-horse-pass"); err == nil {
				t.Fatal("old password still unwraps the user key")
			}

			newKDF := crypto.KDFParams{Type: crypto.KDFArgon2id, Iterations: 2, Memory: 32, Parallelism: 2}
			if err := sess.ChangeKDF(ctx, "another-strong-pass", newKDF); err != nil {
				t.Fatalf("ChangeKDF: %v", err)
			}
			req = srv.lastRequestFor("/api/accounts/kdf")
			if req.Path != "/api/accounts/kdf" {
				t.Fatalf("change KDF path = %q", req.Path)
			}
			_, hasAuth = req.Body["authenticationData"]
			if hasAuth != tc.wantNew {
				t.Fatalf("KDF body = %s, want new shape %v", bodyString(req.Body), tc.wantNew)
			}
			if tc.wantNew {
				unlock := req.Body["unlockData"].(map[string]any)
				kdf := unlock["kdf"].(map[string]any)
				if kdf["kdf"] != float64(crypto.KDFArgon2id) || kdf["kdfMemory"] != float64(32) || kdf["kdfParallelism"] != float64(2) {
					t.Fatalf("KDF argon object = %v", kdf)
				}
			} else if req.Body["kdf"] != float64(crypto.KDFArgon2id) || req.Body["kdfMemory"] != float64(32) || req.Body["kdfParallelism"] != float64(2) {
				t.Fatalf("legacy KDF body = %s", bodyString(req.Body))
			}
			if sess.KDF != newKDF {
				t.Fatalf("session KDF = %+v, want %+v", sess.KDF, newKDF)
			}
			if sess.ReauthNeeded() || sess.Token() != "fresh-access" {
				t.Fatalf("session tokens after KDF change: reauth=%v access=%q", sess.ReauthNeeded(), sess.Token())
			}
		})
	}
}

func TestAccountKeyChangeReauthChallengeKeepsLocalUnlocked(t *testing.T) {
	ctx := context.Background()
	srv := newAccountAPIServer(t)
	srv.tokenChallenge = true
	sess := newAccountTestSession(t, srv.srv.URL, "2026.6.0", "avery@example.com", "correct-horse-pass")

	if err := sess.ChangeMasterPassword(ctx, "correct-horse-pass", "another-strong-pass"); err != nil {
		t.Fatalf("ChangeMasterPassword: %v", err)
	}
	if sess.Locked() {
		t.Fatal("two-step challenge on token renewal locked the local session")
	}
	if !sess.ReauthNeeded() {
		t.Fatal("ReauthNeeded = false after a two-step challenge on token renewal")
	}
	if err := sess.VerifyMasterPassword("another-strong-pass"); err != nil {
		t.Fatalf("new password does not unlock locally after fallback: %v", err)
	}
	if sess.Token() == "fresh-access" {
		t.Fatal("tokens were adopted despite the two-step challenge")
	}
	// Locking and unlocking reset the transient reauth hint.
	userKey, err := sess.ExportUserKey()
	if err != nil {
		t.Fatal(err)
	}
	sess.DropKeys()
	if sess.ReauthNeeded() {
		t.Fatal("DropKeys did not reset ReauthNeeded")
	}
	if err := sess.UnlockWith("another-strong-pass"); err != nil {
		t.Fatal(err)
	}
	sess.reauthNeeded.Store(true)
	if err := sess.UnlockWithUserKey(userKey); err != nil {
		t.Fatal(err)
	}
	clear(userKey)
	if sess.ReauthNeeded() {
		t.Fatal("UnlockWithUserKey did not reset ReauthNeeded")
	}
	sess.reauthNeeded.Store(true)
	if err := sess.UnlockWith("another-strong-pass"); err != nil {
		t.Fatal(err)
	}
	if sess.ReauthNeeded() {
		t.Fatal("UnlockWith did not reset ReauthNeeded")
	}

	if err := sess.ChangeKDF(ctx, "another-strong-pass", crypto.KDFParams{Type: crypto.KDFArgon2id, Iterations: 2, Memory: 32, Parallelism: 2}); err != nil {
		t.Fatalf("ChangeKDF: %v", err)
	}
	if sess.Locked() || !sess.ReauthNeeded() {
		t.Fatalf("after KDF change: locked=%v reauth=%v", sess.Locked(), sess.ReauthNeeded())
	}
}

func TestAccountValidationAndServerErrors(t *testing.T) {
	ctx := context.Background()
	srv := newAccountAPIServer(t)
	sess := newAccountTestSession(t, srv.srv.URL, "2026.6.0", "avery@example.com", "correct-horse-pass")

	// Wrong current password is caught locally, without a request.
	if err := sess.ChangeMasterPassword(ctx, "wrong-password-123", "another-strong-pass"); !errors.Is(err, ErrWrongMasterPassword) {
		t.Fatalf("wrong current password = %v, want ErrWrongMasterPassword", err)
	}
	if err := sess.ChangeKDF(ctx, "wrong-password-123", crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 600000}); !errors.Is(err, ErrWrongMasterPassword) {
		t.Fatalf("ChangeKDF wrong password = %v", err)
	}
	if err := sess.DeleteAccount(ctx, "wrong-password-123"); !errors.Is(err, ErrWrongMasterPassword) {
		t.Fatalf("DeleteAccount wrong password = %v", err)
	}
	if srv.count() != 0 {
		t.Fatalf("requests sent for locally rejected passwords: %d", srv.count())
	}

	// Policy validation runs before any request.
	if err := sess.ChangeMasterPassword(ctx, "correct-horse-pass", "short"); !errors.Is(err, ErrMasterPasswordTooShort) {
		t.Fatalf("short password = %v", err)
	}
	if err := sess.ChangeMasterPassword(ctx, "correct-horse-pass", "correct-horse-pass"); !errors.Is(err, ErrMasterPasswordUnchanged) {
		t.Fatalf("unchanged password = %v", err)
	}
	if err := sess.ChangeKDF(ctx, "correct-horse-pass", crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 100000}); !errors.Is(err, ErrInvalidAccountKDF) {
		t.Fatalf("weak PBKDF2 = %v", err)
	}
	if err := sess.ChangeEmail(ctx, "correct-horse-pass", "new@example.com", "  "); !errors.Is(err, ErrEmailCodeRequired) {
		t.Fatalf("empty email code = %v", err)
	}
	if _, err := sess.SendChangeEmailCode(ctx, "correct-horse-pass", "avery@example.com"); !errors.Is(err, ErrEmailUnchanged) {
		t.Fatalf("unchanged email = %v", err)
	}
	if srv.count() != 0 {
		t.Fatalf("requests sent for invalid forms: %d", srv.count())
	}

	// Server refusals are preserved unchanged so the UI can show them.
	srv.setFail(http.StatusBadRequest, "Cannot delete user who is the only organization owner")
	err := sess.DeleteAccount(ctx, "correct-horse-pass")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Message != "Cannot delete user who is the only organization owner" {
		t.Fatalf("DeleteAccount server error = %v", err)
	}
	if sess.Locked() {
		t.Fatal("failed server delete locked the local session")
	}
	req := srv.lastRequest()
	if req.Method != http.MethodDelete || req.Path != "/api/accounts" || req.Body["masterPasswordHash"] == "" {
		t.Fatalf("delete request = %+v", req)
	}

	srv.setFail(http.StatusBadRequest, "Email change is not allowed.")
	if _, err := sess.SendChangeEmailCode(ctx, "correct-horse-pass", "new@example.com"); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("SendChangeEmailCode server refusal = %v", err)
	}
	req = srv.lastRequest()
	if req.Path != "/api/accounts/email-token" || req.Body["newEmail"] != "new@example.com" {
		t.Fatalf("email-token request = %+v", req)
	}
	srv.setFail(0, "")

	if err := sess.ChangeEmail(ctx, "correct-horse-pass", "new@example.com", "123456"); err != nil {
		t.Fatalf("ChangeEmail: %v", err)
	}
	req = srv.lastRequest()
	if req.Path != "/api/accounts/email" || req.Body["newEmail"] != "new@example.com" ||
		req.Body["token"] != "123456" || req.Body["newMasterPasswordHash"] == "" ||
		req.Body["key"] == "" || req.Body["masterPasswordHash"] == "" {
		t.Fatalf("change email request = %+v", req)
	}
	if !sess.Locked() || sess.HasTokens() {
		t.Fatal("email change left local keys or tokens usable")
	}
}
