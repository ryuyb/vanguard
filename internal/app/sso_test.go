package app

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

type appSSOServer struct {
	t   *testing.T
	srv *httptest.Server

	mu sync.Mutex

	ssoEnabled     bool
	requireOrg     bool
	verifiedOrgs   map[string][]bitwarden.SSOOrganization
	validOrgs      map[string]string
	prevalToken    string
	authCode       string
	decryptionMode string // "master_password" or "key_connector"
	kcSecret       []byte

	// Account fixtures
	userID       string
	email        string
	name         string
	password     string
	kdf          crypto.KDFParams
	masterKey    []byte
	userKey      []byte
	wrappedKey   string
	encPrivKey   string
	cipherID     string
	cipherEnc    string
	accessToken  string
	refreshToken string
	expectedChal string
	expectedNce  string
	tokenCalls   int
}

func newAppSSOServer(t *testing.T) *appSSOServer {
	t.Helper()
	email := "sso.user@acme.example"
	password := "sso-master-password-99"
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		t.Fatal(err)
	}
	uk, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	enc, mac := crypto.StretchMasterKey(mk)
	wrapped, err := crypto.EncryptBytes(uk, enc, mac)
	if err != nil {
		t.Fatal(err)
	}
	encPriv, _, err := crypto.NewAccountKeys(uk)
	if err != nil {
		t.Fatal(err)
	}
	cipherName, err := crypto.EncryptString("Enterprise Vault Item", uk[:32], uk[32:])
	if err != nil {
		t.Fatal(err)
	}

	s := &appSSOServer{
		t:              t,
		ssoEnabled:     true,
		requireOrg:     true,
		verifiedOrgs:   map[string][]bitwarden.SSOOrganization{},
		validOrgs:      map[string]string{"acme": "Acme Corp", "beta": "Beta Org"},
		prevalToken:    "app-sso-preval-secret",
		authCode:       "app-sso-authcode-secret",
		decryptionMode: "master_password",
		kcSecret:       bytes.Repeat([]byte{0x5a}, 32),
		userID:         "user-sso-app-1",
		email:          email,
		name:           "Enterprise User",
		password:       password,
		kdf:            kdf,
		masterKey:      mk,
		userKey:        uk,
		wrappedKey:     wrapped,
		encPrivKey:     encPriv,
		cipherID:       "sso-cipher-1",
		cipherEnc:      cipherName,
		refreshToken:   "app-sso-refresh-secret",
	}
	s.srv = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.srv.Close)
	s.accessToken = makeAppTestJWT(map[string]any{
		"sub":   s.userID,
		"email": s.email,
		"name":  s.name,
	})
	return s
}

func makeAppTestJWT(claims map[string]any) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	body, _ := json.Marshal(claims)
	return hdr + "." + base64.RawURLEncoding.EncodeToString(body) + ".sig"
}

func (s *appSSOServer) handle(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/config":
		s.mu.Lock()
		env := map[string]any{
			"api":           s.srv.URL + "/api",
			"identity":      s.srv.URL + "/identity",
			"notifications": s.srv.URL + "/notifications",
			"vault":         s.srv.URL,
		}
		if s.ssoEnabled {
			env["sso"] = s.srv.URL + "/sso"
		}
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"version":     "2026.6.0",
			"server":      map[string]any{"name": "Vaultwarden"},
			"environment": env,
		})

	case r.Method == http.MethodPost && r.URL.Path == "/api/organizations/domain/sso/verified":
		s.mu.Lock()
		enabled := s.ssoEnabled
		s.mu.Unlock()
		if !enabled {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Email string `json:"email"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		orgs := s.verifiedOrgs[strings.ToLower(strings.TrimSpace(body.Email))]
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"data": orgs})

	case r.Method == http.MethodGet && r.URL.Path == "/identity/sso/prevalidate":
		s.mu.Lock()
		enabled := s.ssoEnabled
		reqOrg := s.requireOrg
		valid := s.validOrgs
		tok := s.prevalToken
		s.mu.Unlock()
		if !enabled {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "SSO is not enabled"})
			return
		}
		hint := strings.TrimSpace(r.URL.Query().Get("domainHint"))
		if hint == "" && reqOrg {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Organization identifier is required."})
			return
		}
		name := ""
		if hint != "" {
			var ok bool
			name, ok = valid[strings.ToLower(hint)]
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "Organization SSO configuration not found."})
				return
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"token":            tok,
			"organizationId":   "org-" + strings.ToLower(hint),
			"organizationName": name,
		})

	case r.Method == http.MethodPost && r.URL.Path == "/identity/accounts/prelogin":
		_ = json.NewEncoder(w).Encode(map[string]any{"kdf": s.kdf.Type, "kdfIterations": s.kdf.Iterations})

	case r.Method == http.MethodPost && r.URL.Path == "/identity/connect/token":
		_ = r.ParseForm()
		s.mu.Lock()
		s.tokenCalls++
		chal := s.expectedChal
		nce := s.expectedNce
		mode := s.decryptionMode
		code := s.authCode
		s.mu.Unlock()

		if r.Form.Get("grant_type") == "refresh_token" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  s.accessToken,
				"refresh_token": s.refreshToken,
				"expires_in":    3600,
			})
			return
		}
		if r.Form.Get("code") != code {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
			return
		}
		if chal != "" && crypto.PKCEChallengeS256(r.Form.Get("code_verifier")) != chal {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant", "error_description": "PKCE mismatch"})
			return
		}
		idClaims := map[string]any{
			"sub":   s.userID,
			"email": s.email,
			"name":  s.name,
			"nonce": nce,
		}
		resp := map[string]any{
			"access_token":  s.accessToken,
			"refresh_token": s.refreshToken,
			"id_token":      makeAppTestJWT(idClaims),
			"expires_in":    3600,
			"PrivateKey":    s.encPrivKey,
			"Kdf":           s.kdf.Type,
			"KdfIterations": s.kdf.Iterations,
		}
		if mode == "key_connector" {
			enc, mac := crypto.StretchMasterKey(s.kcSecret)
			wrapped, _ := crypto.EncryptBytes(s.userKey, enc, mac)
			resp["Key"] = wrapped
			resp["UserDecryptionOptions"] = map[string]any{
				"hasMasterPassword": false,
				"keyConnectorOption": map[string]any{
					"keyConnectorUrl": s.srv.URL + "/kc",
				},
			}
		} else {
			resp["Key"] = s.wrappedKey
			resp["UserDecryptionOptions"] = map[string]any{
				"hasMasterPassword": true,
				"masterPasswordUnlock": map[string]any{
					"kdf": map[string]any{
						"kdfType":    s.kdf.Type,
						"iterations": s.kdf.Iterations,
					},
					"masterKeyEncryptedUserKey": s.wrappedKey,
					"salt":                      s.email,
				},
			}
		}
		_ = json.NewEncoder(w).Encode(resp)

	case r.Method == http.MethodGet && r.URL.Path == "/kc/user-keys":
		if r.Header.Get("Authorization") != "Bearer "+s.accessToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"key": base64.StdEncoding.EncodeToString(s.kcSecret),
		})

	case r.Method == http.MethodGet && r.URL.Path == "/api/sync":
		if r.Header.Get("Authorization") != "Bearer "+s.accessToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"profile": map[string]any{
				"id":         s.userID,
				"name":       s.name,
				"email":      s.email,
				"key":        s.wrappedKey,
				"privateKey": s.encPrivKey,
			},
			"folders": []any{},
			"ciphers": []any{
				map[string]any{"id": s.cipherID, "type": 2, "name": s.cipherEnc},
			},
		})

	case (r.Method == http.MethodPut || r.Method == http.MethodPost) && strings.HasPrefix(r.URL.Path, "/api/devices/identifier/") && strings.HasSuffix(r.URL.Path, "/clear-token"):
		w.WriteHeader(http.StatusOK)

	default:
		http.NotFound(w, r)
	}
}

func waitUntilUI(t *testing.T, tt *ui.Tester, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		drainPosted()
		if tt != nil {
			tt.Frame()
		}
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("condition not met before timeout")
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func waitUntilApp(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	waitUntilUI(t, nil, timeout, cond)
}

func TestSSODesktopLoginSelectOrgUnlockSyncAndRestart(t *testing.T) {
	srv := newAppSSOServer(t)
	srv.verifiedOrgs[srv.email] = []bitwarden.SSOOrganization{
		{ID: "org-1", Identifier: "acme", Name: "Acme Corp", Provider: "oidc", VerifiedDomain: true},
		{ID: "org-2", Identifier: "beta", Name: "Beta Org", Provider: "oidc", VerifiedDomain: true},
	}

	var logBuf bytes.Buffer
	origLog := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origLog)

	dir := t.TempDir()
	a := newApp()
	a.online = true
	a.store = newPersistStore(dir)
	a.server = srv.srv.URL
	a.savedEmail = srv.email

	var openedURL string
	a.openURLErrFn = func(raw string) error {
		openedURL = raw
		return nil
	}

	tt := ui.NewTester(a.view, 1080, 720)
	if !tt.HasText(locales.SsoLoginButton()) {
		t.Fatalf("missing SSO button on login screen: %q", tt.Texts())
	}
	if err := tt.Click(locales.SsoLoginButton()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// Wait for discovery to list selectable organizations.
	waitUntilUI(t, tt, 3*time.Second, func() bool {
		p := a.sso.Peek()
		return p != nil && p.Phase == ssoPhaseConfigure
	})
	tt.Frame()
	if !tt.HasText("Acme Corp") || !tt.HasText("Beta Org") {
		t.Fatalf("discovered orgs not shown: %q", tt.Texts())
	}

	// Select Beta Org then Acme Corp interactively.
	if err := tt.Click("Beta Org"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sso.Peek().OrgIdentifier != "beta" {
		t.Fatalf("selected org = %q, want beta", a.sso.Peek().OrgIdentifier)
	}
	if err := tt.Click("Acme Corp"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.sso.Peek().OrgIdentifier != "acme" {
		t.Fatalf("selected org = %q, want acme", a.sso.Peek().OrgIdentifier)
	}

	// Click "Continue in browser".
	if err := tt.Click(locales.SsoContinueBrowser()); err != nil {
		t.Fatal(err)
	}
	waitUntilUI(t, tt, 3*time.Second, func() bool {
		return openedURL != ""
	})
	tt.Frame()

	authU, err := url.Parse(openedURL)
	if err != nil {
		t.Fatalf("parse openedURL: %v", err)
	}
	q := authU.Query()
	state := q.Get("state")
	nonce := q.Get("nonce")
	redirectURI := q.Get("redirect_uri")
	if q.Get("code_challenge_method") != "S256" || q.Get("client_secret") != "" {
		t.Fatalf("invalid browser auth URL params")
	}
	srv.mu.Lock()
	srv.expectedChal = q.Get("code_challenge")
	srv.expectedNce = nonce
	srv.mu.Unlock()

	// Complete loopback browser callback.
	cbURL := redirectURI + "?code=" + url.QueryEscape(srv.authCode) + "&state=" + url.QueryEscape(state)
	resp, err := http.Get(cbURL)
	if err != nil {
		t.Fatalf("callback GET: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("callback status = %d, want 200", resp.StatusCode)
	}

	// Wait for post-SSO unlock step (master password required locally).
	waitUntilUI(t, tt, 3*time.Second, func() bool {
		p := a.sso.Peek()
		return p != nil && p.Phase == ssoPhaseUnlock
	})
	tt.Frame()
	if !tt.HasText(locales.SsoUnlockBadge()) {
		t.Fatalf("missing post-SSO unlock badge: %q", tt.Texts())
	}

	// Before unlocking, NO session or partial token may be persisted on disk.
	if _, err := os.Stat(a.store.statePath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state.json must not exist before vault unlock, err=%v", err)
	}

	// Wrong master password stays on unlock screen.
	var unlockErrMsg string
	a.submitSSOUnlock("wrong-master-password", func(msg string) { unlockErrMsg = msg })
	waitUntilUI(t, tt, 3*time.Second, func() bool { return unlockErrMsg != "" })
	if len(a.slots) != 0 {
		t.Fatal("wrong password created a session")
	}

	// Correct master password unlocks, syncs, and opens vault.
	a.submitSSOUnlock(srv.password, func(msg string) { t.Errorf("unexpected unlock error: %s", msg) })
	waitUntilUI(t, tt, 3*time.Second, func() bool {
		return a.screen.Peek() == screenVault && !a.locked.Peek() && len(a.slots) == 1
	})
	tt.Frame()

	if got := a.vault.Peek().ByID(srv.cipherID); got.Name != "Enterprise Vault Item" {
		t.Fatalf("synced vault item = %+v, want Enterprise Vault Item", got)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked UI reads: %v", u)
	}

	// Check state.json contains no plaintext secrets/tokens.
	rawState, err := os.ReadFile(a.store.statePath())
	if err != nil {
		t.Fatalf("read state.json: %v", err)
	}
	for _, secret := range []string{srv.password, srv.accessToken, srv.refreshToken, srv.authCode, srv.prevalToken} {
		if strings.Contains(string(rawState), secret) {
			t.Fatalf("plaintext secret %q found in state.json", secret)
		}
	}

	// Restart: fresh app must restore LOCKED and require master password.
	a2 := newApp()
	a2.online = true
	a2.store = newPersistStore(dir)
	if !a2.restorePersisted() {
		t.Fatal("restorePersisted returned false after SSO login")
	}
	if !a2.locked.Peek() || a2.session == nil || !a2.session.Locked() {
		t.Fatal("restored SSO session must start locked after restart")
	}
	if a2.session.AuthMethod != "sso" || a2.session.SSOOrgIdentifier != "acme" {
		t.Fatalf("restored SSO metadata = (%q, %q)", a2.session.AuthMethod, a2.session.SSOOrgIdentifier)
	}
	if a2.unlock("wrong-pass") {
		t.Fatal("wrong password unlocked restored SSO session")
	}
	if !a2.unlock(srv.password) {
		t.Fatal("correct password failed to unlock restored SSO session")
	}
	if got := a2.vault.Peek().ByID(srv.cipherID); got.Name != "Enterprise Vault Item" {
		t.Fatalf("offline cache after restart = %+v", got)
	}

	// Lock drops keys & plaintext tokens; sign-out clears account files.
	a2.lock()
	if !a2.locked.Peek() || !a2.session.Locked() || a2.session.Token() != "" {
		t.Fatal("lock did not drop keys and tokens")
	}
	a2.signOut()
	if len(a2.slots) != 0 || a2.session != nil || a2.screen.Peek() != screenLogin {
		t.Fatal("signOut did not clean up SSO session")
	}
	if _, err := os.Stat(a2.store.vaultCachePath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("vault-cache.json remained after signOut: %v", err)
	}

	// Verify no secrets leaked to logs.
	logs := logBuf.String()
	for _, secret := range []string{srv.authCode, srv.prevalToken, srv.accessToken, srv.refreshToken, state, nonce, srv.password} {
		if strings.Contains(logs, secret) {
			t.Fatalf("secret %q leaked to logs", secret)
		}
	}
}

func TestSSOCancelInvalidCallbackTimeoutBrowserUnavailableAndUnsupported(t *testing.T) {
	t.Run("cancel_during_wait_and_cancel_during_unlock_leave_zero_state", func(t *testing.T) {
		srv := newAppSSOServer(t)
		dir := t.TempDir()
		a := newApp()
		a.online = true
		a.store = newPersistStore(dir)

		var openedURL string
		a.openURLErrFn = func(raw string) error { openedURL = raw; return nil }

		a.beginSSO(srv.email, srv.srv.URL)
		waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseConfigure })

		// Cancel while waiting for browser callback.
		a.startSSOBrowserFlow("acme")
		waitUntilApp(t, 3*time.Second, func() bool { return openedURL != "" })
		a.cancelSSO()
		if a.sso.Peek() != nil || len(a.slots) != 0 {
			t.Fatal("cancel during wait left state behind")
		}
		if _, err := os.Stat(a.store.statePath()); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("state.json created after cancelled SSO wait")
		}

		// Cancel on post-SSO unlock screen after browser callback succeeded.
		openedURL = ""
		a.beginSSO(srv.email, srv.srv.URL)
		waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseConfigure })
		a.startSSOBrowserFlow("acme")
		waitUntilApp(t, 3*time.Second, func() bool { return openedURL != "" })
		authU, _ := url.Parse(openedURL)
		q := authU.Query()
		srv.mu.Lock()
		srv.expectedChal = q.Get("code_challenge")
		srv.expectedNce = q.Get("nonce")
		srv.mu.Unlock()
		resp, err := http.Get(q.Get("redirect_uri") + "?code=" + srv.authCode + "&state=" + q.Get("state"))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()

		waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseUnlock })
		a.cancelSSO()
		if a.sso.Peek() != nil || len(a.slots) != 0 || a.session != nil {
			t.Fatal("cancel on unlock screen created session")
		}
		if _, err := os.Stat(a.store.statePath()); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("state.json created after cancelling post-SSO unlock")
		}
	})

	t.Run("browser_unavailable_timeout_invalid_state_and_bad_org", func(t *testing.T) {
		srv := newAppSSOServer(t)
		dir := t.TempDir()
		a := newApp()
		a.online = true
		a.store = newPersistStore(dir)

		// Browser unavailable.
		a.openURLErrFn = func(string) error { return errors.New("no browser installed") }
		a.beginSSO(srv.email, srv.srv.URL)
		waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseConfigure })
		a.startSSOBrowserFlow("acme")
		waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseError })
		if a.sso.Peek().ErrorMsg != locales.SsoErrBrowserUnavailable() {
			t.Fatalf("error = %q, want browser unavailable", a.sso.Peek().ErrorMsg)
		}

		// Bad organization identifier.
		a.openURLErrFn = func(string) error { return nil }
		a.beginSSO(srv.email, srv.srv.URL)
		waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseConfigure })
		a.startSSOBrowserFlow("unknown-org")
		waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseError })
		if a.sso.Peek().ErrorMsg != locales.SsoErrOrgMisconfigured() {
			t.Fatalf("error = %q, want org misconfigured", a.sso.Peek().ErrorMsg)
		}

		// Short timeout.
		a.ssoTimeout = 80 * time.Millisecond
		a.beginSSO(srv.email, srv.srv.URL)
		waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseConfigure })
		a.startSSOBrowserFlow("acme")
		waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseError })
		if a.sso.Peek().ErrorMsg != locales.SsoErrTimeout() {
			t.Fatalf("error = %q, want timeout", a.sso.Peek().ErrorMsg)
		}

		// Invalid state on callback.
		a.ssoTimeout = 5 * time.Second
		var openedURL string
		a.openURLErrFn = func(raw string) error { openedURL = raw; return nil }
		a.beginSSO(srv.email, srv.srv.URL)
		waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseConfigure })
		a.startSSOBrowserFlow("acme")
		waitUntilApp(t, 3*time.Second, func() bool { return openedURL != "" })
		authU, _ := url.Parse(openedURL)
		resp, err := http.Get(authU.Query().Get("redirect_uri") + "?code=abc&state=forged")
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseError })
		if a.sso.Peek().ErrorMsg != locales.SsoErrInvalidCallback() {
			t.Fatalf("error = %q, want invalid callback", a.sso.Peek().ErrorMsg)
		}
		if srv.tokenCalls != 0 || len(a.slots) != 0 {
			t.Fatalf("invalid callback leaked state: tokenCalls=%d slots=%d", srv.tokenCalls, len(a.slots))
		}
	})

	t.Run("unsupported_server", func(t *testing.T) {
		srv := newAppSSOServer(t)
		srv.ssoEnabled = false
		a := newApp()
		a.online = true
		a.beginSSO(srv.email, srv.srv.URL)
		waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseUnsupported })
		if a.sso.Peek().ErrorMsg != locales.SsoErrUnsupported() {
			t.Fatalf("unsupported msg = %q", a.sso.Peek().ErrorMsg)
		}
	})
}

func TestSSOMultiAccountIsolationAndKeyConnectorRestart(t *testing.T) {
	// Account 1: standard password account on device-trust server.
	pwSrv := newAppDeviceTrustServer(t)
	acc1 := pwSrv.seedAccount("user-pw-1", "Personal User", "personal@example.com", "personal-pass-1")

	// Account 2: enterprise Key Connector SSO account on separate server.
	ssoSrv := newAppSSOServer(t)
	ssoSrv.decryptionMode = "key_connector"

	dir := t.TempDir()
	a := newApp()
	a.online = true
	a.store = newPersistStore(dir)

	// Sign in Account 1 with password.
	a.remoteSignIn(acc1.email, acc1.password, pwSrv.srv.URL)
	waitUntilApp(t, 3*time.Second, func() bool {
		return a.screen.Peek() == screenVault && len(a.slots) == 1
	})
	slot1 := a.slots[0]
	slot1Token := slot1.Session.Token()

	// Open Add Account and run a CANCELLED SSO flow — Account 1 must be completely untouched.
	a.openAddAccountDialog()
	var openedURL string
	a.openURLErrFn = func(raw string) error { openedURL = raw; return nil }
	a.beginSSO(ssoSrv.email, ssoSrv.srv.URL)
	waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseConfigure })
	a.startSSOBrowserFlow("acme")
	waitUntilApp(t, 3*time.Second, func() bool { return openedURL != "" })
	a.cancelSSO()
	if len(a.slots) != 1 || slot1.Locked.Peek() || slot1.Session.Token() != slot1Token {
		t.Fatal("cancelled SSO affected existing account 1")
	}

	// Now complete Account 2 via Key Connector SSO.
	openedURL = ""
	a.beginSSO(ssoSrv.email, ssoSrv.srv.URL)
	waitUntilApp(t, 3*time.Second, func() bool { return a.sso.Peek() != nil && a.sso.Peek().Phase == ssoPhaseConfigure })
	a.startSSOBrowserFlow("acme")
	waitUntilApp(t, 3*time.Second, func() bool { return openedURL != "" })

	authU, _ := url.Parse(openedURL)
	q := authU.Query()
	ssoSrv.mu.Lock()
	ssoSrv.expectedChal = q.Get("code_challenge")
	ssoSrv.expectedNce = q.Get("nonce")
	ssoSrv.mu.Unlock()
	resp, err := http.Get(q.Get("redirect_uri") + "?code=" + ssoSrv.authCode + "&state=" + q.Get("state"))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()

	waitUntilApp(t, 3*time.Second, func() bool {
		return len(a.slots) == 2 && a.sso.Peek() == nil
	})

	// Account 1 must remain unlocked & untouched; Account 2 is unlocked & decrypted.
	if slot1.Locked.Peek() || slot1.Session.Token() != slot1Token {
		t.Fatal("Account 2 SSO login altered Account 1")
	}
	slot2 := a.slots[1]
	if slot2.Session.AuthMethod != "sso" || !slot2.Session.NoMasterPassword {
		t.Fatalf("slot2 metadata = (method=%q, noMP=%v)", slot2.Session.AuthMethod, slot2.Session.NoMasterPassword)
	}
	if slot2.Vault.Peek().ByID(ssoSrv.cipherID).Name != "Enterprise Vault Item" {
		t.Fatalf("slot2 vault missing decrypted SSO item")
	}

	// Account switching works seamlessly.
	a.switchAccount(slot1.ID)
	if a.activeSlot() != slot1 {
		t.Fatal("failed to switch back to Account 1")
	}
	a.switchAccount(slot2.ID)
	if a.activeSlot() != slot2 {
		t.Fatal("failed to switch to Account 2")
	}

	// Restart: both accounts restore LOCKED; Account 2 (NoMasterPassword) shows SSO re-auth instead of bypassing.
	a2 := newApp()
	a2.online = true
	a2.store = newPersistStore(dir)
	if !a2.restorePersisted() {
		t.Fatal("restorePersisted failed for multi-account state")
	}
	if len(a2.slots) != 2 {
		t.Fatalf("restored slots = %d, want 2", len(a2.slots))
	}
	for _, sl := range a2.slots {
		if !sl.Locked.Peek() || !sl.Session.Locked() {
			t.Fatalf("slot %s restored unlocked after restart", sl.Account.Email)
		}
	}
	// Focus Account 2 (active slot) and render lockedView: must show SSO re-auth button, not bypass.
	tt2 := ui.NewTester(a2.view, 1080, 720)
	if !tt2.HasText(locales.SsoLockedReauthButton()) {
		t.Fatalf("locked NoMasterPassword SSO account missing SSO re-auth button: %q", tt2.Texts())
	}

	// Sign out Account 2 only — Account 1 must stay persisted and untouched.
	a2.signOutSlot(a2.slots[1])
	if len(a2.slots) != 1 || a2.slots[0].Account.Email != acc1.email {
		t.Fatalf("signing out Account 2 disturbed Account 1: %+v", a2.slots)
	}
}
