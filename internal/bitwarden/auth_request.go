package bitwarden

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"vanguard/internal/crypto"
)

const (
	// AuthRequestTypeAuthenticateAndUnlock requests passwordless sign-in and
	// vault unlock from an already-unlocked device.
	AuthRequestTypeAuthenticateAndUnlock = 0

	// AuthRequestTTL matches Bitwarden/Vaultwarden's 15-minute request lifetime.
	AuthRequestTTL = 15 * time.Minute
)

// AuthRequestStatus is the current state of a pending Login-with-Device
// request on the requesting client.
type AuthRequestStatus int

const (
	AuthRequestPending AuthRequestStatus = iota
	AuthRequestApproved
	AuthRequestDenied
	AuthRequestExpired
)

var (
	// ErrAuthRequestUnsupported reports a server that disabled or lacks the
	// /api/auth-requests endpoints.
	ErrAuthRequestUnsupported = errors.New("this server does not support log in with device")
	// ErrAuthRequestDeviceUnknown reports a server (such as Vaultwarden 1.32+)
	// that requires a device to have logged in with a master password before
	// initiating Login with Device.
	ErrAuthRequestDeviceUnknown = errors.New("this device is not yet recognized by the server; sign in with your master password once on this device first")
	// ErrAuthRequestDenied reports that the approving device denied the request.
	ErrAuthRequestDenied = errors.New("login request was denied")
	// ErrAuthRequestExpired reports that the login request timed out or expired.
	ErrAuthRequestExpired = errors.New("login request expired")
	// ErrAuthRequestConsumed reports an attempt to replay or reuse an auth
	// request that was already completed, denied, cancelled, or expired.
	ErrAuthRequestConsumed = errors.New("login request has already been used or cancelled")
	// ErrAuthRequestInvalidKey reports a malformed, tampered, or undecryptable
	// key payload in an auth-request response.
	ErrAuthRequestInvalidKey = errors.New("approved login response contained an invalid key")
	// ErrAuthRequestApprovalLocked reports an attempt to approve or deny a
	// request while the approving account is locked.
	ErrAuthRequestApprovalLocked = errors.New("unlock this account before responding to a login request")
	// ErrAuthRequestAlreadyHandled reports a request that was already approved,
	// denied, or expired on the server.
	ErrAuthRequestAlreadyHandled = errors.New("login request is no longer pending")
	// ErrAuthRequestPhraseMismatch reports a fingerprint phrase mismatch
	// between what the user confirmed and the request's public key.
	ErrAuthRequestPhraseMismatch = errors.New("matching code no longer matches the request key")
)

// AuthRequest is one Login-with-Device request as seen by either the
// requesting client or an already-unlocked approving device.
type AuthRequest struct {
	ID                string
	PublicKey         string
	RequestDeviceType string
	RequestIPAddress  string
	Origin            string
	Key               string
	CreationDate      time.Time
	ResponseDate      time.Time
	RequestApproved   *bool
	// FingerprintPhrase is derived locally from (email, PublicKey) so the user
	// can verify both devices display the exact same 5-word matching code.
	FingerprintPhrase string
}

// IsExpired reports whether the request has passed its server lifetime.
func (r AuthRequest) IsExpired(now time.Time) bool {
	return !r.CreationDate.IsZero() && now.Sub(r.CreationDate) > AuthRequestTTL
}

// IsApproved reports whether the approving device explicitly approved the
// request and attached an RSA-encrypted key envelope.
func (r AuthRequest) IsApproved() bool {
	return r.RequestApproved != nil && *r.RequestApproved && strings.TrimSpace(r.Key) != ""
}

// IsDenied reports whether the approving device explicitly denied the request.
// On /auth-requests/{id}/response, pending requests carry requestApproved: null
// while denied requests carry requestApproved: false (Vaultwarden 1.30.5 leaves
// responseDate null on denial).
func (r AuthRequest) IsDenied() bool {
	return r.RequestApproved != nil && !*r.RequestApproved
}

// IsPending reports whether the request has not been answered and has not expired.
func (r AuthRequest) IsPending(now time.Time) bool {
	if !r.ResponseDate.IsZero() {
		return false
	}
	if r.RequestApproved != nil && *r.RequestApproved {
		return false
	}
	return !r.IsExpired(now)
}

type wireAuthRequest struct {
	ID                string `json:"id"`
	PublicKey         string `json:"publicKey"`
	RequestDeviceType string `json:"requestDeviceType"`
	RequestIPAddress  string `json:"requestIpAddress"`
	Origin            string `json:"origin"`
	Key               string `json:"key"`
	CreationDate      string `json:"creationDate"`
	ResponseDate      string `json:"responseDate"`
	RequestApproved   *bool  `json:"requestApproved"`
}

func (w wireAuthRequest) toModel() AuthRequest {
	var approved *bool
	if w.RequestApproved != nil {
		v := *w.RequestApproved
		approved = &v
	}
	return AuthRequest{
		ID:                strings.TrimSpace(w.ID),
		PublicKey:         strings.TrimSpace(w.PublicKey),
		RequestDeviceType: strings.TrimSpace(w.RequestDeviceType),
		RequestIPAddress:  strings.TrimSpace(w.RequestIPAddress),
		Origin:            strings.TrimSpace(w.Origin),
		Key:               strings.TrimSpace(w.Key),
		CreationDate:      parseWireTime(w.CreationDate),
		ResponseDate:      parseWireTime(w.ResponseDate),
		RequestApproved:   approved,
	}
}

// PendingLoginRequest holds the in-memory state of an outgoing Login-with-Device
// request while waiting for approval. Its ephemeral RSA private key and
// accessCode live strictly in memory, are never logged or persisted, and are
// scrubbed as soon as the request completes, denies, cancels, or expires.
type PendingLoginRequest struct {
	ID                string
	Server            string
	Email             string
	DeviceID          string
	Origin            string
	DeviceType        string
	FingerprintPhrase string
	CreationDate      time.Time
	ExpiresAt         time.Time

	client    *Client
	pubKeyB64 string

	mu         sync.Mutex
	accessCode string
	privKey    *rsa.PrivateKey
	consumed   bool
}

// StartDeviceLogin initiates a passwordless Login-with-Device request on
// server for email. No master password or user key is sent; only the email,
// device identifier, random access code, and a fresh ephemeral RSA-2048 public
// key are transmitted.
func StartDeviceLogin(ctx context.Context, server, email, deviceID string, tr TransportOptions) (*PendingLoginRequest, error) {
	normEmail := NormalizeEmail(email)
	if normEmail == "" {
		return nil, errors.New("email address is required")
	}
	api := NewClientWith(server, deviceID, Endpoints{})
	if err := api.SetTransport(tr); err != nil {
		return nil, err
	}
	api.initEndpoints(ctx)

	caps := api.capabilitiesSnapshot()
	if !caps.AuthRequestsSupported {
		return nil, ErrAuthRequestUnsupported
	}

	known, knownErr := api.CheckKnownDevice(ctx, normEmail)

	priv, spkiDER, spkiB64, err := crypto.GenerateEphemeralRSAKey()
	if err != nil {
		return nil, err
	}
	words, err := crypto.FingerprintPhrase(normEmail, spkiDER)
	if err != nil {
		crypto.ZeroRSAPrivateKey(priv)
		return nil, err
	}
	accessCode, err := crypto.GenerateAccessCode()
	if err != nil {
		crypto.ZeroRSAPrivateKey(priv)
		return nil, err
	}

	body := map[string]any{
		"email":            normEmail,
		"publicKey":        spkiB64,
		"deviceIdentifier": api.DeviceID(),
		"accessCode":       accessCode,
		"type":             AuthRequestTypeAuthenticateAndUnlock,
	}
	headers := map[string]string{
		"Auth-Email":        base64.RawURLEncoding.EncodeToString([]byte(normEmail)),
		"Device-Identifier": api.DeviceID(),
	}
	var resp wireAuthRequest
	if err := api.do(ctx, http.MethodPost, api.ep.API+"/auth-requests", body, headers, &resp); err != nil {
		crypto.ZeroRSAPrivateKey(priv)
		if isRouteMissing(err) {
			api.mu.Lock()
			api.authReqUnsupported = true
			api.mu.Unlock()
			return nil, ErrAuthRequestUnsupported
		}
		// Vaultwarden 1.32+ (including 1.37.5) rejects unknown devices on
		// POST /api/auth-requests with 400 "AuthRequest doesn't exist".
		if isAuthRequestNotFound(err) && knownErr == nil && !known {
			return nil, ErrAuthRequestDeviceUnknown
		}
		return nil, err
	}
	model := resp.toModel()
	if model.ID == "" {
		crypto.ZeroRSAPrivateKey(priv)
		return nil, errors.New("server did not return an auth request ID")
	}
	if model.PublicKey != "" && model.PublicKey != spkiB64 {
		crypto.ZeroRSAPrivateKey(priv)
		return nil, ErrAuthRequestInvalidKey
	}
	now := time.Now().UTC()
	created := model.CreationDate
	if created.IsZero() {
		created = now
	}
	expires := created.Add(AuthRequestTTL)
	if expires.Before(now) {
		expires = now.Add(AuthRequestTTL)
	}
	origin := model.Origin
	if origin == "" {
		origin = api.server
	}
	devType := model.RequestDeviceType
	if devType == "" {
		devType = defaultDeviceTypeLabel()
	}
	return &PendingLoginRequest{
		ID:                model.ID,
		Server:            api.server,
		Email:             normEmail,
		DeviceID:          api.DeviceID(),
		Origin:            origin,
		DeviceType:        devType,
		FingerprintPhrase: crypto.FormatFingerprintPhrase(words),
		CreationDate:      created,
		ExpiresAt:         expires,
		client:            api,
		pubKeyB64:         spkiB64,
		accessCode:        accessCode,
		privKey:           priv,
	}, nil
}

func defaultDeviceTypeLabel() string {
	switch platformOS() {
	case "windows":
		return "Windows Desktop"
	case "linux":
		return "Linux Desktop"
	default:
		return "macOS Desktop"
	}
}

func isAuthRequestNotFound(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	if ae.Status == http.StatusNotFound {
		return true
	}
	if ae.Status == http.StatusBadRequest {
		msg := strings.ToLower(ae.Message)
		return strings.Contains(msg, "authrequest") || strings.Contains(msg, "auth request")
	}
	return false
}

// Cancel marks the request consumed and immediately zeroes its ephemeral
// private key and access code so it can never be polled or completed again.
func (r *PendingLoginRequest) Cancel() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.wipeLocked()
	r.mu.Unlock()
}

func (r *PendingLoginRequest) wipeLocked() {
	r.consumed = true
	r.accessCode = ""
	if r.privKey != nil {
		crypto.ZeroRSAPrivateKey(r.privKey)
		r.privKey = nil
	}
}

// Poll checks the server once for an approval or denial of this login request.
func (r *PendingLoginRequest) Poll(ctx context.Context) (AuthRequestStatus, *AuthRequest, error) {
	if r == nil {
		return AuthRequestExpired, nil, ErrAuthRequestConsumed
	}
	r.mu.Lock()
	if r.consumed || r.privKey == nil || r.accessCode == "" {
		r.mu.Unlock()
		return AuthRequestExpired, nil, ErrAuthRequestConsumed
	}
	if !r.ExpiresAt.IsZero() && time.Now().UTC().After(r.ExpiresAt) {
		r.wipeLocked()
		r.mu.Unlock()
		return AuthRequestExpired, nil, ErrAuthRequestExpired
	}
	code := r.accessCode
	r.mu.Unlock()

	endpoint := r.client.ep.API + "/auth-requests/" + url.PathEscape(r.ID) + "/response?code=" + url.QueryEscape(code)
	var wire wireAuthRequest
	if err := r.client.do(ctx, http.MethodGet, endpoint, nil, nil, &wire); err != nil {
		if isAuthRequestNotFound(err) {
			r.mu.Lock()
			expired := !r.ExpiresAt.IsZero() && time.Now().UTC().After(r.ExpiresAt)
			r.wipeLocked()
			r.mu.Unlock()
			if expired {
				return AuthRequestExpired, nil, ErrAuthRequestExpired
			}
			// Vaultwarden 1.37.5 deletes/invalidates a denied auth request so
			// the response endpoint answers 400 "AuthRequest doesn't exist".
			return AuthRequestDenied, nil, ErrAuthRequestDenied
		}
		return AuthRequestPending, nil, err
	}
	model := wire.toModel()
	if model.ID != "" && model.ID != r.ID {
		return AuthRequestPending, nil, ErrAuthRequestInvalidKey
	}
	if model.PublicKey != "" && model.PublicKey != r.pubKeyB64 {
		r.Cancel()
		return AuthRequestDenied, nil, ErrAuthRequestInvalidKey
	}
	if model.IsDenied() {
		r.Cancel()
		return AuthRequestDenied, &model, ErrAuthRequestDenied
	}
	if model.IsExpired(time.Now().UTC()) {
		r.Cancel()
		return AuthRequestExpired, &model, ErrAuthRequestExpired
	}
	if model.IsApproved() {
		model.FingerprintPhrase = r.FingerprintPhrase
		return AuthRequestApproved, &model, nil
	}
	return AuthRequestPending, &model, nil
}

// Complete finishes an approved Login-with-Device request: it atomically
// consumes the single-use request, decrypts the RSA-wrapped key with the
// ephemeral private key, exchanges the authRequest + accessCode for OAuth
// tokens, and returns an unlocked Session. Calling Complete a second time
// (replay) or with a non-approved response is always refused without touching
// the token endpoint.
func (r *PendingLoginRequest) Complete(ctx context.Context, approved *AuthRequest) (*Session, error) {
	if r == nil {
		return nil, ErrAuthRequestConsumed
	}
	if approved == nil || !approved.IsApproved() {
		return nil, ErrAuthRequestDenied
	}
	if approved.ID != "" && approved.ID != r.ID {
		return nil, ErrAuthRequestInvalidKey
	}
	if approved.PublicKey != "" && approved.PublicKey != r.pubKeyB64 {
		return nil, ErrAuthRequestInvalidKey
	}

	r.mu.Lock()
	if r.consumed || r.privKey == nil || r.accessCode == "" {
		r.mu.Unlock()
		return nil, ErrAuthRequestConsumed
	}
	if !r.ExpiresAt.IsZero() && time.Now().UTC().After(r.ExpiresAt) {
		r.wipeLocked()
		r.mu.Unlock()
		return nil, ErrAuthRequestExpired
	}
	// Consume single-use state immediately to prevent concurrent or repeated replay.
	r.consumed = true
	priv := r.privKey
	code := r.accessCode
	r.privKey = nil
	r.accessCode = ""
	r.mu.Unlock()
	defer crypto.ZeroRSAPrivateKey(priv)

	// Decrypt and validate the RSA-wrapped key BEFORE exchanging the token so
	// an invalid or tampered response never creates a session.
	rawKey, err := crypto.DecryptRSA(approved.Key, priv)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrAuthRequestInvalidKey, err)
	}
	defer clear(rawKey)
	if len(rawKey) != 32 {
		sym, verr := crypto.ValidateEncodedUserKey(rawKey)
		if verr != nil {
			return nil, ErrAuthRequestInvalidKey
		}
		sym.Clear()
	}

	form := r.client.passwordForm(r.Email, code)
	form.Set("authRequest", r.ID)
	tok, err := r.client.tokenExchange(ctx, form)
	if err != nil {
		return nil, err
	}
	return sessionFromAuthRequestToken(ctx, r.client, r.Email, rawKey, tok)
}

// sessionFromAuthRequestToken builds an unlocked Session from a passwordless
// authRequest token exchange using either an encoded user key (64-byte V1 or
// padded COSE V2) or a 32-byte master key (older Bitwarden clients).
func sessionFromAuthRequestToken(ctx context.Context, api *Client, email string, rawKey []byte, tok *tokenResponse) (*Session, error) {
	wrappedUserKey := tok.encryptedUserKey()
	kdf := tok.kdfParams()
	if kdf.Iterations <= 0 {
		if preKDF, err := api.prelogin(ctx, email); err == nil {
			kdf = preKDF
		}
	}

	var userKey []byte
	var sym *crypto.SymmetricKey
	var mk, enc, mac []byte
	if len(rawKey) == 32 {
		if wrappedUserKey == "" {
			return nil, errors.New("the server did not return the wrapped user key")
		}
		mk = make([]byte, 32)
		copy(mk, rawKey)
		enc, mac = crypto.StretchMasterKey(mk)
		uk, err := unwrapUserKeyBytes(wrappedUserKey, enc, mac, ErrAuthRequestInvalidKey)
		if err != nil {
			clear(mk)
			clear(enc)
			clear(mac)
			return nil, err
		}
		parsed, perr := crypto.ValidateEncodedUserKey(uk)
		if perr != nil {
			clear(uk)
			clear(mk)
			clear(enc)
			clear(mac)
			return nil, ErrAuthRequestInvalidKey
		}
		userKey = uk
		sym = parsed
	} else {
		parsed, perr := crypto.ValidateEncodedUserKey(rawKey)
		if perr != nil {
			return nil, ErrAuthRequestInvalidKey
		}
		userKey = append([]byte(nil), rawKey...)
		sym = parsed
		// If the server returned the user's encrypted private key, verify the
		// recovered user key decrypts it so bogus keys are rejected.
		if privKey := tok.privateKey(); privKey != "" {
			plainPriv, err := sym.UnwrapPrivateKey(privKey)
			if errors.Is(err, crypto.ErrUnsupportedV2Encryption) {
				sym.Clear()
				clear(userKey)
				return nil, ErrUnsupportedV2Encryption
			}
			if err != nil {
				sym.Clear()
				clear(userKey)
				return nil, ErrAuthRequestInvalidKey
			}
			clear(plainPriv)
		}
	}

	s := &Session{
		API:                 api,
		Email:               email,
		KDF:                 kdf,
		EncryptedUserKey:    wrappedUserKey,
		EncryptedPrivateKey: tok.privateKey(),
		AccountKeys:         tok.AccountKeys.Clone(),
		UserKeyID:           tok.userKeyID(),
		AccessToken:         tok.AccessToken,
		RefreshToken:        tok.RefreshToken,
		TwoFactorToken:      strings.TrimSpace(tok.TwoFactorToken),
		masterKey:           mk,
		stretchEnc:          enc,
		stretchMac:          mac,
	}
	if verr := s.verifyAndLoadV2StateLocked(sym); verr != nil {
		sym.Clear()
		clear(userKey)
		clear(mk)
		clear(enc)
		clear(mac)
		if errors.Is(verr, ErrUnsupportedV2Encryption) {
			return nil, ErrUnsupportedV2Encryption
		}
		return nil, ErrAuthRequestInvalidKey
	}
	s.setUserKeyLocked(userKey, sym)
	clear(userKey)
	s.UserID = crypto.JWTSubject(tok.AccessToken)
	s.WireClient()
	if tok.ExpiresIn > 0 {
		s.tokenExpiry = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	if sealed, err := s.SealTokens(); err == nil {
		s.EncryptedTokens = sealed
	}
	return s, nil
}

// PendingAuthRequests lists unexpired, unanswered Login-with-Device requests
// targeting this unlocked account. Uses GET /api/auth-requests/pending on
// current servers (Vaultwarden 1.37.5) and falls back to GET /api/auth-requests
// on older servers (Vaultwarden 1.30.5). Each request's 5-word matching code
// is derived locally from (s.Email, req.PublicKey).
func (s *Session) PendingAuthRequests(ctx context.Context) ([]AuthRequest, error) {
	if s == nil || s.Locked() {
		return nil, ErrAuthRequestApprovalLocked
	}
	if s.API == nil {
		return nil, errors.New("no server connection")
	}
	if err := s.EnsureToken(ctx); err != nil {
		return nil, err
	}
	caps := s.API.ServerCapabilities(ctx)
	if !caps.AuthRequestsSupported {
		return nil, ErrAuthRequestUnsupported
	}

	var listResp struct {
		Data []wireAuthRequest `json:"data"`
	}
	var err error
	if caps.PendingAuthRequestsEndpoint {
		err = s.API.do(ctx, http.MethodGet, s.API.ep.API+"/auth-requests/pending", nil, nil, &listResp)
		if err != nil && (isRouteMissing(err) || isAuthRequestNotFound(err)) {
			// Vaultwarden 1.30.5 matches /auth-requests/pending as <uuid>="pending"
			// and answers 400 "AuthRequest doesn't exist". Fall back to /auth-requests.
			s.API.mu.Lock()
			s.API.pendingAuthReqFallback = true
			s.API.mu.Unlock()
			listResp.Data = nil
			err = s.API.do(ctx, http.MethodGet, s.API.ep.API+"/auth-requests", nil, nil, &listResp)
		}
	} else {
		err = s.API.do(ctx, http.MethodGet, s.API.ep.API+"/auth-requests", nil, nil, &listResp)
	}
	if err != nil {
		if isRouteMissing(err) {
			s.API.mu.Lock()
			s.API.authReqUnsupported = true
			s.API.mu.Unlock()
			return nil, ErrAuthRequestUnsupported
		}
		return nil, err
	}

	now := time.Now().UTC()
	out := make([]AuthRequest, 0, len(listResp.Data))
	for _, w := range listResp.Data {
		m := w.toModel()
		if m.ID == "" || !m.IsPending(now) {
			continue
		}
		_, der, perr := crypto.ParsePublicKeySPKI(m.PublicKey)
		if perr != nil {
			continue
		}
		words, ferr := crypto.FingerprintPhrase(s.Email, der)
		if ferr != nil {
			continue
		}
		m.FingerprintPhrase = crypto.FormatFingerprintPhrase(words)
		if m.Origin == "" {
			m.Origin = s.Server()
		}
		out = append(out, m)
	}
	return out, nil
}

// GetAuthRequest fetches one auth request by ID for this unlocked account and
// computes its 5-word matching code locally.
func (s *Session) GetAuthRequest(ctx context.Context, id string) (AuthRequest, error) {
	if s == nil || s.Locked() {
		return AuthRequest{}, ErrAuthRequestApprovalLocked
	}
	if s.API == nil {
		return AuthRequest{}, errors.New("no server connection")
	}
	if strings.TrimSpace(id) == "" {
		return AuthRequest{}, errors.New("auth request ID is required")
	}
	if err := s.EnsureToken(ctx); err != nil {
		return AuthRequest{}, err
	}
	var w wireAuthRequest
	if err := s.API.do(ctx, http.MethodGet, s.API.ep.API+"/auth-requests/"+url.PathEscape(id), nil, nil, &w); err != nil {
		if isAuthRequestNotFound(err) {
			return AuthRequest{}, ErrAuthRequestAlreadyHandled
		}
		return AuthRequest{}, err
	}
	m := w.toModel()
	_, der, err := crypto.ParsePublicKeySPKI(m.PublicKey)
	if err != nil {
		return AuthRequest{}, fmt.Errorf("%w: %w", ErrAuthRequestInvalidKey, err)
	}
	words, err := crypto.FingerprintPhrase(s.Email, der)
	if err != nil {
		return AuthRequest{}, err
	}
	m.FingerprintPhrase = crypto.FormatFingerprintPhrase(words)
	if m.Origin == "" {
		m.Origin = s.Server()
	}
	return m, nil
}

// ApproveAuthRequest approves a pending Login-with-Device request from an
// unlocked session. The session's user key is encrypted with the requesting
// device's ephemeral RSA-2048 public key (RSA-OAEP, type 4 EncString); neither
// the master password, master password hash, plaintext user key, nor decrypted
// vault ever leaves the device. Lock state is verified before key extraction
// and again immediately before sending the approval.
func (s *Session) ApproveAuthRequest(ctx context.Context, req AuthRequest) error {
	if s == nil {
		return ErrAuthRequestApprovalLocked
	}
	if strings.TrimSpace(req.ID) == "" {
		return errors.New("auth request ID is required")
	}
	if req.IsExpired(time.Now().UTC()) {
		return ErrAuthRequestExpired
	}
	if !req.IsPending(time.Now().UTC()) {
		return ErrAuthRequestAlreadyHandled
	}

	s.mu.Lock()
	if s.locked() {
		s.mu.Unlock()
		return ErrAuthRequestApprovalLocked
	}
	userKey := make([]byte, len(s.userKey))
	copy(userKey, s.userKey)
	email := s.Email
	s.mu.Unlock()
	defer clear(userKey)

	pub, der, err := crypto.ParsePublicKeySPKI(req.PublicKey)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAuthRequestInvalidKey, err)
	}
	words, err := crypto.FingerprintPhrase(email, der)
	if err != nil {
		return err
	}
	computedPhrase := crypto.FormatFingerprintPhrase(words)
	if req.FingerprintPhrase != "" && req.FingerprintPhrase != computedPhrase {
		return ErrAuthRequestPhraseMismatch
	}

	encryptedKey, err := crypto.EncryptRSA(userKey, pub, crypto.EncTypeRSA2048OAEP1)
	if err != nil {
		return err
	}

	if err := s.EnsureToken(ctx); err != nil {
		return err
	}
	// Re-check lock state immediately before sending the approval so a lock
	// racing with key wrapping can never approve a login.
	if s.Locked() {
		return ErrAuthRequestApprovalLocked
	}

	body := map[string]any{
		"deviceIdentifier":   s.DeviceID(),
		"key":                encryptedKey,
		"masterPasswordHash": nil,
		"requestApproved":    true,
	}
	if err := s.API.do(ctx, http.MethodPut, s.API.ep.API+"/auth-requests/"+url.PathEscape(req.ID), body, nil, nil); err != nil {
		if isAuthRequestNotFound(err) {
			return ErrAuthRequestAlreadyHandled
		}
		return err
	}
	return nil
}

// DenyAuthRequest explicitly rejects a pending Login-with-Device request.
func (s *Session) DenyAuthRequest(ctx context.Context, reqID string) error {
	if s == nil || s.Locked() {
		return ErrAuthRequestApprovalLocked
	}
	if strings.TrimSpace(reqID) == "" {
		return errors.New("auth request ID is required")
	}
	if err := s.EnsureToken(ctx); err != nil {
		return err
	}
	if s.Locked() {
		return ErrAuthRequestApprovalLocked
	}
	body := map[string]any{
		"deviceIdentifier":   s.DeviceID(),
		"key":                "",
		"masterPasswordHash": nil,
		"requestApproved":    false,
	}
	if err := s.API.do(ctx, http.MethodPut, s.API.ep.API+"/auth-requests/"+url.PathEscape(reqID), body, nil, nil); err != nil {
		if isAuthRequestNotFound(err) {
			return ErrAuthRequestAlreadyHandled
		}
		return err
	}
	return nil
}
