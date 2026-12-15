package main

import (
	"context"
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
	"vanguard/internal/vault"

	"vanguard/internal/crypto"
)

// platformOS names the system this runs on, for the device type header.
func platformOS() string { return runtime.GOOS }

// session is one logged-in account: the keys that decrypt the vault and
// the client that talks to the server for it. The master key and user key
// live here, not on disk: locking drops them and unlocking derives them
// again from the master password.
type session struct {
	api *client

	email, userID, name, hint string

	// kdf is what the server said the account's master key uses, and
	// encryptedUserKey is the user key wrapped with the stretched master
	// key: unlocking re-derives the master key and unwraps it.
	kdf              crypto.KDFParams
	encryptedUserKey string
	privateKey       string

	// masterKey is the 32-byte key from the master password; stretchEnc
	// and stretchMac are its HKDF stretch, which wraps the user key.
	masterKey  []byte
	stretchEnc []byte
	stretchMac []byte

	// userKey (64 bytes) encrypts the vault: encKey and macKey are its
	// halves, used for every cipher and folder name.
	userKey []byte
	encKey  []byte
	macKey  []byte

	// tokens is the access token and the refresh token the server issued.
	accessToken  string
	refreshToken string
	// tokenExpired is set when a request was answered 401 or the token's
	// expiry passed, so ensureToken refreshes it before the next call.
	tokenExpired atomic.Bool
	// tokenExpiry is when the access token stops being valid, taken from
	// the expires_in the server answered.
	tokenExpiry time.Time

	// mu guards the tokens and the client's auth state when the websocket
	// reconnects while a request refreshes them.
	mu sync.Mutex
}

// locked reports whether the session has dropped its keys.
func (s *session) locked() bool { return len(s.userKey) != 64 || len(s.encKey) != 32 }

// ensureToken refreshes the access token when it is close to its expiry:
// the token is valid for an hour, and a request with a stale one answers
// 401. The refresh token trades for a fresh pair.
func (s *session) ensureToken(ctx context.Context) error {
	if s.accessToken == "" {
		return errors.New("no access token")
	}
	// Refresh a little before the expiry: a request that leaves with a
	// token about to lapse is answered 401.
	if !s.tokenExpiry.IsZero() && time.Until(s.tokenExpiry) < time.Minute {
		s.tokenExpired.Store(true)
	}
	if !s.tokenExpired.Load() {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.tokenExpired.Load() {
		return nil
	}
	tok, err := s.api.refreshToken(ctx)
	if err != nil {
		return err
	}
	s.accessToken, s.refreshToken = tok.AccessToken, tok.RefreshToken
	if tok.ExpiresIn > 0 {
		s.tokenExpiry = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	s.tokenExpired.Store(false)
	return nil
}

// markTokenExpired records that a request was answered 401, so the next
// call refreshes the token first. The api client sees it on any call.
func (s *session) markTokenExpired() { s.tokenExpired.Store(true) }

// dropKeys forgets the keys, as locking does: nothing in the vault can be
// decrypted until the master password unwraps the user key again.
func (s *session) dropKeys() {
	s.masterKey, s.stretchEnc, s.stretchMac = nil, nil, nil
	s.userKey, s.encKey, s.macKey = nil, nil, nil
}

// crypto.DeriveMasterKey derives the master key and its stretched half from a
// master password, and verifies it by unwrapping the user key. A wrong
// password fails the MAC check of the wrapped key.
func (s *session) unlockWith(password string) error {
	mk, err := crypto.DeriveMasterKey(password, s.email, s.kdf)
	if err != nil {
		return err
	}
	enc, mac := crypto.StretchMasterKey(mk)
	userKey, err := crypto.DecryptBytes(s.encryptedUserKey, enc, mac)
	if err != nil || len(userKey) != 64 {
		return errors.New("incorrect master password")
	}
	s.masterKey, s.stretchEnc, s.stretchMac = mk, enc, mac
	s.userKey = userKey
	s.encKey, s.macKey = userKey[:32], userKey[32:]
	return nil
}

// openSession signs in with the password: prelogin, derive the keys, log
// in, and unwrap the user key the server answered with.
func openSession(ctx context.Context, server, email, password string) (*session, error) {
	api := newClient(server)
	api.initEndpoints(ctx)

	kdf, err := api.prelogin(ctx, email)
	if err != nil {
		return nil, err
	}
	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		return nil, err
	}
	hash := crypto.MasterPasswordHash(mk, password)
	tok, err := api.login(ctx, email, hash)
	if err != nil {
		return nil, err
	}
	if tok.encryptedUserKey() == "" {
		return nil, errors.New("the server did not return the wrapped user key")
	}
	s := &session{api: api, email: email, kdf: kdf, encryptedUserKey: tok.encryptedUserKey(), privateKey: tok.PrivateKey,
		accessToken: tok.AccessToken, refreshToken: tok.RefreshToken}
	s.userID = crypto.JWTSubject(tok.AccessToken)
	s.wireClient()
	if tok.ExpiresIn > 0 {
		s.tokenExpiry = time.Now().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	// The master key is already derived: stretch it and unwrap the user
	// key without running the KDF again.
	enc, mac := crypto.StretchMasterKey(mk)
	userKey, err := crypto.DecryptBytes(s.encryptedUserKey, enc, mac)
	if err != nil || len(userKey) != 64 {
		return nil, errors.New("could not unlock the vault with the master password")
	}
	s.masterKey, s.stretchEnc, s.stretchMac = mk, enc, mac
	s.userKey = userKey
	s.encKey, s.macKey = userKey[:32], userKey[32:]
	return s, nil
}

// registerAccount creates a new account on the server with the password,
// then opens a session for it: a fresh user key wrapped by the master key,
// a new RSA key pair, the master password hash, and the hint.
func registerAccount(ctx context.Context, server, name, email, password, hint string) (*session, error) {
	api := newClient(server)
	api.initEndpoints(ctx)

	kdf, err := api.prelogin(ctx, email)
	if err != nil {
		return nil, err
	}
	if kdf.Type == crypto.KDFPBKDF2 && kdf.Iterations < minimumPBKDF2 {
		kdf.Iterations = minimumPBKDF2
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
	token, err := api.registrationToken(ctx, email, name)
	if err != nil {
		return nil, err
	}
	req := registerRequest{
		Email:                  email,
		KDF:                    kdf.Type,
		KDFIterations:          kdf.Iterations,
		Key:                    wrappedKey,
		MasterPasswordHash:     crypto.MasterPasswordHash(mk, password),
		EmailVerificationToken: token,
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
	if err := api.register(ctx, req); err != nil {
		return nil, err
	}
	// Log in for the account's tokens, then open the session.
	return openSession(ctx, server, email, password)
}

// wireClient hooks the session to its client: a request answered 401 asks
// the session to refresh its token.
func (s *session) wireClient() {
	s.api.onUnauthorized = func() { s.tokenExpired.Store(true) }
}

// minimumPBKDF2 is the iteration floor Vaultwarden accepts for new accounts.
const minimumPBKDF2 = 600000

// sync pulls the vault from the server and replaces the app's vault with
// it: folders and ciphers decrypted with the session's user key.
func (s *session) sync(ctx context.Context) (vault.Vault, error) {
	resp, err := s.api.sync(ctx)
	if err != nil {
		return vault.Vault{}, err
	}
	if s.userID == "" {
		s.userID = resp.Profile.ID
	}
	if s.name == "" {
		s.name = resp.Profile.Name
	}
	if s.email == "" {
		s.email = resp.Profile.Email
	}
	folders, err := s.decryptFolders(resp.Folders)
	if err != nil {
		return vault.Vault{}, err
	}
	ciphers, err := s.decryptCiphers(resp.Ciphers)
	if err != nil {
		return vault.Vault{}, err
	}
	return vault.Vault{Ciphers: ciphers, Folders: folders}, nil
}

/* cipher and folder requests: the server answers with the stored object,
   which the session decrypts back into the vault's shape */

func (s *session) createCipher(ctx context.Context, c vault.Cipher) (vault.Cipher, error) {
	body, err := s.encryptCipher(c)
	if err != nil {
		return vault.Cipher{}, err
	}
	var w wireCipher
	if err := s.api.do(ctx, "POST", s.api.ep.API+"/ciphers", body, nil, &w); err != nil {
		return vault.Cipher{}, err
	}
	return s.decryptCipher(w)
}

func (s *session) updateCipher(ctx context.Context, c vault.Cipher) (vault.Cipher, error) {
	body, err := s.encryptCipher(c)
	if err != nil {
		return vault.Cipher{}, err
	}
	var w wireCipher
	if err := s.api.do(ctx, "PUT", s.api.ep.API+"/ciphers/"+c.ID, body, nil, &w); err != nil {
		return vault.Cipher{}, err
	}
	return s.decryptCipher(w)
}

func (s *session) partialCipher(ctx context.Context, id, folderID string, favorite bool) (vault.Cipher, error) {
	body := map[string]any{"folderId": folderID, "favorite": favorite}
	if folderID == "" {
		body["folderId"] = nil
	}
	var w wireCipher
	if err := s.api.do(ctx, "PUT", s.api.ep.API+"/ciphers/"+id+"/partial", body, nil, &w); err != nil {
		return vault.Cipher{}, err
	}
	return s.decryptCipher(w)
}

func (s *session) trashCipher(ctx context.Context, id string, to bool) error {
	if to {
		return s.api.do(ctx, "PUT", s.api.ep.API+"/ciphers/"+id+"/delete", nil, nil, nil)
	}
	return s.api.do(ctx, "PUT", s.api.ep.API+"/ciphers/"+id+"/restore", nil, nil, nil)
}

func (s *session) deleteCipher(ctx context.Context, id string) error {
	return s.api.do(ctx, "DELETE", s.api.ep.API+"/ciphers/"+id, nil, nil, nil)
}

func (s *session) createFolder(ctx context.Context, name string) (vault.Folder, error) {
	enc, err := s.enc(name)
	if err != nil {
		return vault.Folder{}, err
	}
	var w wireFolder
	if err := s.api.do(ctx, "POST", s.api.ep.API+"/folders", map[string]any{"name": enc}, nil, &w); err != nil {
		return vault.Folder{}, err
	}
	decoded, err := s.dec(w.Name)
	if err != nil {
		return vault.Folder{}, err
	}
	return vault.Folder{ID: w.ID, Name: decoded}, nil
}

func (s *session) updateFolder(ctx context.Context, id, name string) (vault.Folder, error) {
	enc, err := s.enc(name)
	if err != nil {
		return vault.Folder{}, err
	}
	var w wireFolder
	if err := s.api.do(ctx, "PUT", s.api.ep.API+"/folders/"+id, map[string]any{"name": enc}, nil, &w); err != nil {
		return vault.Folder{}, err
	}
	decoded, err := s.dec(w.Name)
	if err != nil {
		return vault.Folder{}, err
	}
	return vault.Folder{ID: w.ID, Name: decoded}, nil
}

func (s *session) deleteFolder(ctx context.Context, id string) error {
	return s.api.do(ctx, "DELETE", s.api.ep.API+"/folders/"+id, nil, nil, nil)
}

// updateProfile saves the account's display name: Vaultwarden keeps the
// name plain (it comes from the sign-up form's name field), so the plain
// string is what is sent.
func (s *session) updateProfile(ctx context.Context, name string) error {
	if name == "" {
		return nil
	}
	return s.api.do(ctx, "PUT", s.api.ep.API+"/accounts/profile", map[string]any{"name": name}, nil, nil)
}

// decodeSync returns the vault a sync response describes, decoded with the
// session's user key.
func decodeSync(resp *syncResponse, s *session) (vault.Vault, error) {
	folders, err := s.decryptFolders(resp.Folders)
	if err != nil {
		return vault.Vault{}, err
	}
	ciphers, err := s.decryptCiphers(resp.Ciphers)
	if err != nil {
		return vault.Vault{}, err
	}
	return vault.Vault{Ciphers: ciphers, Folders: folders}, nil
}
