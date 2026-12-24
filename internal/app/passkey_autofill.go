package app

import (
	"context"
	"errors"
	"vanguard/internal/biounlock"
	"vanguard/internal/bitwarden"
	"vanguard/internal/passkey"
	"vanguard/internal/passkey/autofill"
	"vanguard/internal/vault"

	"github.com/egoist/mygo"
)

// passkeyAutoFillEnv adapts the app's active account to the AutoFill
// credential-provider service. The native XPC bridge calls it from a
// background thread, so the paths that write UI signals (unlocking a locked
// vault, saving a passkey) hop to the window thread with runOnMain and wait.
type passkeyAutoFillEnv struct {
	a *app
	// authorizeFn overrides local authorization in tests.
	authorizeFn func(context.Context, string) error
}

func (a *app) passkeyAutoFillEnv() *passkeyAutoFillEnv {
	return &passkeyAutoFillEnv{a: a}
}

// runOnMain runs fn on the window thread and waits for it to finish. Without
// a running app event loop (a test, where a Tester stands in for the window)
// the caller's goroutine runs fn in place.
func (a *app) runOnMain(fn func()) {
	if a.windowCtx() == nil || !mygo.App.IsReady() {
		fn()
		return
	}
	mygo.RunOnMain(fn)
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
	if a.bio == nil {
		return autofill.ErrAuthUnavailable
	}
	var sl *accountSlot
	var locked bool
	a.runOnMain(func() {
		sl = a.activeSlot()
		locked = e.Locked()
		if !locked {
			if sl != nil {
				a.refreshSlotBiometricState(sl)
			} else {
				a.refreshBiometricState()
			}
		}
	})
	if locked {
		return e.unlockLocked(ctx, reason, sl)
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
	// Read the slot state and refresh biometric signals on the window thread.
	var sess *bitwarden.Session
	var mode, slotID string
	var slotLegacy bool
	var bioKey *sessionKeyVault
	var unavailable bool
	a.runOnMain(func() {
		sl = a.slotOrFallback(sl)
		a.refreshSlotBiometricState(sl)
		if !a.canBiometricUnlock() || sl.Session == nil {
			unavailable = true
			return
		}
		sess = sl.Session
		mode = sl.BioMode
		slotID, slotLegacy = a.slotStoreKey(sl)
		bioKey = a.slotBioKey(sl)
	})
	if unavailable {
		return autofill.ErrAuthUnavailable
	}
	userKey, err := a.unsealUserKeyWithTouchID(ctx, mode, slotID, slotLegacy, bioKey, sess, reason)
	if err != nil {
		return mapBioAuthError(err)
	}
	defer clear(userKey)
	if err := sess.UnlockWithUserKey(userKey); err != nil {
		return autofill.ErrAuthFailed
	}
	cached, syncedAt, hasCache := a.loadCachedVaultForSlot(sl, sess)
	bioKey.clear()
	if !hasCache {
		// Nothing decrypted is on disk to read passkeys from; keep the vault
		// locked so the app's normal unlock/sync path can populate it.
		sess.DropKeys()
		return autofill.ErrAuthUnavailable
	}
	a.runOnMain(func() { a.finishRemoteUnlockSlot(sl, sess, cached, syncedAt, true) })
	return nil
}

func (e *passkeyAutoFillEnv) Logins(context.Context) ([]autofill.Login, error) {
	v, _, err := e.activeVault()
	if err != nil {
		return nil, err
	}
	out := make([]autofill.Login, 0, len(v.Ciphers))
	for _, c := range v.Ciphers {
		if c.Type != vault.TypeLogin || c.Login == nil || c.Deleted() || c.Archived() || !c.CanViewPassword() {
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
// The vault signals it writes are only updated on the window thread; the
// network call (UpdateCipher) runs off it.
func (e *passkeyAutoFillEnv) saveCipher(updated vault.Cipher) (vault.Cipher, error) {
	a := e.a
	var (
		sl       *accountSlot
		sess     *bitwarden.Session
		locked   bool
		stored   vault.Cipher
		localErr error
	)
	a.runOnMain(func() {
		sl = a.activeSlot()
		sess = a.session
		if sl != nil {
			sess = sl.Session
		}
		if sess == nil {
			a.updateSlotVault(sl, func(v vault.Vault) vault.Vault {
				v = v.Put(updated)
				stored = v.ByID(updated.ID)
				return v
			})
			return
		}
		locked = sess.Locked()
	})
	if sess == nil {
		return stored, localErr
	}
	if locked {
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
	a.runOnMain(func() {
		a.updateSlotVault(sl, func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
	})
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
