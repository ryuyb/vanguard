package bitwarden

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"vanguard/internal/crypto"
)

type fakeSSOServer struct {
	t   *testing.T
	srv *httptest.Server

	mu sync.Mutex

	apiVersion       string
	ssoEnabled       bool
	ssoEndpoint      string
	featureStates    map[string]bool
	verifiedOrgs     map[string][]SSOOrganization // email -> orgs
	requireOrgHint   bool
	validOrgs        map[string]string // identifier -> org name
	authorizeURL     string            // optional override from prevalidate
	prevalidateToken string

	// Token exchange controls
	expectedAuthCode   string
	expectedChallenge  string
	expectedRedirect   string
	expectedNonce      string
	issueIDToken       bool
	overrideIDNonce    string // if set, forces bad nonce in id_token
	idTokenOmitNonce   bool
	requireTwoFactor   bool
	expected2FACode    string
	requireNewDevice   bool
	expectedNewDevOTP  string
	decryptionMode     string // "master_password", "key_connector", "trusted_device", "device_approval"
	keyConnectorURL    string
	keyConnectorSecret []byte // 32-byte master key served by key connector
	deviceKey          []byte // 64-byte local device key for TDE test

	// Account crypto fixtures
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

	// Observed wire telemetry
	tokenCalls       int
	sawClientSecret  bool
	lastCodeVerifier string
	lastGrantType    string
}

func newFakeSSOServer(t *testing.T) *fakeSSOServer {
	t.Helper()
	email := "ada@acme.example"
	password := "enterprise-master-pass-42"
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
	cipherName, err := crypto.EncryptString("Enterprise Secret", uk[:32], uk[32:])
	if err != nil {
		t.Fatal(err)
	}

	s := &fakeSSOServer{
		t:                t,
		apiVersion:       "2026.6.0",
		ssoEnabled:       true,
		verifiedOrgs:     map[string][]SSOOrganization{},
		validOrgs:        map[string]string{"acme": "Acme Corp"},
		prevalidateToken: "preval-token-secret-xyz",
		expectedAuthCode: "auth-code-secret-12345",
		issueIDToken:     true,
		decryptionMode:   "master_password",
		userID:           "user-sso-001",
		email:            email,
		name:             "Ada Lovelace",
		password:         password,
		kdf:              kdf,
		masterKey:        mk,
		userKey:          uk,
		wrappedKey:       wrapped,
		encPrivKey:       encPriv,
		cipherID:         "cipher-sso-1",
		cipherEnc:        cipherName,
		refreshToken:     "refresh-token-secret-999",
	}
	s.srv = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.srv.Close)
	s.ssoEndpoint = s.srv.URL + "/sso"
	s.accessToken = makeTestJWT(map[string]any{
		"sub":   s.userID,
		"email": s.email,
		"name":  s.name,
	})
	return s
}

func makeTestJWT(claims map[string]any) string {
	hdr := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	body, _ := json.Marshal(claims)
	return hdr + "." + base64.RawURLEncoding.EncodeToString(body) + ".signature"
}

func (s *fakeSSOServer) handle(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/config":
		s.mu.Lock()
		env := map[string]any{
			"api":           s.srv.URL + "/api",
			"identity":      s.srv.URL + "/identity",
			"notifications": s.srv.URL + "/notifications",
			"vault":         s.srv.URL,
		}
		if s.ssoEnabled && s.ssoEndpoint != "" {
			env["sso"] = s.ssoEndpoint
		}
		cfg := map[string]any{
			"version":       s.apiVersion,
			"featureStates": s.featureStates,
			"server":        map[string]any{"name": "Vaultwarden"},
			"environment":   env,
		}
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(cfg)

	case (r.Method == http.MethodPost || r.Method == http.MethodGet) && r.URL.Path == "/api/organizations/domain/sso/verified":
		s.mu.Lock()
		enabled := s.ssoEnabled
		s.mu.Unlock()
		if !enabled {
			http.NotFound(w, r)
			return
		}
		var email string
		if r.Method == http.MethodPost {
			var body struct {
				Email string `json:"email"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			email = NormalizeEmail(body.Email)
		} else {
			email = NormalizeEmail(r.URL.Query().Get("email"))
		}
		s.mu.Lock()
		orgs := s.verifiedOrgs[email]
		s.mu.Unlock()
		if len(orgs) == 0 {
			_ = json.NewEncoder(w).Encode(map[string]any{"ssoAvailable": false})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": orgs})

	case (r.Method == http.MethodGet || r.Method == http.MethodPost) && r.URL.Path == "/identity/sso/prevalidate":
		s.mu.Lock()
		enabled := s.ssoEnabled
		requireOrg := s.requireOrgHint
		validOrgs := s.validOrgs
		tok := s.prevalidateToken
		authURL := s.authorizeURL
		s.mu.Unlock()

		if !enabled {
			w.WriteHeader(http.StatusNotFound)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "SSO is not enabled"})
			return
		}
		hint := strings.TrimSpace(r.URL.Query().Get("domainHint"))
		if r.Method == http.MethodPost && hint == "" {
			var body struct {
				DomainHint string `json:"domainHint"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			hint = strings.TrimSpace(body.DomainHint)
		}
		if hint == "" && requireOrg {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"message": "Organization identifier (domainHint) is required."})
			return
		}
		orgName := ""
		if hint != "" {
			var ok bool
			orgName, ok = validOrgs[strings.ToLower(hint)]
			if !ok {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "Organization SSO configuration not found."})
				return
			}
		}
		resp := map[string]any{
			"token":            tok,
			"organizationId":   "org-" + strings.ToLower(hint),
			"organizationName": orgName,
		}
		if authURL != "" {
			resp["authorizeUrl"] = authURL
		}
		_ = json.NewEncoder(w).Encode(resp)

	case r.Method == http.MethodPost && r.URL.Path == "/identity/accounts/prelogin":
		s.mu.Lock()
		kdf := s.kdf
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"kdf":           kdf.Type,
			"kdfIterations": kdf.Iterations,
		})

	case r.Method == http.MethodPost && r.URL.Path == "/identity/connect/token":
		if err := r.ParseForm(); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.tokenCalls++
		if r.Form.Get("client_secret") != "" {
			s.sawClientSecret = true
		}
		grant := r.Form.Get("grant_type")
		s.lastGrantType = grant
		s.lastCodeVerifier = r.Form.Get("code_verifier")
		s.mu.Unlock()

		if grant == "refresh_token" {
			s.mu.Lock()
			wantRef := s.refreshToken
			access := s.accessToken
			s.mu.Unlock()
			if r.Form.Get("refresh_token") != wantRef {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  access,
				"refresh_token": wantRef,
				"expires_in":    3600,
				"token_type":    "Bearer",
			})
			return
		}

		if grant != "authorization_code" {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "unsupported_grant_type"})
			return
		}

		s.mu.Lock()
		wantCode := s.expectedAuthCode
		wantChallenge := s.expectedChallenge
		wantRedirect := s.expectedRedirect
		wantNonce := s.expectedNonce
		issueID := s.issueIDToken
		badNonce := s.overrideIDNonce
		omitNonce := s.idTokenOmitNonce
		req2FA := s.requireTwoFactor
		want2FA := s.expected2FACode
		reqND := s.requireNewDevice
		wantND := s.expectedNewDevOTP
		mode := s.decryptionMode
		kcURL := s.keyConnectorURL
		devKey := s.deviceKey
		s.mu.Unlock()

		if r.Form.Get("code") != wantCode {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant", "error_description": "invalid authorization code"})
			return
		}
		if wantRedirect != "" && r.Form.Get("redirect_uri") != wantRedirect {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant", "error_description": "redirect_uri mismatch"})
			return
		}
		if wantChallenge != "" && crypto.PKCEChallengeS256(r.Form.Get("code_verifier")) != wantChallenge {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant", "error_description": "PKCE verification failed"})
			return
		}
		if reqND && r.Form.Get("newDeviceOtp") != wantND {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":             "device_error",
				"error_description": "New device verification required",
			})
			return
		}
		if req2FA && r.Form.Get("twoFactorToken") != want2FA {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":              "invalid_grant",
				"TwoFactorProviders": []string{"0"},
			})
			return
		}

		resp := map[string]any{
			"access_token":  s.accessToken,
			"refresh_token": s.refreshToken,
			"expires_in":    3600,
			"token_type":    "Bearer",
			"PrivateKey":    s.encPrivKey,
			"Kdf":           s.kdf.Type,
			"KdfIterations": s.kdf.Iterations,
		}
		if issueID {
			claims := map[string]any{
				"sub":   s.userID,
				"email": s.email,
				"name":  s.name,
			}
			if !omitNonce {
				if badNonce != "" {
					claims["nonce"] = badNonce
				} else if wantNonce != "" {
					claims["nonce"] = wantNonce
				}
			}
			resp["id_token"] = makeTestJWT(claims)
		}

		switch mode {
		case "key_connector":
			enc, mac := crypto.StretchMasterKey(s.keyConnectorSecret)
			wrapped, err := crypto.EncryptBytes(s.userKey, enc, mac)
			if err != nil {
				s.t.Fatal(err)
			}
			resp["Key"] = wrapped
			resp["UserDecryptionOptions"] = map[string]any{
				"hasMasterPassword": false,
				"keyConnectorOption": map[string]any{
					"keyConnectorUrl": kcURL,
				},
			}
		case "trusted_device":
			encDevPriv, spkiB64, err := crypto.NewAccountKeys(devKey)
			if err != nil {
				s.t.Fatal(err)
			}
			pub, _, err := crypto.ParsePublicKeySPKI(spkiB64)
			if err != nil {
				s.t.Fatal(err)
			}
			encDevUserKey, err := crypto.EncryptRSA(s.userKey, pub, crypto.EncTypeRSA2048OAEP1)
			if err != nil {
				s.t.Fatal(err)
			}
			resp["UserDecryptionOptions"] = map[string]any{
				"hasMasterPassword": false,
				"trustedDeviceOption": map[string]any{
					"hasLoginApprovingDevice": true,
					"encryptedPrivateKey":     encDevPriv,
					"encryptedUserKey":        encDevUserKey,
				},
			}
		case "device_approval":
			resp["UserDecryptionOptions"] = map[string]any{
				"hasMasterPassword": false,
				"trustedDeviceOption": map[string]any{
					"hasLoginApprovingDevice": true,
					"hasAdminApproval":        true,
				},
			}
		default:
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
		s.mu.Lock()
		secret := s.keyConnectorSecret
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{
			"key": base64.StdEncoding.EncodeToString(secret),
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
				map[string]any{
					"id":   s.cipherID,
					"type": 2,
					"name": s.cipherEnc,
				},
			},
		})

	default:
		http.NotFound(w, r)
	}
}

func TestDiscoverSSO(t *testing.T) {
	ctx := context.Background()

	t.Run("supported_with_verified_orgs", func(t *testing.T) {
		fs := newFakeSSOServer(t)
		fs.verifiedOrgs["ada@acme.example"] = []SSOOrganization{
			{ID: "org-1", Identifier: "acme", Name: "Acme Corp", Provider: "oidc", VerifiedDomain: true},
		}
		disc, err := DiscoverSSO(ctx, fs.srv.URL, "ada@acme.example", "", TransportOptions{})
		if err != nil {
			t.Fatalf("DiscoverSSO: %v", err)
		}
		if !disc.Supported {
			t.Fatal("expected Supported=true")
		}
		if len(disc.Organizations) != 1 || disc.Organizations[0].Identifier != "acme" || !disc.Organizations[0].VerifiedDomain {
			t.Fatalf("unexpected orgs: %+v", disc.Organizations)
		}
	})

	t.Run("global_vaultwarden_oidc_no_org_required", func(t *testing.T) {
		fs := newFakeSSOServer(t)
		fs.requireOrgHint = false
		disc, err := DiscoverSSO(ctx, fs.srv.URL, "", "", TransportOptions{})
		if err != nil {
			t.Fatalf("DiscoverSSO: %v", err)
		}
		if !disc.Supported || disc.RequiresOrgIdentifier {
			t.Fatalf("got Supported=%v RequiresOrgIdentifier=%v, want true/false", disc.Supported, disc.RequiresOrgIdentifier)
		}
		if len(disc.Organizations) == 0 {
			t.Fatal("expected default server OIDC entry")
		}
	})

	t.Run("org_required_when_prevalidate_demands_hint", func(t *testing.T) {
		fs := newFakeSSOServer(t)
		fs.requireOrgHint = true
		disc, err := DiscoverSSO(ctx, fs.srv.URL, "", "", TransportOptions{})
		if err != nil {
			t.Fatalf("DiscoverSSO: %v", err)
		}
		if !disc.Supported || !disc.RequiresOrgIdentifier {
			t.Fatalf("got Supported=%v RequiresOrgIdentifier=%v, want true/true", disc.Supported, disc.RequiresOrgIdentifier)
		}
	})

	t.Run("unsupported_server", func(t *testing.T) {
		fs := newFakeSSOServer(t)
		fs.ssoEnabled = false
		fs.apiVersion = "2023.9.1"
		disc, err := DiscoverSSO(ctx, fs.srv.URL, "ada@acme.example", "", TransportOptions{})
		if err != nil {
			t.Fatalf("DiscoverSSO: %v", err)
		}
		if disc.Supported {
			t.Fatal("expected Supported=false for disabled/legacy server")
		}
	})

	t.Run("vaultwarden_1_37_5_disabled_synthetic_verified_org", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/config":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"version": "2026.6.0",
					"environment": map[string]any{
						"api":      "http://" + r.Host + "/api",
						"identity": "http://" + r.Host + "/identity",
						"sso":      "",
					},
				})
			case "/api/organizations/domain/sso/verified":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data": []map[string]any{{
						"domainName":             "http://" + r.Host,
						"organizationIdentifier": "00000000-01DC-01DC-01DC-000000000000",
						"organizationName":       "00000000-01DC-01DC-01DC-000000000000",
					}},
				})
			case "/identity/sso/prevalidate":
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"message": "SSO sign-in is not available",
				})
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		disc, err := DiscoverSSO(ctx, srv.URL, "ada@acme.example", "", TransportOptions{})
		if err != nil {
			t.Fatalf("DiscoverSSO: %v", err)
		}
		if disc.Supported || len(disc.Organizations) != 0 {
			t.Fatalf("expected Supported=false and 0 orgs when Vaultwarden reports SSO sign-in is not available, got %+v", disc)
		}
	})
}

func TestSSOFlowMasterPasswordUnlockAndSync(t *testing.T) {
	ctx := context.Background()
	fs := newFakeSSOServer(t)
	fs.requireOrgHint = true

	var logBuf bytes.Buffer
	origOut := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(origOut)

	flow, err := StartSSOFlow(ctx, SSOLoginParams{
		Server:        fs.srv.URL,
		Email:         fs.email,
		OrgIdentifier: "acme",
		Timeout:       10 * time.Second,
	})
	if err != nil {
		t.Fatalf("StartSSOFlow: %v", err)
	}
	defer flow.Close()

	// Inspect authorization URL parameters: PKCE S256, state, nonce, loopback redirect_uri, no client_secret.
	authU, err := url.Parse(flow.AuthURL())
	if err != nil {
		t.Fatalf("parse AuthURL: %v", err)
	}
	q := authU.Query()
	if q.Get("client_id") != "desktop" || q.Get("client_secret") != "" {
		t.Fatalf("bad client params: client_id=%q client_secret=%q", q.Get("client_id"), q.Get("client_secret"))
	}
	if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
		t.Fatalf("missing PKCE S256 challenge")
	}
	state := q.Get("state")
	nonce := q.Get("nonce")
	redirectURI := q.Get("redirect_uri")
	if state == "" || nonce == "" || !strings.HasPrefix(redirectURI, "http://127.0.0.1:") || !strings.HasSuffix(redirectURI, "/sso-callback") {
		t.Fatalf("unexpected auth params: state=%q nonce=%q redirect=%q", state, nonce, redirectURI)
	}
	if q.Get("domain_hint") != "acme" || q.Get("ssoToken") != fs.prevalidateToken {
		t.Fatalf("missing domain_hint or ssoToken")
	}

	fs.mu.Lock()
	fs.expectedChallenge = q.Get("code_challenge")
	fs.expectedRedirect = redirectURI
	fs.expectedNonce = nonce
	fs.mu.Unlock()

	// Simulate unrelated /favicon.ico probe first — must not abort the flow.
	favResp, err := http.Get(strings.TrimSuffix(redirectURI, "/sso-callback") + "/favicon.ico")
	if err != nil {
		t.Fatalf("favicon probe: %v", err)
	}
	_ = favResp.Body.Close()
	if favResp.StatusCode != http.StatusNotFound {
		t.Fatalf("favicon status = %d, want 404", favResp.StatusCode)
	}

	// Simulate browser redirect back to loopback callback.
	cbURL := redirectURI + "?code=" + url.QueryEscape(fs.expectedAuthCode) + "&state=" + url.QueryEscape(state)
	cbResp, err := http.Get(cbURL)
	if err != nil {
		t.Fatalf("loopback callback GET: %v", err)
	}
	_ = cbResp.Body.Close()
	if cbResp.StatusCode != http.StatusOK {
		t.Fatalf("callback status = %d, want 200", cbResp.StatusCode)
	}
	if cbResp.Header.Get("Cache-Control") != "no-store" || cbResp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("missing security headers on loopback response: %v", cbResp.Header)
	}

	code, err := flow.WaitCallback(ctx)
	if err != nil || code != fs.expectedAuthCode {
		t.Fatalf("WaitCallback = (%q, %v), want %q", code, err, fs.expectedAuthCode)
	}

	// Duplicate callback must be rejected without triggering another exchange.
	if _, err := flow.AcceptCallback(cbURL); !errors.Is(err, ErrSSODuplicateCallback) {
		t.Fatalf("duplicate AcceptCallback err = %v, want ErrSSODuplicateCallback", err)
	}

	res, err := flow.ExchangeCode(ctx, code, SSOExchangeOptions{})
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	if fs.sawClientSecret {
		t.Fatal("client_secret must never be sent")
	}
	if res.Method != SSODecryptionMasterPassword || res.PendingUnlock == nil || res.Session != nil {
		t.Fatalf("unexpected SSOResult: %+v", res)
	}

	// Second ExchangeCode replay must be refused.
	if _, err := flow.ExchangeCode(ctx, code, SSOExchangeOptions{}); !errors.Is(err, ErrSSODuplicateCallback) {
		t.Fatalf("replayed ExchangeCode err = %v, want ErrSSODuplicateCallback", err)
	}

	// Wrong master password fails cleanly without burning PendingUnlock.
	if _, err := res.PendingUnlock.UnlockWithMasterPassword(ctx, "wrong-password"); err == nil {
		t.Fatal("expected error for wrong master password")
	}

	// Correct master password unlocks session and decrypts vault.
	sess, err := res.PendingUnlock.UnlockWithMasterPassword(ctx, fs.password)
	if err != nil {
		t.Fatalf("UnlockWithMasterPassword: %v", err)
	}
	defer sess.ForgetSecrets()
	if sess.AuthMethod != "sso" || sess.SSOOrgIdentifier != "acme" || sess.NoMasterPassword {
		t.Fatalf("unexpected session metadata: method=%q org=%q noMP=%v", sess.AuthMethod, sess.SSOOrgIdentifier, sess.NoMasterPassword)
	}
	if sess.SealedTokens() == "" {
		t.Fatal("expected sealed tokens on unlocked SSO session")
	}

	v, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if got := v.ByID(fs.cipherID); got.Name != "Enterprise Secret" {
		t.Fatalf("decrypted cipher = %+v, want Enterprise Secret", got)
	}

	// Refresh token works with existing Session.EnsureToken.
	sess.tokenExpired.Store(true)
	if err := sess.EnsureToken(ctx); err != nil {
		t.Fatalf("EnsureToken refresh: %v", err)
	}

	// Lock & unlock preserves zero-knowledge boundary.
	sess.DropKeys()
	if !sess.Locked() || sess.Token() != "" {
		t.Fatal("DropKeys did not clear keys and plaintext tokens")
	}
	if err := sess.UnlockWith(fs.password); err != nil {
		t.Fatalf("UnlockWith after lock: %v", err)
	}

	// Verify no secrets leaked to logs.
	logs := logBuf.String()
	for _, secret := range []string{fs.expectedAuthCode, fs.prevalidateToken, fs.accessToken, fs.refreshToken, state, nonce, fs.lastCodeVerifier} {
		if secret != "" && strings.Contains(logs, secret) {
			t.Fatalf("secret %q leaked into logs", secret)
		}
	}
}

func TestSSOFlowKeyConnectorAndTrustedDevice(t *testing.T) {
	ctx := context.Background()

	t.Run("key_connector_unlocks_automatically", func(t *testing.T) {
		fs := newFakeSSOServer(t)
		kcKey := bytes.Repeat([]byte{0x42}, 32)
		fs.decryptionMode = "key_connector"
		fs.keyConnectorURL = fs.srv.URL + "/kc"
		fs.keyConnectorSecret = kcKey

		flow, err := StartSSOFlow(ctx, SSOLoginParams{
			Server:        fs.srv.URL,
			Email:         fs.email,
			OrgIdentifier: "acme",
			Timeout:       5 * time.Second,
		})
		if err != nil {
			t.Fatalf("StartSSOFlow: %v", err)
		}
		defer flow.Close()

		authU, _ := url.Parse(flow.AuthURL())
		q := authU.Query()
		fs.expectedChallenge = q.Get("code_challenge")
		fs.expectedRedirect = q.Get("redirect_uri")
		fs.expectedNonce = q.Get("nonce")

		code, err := flow.AcceptCallback(q.Get("redirect_uri") + "?code=" + fs.expectedAuthCode + "&state=" + q.Get("state"))
		if err != nil {
			t.Fatalf("AcceptCallback: %v", err)
		}
		res, err := flow.ExchangeCode(ctx, code, SSOExchangeOptions{})
		if err != nil {
			t.Fatalf("ExchangeCode: %v", err)
		}
		if res.Method != SSODecryptionKeyConnector || res.Session == nil || !res.Session.NoMasterPassword {
			t.Fatalf("unexpected KeyConnector result: %+v", res)
		}
		defer res.Session.ForgetSecrets()
		v, err := res.Session.Sync(ctx)
		if err != nil {
			t.Fatalf("Sync: %v", err)
		}
		if v.ByID(fs.cipherID).Name != "Enterprise Secret" {
			t.Fatalf("failed to decrypt cipher via key connector")
		}
		// Master password unlock must be refused on NoMasterPassword sessions after lock.
		res.Session.DropKeys()
		if err := res.Session.UnlockWith("anything"); err == nil {
			t.Fatal("NoMasterPassword session must not accept master password unlock")
		}
	})

	t.Run("trusted_device_with_key_unlocks_and_without_key_blocks", func(t *testing.T) {
		fs := newFakeSSOServer(t)
		devKey, err := crypto.NewUserKey()
		if err != nil {
			t.Fatal(err)
		}
		fs.decryptionMode = "trusted_device"
		fs.deviceKey = devKey

		// With local device key -> unlocks.
		flow, err := StartSSOFlow(ctx, SSOLoginParams{Server: fs.srv.URL, OrgIdentifier: "acme", Timeout: 5 * time.Second})
		if err != nil {
			t.Fatalf("StartSSOFlow: %v", err)
		}
		defer flow.Close()
		authU, _ := url.Parse(flow.AuthURL())
		q := authU.Query()
		fs.expectedChallenge = q.Get("code_challenge")
		fs.expectedRedirect = q.Get("redirect_uri")
		fs.expectedNonce = q.Get("nonce")
		code, err := flow.AcceptCallback(q.Get("redirect_uri") + "?code=" + fs.expectedAuthCode + "&state=" + q.Get("state"))
		if err != nil {
			t.Fatalf("AcceptCallback: %v", err)
		}
		res, err := flow.ExchangeCode(ctx, code, SSOExchangeOptions{DeviceKey: devKey})
		if err != nil {
			t.Fatalf("ExchangeCode TDE: %v", err)
		}
		if res.Method != SSODecryptionTrustedDevice || res.Session == nil {
			t.Fatalf("unexpected TDE result: %+v", res)
		}
		defer res.Session.ForgetSecrets()
		v, err := res.Session.Sync(ctx)
		if err != nil || v.ByID(fs.cipherID).Name != "Enterprise Secret" {
			t.Fatalf("TDE sync failed: %v", err)
		}

		// Without local device key -> must NOT bypass; returns ErrSSODeviceApprovalRequired.
		flow2, err := StartSSOFlow(ctx, SSOLoginParams{Server: fs.srv.URL, OrgIdentifier: "acme", Timeout: 5 * time.Second})
		if err != nil {
			t.Fatalf("StartSSOFlow 2: %v", err)
		}
		defer flow2.Close()
		authU2, _ := url.Parse(flow2.AuthURL())
		q2 := authU2.Query()
		fs.expectedChallenge = q2.Get("code_challenge")
		fs.expectedRedirect = q2.Get("redirect_uri")
		fs.expectedNonce = q2.Get("nonce")
		code2, err := flow2.AcceptCallback(q2.Get("redirect_uri") + "?code=" + fs.expectedAuthCode + "&state=" + q2.Get("state"))
		if err != nil {
			t.Fatalf("AcceptCallback 2: %v", err)
		}
		if _, err := flow2.ExchangeCode(ctx, code2, SSOExchangeOptions{}); !errors.Is(err, ErrSSODeviceApprovalRequired) {
			t.Fatalf("untrusted device err = %v, want ErrSSODeviceApprovalRequired", err)
		}
	})
}

func TestSSOFlowSecurityStateMachine(t *testing.T) {
	ctx := context.Background()

	t.Run("rejects_non_loopback_bind", func(t *testing.T) {
		fs := newFakeSSOServer(t)
		for _, bad := range []string{"0.0.0.0:0", "[::]:0", "192.0.2.1:8080", "example.com:8080"} {
			if _, err := StartSSOFlow(ctx, SSOLoginParams{
				Server:        fs.srv.URL,
				OrgIdentifier: "acme",
				LoopbackAddr:  bad,
			}); !errors.Is(err, ErrSSOUntrustedURL) {
				t.Errorf("LoopbackAddr %q err = %v, want ErrSSOUntrustedURL", bad, err)
			}
		}
	})

	t.Run("rejects_arbitrary_callback_urls", func(t *testing.T) {
		fs := newFakeSSOServer(t)
		flow, err := StartSSOFlow(ctx, SSOLoginParams{Server: fs.srv.URL, OrgIdentifier: "acme", Timeout: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		defer flow.Close()
		authU, _ := url.Parse(flow.AuthURL())
		state := authU.Query().Get("state")

		badURLs := []string{
			"https://evil.example/sso-callback?code=abc&state=" + state,
			"http://127.0.0.1:1/sso-callback?code=abc&state=" + state,
			"bitwarden://sso-callback?code=abc&state=" + state,
			"http://user:pass@" + strings.TrimPrefix(flow.RedirectURI(), "http://") + "?code=abc&state=" + state,
			strings.TrimSuffix(flow.RedirectURI(), "/sso-callback") + "/wrong?code=abc&state=" + state,
		}
		for _, u := range badURLs {
			if _, err := flow.AcceptCallback(u); !errors.Is(err, ErrSSOUntrustedURL) {
				t.Errorf("AcceptCallback(%q) err = %v, want ErrSSOUntrustedURL", u, err)
			}
		}
	})

	t.Run("rejects_state_mismatch_without_calling_token_endpoint", func(t *testing.T) {
		fs := newFakeSSOServer(t)
		flow, err := StartSSOFlow(ctx, SSOLoginParams{Server: fs.srv.URL, OrgIdentifier: "acme", Timeout: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		defer flow.Close()

		resp, err := http.Get(flow.RedirectURI() + "?code=" + fs.expectedAuthCode + "&state=wrong-state")
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", resp.StatusCode)
		}
		if _, err := flow.WaitCallback(ctx); !errors.Is(err, ErrSSOInvalidState) {
			t.Fatalf("WaitCallback err = %v, want ErrSSOInvalidState", err)
		}
		if fs.tokenCalls != 0 {
			t.Fatalf("tokenCalls = %d, want 0", fs.tokenCalls)
		}
	})

	t.Run("rejects_id_token_nonce_mismatch_and_missing_nonce", func(t *testing.T) {
		for _, tc := range []struct {
			name      string
			badNonce  string
			omitNonce bool
		}{
			{"mismatch", "tampered-nonce", false},
			{"missing", "", true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				fs := newFakeSSOServer(t)
				fs.overrideIDNonce = tc.badNonce
				fs.idTokenOmitNonce = tc.omitNonce

				flow, err := StartSSOFlow(ctx, SSOLoginParams{Server: fs.srv.URL, OrgIdentifier: "acme", Timeout: 5 * time.Second})
				if err != nil {
					t.Fatal(err)
				}
				defer flow.Close()
				authU, _ := url.Parse(flow.AuthURL())
				q := authU.Query()
				fs.expectedChallenge = q.Get("code_challenge")
				fs.expectedRedirect = q.Get("redirect_uri")
				fs.expectedNonce = q.Get("nonce")

				code, err := flow.AcceptCallback(q.Get("redirect_uri") + "?code=" + fs.expectedAuthCode + "&state=" + q.Get("state"))
				if err != nil {
					t.Fatal(err)
				}
				if res, err := flow.ExchangeCode(ctx, code, SSOExchangeOptions{}); res != nil || !errors.Is(err, ErrSSOInvalidNonce) {
					t.Fatalf("ExchangeCode = (%v, %v), want ErrSSOInvalidNonce", res, err)
				}
				if flow.client.currentAccess() != "" || flow.client.currentRefresh() != "" {
					t.Fatal("client tokens were not cleared after nonce mismatch")
				}
			})
		}
	})

	t.Run("rejects_cross_origin_and_dns_rebinding_probes", func(t *testing.T) {
		fs := newFakeSSOServer(t)
		flow, err := StartSSOFlow(ctx, SSOLoginParams{Server: fs.srv.URL, OrgIdentifier: "acme", Timeout: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		defer flow.Close()

		// POST must return 405.
		postResp, err := http.Post(flow.RedirectURI(), "text/plain", nil)
		if err != nil {
			t.Fatal(err)
		}
		_ = postResp.Body.Close()
		if postResp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("POST status = %d, want 405", postResp.StatusCode)
		}

		// DNS rebinding Host mismatch must return 403.
		reqRebind, _ := http.NewRequest(http.MethodGet, flow.RedirectURI()+"?code=x&state=y", nil)
		reqRebind.Host = "evil.example:80"
		respRebind, err := http.DefaultClient.Do(reqRebind)
		if err != nil {
			t.Fatal(err)
		}
		_ = respRebind.Body.Close()
		if respRebind.StatusCode != http.StatusForbidden {
			t.Fatalf("Host mismatch status = %d, want 403", respRebind.StatusCode)
		}

		// Cross-origin fetch Origin header must return 403.
		reqCORS, _ := http.NewRequest(http.MethodGet, flow.RedirectURI()+"?code=x&state=y", nil)
		reqCORS.Header.Set("Origin", "https://evil.example")
		respCORS, err := http.DefaultClient.Do(reqCORS)
		if err != nil {
			t.Fatal(err)
		}
		_ = respCORS.Body.Close()
		if respCORS.StatusCode != http.StatusForbidden {
			t.Fatalf("Origin header status = %d, want 403", respCORS.StatusCode)
		}

		// Non-navigate Sec-Fetch-Mode must return 403.
		reqFetch, _ := http.NewRequest(http.MethodGet, flow.RedirectURI()+"?code=x&state=y", nil)
		reqFetch.Header.Set("Sec-Fetch-Mode", "cors")
		respFetch, err := http.DefaultClient.Do(reqFetch)
		if err != nil {
			t.Fatal(err)
		}
		_ = respFetch.Body.Close()
		if respFetch.StatusCode != http.StatusForbidden {
			t.Fatalf("Sec-Fetch-Mode status = %d, want 403", respFetch.StatusCode)
		}
	})

	t.Run("user_cancel_and_timeout_scrub_secrets", func(t *testing.T) {
		fs := newFakeSSOServer(t)

		// Access denied from IdP with valid state -> ErrSSOCancelled.
		flow, err := StartSSOFlow(ctx, SSOLoginParams{Server: fs.srv.URL, OrgIdentifier: "acme", Timeout: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		authU, _ := url.Parse(flow.AuthURL())
		state := authU.Query().Get("state")
		resp, err := http.Get(flow.RedirectURI() + "?error=access_denied&state=" + url.QueryEscape(state))
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if _, err := flow.WaitCallback(ctx); !errors.Is(err, ErrSSOCancelled) {
			t.Fatalf("access_denied err = %v, want ErrSSOCancelled", err)
		}

		// Short timeout -> ErrSSOTimeout and rejects late callbacks.
		flow2, err := StartSSOFlow(ctx, SSOLoginParams{Server: fs.srv.URL, OrgIdentifier: "acme", Timeout: 80 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		authU2, _ := url.Parse(flow2.AuthURL())
		if _, err := flow2.WaitCallback(ctx); !errors.Is(err, ErrSSOTimeout) {
			t.Fatalf("timeout err = %v, want ErrSSOTimeout", err)
		}
		if _, err := flow2.AcceptCallback(flow2.RedirectURI() + "?code=abc&state=" + authU2.Query().Get("state")); !errors.Is(err, ErrSSOTimeout) {
			t.Fatalf("late AcceptCallback err = %v, want ErrSSOTimeout", err)
		}
	})

	t.Run("org_misconfigured_and_untrusted_authorize_url", func(t *testing.T) {
		fs := newFakeSSOServer(t)
		if _, err := StartSSOFlow(ctx, SSOLoginParams{Server: fs.srv.URL, OrgIdentifier: "nonexistent"}); !errors.Is(err, ErrSSOOrgMisconfigured) {
			t.Fatalf("bad org err = %v, want ErrSSOOrgMisconfigured", err)
		}

		fs.authorizeURL = "https://evil.example/connect/authorize"
		if _, err := StartSSOFlow(ctx, SSOLoginParams{Server: fs.srv.URL, OrgIdentifier: "acme"}); !errors.Is(err, ErrSSOUntrustedURL) {
			t.Fatalf("untrusted authorizeUrl err = %v, want ErrSSOUntrustedURL", err)
		}

		// HTTPS server must reject HTTP downgrade authorizeUrl.
		if _, err := ValidateSSOAuthorizeURL("http://vault.example.com/identity/connect/authorize", "https://vault.example.com", Endpoints{Identity: "https://vault.example.com/identity"}); !errors.Is(err, ErrSSOUntrustedURL) {
			t.Fatalf("downgrade err = %v, want ErrSSOUntrustedURL", err)
		}
		if _, err := ValidateKeyConnectorURL("http://kc.example.com", "https://vault.example.com"); !errors.Is(err, ErrSSOUntrustedURL) {
			t.Fatalf("http key connector err = %v, want ErrSSOUntrustedURL", err)
		}
	})

	t.Run("two_factor_and_new_device_challenges_not_bypassed", func(t *testing.T) {
		fs := newFakeSSOServer(t)
		fs.requireTwoFactor = true
		fs.expected2FACode = "654321"
		fs.requireNewDevice = true
		fs.expectedNewDevOTP = "888999"

		flow, err := StartSSOFlow(ctx, SSOLoginParams{Server: fs.srv.URL, OrgIdentifier: "acme", Timeout: 5 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		defer flow.Close()
		authU, _ := url.Parse(flow.AuthURL())
		q := authU.Query()
		fs.expectedChallenge = q.Get("code_challenge")
		fs.expectedRedirect = q.Get("redirect_uri")
		fs.expectedNonce = q.Get("nonce")

		code, err := flow.AcceptCallback(q.Get("redirect_uri") + "?code=" + fs.expectedAuthCode + "&state=" + q.Get("state"))
		if err != nil {
			t.Fatal(err)
		}

		// First attempt hits NewDeviceChallenge.
		if _, err := flow.ExchangeCode(ctx, code, SSOExchangeOptions{}); err == nil {
			t.Fatal("expected NewDeviceChallenge")
		} else if _, ok := IsNewDeviceChallenge(err); !ok {
			t.Fatalf("err = %v, want *NewDeviceChallenge", err)
		}

		// Second attempt with OTP hits TwoFactorChallenge.
		if _, err := flow.ExchangeCode(ctx, code, SSOExchangeOptions{NewDeviceOTP: "888999"}); err == nil {
			t.Fatal("expected TwoFactorChallenge")
		} else if _, ok := IsTwoFactorChallenge(err); !ok {
			t.Fatalf("err = %v, want *TwoFactorChallenge", err)
		}

		// Third attempt with both OTP and 2FA succeeds.
		res, err := flow.ExchangeCode(ctx, code, SSOExchangeOptions{
			NewDeviceOTP: "888999",
			TwoFactor:    &TwoFactorCredentials{Provider: TwoFactorAuthenticator, Code: "654321"},
		})
		if err != nil || res.PendingUnlock == nil {
			t.Fatalf("ExchangeCode after challenges = (%v, %v)", res, err)
		}
		res.PendingUnlock.Cancel()
	})
}
