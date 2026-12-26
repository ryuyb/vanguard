package bitwarden

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/x509"
	"errors"
	"fmt"
	"math"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"vanguard/internal/vault"

	"vanguard/internal/crypto"
)

// platformOS names the system this runs on, for the device type header.
func platformOS() string { return runtime.GOOS }

// Session is one logged-in account: the keys that decrypt the vault and
// the client that talks to the server for it. The master key and user key
// live here, not on disk: locking drops them and unlocking derives them
// again from the master password.
type Session struct {
	API *Client

	Email, UserID, Name, Hint string
	// AuthMethod records how this session authenticated ("password" or "sso"),
	// SSOOrgIdentifier remembers the enterprise organization identifier used
	// for SSO sign-in, and NoMasterPassword marks SSO accounts that rely on
	// Key Connector or Trusted Device decryption instead of a master password.
	AuthMethod       string
	SSOOrgIdentifier string
	NoMasterPassword bool

	// KDF is what the server said the account's master key uses, and
	// encryptedUserKey is the user key wrapped with the stretched master
	// key: unlocking re-derives the master key and unwraps it.
	KDF                 crypto.KDFParams
	EncryptedUserKey    string
	EncryptedPrivateKey string
	// AccountKeys holds the V2 accountKeys metadata (wrappedSigningKey,
	// signedPublicKey, securityState) so offline unlocks can verify V2 state.
	AccountKeys *AccountKeys
	// UserKeyID is the lowercase hex KeyId of the account's user key when
	// supplied by the server or derived from a V2 COSE user key.
	UserKeyID string
	// SecurityVersion is the verified version from SignedSecurityState (>= 2
	// for verified V2 accounts, 0 for V1).
	SecurityVersion int
	// KeyBindingHash identifies the user key for Touch ID and PIN envelopes.
	// It stays stable when EncryptedUserKey is re-wrapped by a master
	// password, KDF or email change, since the user key itself does not change.
	KeyBindingHash string

	// masterKey is the 32-byte key from the master password; stretchEnc
	// and stretchMac are its HKDF stretch, which wraps the user key.
	masterKey  []byte
	stretchEnc []byte
	stretchMac []byte

	// userKey holds the BitwardenLegacyKeyBytes encoding of the user key
	// (64 bytes for V1, >=65-byte padded COSE_Key for V2); userSymKey is its
	// parsed SymmetricKey. For V1 accounts, encKey and macKey remain its halves.
	userKey    []byte
	userSymKey *crypto.SymmetricKey
	encKey     []byte
	macKey     []byte

	// rsaPriv is the decrypted account RSA private key used to unwrap
	// organization symmetric keys; signingKey is the V2 ML-DSA-44 signing key;
	// orgKeys maps orgID -> unwrapped organization SymmetricKey.
	rsaPriv    *rsa.PrivateKey
	signingKey *crypto.SigningKey
	orgKeys    map[string]*crypto.SymmetricKey

	// tokens is the access token and the refresh token the server issued.
	AccessToken  string
	RefreshToken string
	// EncryptedTokens holds the OAuth tokens encrypted with the user key
	// so they can be persisted without exposing plaintext tokens on disk
	// or in RAM while locked.
	EncryptedTokens string
	// TwoFactorToken is the trusted-device token the server returned when
	// the sign-in asked to remember this device. It lives in memory only
	// until the app seals it with the user key; it is never logged or
	// written in plaintext.
	TwoFactorToken string
	// tokenExpired is set when a request was answered 401 or the token's
	// expiry passed, so ensureToken refreshes it before the next call.
	tokenExpired atomic.Bool
	// reauthNeeded is set when a key change was accepted by the server but
	// fresh tokens could not be obtained automatically (for example when
	// two-step sign-in is enabled). The vault stays locally unlocked while
	// server requests need a fresh sign-in.
	reauthNeeded atomic.Bool
	// tokenExpiry is when the access token stops being valid, taken from
	// the expires_in the server answered.
	tokenExpiry time.Time

	// OnTokens runs after tokens are refreshed and re-sealed, so the app
	// can persist the updated EncryptedTokens.
	OnTokens func(encryptedTokens string)
	// OnSnapshot runs after Sync or a server mutation updates the cached
	// encrypted wire snapshot, so offline unlocks stay current.
	OnSnapshot func(VaultSnapshot)

	// mu guards the tokens and the client's auth state when the websocket
	// reconnects while a request refreshes them.
	mu sync.Mutex

	// snapMu guards snapshot across background syncs and writes.
	snapMu   sync.Mutex
	snapshot VaultSnapshot
}

// Locked reports whether the session has dropped its keys.
func (s *Session) Locked() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.locked()
}

// locked reports whether the keys are dropped; the caller holds s.mu.
func (s *Session) locked() bool {
	return s.userSymKey == nil && (len(s.userKey) != 64 || len(s.encKey) != 32)
}

// keys returns the session's V1 enc/mac key pair under the lock, nil while
// locked or when the session uses a V2 COSE user key.
func (s *Session) keys() (enc, mac []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.encKey, s.macKey
}

func (s *Session) userSymmetricKeyLocked() (*crypto.SymmetricKey, error) {
	if s.userSymKey != nil {
		return s.userSymKey, nil
	}
	if len(s.encKey) == 32 && len(s.macKey) == 32 {
		return crypto.NewAes256CBCHMACKey(s.encKey, s.macKey)
	}
	return nil, errors.New("session is locked")
}

func (s *Session) userSymmetricKey() (*crypto.SymmetricKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.userSymmetricKeyLocked()
}

func (s *Session) setUserKeyLocked(encoded []byte, sym *crypto.SymmetricKey) {
	clear(s.userKey)
	s.userSymKey.Clear()
	s.userKey = append([]byte(nil), encoded...)
	s.userSymKey = sym
	if enc, mac, ok := sym.EncMacKeys(); ok {
		s.encKey, s.macKey = enc, mac
	} else {
		s.encKey, s.macKey = nil, nil
	}
	if s.UserKeyID == "" && sym != nil {
		s.UserKeyID = sym.KeyIDHex()
	}
}

// verifyAndLoadV2StateLocked verifies V2 account cryptographic state
// (wrappedPrivateKey, wrappedSigningKey, signedPublicKey, signedSecurityState)
// under uk and caches the verified RSA private key, signing key, and
// security version. V1 accounts pass through untouched.
func (s *Session) verifyAndLoadV2StateLocked(uk *crypto.SymmetricKey) error {
	if uk == nil {
		return errors.New("missing user key")
	}
	privStr := s.AccountKeys.wrappedPrivateKey()
	if privStr == "" {
		privStr = s.EncryptedPrivateKey
	}
	v2State := s.AccountKeys.hasV2Encryption() || crypto.IsCOSEEncString(privStr)
	if !v2State {
		if uk.IsV2() && privStr != "" {
			// A V2 key with a non-COSE private key is invalid.
			return errors.New("inconsistent V2 account key state")
		}
		return nil
	}
	if !uk.IsV2() {
		return ErrUnsupportedV2Encryption
	}
	if privStr == "" || s.AccountKeys == nil ||
		s.AccountKeys.PublicKeyEncryptionKeyPair == nil || s.AccountKeys.PublicKeyEncryptionKeyPair.SignedPublicKey == "" ||
		s.AccountKeys.SignatureKeyPair == nil || s.AccountKeys.SignatureKeyPair.WrappedSigningKey == "" ||
		s.AccountKeys.SecurityState == nil || s.AccountKeys.SecurityState.SecurityState == "" {
		return errors.New("incomplete V2 account cryptographic state")
	}

	der, err := uk.UnwrapPrivateKey(privStr)
	if err != nil {
		return err
	}
	defer clear(der)
	rsaPriv, err := crypto.ParsePrivateKey(der)
	if err != nil {
		return fmt.Errorf("parse V2 private key: %w", err)
	}
	sk, err := uk.UnwrapSigningKey(s.AccountKeys.SignatureKeyPair.WrappedSigningKey)
	if err != nil {
		crypto.ZeroRSAPrivateKey(rsaPriv)
		return fmt.Errorf("unwrap V2 signing key: %w", err)
	}
	vk := sk.VerifyingKey()

	pubPayload, err := crypto.VerifySignedPublicKey(s.AccountKeys.PublicKeyEncryptionKeyPair.SignedPublicKey, vk)
	if err != nil {
		sk.Clear()
		crypto.ZeroRSAPrivateKey(rsaPriv)
		return fmt.Errorf("verify signed public key: %w", err)
	}
	if pubPayload.Algorithm == crypto.PublicKeyAlgMLKEM1024ECDHP384 {
		sk.Clear()
		crypto.ZeroRSAPrivateKey(rsaPriv)
		return ErrUnsupportedV2Encryption
	}
	wantSPKI, err := x509.MarshalPKIXPublicKey(&rsaPriv.PublicKey)
	if err != nil || !bytes.Equal(wantSPKI, pubPayload.PublicKey) {
		sk.Clear()
		crypto.ZeroRSAPrivateKey(rsaPriv)
		return errors.New("signed public key does not match account private key")
	}

	ver, err := crypto.VerifySignedSecurityState(s.AccountKeys.SecurityState.SecurityState, vk)
	if err != nil {
		sk.Clear()
		crypto.ZeroRSAPrivateKey(rsaPriv)
		return fmt.Errorf("verify security state: %w", err)
	}
	if ver > math.MaxInt32 {
		sk.Clear()
		crypto.ZeroRSAPrivateKey(rsaPriv)
		return errors.New("invalid security state version")
	}

	s.signingKey.Clear()
	s.rsaPriv = rsaPriv
	s.signingKey = sk
	s.SecurityVersion = int(ver)
	return nil
}

// ensurePrivateKey lazily decrypts and parses the account's RSA private key
// using the unlocked user key.
func (s *Session) ensurePrivateKey() (*rsa.PrivateKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rsaPriv != nil {
		return s.rsaPriv, nil
	}
	uk, err := s.userSymmetricKeyLocked()
	if err != nil {
		return nil, err
	}
	privStr := s.EncryptedPrivateKey
	if privStr == "" {
		privStr = s.AccountKeys.wrappedPrivateKey()
	}
	if privStr == "" {
		return nil, nil
	}
	der, err := uk.UnwrapPrivateKey(privStr)
	if err != nil {
		return nil, err
	}
	defer clear(der)
	priv, err := crypto.ParsePrivateKey(der)
	if err != nil {
		return nil, err
	}
	s.rsaPriv = priv
	return priv, nil
}

// setOrgKeys replaces the in-memory unwrapped organization symmetric keys,
// zeroing any previously held key bytes.
func (s *Session) setOrgKeys(keys map[string]*crypto.SymmetricKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, k := range s.orgKeys {
		k.Clear()
		delete(s.orgKeys, id)
	}
	if len(keys) == 0 {
		s.orgKeys = nil
		return
	}
	s.orgKeys = make(map[string]*crypto.SymmetricKey, len(keys))
	for id, k := range keys {
		s.orgKeys[id] = k.Clone()
	}
}

// orgKeyPair returns the unwrapped symmetric key for orgID.
func (s *Session) orgKeyPair(orgID string) (keyPair, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := s.orgKeys[orgID]
	if k == nil {
		return keyPair{}, false
	}
	return newKeyPair(k), true
}

// baseSymmetricKeyForCipher returns the outer wrapping key for a cipher: the
// organization key when orgID is non-empty, otherwise the account user key.
func (s *Session) baseSymmetricKeyForCipher(orgID string) (*crypto.SymmetricKey, error) {
	if orgID != "" {
		kp, ok := s.orgKeyPair(orgID)
		if !ok {
			return nil, errors.New("organization key is not available")
		}
		return kp.symmetricKey()
	}
	return s.userSymmetricKey()
}

func (s *Session) securityVersion() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.SecurityVersion
}

func (s *Session) userKeyID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.UserKeyID
}

// cipherKeyPair resolves the effective symmetric key for a cipher: the
// personal user key (orgID == "") or organization key (orgID != ""), further
// unwrapping the per-cipher key when encCipherKey is non-empty.
func (s *Session) cipherKeyPair(orgID, encCipherKey string) (keyPair, error) {
	var base keyPair
	if orgID != "" {
		kp, ok := s.orgKeyPair(orgID)
		if !ok {
			return keyPair{}, errors.New("organization key is not available")
		}
		base = kp
	} else {
		uk, err := s.userSymmetricKey()
		if err != nil {
			return keyPair{}, err
		}
		base = newKeyPair(uk)
	}
	if encCipherKey == "" {
		return base, nil
	}
	if ck, err := base.unwrapSymmetricKey(encCipherKey); err == nil && ck != nil {
		return newKeyPair(ck), nil
	}
	return base, nil
}

// HasOrgKey reports whether the session has an unwrapped symmetric key for orgID.
func (s *Session) HasOrgKey(orgID string) bool {
	_, ok := s.orgKeyPair(orgID)
	return ok
}

// EnsureToken refreshes the access token when it is close to its expiry:
// the token is valid for an hour, and a request with a stale one answers
// 401. The refresh token trades for a fresh pair.
func (s *Session) EnsureToken(ctx context.Context) error {
	s.mu.Lock()
	access, refresh, expiry := s.AccessToken, s.RefreshToken, s.tokenExpiry
	s.mu.Unlock()
	if access == "" && refresh == "" {
		return errors.New("no access token")
	}
	// Refresh when we only have a refresh token, or a little before expiry:
	// a request that leaves with a token about to lapse is answered 401.
	if access == "" || (!expiry.IsZero() && time.Until(expiry) < time.Minute) {
		s.tokenExpired.Store(true)
	}
	if !s.tokenExpired.Load() {
		return nil
	}
	s.mu.Lock()
	if !s.tokenExpired.Load() {
		s.mu.Unlock()
		return nil
	}
	tok, err := s.API.refreshToken(ctx)
	if err != nil {
		s.mu.Unlock()
		return err
	}
	if tok.AccessToken != "" {
		s.AccessToken = tok.AccessToken
	}
	if tok.RefreshToken != "" {
		s.RefreshToken = tok.RefreshToken
	}
	if tok.ExpiresIn > 0 {
		s.tokenExpiry = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	s.tokenExpired.Store(false)
	var sealed string
	if !s.locked() {
		if enc, sealErr := s.sealTokensLocked(); sealErr == nil {
			s.EncryptedTokens = enc
			sealed = enc
		}
	}
	cb := s.OnTokens
	s.mu.Unlock()
	if sealed != "" && cb != nil {
		cb(sealed)
	}
	return nil
}

// DropKeys forgets the keys, as locking does: nothing in the vault can be
// decrypted until the master password unwraps the user key again. When
// sealed tokens are present, plaintext tokens are dropped from RAM too.
func (s *Session) DropKeys() {
	s.mu.Lock()
	clear(s.masterKey)
	clear(s.stretchEnc)
	clear(s.stretchMac)
	clear(s.userKey)
	s.userSymKey.Clear()
	s.signingKey.Clear()
	for id, k := range s.orgKeys {
		k.Clear()
		delete(s.orgKeys, id)
	}
	s.orgKeys = nil
	s.rsaPriv = nil
	s.userSymKey = nil
	s.signingKey = nil
	s.SecurityVersion = 0
	s.masterKey, s.stretchEnc, s.stretchMac = nil, nil, nil
	s.userKey, s.encKey, s.macKey = nil, nil, nil
	s.reauthNeeded.Store(false)
	if s.EncryptedTokens != "" {
		s.AccessToken = ""
		s.RefreshToken = ""
		s.tokenExpiry = time.Time{}
		if s.API != nil {
			s.API.ClearTokens()
		}
	}
	s.TwoFactorToken = ""
	s.mu.Unlock()
}

// ExportUserKey returns a fresh copy of the encoded vault user key (64-byte V1
// or padded COSE V2) while the session is unlocked (for biometric/PIN
// enrollment). Callers should zero the returned slice once wrapped.
func (s *Session) ExportUserKey() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked() {
		return nil, errors.New("session is locked")
	}
	if len(s.userKey) > 0 {
		cp := make([]byte, len(s.userKey))
		copy(cp, s.userKey)
		return cp, nil
	}
	if s.userSymKey != nil {
		return s.userSymKey.ToEncoded()
	}
	return nil, errors.New("session is locked")
}

// UnlockWithUserKey unlocks the session directly with the encoded user key
// (64-byte V1 or padded COSE V2) recovered via biometric or PIN unlock,
// without re-deriving the master key.
func (s *Session) UnlockWithUserKey(userKey []byte) error {
	sym, err := crypto.ValidateEncodedUserKey(userKey)
	if err != nil {
		return errors.New("invalid user key")
	}
	s.mu.Lock()
	if verr := s.verifyAndLoadV2StateLocked(sym); verr != nil {
		sym.Clear()
		s.mu.Unlock()
		return verr
	}
	clear(s.masterKey)
	clear(s.stretchEnc)
	clear(s.stretchMac)
	s.masterKey, s.stretchEnc, s.stretchMac = nil, nil, nil
	s.setUserKeyLocked(userKey, sym)
	s.reauthNeeded.Store(false)
	sealed := s.EncryptedTokens
	if sealed != "" {
		_ = s.unsealTokensLocked(sealed)
	}
	s.mu.Unlock()
	return nil
}

// unwrapUserKeyBytes decrypts a master-key-wrapped user key, supporting both
// V1 64-byte keys and V2 padded COSE_Key payloads.
func unwrapUserKeyBytes(wrapped string, enc, mac []byte, wrongErr error) ([]byte, error) {
	uk, err := crypto.DecryptBytes(wrapped, enc, mac)
	if errors.Is(err, crypto.ErrUnsupportedV2Encryption) {
		return nil, ErrUnsupportedV2Encryption
	}
	if err != nil {
		clear(uk)
		return nil, wrongErr
	}
	sym, perr := crypto.ValidateEncodedUserKey(uk)
	if perr != nil {
		clear(uk)
		return nil, wrongErr
	}
	sym.Clear()
	return uk, nil
}

// crypto.DeriveMasterKey derives the master key and its stretched half from a
// master password, and verifies it by unwrapping the user key. A wrong
// password fails the MAC check of the wrapped key.
func (s *Session) UnlockWith(password string) error {
	if s.NoMasterPassword || s.EncryptedUserKey == "" || s.KDF.Iterations <= 0 {
		return errors.New("master password unlock is not available for this account")
	}
	mk, err := crypto.DeriveMasterKey(password, s.Email, s.KDF)
	if err != nil {
		return err
	}
	enc, mac := crypto.StretchMasterKey(mk)
	userKey, err := unwrapUserKeyBytes(s.EncryptedUserKey, enc, mac, errors.New("incorrect master password"))
	if err != nil {
		clear(mk)
		clear(enc)
		clear(mac)
		return err
	}
	sym, err := crypto.ValidateEncodedUserKey(userKey)
	if err != nil {
		clear(mk)
		clear(enc)
		clear(mac)
		clear(userKey)
		return err
	}
	s.mu.Lock()
	if verr := s.verifyAndLoadV2StateLocked(sym); verr != nil {
		s.mu.Unlock()
		sym.Clear()
		clear(mk)
		clear(enc)
		clear(mac)
		clear(userKey)
		return verr
	}
	s.masterKey, s.stretchEnc, s.stretchMac = mk, enc, mac
	s.setUserKeyLocked(userKey, sym)
	clear(userKey)
	s.reauthNeeded.Store(false)
	sealed := s.EncryptedTokens
	if sealed != "" {
		// Unsealing failures do not block offline unlock of cached items;
		// the next online sync will simply ask the user to log in again.
		_ = s.unsealTokensLocked(sealed)
	}
	s.mu.Unlock()
	return nil
}

// OpenSession signs in with the password: prelogin, derive the keys, log
// in, and unwrap the user key the server answered with.
func OpenSession(ctx context.Context, server, email, password string) (*Session, error) {
	return OpenSessionWithDevice(ctx, server, email, password, "")
}

// OpenSessionWithDevice signs in with a persisted device ID so the server
// recognizes the same desktop installation across restarts.
func OpenSessionWithDevice(ctx context.Context, server, email, password, deviceID string) (*Session, error) {
	return OpenSessionWithTransport(ctx, server, email, password, deviceID, TransportOptions{})
}

// OpenSessionWithTransport is OpenSessionWithDevice with the transport
// options the server is reached through: a private CA and extra headers a
// reverse proxy in front of it asks for.
func OpenSessionWithTransport(ctx context.Context, server, email, masterPassword, deviceID string, tr TransportOptions) (*Session, error) {
	return openSession(ctx, server, email, masterPassword, deviceID, tr, nil)
}

// OpenSessionWithTransportAndDeviceTrust is OpenSessionWithTransport with a
// trusted-device token saved after "Remember this device". When the token
// still matches this device the server skips the two-step challenge; when
// it is stale the server answers a normal TwoFactorChallenge, which is
// returned to the caller. The token is unsealed only in memory with the
// master key derived for this sign-in.
func OpenSessionWithTransportAndDeviceTrust(ctx context.Context, server, email, masterPassword, deviceID string, tr TransportOptions, trust DeviceTrust) (*Session, error) {
	return openSession(ctx, server, email, masterPassword, deviceID, tr, &trust)
}

func openSession(ctx context.Context, server, email, masterPassword, deviceID string, tr TransportOptions, trust *DeviceTrust) (*Session, error) {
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
	if trust != nil && trust.EncryptedToken != "" && trust.EncryptedUserKey != "" {
		if token := unsealDeviceTrust(*trust, mk); token != "" {
			tok, err := api.loginWithRememberedDevice(ctx, email, hash, token)
			if err == nil {
				return sessionFromToken(api, email, kdf, mk, tok)
			}
			return nil, err
		}
	}
	tok, err := api.login(ctx, email, hash)
	if err != nil {
		return nil, err
	}
	return sessionFromToken(api, email, kdf, mk, tok)
}

// unsealDeviceTrust decrypts a trusted-device token with the user key
// unwrapped by mk. Any failure returns empty: the sign-in then falls back
// to a normal password grant and the server decides whether to challenge.
func unsealDeviceTrust(trust DeviceTrust, mk []byte) string {
	enc, mac := crypto.StretchMasterKey(mk)
	defer clear(enc)
	defer clear(mac)
	userKey, err := crypto.DecryptBytes(trust.EncryptedUserKey, enc, mac)
	if err != nil {
		clear(userKey)
		return ""
	}
	defer clear(userKey)
	uk, err := crypto.ValidateEncodedUserKey(userKey)
	if err != nil {
		return ""
	}
	defer uk.Clear()
	token, err := uk.DecryptString(trust.EncryptedToken)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(token)
}

// sessionFromToken builds the unlocked Session from a token answer: the
// wrapped user key is unwrapped with the key derived from the master
// password (mk), V2 account keys (when present) are verified, and the tokens
// are sealed for persistence.
func sessionFromToken(api *Client, email string, kdf crypto.KDFParams, mk []byte, tok *tokenResponse) (*Session, error) {
	if tok.encryptedUserKey() == "" {
		return nil, errors.New("the server did not return the wrapped user key")
	}
	s := &Session{
		API:                 api,
		Email:               email,
		KDF:                 kdf,
		EncryptedUserKey:    tok.encryptedUserKey(),
		EncryptedPrivateKey: tok.privateKey(),
		AccountKeys:         tok.AccountKeys.Clone(),
		UserKeyID:           tok.userKeyID(),
		AccessToken:         tok.AccessToken,
		RefreshToken:        tok.RefreshToken,
		TwoFactorToken:      strings.TrimSpace(tok.TwoFactorToken),
	}
	s.UserID = crypto.JWTSubject(tok.AccessToken)
	s.WireClient()
	if tok.ExpiresIn > 0 {
		s.tokenExpiry = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	// The master key is already derived: stretch it and unwrap the user
	// key without running the KDF again.
	enc, mac := crypto.StretchMasterKey(mk)
	userKey, err := unwrapUserKeyBytes(s.EncryptedUserKey, enc, mac, errors.New("could not unlock the vault with the master password"))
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
		return nil, err
	}
	if verr := s.verifyAndLoadV2StateLocked(sym); verr != nil {
		sym.Clear()
		clear(mk)
		clear(enc)
		clear(mac)
		clear(userKey)
		return nil, verr
	}
	s.masterKey, s.stretchEnc, s.stretchMac = mk, enc, mac
	s.setUserKeyLocked(userKey, sym)
	clear(userKey)
	if sealed, err := s.SealTokens(); err == nil {
		s.EncryptedTokens = sealed
	}
	return s, nil
}

// RegisterAccount creates a new account on the server with the password,
// then opens a session for it: a fresh user key wrapped by the master key,
// a new RSA key pair, the master password hash, and the hint.
func RegisterAccount(ctx context.Context, server, name, email, password, hint string) (*Session, error) {
	return RegisterAccountWithDevice(ctx, server, name, email, password, hint, "")
}

// RegisterAccountWithDevice registers an account and signs in with deviceID.
func RegisterAccountWithDevice(ctx context.Context, server, name, email, password, hint, deviceID string) (*Session, error) {
	return RegisterAccountWithTransport(ctx, server, name, email, password, hint, deviceID, TransportOptions{})
}

// RegisterAccountWithTransport is RegisterAccountWithDevice with the
// transport options the server is reached through.
func RegisterAccountWithTransport(ctx context.Context, server, name, email, password, hint, deviceID string, tr TransportOptions) (*Session, error) {
	api := NewClientWith(server, deviceID, Endpoints{})
	if err := api.SetTransport(tr); err != nil {
		return nil, err
	}
	api.initEndpoints(ctx)

	kdf, err := api.prelogin(ctx, email)
	if err != nil {
		return nil, err
	}
	if kdf.Type == crypto.KDFPBKDF2 && kdf.Iterations < MinimumPBKDF2 {
		kdf.Iterations = MinimumPBKDF2
	}
	if api.supportsV2PasswordRegistration() {
		bundle, err := crypto.NewV2AccountKeys(password, email, kdf)
		if err != nil {
			return nil, err
		}
		defer bundle.Clear()
		normEmail := NormalizeEmail(email)
		kdfData := RegisterKDFData{
			KDF:           kdf.Type,
			KDFIterations: kdf.Iterations,
		}
		if kdf.Type == crypto.KDFArgon2id {
			mem := kdf.Memory
			par := kdf.Parallelism
			kdfData.KDFMemory = &mem
			kdfData.KDFParallelism = &par
		}
		req := RegisterV2Request{
			Email: email,
			MasterPasswordAuthentication: RegisterMasterPasswordAuthentication{
				KDF:                              kdfData,
				Salt:                             normEmail,
				MasterPasswordAuthenticationHash: bundle.MasterPasswordHash,
			},
			MasterPasswordUnlock: RegisterMasterPasswordUnlock{
				KDF:                     kdfData,
				Salt:                    normEmail,
				MasterKeyWrappedUserKey: bundle.WrappedUserKey,
				ContainedKeyID:          bundle.UserKeyID,
			},
			AccountKeys: RegisterAccountKeys{
				UserKeyEncryptedAccountPrivateKey: bundle.WrappedPrivateKey,
				AccountPublicKey:                  bundle.PublicKeySPKIB64,
				PublicKeyEncryptionKeyPair: RegisterPublicKeyEncryptionKeyPair{
					WrappedPrivateKey: bundle.WrappedPrivateKey,
					PublicKey:         bundle.PublicKeySPKIB64,
					SignedPublicKey:   bundle.SignedPublicKeyB64,
				},
				SignatureKeyPair: RegisterSignatureKeyPair{
					SignatureAlgorithm: bundle.SignatureAlgorithm,
					WrappedSigningKey:  bundle.WrappedSigningKey,
					VerifyingKey:       bundle.VerifyingKeyCOSEB64,
				},
				SecurityState: RegisterSecurityState{
					SecurityState:   bundle.SignedSecurityStateB64,
					SecurityVersion: bundle.SecurityVersion,
				},
			},
		}
		if hint != "" {
			req.MasterPasswordHint = &hint
		}
		if err := api.registerAccountV2(ctx, req, name); err != nil {
			return nil, err
		}
		return OpenSessionWithTransport(ctx, server, email, password, api.DeviceID(), tr)
	}

	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		return nil, err
	}
	defer clear(mk)
	stretchEnc, stretchMac := crypto.StretchMasterKey(mk)
	defer clear(stretchEnc)
	defer clear(stretchMac)
	userKey, err := crypto.NewUserKey()
	if err != nil {
		return nil, err
	}
	defer clear(userKey)
	wrappedKey, err := crypto.EncryptBytes(userKey, stretchEnc, stretchMac)
	if err != nil {
		return nil, err
	}
	encryptedPrivateKey, publicKey, err := crypto.NewAccountKeys(userKey)
	if err != nil {
		return nil, err
	}
	req := RegisterRequest{
		Email:              email,
		KDF:                kdf.Type,
		KDFIterations:      kdf.Iterations,
		Key:                wrappedKey,
		MasterPasswordHash: crypto.MasterPasswordHash(mk, password),
	}
	if kdf.Type == crypto.KDFArgon2id {
		req.KDFMemory = &kdf.Memory
		req.KDFParallelism = &kdf.Parallelism
	}
	req.Keys.EncryptedPrivateKey = encryptedPrivateKey
	req.Keys.PublicKey = publicKey
	if hint != "" {
		req.MasterPasswordHint = &hint
	}
	if err := api.registerAccount(ctx, req, name); err != nil {
		return nil, err
	}
	// Log in for the account's tokens, then open the session.
	return OpenSessionWithTransport(ctx, server, email, password, api.DeviceID(), tr)
}

// WireClient hooks the session to its client: a request answered 401 asks
// the session to refresh its token.
func (s *Session) WireClient() {
	s.API.onUnauthorized = func() { s.tokenExpired.Store(true) }
}

// MinimumPBKDF2 is the iteration floor Vaultwarden accepts for new accounts.
const MinimumPBKDF2 = 600000

// Sync pulls the vault from the server and replaces the app's vault with
// it: folders and ciphers decrypted with the session's user key.
func (s *Session) Sync(ctx context.Context) (vault.Vault, error) {
	resp, err := s.API.sync(ctx)
	if err != nil && IsAuthRejected(err) && s.HasRefreshToken() {
		if rerr := s.EnsureToken(ctx); rerr == nil {
			resp, err = s.API.sync(ctx)
		}
	}
	if err != nil {
		return vault.Vault{}, err
	}
	if err := s.adoptSyncProfile(resp); err != nil {
		return vault.Vault{}, err
	}
	orgs := s.decryptOrganizations(resp.Profile.Organizations)
	collections := s.decryptCollections(resp.Collections)
	folders, err := s.decryptFolders(resp.Folders)
	if err != nil {
		return vault.Vault{}, err
	}
	ciphers, err := s.decryptCiphers(resp.Ciphers)
	if err != nil {
		return vault.Vault{}, err
	}
	sends := s.decryptSends(resp.Sends)
	syncedAt := time.Now().UTC()
	s.mu.Lock()
	snapPrivKey := s.EncryptedPrivateKey
	snapAcctKeys := s.AccountKeys.Clone()
	snapUserKeyID := s.UserKeyID
	s.mu.Unlock()
	s.setSnapshot(VaultSnapshot{
		Version:             2,
		UserID:              s.UserID,
		SyncedAt:            syncedAt,
		EncryptedPrivateKey: snapPrivKey,
		AccountKeys:         snapAcctKeys,
		UserKeyID:           snapUserKeyID,
		TwoFactorEnabled:    cloneBoolPtr(resp.Profile.TwoFactorEnabled),
		Organizations:       resp.Profile.Organizations,
		Collections:         resp.Collections,
		Folders:             resp.Folders,
		Ciphers:             resp.Ciphers,
		Sends:               resp.Sends,
	})
	return vault.Vault{
		Ciphers:       ciphers,
		Folders:       folders,
		Organizations: orgs,
		Collections:   collections,
		Sends:         sends,
		Security: vault.AccountSecurity{
			TwoFactorEnabled: cloneBoolPtr(resp.Profile.TwoFactorEnabled),
			SyncedAt:         syncedAt,
		},
	}, nil
}

// cloneBoolPtr copies a nullable server flag so snapshots and vaults never
// alias the same pointer.
func cloneBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// UpdateProfile saves the account's display name: Vaultwarden keeps the
// name plain (it comes from the sign-up form's name field), so the plain
// string is what is sent.
func (s *Session) UpdateProfile(ctx context.Context, name string) error {
	if name == "" {
		return nil
	}
	return s.API.do(ctx, "PUT", s.API.ep.API+"/accounts/profile", map[string]any{"name": name}, nil, nil)
}

// adoptSyncProfile updates account identity and V2 cryptographic metadata from
// a /api/sync profile, verifying any V2 AccountKeys against the unlocked user key.
func (s *Session) adoptSyncProfile(resp *syncResponse) error {
	if s.UserID == "" {
		s.UserID = resp.Profile.ID
	}
	if s.Name == "" {
		s.Name = resp.Profile.Name
	}
	if s.Email == "" {
		s.Email = resp.Profile.Email
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if resp.Profile.UserKeyID != "" {
		s.UserKeyID = resp.Profile.UserKeyID
	}
	if pk := resp.privateKey(); pk != "" && s.EncryptedPrivateKey != pk {
		s.EncryptedPrivateKey = pk
		s.rsaPriv = nil
	}
	if resp.Profile.AccountKeys != nil {
		s.AccountKeys = resp.Profile.AccountKeys.Clone()
	}
	uk, err := s.userSymmetricKeyLocked()
	if err != nil {
		return err
	}
	return s.verifyAndLoadV2StateLocked(uk)
}

// decodeSync returns the vault a sync response describes, decoded with the
// session's user and organization keys.
func decodeSync(resp *syncResponse, s *Session) (vault.Vault, error) {
	if err := s.adoptSyncProfile(resp); err != nil {
		return vault.Vault{}, err
	}
	orgs := s.decryptOrganizations(resp.Profile.Organizations)
	collections := s.decryptCollections(resp.Collections)
	folders, err := s.decryptFolders(resp.Folders)
	if err != nil {
		return vault.Vault{}, err
	}
	ciphers, err := s.decryptCiphers(resp.Ciphers)
	if err != nil {
		return vault.Vault{}, err
	}
	return vault.Vault{
		Ciphers:       ciphers,
		Folders:       folders,
		Organizations: orgs,
		Collections:   collections,
		Security: vault.AccountSecurity{
			TwoFactorEnabled: cloneBoolPtr(resp.Profile.TwoFactorEnabled),
			SyncedAt:         time.Now().UTC(),
		},
	}, nil
}

// NotificationsURL is the WebSocket hub address the session's server
// answers push notices on.
func (s *Session) NotificationsURL() string {
	return s.API.ep.Notifications
}

// Token is the session's current access token, read under the lock the
// token refresh takes.
func (s *Session) Token() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.AccessToken
}

// Server is the address of the server the session talks to.
func (s *Session) Server() string {
	return s.API.server
}

// NewSession builds a session from what a server answers with: the client
// that talks to it, the account's email, the KDF parameters, the wrapped
// user key and the tokens. A test opens a session on a fake server with it.
func NewSession(api *Client, email string, kdf crypto.KDFParams, wrappedKey, access, refresh, userID string) *Session {
	s := &Session{
		API: api, Email: email, KDF: kdf, EncryptedUserKey: wrappedKey,
		AccessToken: access, RefreshToken: refresh, UserID: userID,
	}
	s.WireClient()
	s.API.SetTokens(access, refresh)
	return s
}
