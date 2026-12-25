// Package ssotest provides a minimal, standard-library-only OpenID Connect
// (OIDC) provider and browser-redirect driver for end-to-end SSO integration
// tests against a real Vaultwarden 1.37.5+ server.
package ssotest

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// Stats records live OIDC requests received from Vaultwarden during an E2E run.
type Stats struct {
	DiscoveryCalls int
	JWKSCalls      int
	AuthorizeCalls int
	TokenCalls     int
	RefreshCalls   int
	UserInfoCalls  int
}

// BrowserOutcome captures the final loopback response and redirect chain of a
// simulated system-browser SSO sign-in.
type BrowserOutcome struct {
	StatusCode int
	FinalURL   string
	Header     http.Header
	Visited    []string
}

type issuedCode struct {
	codeChallenge string
	nonce         string
	redirectURI   string
	clientID      string
	email         string
	name          string
}

// MockOIDC is an in-process RS256 OIDC Identity Provider for real-Vaultwarden
// E2E tests. It performs real S256 PKCE verification on /token and signs ID
// tokens with a fresh RSA-2048 key and unique kid.
type MockOIDC struct {
	issuer     string
	issuerHost string
	localAddr  string

	key *rsa.PrivateKey
	kid string
	ln  net.Listener
	srv *http.Server

	mu           sync.Mutex
	email        string
	name         string
	codes        map[string]issuedCode
	refreshes    map[string]issuedCode
	accessEmails map[string]string
	stats        Stats
}

// EnvConfig reads VANGUARD_E2E_SSO_OIDC_LISTEN and optional
// VANGUARD_E2E_SSO_OIDC_ISSUER from the environment. When
// VANGUARD_E2E_SSO_OIDC_LISTEN is unset, ok is false.
func EnvConfig() (listenAddr, issuer string, ok bool) {
	listenAddr = strings.TrimSpace(os.Getenv("VANGUARD_E2E_SSO_OIDC_LISTEN"))
	if listenAddr == "" {
		return "", "", false
	}
	issuer = strings.TrimRight(strings.TrimSpace(os.Getenv("VANGUARD_E2E_SSO_OIDC_ISSUER")), "/")
	if issuer == "" {
		_, port, err := net.SplitHostPort(listenAddr)
		if err == nil && port != "" {
			issuer = "http://host.docker.internal:" + port
		}
	}
	return listenAddr, issuer, issuer != ""
}

// StartMockOIDC binds listenAddr (e.g. ":18082"), serves OIDC discovery, JWKS,
// /authorize, /token (authorization_code + refresh_token), and /userinfo for
// issuer, and automatically shuts down when t finishes.
func StartMockOIDC(t *testing.T, listenAddr, issuer string) *MockOIDC {
	t.Helper()
	issuer = strings.TrimRight(strings.TrimSpace(issuer), "/")
	iu, err := url.Parse(issuer)
	if err != nil || iu.Host == "" {
		t.Fatalf("invalid OIDC issuer %q: %v", issuer, err)
	}

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate OIDC RSA key: %v", err)
	}
	var kidRaw [8]byte
	if _, err := rand.Read(kidRaw[:]); err != nil {
		t.Fatalf("generate OIDC kid: %v", err)
	}

	ln, err := net.Listen("tcp", listenAddr)
	if err != nil {
		t.Fatalf("listen OIDC on %s: %v", listenAddr, err)
	}
	_, boundPort, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		_ = ln.Close()
		t.Fatalf("parse OIDC listener addr %q: %v", ln.Addr().String(), err)
	}

	m := &MockOIDC{
		issuer:       issuer,
		issuerHost:   iu.Host,
		localAddr:    net.JoinHostPort("127.0.0.1", boundPort),
		key:          key,
		kid:          "vanguard-e2e-" + hex.EncodeToString(kidRaw[:]),
		ln:           ln,
		email:        "vanguard-sso@example.com",
		name:         "Vanguard SSO E2E",
		codes:        map[string]issuedCode{},
		refreshes:    map[string]issuedCode{},
		accessEmails: map[string]string{},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", m.handleDiscovery)
	mux.HandleFunc("/jwks", m.handleJWKS)
	mux.HandleFunc("/authorize", m.handleAuthorize)
	mux.HandleFunc("/token", m.handleToken)
	mux.HandleFunc("/userinfo", m.handleUserInfo)

	m.srv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		_ = m.srv.Serve(ln)
	}()
	t.Cleanup(m.Close)
	return m
}

// Close shuts down the mock OIDC HTTP server and releases its listener.
func (m *MockOIDC) Close() {
	if m == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if m.srv != nil {
		_ = m.srv.Shutdown(ctx)
	}
	if m.ln != nil {
		_ = m.ln.Close()
	}
}

// SetUser configures the authenticated user identity returned on subsequent
// /authorize and /token exchanges.
func (m *MockOIDC) SetUser(email, name string) {
	m.mu.Lock()
	m.email = strings.ToLower(strings.TrimSpace(email))
	if strings.TrimSpace(name) != "" {
		m.name = strings.TrimSpace(name)
	}
	m.mu.Unlock()
}

// Stats returns a snapshot of OIDC endpoint counters observed so far.
func (m *MockOIDC) Stats() Stats {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stats
}

// DriveBrowserLogin simulates the system browser opening authURL and following
// the full redirect chain through Vaultwarden /identity/connect/authorize ->
// MockOIDC /authorize -> Vaultwarden /identity/connect/oidc-signin ->
// Vanguard's loopback callback server.
func (m *MockOIDC) DriveBrowserLogin(ctx context.Context, authURL string) (BrowserOutcome, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return BrowserOutcome{}, err
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if strings.EqualFold(addr, m.issuerHost) {
				addr = m.localAddr
			}
			return dialer.DialContext(ctx, network, addr)
		},
	}
	defer tr.CloseIdleConnections()

	visited := []string{authURL}
	hc := &http.Client{
		Timeout:   20 * time.Second,
		Jar:       jar,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			visited = append(visited, req.URL.String())
			return nil
		},
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, authURL, nil)
	if err != nil {
		return BrowserOutcome{}, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return BrowserOutcome{Visited: visited}, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))

	return BrowserOutcome{
		StatusCode: resp.StatusCode,
		FinalURL:   resp.Request.URL.String(),
		Header:     resp.Header.Clone(),
		Visited:    visited,
	}, nil
}

func (m *MockOIDC) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.stats.DiscoveryCalls++
	m.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"issuer":                                m.issuer,
		"authorization_endpoint":                m.issuer + "/authorize",
		"token_endpoint":                        m.issuer + "/token",
		"userinfo_endpoint":                     m.issuer + "/userinfo",
		"jwks_uri":                              m.issuer + "/jwks",
		"response_types_supported":              []string{"code"},
		"subject_types_supported":               []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256"},
		"scopes_supported":                      []string{"openid", "email", "profile", "offline_access"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_basic", "client_secret_post"},
		"claims_supported":                      []string{"sub", "email", "email_verified", "name", "preferred_username"},
		"code_challenge_methods_supported":      []string{"S256"},
	})
}

func (m *MockOIDC) handleJWKS(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	m.stats.JWKSCalls++
	m.mu.Unlock()

	n := base64.RawURLEncoding.EncodeToString(m.key.N.Bytes())
	e := base64.RawURLEncoding.EncodeToString(big.NewInt(int64(m.key.E)).Bytes())
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"keys": []map[string]any{{
			"kty": "RSA",
			"use": "sig",
			"alg": "RS256",
			"kid": m.kid,
			"n":   n,
			"e":   e,
		}},
	})
}

func (m *MockOIDC) handleAuthorize(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	redirectURI := q.Get("redirect_uri")
	if redirectURI == "" {
		http.Error(w, "missing redirect_uri", http.StatusBadRequest)
		return
	}

	var codeRaw [16]byte
	if _, err := rand.Read(codeRaw[:]); err != nil {
		http.Error(w, "rng error", http.StatusInternalServerError)
		return
	}
	code := "oidc-" + hex.EncodeToString(codeRaw[:])

	m.mu.Lock()
	m.stats.AuthorizeCalls++
	email := m.email
	name := m.name
	if lh := strings.ToLower(strings.TrimSpace(q.Get("login_hint"))); lh != "" {
		email = lh
	}
	m.codes[code] = issuedCode{
		codeChallenge: q.Get("code_challenge"),
		nonce:         q.Get("nonce"),
		redirectURI:   redirectURI,
		clientID:      q.Get("client_id"),
		email:         email,
		name:          name,
	}
	m.mu.Unlock()

	u, err := url.Parse(redirectURI)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		http.Error(w, "invalid redirect_uri", http.StatusBadRequest)
		return
	}
	rq := u.Query()
	rq.Set("code", code)
	if st := q.Get("state"); st != "" {
		rq.Set("state", st)
	}
	u.RawQuery = rq.Encode()
	http.Redirect(w, r, u.String(), http.StatusFound) //nolint:gosec // test-only mock OIDC redirects to Vaultwarden callback
}

func (m *MockOIDC) handleToken(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	grant := r.Form.Get("grant_type")

	var ic issuedCode
	var ok bool
	m.mu.Lock()
	switch grant {
	case "authorization_code":
		m.stats.TokenCalls++
		code := r.Form.Get("code")
		ic, ok = m.codes[code]
		delete(m.codes, code)
	case "refresh_token":
		m.stats.RefreshCalls++
		rt := r.Form.Get("refresh_token")
		ic, ok = m.refreshes[rt]
		ic.nonce = ""
		ic.codeChallenge = ""
	}
	m.mu.Unlock()

	if !ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"error": "invalid_grant"})
		return
	}

	// Enforce S256 PKCE when Vaultwarden sent a code_challenge on /authorize.
	if ic.codeChallenge != "" {
		verifier := r.Form.Get("code_verifier")
		sum := sha256.Sum256([]byte(verifier))
		got := base64.RawURLEncoding.EncodeToString(sum[:])
		if got != ic.codeChallenge {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error":             "invalid_grant",
				"error_description": "PKCE code_verifier mismatch",
			})
			return
		}
	}

	now := time.Now().Unix()
	idClaims := map[string]any{
		"iss":            m.issuer,
		"sub":            "sub-" + ic.email,
		"aud":            ic.clientID,
		"iat":            now,
		"exp":            now + 3600,
		"email":          ic.email,
		"email_verified": true,
		"name":           ic.name,
	}
	if ic.nonce != "" {
		idClaims["nonce"] = ic.nonce
	}
	idToken, err := m.signJWT(idClaims)
	if err != nil {
		http.Error(w, "sign error", http.StatusInternalServerError)
		return
	}
	accessToken, err := m.signJWT(map[string]any{
		"iss":   m.issuer,
		"sub":   "sub-" + ic.email,
		"email": ic.email,
		"iat":   now,
		"exp":   now + 3600,
	})
	if err != nil {
		http.Error(w, "sign error", http.StatusInternalServerError)
		return
	}
	var refRaw [16]byte
	if _, err := rand.Read(refRaw[:]); err != nil {
		http.Error(w, "rng error", http.StatusInternalServerError)
		return
	}
	refreshToken := "oidc-rt-" + hex.EncodeToString(refRaw[:])

	m.mu.Lock()
	m.refreshes[refreshToken] = ic
	m.accessEmails[accessToken] = ic.email
	m.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token":  accessToken,
		"token_type":    "Bearer",
		"expires_in":    3600,
		"id_token":      idToken,
		"refresh_token": refreshToken,
	})
}

func (m *MockOIDC) handleUserInfo(w http.ResponseWriter, r *http.Request) {
	tok := strings.TrimPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	m.mu.Lock()
	m.stats.UserInfoCalls++
	email := m.accessEmails[tok]
	if email == "" {
		email = m.email
	}
	name := m.name
	m.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"sub":            "sub-" + email,
		"email":          email,
		"email_verified": true,
		"name":           name,
	})
}

func (m *MockOIDC) signJWT(claims map[string]any) (string, error) {
	hdr, err := json.Marshal(map[string]any{
		"alg": "RS256",
		"typ": "JWT",
		"kid": m.kid,
	})
	if err != nil {
		return "", err
	}
	pay, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	input := base64.RawURLEncoding.EncodeToString(hdr) + "." + base64.RawURLEncoding.EncodeToString(pay)
	sum := sha256.Sum256([]byte(input))
	sig, err := rsa.SignPKCS1v15(rand.Reader, m.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", fmt.Errorf("sign jwt: %w", err)
	}
	return input + "." + base64.RawURLEncoding.EncodeToString(sig), nil
}
