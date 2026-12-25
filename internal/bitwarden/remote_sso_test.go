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

		// Verify /identity/connect/authorize responds (typically 302 to IdP) without following external redirects.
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
		t.Logf("live authorize endpoint status=%d", resp.StatusCode)
		if resp.StatusCode >= 500 {
			t.Fatalf("authorize endpoint returned server error %d", resp.StatusCode)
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
