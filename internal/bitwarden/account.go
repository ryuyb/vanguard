package bitwarden

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"vanguard/internal/crypto"
)

// Errors returned by account management operations. Server refusals keep
// their *APIError so the UI can show the server's own message.
var (
	ErrAccountLocked           = errors.New("the account is locked")
	ErrCurrentPasswordRequired = errors.New("current master password is required")
	ErrWrongMasterPassword     = errors.New("current master password is incorrect")
	ErrMasterPasswordRequired  = crypto.ErrMasterPasswordRequired
	ErrMasterPasswordTooShort  = crypto.ErrMasterPasswordTooShort
	ErrMasterPasswordUnchanged = crypto.ErrMasterPasswordUnchanged
	ErrInvalidAccountKDF       = crypto.ErrInvalidAccountKDF
	ErrEmailRequired           = errors.New("a new email address is required")
	ErrEmailUnchanged          = errors.New("the new email must be different from the current email")
	ErrEmailCodeRequired       = errors.New("the verification code is required")
)

// NormalizeEmail trims and lowercases an email address, as the KDF salt and
// the server's account lookup expect.
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// accountKDFObject is the KDF settings object for the authenticationData and
// unlockData envelopes of current servers (Vaultwarden 1.35+/API 2025.12+).
func accountKDFObject(k crypto.KDFParams) map[string]any {
	out := map[string]any{
		"kdf":           k.Type,
		"kdfIterations": k.Iterations,
	}
	if k.Type == crypto.KDFArgon2id {
		out["kdfMemory"] = k.Memory
		out["kdfParallelism"] = k.Parallelism
	}
	return out
}

// unlockForAccountAction decrypts the session's wrapped user key with the
// current master password, old email and current KDF. It also returns the
// master key (caller must clear) and the current master password hash.
func (s *Session) unlockForAccountAction(currentPassword string) (userKey, masterKey []byte, hash string, err error) {
	if currentPassword == "" {
		return nil, nil, "", ErrCurrentPasswordRequired
	}
	mk, err := crypto.DeriveMasterKey(currentPassword, s.Email, s.KDF)
	if err != nil {
		return nil, nil, "", err
	}
	enc, mac := crypto.StretchMasterKey(mk)
	uk, err := crypto.DecryptBytes(s.EncryptedUserKey, enc, mac)
	clear(enc)
	clear(mac)
	if err != nil || len(uk) != 64 {
		clear(uk)
		clear(mk)
		return nil, nil, "", ErrWrongMasterPassword
	}
	return uk, mk, crypto.MasterPasswordHash(mk, currentPassword), nil
}

// applyKeyChange stores a re-wrapped user key and, when the session is still
// unlocked, the new master key material. The user key and its halves are
// intentionally untouched: only the wrapper changed.
func (s *Session) applyKeyChange(email string, kdf crypto.KDFParams, wrappedKey string, masterKey []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Email = email
	s.KDF = kdf
	s.EncryptedUserKey = wrappedKey
	if s.locked() {
		clear(masterKey)
		return
	}
	enc, mac := crypto.StretchMasterKey(masterKey)
	clear(s.masterKey)
	clear(s.stretchEnc)
	clear(s.stretchMac)
	s.masterKey, s.stretchEnc, s.stretchMac = masterKey, enc, mac
}

// ForgetSecrets clears every key and token the session holds in memory. Used
// after the server has signed the account out (email change, deletion) so no
// local path can keep using the old credentials even if file cleanup fails.
func (s *Session) ForgetSecrets() {
	s.mu.Lock()
	clear(s.masterKey)
	clear(s.stretchEnc)
	clear(s.stretchMac)
	clear(s.userKey)
	clear(s.encKey)
	clear(s.macKey)
	for id, k := range s.orgKeys {
		clear(k)
		delete(s.orgKeys, id)
	}
	s.orgKeys = nil
	s.rsaPriv = nil
	s.masterKey, s.stretchEnc, s.stretchMac = nil, nil, nil
	s.userKey, s.encKey, s.macKey = nil, nil, nil
	s.AccessToken = ""
	s.RefreshToken = ""
	s.EncryptedTokens = ""
	s.tokenExpiry = time.Time{}
	s.tokenExpired.Store(false)
	api := s.API
	s.mu.Unlock()
	if api != nil {
		api.ClearTokens()
	}
}

// ChangeMasterPassword re-wraps the account's existing user key under a new
// master password (same email and KDF), then tells the server. The vault
// is not re-encrypted and the user key does not change. On success the
// session stays unlocked with the new master key; the caller must persist the
// new EncryptedUserKey.
func (s *Session) ChangeMasterPassword(ctx context.Context, currentPassword, newPassword string) error {
	if s == nil || s.Locked() {
		return ErrAccountLocked
	}
	if err := crypto.ValidateNewMasterPassword(currentPassword, newPassword); err != nil {
		return err
	}
	if s.API == nil {
		return errors.New("no server connection")
	}
	email, kdf := s.Email, s.KDF
	userKey, currentMK, currentHash, err := s.unlockForAccountAction(currentPassword)
	defer clear(currentMK)
	if err != nil {
		return err
	}
	defer clear(userKey)

	newWrapped, newHash, newMK, err := crypto.WrapUserKey(newPassword, email, kdf, userKey)
	if err != nil {
		return err
	}
	if err := s.EnsureToken(ctx); err != nil {
		clear(newMK)
		return err
	}
	s.API.ensureAPIVersion(ctx)
	body := map[string]any{"masterPasswordHash": currentHash}
	if s.Hint != "" {
		body["masterPasswordHint"] = s.Hint
	}
	if s.API.supportsAccountKeyWrapping() {
		kdfObj := accountKDFObject(kdf)
		body["authenticationData"] = map[string]any{
			"salt":                             email,
			"kdf":                              kdfObj,
			"masterPasswordAuthenticationHash": newHash,
		}
		body["unlockData"] = map[string]any{
			"salt":                    email,
			"kdf":                     kdfObj,
			"masterKeyWrappedUserKey": newWrapped,
		}
	} else {
		body["newMasterPasswordHash"] = newHash
		body["key"] = newWrapped
	}
	if err := s.API.do(ctx, http.MethodPost, s.API.ep.API+"/accounts/password", body, nil, nil); err != nil {
		clear(newMK)
		return err
	}
	s.applyKeyChange(email, kdf, newWrapped, newMK)
	return nil
}

// ChangeKDF re-wraps the account's existing user key under new KDF settings
// with the same master password and email. The vault is not re-encrypted.
// On success the session stays unlocked; the caller must persist the new KDF
// and EncryptedUserKey.
func (s *Session) ChangeKDF(ctx context.Context, currentPassword string, newKDF crypto.KDFParams) error {
	if s == nil || s.Locked() {
		return ErrAccountLocked
	}
	if err := crypto.ValidateAccountKDF(newKDF); err != nil {
		return err
	}
	if s.API == nil {
		return errors.New("no server connection")
	}
	email := s.Email
	userKey, currentMK, currentHash, err := s.unlockForAccountAction(currentPassword)
	defer clear(currentMK)
	if err != nil {
		return err
	}
	defer clear(userKey)

	newMK, err := crypto.DeriveMasterKey(currentPassword, email, newKDF)
	if err != nil {
		return err
	}
	enc, mac := crypto.StretchMasterKey(newMK)
	newWrapped, err := crypto.EncryptBytes(userKey, enc, mac)
	clear(enc)
	clear(mac)
	if err != nil {
		clear(newMK)
		return err
	}
	newHash := crypto.MasterPasswordHash(newMK, currentPassword)

	if err := s.EnsureToken(ctx); err != nil {
		clear(newMK)
		return err
	}
	s.API.ensureAPIVersion(ctx)
	body := map[string]any{"masterPasswordHash": currentHash}
	if s.API.supportsAccountKeyWrapping() {
		kdfObj := accountKDFObject(newKDF)
		body["authenticationData"] = map[string]any{
			"salt":                             email,
			"kdf":                              kdfObj,
			"masterPasswordAuthenticationHash": newHash,
		}
		body["unlockData"] = map[string]any{
			"salt":                    email,
			"kdf":                     kdfObj,
			"masterKeyWrappedUserKey": newWrapped,
		}
	} else {
		body["kdf"] = newKDF.Type
		body["kdfIterations"] = newKDF.Iterations
		if newKDF.Type == crypto.KDFArgon2id {
			body["kdfMemory"] = newKDF.Memory
			body["kdfParallelism"] = newKDF.Parallelism
		}
		body["newMasterPasswordHash"] = newHash
		body["key"] = newWrapped
	}
	if err := s.API.do(ctx, http.MethodPost, s.API.ep.API+"/accounts/kdf", body, nil, nil); err != nil {
		clear(newMK)
		return err
	}
	s.applyKeyChange(email, newKDF, newWrapped, newMK)
	return nil
}

// SendChangeEmailCode asks the server to send a verification code to
// newEmail. The server decides whether email change and mail delivery are
// configured; its error is returned as-is. A non-empty current master
// password is verified locally before contacting the server.
func (s *Session) SendChangeEmailCode(ctx context.Context, currentPassword, newEmail string) (string, error) {
	if s == nil || s.Locked() {
		return "", ErrAccountLocked
	}
	newEmail = NormalizeEmail(newEmail)
	if newEmail == "" {
		return "", ErrEmailRequired
	}
	if strings.EqualFold(newEmail, NormalizeEmail(s.Email)) {
		return "", ErrEmailUnchanged
	}
	if s.API == nil {
		return "", errors.New("no server connection")
	}
	userKey, currentMK, currentHash, err := s.unlockForAccountAction(currentPassword)
	defer clear(currentMK)
	clear(userKey)
	if err != nil {
		return "", err
	}
	if err := s.EnsureToken(ctx); err != nil {
		return "", err
	}
	body := map[string]any{
		"masterPasswordHash": currentHash,
		"newEmail":           newEmail,
	}
	if err := s.API.do(ctx, http.MethodPost, s.API.ep.API+"/accounts/email-token", body, nil, nil); err != nil {
		return "", err
	}
	return newEmail, nil
}

// ChangeEmail completes the two-step email change with the verification code
// sent to newEmail. Because the email is the KDF salt, the user key is
// re-wrapped under a master key derived from the new email, the same master
// password and the same KDF, with a new master password hash. The server
// logs all sessions out; this session's in-memory keys and tokens are
// discarded on success. The caller must still remove the account's local
// files and return the user to the login screen.
func (s *Session) ChangeEmail(ctx context.Context, currentPassword, newEmail, code string) error {
	if s == nil || s.Locked() {
		return ErrAccountLocked
	}
	newEmail = NormalizeEmail(newEmail)
	if newEmail == "" {
		return ErrEmailRequired
	}
	if strings.EqualFold(newEmail, NormalizeEmail(s.Email)) {
		return ErrEmailUnchanged
	}
	code = strings.TrimSpace(code)
	if code == "" {
		return ErrEmailCodeRequired
	}
	if s.API == nil {
		return errors.New("no server connection")
	}
	kdf := s.KDF
	userKey, currentMK, currentHash, err := s.unlockForAccountAction(currentPassword)
	defer clear(currentMK)
	if err != nil {
		return err
	}
	defer clear(userKey)

	newWrapped, newHash, newMK, err := crypto.WrapUserKey(currentPassword, newEmail, kdf, userKey)
	if err != nil {
		return err
	}
	clear(newMK)
	if err := s.EnsureToken(ctx); err != nil {
		return err
	}
	body := map[string]any{
		"masterPasswordHash":    currentHash,
		"newEmail":              newEmail,
		"key":                   newWrapped,
		"newMasterPasswordHash": newHash,
		"token":                 code,
	}
	if err := s.API.do(ctx, http.MethodPost, s.API.ep.API+"/accounts/email", body, nil, nil); err != nil {
		return err
	}
	s.mu.Lock()
	s.Email = newEmail
	s.EncryptedUserKey = newWrapped
	s.mu.Unlock()
	// The server revoked every session. Never leave the old wrapped key,
	// master key, or tokens usable locally.
	s.ForgetSecrets()
	return nil
}

// DeleteAccount permanently deletes the account on the server after
// validating the current master password. Server refusals (for example
// being the only organization owner) come back as *APIError unchanged; no
// local state is touched by this method.
func (s *Session) DeleteAccount(ctx context.Context, currentPassword string) error {
	if s == nil || s.Locked() {
		return ErrAccountLocked
	}
	if s.API == nil {
		return errors.New("no server connection")
	}
	userKey, currentMK, currentHash, err := s.unlockForAccountAction(currentPassword)
	defer clear(currentMK)
	clear(userKey)
	if err != nil {
		return err
	}
	if err := s.EnsureToken(ctx); err != nil {
		return err
	}
	body := map[string]any{"masterPasswordHash": currentHash}
	if err := s.API.do(ctx, http.MethodDelete, s.API.ep.API+"/accounts", body, nil, nil); err != nil {
		return err
	}
	s.ForgetSecrets()
	return nil
}
