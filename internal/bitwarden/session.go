package bitwarden

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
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

	// KDF is what the server said the account's master key uses, and
	// encryptedUserKey is the user key wrapped with the stretched master
	// key: unlocking re-derives the master key and unwraps it.
	KDF                 crypto.KDFParams
	EncryptedUserKey    string
	EncryptedPrivateKey string
	// KeyBindingHash identifies the user key for Touch ID and PIN envelopes.
	// It stays stable when EncryptedUserKey is re-wrapped by a master
	// password, KDF or email change, since the user key itself does not change.
	KeyBindingHash string

	// masterKey is the 32-byte key from the master password; stretchEnc
	// and stretchMac are its HKDF stretch, which wraps the user key.
	masterKey  []byte
	stretchEnc []byte
	stretchMac []byte

	// userKey (64 bytes) encrypts the vault: encKey and macKey are its
	// halves, used for every personal cipher and folder name.
	userKey []byte
	encKey  []byte
	macKey  []byte

	// rsaPriv is the decrypted account RSA private key used to unwrap
	// organization symmetric keys; orgKeys maps orgID -> 64-byte orgKey.
	rsaPriv *rsa.PrivateKey
	orgKeys map[string][]byte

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
	return len(s.userKey) != 64 || len(s.encKey) != 32
}

// locked reports whether the keys are dropped; the caller holds s.mu.
func (s *Session) locked() bool { return len(s.userKey) != 64 || len(s.encKey) != 32 }

// keys returns the session's enc/mac key pair under the lock, for callers
// outside this package (attachments, wire) that encrypt or decrypt with
// it. nil while locked.
func (s *Session) keys() (enc, mac []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.encKey, s.macKey
}

// ensurePrivateKey lazily decrypts and parses the account's RSA private key
// using the unlocked user key.
func (s *Session) ensurePrivateKey() (*rsa.PrivateKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rsaPriv != nil {
		return s.rsaPriv, nil
	}
	if s.locked() {
		return nil, errors.New("session is locked")
	}
	if s.EncryptedPrivateKey == "" {
		return nil, nil
	}
	der, err := crypto.DecryptBytes(s.EncryptedPrivateKey, s.encKey, s.macKey)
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
func (s *Session) setOrgKeys(keys map[string][]byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, k := range s.orgKeys {
		clear(k)
		delete(s.orgKeys, id)
	}
	if len(keys) == 0 {
		s.orgKeys = nil
		return
	}
	s.orgKeys = make(map[string][]byte, len(keys))
	for id, k := range keys {
		cp := make([]byte, len(k))
		copy(cp, k)
		s.orgKeys[id] = cp
	}
}

// orgKeyPair returns the unwrapped 64-byte symmetric key for orgID.
func (s *Session) orgKeyPair(orgID string) (keyPair, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := s.orgKeys[orgID]
	if len(k) != 64 {
		return keyPair{}, false
	}
	return keyPair{enc: k[:32], mac: k[32:]}, true
}

// cipherKeyPair resolves the effective enc/mac key pair for a cipher: the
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
		enc, mac := s.keys()
		if len(enc) != 32 || len(mac) != 32 {
			return keyPair{}, errors.New("session is locked")
		}
		base = keyPair{enc: enc, mac: mac}
	}
	if encCipherKey == "" {
		return base, nil
	}
	if ck, err := crypto.DecryptBytes(encCipherKey, base.enc, base.mac); err == nil && len(ck) == 64 {
		return keyPair{enc: ck[:32], mac: ck[32:]}, nil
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
	for id, k := range s.orgKeys {
		clear(k)
		delete(s.orgKeys, id)
	}
	s.orgKeys = nil
	s.rsaPriv = nil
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

// ExportUserKey returns a fresh copy of the 64-byte vault user key while the
// session is unlocked (for biometric enrollment). Callers should zero the
// returned slice once wrapped.
func (s *Session) ExportUserKey() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.userKey) != 64 {
		return nil, errors.New("session is locked")
	}
	cp := make([]byte, len(s.userKey))
	copy(cp, s.userKey)
	return cp, nil
}

// UnlockWithUserKey unlocks the session directly with the 64-byte user key
// recovered via biometric unlock, without re-deriving the master key.
func (s *Session) UnlockWithUserKey(userKey []byte) error {
	if len(userKey) != 64 {
		return errors.New("invalid user key length")
	}
	cp := make([]byte, 64)
	copy(cp, userKey)
	s.mu.Lock()
	clear(s.masterKey)
	clear(s.stretchEnc)
	clear(s.stretchMac)
	s.masterKey, s.stretchEnc, s.stretchMac = nil, nil, nil
	s.userKey = cp
	s.encKey, s.macKey = cp[:32], cp[32:]
	s.reauthNeeded.Store(false)
	sealed := s.EncryptedTokens
	if sealed != "" {
		_ = s.unsealTokensLocked(sealed)
	}
	s.mu.Unlock()
	return nil
}

// crypto.DeriveMasterKey derives the master key and its stretched half from a
// master password, and verifies it by unwrapping the user key. A wrong
// password fails the MAC check of the wrapped key.
func (s *Session) UnlockWith(password string) error {
	mk, err := crypto.DeriveMasterKey(password, s.Email, s.KDF)
	if err != nil {
		return err
	}
	enc, mac := crypto.StretchMasterKey(mk)
	userKey, err := crypto.DecryptBytes(s.EncryptedUserKey, enc, mac)
	if err != nil || len(userKey) != 64 {
		return errors.New("incorrect master password")
	}
	s.mu.Lock()
	s.masterKey, s.stretchEnc, s.stretchMac = mk, enc, mac
	s.userKey = userKey
	s.encKey, s.macKey = userKey[:32], userKey[32:]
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
	if err != nil || len(userKey) != 64 {
		return ""
	}
	defer clear(userKey)
	token, err := crypto.DecryptString(trust.EncryptedToken, userKey[:32], userKey[32:])
	if err != nil {
		return ""
	}
	return strings.TrimSpace(token)
}

// sessionFromToken builds the unlocked Session from a token answer: the
// wrapped user key is unwrapped with the key derived from the master
// password (mk), and the tokens are sealed for persistence.
func sessionFromToken(api *Client, email string, kdf crypto.KDFParams, mk []byte, tok *tokenResponse) (*Session, error) {
	if tok.encryptedUserKey() == "" {
		return nil, errors.New("the server did not return the wrapped user key")
	}
	s := &Session{API: api, Email: email, KDF: kdf, EncryptedUserKey: tok.encryptedUserKey(), EncryptedPrivateKey: tok.PrivateKey,
		AccessToken: tok.AccessToken, RefreshToken: tok.RefreshToken, TwoFactorToken: strings.TrimSpace(tok.TwoFactorToken)}
	s.UserID = crypto.JWTSubject(tok.AccessToken)
	s.WireClient()
	if tok.ExpiresIn > 0 {
		s.tokenExpiry = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	// The master key is already derived: stretch it and unwrap the user
	// key without running the KDF again.
	enc, mac := crypto.StretchMasterKey(mk)
	userKey, err := crypto.DecryptBytes(s.EncryptedUserKey, enc, mac)
	if err != nil || len(userKey) != 64 {
		return nil, errors.New("could not unlock the vault with the master password")
	}
	s.masterKey, s.stretchEnc, s.stretchMac = mk, enc, mac
	s.userKey = userKey
	s.encKey, s.macKey = userKey[:32], userKey[32:]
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
	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		return nil, err
	}
	stretchEnc, stretchMac := crypto.StretchMasterKey(mk)
	userKey, err := crypto.NewUserKey()
	if err != nil {
		return nil, err
	}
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
	if s.UserID == "" {
		s.UserID = resp.Profile.ID
	}
	if s.Name == "" {
		s.Name = resp.Profile.Name
	}
	if s.Email == "" {
		s.Email = resp.Profile.Email
	}
	if resp.Profile.PrivateKey != "" {
		s.mu.Lock()
		if s.EncryptedPrivateKey != resp.Profile.PrivateKey {
			s.EncryptedPrivateKey = resp.Profile.PrivateKey
			s.rsaPriv = nil
		}
		s.mu.Unlock()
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
	s.setSnapshot(VaultSnapshot{
		Version:             2,
		UserID:              s.UserID,
		SyncedAt:            syncedAt,
		EncryptedPrivateKey: s.EncryptedPrivateKey,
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

func nonNilStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	return append([]string(nil), in...)
}

// ErrShareWithAttachments is returned when trying to share a personal cipher
// that still has file attachments, matching Bitwarden's restriction.
var ErrShareWithAttachments = errors.New("items with attachments cannot be moved to an organization")

/* cipher, folder and collection requests: the server answers with the stored
   object, which the session decrypts back into the vault's shape */

func (s *Session) CreateCipher(ctx context.Context, c vault.Cipher) (vault.Cipher, error) {
	body, err := s.encryptCipher(c)
	if err != nil {
		return vault.Cipher{}, err
	}
	var w WireCipher
	if c.OrganizationID != "" {
		payload := map[string]any{
			"cipher":        body,
			"collectionIds": nonNilStrings(c.CollectionIDs),
		}
		if err := s.API.do(ctx, http.MethodPost, s.API.ep.API+"/ciphers/create", payload, nil, &w); err != nil {
			return vault.Cipher{}, err
		}
	} else {
		if err := s.API.do(ctx, http.MethodPost, s.API.ep.API+"/ciphers", body, nil, &w); err != nil {
			return vault.Cipher{}, err
		}
	}
	out, err := s.decryptCipher(w)
	if err != nil {
		return vault.Cipher{}, err
	}
	if err := ensurePasskeysKept(c, out); err != nil {
		return vault.Cipher{}, err
	}
	s.upsertWireCipher(w)
	return out, nil
}

func ensurePasskeysKept(sent, stored vault.Cipher) error {
	var sentPasskeys, storedPasskeys []vault.Passkey
	var sentUnreadable, storedUnreadable []json.RawMessage
	if sent.Login != nil {
		sentPasskeys = sent.Login.Passkeys
		sentUnreadable = sent.Login.UnreadablePasskeys
	}
	if stored.Login != nil {
		storedPasskeys = stored.Login.Passkeys
		storedUnreadable = stored.Login.UnreadablePasskeys
	}
	if !passkeysKept(sentPasskeys, storedPasskeys, sentUnreadable, storedUnreadable) {
		return ErrPasskeyNotSupported
	}
	return nil
}

// UpdateCipherCollections updates the collections an organization cipher is
// assigned to via PUT /api/ciphers/{id}/collections.
func (s *Session) UpdateCipherCollections(ctx context.Context, cipherID string, collectionIDs []string) (vault.Cipher, error) {
	cols := nonNilStrings(collectionIDs)
	body := map[string]any{"collectionIds": cols}
	var w WireCipher
	if err := s.API.do(ctx, http.MethodPut, s.API.ep.API+"/ciphers/"+cipherID+"/collections", body, nil, &w); err != nil {
		return vault.Cipher{}, err
	}
	if w.ID != "" {
		out, err := s.decryptCipher(w)
		if err != nil {
			return vault.Cipher{}, err
		}
		s.upsertWireCipher(w)
		return out, nil
	}
	s.setWireCipherCollections(cipherID, cols)
	if snapCipher, ok := s.wireCipherByID(cipherID); ok {
		return s.decryptCipher(snapCipher)
	}
	return vault.Cipher{ID: cipherID, CollectionIDs: cols}, nil
}

// ShareCipher moves a personal cipher to orgID and assigns collectionIDs via
// PUT /api/ciphers/{id}/share, re-encrypting every field under the org key.
func (s *Session) ShareCipher(ctx context.Context, c vault.Cipher, orgID string, collectionIDs []string) (vault.Cipher, error) {
	if len(c.Attachments) > 0 {
		return vault.Cipher{}, ErrShareWithAttachments
	}
	target := c
	target.OrganizationID = orgID
	target.CollectionIDs = nonNilStrings(collectionIDs)
	target.Key = ""
	target.Raw = nil
	body, err := s.encryptCipher(target)
	if err != nil {
		return vault.Cipher{}, err
	}
	payload := map[string]any{
		"cipher":        body,
		"collectionIds": target.CollectionIDs,
	}
	var w WireCipher
	if err := s.API.do(ctx, http.MethodPut, s.API.ep.API+"/ciphers/"+c.ID+"/share", payload, nil, &w); err != nil {
		return vault.Cipher{}, err
	}
	out, err := s.decryptCipher(w)
	if err != nil {
		return vault.Cipher{}, err
	}
	s.upsertWireCipher(w)
	return out, nil
}

// ShareCiphers moves multiple personal ciphers into orgID with collectionIDs
// in one request via PUT /api/ciphers/share.
func (s *Session) ShareCiphers(ctx context.Context, ciphers []vault.Cipher, orgID string, collectionIDs []string) error {
	if len(ciphers) == 0 {
		return nil
	}
	cols := nonNilStrings(collectionIDs)
	encoded := make([]map[string]any, 0, len(ciphers))
	for _, c := range ciphers {
		if len(c.Attachments) > 0 {
			return ErrShareWithAttachments
		}
		target := c
		target.OrganizationID = orgID
		target.CollectionIDs = cols
		target.Key = ""
		target.Raw = nil
		body, err := s.encryptCipher(target)
		if err != nil {
			return err
		}
		body["id"] = c.ID
		encoded = append(encoded, body)
	}
	payload := map[string]any{
		"ciphers":       encoded,
		"collectionIds": cols,
	}
	return s.API.do(ctx, http.MethodPut, s.API.ep.API+"/ciphers/share", payload, nil, nil)
}

// CreateCollection creates a new shared collection inside orgID.
func (s *Session) CreateCollection(ctx context.Context, orgID, name string) (vault.Collection, error) {
	kp, ok := s.orgKeyPair(orgID)
	if !ok {
		return vault.Collection{}, errors.New("organization key is not available")
	}
	encName, err := kp.encStr(name)
	if err != nil {
		return vault.Collection{}, err
	}
	payload := map[string]any{
		"name":       encName,
		"externalId": nil,
		"groups":     []any{},
		"users":      []any{},
	}
	var w WireCollection
	if err := s.API.do(ctx, http.MethodPost, s.API.ep.API+"/organizations/"+orgID+"/collections", payload, nil, &w); err != nil {
		return vault.Collection{}, err
	}
	if w.OrganizationID == "" {
		w.OrganizationID = orgID
	}
	if !w.ReadOnly && !w.Manage {
		w.Manage = true
	}
	decoded, err := kp.dec(w.Name)
	if err != nil {
		decoded = name
	}
	s.upsertWireCollection(w)
	return vault.Collection{
		ID:             w.ID,
		OrganizationID: w.OrganizationID,
		Name:           decoded,
		ExternalID:     derefString(w.ExternalID),
		ReadOnly:       w.ReadOnly,
		HidePasswords:  w.HidePasswords,
		Manage:         w.Manage,
	}, nil
}

// detailField reads key from a collection-details object, tolerating the
// PascalCase keys older Vaultwarden versions use (`ExternalId` for
// `externalId`).
func detailField(m map[string]any, key string) (any, bool) {
	if v, ok := m[key]; ok {
		return v, true
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return nil, false
}

// UpdateCollection renames an existing collection while preserving its user
// and group access assignments fetched from the collection details endpoint.
func (s *Session) UpdateCollection(ctx context.Context, orgID, colID, name string) (vault.Collection, error) {
	kp, ok := s.orgKeyPair(orgID)
	if !ok {
		return vault.Collection{}, errors.New("organization key is not available")
	}
	encName, err := kp.encStr(name)
	if err != nil {
		return vault.Collection{}, err
	}
	payload := map[string]any{
		"name":       encName,
		"externalId": nil,
	}
	// Preserve existing user/group access grants when the server supports
	// fetching collection details. Older Vaultwarden (1.30.5) answers with
	// PascalCase keys (`Groups`, `Users`, `ExternalId`) and wants both
	// arrays back on the update, so look them up either way.
	var details map[string]any
	if err := s.API.do(ctx, http.MethodGet, s.API.ep.API+"/organizations/"+orgID+"/collections/"+colID+"/details", nil, nil, &details); err == nil && details != nil {
		if ext, exists := detailField(details, "externalId"); exists {
			payload["externalId"] = ext
		}
		if groups, exists := detailField(details, "groups"); exists && groups != nil {
			payload["groups"] = groups
		}
		if users, exists := detailField(details, "users"); exists && users != nil {
			payload["users"] = users
		} else {
			payload["users"] = []any{}
		}
		if _, exists := payload["groups"]; !exists {
			payload["groups"] = []any{}
		}
	}
	var w WireCollection
	if err := s.API.do(ctx, http.MethodPut, s.API.ep.API+"/organizations/"+orgID+"/collections/"+colID, payload, nil, &w); err != nil {
		return vault.Collection{}, err
	}
	if w.ID == "" {
		w.ID = colID
	}
	if w.OrganizationID == "" {
		w.OrganizationID = orgID
	}
	if prev, found := s.wireCollectionByID(colID); found {
		if !w.ReadOnly && !w.Manage && !w.HidePasswords {
			w.ReadOnly = prev.ReadOnly
			w.HidePasswords = prev.HidePasswords
			w.Manage = prev.Manage
		}
	}
	decoded, err := kp.dec(w.Name)
	if err != nil || decoded == "" {
		decoded = name
	}
	s.upsertWireCollection(w)
	return vault.Collection{
		ID:             w.ID,
		OrganizationID: w.OrganizationID,
		Name:           decoded,
		ExternalID:     derefString(w.ExternalID),
		ReadOnly:       w.ReadOnly,
		HidePasswords:  w.HidePasswords,
		Manage:         w.Manage,
	}, nil
}

// DeleteCollection removes a shared collection from orgID.
func (s *Session) DeleteCollection(ctx context.Context, orgID, colID string) error {
	if err := s.API.do(ctx, http.MethodDelete, s.API.ep.API+"/organizations/"+orgID+"/collections/"+colID, nil, nil, nil); err != nil {
		return err
	}
	s.removeWireCollection(colID)
	return nil
}

func (s *Session) UpdateCipher(ctx context.Context, c vault.Cipher) (vault.Cipher, error) {
	body, err := s.encryptCipher(c)
	if err != nil {
		return vault.Cipher{}, err
	}
	var w WireCipher
	if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/"+c.ID, body, nil, &w); err != nil {
		return vault.Cipher{}, err
	}
	out, err := s.decryptCipher(w)
	if err != nil {
		return vault.Cipher{}, err
	}
	if err := ensurePasskeysKept(c, out); err != nil {
		return vault.Cipher{}, err
	}
	s.upsertWireCipher(w)
	return out, nil
}

func (s *Session) PartialCipher(ctx context.Context, id, folderID string, favorite bool) (vault.Cipher, error) {
	body := map[string]any{"folderId": folderID, "favorite": favorite}
	if folderID == "" {
		body["folderId"] = nil
	}
	var w WireCipher
	if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/"+id+"/partial", body, nil, &w); err != nil {
		return vault.Cipher{}, err
	}
	out, err := s.decryptCipher(w)
	if err != nil {
		return vault.Cipher{}, err
	}
	s.upsertWireCipher(w)
	return out, nil
}

func (s *Session) TrashCipher(ctx context.Context, id string, to bool) error {
	if to {
		if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/"+id+"/delete", nil, nil, nil); err != nil {
			return err
		}
		s.markWireCipherTrashed(id, true)
		return nil
	}
	if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/"+id+"/restore", nil, nil, nil); err != nil {
		return err
	}
	s.markWireCipherTrashed(id, false)
	return nil
}

func (s *Session) DeleteCipher(ctx context.Context, id string) error {
	if err := s.API.do(ctx, "DELETE", s.API.ep.API+"/ciphers/"+id, nil, nil, nil); err != nil {
		return err
	}
	s.removeWireCipher(id)
	return nil
}

// MoveCiphers moves multiple ciphers into folderID (empty for no folder) via
// Bitwarden's bulk move endpoint.
func (s *Session) MoveCiphers(ctx context.Context, ids []string, folderID string) error {
	if len(ids) == 0 {
		return nil
	}
	var fid any
	if folderID != "" {
		fid = folderID
	}
	body := map[string]any{"ids": ids, "folderId": fid}
	if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/move", body, nil, nil); err != nil {
		return err
	}
	s.moveWireCiphers(ids, folderID)
	return nil
}

// TrashCiphers soft-deletes (to == true) or restores (to == false) multiple
// ciphers in one request.
func (s *Session) TrashCiphers(ctx context.Context, ids []string, to bool) error {
	if len(ids) == 0 {
		return nil
	}
	body := map[string]any{"ids": ids}
	if to {
		if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/delete", body, nil, nil); err != nil {
			return err
		}
		s.markWireCiphersTrashed(ids, true)
		return nil
	}
	if err := s.API.do(ctx, "PUT", s.API.ep.API+"/ciphers/restore", body, nil, nil); err != nil {
		return err
	}
	s.markWireCiphersTrashed(ids, false)
	return nil
}

// DeleteCiphers permanently deletes multiple ciphers in one request.
func (s *Session) DeleteCiphers(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	body := map[string]any{"ids": ids}
	if err := s.API.do(ctx, "DELETE", s.API.ep.API+"/ciphers", body, nil, nil); err != nil {
		return err
	}
	s.removeWireCiphers(ids)
	return nil
}

func (s *Session) CreateFolder(ctx context.Context, name string) (vault.Folder, error) {
	enc, err := s.Enc(name)
	if err != nil {
		return vault.Folder{}, err
	}
	var w WireFolder
	if err := s.API.do(ctx, "POST", s.API.ep.API+"/folders", map[string]any{"name": enc}, nil, &w); err != nil {
		return vault.Folder{}, err
	}
	decoded, err := s.Dec(w.Name)
	if err != nil {
		return vault.Folder{}, err
	}
	s.upsertWireFolder(w)
	return vault.Folder{ID: w.ID, Name: decoded}, nil
}

func (s *Session) UpdateFolder(ctx context.Context, id, name string) (vault.Folder, error) {
	enc, err := s.Enc(name)
	if err != nil {
		return vault.Folder{}, err
	}
	var w WireFolder
	if err := s.API.do(ctx, "PUT", s.API.ep.API+"/folders/"+id, map[string]any{"name": enc}, nil, &w); err != nil {
		return vault.Folder{}, err
	}
	decoded, err := s.Dec(w.Name)
	if err != nil {
		return vault.Folder{}, err
	}
	s.upsertWireFolder(w)
	return vault.Folder{ID: w.ID, Name: decoded}, nil
}

func (s *Session) DeleteFolder(ctx context.Context, id string) error {
	if err := s.API.do(ctx, "DELETE", s.API.ep.API+"/folders/"+id, nil, nil, nil); err != nil {
		return err
	}
	s.removeWireFolder(id)
	return nil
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

// decodeSync returns the vault a sync response describes, decoded with the
// session's user and organization keys.
func decodeSync(resp *syncResponse, s *Session) (vault.Vault, error) {
	if resp.Profile.PrivateKey != "" {
		s.mu.Lock()
		if s.EncryptedPrivateKey != resp.Profile.PrivateKey {
			s.EncryptedPrivateKey = resp.Profile.PrivateKey
			s.rsaPriv = nil
		}
		s.mu.Unlock()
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
