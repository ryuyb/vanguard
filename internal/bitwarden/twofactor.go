package bitwarden

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"vanguard/internal/crypto"
)

// TwoFactorChallenge is what the token endpoint answers when a sign-in
// needs a second step: 400 invalid_grant with the providers the account
// has enabled. It is an error because the sign-in did not finish; the
// caller asks for the code and tries again with TwoFactor.
type TwoFactorChallenge struct {
	// Providers are the enabled providers as the server numbers them:
	// "0" authenticator app (TOTP), "1" email, "2" Duo, "3" YubiKey OTP,
	// "7" WebAuthn, "8" recovery code. Other ids may be listed but this
	// app cannot complete them.
	Providers []string
	// EmailHint is the masked address a provider "1" code goes to, when
	// the server sends one in TwoFactorProviders2.
	EmailHint string
	// Duo is the challenge data provider "2" gave. Current servers send
	// AuthUrl (Duo OIDC); older ones send Host and Signature (Duo Web).
	Duo DuoChallenge
	// YubiKey is the challenge data provider "3" gave.
	YubiKey YubiKeyChallenge
	// WebAuthn is the WebAuthn request options provider "7" gave, or nil
	// when the server listed the provider without usable data.
	WebAuthn *WebAuthnChallenge
	// WebVaultURL is the server's web vault base URL, where the server
	// hosts the WebAuthn connector page. Empty means the sign-in server
	// root. Set from the client's discovered endpoints when available.
	WebVaultURL string
}

// DuoChallenge is the data provider "2" sends with the challenge.
type DuoChallenge struct {
	// AuthURL is the Duo OIDC authorization URL newer servers send. It is
	// opened in the system browser; Duo redirects back to the server's
	// connector, which hands a code and state back to the app.
	AuthURL string
	// Host and Signature are the legacy Duo Web request older servers
	// send: the Duo API hostname and the signed request. They are used
	// only when AuthURL is empty.
	Host      string
	Signature string
}

// Available reports whether the server sent enough data for a Duo prompt.
func (d DuoChallenge) Available() bool {
	return strings.TrimSpace(d.AuthURL) != "" ||
		(strings.TrimSpace(d.Host) != "" && strings.TrimSpace(d.Signature) != "")
}

// Legacy reports whether the challenge uses the older Duo Web flow.
func (d DuoChallenge) Legacy() bool {
	return strings.TrimSpace(d.AuthURL) == "" && d.Available()
}

// YubiKeyChallenge is the data provider "3" sends with the challenge.
type YubiKeyChallenge struct {
	// NFC reports whether the account marked its key for NFC; it does not
	// change the OTP flow.
	NFC bool
}

// WebAuthnChallenge is the data provider "7" sends: the public-key request
// options the browser connector passes to navigator.credentials.get.
type WebAuthnChallenge struct {
	// Options is the raw PublicKeyCredentialRequestOptions JSON object the
	// server issued. It is handed to the server-hosted WebAuthn connector
	// unchanged and never written to disk or logs.
	Options json.RawMessage
	// Timeout is how long the server's challenge stays valid, from the
	// timeout field of Options (milliseconds), defaulting to 60 seconds.
	Timeout time.Duration
}

func (e *TwoFactorChallenge) Error() string { return "two-step verification is required" }

// The providers this app can complete.
const (
	TwoFactorAuthenticator = "0"
	TwoFactorEmail         = "1"
	TwoFactorDuo           = "2"
	TwoFactorYubiKey       = "3"
	TwoFactorWebAuthn      = "7"
	TwoFactorRecoveryCode  = "8"
)

// Internal provider ids the app sends without offering them as choices.
const (
	twoFactorRememberedDevice = "5"
)

// SupportsTwoFactorProvider reports whether this app can submit a code or
// assertion for the provider id.
func SupportsTwoFactorProvider(provider string) bool {
	switch provider {
	case TwoFactorAuthenticator, TwoFactorEmail, TwoFactorDuo, TwoFactorYubiKey, TwoFactorWebAuthn, TwoFactorRecoveryCode:
		return true
	}
	return false
}

// IsTwoFactorChallenge reports whether err is the server asking for a
// two-step verification code.
func IsTwoFactorChallenge(err error) (*TwoFactorChallenge, bool) {
	if c, ok := errors.AsType[*TwoFactorChallenge](err); ok {
		return c, true
	}
	return nil, false
}

// providerData finds a provider's challenge object in TwoFactorProviders2.
// Keys are normally the provider id as a string; surrounding whitespace is
// tolerated.
func providerData(m map[string]json.RawMessage, id string) (json.RawMessage, bool) {
	if len(m) == 0 {
		return nil, false
	}
	if raw, ok := m[id]; ok {
		return raw, true
	}
	for k, raw := range m {
		if strings.TrimSpace(k) == id {
			return raw, true
		}
	}
	return nil, false
}

func rawField(raw json.RawMessage, names ...string) (json.RawMessage, bool) {
	var obj map[string]json.RawMessage
	if len(raw) == 0 || json.Unmarshal(raw, &obj) != nil {
		return nil, false
	}
	for _, name := range names {
		if v, ok := obj[name]; ok {
			return v, true
		}
	}
	for k, v := range obj {
		for _, name := range names {
			if strings.EqualFold(k, name) {
				return v, true
			}
		}
	}
	return nil, false
}

func stringField(raw json.RawMessage, names ...string) string {
	v, ok := rawField(raw, names...)
	if !ok {
		return ""
	}
	var s string
	if json.Unmarshal(v, &s) != nil {
		return ""
	}
	return strings.TrimSpace(s)
}

func boolField(raw json.RawMessage, names ...string) bool {
	v, ok := rawField(raw, names...)
	if !ok {
		return false
	}
	var b bool
	if json.Unmarshal(v, &b) == nil {
		return b
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		return strings.EqualFold(strings.TrimSpace(s), "true")
	}
	return false
}

func intField(raw json.RawMessage, names ...string) (int, bool) {
	v, ok := rawField(raw, names...)
	if !ok {
		return 0, false
	}
	var n int
	if json.Unmarshal(v, &n) == nil {
		return n, true
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		if parsed, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			return parsed, true
		}
	}
	var f float64
	if json.Unmarshal(v, &f) == nil {
		return int(f), true
	}
	return 0, false
}

// parseTwoFactorChallenge reads the token endpoint's 2FA answer out of an
// APIError, or returns nil when it is something else.
func parseTwoFactorChallenge(ae *APIError) *TwoFactorChallenge {
	if ae == nil || ae.Code != "invalid_grant" || (len(ae.TwoFactor) == 0 && len(ae.TwoFactorProviders2) == 0) {
		return nil
	}
	providers := append([]string(nil), ae.TwoFactor...)
	if len(providers) == 0 {
		// Some answers carry only TwoFactorProviders2 keyed by provider id.
		for k := range ae.TwoFactorProviders2 {
			id := strings.TrimSpace(k)
			if _, err := strconv.Atoi(id); err == nil && !slices.Contains(providers, id) {
				providers = append(providers, id)
			}
		}
		slices.SortFunc(providers, func(a, b string) int {
			na, _ := strconv.Atoi(a)
			nb, _ := strconv.Atoi(b)
			return na - nb
		})
	}
	if len(providers) == 0 {
		return nil
	}
	c := &TwoFactorChallenge{Providers: providers}
	if raw, ok := providerData(ae.TwoFactorProviders2, TwoFactorEmail); ok {
		c.EmailHint = stringField(raw, "Email")
	}
	if raw, ok := providerData(ae.TwoFactorProviders2, TwoFactorDuo); ok {
		c.Duo = DuoChallenge{
			AuthURL:   stringField(raw, "AuthUrl", "AuthURL"),
			Host:      stringField(raw, "Host"),
			Signature: stringField(raw, "Signature"),
		}
	}
	if raw, ok := providerData(ae.TwoFactorProviders2, TwoFactorYubiKey); ok {
		c.YubiKey.NFC = boolField(raw, "Nfc")
	}
	if raw, ok := providerData(ae.TwoFactorProviders2, TwoFactorWebAuthn); ok {
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
			c.WebAuthn = &WebAuthnChallenge{
				Options: append(json.RawMessage(nil), trimmed...),
				Timeout: parseWebAuthnTimeout(trimmed),
			}
		}
	}
	return c
}

func parseWebAuthnTimeout(options json.RawMessage) time.Duration {
	const (
		defaultTimeout = 60 * time.Second
		maxTimeout     = 10 * time.Minute
	)
	ms, ok := intField(options, "timeout")
	if !ok || ms <= 0 {
		return defaultTimeout
	}
	d := time.Duration(ms) * time.Millisecond
	if d > maxTimeout {
		return maxTimeout
	}
	return d
}

// TwoFactorCredentials is the second step a sign-in added after a
// TwoFactorChallenge: the provider id and the token for it (a TOTP code,
// an emailed code, a Duo code|state or legacy Duo response, a WebAuthn
// assertion JSON, or a recovery code), plus whether the server should
// remember this device.
type TwoFactorCredentials struct {
	Provider string
	Code     string
	Remember bool
}

// DeviceTrust is a trusted-device token saved after "Remember this device"
// (sealed with the account's user key) and the wrapped user key needed to
// unseal it with the master password. It is only passed in memory to a
// sign-in; neither field is ever logged.
type DeviceTrust struct {
	EncryptedToken   string
	EncryptedUserKey string
}

// OpenSessionWithTwoFactor is OpenSessionWithTransport completing a
// two-step sign-in: the password grant carries twoFactorProvider and
// twoFactorToken. provider is a provider id from the challenge: "0"
// authenticator app, "1" email, "2" Duo, "3" YubiKey OTP, "7" WebAuthn,
// or "8" recovery code. Remember asks the server to remember this device
// for next time.
func OpenSessionWithTwoFactor(ctx context.Context, server, email, masterPassword, deviceID string, tr TransportOptions, tf TwoFactorCredentials) (*Session, error) {
	if err := validateTwoFactor(tf); err != nil {
		return nil, err
	}
	api := NewClientWith(server, deviceID, Endpoints{})
	if err := api.SetTransport(tr); err != nil {
		return nil, err
	}
	api.initEndpoints(ctx)

	kdf, err := api.prelogin(ctx, email)
	if err != nil {
		return nil, err
	}
	mk, err := crypto.DeriveMasterKey(masterPassword, email, kdf)
	if err != nil {
		return nil, err
	}
	hash := crypto.MasterPasswordHash(mk, masterPassword)
	tok, err := api.loginWithTwoFactor(ctx, email, hash, tf)
	if err != nil {
		return nil, err
	}
	return sessionFromToken(api, email, kdf, mk, tok)
}

// loginWithTwoFactor is login with the two-step fields the official clients
// send: the provider id, the token, and whether to remember the device.
func (c *Client) loginWithTwoFactor(ctx context.Context, email, hash string, tf TwoFactorCredentials) (*tokenResponse, error) {
	if err := validateTwoFactor(tf); err != nil {
		return nil, err
	}
	token, err := prepareTwoFactorToken(tf.Provider, tf.Code)
	if err != nil {
		return nil, err
	}
	form := c.passwordForm(email, hash)
	form.Set("twoFactorProvider", tf.Provider)
	form.Set("twoFactorToken", token)
	if tf.Remember {
		form.Set("twoFactorRemember", "1")
	} else {
		form.Set("twoFactorRemember", "0")
	}
	return c.tokenExchange(ctx, form)
}

// loginWithRememberedDevice presents the trusted-device token the server
// issued when "Remember this device" was chosen. The server skips the
// challenge when the token still matches this device; otherwise it answers
// a normal TwoFactorChallenge.
func (c *Client) loginWithRememberedDevice(ctx context.Context, email, hash, token string) (*tokenResponse, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("a trusted-device token is required")
	}
	form := c.passwordForm(email, hash)
	form.Set("twoFactorProvider", twoFactorRememberedDevice)
	form.Set("twoFactorToken", token)
	form.Set("twoFactorRemember", "0")
	return c.tokenExchange(ctx, form)
}

func (c *Client) passwordForm(email, hash string) url.Values {
	form := url.Values{}
	form.Set("grant_type", "password")
	form.Set("username", email)
	form.Set("password", hash)
	form.Set("scope", "api offline_access")
	form.Set("client_id", "desktop")
	form.Set("deviceType", fmt.Sprint(deviceType()))
	form.Set("deviceIdentifier", c.deviceID)
	form.Set("deviceName", "vanguard")
	return form
}

// YubiKeyOTPLength is the length of a Yubico OTP: a 12-character public id
// and a 32-character encrypted part, all in modhex.
const YubiKeyOTPLength = 44

const yubiKeyModhex = "cbdefghijklnrtuv"

// NormalizeYubiKeyOTP returns the OTP a YubiKey typed without whitespace,
// in lowercase modhex, and whether it has the shape of a Yubico OTP. Caps
// Lock types it in capitals, so case is folded.
func NormalizeYubiKeyOTP(s string) (string, bool) {
	otp := strings.ToLower(strings.Join(strings.Fields(s), ""))
	if len(otp) != YubiKeyOTPLength {
		return otp, false
	}
	for i := range len(otp) {
		if strings.IndexByte(yubiKeyModhex, otp[i]) < 0 {
			return otp, false
		}
	}
	return otp, true
}

var (
	// ErrInvalidYubiKeyOTP reports a code that is not a 44-character modhex
	// Yubico OTP.
	ErrInvalidYubiKeyOTP = errors.New("that is not a YubiKey OTP")
	// ErrTwoFactorProviderUnsupported reports a provider id this app cannot
	// complete.
	ErrTwoFactorProviderUnsupported = errors.New("two-step verification provider is not supported by this app")
)

// prepareTwoFactorToken trims and validates the token for a provider.
func prepareTwoFactorToken(provider, code string) (string, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return "", errors.New("enter the verification code")
	}
	if provider == TwoFactorYubiKey {
		otp, ok := NormalizeYubiKeyOTP(code)
		if !ok {
			return "", ErrInvalidYubiKeyOTP
		}
		return otp, nil
	}
	return code, nil
}

// SendEmailTwoFactorCode asks the server to email the two-step login code
// for the account: POST /api/two-factor/send-email-login, which takes the
// email and the master password hash (the same value the password grant
// sends) and needs no access token. Call it after a TwoFactorChallenge
// lists provider "1" and before submitting the emailed code. tr carries the
// session's transport (private CA, proxy headers).
func SendEmailTwoFactorCode(ctx context.Context, server, email, masterPassword, deviceID string, tr TransportOptions) error {
	api := NewClientWith(server, deviceID, Endpoints{})
	if err := api.SetTransport(tr); err != nil {
		return err
	}
	api.initEndpoints(ctx)
	kdf, err := api.prelogin(ctx, email)
	if err != nil {
		return err
	}
	mk, err := crypto.DeriveMasterKey(masterPassword, email, kdf)
	if err != nil {
		return err
	}
	hash := crypto.MasterPasswordHash(mk, masterPassword)
	body := map[string]string{
		"email":              email,
		"masterPasswordHash": hash,
	}
	if err := api.do(ctx, http.MethodPost, api.ep.API+"/two-factor/send-email-login", body, nil, nil); err != nil {
		return err
	}
	return nil
}

func validateTwoFactor(tf TwoFactorCredentials) error {
	if tf.Provider == "" {
		return errors.New("a two-step verification provider is required")
	}
	if !SupportsTwoFactorProvider(tf.Provider) {
		return ErrTwoFactorProviderUnsupported
	}
	_, err := prepareTwoFactorToken(tf.Provider, tf.Code)
	return err
}

// The Duo hosts the app will open in a browser. Bitwarden clients check
// the same shapes: Duo's API hostnames are api-<id>.duosecurity.com (or
// duofederal.com), and nothing else may be opened from challenge data.
var duoHostPattern = regexp.MustCompile(`^api-[a-z0-9]+\.(duosecurity|duofederal)\.com$`)

func validDuoHost(host string) bool {
	return duoHostPattern.MatchString(strings.ToLower(strings.TrimSpace(host)))
}

// ValidateDuoAuthURL checks a Duo OIDC AuthUrl before the app opens it in
// the system browser: HTTPS only, Duo's API host, no credentials or custom
// port, and the authorize endpoint path. It returns the URL unchanged so
// the caller can open it as sent.
func ValidateDuoAuthURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("duo auth url is empty")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("duo auth url is not https")
	}
	if u.User != nil {
		return "", errors.New("duo auth url has credentials")
	}
	if u.Port() != "" && u.Port() != "443" {
		return "", errors.New("duo auth url has a custom port")
	}
	if !validDuoHost(u.Hostname()) {
		return "", errors.New("duo auth url is not a Duo host")
	}
	if u.Path != "/oauth/v1/authorize" {
		return "", errors.New("duo auth url is not the authorize endpoint")
	}
	q := u.Query()
	if strings.TrimSpace(q.Get("client_id")) == "" || strings.TrimSpace(q.Get("request")) == "" {
		return "", errors.New("duo auth url is missing the authorization request")
	}
	return raw, nil
}

// ValidateDuoLegacyChallenge checks the Host and Signature an older server
// sends for the Duo Web flow. It returns the host and the two signature
// halves (TX|... and APP|...).
func ValidateDuoLegacyChallenge(host, signature string) (duoHost, duoSig, appSig string, err error) {
	duoHost = strings.ToLower(strings.TrimSpace(host))
	if !validDuoHost(duoHost) {
		return "", "", "", errors.New("duo host is not a Duo host")
	}
	signature = strings.TrimSpace(signature)
	if signature == "" {
		return "", "", "", errors.New("duo signature is empty")
	}
	for i := range len(signature) {
		if signature[i] < 0x21 || signature[i] > 0x7e {
			return "", "", "", errors.New("duo signature is malformed")
		}
	}
	duoSig, appSig, ok := strings.Cut(signature, ":")
	if !ok || duoSig == "" || appSig == "" {
		return "", "", "", errors.New("duo signature is malformed")
	}
	return duoHost, duoSig, appSig, nil
}

// ParseDuoCallbackURL reads the code and state from a Duo redirect URL:
// either the bitwarden://duo-callback deep link or the server's
// duo-redirect-connector.html URL. Empty or malformed values are refused
// so a bad callback never reaches the token endpoint.
func ParseDuoCallbackURL(u *url.URL) (code, state string, err error) {
	if u == nil {
		return "", "", errors.New("duo callback is empty")
	}
	q := u.Query()
	return validateDuoCallbackParts(q.Get("code"), q.Get("state"))
}

// ParseDuoCallbackInput reads a Duo callback from what the user pasted: a
// callback URL (bitwarden://duo-callback, vanguard://duo-callback, or the
// server's duo-redirect-connector.html page), a query string, or a
// "code|state" pair. It returns the token the server expects.
func ParseDuoCallbackInput(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("duo callback is empty")
	}
	if strings.HasPrefix(raw, "bitwarden://") || strings.HasPrefix(raw, "vanguard://") ||
		strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") {
		u, err := url.Parse(raw)
		if err != nil {
			return "", errors.New("duo callback url is malformed")
		}
		code, state, err := ParseDuoCallbackURL(u)
		if err != nil {
			return "", err
		}
		return code + "|" + state, nil
	}
	if strings.Contains(raw, "=") && strings.Contains(raw, "code=") {
		q, err := url.ParseQuery(strings.TrimPrefix(raw, "?"))
		if err == nil {
			if code, state, err := validateDuoCallbackParts(q.Get("code"), q.Get("state")); err == nil {
				return code + "|" + state, nil
			}
		}
	}
	if code, state, ok := strings.Cut(raw, "|"); ok {
		if code, state, err := validateDuoCallbackParts(code, state); err == nil {
			return code + "|" + state, nil
		}
	}
	return "", errors.New("duo callback is malformed")
}

func validateDuoCallbackParts(code, state string) (string, string, error) {
	code = strings.TrimSpace(code)
	state = strings.TrimSpace(state)
	if code == "" || state == "" {
		return "", "", errors.New("duo callback is missing code or state")
	}
	if len(code) > 4096 || len(state) > 4096 {
		return "", "", errors.New("duo callback is too long")
	}
	for _, part := range []string{code, state} {
		if strings.ContainsAny(part, "|\x00\r\n\t") {
			return "", "", errors.New("duo callback is malformed")
		}
		for i := range len(part) {
			if part[i] < 0x20 || part[i] > 0x7e {
				return "", "", errors.New("duo callback is malformed")
			}
		}
	}
	return code, state, nil
}

// ValidateWebAuthnOptions reports whether a WebAuthn challenge's request
// options have the fields the server-hosted connector needs.
func ValidateWebAuthnOptions(raw json.RawMessage) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return errors.New("webauthn options are missing or malformed")
	}
	if stringField(trimmed, "challenge") == "" {
		return errors.New("webauthn options have no challenge")
	}
	v, ok := rawField(trimmed, "allowCredentials")
	if !ok {
		return errors.New("webauthn options have no allowCredentials")
	}
	trimmedCreds := bytes.TrimSpace(v)
	if len(trimmedCreds) == 0 || trimmedCreds[0] != '[' {
		return errors.New("webauthn allowCredentials is not a list")
	}
	return nil
}

// WebAuthnConnectorText are the labels the server-hosted WebAuthn connector
// page shows.
type WebAuthnConnectorText struct {
	Header string
	Button string
	Return string
}

// BuildWebAuthnConnectorURL builds the URL of the server-hosted
// webauthn-connector.html page that runs in the system browser. It uses the
// connector's v2 mobile callback mode so a successful assertion returns to
// the app as bitwarden://webauthn-callback?data=... without embedding a
// page in the app. options is the server's PublicKeyCredentialRequestOptions
// JSON object.
func BuildWebAuthnConnectorURL(vaultBase string, options json.RawMessage, text WebAuthnConnectorText) (string, error) {
	if err := ValidateWebAuthnOptions(options); err != nil {
		return "", err
	}
	base, err := url.Parse(strings.TrimSpace(vaultBase))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return "", errors.New("the server's web vault URL is not valid")
	}
	if base.User != nil {
		return "", errors.New("the server's web vault URL has credentials")
	}
	parent := *base
	parent.RawQuery = ""
	parent.Fragment = ""
	base.Path = strings.TrimRight(base.Path, "/") + "/webauthn-connector.html"
	base.RawQuery = ""
	base.Fragment = ""

	payload := struct {
		Data          json.RawMessage `json:"data"`
		HeaderText    string          `json:"headerText,omitempty"`
		BtnText       string          `json:"btnText,omitempty"`
		BtnReturnText string          `json:"btnReturnText,omitempty"`
		Mobile        bool            `json:"mobile"`
	}{
		Data:          options,
		HeaderText:    text.Header,
		BtnText:       text.Button,
		BtnReturnText: text.Return,
		Mobile:        true,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	q := url.Values{}
	q.Set("v", "2")
	q.Set("data", base64.StdEncoding.EncodeToString(encoded))
	// Older connector versions require parent to parse the page even when
	// the mobile callback returns the result; newer ones ignore it.
	q.Set("parent", parent.String())
	base.RawQuery = q.Encode()
	return base.String(), nil
}

// ParseWebAuthnCallbackInput reads a WebAuthn connector callback from what
// the user pasted: a callback URL (bitwarden:///vanguard://webauthn-callback,
// or an http(s) connector URL), a query string, or a raw assertion JSON
// object. It returns the normalized assertion data, or the browser error
// string the connector reported.
func ParseWebAuthnCallbackInput(raw string) (data, browserError string, err error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", "", errors.New("webauthn callback is empty")
	}
	var q url.Values
	switch {
	case strings.Contains(raw, "://"):
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" && u.Path == "" {
			return "", "", errors.New("webauthn callback url is malformed")
		}
		switch strings.ToLower(u.Scheme) {
		case "bitwarden", "vanguard", "https", "http":
		default:
			return "", "", errors.New("webauthn callback url is not supported")
		}
		q = u.Query()
	case strings.HasPrefix(raw, "?"), strings.Contains(raw, "="):
		q, err = url.ParseQuery(strings.TrimPrefix(raw, "?"))
		if err != nil {
			return "", "", errors.New("webauthn callback query is malformed")
		}
	case strings.HasPrefix(raw, "{"):
		normalized, err := ValidateWebAuthnAssertion(raw)
		if err != nil {
			return "", "", errors.New("webauthn callback assertion is invalid")
		}
		return normalized, "", nil
	default:
		return "", "", errors.New("webauthn callback is malformed")
	}
	if errText := strings.TrimSpace(q.Get("error")); errText != "" {
		if len(errText) > 512 {
			errText = errText[:512]
		}
		return "", errText, nil
	}
	assertion := strings.TrimSpace(q.Get("data"))
	if assertion == "" {
		return "", "", errors.New("webauthn callback has no assertion")
	}
	normalized, err := ValidateWebAuthnAssertion(assertion)
	if err != nil {
		return "", "", errors.New("webauthn callback assertion is invalid")
	}
	return normalized, "", nil
}

// ValidateWebAuthnAssertion checks a WebAuthn assertion JSON returned by
// the browser connector and normalizes the small shape differences between
// connectors (clientDataJSON vs clientDataJson, missing extensions).
func ValidateWebAuthnAssertion(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || len(trimmed) > 64<<10 {
		return "", errors.New("webauthn assertion is missing or too large")
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(trimmed), &obj) != nil || obj == nil {
		return "", errors.New("webauthn assertion is not a JSON object")
	}
	if stringField(json.RawMessage(trimmed), "id") == "" ||
		stringField(json.RawMessage(trimmed), "rawId") == "" {
		return "", errors.New("webauthn assertion is missing the credential id")
	}
	if typ := stringField(json.RawMessage(trimmed), "type"); typ != "public-key" {
		return "", errors.New("webauthn assertion is not a public-key credential")
	}
	respRaw, ok := rawField(json.RawMessage(trimmed), "response")
	if !ok {
		return "", errors.New("webauthn assertion has no response")
	}
	var resp map[string]json.RawMessage
	if json.Unmarshal(respRaw, &resp) != nil || resp == nil {
		return "", errors.New("webauthn assertion response is malformed")
	}
	if stringField(respRaw, "authenticatorData") == "" || stringField(respRaw, "signature") == "" {
		return "", errors.New("webauthn assertion response is incomplete")
	}
	if stringField(respRaw, "clientDataJson", "clientDataJSON") == "" {
		return "", errors.New("webauthn assertion has no client data")
	}

	// Normalize to the camelCase shape current servers expect. Rebuilding
	// the top-level object also drops any unexpected duplicate casing; add
	// empty extensions when the browser omitted it so current Vaultwarden
	// (webauthn-rs) accepts the struct.
	normalized := make(map[string]any, len(obj)+1)
	for k, v := range obj {
		if strings.EqualFold(k, "extensions") {
			normalized["extensions"] = v
		}
	}
	validExtensions := false
	if raw, ok := normalized["extensions"]; ok {
		if ext, ok := raw.(json.RawMessage); ok {
			trimmedExt := bytes.TrimSpace(ext)
			validExtensions = len(trimmedExt) > 0 && !bytes.Equal(trimmedExt, []byte("null"))
		}
	}
	if !validExtensions {
		normalized["extensions"] = map[string]any{}
	}
	normalized["id"] = stringField(json.RawMessage(trimmed), "id")
	normalized["rawId"] = stringField(json.RawMessage(trimmed), "rawId")
	normalized["type"] = stringField(json.RawMessage(trimmed), "type")
	normResp := map[string]any{
		"authenticatorData": stringField(respRaw, "authenticatorData"),
		"clientDataJson":    stringField(respRaw, "clientDataJson", "clientDataJSON"),
		"signature":         stringField(respRaw, "signature"),
	}
	if uh, ok := rawField(respRaw, "userHandle"); ok && len(bytes.TrimSpace(uh)) > 0 && !bytes.Equal(bytes.TrimSpace(uh), []byte("null")) {
		var s string
		if json.Unmarshal(uh, &s) == nil {
			normResp["userHandle"] = s
		}
	}
	normalized["response"] = normResp
	out, err := json.Marshal(normalized)
	if err != nil {
		return "", err
	}
	return string(out), nil
}
