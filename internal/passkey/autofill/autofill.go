// Package autofill implements the platform-neutral side of the macOS
// AutoFill / Credential Provider integration for passkeys. It receives the
// system's registration and assertion requests, enforces relying-party
// matching, discoverability, user-handle and user-verification rules, and
// performs local authorization before decrypting a locked vault.
package autofill

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"vanguard/internal/passkey"
	"vanguard/internal/vault"
	"vanguard/internal/webauthn"
)

// UserVerification is the WebAuthn user-verification preference.
type UserVerification string

const (
	UserVerificationDiscouraged UserVerification = "discouraged"
	UserVerificationPreferred   UserVerification = "preferred"
	UserVerificationRequired    UserVerification = "required"
)

// Login is a login item the provider can offer a passkey from.
type Login struct {
	CipherID                string
	Name                    string
	UserName                string
	Passkeys                []vault.Passkey
	RequireUserVerification bool
	Deleted                 bool
}

// Entry is one passkey candidate the system UI can show.
type Entry struct {
	CipherID                string
	CipherName              string
	UserName                string
	Passkey                 vault.Passkey
	RequireUserVerification bool
}

// Environment is the app side the AutoFill service talks to. It is the only
// way the service reaches the vault, so a locked vault is never decrypted
// before Authorize succeeds.
type Environment interface {
	// Locked reports whether the vault needs local authorization before its
	// passkeys can be read.
	Locked() bool
	// Authorize asks the user to authorize locally (Touch ID, app password
	// or unlocking the vault). It returns ErrUserCanceled when the user
	// dismisses the prompt and ErrAuthUnavailable when local authorization
	// cannot be performed.
	Authorize(ctx context.Context, reason string) error
	// Logins returns the active login items with decrypted passkeys. Callers
	// must only invoke it after Authorize when the vault is locked.
	Logins(ctx context.Context) ([]Login, error)
	// SavePasskey stores a new or updated passkey on cipherID and returns the
	// stored passkey (including any server-populated fields). It must not
	// silently drop the login's other passkeys.
	SavePasskey(ctx context.Context, cipherID string, p vault.Passkey) (vault.Passkey, error)
	// UpdatePasskeyCounter persists an advanced signature counter for p.
	UpdatePasskeyCounter(ctx context.Context, cipherID string, p vault.Passkey, counter uint32) error
}

var (
	// ErrUserInteractionRequired tells the system it must present the
	// extension's UI (for example because the vault is locked). The system
	// then calls the interactive path instead of the silent one.
	ErrUserInteractionRequired = errors.New("autofill: user interaction required")
	// ErrUserSelectionRequired reports that more than one passkey matched
	// and the user must choose one.
	ErrUserSelectionRequired = errors.New("autofill: user selection required")
	// ErrUserCanceled reports that the user dismissed the local
	// authorization prompt.
	ErrUserCanceled = errors.New("autofill: user canceled")
	// ErrAuthUnavailable reports that local authorization could not be
	// performed on this device or session.
	ErrAuthUnavailable = errors.New("autofill: local authorization unavailable")
	// ErrAuthFailed reports that local authorization failed (for example a
	// failed biometric check).
	ErrAuthFailed = errors.New("autofill: local authorization failed")
	// ErrInvalidRequest reports a malformed system request.
	ErrInvalidRequest = errors.New("autofill: invalid request")
)

// RegistrationRequest is a system passkey registration request.
type RegistrationRequest struct {
	RPID                string
	ClientDataHash      []byte
	RPName              string
	CipherID            string
	UserName            string
	UserDisplayName     string
	UserHandle          []byte
	SupportedAlgorithms []int64
	ExcludedCredentials [][]byte
	UserVerification    UserVerification
}

// RegistrationResponse is what the system completes the request with.
type RegistrationResponse struct {
	RPID              string
	ClientDataHash    []byte
	CredentialID      []byte
	AttestationObject []byte
	Passkey           vault.Passkey
}

// AssertionRequest is a system passkey assertion request. CipherID and
// CredentialID narrow the choice when the user picked a credential in the
// system UI; AllowCredentials comes from the relying party.
type AssertionRequest struct {
	RPID             string
	ClientDataHash   []byte
	UserVerification UserVerification
	AllowCredentials [][]byte
	CredentialID     []byte
	CipherID         string
	UserHandle       []byte
	UserName         string
}

// AssertionResponse is what the system completes the assertion with.
type AssertionResponse struct {
	RPID              string
	CredentialID      []byte
	UserHandle        []byte
	AuthenticatorData []byte
	Signature         []byte
}

// Service handles AutoFill requests for one vault environment.
type Service struct {
	env Environment
	now func() time.Time
	// authGrace avoids prompting twice when the system lists credentials and
	// then asks for the selected one in two separate calls. It is scoped to
	// one relying party, so authorization for one site never satisfies
	// another; reprompt-marked items always authorize afresh.
	authGrace     time.Duration
	mu            sync.Mutex
	lastAuth      time.Time
	lastAuthScope string
	credLocks     map[string]*sync.Mutex
}

// NewService builds an AutoFill service for env.
func NewService(env Environment) *Service {
	return &Service{env: env, now: time.Now, authGrace: 2 * time.Minute}
}

// ListCandidates authorizes a locked vault and returns the passkeys matching
// req, for the system's credential list UI. The vault is not decrypted
// before Authorize succeeds.
func (s *Service) ListCandidates(ctx context.Context, req AssertionRequest) ([]Entry, error) {
	rpID, err := webauthn.ValidateRPIDName(req.RPID)
	if err != nil {
		return nil, err
	}
	if len(req.ClientDataHash) != 0 && len(req.ClientDataHash) != 32 {
		return nil, fmt.Errorf("%w: client data hash must be SHA-256", ErrInvalidRequest)
	}
	req.RPID = rpID
	if _, err := s.ensureAuthorized(ctx, "Use a passkey", rpID, UserVerificationDiscouraged, false); err != nil {
		return nil, err
	}
	logins, err := s.env.Logins(ctx)
	if err != nil {
		return nil, err
	}
	return matchEntries(logins, req), nil
}

// Register creates a passkey for the selected login and returns the
// attestation response the system gives to the relying party. Excluded
// credentials are refused; existing passkeys are never replaced.
func (s *Service) Register(ctx context.Context, req RegistrationRequest) (RegistrationResponse, error) {
	rpID, err := webauthn.ValidateRPIDName(req.RPID)
	if err != nil {
		return RegistrationResponse{}, err
	}
	if len(req.ClientDataHash) != 32 {
		return RegistrationResponse{}, fmt.Errorf("%w: client data hash must be SHA-256", ErrInvalidRequest)
	}
	pref := normalizeUV(req.UserVerification)
	userVerified, err := s.ensureAuthorized(ctx, "Create a passkey for "+rpID, rpID, pref, false)
	if err != nil {
		return RegistrationResponse{}, err
	}
	logins, err := s.env.Logins(ctx)
	if err != nil {
		return RegistrationResponse{}, err
	}
	if ids := excludedMatch(logins, req.ExcludedCredentials); len(ids) > 0 {
		return RegistrationResponse{}, webauthn.ErrCredentialExcluded
	}
	var target *Login
	if cipherID := strings.TrimSpace(req.CipherID); cipherID != "" {
		for i := range logins {
			if logins[i].CipherID == cipherID && !logins[i].Deleted {
				target = &logins[i]
				break
			}
		}
		if target == nil {
			return RegistrationResponse{}, webauthn.ErrCredentialNotFound
		}
	} else {
		// The system does not always carry our record identifier for a new
		// registration. Select the login whose username matches when there
		// is exactly one; otherwise the caller must ask the user to choose
		// and retry with CipherID.
		wanted := strings.TrimSpace(req.UserName)
		var matches []*Login
		for i := range logins {
			if logins[i].Deleted {
				continue
			}
			if wanted != "" && !strings.EqualFold(logins[i].UserName, wanted) {
				continue
			}
			matches = append(matches, &logins[i])
		}
		if len(matches) == 0 {
			return RegistrationResponse{}, webauthn.ErrCredentialNotFound
		}
		if len(matches) > 1 {
			return RegistrationResponse{}, ErrUserSelectionRequired
		}
		target = matches[0]
	}
	// Keep the login's own credential choices in step with the requested
	// login: a passkey registered to this RP must not collide with one
	// already stored on the login.
	for _, p := range target.Passkeys {
		for _, ex := range req.ExcludedCredentials {
			if id, err := webauthn.ParseCredentialID(p.CredentialID); err == nil && len(id) == len(ex) && subtle.ConstantTimeCompare(id, ex) == 1 {
				return RegistrationResponse{}, webauthn.ErrCredentialExcluded
			}
		}
	}
	alg, err := chooseAlgorithm(req.SupportedAlgorithms)
	if err != nil {
		return RegistrationResponse{}, err
	}
	userHandle := req.UserHandle
	if len(userHandle) == 0 {
		userHandle = make([]byte, 16)
		if _, err := rand.Read(userHandle); err != nil {
			return RegistrationResponse{}, err
		}
	}
	if len(userHandle) > 64 {
		return RegistrationResponse{}, webauthn.ErrInvalidUserHandle
	}
	userName := strings.TrimSpace(req.UserName)
	if userName == "" {
		userName = target.UserName
	}
	reg, err := webauthn.MakeCredentialForClientDataHash(webauthn.RegistrationHashOptions{
		RPID:               rpID,
		ClientDataHash:     req.ClientDataHash,
		UserHandle:         userHandle,
		Algorithm:          alg.ID,
		UserVerified:       userVerified,
		RequireUV:          pref == UserVerificationRequired,
		Discoverable:       true,
		ExcludeCredentials: req.ExcludedCredentials,
	})
	if err != nil {
		return RegistrationResponse{}, err
	}
	created := s.now().UTC()
	p, err := passkey.FromRegistration(reg, passkey.Metadata{
		RPID: rpID, RPName: strings.TrimSpace(req.RPName), UserName: userName,
		UserDisplayName: strings.TrimSpace(req.UserDisplayName), Discoverable: true, CreatedAt: created,
	})
	if err != nil {
		return RegistrationResponse{}, err
	}
	stored, err := s.env.SavePasskey(ctx, target.CipherID, p)
	if err != nil {
		return RegistrationResponse{}, err
	}
	credentialID := stored.CredentialID
	if credentialID == "" {
		credentialID = p.CredentialID
	}
	rawID, err := webauthn.ParseCredentialID(credentialID)
	if err != nil {
		return RegistrationResponse{}, err
	}
	return RegistrationResponse{
		RPID:              rpID,
		ClientDataHash:    append([]byte(nil), req.ClientDataHash...),
		CredentialID:      rawID,
		AttestationObject: reg.AttestationObject,
		Passkey:           stored,
	}, nil
}

// AssertionWithoutUI answers a system assertion request that must not show
// UI. A locked vault, a required user verification, a reprompt-marked login
// or an ambiguous choice returns ErrUserInteractionRequired so the system
// switches to the interactive path. This method never calls Authorize and
// therefore never decrypts a locked vault.
func (s *Service) AssertionWithoutUI(ctx context.Context, req AssertionRequest) (AssertionResponse, error) {
	rpID, err := webauthn.ValidateRPIDName(req.RPID)
	if err != nil {
		return AssertionResponse{}, err
	}
	if len(req.ClientDataHash) != 32 {
		return AssertionResponse{}, fmt.Errorf("%w: client data hash must be SHA-256", ErrInvalidRequest)
	}
	if s.env.Locked() {
		return AssertionResponse{}, ErrUserInteractionRequired
	}
	if normalizeUV(req.UserVerification) == UserVerificationRequired {
		return AssertionResponse{}, ErrUserInteractionRequired
	}
	req.RPID = rpID
	logins, err := s.env.Logins(ctx)
	if err != nil {
		return AssertionResponse{}, err
	}
	matches := matchEntries(logins, req)
	if len(matches) == 0 {
		return AssertionResponse{}, webauthn.ErrCredentialNotFound
	}
	if len(matches) > 1 {
		return AssertionResponse{}, ErrUserSelectionRequired
	}
	entry := matches[0]
	if entry.RequireUserVerification {
		return AssertionResponse{}, ErrUserInteractionRequired
	}
	return s.finishAssertion(ctx, entry, req, false)
}

// Assert answers an interactive system assertion request. When the vault is
// locked it authorizes and decrypts first; user verification and reprompt
// rules are enforced before signing. If several passkeys match and the
// request did not select one, it returns ErrUserSelectionRequired and the
// caller should list candidates and retry with CipherID or CredentialID.
func (s *Service) Assert(ctx context.Context, req AssertionRequest) (AssertionResponse, error) {
	rpID, err := webauthn.ValidateRPIDName(req.RPID)
	if err != nil {
		return AssertionResponse{}, err
	}
	if len(req.ClientDataHash) != 32 {
		return AssertionResponse{}, fmt.Errorf("%w: client data hash must be SHA-256", ErrInvalidRequest)
	}
	req.RPID = rpID
	pref := normalizeUV(req.UserVerification)
	wasRecent := !s.env.Locked() && s.recentlyAuthorized(rpID)
	userVerified, err := s.ensureAuthorized(ctx, "Use a passkey for "+rpID, rpID, pref, false)
	if err != nil {
		return AssertionResponse{}, err
	}
	freshAuth := userVerified && !wasRecent
	logins, err := s.env.Logins(ctx)
	if err != nil {
		return AssertionResponse{}, err
	}
	matches := matchEntries(logins, req)
	if len(matches) == 0 {
		return AssertionResponse{}, webauthn.ErrCredentialNotFound
	}
	if len(matches) > 1 {
		return AssertionResponse{}, ErrUserSelectionRequired
	}
	entry := matches[0]
	if len(req.UserHandle) > 0 {
		stored, err := passkey.UserHandleBytes(entry.Passkey)
		if err != nil {
			return AssertionResponse{}, err
		}
		if len(stored) != len(req.UserHandle) || subtle.ConstantTimeCompare(stored, req.UserHandle) != 1 {
			return AssertionResponse{}, webauthn.ErrUserHandleMismatch
		}
	}
	if entry.RequireUserVerification && !freshAuth {
		verified, err := s.ensureAuthorized(ctx, "Verify to use this passkey", rpID, UserVerificationRequired, true)
		if err != nil {
			return AssertionResponse{}, err
		}
		userVerified = verified
	}
	if pref == UserVerificationRequired && !userVerified {
		return AssertionResponse{}, webauthn.ErrUserVerificationRequired
	}
	return s.finishAssertion(ctx, entry, req, userVerified)
}

func (s *Service) finishAssertion(ctx context.Context, entry Entry, req AssertionRequest, userVerified bool) (AssertionResponse, error) {
	// Serialize assertions for the same credential and re-read its latest
	// counter under the lock, so two concurrent requests cannot sign the same
	// signature counter and lose an update.
	lock := s.credentialLock(entry.CipherID + "\x00" + entry.Passkey.CredentialID)
	lock.Lock()
	defer lock.Unlock()
	logins, err := s.env.Logins(ctx)
	if err != nil {
		return AssertionResponse{}, err
	}
	fresh, ok := findEntry(logins, entry.CipherID, entry.Passkey.CredentialID)
	if !ok {
		return AssertionResponse{}, webauthn.ErrCredentialNotFound
	}
	entry = fresh
	if entry.RequireUserVerification && !userVerified {
		return AssertionResponse{}, ErrUserInteractionRequired
	}
	opts := webauthn.AssertionOptions{
		RPID:             req.RPID,
		RequireUV:        normalizeUV(req.UserVerification) == UserVerificationRequired,
		AllowCredentials: req.AllowCredentials,
		UserHandle:       req.UserHandle,
	}
	p := entry.Passkey.Clone()
	if opts.RequireUV && !userVerified {
		return AssertionResponse{}, webauthn.ErrUserVerificationRequired
	}
	assertion, counter, err := passkey.SignAssertionHash(p, req.RPID, req.ClientDataHash, opts, userVerified)
	if err != nil {
		return AssertionResponse{}, err
	}
	if counter != p.Counter {
		p.Counter = counter
		if err := s.env.UpdatePasskeyCounter(ctx, entry.CipherID, p, counter); err != nil {
			return AssertionResponse{}, err
		}
	}
	return AssertionResponse{
		RPID:              req.RPID,
		CredentialID:      assertion.CredentialID,
		UserHandle:        assertion.UserHandle,
		AuthenticatorData: assertion.AuthenticatorData,
		Signature:         assertion.Signature,
	}, nil
}

func findEntry(logins []Login, cipherID, credentialID string) (Entry, bool) {
	for _, login := range logins {
		if login.Deleted || login.CipherID != cipherID {
			continue
		}
		for _, p := range login.Passkeys {
			if p.CredentialID == credentialID {
				return Entry{
					CipherID:                login.CipherID,
					CipherName:              login.Name,
					UserName:                p.UserName,
					Passkey:                 p.Clone(),
					RequireUserVerification: login.RequireUserVerification,
				}, true
			}
		}
	}
	return Entry{}, false
}

func (s *Service) credentialLock(key string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.credLocks == nil {
		s.credLocks = make(map[string]*sync.Mutex)
	}
	m := s.credLocks[key]
	if m == nil {
		m = &sync.Mutex{}
		s.credLocks[key] = m
	}
	return m
}

// ensureAuthorized performs local authorization when required and returns
// whether the user was verified. It unlocks a locked vault before any
// decryption and always prefers the caller's explicit preference. Cached
// authorization is scoped to scope (the relying party ID) so one site never
// inherits another site's verification.
func (s *Service) ensureAuthorized(ctx context.Context, reason, scope string, pref UserVerification, force bool) (bool, error) {
	locked := s.env.Locked()
	if locked {
		if err := s.authorize(ctx, reason, scope); err != nil {
			return false, err
		}
		if s.env.Locked() {
			return false, ErrAuthFailed
		}
		return true, nil
	}
	if force {
		if err := s.authorize(ctx, reason, scope); err != nil {
			if errors.Is(err, ErrAuthUnavailable) {
				return false, webauthn.ErrUserVerificationRequired
			}
			return false, err
		}
		return true, nil
	}
	switch pref {
	case UserVerificationRequired:
		if s.recentlyAuthorized(scope) {
			return true, nil
		}
		if err := s.authorize(ctx, reason, scope); err != nil {
			if errors.Is(err, ErrUserCanceled) {
				return false, err
			}
			if errors.Is(err, ErrAuthUnavailable) {
				return false, webauthn.ErrUserVerificationRequired
			}
			return false, err
		}
		return true, nil
	case UserVerificationPreferred:
		if s.recentlyAuthorized(scope) {
			return true, nil
		}
		if err := s.authorize(ctx, reason, scope); err != nil {
			if errors.Is(err, ErrUserCanceled) {
				return false, err
			}
			if errors.Is(err, ErrAuthUnavailable) {
				return false, nil
			}
			return false, err
		}
		return true, nil
	default:
		return false, nil
	}
}

func (s *Service) authorize(ctx context.Context, reason, scope string) error {
	err := s.env.Authorize(ctx, reason)
	if err == nil {
		s.mu.Lock()
		s.lastAuth = s.now()
		s.lastAuthScope = scope
		s.mu.Unlock()
		return nil
	}
	if errors.Is(err, ErrUserCanceled) || errors.Is(err, ErrAuthUnavailable) || errors.Is(err, ErrAuthFailed) {
		return err
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return ErrUserCanceled
	}
	return fmt.Errorf("%w: %w", ErrAuthFailed, err)
}

func (s *Service) recentlyAuthorized(scope string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastAuth.IsZero() || scope == "" || s.lastAuthScope != scope {
		return false
	}
	return s.now().Sub(s.lastAuth) <= s.authGrace && s.now().Sub(s.lastAuth) >= 0
}

func normalizeUV(uv UserVerification) UserVerification {
	switch uv {
	case UserVerificationRequired, UserVerificationPreferred, UserVerificationDiscouraged:
		return uv
	default:
		return UserVerificationPreferred
	}
}

func chooseAlgorithm(supported []int64) (webauthn.Algorithm, error) {
	if len(supported) == 0 {
		alg, _ := webauthn.AlgorithmByID(webauthn.AlgES256)
		return alg, nil
	}
	// Prefer ES256 when offered, then the first supported algorithm.
	for _, want := range []int64{webauthn.AlgES256, webauthn.AlgES384, webauthn.AlgES512} {
		if slices.Contains(supported, want) {
			alg, _ := webauthn.AlgorithmByID(want)
			return alg, nil
		}
	}
	return webauthn.Algorithm{}, fmt.Errorf("%w: no supported algorithm offered", webauthn.ErrUnsupportedAlgorithm)
}

func excludedMatch(logins []Login, excluded [][]byte) []string {
	if len(excluded) == 0 {
		return nil
	}
	var hits []string
	for _, login := range logins {
		if login.Deleted {
			continue
		}
		for _, p := range login.Passkeys {
			id, err := webauthn.ParseCredentialID(p.CredentialID)
			if err != nil {
				continue
			}
			for _, ex := range excluded {
				if len(id) == len(ex) && subtle.ConstantTimeCompare(id, ex) == 1 {
					hits = append(hits, p.CredentialID)
				}
			}
		}
	}
	return hits
}

// matchEntries filters the decrypted logins to the passkeys a request allows.
// The rules follow WebAuthn and Bitwarden: the passkey must belong to the
// requested rpID; an explicit credential ID or allow-list narrows the choice;
// discovery without an allow-list only offers discoverable credentials.
func matchEntries(logins []Login, req AssertionRequest) []Entry {
	var out []Entry
	haveCredFilter := len(req.CredentialID) > 0
	haveAllow := len(req.AllowCredentials) > 0
	for _, login := range logins {
		if login.Deleted {
			continue
		}
		if req.CipherID != "" && login.CipherID != req.CipherID {
			continue
		}
		for _, p := range login.Passkeys {
			if !passkey.MatchRPID(p, req.RPID) {
				continue
			}
			id, err := webauthn.ParseCredentialID(p.CredentialID)
			if err != nil {
				continue
			}
			if haveCredFilter && !equalID(id, req.CredentialID) {
				continue
			}
			if haveAllow {
				allowed := false
				for _, a := range req.AllowCredentials {
					if equalID(id, a) {
						allowed = true
						break
					}
				}
				if !allowed {
					continue
				}
			}
			if !haveCredFilter && !haveAllow && !p.Discoverable {
				continue
			}
			if !haveCredFilter {
				if len(req.UserHandle) > 0 {
					handle, err := webauthn.DecodeBase64URL(p.UserHandle)
					if err != nil || !equalID(handle, req.UserHandle) {
						continue
					}
				}
			} else if len(req.UserName) > 0 && p.UserName != "" && p.UserName != req.UserName {
				continue
			}
			out = append(out, Entry{
				CipherID:                login.CipherID,
				CipherName:              login.Name,
				UserName:                p.UserName,
				Passkey:                 p.Clone(),
				RequireUserVerification: login.RequireUserVerification,
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CipherName != out[j].CipherName {
			return out[i].CipherName < out[j].CipherName
		}
		if out[i].UserName != out[j].UserName {
			return out[i].UserName < out[j].UserName
		}
		return out[i].Passkey.CredentialID < out[j].Passkey.CredentialID
	})
	return out
}

func equalID(a, b []byte) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare(a, b) == 1
}

// SystemErrorCode maps an error to the macOS AuthenticationServices error
// names the Swift extension reports with ASExtensionError.
func SystemErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrUserCanceled):
		return "userCanceled"
	case errors.Is(err, ErrUserInteractionRequired), errors.Is(err, ErrUserSelectionRequired), errors.Is(err, webauthn.ErrUserVerificationRequired):
		return "userInteractionRequired"
	case errors.Is(err, webauthn.ErrCredentialNotFound):
		return "credentialIdentityNotFound"
	case errors.Is(err, webauthn.ErrCredentialExcluded):
		return "matchedExcludedCredential"
	case errors.Is(err, webauthn.ErrUserHandleMismatch), errors.Is(err, webauthn.ErrRPIDMismatch), errors.Is(err, webauthn.ErrRPIDNotAllowed):
		return "failed"
	case errors.Is(err, webauthn.ErrUnsupportedAlgorithm):
		return "notSupported"
	default:
		return "failed"
	}
}
