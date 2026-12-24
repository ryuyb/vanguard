package app

import (
	"context"
	"errors"
	"vanguard/internal/biounlock"
	"vanguard/internal/passkey"
	"vanguard/internal/passkey/autofill"
	"vanguard/internal/vault"
)

// passkeyAutoFillEnv adapts the app's active account to the AutoFill
// credential-provider service. Calls are expected on the window thread (the
// native macOS bridge marshals extension requests there), because Authorize
// may update UI signals when Touch ID unlocks a locked vault.
type passkeyAutoFillEnv struct {
	a *app
	// authorizeFn overrides local authorization in tests.
	authorizeFn func(context.Context, string) error
}

func (a *app) passkeyAutoFillEnv() *passkeyAutoFillEnv {
	return &passkeyAutoFillEnv{a: a}
}

func (e *passkeyAutoFillEnv) activeVault() (vault.Vault, *accountSlot, error) {
	a := e.a
	sl := a.activeSlot()
	if sl != nil {
		if a.locked.Peek() || sl.Locked.Peek() || (sl.Session != nil && sl.Session.Locked()) {
			return vault.Vault{}, sl, autofill.ErrUserInteractionRequired
		}
		return sl.Vault.Peek(), sl, nil
	}
	if a.locked.Peek() || (a.session != nil && a.session.Locked()) || a.screen.Peek() != screenVault {
		return vault.Vault{}, nil, autofill.ErrUserInteractionRequired
	}
	return a.vault.Peek(), nil, nil
}

func (e *passkeyAutoFillEnv) Locked() bool {
	a := e.a
	sl := a.activeSlot()
	if sl != nil {
		if a.locked.Peek() || sl.Locked.Peek() {
			return true
		}
		return sl.Session != nil && sl.Session.Locked()
	}
	if a.screen.Peek() != screenVault {
		return true
	}
	if a.locked.Peek() {
		return true
	}
	return a.session != nil && a.session.Locked()
}

func (e *passkeyAutoFillEnv) Authorize(ctx context.Context, reason string) error {
	if e.authorizeFn != nil {
		return e.authorizeFn(ctx, reason)
	}
	a := e.a
	sl := a.activeSlot()
	if e.Locked() {
		return e.unlockLocked(ctx, reason, sl)
	}
	if a.bio == nil {
		return autofill.ErrAuthUnavailable
	}
	if sl != nil {
		a.refreshSlotBiometricState(sl)
	} else {
		a.refreshBiometricState()
	}
	if err := a.bio.Authenticate(ctx, reason); err != nil {
		return mapBioAuthError(err)
	}
	return nil
}

// unlockLocked unlocks a locked account with the Touch ID enrollment the user
// already set up and decrypts the cached vault. It never asks for a master
// password on a headless path: when Touch ID is not set up the
// AutoFill request reports that interaction is unavailable, and the system
// lets the app's own unlock UI handle it.
func (e *passkeyAutoFillEnv) unlockLocked(ctx context.Context, reason string, sl *accountSlot) error {
	a := e.a
	if a.bio == nil {
		return autofill.ErrAuthUnavailable
	}
	if sl != nil {
		a.refreshSlotBiometricState(sl)
	} else {
		a.refreshBiometricState()
	}
	if !a.canBiometricUnlock() {
		return autofill.ErrAuthUnavailable
	}
	sess := a.session
	if sl != nil {
		sess = sl.Session
	}
	if sess == nil {
		return autofill.ErrAuthUnavailable
	}
	mode := a.bioMode
	if sl != nil {
		mode = sl.BioMode
	}
	userID, server, encHash := touchIDBinding(sess)
	info := touchIDInfo(userID, server)
	aad := touchIDAAD(userID, server, encHash)
	var userKey []byte
	var err error
	switch mode {
	case bioModeHardware:
		if a.store == nil {
			err = biounlock.ErrInvalidEnrollment
			break
		}
		slotID, legacy := a.slotStoreKey(sl)
		env, loadErr := a.store.loadTouchIDFor(slotID, legacy)
		if loadErr != nil {
			err = biounlock.ErrInvalidEnrollment
			break
		}
		if env.Version != touchIDVersion || env.UserID != userID || env.Server != server || env.EncryptedUserKeyHash != encHash {
			err = biounlock.ErrInvalidEnrollment
			break
		}
		blob := biounlock.Blob{
			SEBlob: env.SEBlob, EphemeralPublicKey: env.EphemeralPublicKey,
			Salt: env.Salt, Nonce: env.Nonce, Ciphertext: env.Ciphertext, Tag: env.Tag,
		}
		userKey, err = a.bio.Unlock(ctx, blob, info, aad, reason)
	case bioModeSession:
		if err = a.bio.Authenticate(ctx, reason); err == nil {
			userKey, err = a.slotBioKey(sl).open(userID, server, encHash)
		}
	default:
		err = biounlock.ErrInvalidEnrollment
	}
	if err != nil {
		return mapBioAuthError(err)
	}
	defer clear(userKey)
	if err := sess.UnlockWithUserKey(userKey); err != nil {
		return autofill.ErrAuthFailed
	}
	cached, syncedAt, hasCache := a.loadCachedVaultForSlot(sl, sess)
	a.slotBioKey(sl).clear()
	if !hasCache {
		// Nothing decrypted is on disk to read passkeys from; keep the vault
		// locked so the app's normal unlock/sync path can populate it.
		sess.DropKeys()
		return autofill.ErrAuthUnavailable
	}
	a.finishRemoteUnlock(sess, cached, syncedAt, true)
	return nil
}

func (e *passkeyAutoFillEnv) Logins(context.Context) ([]autofill.Login, error) {
	v, _, err := e.activeVault()
	if err != nil {
		return nil, err
	}
	out := make([]autofill.Login, 0, len(v.Ciphers))
	for _, c := range v.Ciphers {
		if c.Type != vault.TypeLogin || c.Login == nil || c.Deleted() || !c.CanViewPassword() {
			continue
		}
		passkeys := make([]vault.Passkey, 0, len(c.Login.Passkeys))
		for _, p := range c.Login.Passkeys {
			passkeys = append(passkeys, p.Clone())
		}
		out = append(out, autofill.Login{
			CipherID:                c.ID,
			Name:                    c.Name,
			UserName:                c.Login.Username,
			Passkeys:                passkeys,
			RequireUserVerification: c.Reprompt != 0,
		})
	}
	return out, nil
}

func (e *passkeyAutoFillEnv) SavePasskey(_ context.Context, cipherID string, p vault.Passkey) (vault.Passkey, error) {
	v, _, err := e.activeVault()
	if err != nil {
		return vault.Passkey{}, err
	}
	c := v.ByID(cipherID)
	if c.ID == "" || !canManagePasskeys(c) {
		return vault.Passkey{}, autofill.ErrUserInteractionRequired
	}
	updated, ok := passkey.WithPasskey(c, p)
	if !ok {
		return vault.Passkey{}, errors.New("passkey already exists on this login")
	}
	stored, err := e.saveCipher(updated)
	if err != nil {
		return vault.Passkey{}, err
	}
	got, _, ok := passkey.Find(stored, p.CredentialID)
	if !ok {
		return vault.Passkey{}, errors.New("saved item lost the new passkey")
	}
	return got, nil
}

func (e *passkeyAutoFillEnv) UpdatePasskeyCounter(ctx context.Context, cipherID string, p vault.Passkey, counter uint32) error {
	v, _, err := e.activeVault()
	if err != nil {
		return err
	}
	c := v.ByID(cipherID)
	if c.ID == "" {
		return autofill.ErrUserInteractionRequired
	}
	cur, _, ok := passkey.Find(c, p.CredentialID)
	if !ok {
		return errors.New("passkey no longer exists on this login")
	}
	cur.Counter = counter
	updated, ok := passkey.Replace(c, cur)
	if !ok {
		return errors.New("passkey no longer exists on this login")
	}
	_, err = e.saveCipher(updated)
	return err
}

// saveCipher writes the updated login to the active account: through the
// session when online, otherwise to the local vault. It is synchronous so
// the AutoFill service can report the saved passkey back to the system.
func (e *passkeyAutoFillEnv) saveCipher(updated vault.Cipher) (vault.Cipher, error) {
	a := e.a
	sl := a.activeSlot()
	sess := a.session
	if sl != nil {
		sess = sl.Session
	}
	if sess == nil {
		var stored vault.Cipher
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
			v = v.Put(updated)
			stored = v.ByID(updated.ID)
			return v
		})
		return stored, nil
	}
	if sess.Locked() {
		return vault.Cipher{}, autofill.ErrUserInteractionRequired
	}
	ctx := context.Background()
	if err := sess.EnsureToken(ctx); err != nil {
		return vault.Cipher{}, err
	}
	stored, err := sess.UpdateCipher(ctx, updated)
	if err != nil {
		return vault.Cipher{}, err
	}
	a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
	return stored, nil
}

func mapBioAuthError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, biounlock.ErrCanceled):
		return autofill.ErrUserCanceled
	case errors.Is(err, biounlock.ErrUnavailable):
		return autofill.ErrAuthUnavailable
	default:
		return autofill.ErrAuthFailed
	}
}
