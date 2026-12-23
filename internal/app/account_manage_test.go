package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

type appAccountRequest struct {
	Method string
	Path   string
	Body   map[string]any
}

type appAccountServer struct {
	srv *httptest.Server
	mu  sync.Mutex

	requests       []appAccountRequest
	emailTokenErr  *bitwarden.APIError
	emailErr       *bitwarden.APIError
	deleteErr      *bitwarden.APIError
	deleteGate     <-chan struct{}
	hijackDelete   bool
	tokenChallenge bool
}

func newAppAccountServer(t *testing.T) *appAccountServer {
	t.Helper()
	s := &appAccountServer{}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"version":"2026.6.0","environment":{"api":"%s/api","identity":"%s/identity","notifications":"%s/notifications"}}`, s.url(), s.url(), s.url())
	})
	mux.HandleFunc("/api/sync", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"profile":{"id":"user-sync","name":"Test","email":"test@example.com","organizations":[]},"folders":[],"collections":[],"ciphers":[],"sends":[]}`)
	})
	mux.HandleFunc("/identity/connect/token", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		challenge := s.tokenChallenge
		s.mu.Unlock()
		if challenge {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"invalid_grant","TwoFactorProviders":["0"]}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"access_token":"fresh-access","expires_in":3600,"token_type":"Bearer","refresh_token":"fresh-refresh"}`)
	})
	handle := func(fail func() *bitwarden.APIError) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			var body map[string]any
			_ = json.Unmarshal(raw, &body)
			s.mu.Lock()
			s.requests = append(s.requests, appAccountRequest{Method: r.Method, Path: r.URL.Path, Body: body})
			var errBody *bitwarden.APIError
			if fail != nil {
				errBody = fail()
			}
			s.mu.Unlock()
			if errBody != nil {
				w.WriteHeader(errBody.Status)
				fmt.Fprintf(w, `{"message":%q}`, errBody.Message)
				return
			}
			w.WriteHeader(http.StatusOK)
		}
	}
	mux.HandleFunc("/api/accounts/password", handle(nil))
	mux.HandleFunc("/api/accounts/kdf", handle(nil))
	mux.HandleFunc("/api/accounts/email-token", handle(func() *bitwarden.APIError {
		return s.emailTokenErr
	}))
	mux.HandleFunc("/api/accounts/email", handle(func() *bitwarden.APIError {
		return s.emailErr
	}))
	mux.HandleFunc("/api/accounts", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(raw, &body)
		s.mu.Lock()
		s.requests = append(s.requests, appAccountRequest{Method: r.Method, Path: r.URL.Path, Body: body})
		gate, hijack, errBody := s.deleteGate, s.hijackDelete, s.deleteErr
		s.mu.Unlock()
		if gate != nil {
			<-gate
		}
		if hijack {
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
				}
				return
			}
		}
		if errBody != nil {
			w.WriteHeader(errBody.Status)
			fmt.Fprintf(w, `{"message":%q}`, errBody.Message)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	s.srv = httptest.NewServer(mux)
	t.Cleanup(s.srv.Close)
	return s
}

func (s *appAccountServer) url() string { return s.srv.URL }

func (s *appAccountServer) requestsFor(path string) []appAccountRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []appAccountRequest
	for _, r := range s.requests {
		if r.Path == path {
			out = append(out, r)
		}
	}
	return out
}

func (s *appAccountServer) setEmailTokenErr(code int, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if code == 0 {
		s.emailTokenErr = nil
		return
	}
	s.emailTokenErr = &bitwarden.APIError{Status: code, Message: msg}
}

func (s *appAccountServer) setDeleteErr(code int, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if code == 0 {
		s.deleteErr = nil
		return
	}
	s.deleteErr = &bitwarden.APIError{Status: code, Message: msg}
}

func (s *appAccountServer) setDeleteGate(gate <-chan struct{}, hijack bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deleteGate = gate
	s.hijackDelete = hijack
}

func accountTestSession(t *testing.T, serverURL, email, password, userID string) *bitwarden.Session {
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
	api := bitwarden.NewClientWith(serverURL, "device-"+userID, bitwarden.Endpoints{})
	sess := bitwarden.NewSession(api, email, kdf, wrapped, "access-"+userID, "refresh-"+userID, userID)
	sess.KeyBindingHash = encUserKeyHash(wrapped)
	if err := sess.UnlockWith(password); err != nil {
		t.Fatal(err)
	}
	return sess
}

func readPersistedAccount(t *testing.T, dir, id string) (persistedAccount, bool) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "state.json"))
	if err != nil {
		t.Fatalf("read state.json: %v", err)
	}
	var st persistedState
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatalf("parse state.json: %v", err)
	}
	for _, acc := range st.Accounts {
		if acc.ID == id {
			return acc, true
		}
	}
	return persistedAccount{}, false
}

func TestAccountDetailNavigationAndMergedViewGuard(t *testing.T) {
	// Single local account: user menu has the entry; detail page shows the
	// target and explains that local mock accounts cannot be managed.
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()
	a.userMenuOpen.Set(true)
	tt.Advance(250 * time.Millisecond)
	tt.Frame()
	if !tt.HasText("Manage account…") {
		t.Fatalf("user menu missing Manage account…: %q", tt.Texts())
	}
	a.userMenuOpen.Set(false)
	tt.Close()
	sl := a.activeSlot()
	a.openAccountDetail(sl.ID)
	pt := ui.NewTester(a.prefsView, 720, 1100)
	pt.Frame()
	for _, want := range []string{
		"Back to accounts", "Changes here affect only this account.",
		"Change master password…", "Change KDF…", "Change email…", "Delete account…",
		"This account is not connected to a server",
	} {
		if !pt.HasText(want) {
			t.Errorf("detail page missing %q: %q", want, pt.Texts())
		}
	}
	// Disabled management buttons do not open dialogs.
	if err := pt.Click("Change master password…"); err == nil {
		pt.Frame()
		if a.accountDialogOpen.Peek() {
			t.Fatal("dialog opened for an unmanaged local account")
		}
	}
	if err := pt.Click("Back to accounts"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool { return a.accountDetailID.Peek() == "" })
	if !pt.HasText("Add account…") {
		t.Fatalf("back did not return to the account list: detail=%q texts=%q", a.accountDetailID.Peek(), pt.Texts())
	}

	// Multi-account list has a Manage account… action on each row and opens
	// the chosen account's detail, never the other one.
	a2, s1, s2 := seedLocalMultiAccountApp()
	a2.prefsTab.Set(prefsAccount)
	pt2 := ui.NewTester(a2.prefsView, 720, 1100)
	pt2.Frame()
	if !pt2.HasText("Manage account…") {
		t.Fatalf("multi-account list missing Manage account…: %q", pt2.Texts())
	}
	a2.openAccountDetail(s2.ID)
	pt2.Frame()
	if !pt2.HasText("avery@acme.dev") || !pt2.HasText("vw.acme.internal") {
		t.Fatalf("detail missing target account: %q", pt2.Texts())
	}
	if pt2.HasText("avery@icloud.com") {
		t.Fatalf("detail leaked the other account's email: %q", pt2.Texts())
	}
	_ = s1

	// Merged view only links to the account list; it never exposes direct
	// account write entries in the user menu.
	a3, _, _ := seedLocalMultiAccountApp()
	mt := ui.NewTester(a3.view, 1120, 720)
	mt.Frame()
	a3.userMenuOpen.Set(true)
	mt.Advance(250 * time.Millisecond)
	mt.Frame()
	if !mt.HasText("Manage / sign out accounts…") {
		t.Fatalf("merged menu missing account list entry: %q", mt.Texts())
	}
	if mt.HasText("Change master password…") || mt.HasText("Delete account…") {
		t.Fatalf("merged view exposes direct account management entries: %q", mt.Texts())
	}
}

func TestAccountManagementChangePasswordAndKDFUI(t *testing.T) {
	srv := newAppAccountServer(t)
	dir := t.TempDir()
	const (
		email = "avery@example.com"
		oldPw = "correct-horse-pass"
		newPw = "brand-new-master-1234"
	)
	seedPersistedOffline(t, dir, srv.url(), email, oldPw, "hint", true)
	a := newTestPINApp(dir)
	a.online = true
	if !a.restorePersisted() {
		t.Fatal("restorePersisted failed")
	}
	sl := a.slots[0]
	if !a.unlockSlot(sl, oldPw) {
		t.Fatal("unlockSlot failed")
	}
	// A dummy PIN/Touch ID enrollment bound to the original wrapped key
	// must remain valid because the user key does not change.
	pinPath := filepath.Join(dir, "pin.json")
	touchPath := filepath.Join(dir, "touchid.json")
	bindingBeforeUID, bindingBeforeServer, bindingBeforeHash := touchIDBinding(sl.Session)
	pinBytes := fmt.Sprintf(`{"version":1,"mode":"session","userId":%q,"server":%q,"encryptedUserKeyHash":%q}`, bindingBeforeUID, bindingBeforeServer, bindingBeforeHash)
	if err := os.WriteFile(pinPath, []byte(pinBytes), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(touchPath, []byte(pinBytes), 0o600); err != nil {
		t.Fatal(err)
	}

	a.openAccountDetail(sl.ID)
	pt := ui.NewTester(a.prefsView, 720, 1100)
	pt.Frame()
	if !pt.HasText("PBKDF2 · 1,000 iterations") || !pt.HasText("Weak — below 600,000 iterations") {
		t.Fatalf("detail missing KDF summary/weak warning: %q", pt.Texts())
	}

	// --- Change master password ---
	if err := pt.Click("Change master password…"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("Changes here affect only this account.") || !pt.HasText("Current master password") {
		t.Fatalf("password dialog missing target/header: %q", pt.Texts())
	}

	a.acctCurrentPw.Set(oldPw)
	a.acctNewPw.Set("short")
	a.acctConfirmPw.Set("short")
	pt.Frame()
	if err := pt.Click("Update master password"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("The new master password must be at least 12 characters.") {
		t.Fatalf("short password error missing: %q", pt.Texts())
	}
	if len(srv.requestsFor("/api/accounts/password")) != 0 {
		t.Fatal("server called for short password")
	}

	a.acctNewPw.Set(newPw)
	a.acctConfirmPw.Set("different-confirm-123")
	pt.Frame()
	if err := pt.Click("Update master password"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("The new master password and confirmation do not match.") {
		t.Fatalf("mismatch error missing: %q", pt.Texts())
	}

	a.acctConfirmPw.Set(newPw)
	pt.Frame()
	if err := pt.Click("Update master password"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool { return !a.accountBusy.Peek() && !a.accountDialogOpen.Peek() })
	if !pt.HasText("Master password updated.") {
		t.Fatalf("success notice missing: %q", pt.Texts())
	}
	if sl.Session.Locked() {
		t.Fatal("session locked after master password change")
	}
	if err := sl.Session.VerifyMasterPassword(oldPw); err == nil {
		t.Fatal("old master password still unlocks")
	}
	if err := sl.Session.VerifyMasterPassword(newPw); err != nil {
		t.Fatalf("new master password does not unlock: %v", err)
	}
	if gotUID, gotServer, gotHash := touchIDBinding(sl.Session); gotUID != bindingBeforeUID || gotServer != bindingBeforeServer || gotHash != bindingBeforeHash {
		t.Fatalf("binding hash changed across master password change: %s/%s/%s -> %s/%s/%s", bindingBeforeUID, bindingBeforeServer, bindingBeforeHash, gotUID, gotServer, gotHash)
	}
	acc, ok := readPersistedAccount(t, dir, sl.ID)
	if !ok || acc.EncryptedUserKey != sl.Session.EncryptedUserKey || acc.KeyBindingHash != bindingBeforeHash {
		t.Fatalf("persisted account after master password change = %+v (ok=%v)", acc, ok)
	}
	pwReqs := srv.requestsFor("/api/accounts/password")
	if len(pwReqs) != 1 || pwReqs[0].Body["authenticationData"] == nil || pwReqs[0].Body["unlockData"] == nil {
		t.Fatalf("master password request = %+v", pwReqs)
	}
	if sl.Session.Token() != "fresh-access" {
		t.Fatalf("session token after master password change = %q, want renewed token", sl.Session.Token())
	}
	for _, path := range []string{pinPath, touchPath} {
		raw, err := os.ReadFile(path)
		if err != nil || string(raw) != pinBytes {
			t.Fatalf("%s changed after master password change: err=%v body=%s", path, err, raw)
		}
	}

	// --- Change KDF ---
	if err := pt.Click("Change KDF…"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("Current: PBKDF2 · 1,000 iterations") || !pt.HasText("Weak — below 600,000 iterations") {
		t.Fatalf("KDF dialog missing current summary/weak warning: %q", pt.Texts())
	}
	if err := pt.Click("Argon2id"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	a.acctCurrentPw.Set(newPw)
	a.acctArgonMemory.Set("10")
	a.acctArgonIters.Set("2")
	a.acctArgonParallel.Set("2")
	pt.Frame()
	if err := pt.Click("Update KDF"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("Argon2id memory must be between 15 and 1024 MiB.") {
		t.Fatalf("argon memory error missing: %q", pt.Texts())
	}
	if len(srv.requestsFor("/api/accounts/kdf")) != 0 {
		t.Fatal("server called for invalid KDF")
	}
	a.acctArgonMemory.Set("32")
	a.acctArgonIters.Set("101")
	pt.Frame()
	if err := pt.Click("Update KDF"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("Argon2id iterations must be at most 100.") {
		t.Fatalf("argon iterations max error missing: %q", pt.Texts())
	}
	if len(srv.requestsFor("/api/accounts/kdf")) != 0 {
		t.Fatal("server called for excessive KDF iterations")
	}
	a.acctArgonIters.Set("2")
	a.acctArgonMemory.Set("256")
	pt.Frame()
	if !pt.HasText("Using 256 MiB or more") {
		t.Fatalf("high-memory hint missing: %q", pt.Texts())
	}
	a.acctArgonMemory.Set("32")
	pt.Frame()
	if err := pt.Click("Update KDF"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool { return !a.accountBusy.Peek() && !a.accountDialogOpen.Peek() })
	if !pt.HasText("Key derivation updated.") {
		t.Fatalf("KDF success notice missing: %q", pt.Texts())
	}
	wantKDF := crypto.KDFParams{Type: crypto.KDFArgon2id, Iterations: 2, Memory: 32, Parallelism: 2}
	if sl.Session.KDF != wantKDF || sl.Session.Locked() {
		t.Fatalf("session KDF=%+v locked=%v, want %+v unlocked", sl.Session.KDF, sl.Session.Locked(), wantKDF)
	}
	if err := sl.Session.VerifyMasterPassword(newPw); err != nil {
		t.Fatalf("new password does not unlock after KDF change: %v", err)
	}
	if gotUID, gotServer, gotHash := touchIDBinding(sl.Session); gotUID != bindingBeforeUID || gotServer != bindingBeforeServer || gotHash != bindingBeforeHash {
		t.Fatalf("binding hash changed across KDF change: %s/%s/%s -> %s/%s/%s", bindingBeforeUID, bindingBeforeServer, bindingBeforeHash, gotUID, gotServer, gotHash)
	}
	acc, _ = readPersistedAccount(t, dir, sl.ID)
	if acc.KDF != wantKDF || acc.EncryptedUserKey != sl.Session.EncryptedUserKey || acc.KeyBindingHash != bindingBeforeHash {
		t.Fatalf("persisted account after KDF change = %+v", acc)
	}
	kdfReqs := srv.requestsFor("/api/accounts/kdf")
	if len(kdfReqs) != 1 || kdfReqs[0].Body["authenticationData"] == nil || kdfReqs[0].Body["unlockData"] == nil {
		t.Fatalf("KDF request = %+v", kdfReqs)
	}
	restored := bitwarden.RestoreSession(bitwarden.RestoreParams{
		Server: srv.url(), Email: acc.Email, UserID: acc.UserID, KDF: acc.KDF,
		EncryptedUserKey: acc.EncryptedUserKey, KeyBindingHash: acc.KeyBindingHash,
	})
	if err := restored.UnlockWith(newPw); err != nil {
		t.Fatalf("offline restore with persisted new KDF failed: %v", err)
	}

	// --- Sensitive inputs clear on close and lock ---
	if err := pt.Click("Change master password…"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	a.acctCurrentPw.Set("secret-current")
	a.acctNewPw.Set("secret-new")
	a.acctConfirmPw.Set("secret-confirm")
	pt.Frame()
	if err := pt.Click("Cancel"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if a.acctCurrentPw.Peek() != "" || a.acctNewPw.Peek() != "" || a.acctConfirmPw.Peek() != "" || a.accountDialogOpen.Peek() {
		t.Fatalf("sensitive inputs not cleared on close: %q %q %q open=%v", a.acctCurrentPw.Peek(), a.acctNewPw.Peek(), a.acctConfirmPw.Peek(), a.accountDialogOpen.Peek())
	}
	if err := pt.Click("Change master password…"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	a.acctCurrentPw.Set("secret-current")
	a.acctNewPw.Set("secret-new")
	a.acctConfirmPw.Set("secret-confirm")
	pt.Frame()
	a.lockSlot(sl)
	pt.Frame()
	if a.acctCurrentPw.Peek() != "" || a.acctNewPw.Peek() != "" || a.acctConfirmPw.Peek() != "" || a.accountDialogOpen.Peek() {
		t.Fatalf("sensitive inputs not cleared on lock: %q %q %q open=%v", a.acctCurrentPw.Peek(), a.acctNewPw.Peek(), a.acctConfirmPw.Peek(), a.accountDialogOpen.Peek())
	}
	if !pt.HasText("This account is locked.") {
		t.Fatalf("locked detail hint missing: %q", pt.Texts())
	}
	if u := pt.Untracked(); len(u) > 0 {
		t.Errorf("account detail/dialog untracked reads: %v", u)
	}
	if se := pt.StaticEffects(); len(se) > 0 {
		t.Errorf("account detail/dialog static effects: %v", se)
	}
}

func TestAccountManagementEmailChangeUI(t *testing.T) {
	srv := newAppAccountServer(t)
	dir := t.TempDir()
	const (
		oldEmail = "target@example.com"
		newEmail = "new-target@example.com"
		targetPw = "target-master-pass-1"
		otherPw  = "other-master-pass-11"
	)
	a := newApp()
	a.online = true
	a.store = newPersistStore(dir)
	sessOther := accountTestSession(t, srv.url(), "other@example.com", otherPw, "user-other")
	sessTarget := accountTestSession(t, srv.url(), oldEmail, targetPw, "user-target")
	slOther := a.registerSlot(account{Name: "Other", Email: "other@example.com", Server: srv.url()}, sessOther, vault.Vault{}, false)
	slTarget := a.registerSlot(account{Name: "Target", Email: oldEmail, Server: srv.url()}, sessTarget, vault.Vault{}, false)
	a.screen.Set(screenVault)
	a.locked.Set(false)
	a.persistSlotSession(slOther)
	a.persistSlotSession(slTarget)

	rootCache := filepath.Join(dir, "vault-cache.json")
	if err := os.WriteFile(rootCache, []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	targetDir := filepath.Join(dir, "accounts", slTarget.ID)
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"vault-cache.json", "pin.json", "touchid.json"} {
		if err := os.WriteFile(filepath.Join(targetDir, name), []byte(`{"placeholder":true}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	a.openAccountDetail(slTarget.ID)
	pt := ui.NewTester(a.prefsView, 720, 1100)
	pt.Frame()
	if err := pt.Click("Change email…"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("Current email") || !pt.HasText(oldEmail) || !pt.HasText("Changes here affect only this account.") {
		t.Fatalf("email dialog missing target/current email: %q", pt.Texts())
	}

	// Validation: invalid, unchanged, mismatch.
	a.acctCurrentPw.Set(targetPw)
	a.acctNewEmail.Set("not-an-email")
	a.acctConfirmEmail.Set("not-an-email")
	pt.Frame()
	if err := pt.Click("Send verification code"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("Enter a valid email address.") {
		t.Fatalf("invalid email error missing: %q", pt.Texts())
	}
	a.acctNewEmail.Set(oldEmail)
	a.acctConfirmEmail.Set(oldEmail)
	pt.Frame()
	if err := pt.Click("Send verification code"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("The new email must be different from the current email.") {
		t.Fatalf("unchanged email error missing: %q", pt.Texts())
	}
	a.acctNewEmail.Set(newEmail)
	a.acctConfirmEmail.Set("different@example.com")
	pt.Frame()
	if err := pt.Click("Send verification code"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("The new email and confirmation do not match.") {
		t.Fatalf("mismatch email error missing: %q", pt.Texts())
	}
	if len(srv.requestsFor("/api/accounts/email-token")) != 0 {
		t.Fatal("server called for invalid email form")
	}

	// Server refusal (for example no SMTP / change disabled) is shown as-is.
	a.acctConfirmEmail.Set(newEmail)
	srv.setEmailTokenErr(http.StatusBadRequest, "Email change is not allowed.")
	pt.Frame()
	if err := pt.Click("Send verification code"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool { return !a.accountBusy.Peek() && pt.HasText("Email change is not allowed.") })
	if a.accountEmailStep.Peek() != 0 {
		t.Fatalf("step advanced after server refusal: %d", a.accountEmailStep.Peek())
	}
	srv.setEmailTokenErr(0, "")
	pt.Frame()
	if err := pt.Click("Send verification code"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool { return !a.accountBusy.Peek() && a.accountEmailStep.Peek() == 1 })
	if !pt.HasText("We sent a 6-digit code to new-target@example.com.") || !pt.HasText("check that this server has SMTP configured") {
		t.Fatalf("step 2 content missing: %q", pt.Texts())
	}
	if n := len(srv.requestsFor("/api/accounts/email-token")); n != 2 {
		t.Fatalf("email-token requests = %d, want 2", n)
	}

	// Resend works and stays on step 2.
	if err := pt.Click("Resend code"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool { return !a.accountBusy.Peek() && len(srv.requestsFor("/api/accounts/email-token")) == 3 })
	if a.accountEmailStep.Peek() != 1 {
		t.Fatalf("resend changed step to %d", a.accountEmailStep.Peek())
	}

	// Empty code is rejected locally and never sent.
	pt.Frame()
	if err := pt.Click("Change email"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("Enter the verification code from the email.") {
		t.Fatalf("empty code error missing: %q", pt.Texts())
	}
	if len(srv.requestsFor("/api/accounts/email")) != 0 {
		t.Fatal("empty code sent to server")
	}

	// Valid code completes the change.
	a.acctEmailCode.Set("123456")
	pt.Frame()
	if err := pt.Click("Change email"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool { return !a.accountBusy.Peek() && len(a.slots) == 1 })
	emailReqs := srv.requestsFor("/api/accounts/email")
	if len(emailReqs) != 1 {
		t.Fatalf("email change requests = %d, want 1", len(emailReqs))
	}
	body := emailReqs[0].Body
	if body["newEmail"] != newEmail || body["token"] != "123456" || body["key"] == "" ||
		body["masterPasswordHash"] == "" || body["newMasterPasswordHash"] == "" {
		t.Fatalf("email change body = %+v", body)
	}
	if len(a.slots) != 1 || a.slots[0].ID != slOther.ID {
		t.Fatalf("remaining slots = %+v, want other account only", a.slots)
	}
	if slOther.Locked.Peek() || slOther.Session == nil || slOther.Session.Locked() {
		t.Fatal("other account was affected by the email change")
	}
	if _, err := os.Stat(rootCache); err != nil {
		t.Fatalf("other account's root cache removed: %v", err)
	}
	if _, err := os.Stat(targetDir); !os.IsNotExist(err) {
		t.Fatalf("target account files not removed: %v", err)
	}
	if !sessTarget.Locked() || sessTarget.HasTokens() {
		t.Fatal("target session retained keys or tokens after email change")
	}
	if a.screen.Peek() != screenLogin || a.savedEmail != newEmail || !a.rememberEmail || a.server != srv.url() {
		t.Fatalf("login state after email change: screen=%v savedEmail=%q remember=%v server=%q", a.screen.Peek(), a.savedEmail, a.rememberEmail, a.server)
	}
	if a.authErr.Peek() != "" {
		t.Fatalf("unexpected login error: %q", a.authErr.Peek())
	}
	if _, ok := readPersistedAccount(t, dir, slTarget.ID); ok {
		t.Fatal("target account still in state.json")
	}
	if a.accountDialogOpen.Peek() {
		t.Fatal("dialog still open after email change")
	}
	vt := ui.NewTester(a.view, 1080, 720)
	vt.Frame()
	if !vt.HasText("Back to vault") {
		t.Fatalf("login screen after email change missing Back to vault link: %q", vt.Texts())
	}
}

func TestAccountManagementDeleteFlowAndFailureIsolation(t *testing.T) {
	srv := newAppAccountServer(t)
	dir := t.TempDir()
	const (
		targetEmail = "target@example.com"
		targetPw    = "target-master-pass-1"
		otherEmail  = "other@example.com"
		otherPw     = "other-master-pass-11"
	)
	a := newApp()
	a.online = true
	a.store = newPersistStore(dir)
	sessOther := accountTestSession(t, srv.url(), otherEmail, otherPw, "user-other")
	sessTarget := accountTestSession(t, srv.url(), targetEmail, targetPw, "user-target")
	slOther := a.registerSlot(account{Name: "Other", Email: otherEmail, Server: srv.url()}, sessOther, vault.Vault{}, false)
	slTarget := a.registerSlot(account{Name: "Target", Email: targetEmail, Server: srv.url()}, sessTarget, vault.Vault{}, false)
	a.screen.Set(screenVault)
	a.locked.Set(false)
	a.persistSlotSession(slOther)
	a.persistSlotSession(slTarget)
	targetDir := filepath.Join(dir, "accounts", slTarget.ID)
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(targetDir, "vault-cache.json"), []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}

	a.openAccountDetail(slTarget.ID)
	pt := ui.NewTester(a.prefsView, 720, 1100)
	pt.Frame()
	if err := pt.Click("Delete account…"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	for _, want := range []string{
		"This cannot be undone",
		"All vault items, folders, attachments, and Sends are deleted.",
		"Export this account first",
		targetEmail,
		"Changes here affect only this account.",
	} {
		if !pt.HasText(want) {
			t.Errorf("delete dialog missing %q: %q", want, pt.Texts())
		}
	}

	// The export-first entry opens export for this account and closes the dialog.
	if err := pt.Click("Export this account first"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !a.exportOpen.Peek() || a.accountDialogOpen.Peek() {
		t.Fatalf("export-first did not open export dialog: export=%v accountDialog=%v", a.exportOpen.Peek(), a.accountDialogOpen.Peek())
	}
	a.closePortabilityDialogs()
	if a.activeSlot() != slTarget {
		t.Fatal("export-first did not activate the target account")
	}
	a.openAccountDetail(slTarget.ID)
	pt.Frame()
	if err := pt.Click("Delete account…"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if err := pt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("Type the account email to confirm") {
		t.Fatalf("delete confirm step missing: %q", pt.Texts())
	}

	// Validation: matching email is required; wrong master password is rejected locally.
	a.acctCurrentPw.Set(targetPw)
	a.acctDeleteEmail.Set("wrong@example.com")
	pt.Frame()
	if err := pt.Click("Delete account permanently"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("The email does not match the target account.") {
		t.Fatalf("delete email mismatch error missing: %q", pt.Texts())
	}
	a.acctDeleteEmail.Set(targetEmail)
	a.acctCurrentPw.Set("wrong-master-pass-123")
	pt.Frame()
	if err := pt.Click("Delete account permanently"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool { return !a.accountBusy.Peek() && pt.HasText("The current master password is incorrect.") })
	if len(srv.requestsFor("/api/accounts")) != 0 {
		t.Fatal("server called for wrong current master password")
	}

	// Server refusal (only organization owner) is shown verbatim and keeps local state.
	a.acctCurrentPw.Set(targetPw)
	srv.setDeleteErr(http.StatusBadRequest, "Cannot delete user who is the only organization owner")
	pt.Frame()
	if err := pt.Click("Delete account permanently"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool {
		return !a.accountBusy.Peek() && pt.HasText("Cannot delete user who is the only organization owner")
	})
	if a.slotByID(slTarget.ID) == nil || sessTarget.Locked() {
		t.Fatal("server refusal changed local account state")
	}
	if _, err := os.Stat(filepath.Join(targetDir, "vault-cache.json")); err != nil {
		t.Fatalf("server refusal removed local cache: %v", err)
	}
	if !a.accountDialogOpen.Peek() {
		t.Fatal("dialog closed on server refusal")
	}

	// Server success removes only the target account and switches to the other.
	srv.setDeleteErr(0, "")
	pt.Frame()
	if err := pt.Click("Delete account permanently"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool { return !a.accountBusy.Peek() && a.slotByID(slTarget.ID) == nil })
	if len(a.slots) != 1 || a.slots[0].ID != slOther.ID {
		t.Fatalf("remaining slots = %+v", a.slots)
	}
	if a.activeSlot() != slOther || slOther.Locked.Peek() {
		t.Fatalf("active after delete = %+v", a.activeSlot())
	}
	if _, err := os.Stat(targetDir); !os.IsNotExist(err) {
		t.Fatalf("target account files not removed: %v", err)
	}
	if !sessTarget.Locked() || sessTarget.HasTokens() {
		t.Fatal("deleted session retained keys or tokens")
	}
	if _, ok := readPersistedAccount(t, dir, slTarget.ID); ok {
		t.Fatal("deleted account still in state.json")
	}
	if _, ok := readPersistedAccount(t, dir, slOther.ID); !ok {
		t.Fatal("other account missing from state.json after target deletion")
	}
	if a.accountDialogOpen.Peek() {
		t.Fatal("delete dialog still open after success")
	}

	// Deleting the last account returns to the login screen.
	a.openAccountDetail(slOther.ID)
	pt.Frame()
	if err := pt.Click("Delete account…"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if err := pt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	a.acctCurrentPw.Set(otherPw)
	a.acctDeleteEmail.Set(otherEmail)
	pt.Frame()
	if err := pt.Click("Delete account permanently"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool { return !a.accountBusy.Peek() && len(a.slots) == 0 })
	if a.screen.Peek() != screenLogin || a.locked.Peek() {
		t.Fatalf("last account deletion did not return to login: screen=%v locked=%v", a.screen.Peek(), a.locked.Peek())
	}
}

func TestAccountDeleteNetworkAmbiguityKeepsLocalState(t *testing.T) {
	srv := newAppAccountServer(t)
	dir := t.TempDir()
	const (
		email = "net@example.com"
		pw    = "network-master-pass-1"
	)
	a := newApp()
	a.online = true
	a.store = newPersistStore(dir)
	sess := accountTestSession(t, srv.url(), email, pw, "user-net")
	sl := a.registerSlot(account{Name: "Net", Email: email, Server: srv.url()}, sess, vault.Vault{}, false)
	a.screen.Set(screenVault)
	a.locked.Set(false)
	a.persistSlotSession(sl)
	// Make the server unreachable so the delete outcome is ambiguous.
	srv.srv.Close()

	a.openAccountDetail(sl.ID)
	pt := ui.NewTester(a.prefsView, 720, 1100)
	pt.Frame()
	if err := pt.Click("Delete account…"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if err := pt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	a.acctCurrentPw.Set(pw)
	a.acctDeleteEmail.Set(email)
	pt.Frame()
	if err := pt.Click("Delete account permanently"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool {
		return !a.accountBusy.Peek() && pt.HasText("If the account may have been deleted, sign in again to confirm.")
	})
	if a.slotByID(sl.ID) == nil || sl.Locked.Peek() {
		t.Fatal("ambiguous network delete removed or locked local state")
	}
	if _, ok := readPersistedAccount(t, dir, sl.ID); !ok {
		t.Fatal("ambiguous network delete removed persisted account")
	}
}

func TestAccountManagementPersistenceFailureSignsOut(t *testing.T) {
	srv := newAppAccountServer(t)
	dir := t.TempDir()
	const (
		email = "persist@example.com"
		oldPw = "persist-old-master-1"
		newPw = "persist-new-master-2"
	)
	seedPersistedOffline(t, dir, srv.url(), email, oldPw, "hint", true)
	a := newTestPINApp(dir)
	a.online = true
	if !a.restorePersisted() {
		t.Fatal("restorePersisted failed")
	}
	sl := a.slots[0]
	if !a.unlockSlot(sl, oldPw) {
		t.Fatal("unlockSlot failed")
	}
	// Make local persistence fail after the server accepts the change.
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	a.openAccountDialog(acctDialogPassword, sl)
	pt := ui.NewTester(a.prefsView, 720, 1100)
	pt.Frame()
	a.acctCurrentPw.Set(oldPw)
	a.acctNewPw.Set(newPw)
	a.acctConfirmPw.Set(newPw)
	pt.Frame()
	if err := pt.Click("Update master password"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool { return !a.accountBusy.Peek() && len(a.slots) == 0 })
	if a.screen.Peek() != screenLogin || a.savedEmail != email || a.server != srv.url() {
		t.Fatalf("persist failure did not return to login prefilled: screen=%v email=%q server=%q", a.screen.Peek(), a.savedEmail, a.server)
	}
	if !strings.Contains(a.authErr.Peek(), "saving it on this device failed") {
		t.Fatalf("persist failure login error = %q", a.authErr.Peek())
	}
	if !sessLocked(sl) {
		t.Fatal("persist failure did not discard the affected session's keys")
	}
	if a.accountDialogOpen.Peek() || a.acctNewPw.Peek() != "" {
		t.Fatalf("persist failure left dialog open or input populated: open=%v new=%q", a.accountDialogOpen.Peek(), a.acctNewPw.Peek())
	}
}

func sessLocked(sl *accountSlot) bool {
	return sl == nil || sl.Session == nil || sl.Session.Locked()
}

func TestAccountEmailChangeCleanupFailureStillSignsOut(t *testing.T) {
	srv := newAppAccountServer(t)
	dir := t.TempDir()
	const (
		email    = "cleanup@example.com"
		newEmail = "cleanup-new@example.com"
		pw       = "cleanup-master-pass-1"
	)
	seedPersistedOffline(t, dir, srv.url(), email, pw, "hint", true)
	a := newTestPINApp(dir)
	a.online = true
	if !a.restorePersisted() {
		t.Fatal("restorePersisted failed")
	}
	sl := a.slots[0]
	if !a.unlockSlot(sl, pw) {
		t.Fatal("unlockSlot failed")
	}
	sess := sl.Session
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	if !a.openAccountDialog(acctDialogEmail, sl) {
		t.Fatal("openAccountDialog failed")
	}
	a.acctCurrentPw.Set(pw)
	a.acctNewEmail.Set(newEmail)
	a.acctConfirmEmail.Set(newEmail)
	a.submitAccountEmailCode()
	waitUntil(t, func() bool { return !a.accountBusy.Peek() && a.accountEmailStep.Peek() == 1 })
	a.acctEmailCode.Set("123456")
	a.submitAccountEmailVerify()
	waitUntil(t, func() bool { return !a.accountBusy.Peek() && len(a.slots) == 0 })

	if !sess.Locked() || sess.HasTokens() {
		t.Fatal("cleanup failure left target session keys or tokens usable")
	}
	if a.screen.Peek() != screenLogin || a.savedEmail != newEmail || a.server != srv.url() {
		t.Fatalf("cleanup failure state: screen=%v savedEmail=%q server=%q", a.screen.Peek(), a.savedEmail, a.server)
	}
	if a.accountDialogOpen.Peek() {
		t.Fatal("dialog left open after email change with cleanup failure")
	}
}

func TestAccountDeleteNetworkHintSurvivesDialogClosedInFlight(t *testing.T) {
	srv := newAppAccountServer(t)
	dir := t.TempDir()
	const (
		email = "inflight@example.com"
		pw    = "inflight-master-pass-1"
	)
	a := newApp()
	a.online = true
	a.store = newPersistStore(dir)
	sess := accountTestSession(t, srv.url(), email, pw, "user-inflight")
	sl := a.registerSlot(account{Name: "Inflight", Email: email, Server: srv.url()}, sess, vault.Vault{}, false)
	a.screen.Set(screenVault)
	a.locked.Set(false)
	a.persistSlotSession(sl)

	a.openAccountDetail(sl.ID)
	pt := ui.NewTester(a.prefsView, 720, 1100)
	pt.Frame()
	if err := pt.Click("Delete account…"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if err := pt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	a.acctCurrentPw.Set(pw)
	a.acctDeleteEmail.Set(email)
	pt.Frame()

	gate := make(chan struct{})
	srv.setDeleteGate(gate, true)
	if err := pt.Click("Delete account permanently"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return len(srv.requestsFor("/api/accounts")) == 1 && a.accountBusy.Peek() })
	// Closing the dialog while the request is in flight clears sensitive
	// input; the result still lands as a notice, including the network hint.
	a.closeAccountDialog()
	if a.accountDialogOpen.Peek() || a.acctCurrentPw.Peek() != "" || a.acctDeleteEmail.Peek() != "" {
		t.Fatalf("in-flight close did not clear dialog state: open=%v pw=%q email=%q", a.accountDialogOpen.Peek(), a.acctCurrentPw.Peek(), a.acctDeleteEmail.Peek())
	}
	close(gate)
	waitUntil(t, func() bool {
		return !a.accountBusy.Peek() &&
			strings.Contains(a.accountNotice.Peek(), "If the account may have been deleted, sign in again to confirm.")
	})
	if a.slotByID(sl.ID) == nil || sl.Session == nil || sl.Session.Locked() {
		t.Fatal("ambiguous network delete after dialog close removed or locked local state")
	}
}

func TestAccountKeyChangeReauthFallbackNotice(t *testing.T) {
	srv := newAppAccountServer(t)
	srv.tokenChallenge = true
	dir := t.TempDir()
	const (
		email = "reauth@example.com"
		oldPw = "reauth-old-master-1"
		newPw = "reauth-new-master-2"
	)
	seedPersistedOffline(t, dir, srv.url(), email, oldPw, "hint", true)
	a := newTestPINApp(dir)
	a.online = true
	if !a.restorePersisted() {
		t.Fatal("restorePersisted failed")
	}
	sl := a.slots[0]
	if !a.unlockSlot(sl, oldPw) {
		t.Fatal("unlockSlot failed")
	}
	a.openAccountDetail(sl.ID)
	pt := ui.NewTester(a.prefsView, 720, 1100)
	pt.Frame()
	if err := pt.Click("Change master password…"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	a.acctCurrentPw.Set(oldPw)
	a.acctNewPw.Set(newPw)
	a.acctConfirmPw.Set(newPw)
	pt.Frame()
	if err := pt.Click("Update master password"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, pt, func() bool { return !a.accountBusy.Peek() && !a.accountDialogOpen.Peek() })
	if !sl.Session.ReauthNeeded() || sl.Session.Locked() {
		t.Fatalf("reauth fallback: needed=%v locked=%v", sl.Session.ReauthNeeded(), sl.Session.Locked())
	}
	if !pt.HasText("Sign in again to resume server sync.") {
		t.Fatalf("reauth fallback notice missing: %q", pt.Texts())
	}
	acc, ok := readPersistedAccount(t, dir, sl.ID)
	if !ok || acc.EncryptedUserKey != sl.Session.EncryptedUserKey {
		t.Fatalf("persisted account after reauth fallback = %+v (ok=%v)", acc, ok)
	}
}
