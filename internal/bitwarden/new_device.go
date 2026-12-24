package bitwarden

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"vanguard/internal/crypto"
)

// ServerCapabilities describes the device-trust and Login-with-Device
// capabilities discovered from /api/config and runtime route probes.
type ServerCapabilities struct {
	ServerName                     string
	APIVersion                     string
	AuthRequestsSupported          bool
	PendingAuthRequestsEndpoint    bool
	AuthRequestsRequireKnownDevice bool
	DevicesListSupported           bool
	NewDeviceVerificationFlag      *bool
}

// ServerCapabilities queries /api/config if needed and reports which
// device-trust and passwordless login capabilities the server supports.
func (c *Client) ServerCapabilities(ctx context.Context) ServerCapabilities {
	c.ensureAPIVersion(ctx)
	return c.capabilitiesSnapshot()
}

// ServerCapabilities returns the session's server capabilities.
func (s *Session) ServerCapabilities(ctx context.Context) ServerCapabilities {
	if s == nil || s.API == nil {
		return ServerCapabilities{}
	}
	return s.API.ServerCapabilities(ctx)
}

func (c *Client) capabilitiesSnapshot() ServerCapabilities {
	c.mu.Lock()
	name := c.serverName
	ver := c.serverVersion
	pendingFallback := c.pendingAuthReqFallback
	authReqUnsupported := c.authReqUnsupported
	devicesUnsupported := c.devicesUnsupported
	var flags map[string]bool
	if len(c.featureStates) > 0 {
		flags = make(map[string]bool, len(c.featureStates))
		for k, v := range c.featureStates {
			flags[strings.ToLower(strings.TrimSpace(k))] = v
		}
	}
	c.mu.Unlock()

	caps := ServerCapabilities{
		ServerName:                  name,
		APIVersion:                  ver,
		AuthRequestsSupported:       !authReqUnsupported,
		PendingAuthRequestsEndpoint: !pendingFallback,
		DevicesListSupported:        !devicesUnsupported,
	}
	// Respect explicit feature flags from /api/config when advertised.
	for _, key := range []string{"auth-requests", "login-with-device", "device-approval"} {
		if v, ok := flags[key]; ok && !v {
			caps.AuthRequestsSupported = false
		}
	}
	for _, key := range []string{"new-device-verification", "pm-14938-new-device-verification", "email-verification"} {
		if v, ok := flags[key]; ok {
			cp := v
			caps.NewDeviceVerificationFlag = &cp
			break
		}
	}

	if parts, ok := parseAPIVersion(ver); ok {
		// Vaultwarden 1.30.5 (API 2023.9.1) predates GET /api/auth-requests/pending
		// and GET /api/devices, and allows unknown devices to initiate auth requests.
		// Vaultwarden 1.32+ (API 2024.6+) added /pending, /devices, and requires
		// the requesting device to already be known to the server.
		if parts[0] < 2024 {
			caps.PendingAuthRequestsEndpoint = false
			caps.DevicesListSupported = false
			caps.AuthRequestsRequireKnownDevice = false
		} else if parts[0] > 2024 || parts[1] >= 6 {
			caps.AuthRequestsRequireKnownDevice = true
		}
	}
	return caps
}

// NewDeviceChallenge is returned when POST /identity/connect/token rejects an
// unrecognized device and requires an emailed one-time verification code
// ("new device verification required" / error == "device_error").
type NewDeviceChallenge struct {
	Server      string
	Email       string
	Message     string
	CodeInvalid bool
	CodeExpired bool
}

func (e *NewDeviceChallenge) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return "new device verification is required"
}

// IsNewDeviceChallenge reports whether err is the server requesting new-device
// email verification before allowing sign-in.
func IsNewDeviceChallenge(err error) (*NewDeviceChallenge, bool) {
	if ch, ok := errors.AsType[*NewDeviceChallenge](err); ok {
		return ch, true
	}
	return nil, false
}

var (
	// ErrNewDeviceCodeRequired reports an empty new-device verification code.
	ErrNewDeviceCodeRequired = errors.New("enter the verification code sent to your email")
	// ErrNewDeviceCodeInvalid reports a rejected new-device verification code.
	ErrNewDeviceCodeInvalid = errors.New("the verification code was not accepted")
	// ErrNewDeviceCodeExpired reports an expired new-device verification code.
	ErrNewDeviceCodeExpired = errors.New("the verification code has expired")
	// ErrNewDeviceResendUnsupported reports a server that does not expose
	// a new-device OTP resend route.
	ErrNewDeviceResendUnsupported = errors.New("this server does not support resending a new-device verification code")
	// ErrDeviceCheckUnsupported reports a server without /api/devices/knowndevice.
	ErrDeviceCheckUnsupported = errors.New("this server does not support known-device checks")
	// ErrDevicesListUnsupported reports a server without GET /api/devices.
	ErrDevicesListUnsupported = errors.New("this server does not support listing devices")
)

// parseNewDeviceChallenge identifies a server new-device email verification
// challenge from a token endpoint error. Two-factor challenges are parsed
// before this and never reach here.
func parseNewDeviceChallenge(ae *APIError) *NewDeviceChallenge {
	if ae == nil || len(ae.TwoFactor) > 0 || len(ae.TwoFactorProviders2) > 0 {
		return nil
	}
	codeLower := strings.ToLower(strings.TrimSpace(ae.Code))
	msgLower := strings.ToLower(strings.TrimSpace(ae.Message))

	isDeviceErr := codeLower == "device_error"
	mentionsNewDevice := strings.Contains(msgLower, "new device verification") ||
		strings.Contains(msgLower, "new device otp") ||
		strings.Contains(msgLower, "new device login") ||
		strings.Contains(msgLower, "device verification required")
	if !isDeviceErr && !mentionsNewDevice {
		return nil
	}
	ch := &NewDeviceChallenge{Message: ae.Message}
	if strings.Contains(msgLower, "expired") {
		ch.CodeExpired = true
	} else if strings.Contains(msgLower, "invalid") || strings.Contains(msgLower, "incorrect") || strings.Contains(msgLower, "wrong") {
		ch.CodeInvalid = true
	}
	return ch
}

// validateNewDeviceOTP trims and validates an emailed new-device OTP locally
// before contacting the token endpoint.
func validateNewDeviceOTP(code string) (string, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return "", ErrNewDeviceCodeRequired
	}
	if len(code) > 128 {
		return "", ErrNewDeviceCodeInvalid
	}
	for i := range len(code) {
		if code[i] < 0x20 || code[i] > 0x7e {
			return "", ErrNewDeviceCodeInvalid
		}
	}
	return code, nil
}

// OpenSessionWithNewDeviceOTP completes a password sign-in that previously
// received a NewDeviceChallenge by resending the password grant with the
// server's newDeviceOtp field. If the code is wrong or expired, no session is
// created; if the server also requires 2FA, *TwoFactorChallenge is returned
// without bypassing it.
func OpenSessionWithNewDeviceOTP(ctx context.Context, server, email, masterPassword, deviceID string, tr TransportOptions, otp string) (*Session, error) {
	cleanOTP, err := validateNewDeviceOTP(otp)
	if err != nil {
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
	tok, err := api.loginWithNewDeviceOTP(ctx, email, hash, cleanOTP)
	if err != nil {
		clear(mk)
		if ch, ok := IsNewDeviceChallenge(err); ok {
			ch.Email = email
			if ch.CodeExpired {
				return nil, fmt.Errorf("%w: %w", ErrNewDeviceCodeExpired, ch)
			}
			return nil, fmt.Errorf("%w: %w", ErrNewDeviceCodeInvalid, ch)
		}
		return nil, err
	}
	return sessionFromToken(api, email, kdf, mk, tok)
}

func (c *Client) loginWithNewDeviceOTP(ctx context.Context, email, hash, otp string) (*tokenResponse, error) {
	form := c.passwordForm(email, hash)
	form.Set("newDeviceOtp", otp)
	return c.tokenExchange(ctx, form)
}

// ResendNewDeviceOTP asks the server to email a fresh new-device verification
// code for this device identifier. It never transmits the plaintext master
// password (only the derived masterPasswordHash) and never bypasses a
// challenge or creates a session.
func ResendNewDeviceOTP(ctx context.Context, server, email, masterPassword, deviceID string, tr TransportOptions) error {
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
	defer clear(mk)
	hash := crypto.MasterPasswordHash(mk, masterPassword)

	body := map[string]string{
		"email":              email,
		"masterPasswordHash": hash,
		"deviceIdentifier":   api.DeviceID(),
	}
	headers := map[string]string{
		"Device-Identifier": api.DeviceID(),
	}
	err = api.do(ctx, http.MethodPost, api.ep.API+"/accounts/resend-new-device-otp", body, headers, nil)
	if err == nil {
		return nil
	}
	if !isRouteMissing(err) {
		return err
	}
	// Some servers mount resend under /identity.
	err = api.do(ctx, http.MethodPost, api.ep.Identity+"/accounts/resend-new-device-otp", body, headers, nil)
	if err == nil {
		return nil
	}
	if !isRouteMissing(err) {
		return err
	}
	return ErrNewDeviceResendUnsupported
}

func isRouteMissing(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	return ae.Status == http.StatusNotFound || ae.Status == http.StatusMethodNotAllowed || ae.Status == http.StatusNotImplemented
}

// CheckKnownDevice queries GET /api/devices/knowndevice to check whether the
// server recognizes deviceID for email.
func CheckKnownDevice(ctx context.Context, server, email, deviceID string, tr TransportOptions) (bool, error) {
	api := NewClientWith(server, deviceID, Endpoints{})
	if err := api.SetTransport(tr); err != nil {
		return false, err
	}
	api.initEndpoints(ctx)
	return api.CheckKnownDevice(ctx, email)
}

// CheckKnownDevice queries GET /api/devices/knowndevice on c's server.
func (c *Client) CheckKnownDevice(ctx context.Context, email string) (bool, error) {
	normEmail := NormalizeEmail(email)
	if normEmail == "" || strings.TrimSpace(c.deviceID) == "" {
		return false, nil
	}
	headers := map[string]string{
		"X-Request-Email":     base64.RawURLEncoding.EncodeToString([]byte(normEmail)),
		"X-Device-Identifier": c.deviceID,
	}
	var known bool
	if err := c.do(ctx, http.MethodGet, c.ep.API+"/devices/knowndevice", nil, headers, &known); err != nil {
		if isRouteMissing(err) {
			return false, ErrDeviceCheckUnsupported
		}
		return false, err
	}
	return known, nil
}

// ClearDeviceToken clears this device's push/device token binding on the
// server via PUT /api/devices/identifier/{deviceID}/clear-token (falling back
// to POST on 404/405). Supported by both Vaultwarden 1.30.5 and 1.37.5.
func (c *Client) ClearDeviceToken(ctx context.Context) error {
	if strings.TrimSpace(c.deviceID) == "" {
		return nil
	}
	endpoint := c.ep.API + "/devices/identifier/" + url.PathEscape(c.deviceID) + "/clear-token"
	err := c.do(ctx, http.MethodPut, endpoint, nil, nil, nil)
	if err != nil && isRouteMissing(err) {
		err = c.do(ctx, http.MethodPost, endpoint, nil, nil, nil)
	}
	return err
}

// ClearDeviceToken clears this session's server-side device token binding.
func (s *Session) ClearDeviceToken(ctx context.Context) error {
	if s == nil || s.API == nil {
		return nil
	}
	return s.API.ClearDeviceToken(ctx)
}

// DeviceInfo describes one device registered to the account on the server
// (GET /api/devices, supported on Vaultwarden 1.37.5+ / API 2024+).
type DeviceInfo struct {
	ID           string
	Name         string
	Identifier   string
	Type         int
	CreationDate time.Time
	Trusted      bool
}

// ListDevices fetches the devices registered to the account from GET /api/devices.
// Older servers (Vaultwarden 1.30.5) answer 404 and return ErrDevicesListUnsupported.
func (s *Session) ListDevices(ctx context.Context) ([]DeviceInfo, error) {
	if s == nil || s.Locked() {
		return nil, ErrAccountLocked
	}
	if s.API == nil {
		return nil, errors.New("no server connection")
	}
	if err := s.EnsureToken(ctx); err != nil {
		return nil, err
	}
	var resp struct {
		Data []struct {
			ID                 string `json:"id"`
			Name               string `json:"name"`
			Identifier         string `json:"identifier"`
			Type               int    `json:"type"`
			CreationDate       string `json:"creationDate"`
			EncryptedPublicKey string `json:"encryptedPublicKey"`
			EncryptedUserKey   string `json:"encryptedUserKey"`
		} `json:"data"`
	}
	if err := s.API.do(ctx, http.MethodGet, s.API.ep.API+"/devices", nil, nil, &resp); err != nil {
		if isRouteMissing(err) {
			s.API.mu.Lock()
			s.API.devicesUnsupported = true
			s.API.mu.Unlock()
			return nil, ErrDevicesListUnsupported
		}
		return nil, err
	}
	out := make([]DeviceInfo, 0, len(resp.Data))
	for _, d := range resp.Data {
		out = append(out, DeviceInfo{
			ID:           d.ID,
			Name:         d.Name,
			Identifier:   d.Identifier,
			Type:         d.Type,
			CreationDate: parseWireTime(d.CreationDate),
			Trusted:      d.EncryptedPublicKey != "" || d.EncryptedUserKey != "",
		})
	}
	return out, nil
}
