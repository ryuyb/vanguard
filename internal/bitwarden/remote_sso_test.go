package bitwarden

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"vanguard/internal/bitwarden/ssotest"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// TestRemoteSSODiscoveryAndPrevalidate runs against both CI Vaultwarden
// containers (1.37.5 / API 2026.6.0 and 1.30.5 / API 2023.9.1).
//
// In default containers (SSO disabled on 1.37.5, absent on 1.30.5), it verifies
// that DiscoverSSO, PrevalidateSSO, and StartSSOFlow report ErrSSOUnsupported
// cleanly without leaving listeners open or creating sessions.
//
// When VANGUARD_E2E_SSO_ENABLED=true is set against a Vaultwarden 1.37.5+
// server configured with OIDC SSO, it additionally exercises live discovery,
// prevalidation, and /identity/connect/authorize handshake.
func TestRemoteSSODiscoveryAndPrevalidate(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()

	disc, err := DiscoverSSO(ctx, server, "sso-probe@example.com", "", TransportOptions{})
	if err != nil {
		t.Fatalf("DiscoverSSO(%s): %v", server, err)
	}
	t.Logf("server=%s apiVersion=%q supported=%v ssoEndpoint=%q requiresOrg=%v orgs=%d",
		server, disc.APIVersion, disc.Supported, disc.SSOEndpoint, disc.RequiresOrgIdentifier, len(disc.Organizations))

	if strings.EqualFold(strings.TrimSpace(os.Getenv("VANGUARD_E2E_SSO_ENABLED")), "true") {
		if !disc.Supported {
			t.Fatalf("expected SSO Supported=true when VANGUARD_E2E_SSO_ENABLED=true on %s", server)
		}
		if listenAddr, issuer, ok := ssotest.EnvConfig(); ok {
			// Ensure OIDC discovery is reachable when /identity/connect/authorize probes it.
			ssotest.StartMockOIDC(t, listenAddr, issuer)
		}
		orgHint := strings.TrimSpace(os.Getenv("VANGUARD_E2E_SSO_ORG"))
		flow, err := StartSSOFlow(ctx, SSOLoginParams{
			Server:        server,
			Email:         "sso-probe@example.com",
			OrgIdentifier: orgHint,
			Timeout:       15 * time.Second,
		})
		if err != nil {
			t.Fatalf("StartSSOFlow: %v", err)
		}
		defer flow.Cancel()

		authURL := flow.AuthURL()
		u, err := url.Parse(authURL)
		if err != nil {
			t.Fatalf("parse AuthURL: %v", err)
		}
		if u.Query().Get("code_challenge_method") != "S256" || u.Query().Get("state") == "" || u.Query().Get("nonce") == "" {
			t.Fatalf("AuthURL missing PKCE/state/nonce parameters")
		}
		if u.Query().Get("client_secret") != "" {
			t.Fatal("AuthURL must not carry client_secret")
		}

		// Verify /identity/connect/authorize responds (307/302 to IdP) without following external redirects.
		hc := &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		resp, err := hc.Get(authURL)
		if err != nil {
			t.Fatalf("GET authorize endpoint: %v", err)
		}
		_ = resp.Body.Close()
		t.Logf("live authorize endpoint status=%d location=%q", resp.StatusCode, resp.Header.Get("Location"))
		if resp.StatusCode < 300 || resp.StatusCode >= 400 {
			t.Fatalf("authorize endpoint returned %d, want 3xx redirect to IdP", resp.StatusCode)
		}
		return
	}

	// Default Vaultwarden 1.30.5 and 1.37.5 (SSO disabled): must report unsupported cleanly.
	if disc.Supported {
		t.Fatalf("expected Supported=false on default Vaultwarden (%s, api=%q), got true", server, disc.APIVersion)
	}

	c := NewClient(server)
	c.initEndpoints(ctx)
	if _, err := c.PrevalidateSSO(ctx, "acme"); !errors.Is(err, ErrSSOUnsupported) {
		t.Fatalf("PrevalidateSSO on %s (api=%q) err = %v, want ErrSSOUnsupported", server, disc.APIVersion, err)
	}
	if flow, err := StartSSOFlow(ctx, SSOLoginParams{
		Server:        server,
		Email:         "sso-probe@example.com",
		OrgIdentifier: "acme",
		Timeout:       5 * time.Second,
	}); flow != nil || !errors.Is(err, ErrSSOUnsupported) {
		if flow != nil {
			flow.Cancel()
		}
		t.Fatalf("StartSSOFlow on %s err = (%v, %v), want (nil, ErrSSOUnsupported)", server, flow, err)
	}
}

// TestRemoteSSOFullLoginUnlockSyncAndRefresh exercises Vanguard's complete
// bitwarden SSO client flow against a real Vaultwarden 1.37.5+ server with
// OIDC enabled: DiscoverSSO -> StartSSOFlow (loopback http://localhost:8065..8070)
// -> live /identity/connect/authorize -> Mock OIDC -> /identity/connect/oidc-signin
// -> loopback callback -> ExchangeCode (/identity/connect/token) ->
// UnlockWithMasterPassword -> Sync real cipher -> write/delete -> RefreshToken.
func TestRemoteSSOFullLoginUnlockSyncAndRefresh(t *testing.T) {
	server := e2eServer(t)
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("VANGUARD_E2E_SSO_ENABLED")), "true") {
		t.Skip("set VANGUARD_E2E_SSO_ENABLED=true against an SSO-enabled Vaultwarden 1.37.5+ server")
	}
	listenAddr, issuer, ok := ssotest.EnvConfig()
	if !ok {
		t.Skip("set VANGUARD_E2E_SSO_OIDC_LISTEN (e.g. :18082) to run full live OIDC E2E")
	}

	ctx := context.Background()
	oidc := ssotest.StartMockOIDC(t, listenAddr, issuer)

	// Register a fresh account with a real master password & encrypted cipher so
	// SSO_SIGNUPS_MATCH_EMAIL=true links the OIDC login to it and proves real
	// end-to-end vault decryption.
	email := "vanguard-sso-e2e-" + crypto.RandomID() + "@example.com"
	const password = "vanguard-sso-e2e-master-password-42"
	seedSess, err := RegisterAccount(ctx, server, "Vanguard SSO E2E", email, password, "sso e2e")
	if err != nil {
		t.Fatalf("RegisterAccount: %v", err)
	}
	seeded, err := seedSess.CreateCipher(ctx, vault.Cipher{
		Type:  vault.TypeLogin,
		Name:  "SSO E2E Seeded Login",
		Notes: "decrypted-via-real-sso",
		Login: &vault.Login{Username: "sso-alice", Password: "s3cr3t-sso-value"},
	})
	if err != nil {
		t.Fatalf("seed CreateCipher: %v", err)
	}
	defer func() { _ = seedSess.DeleteCipher(context.Background(), seeded.ID) }()

	oidc.SetUser(email, "Vanguard SSO E2E")

	// 1. DiscoverSSO against real Vaultwarden 1.37.5.
	disc, err := DiscoverSSO(ctx, server, email, "", TransportOptions{})
	if err != nil {
		t.Fatalf("DiscoverSSO: %v", err)
	}
	if !disc.Supported {
		t.Fatalf("DiscoverSSO Supported=false, want true")
	}
	orgHint := strings.TrimSpace(os.Getenv("VANGUARD_E2E_SSO_ORG"))
	if orgHint == "" && len(disc.Organizations) > 0 {
		orgHint = disc.Organizations[0].Identifier
	}

	// 2. StartSSOFlow (binds http://localhost:8065..8070 and prevalidates).
	flow, err := StartSSOFlow(ctx, SSOLoginParams{
		Server:        server,
		Email:         email,
		OrgIdentifier: orgHint,
		Timeout:       30 * time.Second,
	})
	if err != nil {
		t.Fatalf("StartSSOFlow: %v", err)
	}
	defer flow.Close()

	// 3. Drive real browser redirect chain through Vaultwarden + Mock OIDC -> loopback callback.
	browserOut, err := oidc.DriveBrowserLogin(ctx, flow.AuthURL())
	if err != nil {
		t.Fatalf("DriveBrowserLogin (visited=%v): %v", browserOut.Visited, err)
	}
	if browserOut.StatusCode != http.StatusOK {
		t.Fatalf("loopback callback HTTP status = %d (final=%q visited=%v), want 200",
			browserOut.StatusCode, browserOut.FinalURL, browserOut.Visited)
	}
	if browserOut.Header.Get("Cache-Control") != "no-store" || browserOut.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("missing loopback security headers: %v", browserOut.Header)
	}

	code, err := flow.WaitCallback(ctx)
	if err != nil || code == "" {
		t.Fatalf("WaitCallback = (%q, %v), want non-empty authorization code", code, err)
	}

	// 4. Exchange authorization code + PKCE verifier at real Vaultwarden /identity/connect/token.
	res, err := flow.ExchangeCode(ctx, code, SSOExchangeOptions{})
	if err != nil {
		t.Fatalf("ExchangeCode: %v", err)
	}
	if res.Method != SSODecryptionMasterPassword || res.PendingUnlock == nil {
		t.Fatalf("ExchangeCode result = (%q, sess=%v, pending=%v), want master_password pending unlock",
			res.Method, res.Session != nil, res.PendingUnlock != nil)
	}
	defer res.PendingUnlock.Cancel()

	// 5. Wrong master password fails without consuming PendingUnlock; right password unlocks.
	if _, err := res.PendingUnlock.UnlockWithMasterPassword(ctx, "wrong-master-password"); err == nil {
		t.Fatal("wrong master password unexpectedly succeeded")
	}
	ssoSess, err := res.PendingUnlock.UnlockWithMasterPassword(ctx, password)
	if err != nil {
		t.Fatalf("UnlockWithMasterPassword: %v", err)
	}
	if ssoSess.AuthMethod != "sso" || ssoSess.Locked() {
		t.Fatalf("unlocked SSO session invalid: authMethod=%q locked=%v", ssoSess.AuthMethod, ssoSess.Locked())
	}

	// 6. Sync real vault and verify seeded cipher decrypts cleanly.
	v, err := ssoSess.Sync(ctx)
	if err != nil {
		t.Fatalf("SSO Sync: %v", err)
	}
	got := v.ByID(seeded.ID)
	if got.ID != seeded.ID || got.Name != seeded.Name || got.Notes != seeded.Notes ||
		got.Login == nil || got.Login.Username != "sso-alice" || got.Login.Password != "s3cr3t-sso-value" {
		t.Fatalf("synced seeded cipher mismatch: %+v login=%+v", got, got.Login)
	}

	// 7. Verify token refresh on an SSO-issued session against real Vaultwarden + Mock OIDC.
	prevAccess := ssoSess.Token()
	ssoSess.tokenExpiry = time.Now().Add(-time.Minute)
	if err := ssoSess.EnsureToken(ctx); err != nil {
		t.Fatalf("EnsureToken (SSO refresh): %v", err)
	}
	if ssoSess.Token() == "" || ssoSess.Token() == prevAccess {
		t.Fatalf("expected refreshed access token to change")
	}

	// 8. Verify authenticated write + delete works after SSO token refresh.
	created, err := ssoSess.CreateCipher(ctx, vault.Cipher{
		Type:  vault.TypeNote,
		Name:  "SSO E2E Written Note",
		Notes: "written-after-sso-refresh",
	})
	if err != nil {
		t.Fatalf("SSO CreateCipher after refresh: %v", err)
	}
	if err := ssoSess.DeleteCipher(ctx, created.ID); err != nil {
		t.Fatalf("SSO DeleteCipher: %v", err)
	}

	st := oidc.Stats()
	t.Logf("OIDC stats: %+v", st)
	if st.DiscoveryCalls == 0 || st.AuthorizeCalls == 0 || st.TokenCalls == 0 || st.RefreshCalls == 0 {
		t.Fatalf("expected live OIDC discovery, authorize, token, and refresh calls, got %+v", st)
	}
}
