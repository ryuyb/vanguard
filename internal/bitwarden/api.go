package bitwarden

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"vanguard/internal/crypto"
)

// clientVersion is the version this app tells the server it is. Vaultwarden
// reads the Bitwarden-Client-Version header on every log-in and version 2
// accounts refuse clients older than 2026.10.
const clientVersion = "2026.12.0"

// Endpoints are the base URLs the server answers on: the Bitwarden config
// endpoint names them, and a server that has no config falls back to the
// paths Vaultwarden mounts its routes on.
type Endpoints struct {
	API           string `json:"api"`
	Identity      string `json:"identity"`
	Notifications string `json:"notifications"`
	Vault         string `json:"vault,omitempty"`
	Icons         string `json:"icons,omitempty"`
	SSO           string `json:"sso,omitempty"`
}

func defaultEndpoints(server string) Endpoints {
	return Endpoints{
		API:           server + "/api",
		Identity:      server + "/identity",
		Notifications: server + "/notifications",
		Vault:         server,
		Icons:         server + "/icons",
	}
}

// APIError is an error the server answered with: its HTTP status and the
// message it put in the body.
type APIError struct {
	Status  int
	Message string
	// Code is the `error` field of a token error, as "invalid_grant", and
	// TwoFactor lists the providers when the log-in needs a second step.
	// TwoFactorProviders2 carries each provider's challenge data (for
	// provider "1" the masked email address the code goes to).
	Code                string
	TwoFactor           []string
	TwoFactorProviders2 map[string]json.RawMessage
}

func (e *APIError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Code != "" {
		return e.Code
	}
	return fmt.Sprintf("server answered %d", e.Status)
}

// ErrorMessage is the text an error is shown as.
func ErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// IsAuthRejected reports whether err is a server rejection of the session's
// tokens (401 Unauthorized or 400 invalid_grant), meaning re-login is needed.
func IsAuthRejected(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	return ae.Status == http.StatusUnauthorized || (ae.Status == http.StatusBadRequest && ae.Code == "invalid_grant")
}

// ErrUnsupportedV2Encryption reports a Bitwarden V2 COSE-encrypted key or
// EncString (type 7) that this version cannot decrypt yet.
var ErrUnsupportedV2Encryption = crypto.ErrUnsupportedV2Encryption

// IsNetworkError reports whether err failed before receiving an HTTP response
// from the server (offline, DNS failure, refused connection, timeout).
func IsNetworkError(err error) bool {
	if err == nil || errors.Is(err, ErrUnsupportedV2Encryption) {
		return false
	}
	var ae *APIError
	return !errors.As(err, &ae)
}

// Client talks to one server for one session: the tokens it adds to
// requests, the device it says it is, and the base URLs it calls.
type Client struct {
	server    string
	ep        Endpoints
	http      *http.Client
	transport TransportOptions
	deviceID  string
	// serverVersion is the Bitwarden API version /api/config reported
	// (empty when it did not answer or named none). archiveFeatureKnown /
	// archiveSupported track the pm-19148-innovation-archive feature flag.
	serverName             string
	serverVersion          string
	featureStates          map[string]bool
	archiveFeatureKnown    bool
	archiveSupported       bool
	pendingAuthReqFallback bool
	authReqUnsupported     bool
	devicesUnsupported     bool
	// mu guards access and refresh when a goroutine refreshes the token
	// while another request is being sent.
	mu      sync.Mutex
	access  string
	refresh string
	// onUnauthorized runs when a request is answered 401: the session
	// marks its token for refresh.
	onUnauthorized func()
}

// SetTokens stores the tokens a log-in or refresh answered with.
func (c *Client) SetTokens(access, refresh string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if access != "" {
		c.access = access
	}
	if refresh != "" {
		c.refresh = refresh
	}
}

// ClearTokens forgets any in-memory tokens held by the client.
func (c *Client) ClearTokens() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.access = ""
	c.refresh = ""
}

// currentAccess is the access token to send.
func (c *Client) currentAccess() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.access
}

func (c *Client) currentRefresh() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refresh
}

// DeviceID is the stable identifier this client sends on login.
func (c *Client) DeviceID() string { return c.deviceID }

// Endpoints are the API, identity, notifications, vault, and icons URLs the
// client calls.
func (c *Client) Endpoints() Endpoints {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ep
}

func (c *Client) iconsBaseURL() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ep.Icons != "" {
		return c.ep.Icons
	}
	if c.server != "" {
		return strings.TrimRight(c.server, "/") + "/icons"
	}
	return ""
}

func NewClient(server string) *Client {
	return NewClientWith(server, "", Endpoints{})
}

// SetTransport configures how the client reaches its server: extra request
// headers for a reverse proxy in front of it, and a private CA to trust. An
// invalid option is returned as an error and leaves the client as it was.
func (c *Client) SetTransport(o TransportOptions) error {
	if o.IsZero() {
		c.transport = TransportOptions{}
		c.http = &http.Client{Timeout: 30 * time.Second}
		return nil
	}
	if err := o.Validate(); err != nil {
		return err
	}
	hc, err := o.httpClient(c.server, 30*time.Second)
	if err != nil {
		return err
	}
	c.transport = TransportOptions{Headers: cloneHeaders(o.Headers), CACertPEM: o.CACertPEM}
	c.http = hc
	return nil
}

// Transport are the options this client was configured with.
func (c *Client) Transport() TransportOptions { return c.transport }

// HTTPClient is the client the API calls and the push socket dial with.
func (c *Client) HTTPClient() *http.Client { return c.http }

func cloneHeaders(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	maps.Copy(out, in)
	return out
}

// NewClientWith builds a client with a persisted device ID and discovered
// endpoints, falling back to a new random ID or default paths for empty values.
func NewClientWith(server, deviceID string, ep Endpoints) *Client {
	def := defaultEndpoints(server)
	if ep.API == "" {
		ep.API = def.API
	}
	if ep.Identity == "" {
		ep.Identity = def.Identity
	}
	if ep.Notifications == "" {
		ep.Notifications = def.Notifications
	}
	if ep.Vault == "" {
		ep.Vault = def.Vault
	}
	if ep.Icons == "" {
		ep.Icons = def.Icons
	}
	if deviceID == "" {
		deviceID = crypto.RandomID()
	}
	return &Client{
		server:   server,
		ep:       ep,
		http:     &http.Client{Timeout: 30 * time.Second},
		deviceID: deviceID,
	}
}

// initEndpoints reads the server's config for the URLs it answers on; a
// server that does not answer leaves the default paths.
func (c *Client) initEndpoints(ctx context.Context) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.server+"/api/config", nil)
	if err != nil {
		return
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var cfg struct {
		Version       string          `json:"version"`
		FeatureStates map[string]bool `json:"featureStates"`
		Server        struct {
			Name string `json:"name"`
		} `json:"server"`
		Environment struct {
			API           string `json:"api"`
			Identity      string `json:"identity"`
			Notifications string `json:"notifications"`
			Vault         string `json:"vault"`
			Icons         string `json:"icons"`
			SSO           string `json:"sso"`
		} `json:"environment"`
	}
	if json.NewDecoder(resp.Body).Decode(&cfg) != nil {
		return
	}
	c.mu.Lock()
	c.serverName = strings.TrimSpace(cfg.Server.Name)
	c.serverVersion = cfg.Version
	if len(cfg.FeatureStates) > 0 {
		c.featureStates = make(map[string]bool, len(cfg.FeatureStates))
		maps.Copy(c.featureStates, cfg.FeatureStates)
	}
	if supported, ok := cfg.FeatureStates["pm-19148-innovation-archive"]; ok {
		c.archiveFeatureKnown = true
		c.archiveSupported = supported
	}
	if cfg.Environment.API != "" {
		c.ep.API = strings.TrimRight(cfg.Environment.API, "/")
	}
	if cfg.Environment.Identity != "" {
		c.ep.Identity = strings.TrimRight(cfg.Environment.Identity, "/")
	}
	if cfg.Environment.Notifications != "" {
		c.ep.Notifications = strings.TrimRight(cfg.Environment.Notifications, "/")
	}
	if cfg.Environment.Vault != "" {
		c.ep.Vault = strings.TrimRight(cfg.Environment.Vault, "/")
	}
	if cfg.Environment.Icons != "" {
		c.ep.Icons = strings.TrimRight(cfg.Environment.Icons, "/")
	}
	if cfg.Environment.SSO != "" {
		c.ep.SSO = strings.TrimRight(cfg.Environment.SSO, "/")
	}
	c.mu.Unlock()
}

// supportsImportFolderIDs reports whether POST /api/ciphers/import reuses an
// existing folder by the id it is sent. Vaultwarden 1.31.0 (API version
// 2024.2.0) added that; 1.30.5 (2023.9.1) ignores the id and creates a
// duplicate folder for every one sent, so an import there cannot place a
// cipher into a folder that already exists. A server that did not name a
// version is assumed current.
func (c *Client) currentServerVersion() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.serverVersion
}

func (c *Client) supportsImportFolderIDs() bool {
	parts, ok := parseAPIVersion(c.currentServerVersion())
	if !ok {
		return true
	}
	return parts[0] > 2024 || (parts[0] == 2024 && (parts[1] > 2 || (parts[1] == 2 && parts[2] >= 0)))
}

// supportsV2PasswordRegistration reports whether the server advertised
// pm-27278-v2-password-registration=true in /api/config featureStates.
func (c *Client) supportsV2PasswordRegistration() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.featureStates["pm-27278-v2-password-registration"]
}

// ensureAPIVersion reads the server's API version from /api/config when it is
// not known yet (for example after restoring a locked session offline), so
// version-dependent request shapes are chosen correctly.
func (c *Client) ensureAPIVersion(ctx context.Context) {
	c.mu.Lock()
	known := c.serverVersion != ""
	c.mu.Unlock()
	if known {
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.server+"/api/config", nil)
	if err != nil {
		return
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	var cfg struct {
		Version       string          `json:"version"`
		FeatureStates map[string]bool `json:"featureStates"`
		Server        struct {
			Name string `json:"name"`
		} `json:"server"`
		Environment struct {
			Icons string `json:"icons"`
			SSO   string `json:"sso"`
		} `json:"environment"`
	}
	if json.NewDecoder(resp.Body).Decode(&cfg) == nil {
		c.mu.Lock()
		if cfg.Server.Name != "" {
			c.serverName = strings.TrimSpace(cfg.Server.Name)
		}
		if cfg.Version != "" {
			c.serverVersion = cfg.Version
		}
		if len(cfg.FeatureStates) > 0 {
			if c.featureStates == nil {
				c.featureStates = make(map[string]bool, len(cfg.FeatureStates))
			}
			maps.Copy(c.featureStates, cfg.FeatureStates)
		}
		if supported, ok := cfg.FeatureStates["pm-19148-innovation-archive"]; ok {
			c.archiveFeatureKnown = true
			c.archiveSupported = supported
		}
		if cfg.Environment.Icons != "" {
			c.ep.Icons = strings.TrimRight(cfg.Environment.Icons, "/")
		}
		if cfg.Environment.SSO != "" {
			c.ep.SSO = strings.TrimRight(cfg.Environment.SSO, "/")
		}
		c.mu.Unlock()
	}
}

// supportsAccountKeyWrapping reports whether the server accepts the
// authenticationData/unlockData shape for account key changes. Vaultwarden
// 1.35.0 (API 2025.12.0) added it; older servers (1.30.5, API 2023.9.1)
// want flat fields. A server that did not name a version is assumed current.
func (c *Client) supportsAccountKeyWrapping() bool {
	parts, ok := parseAPIVersion(c.currentServerVersion())
	if !ok {
		return true
	}
	return parts[0] > 2025 || (parts[0] == 2025 && parts[1] >= 12)
}

// supportsNewCipherTypes reports whether the server stores the dedicated
// bank account, driver's license and passport cipher types (6, 7 and 8).
// Vaultwarden 1.37.5 (API 2026.6.0) does; 1.30.5 (API 2023.9.1) answers
// "Invalid type". A server that did not name a version is assumed current.
func (c *Client) supportsNewCipherTypes() bool {
	parts, ok := parseAPIVersion(c.currentServerVersion())
	if !ok {
		return true
	}
	return parts[0] > 2026 || (parts[0] == 2026 && (parts[1] > 6 || (parts[1] == 6 && parts[2] >= 0)))
}

// SupportsArchive reports whether the server supports archiving ciphers via
// PUT /api/ciphers/{id}/archive and /ciphers/archive. Vaultwarden 1.36.0+
// (including 1.37.5, API 2026.6.0) advertises featureStates["pm-19148-innovation-archive"];
// older servers (1.30.5, API 2023.9.1) do not expose archive endpoints.
// A server that did not report feature flags or a version is assumed capable
// until an archive route answers 404/422.
func (c *Client) SupportsArchive() bool {
	c.mu.Lock()
	known, supported, ver := c.archiveFeatureKnown, c.archiveSupported, c.serverVersion
	c.mu.Unlock()
	if known {
		return supported
	}
	parts, ok := parseAPIVersion(ver)
	if !ok {
		return true
	}
	return parts[0] > 2026 || (parts[0] == 2026 && parts[1] >= 4)
}

func (c *Client) isArchiveKnownSupported() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.archiveFeatureKnown && c.archiveSupported
}

func (c *Client) markArchiveUnsupported() {
	c.mu.Lock()
	c.archiveFeatureKnown = true
	c.archiveSupported = false
	c.mu.Unlock()
}

// parseAPIVersion splits a Bitwarden API version string ("2026.6.0") into
// major, minor and patch numbers.
func parseAPIVersion(v string) ([3]int, bool) {
	var out [3]int
	if strings.TrimSpace(v) == "" {
		return out, false
	}
	fields := strings.Split(v, ".")
	if len(fields) < 2 {
		return out, false
	}
	for i := range 3 {
		if i >= len(fields) {
			break
		}
		n, err := strconv.Atoi(fields[i])
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// deviceType is the Bitwarden device type for this platform.
func deviceType() int {
	switch platformOS() {
	case "windows":
		return 6
	case "linux":
		return 8
	}
	return 7 // macOS desktop
}

// do sends a request and decodes a JSON answer into out. A non-2xx answer
// becomes an *apiError carrying the server's message.
func (c *Client) do(ctx context.Context, method, rawURL string, body any, headers map[string]string, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, rawURL, reader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Bitwarden-Client-Version", clientVersion)
	req.Header.Set("Device-Type", fmt.Sprint(deviceType()))
	if tok := c.currentAccess(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach the server: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized && c.onUnauthorized != nil {
		c.onUnauthorized()
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseAPIError(resp.StatusCode, data)
	}
	if out == nil {
		return nil
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("unexpected server answer: %w", err)
	}
	return nil
}

// parseAPIError turns an error body into an *apiError: Vaultwarden answers
// with a message, validationErrors, or a token error's error_description.
func parseAPIError(status int, data []byte) *APIError {
	e := &APIError{Status: status}
	var body struct {
		Message          string `json:"message"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
		ErrorModel       *struct {
			Message string `json:"message"`
		} `json:"errorModel"`
		Validation      map[string][]string        `json:"validationErrors"`
		TwoFactor       json.RawMessage            `json:"TwoFactorProviders"`
		TwoFactorModels map[string]json.RawMessage `json:"TwoFactorProviders2"`
	}
	if json.Unmarshal(data, &body) == nil {
		e.Code = body.Error
		e.Message = body.Message
		if e.Message == "" && body.ErrorModel != nil {
			e.Message = body.ErrorModel.Message
		}
		if e.Message == "" {
			e.Message = body.ErrorDescription
		}
		if e.Message == "" {
			for _, msgs := range body.Validation {
				if len(msgs) > 0 {
					e.Message = msgs[0]
					break
				}
			}
		}
		e.TwoFactor = parseTwoFactorProviders(body.TwoFactor)
		e.TwoFactorProviders2 = body.TwoFactorModels
	}
	if e.Message == "" && e.Code == "" {
		text := strings.TrimSpace(string(data))
		if len(text) > 200 {
			text = text[:200]
		}
		e.Message = text
	}
	return e
}

// parseTwoFactorProviders reads the provider ids out of the token
// endpoint's TwoFactorProviders list. Vaultwarden versions disagree on the
// element type: current ones send strings ("0"), 1.30.5 and earlier send
// numbers (0), and both are the same provider ids the rest of the client
// compares as strings.
func parseTwoFactorProviders(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var items []json.RawMessage
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		var s string
		if err := json.Unmarshal(item, &s); err == nil {
			out = append(out, s)
			continue
		}
		var n json.Number
		if err := json.Unmarshal(item, &n); err == nil {
			out = append(out, n.String())
		}
	}
	return out
}

// needTwoFactor reports whether the log-in answer asks for a second step.
func needTwoFactor(err error) (*APIError, bool) {
	var ae *APIError
	if errors.As(err, &ae) && ae.Code == "invalid_grant" && len(ae.TwoFactor) > 0 {
		return ae, true
	}
	return nil, false
}

// preloginResponse is the KDF the server says an email address uses.
type preloginResponse struct {
	KDF            int
	KDFIterations  int
	KDFMemory      int
	KDFParallelism int
	KDFSettings    *preloginSettings
}

type preloginSettings struct {
	KDF         int
	Iterations  int
	Memory      int
	Parallelism int
}

func (p preloginResponse) params() crypto.KDFParams {
	k := crypto.KDFParams{Type: p.KDF, Iterations: p.KDFIterations, Memory: p.KDFMemory, Parallelism: p.KDFParallelism}
	if k.Iterations == 0 && p.KDFSettings != nil {
		k = crypto.KDFParams{
			Type:        p.KDFSettings.KDF,
			Iterations:  p.KDFSettings.Iterations,
			Memory:      p.KDFSettings.Memory,
			Parallelism: p.KDFSettings.Parallelism,
		}
	}
	return k
}

func (c *Client) prelogin(ctx context.Context, email string) (crypto.KDFParams, error) {
	var resp preloginResponse
	body := map[string]string{"email": email}
	if err := c.do(ctx, http.MethodPost, c.ep.Identity+"/accounts/prelogin", body, nil, &resp); err != nil {
		return crypto.KDFParams{}, err
	}
	return resp.params(), nil
}

// AccountKeys holds the V2 accountKeys metadata returned on
// /identity/connect/token and /api/sync profile payloads, and persisted so
// offline unlocks can verify V2 cryptographic state.
type AccountKeys struct {
	PublicKeyEncryptionKeyPair *AccountPublicKeyPair `json:"publicKeyEncryptionKeyPair,omitempty"`
	SignatureKeyPair           *AccountSignaturePair `json:"signatureKeyPair,omitempty"`
	SecurityState              *AccountSecurityState `json:"securityState,omitempty"`
}

// AccountPublicKeyPair holds the user's wrapped encryption private key,
// public key, and ML-DSA-44 signed public key.
type AccountPublicKeyPair struct {
	WrappedPrivateKey string `json:"wrappedPrivateKey,omitempty"`
	PublicKey         string `json:"publicKey,omitempty"`
	SignedPublicKey   string `json:"signedPublicKey,omitempty"`
}

// AccountSignaturePair holds the user's wrapped ML-DSA-44 signing key and
// verifying key.
type AccountSignaturePair struct {
	WrappedSigningKey  string `json:"wrappedSigningKey,omitempty"`
	VerifyingKey       string `json:"verifyingKey,omitempty"`
	SignatureAlgorithm string `json:"signatureAlgorithm,omitempty"`
}

// AccountSecurityState holds the signed security state COSE_Sign1 and claimed
// security version.
type AccountSecurityState struct {
	SecurityState   string `json:"securityState,omitempty"`
	SecurityVersion int    `json:"securityVersion,omitempty"`
}

// Clone returns a deep copy of k.
func (k *AccountKeys) Clone() *AccountKeys {
	if k == nil {
		return nil
	}
	cp := &AccountKeys{}
	if k.PublicKeyEncryptionKeyPair != nil {
		p := *k.PublicKeyEncryptionKeyPair
		cp.PublicKeyEncryptionKeyPair = &p
	}
	if k.SignatureKeyPair != nil {
		s := *k.SignatureKeyPair
		cp.SignatureKeyPair = &s
	}
	if k.SecurityState != nil {
		st := *k.SecurityState
		cp.SecurityState = &st
	}
	return cp
}

func (k *AccountKeys) wrappedPrivateKey() string {
	if k != nil && k.PublicKeyEncryptionKeyPair != nil {
		return k.PublicKeyEncryptionKeyPair.WrappedPrivateKey
	}
	return ""
}

func (k *AccountKeys) hasV2Encryption() bool {
	if k == nil {
		return false
	}
	if k.SecurityState != nil && k.SecurityState.SecurityVersion >= 2 {
		return true
	}
	if k.SignatureKeyPair != nil && k.SignatureKeyPair.WrappedSigningKey != "" {
		return true
	}
	return crypto.IsCOSEEncString(k.wrappedPrivateKey())
}

// tokenResponse is a successful log-in: the tokens and the keys the server
// says the account holds.
type tokenResponse struct {
	AccessToken           string       `json:"access_token"`
	IDToken               string       `json:"id_token"`
	ExpiresIn             int          `json:"expires_in"`
	TokenType             string       `json:"token_type"`
	RefreshToken          string       `json:"refresh_token"`
	TwoFactorToken        string       `json:"TwoFactorToken"`
	Key                   string       `json:"Key"`
	PrivateKey            string       `json:"PrivateKey"`
	KDF                   int          `json:"Kdf"`
	KDFIterations         int          `json:"KdfIterations"`
	KDFMemory             int          `json:"KdfMemory"`
	KDFParallelism        int          `json:"KdfParallelism"`
	ResetMasterPassword   bool         `json:"ResetMasterPassword"`
	ForcePasswordReset    bool         `json:"ForcePasswordReset"`
	KeyConnectorURL       string       `json:"KeyConnectorUrl"`
	AccountKeys           *AccountKeys `json:"AccountKeys"`
	UserDecryptionOptions *struct {
		HasMasterPassword    bool   `json:"hasMasterPassword"`
		UserKeyID            string `json:"userKeyId"`
		MasterPasswordUnlock *struct {
			KDF struct {
				Type        int `json:"kdfType"`
				Iterations  int `json:"iterations"`
				Memory      int `json:"memory"`
				Parallelism int `json:"parallelism"`
			} `json:"kdf"`
			MasterKeyEncryptedUserKey *string `json:"masterKeyEncryptedUserKey"`
			MasterKeyWrappedUserKey   *string `json:"masterKeyWrappedUserKey"`
			Salt                      string  `json:"salt"`
			ContainedKeyID            string  `json:"containedKeyId"`
		} `json:"masterPasswordUnlock"`
		TrustedDeviceOption *struct {
			HasAdminApproval                 bool   `json:"hasAdminApproval"`
			HasLoginApprovingDevice          bool   `json:"hasLoginApprovingDevice"`
			HasManageResetPasswordPermission bool   `json:"hasManageResetPasswordPermission"`
			EncryptedPrivateKey              string `json:"encryptedPrivateKey"`
			EncryptedUserKey                 string `json:"encryptedUserKey"`
		} `json:"trustedDeviceOption"`
		KeyConnectorOption *struct {
			KeyConnectorURL string `json:"keyConnectorUrl"`
		} `json:"keyConnectorOption"`
	} `json:"UserDecryptionOptions"`
}

func (t *tokenResponse) privateKey() string {
	if pk := t.AccountKeys.wrappedPrivateKey(); pk != "" {
		return pk
	}
	return t.PrivateKey
}

func (t *tokenResponse) userKeyID() string {
	if t.UserDecryptionOptions != nil {
		if t.UserDecryptionOptions.MasterPasswordUnlock != nil && t.UserDecryptionOptions.MasterPasswordUnlock.ContainedKeyID != "" {
			return t.UserDecryptionOptions.MasterPasswordUnlock.ContainedKeyID
		}
		if t.UserDecryptionOptions.UserKeyID != "" {
			return t.UserDecryptionOptions.UserKeyID
		}
	}
	return ""
}

// encryptedUserKey is the wrapped user key the server answered with: the
// current format names it in UserDecryptionOptions, the older one in Key.
func (t *tokenResponse) encryptedUserKey() string {
	if t.UserDecryptionOptions != nil {
		if o := t.UserDecryptionOptions.MasterPasswordUnlock; o != nil {
			if o.MasterKeyEncryptedUserKey != nil && *o.MasterKeyEncryptedUserKey != "" {
				return *o.MasterKeyEncryptedUserKey
			}
			if o.MasterKeyWrappedUserKey != nil && *o.MasterKeyWrappedUserKey != "" {
				return *o.MasterKeyWrappedUserKey
			}
		}
	}
	return t.Key
}

func (t *tokenResponse) kdfParams() crypto.KDFParams {
	if t.UserDecryptionOptions != nil {
		if o := t.UserDecryptionOptions.MasterPasswordUnlock; o != nil && o.KDF.Iterations > 0 {
			return crypto.KDFParams{
				Type:        o.KDF.Type,
				Iterations:  o.KDF.Iterations,
				Memory:      o.KDF.Memory,
				Parallelism: o.KDF.Parallelism,
			}
		}
	}
	return crypto.KDFParams{
		Type:        t.KDF,
		Iterations:  t.KDFIterations,
		Memory:      t.KDFMemory,
		Parallelism: t.KDFParallelism,
	}
}

func (t *tokenResponse) masterPasswordSalt(fallbackEmail string) string {
	if t.UserDecryptionOptions != nil && t.UserDecryptionOptions.MasterPasswordUnlock != nil {
		if s := strings.TrimSpace(t.UserDecryptionOptions.MasterPasswordUnlock.Salt); s != "" {
			return s
		}
	}
	return fallbackEmail
}

func (t *tokenResponse) keyConnectorURL() string {
	if t.UserDecryptionOptions != nil && t.UserDecryptionOptions.KeyConnectorOption != nil {
		if u := strings.TrimSpace(t.UserDecryptionOptions.KeyConnectorOption.KeyConnectorURL); u != "" {
			return strings.TrimRight(u, "/")
		}
	}
	return strings.TrimRight(strings.TrimSpace(t.KeyConnectorURL), "/")
}

func (t *tokenResponse) hasMasterPassword() bool {
	if t.UserDecryptionOptions != nil {
		if t.UserDecryptionOptions.HasMasterPassword {
			return true
		}
		if t.UserDecryptionOptions.MasterPasswordUnlock != nil {
			return true
		}
		// UserDecryptionOptions was explicitly supplied without master password.
		return false
	}
	return t.Key != "" && t.keyConnectorURL() == ""
}

// login exchanges the email and master password hash for tokens. The
// device claims and scope are required by the token endpoint. When the
// account has two-step verification enabled, the answer is a
// *TwoFactorChallenge instead of tokens.
func (c *Client) login(ctx context.Context, email, hash string) (*tokenResponse, error) {
	return c.tokenExchange(ctx, c.passwordForm(email, hash))
}

// tokenExchange posts a token-endpoint form and reads the token answer.
// A 2FA challenge (400 invalid_grant with providers) comes back as a
// *TwoFactorChallenge so the caller can ask for the code.
func (c *Client) tokenExchange(ctx context.Context, form url.Values) (*tokenResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ep.Identity+"/connect/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Bitwarden-Client-Version", clientVersion)
	req.Header.Set("Device-Type", fmt.Sprint(deviceType()))
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach the server: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		ae := parseAPIError(resp.StatusCode, data)
		if ch := parseTwoFactorChallenge(ae); ch != nil {
			ch.WebVaultURL = c.ep.Vault
			return nil, ch
		}
		if nd := parseNewDeviceChallenge(ae); nd != nil {
			nd.Server = c.server
			return nil, nd
		}
		return nil, ae
	}
	var out tokenResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("unexpected server answer: %w", err)
	}
	c.SetTokens(out.AccessToken, out.RefreshToken)
	return &out, nil
}

// refreshToken trades the refresh token for a fresh access token.
func (c *Client) refreshToken(ctx context.Context) (*tokenResponse, error) {
	refresh := c.currentRefresh()
	if refresh == "" {
		return nil, errors.New("no refresh token")
	}
	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", refresh)
	form.Set("client_id", "desktop")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.ep.Identity+"/connect/token", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Bitwarden-Client-Version", clientVersion)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not reach the server: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, parseAPIError(resp.StatusCode, data)
	}
	var out tokenResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("unexpected server answer: %w", err)
	}
	c.SetTokens(out.AccessToken, out.RefreshToken)
	return &out, nil
}

// RegisterRequest is the registration body: the wrapped user key, the
// master password hash and the RSA key pair the user key wraps. It is the
// old format Vaultwarden accepts (the only one it takes); a server with
// email verification additionally wants the token in EmailVerificationToken
// (the two-step finish endpoint) or Token (the single-step one).
type RegisterRequest struct {
	Email string `json:"email"`
	// Name is the account's display name. Current servers take it from the
	// verification token's claims (registerAccount sends the name to the
	// token endpoint) and ignore this field; older ones (1.30.5) read it
	// here only.
	Name               string `json:"name,omitempty"`
	KDF                int    `json:"kdf"`
	KDFIterations      int    `json:"kdfIterations"`
	KDFMemory          *int   `json:"kdfMemory,omitempty"`
	KDFParallelism     *int   `json:"kdfParallelism,omitempty"`
	Key                string `json:"key"`
	MasterPasswordHash string `json:"masterPasswordHash"`
	Keys               struct {
		EncryptedPrivateKey string `json:"encryptedPrivateKey"`
		PublicKey           string `json:"publicKey"`
	} `json:"keys"`
	MasterPasswordHint     *string `json:"masterPasswordHint,omitempty"`
	EmailVerificationToken string  `json:"emailVerificationToken,omitempty"`
	// Token is the email-verification token for the single-step
	// registration endpoint (/accounts/register) older servers like
	// Vaultwarden 1.30.5 take.
	Token string `json:"token,omitempty"`
}

// registerAccount signs a new account up, choosing the endpoint by what
// the server answers:
//
//   - current servers (Vaultwarden 1.37+) have two-step registration:
//     POST /accounts/register/send-verification-email returns a token (or
//     204 when the server emails a link, which cannot be followed here),
//     then POST /accounts/register/finish with the token in the body;
//   - older servers (1.30.5) register in one step: POST /accounts/register
//     with the token in the body.
//
// The two-step endpoint answers 404 when it does not exist, so a 404
// falls through to the single-step one.
func (c *Client) registerAccount(ctx context.Context, req RegisterRequest, name string) error {
	if req.Name == "" {
		req.Name = name
	}
	reached, err := c.twoStepRegister(ctx, req, name)
	if err != nil {
		return err
	}
	if reached {
		return nil
	}
	req.Token = req.EmailVerificationToken
	req.EmailVerificationToken = ""
	return c.registerLegacy(ctx, req)
}

// twoStepRegister runs the current registration flow. It reports whether
// the server has the flow at all: false when the token endpoint answered
// 404 (an older server), so the caller falls back to the single-step one.
// A 204 answer means the server verifies email by mail: the link has to be
// opened in a browser, so it is an error here, not a fallback.
func (c *Client) twoStepRegister(ctx context.Context, req RegisterRequest, name string) (bool, error) {
	var token string
	headers := map[string]string{"Accept": "application/json"}
	body := map[string]any{"email": req.Email, "name": name}
	err := c.do(ctx, http.MethodPost, c.ep.Identity+"/accounts/register/send-verification-email", body, headers, &token)
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
			return false, nil
		}
		return false, err
	}
	if token == "" {
		return false, errors.New("the server requires email verification: open the link it emailed, then log in")
	}
	req.EmailVerificationToken = token
	return true, c.do(ctx, http.MethodPost, c.ep.Identity+"/accounts/register/finish", req, nil, nil)
}

// registerLegacy signs up on a server without the two-step endpoints
// (Vaultwarden 1.30.5 and earlier), in the one call they have.
func (c *Client) registerLegacy(ctx context.Context, req RegisterRequest) error {
	return c.do(ctx, http.MethodPost, c.ep.Identity+"/accounts/register", req, nil, nil)
}

// RegisterKDFData is the nested KDF object used in V2 registration's
// masterPasswordAuthentication and masterPasswordUnlock payloads.
type RegisterKDFData struct {
	KDF            int  `json:"kdf"`
	KDFIterations  int  `json:"kdfIterations"`
	KDFMemory      *int `json:"kdfMemory,omitempty"`
	KDFParallelism *int `json:"kdfParallelism,omitempty"`
}

// RegisterMasterPasswordAuthentication carries the server auth hash and KDF.
type RegisterMasterPasswordAuthentication struct {
	KDF                              RegisterKDFData `json:"kdf"`
	Salt                             string          `json:"salt"`
	MasterPasswordAuthenticationHash string          `json:"masterPasswordAuthenticationHash"`
}

// RegisterMasterPasswordUnlock carries the wrapped user key, KDF, and key ID.
type RegisterMasterPasswordUnlock struct {
	KDF                     RegisterKDFData `json:"kdf"`
	Salt                    string          `json:"salt"`
	MasterKeyWrappedUserKey string          `json:"masterKeyWrappedUserKey"`
	ContainedKeyID          string          `json:"containedKeyId,omitempty"`
}

// RegisterPublicKeyEncryptionKeyPair carries the account's public-key pair and
// ML-DSA-44 signed public key attestation.
type RegisterPublicKeyEncryptionKeyPair struct {
	WrappedPrivateKey string `json:"wrappedPrivateKey"`
	PublicKey         string `json:"publicKey"`
	SignedPublicKey   string `json:"signedPublicKey"`
}

// RegisterSignatureKeyPair carries the account's ML-DSA-44 signing key pair.
type RegisterSignatureKeyPair struct {
	SignatureAlgorithm string `json:"signatureAlgorithm"`
	WrappedSigningKey  string `json:"wrappedSigningKey"`
	VerifyingKey       string `json:"verifyingKey"`
}

// RegisterSecurityState carries the signed V2 security state and version.
type RegisterSecurityState struct {
	SecurityState   string `json:"securityState"`
	SecurityVersion int    `json:"securityVersion"`
}

// RegisterAccountKeys carries the full V2 accountKeys registration payload
// matching Vaultwarden 1.38.0's AccountKeysData validation.
type RegisterAccountKeys struct {
	UserKeyEncryptedAccountPrivateKey string                             `json:"userKeyEncryptedAccountPrivateKey"`
	AccountPublicKey                  string                             `json:"accountPublicKey"`
	PublicKeyEncryptionKeyPair        RegisterPublicKeyEncryptionKeyPair `json:"publicKeyEncryptionKeyPair"`
	SignatureKeyPair                  RegisterSignatureKeyPair           `json:"signatureKeyPair"`
	SecurityState                     RegisterSecurityState              `json:"securityState"`
}

// RegisterV2Request is the modern V2 registration payload. It intentionally
// omits legacy fields (masterPasswordHash, key, kdf, keys) because Vaultwarden
// 1.38.0 forbids mixing modern and legacy registration formats.
type RegisterV2Request struct {
	Email                        string                               `json:"email"`
	MasterPasswordAuthentication RegisterMasterPasswordAuthentication `json:"masterPasswordAuthentication"`
	MasterPasswordUnlock         RegisterMasterPasswordUnlock         `json:"masterPasswordUnlock"`
	AccountKeys                  RegisterAccountKeys                  `json:"accountKeys"`
	MasterPasswordHint           *string                              `json:"masterPasswordHint,omitempty"`
	EmailVerificationToken       string                               `json:"emailVerificationToken,omitempty"`
}

// registerAccountV2 completes a V2 registration via the two-step identity
// registration endpoints.
func (c *Client) registerAccountV2(ctx context.Context, req RegisterV2Request, name string) error {
	var token string
	headers := map[string]string{"Accept": "application/json"}
	body := map[string]any{"email": req.Email, "name": name}
	err := c.do(ctx, http.MethodPost, c.ep.Identity+"/accounts/register/send-verification-email", body, headers, &token)
	if err != nil {
		var ae *APIError
		if errors.As(err, &ae) && ae.Status == http.StatusNotFound {
			return c.do(ctx, http.MethodPost, c.ep.Identity+"/accounts/register", req, nil, nil)
		}
		return err
	}
	if token == "" {
		return errors.New("the server requires email verification: open the link it emailed, then log in")
	}
	req.EmailVerificationToken = token
	return c.do(ctx, http.MethodPost, c.ep.Identity+"/accounts/register/finish", req, nil, nil)
}

// syncResponse is the vault as /sync returns it.
type syncResponse struct {
	Profile struct {
		ID               string             `json:"id"`
		Name             string             `json:"name"`
		Email            string             `json:"email"`
		Key              string             `json:"key"`
		PrivateKey       string             `json:"privateKey"`
		UserKeyID        string             `json:"userKeyId"`
		AccountKeys      *AccountKeys       `json:"accountKeys"`
		TwoFactorEnabled *bool              `json:"twoFactorEnabled"`
		Organizations    []WireOrganization `json:"organizations"`
	} `json:"profile"`
	Folders     []WireFolder     `json:"folders"`
	Collections []WireCollection `json:"collections"`
	Ciphers     []WireCipher     `json:"ciphers"`
	Sends       []WireSend       `json:"sends"`
}

func (r *syncResponse) privateKey() string {
	if r == nil {
		return ""
	}
	if pk := r.Profile.AccountKeys.wrappedPrivateKey(); pk != "" {
		return pk
	}
	return r.Profile.PrivateKey
}

// sync fetches the whole vault.
func (c *Client) sync(ctx context.Context) (*syncResponse, error) {
	var out syncResponse
	if err := c.do(ctx, http.MethodGet, c.ep.API+"/sync", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// folder create/update/delete and cipher CRUD live in resource.go: they
// need the session's keys to encrypt what they post.
