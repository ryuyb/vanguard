package bitwarden

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"vanguard/internal/crypto"
)

const (
	// DefaultSSOCallbackTimeout is the short lifetime of a loopback SSO
	// callback listener before it closes and scrubs PKCE/state/nonce material.
	DefaultSSOCallbackTimeout = 3 * time.Minute

	// MaxSSOCallbackTimeout caps caller-provided SSO timeouts.
	MaxSSOCallbackTimeout = 10 * time.Minute

	// ssoClientID is the public loopback OAuth client identifier supported by
	// both Bitwarden Server and Vaultwarden 1.37.5+ for local HTTP callbacks
	// on http://localhost:8065..8070 ("desktop" redirects to bitwarden://).
	// No client secret is ever embedded or sent by this client.
	ssoClientID = "cli"

	// defaultSSOScope is the OAuth scope requested from Bitwarden/Vaultwarden.
	defaultSSOScope = "api offline_access"
)

// ssoLoopbackPorts are the exact loopback ports allowed by Bitwarden Server
// and Vaultwarden 1.37.5+ for client_id=cli redirect_uri=http://localhost:<port>.
var ssoLoopbackPorts = []int{8065, 8066, 8067, 8068, 8069, 8070}

var (
	// ErrSSOUnsupported reports a server that does not support or has not
	// enabled SSO/OIDC login (e.g., Vaultwarden 1.30.5 or SSO disabled).
	ErrSSOUnsupported = errors.New("this server does not support SSO login")
	// ErrSSOOrgMisconfigured reports an unknown organization identifier or an
	// organization whose SSO/OIDC provider is not configured on the server.
	ErrSSOOrgMisconfigured = errors.New("SSO organization identifier is invalid or misconfigured")
	// ErrSSOCancelled reports that the user cancelled or denied SSO sign-in.
	ErrSSOCancelled = errors.New("SSO sign-in was cancelled")
	// ErrSSOTimeout reports that the browser callback did not arrive in time.
	ErrSSOTimeout = errors.New("SSO sign-in timed out waiting for browser callback")
	// ErrSSOInvalidState reports a missing or mismatched OAuth state parameter.
	ErrSSOInvalidState = errors.New("SSO callback state did not match the active request")
	// ErrSSOInvalidNonce reports a missing or mismatched OIDC nonce value.
	ErrSSOInvalidNonce = errors.New("SSO token nonce did not match the active request")
	// ErrSSOInvalidCallback reports a malformed callback request or missing code.
	ErrSSOInvalidCallback = errors.New("SSO callback was invalid or missing an authorization code")
	// ErrSSODuplicateCallback reports a replayed callback after the flow ended.
	ErrSSODuplicateCallback = errors.New("SSO callback was already processed")
	// ErrSSOCallbackFailed reports an OAuth/OIDC error returned on callback.
	ErrSSOCallbackFailed = errors.New("SSO identity provider reported an authorization error")
	// ErrSSOUntrustedURL reports an authorization, callback, or key-connector
	// URL that failed scheme, host, or loopback origin validation.
	ErrSSOUntrustedURL = errors.New("SSO URL failed origin validation")
	// ErrSSODeviceApprovalRequired reports an SSO account whose server policy
	// requires trusted-device or administrator approval before unlocking.
	ErrSSODeviceApprovalRequired = errors.New("this SSO account requires trusted device or administrator approval before unlocking")
	// ErrSSOInvalidKeyMaterial reports missing or undecryptable key material
	// returned after SSO authentication.
	ErrSSOInvalidKeyMaterial = errors.New("SSO server returned invalid or unreadable vault key material")
)

// SSODecryptionMethod describes how a newly authenticated SSO session unlocks
// its encrypted vault keys according to the server's UserDecryptionOptions.
type SSODecryptionMethod string

const (
	SSODecryptionMasterPassword SSODecryptionMethod = "master_password"
	SSODecryptionKeyConnector   SSODecryptionMethod = "key_connector"
	SSODecryptionTrustedDevice  SSODecryptionMethod = "trusted_device"
	SSODecryptionDeviceApproval SSODecryptionMethod = "device_approval"
)

// SSOOrganization is one organization or server-wide SSO/OIDC entry discovered
// from the server.
type SSOOrganization struct {
	ID             string `json:"id,omitempty"`
	Identifier     string `json:"identifier"`
	Name           string `json:"name,omitempty"`
	Provider       string `json:"provider,omitempty"`
	VerifiedDomain bool   `json:"verifiedDomain,omitempty"`
	Default        bool   `json:"default,omitempty"`
}

// SSODiscovery describes whether a server allows SSO/OIDC login and any
// selectable organizations discovered for the server or email domain.
type SSODiscovery struct {
	Server                string
	APIVersion            string
	Supported             bool
	SSOOnly               bool
	SSOEndpoint           string
	Organizations         []SSOOrganization
	RequiresOrgIdentifier bool
}

// SSOPrevalidation is the result of GET /identity/sso/prevalidate.
type SSOPrevalidation struct {
	Token            string
	OrganizationID   string
	OrganizationName string
	AuthorizeURL     string
	Scope            string
}

// SSOCallbackPageTexts customizes the static HTML page shown in the system
// browser after the loopback callback is received.
type SSOCallbackPageTexts struct {
	Title       string
	SuccessHead string
	SuccessBody string
	ErrorHead   string
	ErrorBody   string
	ExpiredHead string
	ExpiredBody string
}

func (t SSOCallbackPageTexts) withDefaults() SSOCallbackPageTexts {
	if t.Title == "" {
		t.Title = "vanguard SSO"
	}
	if t.SuccessHead == "" {
		t.SuccessHead = "Sign-in received"
	}
	if t.SuccessBody == "" {
		t.SuccessBody = "You can close this tab and return to vanguard."
	}
	if t.ErrorHead == "" {
		t.ErrorHead = "Sign-in did not complete"
	}
	if t.ErrorBody == "" {
		t.ErrorBody = "Return to vanguard to see details or try again."
	}
	if t.ExpiredHead == "" {
		t.ExpiredHead = "Sign-in request already finished"
	}
	if t.ExpiredBody == "" {
		t.ExpiredBody = "This login request is no longer active. Return to vanguard."
	}
	return t
}

// SSOLoginParams configures a new desktop SSO/OIDC authorization flow.
type SSOLoginParams struct {
	Server        string
	Email         string
	OrgIdentifier string
	DeviceID      string
	Transport     TransportOptions
	Timeout       time.Duration
	PageTexts     SSOCallbackPageTexts
	// LoopbackAddr optionally overrides the bind address in tests. Non-loopback
	// addresses are always rejected.
	LoopbackAddr string
}

// SSOExchangeOptions carries optional credentials when completing an SSO token
// exchange (for example a 2FA or new-device OTP retry, or a local trusted
// device key).
type SSOExchangeOptions struct {
	TwoFactor    *TwoFactorCredentials
	NewDeviceOTP string
	// DeviceKey is an optional 64-byte local trusted-device key used only when
	// the server returns TrustedDeviceOption encryptedPrivateKey/encryptedUserKey.
	DeviceKey []byte
}

// SSOResult is the outcome of exchanging an SSO authorization code for desktop
// tokens. Either Session is unlocked and ready to sync (Key Connector or
// Trusted Device), or PendingUnlock requires the user to supply their master
// password (or device approval) before any session is created or persisted.
type SSOResult struct {
	Method        SSODecryptionMethod
	Session       *Session
	PendingUnlock *SSOPendingUnlock
}

// SSOPendingUnlock holds an authenticated SSO token response strictly in memory
// while awaiting local vault key decryption (typically the user's master
// password). Nothing is written to disk until UnlockWithMasterPassword succeeds
// and the caller explicitly persists the resulting Session. Calling Cancel
// immediately scrubs all tokens from memory.
type SSOPendingUnlock struct {
	Server                  string
	Email                   string
	Name                    string
	UserID                  string
	OrgIdentifier           string
	KDF                     crypto.KDFParams
	Salt                    string
	HasMasterPassword       bool
	NeedsDeviceApproval     bool
	HasAdminApproval        bool
	HasLoginApprovingDevice bool
	ForcePasswordReset      bool

	mu             sync.Mutex
	client         *Client
	accessToken    string
	refreshToken   string
	twoFactorToken string
	tokenExpiry    time.Time
	encUserKey     string
	encPrivateKey  string
	accountKeys    *AccountKeys
	userKeyID      string
	consumed       bool
}

// Cancel immediately scrubs all in-memory tokens and marks the pending unlock
// unusable so a cancelled unlock never creates a session or saves tokens.
func (p *SSOPendingUnlock) Cancel() {
	if p == nil {
		return
	}
	p.mu.Lock()
	p.wipeLocked()
	p.mu.Unlock()
}

func (p *SSOPendingUnlock) wipeLocked() {
	p.consumed = true
	p.accessToken = ""
	p.refreshToken = ""
	p.twoFactorToken = ""
	p.encUserKey = ""
	p.encPrivateKey = ""
	p.accountKeys = nil
	p.userKeyID = ""
	if p.client != nil {
		p.client.ClearTokens()
		p.client = nil
	}
}

// UnlockWithMasterPassword derives the master key from password using the
// server-provided KDF and salt, unwraps the server's encrypted user key, and
// returns an unlocked Session. A wrong master password leaves PendingUnlock
// intact so the user can retry without re-authenticating in the browser.
func (p *SSOPendingUnlock) UnlockWithMasterPassword(ctx context.Context, password string) (*Session, error) {
	if p == nil {
		return nil, ErrSSOCancelled
	}
	p.mu.Lock()
	if p.consumed || p.client == nil {
		p.mu.Unlock()
		return nil, ErrSSOCancelled
	}
	if !p.HasMasterPassword || p.encUserKey == "" {
		p.mu.Unlock()
		return nil, ErrSSOInvalidKeyMaterial
	}
	kdf := p.KDF
	salt := p.Salt
	if salt == "" {
		salt = p.Email
	}
	encUserKey := p.encUserKey
	encPrivKey := p.encPrivateKey
	acctKeys := p.accountKeys.Clone()
	userKeyID := p.userKeyID
	api := p.client
	email := p.Email
	p.mu.Unlock()

	if kdf.Iterations <= 0 && email != "" && api != nil {
		if preKDF, err := api.prelogin(ctx, email); err == nil && preKDF.Iterations > 0 {
			kdf = preKDF
		}
	}
	if kdf.Iterations <= 0 {
		return nil, ErrSSOInvalidKeyMaterial
	}

	mk, err := crypto.DeriveMasterKey(password, salt, kdf)
	if err != nil {
		return nil, err
	}
	enc, mac := crypto.StretchMasterKey(mk)
	userKey, err := unwrapUserKeyBytes(encUserKey, enc, mac, errors.New("incorrect master password"))
	if err != nil {
		clear(mk)
		clear(enc)
		clear(mac)
		return nil, err
	}
	sym, err := crypto.ValidateEncodedUserKey(userKey)
	if err != nil {
		clear(mk)
		clear(enc)
		clear(mac)
		clear(userKey)
		return nil, ErrSSOInvalidKeyMaterial
	}
	if encPrivKey != "" {
		plainPriv, perr := sym.UnwrapPrivateKey(encPrivKey)
		if perr != nil {
			sym.Clear()
			clear(mk)
			clear(enc)
			clear(mac)
			clear(userKey)
			if errors.Is(perr, crypto.ErrUnsupportedV2Encryption) {
				return nil, ErrUnsupportedV2Encryption
			}
			return nil, ErrSSOInvalidKeyMaterial
		}
		clear(plainPriv)
	}

	p.mu.Lock()
	if p.consumed || p.client == nil {
		p.mu.Unlock()
		sym.Clear()
		clear(mk)
		clear(enc)
		clear(mac)
		clear(userKey)
		return nil, ErrSSOCancelled
	}
	sess := &Session{
		API:                 p.client,
		Email:               p.Email,
		UserID:              p.UserID,
		Name:                p.Name,
		AuthMethod:          "sso",
		SSOOrgIdentifier:    p.OrgIdentifier,
		NoMasterPassword:    false,
		KDF:                 kdf,
		EncryptedUserKey:    p.encUserKey,
		EncryptedPrivateKey: p.encPrivateKey,
		AccountKeys:         acctKeys,
		UserKeyID:           userKeyID,
		AccessToken:         p.accessToken,
		RefreshToken:        p.refreshToken,
		TwoFactorToken:      p.twoFactorToken,
		tokenExpiry:         p.tokenExpiry,
		masterKey:           mk,
		stretchEnc:          enc,
		stretchMac:          mac,
	}
	if verr := sess.verifyAndLoadV2StateLocked(sym); verr != nil {
		p.mu.Unlock()
		sym.Clear()
		clear(mk)
		clear(enc)
		clear(mac)
		clear(userKey)
		if errors.Is(verr, ErrUnsupportedV2Encryption) {
			return nil, ErrUnsupportedV2Encryption
		}
		return nil, ErrSSOInvalidKeyMaterial
	}
	sess.setUserKeyLocked(userKey, sym)
	clear(userKey)
	if sess.UserID == "" {
		sess.UserID = crypto.JWTSubject(sess.AccessToken)
	}
	sess.WireClient()
	sess.API.SetTokens(sess.AccessToken, sess.RefreshToken)
	if sealed, serr := sess.SealTokens(); serr == nil {
		sess.EncryptedTokens = sealed
	}
	// Mark consumed without clearing tokens on sess.API (ownership transferred).
	p.consumed = true
	p.accessToken = ""
	p.refreshToken = ""
	p.twoFactorToken = ""
	p.encUserKey = ""
	p.encPrivateKey = ""
	p.client = nil
	p.mu.Unlock()

	return sess, nil
}

// DiscoverSSO probes server configuration and optional email domain bindings to
// report whether SSO/OIDC is enabled and which organizations are available.
func DiscoverSSO(ctx context.Context, server, email, deviceID string, tr TransportOptions) (*SSODiscovery, error) {
	api := NewClientWith(strings.TrimRight(strings.TrimSpace(server), "/"), deviceID, Endpoints{})
	if err := api.SetTransport(tr); err != nil {
		return nil, err
	}
	return api.DiscoverSSO(ctx, email)
}

// DiscoverSSO probes c's server for SSO/OIDC support and selectable
// organizations. It handles differences across Vaultwarden 1.30.5 (no SSO
// endpoints), Vaultwarden 1.37.5 (OIDC SSO via /api/config + /identity/sso/prevalidate),
// and Bitwarden Enterprise (verified domain lookup + org identifier prevalidate).
func (c *Client) DiscoverSSO(ctx context.Context, email string) (*SSODiscovery, error) {
	c.initEndpoints(ctx)
	ep := c.Endpoints()
	ver := c.currentServerVersion()

	out := &SSODiscovery{
		Server:      c.server,
		APIVersion:  ver,
		SSOEndpoint: ep.SSO,
	}

	c.mu.Lock()
	flags := make(map[string]bool, len(c.featureStates))
	for k, v := range c.featureStates {
		flags[strings.ToLower(strings.TrimSpace(k))] = v
	}
	c.mu.Unlock()

	if ep.SSO != "" {
		out.Supported = true
	}
	for _, k := range []string{"sso", "oidc", "sso-oidc", "vaultwarden-sso", "sso-enabled"} {
		if v, ok := flags[k]; ok && v {
			out.Supported = true
		}
	}
	if v, ok := flags["sso-only"]; ok && v {
		out.SSOOnly = true
		out.Supported = true
	}

	// Optional claimed-domain SSO discovery when an email address is provided.
	normEmail := NormalizeEmail(email)
	if normEmail != "" {
		if orgs, err := c.lookupVerifiedDomainSSO(ctx, normEmail); err == nil && len(orgs) > 0 {
			out.Supported = true
			out.Organizations = append(out.Organizations, orgs...)
		}
	}

	// Probe /identity/sso/prevalidate to verify actual server support and
	// distinguish global OIDC (Vaultwarden) from org-scoped SSO (Bitwarden).
	probeHint := ""
	if len(out.Organizations) > 0 {
		probeHint = out.Organizations[0].Identifier
	}
	preval, err := c.PrevalidateSSO(ctx, probeHint)
	switch {
	case err == nil:
		out.Supported = true
		out.RequiresOrgIdentifier = probeHint != ""
		if preval.OrganizationName != "" || preval.OrganizationID != "" {
			out.Organizations = mergeSSOOrg(out.Organizations, SSOOrganization{
				ID:         preval.OrganizationID,
				Identifier: probeHint,
				Name:       preval.OrganizationName,
				Provider:   "oidc",
				Default:    probeHint == "",
			})
		} else if probeHint == "" && len(out.Organizations) == 0 {
			out.Organizations = append(out.Organizations, SSOOrganization{
				Identifier: "",
				Name:       ssoDefaultServerLabel(c.server),
				Provider:   "oidc",
				Default:    true,
			})
		}
	case errors.Is(err, ErrSSOOrgMisconfigured):
		// Prevalidate endpoint is alive and enabled, it just requires a valid
		// organization identifier.
		out.Supported = true
		out.RequiresOrgIdentifier = true
	case errors.Is(err, ErrSSOUnsupported):
		// Server explicitly does not support or disabled SSO.
		out.Supported = false
		out.Organizations = nil
	default:
		// Network failure or unexpected server error: propagate if we have no
		// positive signal from /api/config.
		if !out.Supported {
			return out, err
		}
	}

	out.Organizations = dedupeSSOOrgs(out.Organizations)
	return out, nil
}

func ssoDefaultServerLabel(rawServer string) string {
	if u, err := url.Parse(strings.TrimSpace(rawServer)); err == nil && u.Host != "" {
		return u.Host
	}
	return strings.TrimSpace(rawServer)
}

func mergeSSOOrg(orgs []SSOOrganization, item SSOOrganization) []SSOOrganization {
	for i := range orgs {
		sameIdent := item.Identifier != "" && strings.EqualFold(orgs[i].Identifier, item.Identifier)
		sameDefault := item.Identifier == "" && orgs[i].Identifier == "" && (item.ID == "" || orgs[i].ID == "" || orgs[i].ID == item.ID)
		if sameIdent || sameDefault {
			if orgs[i].Name == "" {
				orgs[i].Name = item.Name
			}
			if orgs[i].ID == "" {
				orgs[i].ID = item.ID
			}
			if orgs[i].Provider == "" {
				orgs[i].Provider = item.Provider
			}
			orgs[i].VerifiedDomain = orgs[i].VerifiedDomain || item.VerifiedDomain
			orgs[i].Default = orgs[i].Default || item.Default
			return orgs
		}
	}
	return append(orgs, item)
}

func dedupeSSOOrgs(orgs []SSOOrganization) []SSOOrganization {
	if len(orgs) <= 1 {
		return orgs
	}
	var out []SSOOrganization
	for _, o := range orgs {
		out = mergeSSOOrg(out, o)
	}
	slices.SortStableFunc(out, func(a, b SSOOrganization) int {
		if a.VerifiedDomain != b.VerifiedDomain {
			if a.VerifiedDomain {
				return -1
			}
			return 1
		}
		if a.Default != b.Default {
			if a.Default {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Identifier), strings.ToLower(b.Identifier))
	})
	return out
}

// lookupVerifiedDomainSSO queries POST /api/organizations/domain/sso/verified
// (falling back to GET on 405) to find verified enterprise SSO organizations
// bound to email's domain.
func (c *Client) lookupVerifiedDomainSSO(ctx context.Context, email string) ([]SSOOrganization, error) {
	endpoint := c.ep.API + "/organizations/domain/sso/verified"
	var raw json.RawMessage
	err := c.do(ctx, http.MethodPost, endpoint, map[string]string{"email": email}, nil, &raw)
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) && ae.Status == http.StatusMethodNotAllowed {
			err = c.do(ctx, http.MethodGet, endpoint+"?email="+url.QueryEscape(email), nil, nil, &raw)
		}
	}
	if err != nil {
		if isRouteMissing(err) {
			return nil, nil
		}
		return nil, err
	}
	return parseVerifiedDomainSSOResponse(raw), nil
}

func parseVerifiedDomainSSOResponse(raw json.RawMessage) []SSOOrganization {
	if len(raw) == 0 {
		return nil
	}
	// Try array of organizations first.
	var list []struct {
		ID                     string `json:"id"`
		OrganizationID         string `json:"organizationId"`
		Identifier             string `json:"identifier"`
		OrganizationIdentifier string `json:"organizationIdentifier"`
		Name                   string `json:"name"`
		OrganizationName       string `json:"organizationName"`
		DomainName             string `json:"domainName"`
		Provider               string `json:"provider"`
		SSOAvailable           *bool  `json:"ssoAvailable"`
		Verified               *bool  `json:"verified"`
	}
	if json.Unmarshal(raw, &list) == nil && len(list) > 0 {
		out := make([]SSOOrganization, 0, len(list))
		for _, it := range list {
			if it.SSOAvailable != nil && !*it.SSOAvailable {
				continue
			}
			id := firstNonEmpty(it.ID, it.OrganizationID)
			ident := firstNonEmpty(it.Identifier, it.OrganizationIdentifier)
			name := firstNonEmpty(it.Name, it.OrganizationName, ident)
			if strings.EqualFold(ident, "00000000-01dc-01dc-01dc-000000000000") && strings.EqualFold(name, ident) && strings.TrimSpace(it.DomainName) != "" {
				name = ssoDefaultServerLabel(it.DomainName)
			}
			if ident == "" && name == "" {
				continue
			}
			out = append(out, SSOOrganization{
				ID:             id,
				Identifier:     ident,
				Name:           name,
				Provider:       firstNonEmpty(it.Provider, "oidc"),
				VerifiedDomain: true,
			})
		}
		return out
	}

	// Single object or wrapper {data: [...]} / {organizations: [...]}.
	var obj struct {
		ID                     string          `json:"id"`
		OrganizationID         string          `json:"organizationId"`
		Identifier             string          `json:"identifier"`
		OrganizationIdentifier string          `json:"organizationIdentifier"`
		Name                   string          `json:"name"`
		OrganizationName       string          `json:"organizationName"`
		Provider               string          `json:"provider"`
		SSOAvailable           *bool           `json:"ssoAvailable"`
		Verified               *bool           `json:"verified"`
		Data                   json.RawMessage `json:"data"`
		Organizations          json.RawMessage `json:"organizations"`
	}
	if json.Unmarshal(raw, &obj) != nil {
		return nil
	}
	if len(obj.Data) > 0 {
		if parsed := parseVerifiedDomainSSOResponse(obj.Data); len(parsed) > 0 {
			return parsed
		}
	}
	if len(obj.Organizations) > 0 {
		if parsed := parseVerifiedDomainSSOResponse(obj.Organizations); len(parsed) > 0 {
			return parsed
		}
	}
	if obj.SSOAvailable != nil && !*obj.SSOAvailable {
		return nil
	}
	if obj.Verified != nil && !*obj.Verified {
		return nil
	}
	ident := firstNonEmpty(obj.Identifier, obj.OrganizationIdentifier)
	name := firstNonEmpty(obj.Name, obj.OrganizationName, ident)
	if ident == "" && name == "" {
		return nil
	}
	return []SSOOrganization{{
		ID:             firstNonEmpty(obj.ID, obj.OrganizationID),
		Identifier:     ident,
		Name:           name,
		Provider:       firstNonEmpty(obj.Provider, "oidc"),
		VerifiedDomain: true,
	}}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

// PrevalidateSSO calls /identity/sso/prevalidate to validate the organization
// identifier and obtain the server's short-lived ssoToken before opening the
// browser.
func (c *Client) PrevalidateSSO(ctx context.Context, orgIdentifier string) (SSOPrevalidation, error) {
	orgIdentifier = strings.TrimSpace(orgIdentifier)
	endpoint := c.ep.Identity + "/sso/prevalidate"
	getURL := endpoint
	if orgIdentifier != "" {
		getURL += "?domainHint=" + url.QueryEscape(orgIdentifier)
	}
	var resp struct {
		Token            string `json:"token"`
		TokenUpper       string `json:"Token"`
		OrganizationID   string `json:"organizationId"`
		OrganizationName string `json:"organizationName"`
		AuthorizeURL     string `json:"authorizeUrl"`
		Scope            string `json:"scope"`
	}
	err := c.do(ctx, http.MethodGet, getURL, nil, nil, &resp)
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) && ae.Status == http.StatusMethodNotAllowed {
			body := map[string]string{}
			if orgIdentifier != "" {
				body["domainHint"] = orgIdentifier
			}
			err = c.do(ctx, http.MethodPost, endpoint, body, nil, &resp)
		}
	}
	if err != nil {
		return SSOPrevalidation{}, classifySSOPrevalidateError(err)
	}
	tok := firstNonEmpty(resp.Token, resp.TokenUpper)
	authURL := strings.TrimSpace(resp.AuthorizeURL)
	if tok == "" && authURL == "" {
		return SSOPrevalidation{}, ErrSSOOrgMisconfigured
	}
	return SSOPrevalidation{
		Token:            tok,
		OrganizationID:   strings.TrimSpace(resp.OrganizationID),
		OrganizationName: strings.TrimSpace(resp.OrganizationName),
		AuthorizeURL:     authURL,
		Scope:            strings.TrimSpace(resp.Scope),
	}, nil
}

func classifySSOPrevalidateError(err error) error {
	var ae *APIError
	if !errors.As(err, &ae) {
		return err
	}
	msg := strings.ToLower(strings.TrimSpace(ae.Message + " " + ae.Code))
	// Explicit disabled / unsupported signals (including Vaultwarden 1.37.5's
	// "SSO sign-in is not available" when SSO_ENABLED is false).
	if strings.Contains(msg, "sso is not enabled") ||
		strings.Contains(msg, "sso disabled") ||
		strings.Contains(msg, "sso not enabled") ||
		strings.Contains(msg, "sso sign-in is not available") ||
		strings.Contains(msg, "sso is not available") ||
		strings.Contains(msg, "sso not available") ||
		strings.Contains(msg, "not supported") ||
		strings.Contains(msg, "feature is disabled") {
		return ErrSSOUnsupported
	}
	// Organization / configuration errors.
	if strings.Contains(msg, "organization") ||
		strings.Contains(msg, "domainhint") ||
		strings.Contains(msg, "domain hint") ||
		strings.Contains(msg, "identifier") ||
		strings.Contains(msg, "sso config") ||
		strings.Contains(msg, "not configured") ||
		strings.Contains(msg, "provider") ||
		strings.Contains(msg, "invalid sso") ||
		strings.Contains(msg, "cannot find") {
		return fmt.Errorf("%w: %w", ErrSSOOrgMisconfigured, ae)
	}
	if ae.Status == http.StatusNotFound || ae.Status == http.StatusMethodNotAllowed || ae.Status == http.StatusNotImplemented {
		return ErrSSOUnsupported
	}
	if ae.Status == http.StatusBadRequest {
		return fmt.Errorf("%w: %w", ErrSSOOrgMisconfigured, ae)
	}
	return err
}

// ValidateSSOAuthorizeURL ensures an authorization URL is safe to open in the
// system browser: no embedded credentials, no non-web schemes, no TLS downgrade
// for HTTPS servers, and host restricted to the configured server's own
// server / identity / sso endpoints.
func ValidateSSOAuthorizeURL(rawAuthURL, configuredServer string, ep Endpoints) (string, error) {
	rawAuthURL = strings.TrimSpace(rawAuthURL)
	if rawAuthURL == "" {
		return "", ErrSSOUntrustedURL
	}
	u, err := url.Parse(rawAuthURL)
	if err != nil || u.Host == "" || u.User != nil {
		return "", ErrSSOUntrustedURL
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return "", ErrSSOUntrustedURL
	}
	srvURL, err := url.Parse(strings.TrimSpace(configuredServer))
	if err != nil || srvURL.Host == "" {
		return "", ErrSSOUntrustedURL
	}
	// Allow http:// ONLY when the configured server itself is http:// and
	// targets the exact same host (e.g., local Vaultwarden test server).
	if scheme == "http" {
		if !strings.EqualFold(srvURL.Scheme, "http") {
			return "", ErrSSOUntrustedURL
		}
	}
	allowedHosts := map[string]bool{
		strings.ToLower(srvURL.Host): true,
	}
	for _, candidate := range []string{ep.Identity, ep.SSO, ep.Vault} {
		if cu, cerr := url.Parse(strings.TrimSpace(candidate)); cerr == nil && cu.Host != "" {
			if scheme == "http" && !strings.EqualFold(cu.Scheme, "http") {
				continue
			}
			allowedHosts[strings.ToLower(cu.Host)] = true
		}
	}
	if !allowedHosts[strings.ToLower(u.Host)] {
		return "", ErrSSOUntrustedURL
	}
	return u.String(), nil
}

// ValidateKeyConnectorURL checks a server-provided Key Connector URL before
// sending the bearer access token to it: HTTPS required (or HTTP only when the
// configured server is HTTP on loopback/same host) and no embedded credentials.
func ValidateKeyConnectorURL(rawURL, configuredServer string) (string, error) {
	rawURL = strings.TrimRight(strings.TrimSpace(rawURL), "/")
	if rawURL == "" {
		return "", ErrSSOUntrustedURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" || u.User != nil {
		return "", ErrSSOUntrustedURL
	}
	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https":
		return rawURL, nil
	case "http":
		srvURL, serr := url.Parse(strings.TrimSpace(configuredServer))
		if serr != nil || !strings.EqualFold(srvURL.Scheme, "http") {
			return "", ErrSSOUntrustedURL
		}
		if strings.EqualFold(u.Host, srvURL.Host) || isLoopbackHostname(u.Hostname()) {
			return rawURL, nil
		}
		return "", ErrSSOUntrustedURL
	default:
		return "", ErrSSOUntrustedURL
	}
}

func isLoopbackHostname(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "localhost" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

type ssoCallbackOutcome struct {
	code string
	err  error
}

// SSOAuthFlow is a single-use OAuth 2.0 Authorization Code + PKCE (S256) +
// state + nonce protocol state machine with a loopback-only callback server
// and short timeout. Secrets (code_verifier, state, nonce, ssoToken) stay in
// memory only, are never logged, and are wiped on completion, cancellation,
// timeout, or error.
type SSOAuthFlow struct {
	Server        string
	Email         string
	OrgIdentifier string
	OrgName       string

	client       *Client
	authURL      string
	redirectURI  string
	allowedHosts map[string]bool
	scope        string
	expiresAt    time.Time
	pageTexts    SSOCallbackPageTexts

	lns    []net.Listener
	srv    *http.Server
	cancel context.CancelFunc
	done   chan ssoCallbackOutcome

	mu               sync.Mutex
	codeVerifier     string
	state            string
	nonce            string
	ssoToken         string
	callbackConsumed bool
	exchanged        bool
	cancelled        bool
	timedOut         bool
}

// StartSSOFlow prevalidates SSO on the server, generates fresh PKCE/state/nonce
// material, binds a loopback-only HTTP callback listener with a short timeout,
// and constructs the validated system-browser authorization URL.
func StartSSOFlow(ctx context.Context, p SSOLoginParams) (*SSOAuthFlow, error) {
	server := strings.TrimRight(strings.TrimSpace(p.Server), "/")
	if server == "" {
		return nil, ErrSSOUntrustedURL
	}
	api := NewClientWith(server, p.DeviceID, Endpoints{})
	if err := api.SetTransport(p.Transport); err != nil {
		return nil, err
	}
	api.initEndpoints(ctx)

	preval, err := api.PrevalidateSSO(ctx, p.OrgIdentifier)
	if err != nil {
		return nil, err
	}

	verifier, challenge, err := crypto.GeneratePKCE()
	if err != nil {
		return nil, err
	}
	state, err := crypto.RandomURLToken(crypto.DefaultOAuthTokenBytes)
	if err != nil {
		return nil, err
	}
	nonce, err := crypto.RandomURLToken(crypto.DefaultOAuthTokenBytes)
	if err != nil {
		return nil, err
	}

	lns, port, redirectURI, err := listenSSOLoopback(strings.TrimSpace(p.LoopbackAddr))
	if err != nil {
		return nil, err
	}
	closeAll := func() {
		for _, ln := range lns {
			_ = ln.Close()
		}
	}

	ep := api.Endpoints()
	scope := firstNonEmpty(preval.Scope, defaultSSOScope)
	authURL, err := buildSSOAuthorizeURL(server, ep, preval, ssoAuthorizeParams{
		ClientID:      ssoClientID,
		RedirectURI:   redirectURI,
		Scope:         scope,
		State:         state,
		Nonce:         nonce,
		CodeChallenge: challenge,
		OrgIdentifier: strings.TrimSpace(p.OrgIdentifier),
		Email:         NormalizeEmail(p.Email),
	})
	if err != nil {
		closeAll()
		return nil, err
	}

	timeout := p.Timeout
	if timeout <= 0 {
		timeout = DefaultSSOCallbackTimeout
	}
	if timeout > MaxSSOCallbackTimeout {
		timeout = MaxSSOCallbackTimeout
	}
	waitCtx, cancel := context.WithTimeout(context.Background(), timeout)

	allowedHosts := map[string]bool{
		"localhost:" + port: true,
		"127.0.0.1:" + port: true,
		"[::1]:" + port:     true,
	}

	flow := &SSOAuthFlow{
		Server:        server,
		Email:         NormalizeEmail(p.Email),
		OrgIdentifier: strings.TrimSpace(p.OrgIdentifier),
		OrgName:       preval.OrganizationName,
		client:        api,
		authURL:       authURL,
		redirectURI:   redirectURI,
		allowedHosts:  allowedHosts,
		scope:         scope,
		expiresAt:     time.Now().UTC().Add(timeout),
		pageTexts:     p.PageTexts.withDefaults(),
		lns:           lns,
		cancel:        cancel,
		done:          make(chan ssoCallbackOutcome, 1),
		codeVerifier:  verifier,
		state:         state,
		nonce:         nonce,
		ssoToken:      preval.Token,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", flow.handleLoopbackHTTP)
	flow.srv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	for _, ln := range lns {
		go func(l net.Listener) {
			if err := flow.srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
				flow.deliverOutcome(ssoCallbackOutcome{err: err})
			}
		}(ln)
	}
	go func() {
		<-waitCtx.Done()
		if errors.Is(waitCtx.Err(), context.DeadlineExceeded) {
			flow.mu.Lock()
			if !flow.callbackConsumed && !flow.cancelled {
				flow.timedOut = true
				flow.wipeSecretsLocked()
			}
			flow.mu.Unlock()
			flow.deliverOutcome(ssoCallbackOutcome{err: ErrSSOTimeout})
		} else {
			flow.deliverOutcome(ssoCallbackOutcome{err: ErrSSOCancelled})
		}
		flow.shutdownServer()
	}()

	return flow, nil
}

func listenSSOLoopback(overrideAddr string) ([]net.Listener, string, string, error) {
	if overrideAddr != "" {
		if err := validateLoopbackBindAddr(overrideAddr); err != nil {
			return nil, "", "", err
		}
		ln, err := net.Listen("tcp", overrideAddr)
		if err != nil {
			return nil, "", "", err
		}
		_, port, err := net.SplitHostPort(ln.Addr().String())
		if err != nil {
			_ = ln.Close()
			return nil, "", "", err
		}
		lns := []net.Listener{ln}
		// Best-effort companion loopback listener on the other IP family so
		// http://localhost:<port> succeeds immediately over IPv4 or IPv6.
		if host, _, _ := net.SplitHostPort(overrideAddr); host == "127.0.0.1" {
			if ln6, err6 := net.Listen("tcp6", "[::1]:"+port); err6 == nil {
				lns = append(lns, ln6)
			}
		}
		return lns, port, "http://localhost:" + port, nil
	}

	var lastErr error
	for _, portNum := range ssoLoopbackPorts {
		port := fmt.Sprint(portNum)
		ln4, err := net.Listen("tcp4", "127.0.0.1:"+port)
		if err != nil {
			lastErr = err
			continue
		}
		lns := []net.Listener{ln4}
		if ln6, err6 := net.Listen("tcp6", "[::1]:"+port); err6 == nil {
			lns = append(lns, ln6)
		}
		return lns, port, "http://localhost:" + port, nil
	}
	if lastErr == nil {
		lastErr = errors.New("no SSO loopback callback port available (8065-8070)")
	}
	return nil, "", "", lastErr
}

func validateLoopbackBindAddr(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return ErrSSOUntrustedURL
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	if ip == nil || !ip.IsLoopback() {
		return ErrSSOUntrustedURL
	}
	return nil
}

type ssoAuthorizeParams struct {
	ClientID      string
	RedirectURI   string
	Scope         string
	State         string
	Nonce         string
	CodeChallenge string
	OrgIdentifier string
	Email         string
}

func buildSSOAuthorizeURL(server string, ep Endpoints, preval SSOPrevalidation, p ssoAuthorizeParams) (string, error) {
	baseRaw := preval.AuthorizeURL
	if baseRaw == "" {
		baseRaw = strings.TrimRight(ep.Identity, "/") + "/connect/authorize"
	}
	validatedBase, err := ValidateSSOAuthorizeURL(baseRaw, server, ep)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(validatedBase)
	if err != nil {
		return "", ErrSSOUntrustedURL
	}
	q := u.Query()
	q.Set("client_id", p.ClientID)
	q.Set("redirect_uri", p.RedirectURI)
	q.Set("response_type", "code")
	q.Set("response_mode", "query")
	q.Set("scope", p.Scope)
	q.Set("state", p.State)
	q.Set("nonce", p.Nonce)
	q.Set("code_challenge", p.CodeChallenge)
	q.Set("code_challenge_method", crypto.PKCEMethodS256)
	if p.OrgIdentifier != "" {
		q.Set("domain_hint", p.OrgIdentifier)
	}
	if preval.Token != "" {
		q.Set("ssoToken", preval.Token)
	}
	if p.Email != "" {
		q.Set("login_hint", p.Email)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// AuthURL is the validated authorization URL to open in the system browser.
// Callers must never log this URL because it carries state, nonce, and ssoToken.
func (f *SSOAuthFlow) AuthURL() string {
	if f == nil {
		return ""
	}
	return f.authURL
}

// RedirectURI is the ephemeral loopback redirect_uri bound for this flow.
func (f *SSOAuthFlow) RedirectURI() string {
	if f == nil {
		return ""
	}
	return f.redirectURI
}

// ExpiresAt is the deadline after which the flow times out and stops listening.
func (f *SSOAuthFlow) ExpiresAt() time.Time {
	if f == nil {
		return time.Time{}
	}
	return f.expiresAt
}

// Cancel immediately aborts the SSO flow, shuts down the loopback listener,
// and wipes all ephemeral PKCE, state, nonce, and ssoToken secrets from memory.
func (f *SSOAuthFlow) Cancel() {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.cancelled = true
	f.wipeSecretsLocked()
	f.mu.Unlock()
	if f.cancel != nil {
		f.cancel()
	}
	f.deliverOutcome(ssoCallbackOutcome{err: ErrSSOCancelled})
	f.shutdownServer()
}

// Close releases the loopback server and scrubs any remaining ephemeral secrets.
func (f *SSOAuthFlow) Close() {
	if f == nil {
		return
	}
	f.mu.Lock()
	f.wipeSecretsLocked()
	f.mu.Unlock()
	if f.cancel != nil {
		f.cancel()
	}
	f.shutdownServer()
}

func (f *SSOAuthFlow) wipeSecretsLocked() {
	f.codeVerifier = ""
	f.state = ""
	f.nonce = ""
	f.ssoToken = ""
}

func (f *SSOAuthFlow) deliverOutcome(out ssoCallbackOutcome) {
	select {
	case f.done <- out:
	default:
	}
}

func (f *SSOAuthFlow) shutdownServer() {
	if f.srv != nil {
		shutCtx, shutCancel := context.WithTimeout(context.Background(), time.Second)
		_ = f.srv.Shutdown(shutCtx)
		shutCancel()
	}
	for _, ln := range f.lns {
		if ln != nil {
			_ = ln.Close()
		}
	}
}

// WaitCallback blocks until the loopback listener receives a valid callback,
// a terminal error, a timeout, or ctx cancellation.
func (f *SSOAuthFlow) WaitCallback(ctx context.Context) (string, error) {
	if f == nil {
		return "", ErrSSOCancelled
	}
	select {
	case out := <-f.done:
		return out.code, out.err
	case <-ctx.Done():
		f.Cancel()
		return "", ErrSSOCancelled
	}
}

func (f *SSOAuthFlow) handleLoopbackHTTP(w http.ResponseWriter, r *http.Request) {
	setLoopbackSecurityHeaders(w)
	// Ignore unrelated browser probes (e.g. /favicon.ico) without failing the flow.
	if r.URL.Path != "/" && r.URL.Path != "" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = io.WriteString(w, renderLoopbackHTML(f.pageTexts.Title, f.pageTexts.ErrorHead, f.pageTexts.ErrorBody))
		return
	}
	if !isValidLoopbackRequest(r, f.allowedHosts) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, renderLoopbackHTML(f.pageTexts.Title, f.pageTexts.ErrorHead, f.pageTexts.ErrorBody))
		return
	}

	rawURL := "http://" + r.Host + r.URL.RequestURI()
	code, err := f.AcceptCallback(rawURL)
	if err != nil {
		if errors.Is(err, ErrSSODuplicateCallback) || errors.Is(err, ErrSSOTimeout) {
			w.WriteHeader(http.StatusGone)
			_, _ = io.WriteString(w, renderLoopbackHTML(f.pageTexts.Title, f.pageTexts.ExpiredHead, f.pageTexts.ExpiredBody))
			return
		}
		if errors.Is(err, ErrSSOCancelled) {
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, renderLoopbackHTML(f.pageTexts.Title, f.pageTexts.ErrorHead, f.pageTexts.ErrorBody))
			f.deliverOutcome(ssoCallbackOutcome{err: ErrSSOCancelled})
			go f.shutdownServer()
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, renderLoopbackHTML(f.pageTexts.Title, f.pageTexts.ErrorHead, f.pageTexts.ErrorBody))
		f.deliverOutcome(ssoCallbackOutcome{err: err})
		go f.shutdownServer()
		return
	}

	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, renderLoopbackHTML(f.pageTexts.Title, f.pageTexts.SuccessHead, f.pageTexts.SuccessBody))
	f.deliverOutcome(ssoCallbackOutcome{code: code})
	go f.shutdownServer()
}

func setLoopbackSecurityHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
}

func isValidLoopbackRequest(r *http.Request, allowedHosts map[string]bool) bool {
	if r == nil {
		return false
	}
	// Exact Host match prevents DNS rebinding attacks.
	if !allowedHosts[strings.ToLower(strings.TrimSpace(r.Host))] {
		return false
	}
	// Remote peer must be a loopback address.
	if r.RemoteAddr != "" {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			host = r.RemoteAddr
		}
		ip := net.ParseIP(strings.TrimSpace(host))
		if ip == nil || !ip.IsLoopback() {
			return false
		}
	}
	// Reject cross-origin browser fetch/XHR attempts while permitting top-level
	// browser redirects (which omit Origin or set it to "null").
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" && origin != "null" {
		return false
	}
	if mode := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Mode"))); mode != "" && mode != "navigate" && mode != "nested-navigate" {
		return false
	}
	return true
}

func renderLoopbackHTML(title, heading, body string) string {
	return "<!doctype html><html><head><meta charset=\"utf-8\"><title>" +
		html.EscapeString(title) +
		"</title><style>body{font-family:-apple-system,BlinkMacSystemFont,\"Segoe UI\",sans-serif;margin:0;padding:48px 24px;background:#f8fafc;color:#0f172a;text-align:center}main{max-width:420px;margin:0 auto;background:#fff;border:1px solid #e2e8f0;border-radius:14px;padding:28px 24px}h1{font-size:18px;margin:0 0 8px}p{font-size:14px;color:#475569;margin:0;line-height:1.5}</style></head><body><main><h1>" +
		html.EscapeString(heading) +
		"</h1><p>" +
		html.EscapeString(body) +
		"</p></main></body></html>"
}

// AcceptCallback validates a callback URL against this flow's exact loopback
// redirect_uri, active timeout, single-use state, constant-time OAuth state,
// optional callback nonce, and authorization code syntax. Arbitrary URLs,
// replayed callbacks, and mismatched state/nonce values are rejected without
// ever advancing to token exchange.
func (f *SSOAuthFlow) AcceptCallback(rawURL string) (string, error) {
	if f == nil {
		return "", ErrSSOCancelled
	}
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.User != nil {
		return "", ErrSSOUntrustedURL
	}
	if !strings.EqualFold(u.Scheme, "http") || !f.allowedHosts[strings.ToLower(u.Host)] || (u.Path != "" && u.Path != "/") {
		return "", ErrSSOUntrustedURL
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.cancelled {
		return "", ErrSSOCancelled
	}
	if f.timedOut || (!f.expiresAt.IsZero() && time.Now().UTC().After(f.expiresAt)) {
		f.timedOut = true
		f.wipeSecretsLocked()
		return "", ErrSSOTimeout
	}
	if f.callbackConsumed {
		return "", ErrSSODuplicateCallback
	}
	if f.state == "" {
		return "", ErrSSODuplicateCallback
	}

	q := u.Query()
	gotState := q.Get("state")
	if gotState == "" || !crypto.ConstTimeEqual([]byte(gotState), []byte(f.state)) {
		f.callbackConsumed = true
		f.wipeSecretsLocked()
		return "", ErrSSOInvalidState
	}

	// If the provider echoed nonce in the callback query, verify it strictly.
	if gotNonce := q.Get("nonce"); gotNonce != "" {
		if f.nonce == "" || !crypto.ConstTimeEqual([]byte(gotNonce), []byte(f.nonce)) {
			f.callbackConsumed = true
			f.wipeSecretsLocked()
			return "", ErrSSOInvalidNonce
		}
	}

	if errCode := strings.TrimSpace(q.Get("error")); errCode != "" {
		f.callbackConsumed = true
		f.wipeSecretsLocked()
		return "", classifySSOCallbackError(errCode)
	}

	code := strings.TrimSpace(q.Get("code"))
	if !validSSOAuthCode(code) {
		f.callbackConsumed = true
		f.wipeSecretsLocked()
		return "", ErrSSOInvalidCallback
	}

	// Consume callback so duplicate/replayed callbacks are rejected, while
	// keeping codeVerifier and nonce for the single ExchangeCode call.
	f.callbackConsumed = true
	f.state = ""
	f.ssoToken = ""
	return code, nil
}

func validSSOAuthCode(code string) bool {
	if code == "" || len(code) > 4096 {
		return false
	}
	for i := range len(code) {
		if code[i] < 0x21 || code[i] > 0x7e {
			return false
		}
	}
	return true
}

func classifySSOCallbackError(code string) error {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "access_denied", "user_cancelled", "user_canceled", "cancelled", "canceled", "login_required", "interaction_required":
		return ErrSSOCancelled
	case "invalid_client", "unauthorized_client", "invalid_scope", "unsupported_response_type", "invalid_request":
		return ErrSSOOrgMisconfigured
	default:
		return ErrSSOCallbackFailed
	}
}

// ExchangeCode trades a validated authorization code + PKCE code_verifier at
// POST /identity/connect/token without any embedded client_secret. If the
// server returns an id_token (or a JWT access_token with a nonce claim), the
// OIDC nonce is verified in constant time before accepting the response.
func (f *SSOAuthFlow) ExchangeCode(ctx context.Context, code string, opts SSOExchangeOptions) (*SSOResult, error) {
	if f == nil {
		return nil, ErrSSOCancelled
	}
	if !validSSOAuthCode(code) {
		return nil, ErrSSOInvalidCallback
	}

	f.mu.Lock()
	if f.cancelled {
		f.mu.Unlock()
		return nil, ErrSSOCancelled
	}
	if f.timedOut {
		f.mu.Unlock()
		return nil, ErrSSOTimeout
	}
	if f.exchanged || f.codeVerifier == "" {
		f.mu.Unlock()
		return nil, ErrSSODuplicateCallback
	}
	verifier := f.codeVerifier
	expectedNonce := f.nonce
	f.mu.Unlock()

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("code_verifier", verifier)
	form.Set("redirect_uri", f.redirectURI)
	form.Set("client_id", ssoClientID)
	form.Set("scope", f.scope)
	form.Set("deviceType", fmt.Sprint(deviceType()))
	form.Set("deviceIdentifier", f.client.DeviceID())
	form.Set("deviceName", "vanguard")

	if opts.TwoFactor != nil {
		if err := validateTwoFactor(*opts.TwoFactor); err != nil {
			return nil, err
		}
		tok, err := prepareTwoFactorToken(opts.TwoFactor.Provider, opts.TwoFactor.Code)
		if err != nil {
			return nil, err
		}
		form.Set("twoFactorProvider", opts.TwoFactor.Provider)
		form.Set("twoFactorToken", tok)
		if opts.TwoFactor.Remember {
			form.Set("twoFactorRemember", "1")
		} else {
			form.Set("twoFactorRemember", "0")
		}
	}
	if strings.TrimSpace(opts.NewDeviceOTP) != "" {
		cleanOTP, err := validateNewDeviceOTP(opts.NewDeviceOTP)
		if err != nil {
			return nil, err
		}
		form.Set("newDeviceOtp", cleanOTP)
	}

	tok, err := f.client.tokenExchange(ctx, form)
	if err != nil {
		// Preserve PKCE verifier ONLY for an interactive 2FA or new-device OTP
		// retry on the same authorization code; scrub on all other failures.
		if _, is2FA := IsTwoFactorChallenge(err); is2FA {
			return nil, err
		}
		if _, isND := IsNewDeviceChallenge(err); isND {
			return nil, err
		}
		f.mu.Lock()
		f.exchanged = true
		f.wipeSecretsLocked()
		f.mu.Unlock()
		f.client.ClearTokens()
		return nil, classifySSOTokenExchangeError(err)
	}

	// Token exchange succeeded: consume and wipe ephemeral OAuth secrets now.
	f.mu.Lock()
	f.exchanged = true
	f.wipeSecretsLocked()
	f.mu.Unlock()

	if err := verifyOIDCNonce(tok, expectedNonce); err != nil {
		f.client.ClearTokens()
		return nil, err
	}

	return f.resolveSSODecryption(ctx, tok, opts.DeviceKey)
}

func classifySSOTokenExchangeError(err error) error {
	var ae *APIError
	if !errors.As(err, &ae) {
		return err
	}
	msg := strings.ToLower(strings.TrimSpace(ae.Message + " " + ae.Code))
	if ae.Code == "unsupported_grant_type" || strings.Contains(msg, "sso is not enabled") || strings.Contains(msg, "sso disabled") {
		return ErrSSOUnsupported
	}
	if ae.Code == "invalid_client" || ae.Code == "unauthorized_client" {
		return ErrSSOOrgMisconfigured
	}
	return err
}

func verifyOIDCNonce(tok *tokenResponse, expectedNonce string) error {
	if tok == nil || expectedNonce == "" {
		return nil
	}
	// If the server returned an OIDC id_token, it MUST parse as a JWT and carry
	// the exact nonce we sent on /connect/authorize.
	if strings.TrimSpace(tok.IDToken) != "" {
		claims, err := crypto.ParseJWTClaims(tok.IDToken)
		if err != nil || claims.Nonce == "" {
			return ErrSSOInvalidNonce
		}
		if !crypto.ConstTimeEqual([]byte(claims.Nonce), []byte(expectedNonce)) {
			return ErrSSOInvalidNonce
		}
	}
	// If access_token is a JWT that carries a nonce claim, verify it too.
	if claims, err := crypto.ParseJWTClaims(tok.AccessToken); err == nil && claims.Nonce != "" {
		if !crypto.ConstTimeEqual([]byte(claims.Nonce), []byte(expectedNonce)) {
			return ErrSSOInvalidNonce
		}
	}
	return nil
}

func (f *SSOAuthFlow) resolveSSODecryption(ctx context.Context, tok *tokenResponse, deviceKey []byte) (*SSOResult, error) {
	if tok == nil || strings.TrimSpace(tok.AccessToken) == "" {
		f.client.ClearTokens()
		return nil, ErrSSOInvalidKeyMaterial
	}

	userID, email, name := extractSSOIdentity(tok, f.Email)
	var expiry time.Time
	if tok.ExpiresIn > 0 {
		expiry = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}

	// Path 1: Enterprise Key Connector (fetches 32-byte master key over TLS
	// using the SSO access token, then unwraps the server's encrypted user key).
	if kcURL := tok.keyConnectorURL(); kcURL != "" && !tok.hasMasterPassword() {
		sess, err := f.unlockViaKeyConnector(ctx, kcURL, tok, userID, email, name, expiry)
		if err != nil {
			f.client.ClearTokens()
			return nil, err
		}
		return &SSOResult{Method: SSODecryptionKeyConnector, Session: sess}, nil
	}

	// Path 2: Trusted Device Encryption with local deviceKey available.
	if tok.UserDecryptionOptions != nil && tok.UserDecryptionOptions.TrustedDeviceOption != nil {
		tdo := tok.UserDecryptionOptions.TrustedDeviceOption
		if tdo.EncryptedPrivateKey != "" && tdo.EncryptedUserKey != "" && len(deviceKey) == 64 {
			sess, err := f.unlockViaTrustedDevice(tok, tdo.EncryptedPrivateKey, tdo.EncryptedUserKey, deviceKey, userID, email, name, expiry)
			if err != nil {
				f.client.ClearTokens()
				return nil, err
			}
			return &SSOResult{Method: SSODecryptionTrustedDevice, Session: sess}, nil
		}
	}

	// Path 3: Master Password Unlock (standard Vaultwarden OIDC & Bitwarden SSO
	// with master password). Tokens stay in memory only until the user unlocks.
	wrappedKey := tok.encryptedUserKey()
	if tok.hasMasterPassword() && wrappedKey != "" {
		kdf := tok.kdfParams()
		if kdf.Iterations <= 0 && email != "" {
			if preKDF, err := f.client.prelogin(ctx, email); err == nil {
				kdf = preKDF
			}
		}
		pending := &SSOPendingUnlock{
			Server:             f.Server,
			Email:              email,
			Name:               name,
			UserID:             userID,
			OrgIdentifier:      f.OrgIdentifier,
			KDF:                kdf,
			Salt:               tok.masterPasswordSalt(email),
			HasMasterPassword:  true,
			ForcePasswordReset: tok.ForcePasswordReset || tok.ResetMasterPassword,
			client:             f.client,
			accessToken:        tok.AccessToken,
			refreshToken:       tok.RefreshToken,
			twoFactorToken:     strings.TrimSpace(tok.TwoFactorToken),
			tokenExpiry:        expiry,
			encUserKey:         wrappedKey,
			encPrivateKey:      tok.privateKey(),
			accountKeys:        tok.AccountKeys.Clone(),
			userKeyID:          tok.userKeyID(),
		}
		if tok.UserDecryptionOptions != nil && tok.UserDecryptionOptions.TrustedDeviceOption != nil {
			pending.HasAdminApproval = tok.UserDecryptionOptions.TrustedDeviceOption.HasAdminApproval
			pending.HasLoginApprovingDevice = tok.UserDecryptionOptions.TrustedDeviceOption.HasLoginApprovingDevice
		}
		return &SSOResult{Method: SSODecryptionMasterPassword, PendingUnlock: pending}, nil
	}

	// Path 4: Device approval / admin approval required (never bypass!).
	if tok.UserDecryptionOptions != nil && tok.UserDecryptionOptions.TrustedDeviceOption != nil {
		tdo := tok.UserDecryptionOptions.TrustedDeviceOption
		if tdo.HasLoginApprovingDevice || tdo.HasAdminApproval || tdo.EncryptedPrivateKey != "" {
			f.client.ClearTokens()
			return nil, ErrSSODeviceApprovalRequired
		}
	}

	f.client.ClearTokens()
	return nil, ErrSSOInvalidKeyMaterial
}

func extractSSOIdentity(tok *tokenResponse, fallbackEmail string) (userID, email, name string) {
	email = NormalizeEmail(fallbackEmail)
	for _, jwtStr := range []string{tok.IDToken, tok.AccessToken} {
		if claims, err := crypto.ParseJWTClaims(jwtStr); err == nil {
			if userID == "" && claims.Subject != "" {
				userID = claims.Subject
			}
			if email == "" && claims.Email != "" {
				email = NormalizeEmail(claims.Email)
			}
			if name == "" && claims.Name != "" {
				name = claims.Name
			}
		}
	}
	return userID, email, name
}

func (f *SSOAuthFlow) unlockViaKeyConnector(ctx context.Context, kcURL string, tok *tokenResponse, userID, email, name string, expiry time.Time) (*Session, error) {
	validatedURL, err := ValidateKeyConnectorURL(kcURL, f.Server)
	if err != nil {
		return nil, err
	}
	wrappedUserKey := tok.encryptedUserKey()
	if wrappedUserKey == "" {
		return nil, ErrSSOInvalidKeyMaterial
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, validatedURL+"/user-keys", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	req.Header.Set("Bitwarden-Client-Version", clientVersion)
	req.Header.Set("Device-Type", fmt.Sprint(deviceType()))

	// Use the client's transport (CA trust + host-scoped reverse proxy headers;
	// TransportOptions already scopes proxy headers strictly to the server host).
	resp, err := f.client.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach key connector: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseAPIError(resp.StatusCode, data)
	}
	var kcResp struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(data, &kcResp); err != nil || strings.TrimSpace(kcResp.Key) == "" {
		return nil, ErrSSOInvalidKeyMaterial
	}
	rawKey, err := base64.StdEncoding.DecodeString(strings.TrimSpace(kcResp.Key))
	if err != nil || len(rawKey) != 32 {
		clear(rawKey)
		return nil, ErrSSOInvalidKeyMaterial
	}
	defer clear(rawKey)

	enc, mac := crypto.StretchMasterKey(rawKey)
	defer clear(enc)
	defer clear(mac)

	userKey, err := unwrapUserKeyBytes(wrappedUserKey, enc, mac, ErrSSOInvalidKeyMaterial)
	if err != nil {
		return nil, err
	}
	defer clear(userKey)
	sym, err := crypto.ValidateEncodedUserKey(userKey)
	if err != nil {
		return nil, ErrSSOInvalidKeyMaterial
	}
	if privKey := tok.privateKey(); privKey != "" {
		plainPriv, perr := sym.UnwrapPrivateKey(privKey)
		if perr != nil {
			sym.Clear()
			if errors.Is(perr, crypto.ErrUnsupportedV2Encryption) {
				return nil, ErrUnsupportedV2Encryption
			}
			return nil, ErrSSOInvalidKeyMaterial
		}
		clear(plainPriv)
	}

	s := &Session{
		API:                 f.client,
		Email:               email,
		UserID:              userID,
		Name:                name,
		AuthMethod:          "sso",
		SSOOrgIdentifier:    f.OrgIdentifier,
		NoMasterPassword:    true,
		KDF:                 tok.kdfParams(),
		EncryptedUserKey:    wrappedUserKey,
		EncryptedPrivateKey: tok.privateKey(),
		AccountKeys:         tok.AccountKeys.Clone(),
		UserKeyID:           tok.userKeyID(),
		AccessToken:         tok.AccessToken,
		RefreshToken:        tok.RefreshToken,
		TwoFactorToken:      strings.TrimSpace(tok.TwoFactorToken),
		tokenExpiry:         expiry,
	}
	if verr := s.verifyAndLoadV2StateLocked(sym); verr != nil {
		sym.Clear()
		if errors.Is(verr, ErrUnsupportedV2Encryption) {
			return nil, ErrUnsupportedV2Encryption
		}
		return nil, ErrSSOInvalidKeyMaterial
	}
	s.setUserKeyLocked(userKey, sym)
	s.WireClient()
	s.API.SetTokens(s.AccessToken, s.RefreshToken)
	if sealed, serr := s.SealTokens(); serr == nil {
		s.EncryptedTokens = sealed
	}
	return s, nil
}

func (f *SSOAuthFlow) unlockViaTrustedDevice(tok *tokenResponse, encDevicePrivKey, encDeviceUserKey string, deviceKey []byte, userID, email, name string, expiry time.Time) (*Session, error) {
	if len(deviceKey) != 64 {
		return nil, ErrSSOInvalidKeyMaterial
	}
	privDER, err := crypto.DecryptBytes(encDevicePrivKey, deviceKey[:32], deviceKey[32:])
	if err != nil {
		return nil, ErrSSOInvalidKeyMaterial
	}
	defer clear(privDER)
	priv, err := crypto.ParsePrivateKey(privDER)
	if err != nil {
		return nil, ErrSSOInvalidKeyMaterial
	}
	defer crypto.ZeroRSAPrivateKey(priv)

	userKey, err := crypto.DecryptRSA(encDeviceUserKey, priv)
	if err != nil {
		clear(userKey)
		return nil, ErrSSOInvalidKeyMaterial
	}
	defer clear(userKey)
	sym, err := crypto.ValidateEncodedUserKey(userKey)
	if err != nil {
		return nil, ErrSSOInvalidKeyMaterial
	}
	if privKey := tok.privateKey(); privKey != "" {
		plainPriv, perr := sym.UnwrapPrivateKey(privKey)
		if perr != nil {
			sym.Clear()
			if errors.Is(perr, crypto.ErrUnsupportedV2Encryption) {
				return nil, ErrUnsupportedV2Encryption
			}
			return nil, ErrSSOInvalidKeyMaterial
		}
		clear(plainPriv)
	}

	s := &Session{
		API:                 f.client,
		Email:               email,
		UserID:              userID,
		Name:                name,
		AuthMethod:          "sso",
		SSOOrgIdentifier:    f.OrgIdentifier,
		NoMasterPassword:    !tok.hasMasterPassword(),
		KDF:                 tok.kdfParams(),
		EncryptedUserKey:    tok.encryptedUserKey(),
		EncryptedPrivateKey: tok.privateKey(),
		AccountKeys:         tok.AccountKeys.Clone(),
		UserKeyID:           tok.userKeyID(),
		AccessToken:         tok.AccessToken,
		RefreshToken:        tok.RefreshToken,
		TwoFactorToken:      strings.TrimSpace(tok.TwoFactorToken),
		tokenExpiry:         expiry,
	}
	if verr := s.verifyAndLoadV2StateLocked(sym); verr != nil {
		sym.Clear()
		if errors.Is(verr, ErrUnsupportedV2Encryption) {
			return nil, ErrUnsupportedV2Encryption
		}
		return nil, ErrSSOInvalidKeyMaterial
	}
	s.setUserKeyLocked(userKey, sym)
	s.WireClient()
	s.API.SetTokens(s.AccessToken, s.RefreshToken)
	if sealed, serr := s.SealTokens(); serr == nil {
		s.EncryptedTokens = sealed
	}
	return s, nil
}
