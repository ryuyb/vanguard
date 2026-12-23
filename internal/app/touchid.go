package app

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"strings"
	"sync"

	"vanguard/internal/biounlock"
	"vanguard/internal/bitwarden"
	"vanguard/locales"
)

const (
	bioModeNone     = ""
	bioModeHardware = "hardware"
	bioModeSession  = "session"
)

// sessionKeyVault holds an in-memory AES-256-GCM sealed copy of the 64-byte
// userKey while the vault is locked in session-only fallback mode (Route B).
// It never touches disk and is wiped whenever the app unlocks, disables Touch
// ID, signs out, or quits.
type sessionKeyVault struct {
	mu             sync.Mutex
	userID         string
	server         string
	encUserKeyHash string
	key            []byte
	nonce          []byte
	ciphertext     []byte
}

func (v *sessionKeyVault) seal(userID, server, encHash string, userKey []byte) error {
	if len(userKey) != 64 {
		return errors.New("invalid user key length")
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		clear(key)
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		clear(key)
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		clear(key)
		return err
	}
	aad := sessionVaultAAD(userID, server, encHash)
	ct := gcm.Seal(nil, nonce, userKey, aad)

	v.mu.Lock()
	v.clearLocked()
	v.userID = userID
	v.server = server
	v.encUserKeyHash = encHash
	v.key = key
	v.nonce = nonce
	v.ciphertext = ct
	v.mu.Unlock()
	return nil
}

func (v *sessionKeyVault) hasMatch(userID, server, encHash string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return len(v.key) == 32 && len(v.ciphertext) > 0 &&
		v.userID == userID && v.server == server && v.encUserKeyHash == encHash
}

func (v *sessionKeyVault) open(userID, server, encHash string) ([]byte, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.key) != 32 || len(v.ciphertext) == 0 {
		return nil, biounlock.ErrInvalidEnrollment
	}
	if v.userID != userID || v.server != server || v.encUserKeyHash != encHash {
		return nil, biounlock.ErrInvalidEnrollment
	}
	block, err := aes.NewCipher(v.key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, v.nonce, v.ciphertext, sessionVaultAAD(userID, server, encHash))
	if err != nil || len(plain) != 64 {
		return nil, biounlock.ErrInvalidEnrollment
	}
	return plain, nil
}

func (v *sessionKeyVault) clear() {
	v.mu.Lock()
	v.clearLocked()
	v.mu.Unlock()
}

func (v *sessionKeyVault) clearLocked() {
	clear(v.key)
	clear(v.nonce)
	clear(v.ciphertext)
	v.userID = ""
	v.server = ""
	v.encUserKeyHash = ""
	v.key = nil
	v.nonce = nil
	v.ciphertext = nil
}

func sessionVaultAAD(userID, server, encHash string) []byte {
	return []byte("vanguard.session.v1|" + userID + "|" + server + "|" + encHash)
}

func touchIDInfo(userID, server string) []byte {
	return []byte("vanguard.touchid.v1|" + userID + "|" + server)
}

func touchIDAAD(userID, server, encHash string) []byte {
	return []byte("v1|" + userID + "|" + server + "|" + encHash)
}

func encUserKeyHash(encryptedUserKey string) string {
	sum := sha256.Sum256([]byte(encryptedUserKey))
	return hex.EncodeToString(sum[:])
}

func touchIDBinding(sess *bitwarden.Session) (userID, server, encHash string) {
	if sess == nil {
		return "", "", ""
	}
	uid := sess.UserID
	if uid == "" {
		uid = strings.ToLower(strings.TrimSpace(sess.Email))
	}
	binding := sess.KeyBindingHash
	if binding == "" {
		binding = encUserKeyHash(sess.EncryptedUserKey)
	}
	return uid, sess.Server(), binding
}

// initBiometrics initializes the native biounlock module if supported on this
// platform and probes Touch ID / Secure Enclave availability.
func (a *app) initBiometrics() {
	if a.bio == nil {
		u, err := biounlock.NewUnlocker()
		if err != nil {
			if !errors.Is(err, errors.ErrUnsupported) {
				log.Printf("initializing biounlock: %v", err)
			}
			a.bioAvailable.Set(false)
			a.bioCanUnlock.Set(false)
			return
		}
		a.bio = u
	}
	a.refreshBiometricStatus()
}

// refreshBiometricStatus probes the OS for current Touch ID and Secure Enclave
// status and recomputes whether biometric unlock is ready for the active session.
func (a *app) refreshBiometricStatus() {
	if a.bio == nil {
		a.bioStatus = biounlock.Status{}
		a.bioAvailable.Set(false)
		a.bioCanUnlock.Set(false)
		return
	}
	st, err := a.bio.Status()
	if err != nil {
		log.Printf("probing biometrics status: %v", err)
		a.bioStatus = biounlock.Status{}
		a.bioAvailable.Set(false)
		a.bioCanUnlock.Set(false)
		return
	}
	a.bioStatus = st
	// Keep the UI visible when Touch ID is merely locked out temporarily so
	// the user sees why it failed instead of the control disappearing.
	avail := st.Available || st.UnavailableCode == "lockout"
	a.bioAvailable.Set(avail)
	a.refreshBiometricState()
}

func (a *app) slotStoreKey(sl *accountSlot) (string, bool) {
	if sl == nil {
		return "", true
	}
	return sl.ID, sl.LegacyRoot
}

func (a *app) slotBioKey(sl *accountSlot) *sessionKeyVault {
	if sl != nil {
		return &sl.BioSessionKey
	}
	return &a.bioSessionKey
}

// refreshBiometricState derives bioMode and bioCanUnlock from current
// preferences, persisted touchid.json, and in-memory session-only key state.
func (a *app) refreshBiometricState() {
	if sl := a.activeSlot(); sl != nil {
		a.refreshSlotBiometricState(sl)
		return
	}
	avail := a.bio != nil && (a.bioStatus.Available || a.bioStatus.UnavailableCode == "lockout")
	if !avail || !a.prefs.TouchIDUnlock || a.session == nil {
		if !a.prefs.TouchIDUnlock {
			a.bioMode = bioModeNone
			a.bioModeSig.Set(bioModeNone)
		}
		a.bioCanUnlock.Set(false)
		return
	}

	userID, server, encHash := touchIDBinding(a.session)
	hasHW := a.bioStatus.HardwareBacked && a.hasMatchingTouchIDEnrollmentFor(nil, userID, server, encHash)
	if hasHW {
		a.bioMode = bioModeHardware
		a.bioModeSig.Set(bioModeHardware)
		a.bioCanUnlock.Set(true)
		return
	}

	if a.bioMode == bioModeSession || !a.bioStatus.HardwareBacked {
		a.bioMode = bioModeSession
		a.bioModeSig.Set(bioModeSession)
		a.bioCanUnlock.Set(a.bioSessionKey.hasMatch(userID, server, encHash))
		return
	}

	// Touch ID preference is on and hardware is available, but no valid
	// enrollment matches this account/key (e.g. key rotated or file deleted).
	a.bioMode = bioModeNone
	a.bioModeSig.Set(bioModeNone)
	a.bioCanUnlock.Set(false)
}

func (a *app) refreshSlotBiometricState(sl *accountSlot) {
	if sl == nil {
		a.refreshBiometricState()
		return
	}
	avail := a.bio != nil && (a.bioStatus.Available || a.bioStatus.UnavailableCode == "lockout")
	syncActive := func() {
		if a.activeSlot() == sl {
			a.bioMode = sl.BioMode
			a.bioModeSig.Set(sl.BioModeSig.Peek())
			a.bioCanUnlock.Set(sl.BioCanUnlock.Peek())
		}
	}
	if !avail || !a.prefs.TouchIDUnlock || sl.Session == nil {
		if !a.prefs.TouchIDUnlock {
			sl.BioMode = bioModeNone
			sl.BioModeSig.Set(bioModeNone)
		}
		sl.BioCanUnlock.Set(false)
		syncActive()
		return
	}

	userID, server, encHash := touchIDBinding(sl.Session)
	hasHW := a.bioStatus.HardwareBacked && a.hasMatchingTouchIDEnrollmentFor(sl, userID, server, encHash)
	if hasHW {
		sl.BioMode = bioModeHardware
		sl.BioModeSig.Set(bioModeHardware)
		sl.BioCanUnlock.Set(true)
		syncActive()
		return
	}

	if sl.BioMode == bioModeSession || !a.bioStatus.HardwareBacked {
		sl.BioMode = bioModeSession
		sl.BioModeSig.Set(bioModeSession)
		sl.BioCanUnlock.Set(sl.BioSessionKey.hasMatch(userID, server, encHash))
		syncActive()
		return
	}

	sl.BioMode = bioModeNone
	sl.BioModeSig.Set(bioModeNone)
	sl.BioCanUnlock.Set(false)
	syncActive()
}

func (a *app) hasMatchingTouchIDEnrollmentFor(sl *accountSlot, userID, server, encHash string) bool {
	if a.store == nil || userID == "" {
		return false
	}
	id, legacy := a.slotStoreKey(sl)
	env, err := a.store.loadTouchIDFor(id, legacy)
	if err != nil {
		return false
	}
	return env.Version == touchIDVersion &&
		env.UserID == userID &&
		env.Server == server &&
		env.EncryptedUserKeyHash == encHash &&
		len(env.SEBlob) > 0 &&
		len(env.EphemeralPublicKey) > 0 &&
		len(env.Salt) > 0 &&
		len(env.Nonce) > 0 &&
		len(env.Ciphertext) > 0 &&
		len(env.Tag) > 0
}

// canBiometricUnlock reports whether the locked vault can currently be
// unlocked via Touch ID.
func (a *app) canBiometricUnlock() bool {
	return a.bioCanUnlock != nil && a.bioCanUnlock.Peek()
}

// cancelBiometricPrompt cancels any in-flight Touch ID system prompt.
func (a *app) cancelBiometricPrompt() {
	if a.bioCancel != nil {
		a.bioCancel()
		a.bioCancel = nil
	}
}

// sealSessionKeyForLock preserves an in-memory sealed copy of userKey before
// DropKeys runs when Touch ID is active in session-only fallback mode.
func (a *app) sealSessionKeyForLock() {
	a.sealSlotSessionKeyForLock(a.activeSlot())
}

func (a *app) sealSlotSessionKeyForLock(sl *accountSlot) {
	sess := a.session
	bioMode := a.bioMode
	if sl != nil {
		sess = sl.Session
		bioMode = sl.BioMode
	}
	if sess == nil || sess.Locked() || !a.prefs.TouchIDUnlock {
		return
	}
	if a.bio == nil {
		return
	}
	if bioMode != bioModeSession && a.bioStatus.HardwareBacked {
		return
	}
	userKey, err := sess.ExportUserKey()
	if err != nil {
		return
	}
	defer clear(userKey)
	userID, server, encHash := touchIDBinding(sess)
	if err := a.slotBioKey(sl).seal(userID, server, encHash, userKey); err != nil {
		log.Printf("sealing session key for Touch ID fallback: %v", err)
	}
}

// onVaultLocked cancels any in-flight Touch ID prompt and refreshes unlock
// readiness after a lock transition. Auto-prompt is not armed here: locking is
// an explicit request to stay locked, so only a cold start prompts Touch ID.
func (a *app) onVaultLocked() {
	a.cancelBiometricPrompt()
	a.bioAutoPromptArmed = false
	a.bioErr.Set("")
	a.refreshBiometricState()
}

// clearBiometricsOnSignOut forgets persisted and in-memory biometric unlock
// material and turns off the preference for the signed-out account.
func (a *app) clearBiometricsOnSignOut() {
	a.clearSlotBiometricsOnSignOut(a.activeSlot(), len(a.slots) <= 1)
}

func (a *app) clearSlotBiometricsOnSignOut(sl *accountSlot, disablePref bool) {
	a.cancelBiometricPrompt()
	a.slotBioKey(sl).clear()
	if a.store != nil {
		id, legacy := a.slotStoreKey(sl)
		_ = a.store.removeTouchIDFor(id, legacy)
	}
	if sl != nil {
		sl.BioMode = bioModeNone
		sl.BioModeSig.Set(bioModeNone)
		sl.BioCanUnlock.Set(false)
	}
	if sl == nil || a.activeSlot() == sl {
		a.bioAutoPromptArmed = false
		a.bioMode = bioModeNone
		a.bioModeSig.Set(bioModeNone)
		a.bioErr.Set("")
		a.bioPrefsErr.Set("")
		a.bioPrefsNotice.Set("")
		a.bioCanUnlock.Set(false)
	}
	if disablePref && a.prefs.TouchIDUnlock {
		a.prefs.TouchIDUnlock = false
		a.prefTouchID.Set(false)
		a.savePreferences()
	}
}

// maybeAutoPromptTouchID triggers Touch ID automatically once after a cold
// start when the main window is visible and Touch ID unlock is ready. Manual
// and automatic locks do not arm it, so the unlock screen stays quiet until
// the user taps the Touch ID button.
func (a *app) maybeAutoPromptTouchID() {
	if !a.bioAutoPromptArmed {
		return
	}
	if a.screen.Peek() != screenVault || !a.locked.Peek() {
		return
	}
	if !a.canBiometricUnlock() || a.unlocking.Peek() {
		return
	}
	if a.win != nil && !a.win.IsVisible() {
		return
	}
	a.bioAutoPromptArmed = false
	a.triggerBiometricUnlock()
}

// triggerBiometricUnlock starts an asynchronous Touch ID unlock using Route A
// (hardware Secure Enclave envelope) or Route B (in-memory session fallback).
func (a *app) triggerBiometricUnlock() {
	sl := a.activeSlot()
	sess := a.session
	if sl != nil {
		sess = sl.Session
	}
	if sess == nil || a.bio == nil || !a.canBiometricUnlock() || a.unlocking.Peek() {
		return
	}
	a.cancelBiometricPrompt()
	ctx, cancel := context.WithCancel(context.Background())
	a.bioCancel = cancel
	a.unlocking.Set(true)
	a.bioErr.Set("")

	mode := a.bioMode
	slotID, slotLegacy := a.slotStoreKey(sl)
	bioKey := a.slotBioKey(sl)
	reason := locales.AuthTouchIDPromptUnlock()
	userID, server, encHash := touchIDBinding(sess)
	info := touchIDInfo(userID, server)
	aad := touchIDAAD(userID, server, encHash)

	go func() {
		var (
			userKey []byte
			err     error
		)
		switch mode {
		case bioModeHardware:
			if a.store == nil {
				err = biounlock.ErrInvalidEnrollment
				break
			}
			var env touchIDEnrollment
			env, err = a.store.loadTouchIDFor(slotID, slotLegacy)
			if err != nil {
				err = biounlock.ErrInvalidEnrollment
				break
			}
			if env.Version != touchIDVersion || env.UserID != userID || env.Server != server || env.EncryptedUserKeyHash != encHash {
				err = biounlock.ErrInvalidEnrollment
				break
			}
			blob := biounlock.Blob{
				SEBlob:             env.SEBlob,
				EphemeralPublicKey: env.EphemeralPublicKey,
				Salt:               env.Salt,
				Nonce:              env.Nonce,
				Ciphertext:         env.Ciphertext,
				Tag:                env.Tag,
			}
			userKey, err = a.bio.Unlock(ctx, blob, info, aad, reason)
		case bioModeSession:
			if err = a.bio.Authenticate(ctx, reason); err == nil {
				userKey, err = bioKey.open(userID, server, encHash)
			}
		default:
			err = biounlock.ErrInvalidEnrollment
		}

		if err != nil {
			a.post(func() {
				a.bioCancel = nil
				a.unlocking.Set(false)
				if a.session != sess || !a.locked.Peek() {
					return
				}
				a.handleBiometricUnlockError(err, mode)
			})
			return
		}

		unlockErr := sess.UnlockWithUserKey(userKey)
		clear(userKey)
		if unlockErr != nil {
			a.post(func() {
				a.bioCancel = nil
				a.unlocking.Set(false)
				if a.session != sess || !a.locked.Peek() {
					return
				}
				a.handleBiometricUnlockError(biounlock.ErrInvalidEnrollment, mode)
			})
			return
		}

		cached, syncedAt, hasCache := a.loadCachedVaultForSlot(sl, sess)
		a.post(func() {
			a.bioCancel = nil
			a.unlocking.Set(false)
			if a.session != sess {
				return
			}
			a.bioErr.Set("")
			bioKey.clear()
			a.finishRemoteUnlock(sess, cached, syncedAt, hasCache)
		})
	}()
}

func (a *app) handleBiometricUnlockError(err error, mode string) {
	switch {
	case errors.Is(err, biounlock.ErrCanceled), errors.Is(err, context.Canceled):
		// User dismissed Touch ID; stay quietly on the master password field.
		return
	case errors.Is(err, biounlock.ErrNotRecognized):
		a.bioErr.Set(locales.AuthTouchIDErrNotRecognized())
	case errors.Is(err, biounlock.ErrBiometryLockout):
		a.bioErr.Set(locales.AuthTouchIDErrLockout())
	case errors.Is(err, biounlock.ErrBiometryChanged):
		sl := a.activeSlot()
		if mode == bioModeHardware && a.store != nil {
			id, legacy := a.slotStoreKey(sl)
			_ = a.store.removeTouchIDFor(id, legacy)
		}
		if sl != nil {
			sl.BioCanUnlock.Set(false)
		}
		a.bioCanUnlock.Set(false)
		a.bioErr.Set(locales.AuthTouchIDErrBiometryChanged())
	case errors.Is(err, biounlock.ErrInvalidEnrollment):
		sl := a.activeSlot()
		if mode == bioModeHardware && a.store != nil {
			id, legacy := a.slotStoreKey(sl)
			_ = a.store.removeTouchIDFor(id, legacy)
		}
		if mode == bioModeSession {
			a.slotBioKey(sl).clear()
		}
		if sl != nil {
			sl.BioCanUnlock.Set(false)
		}
		a.bioCanUnlock.Set(false)
		a.bioErr.Set(locales.AuthTouchIDErrInvalid())
	default:
		a.bioErr.Set(locales.AuthTouchIDErrUnavailable())
	}
}

// setTouchIDPreference enables or disables Touch ID unlock from Preferences.
// Enabling attempts Route A (hardware Secure Enclave enrollment) first and
// automatically degrades to Route B (in-memory session-only) if Secure Enclave
// hardware wrapping is unavailable.
func (a *app) setTouchIDPreference(on bool) {
	a.bioPrefsErr.Set("")
	a.bioPrefsNotice.Set("")

	if !on {
		sl := a.activeSlot()
		a.cancelBiometricPrompt()
		a.slotBioKey(sl).clear()
		if a.store != nil {
			id, legacy := a.slotStoreKey(sl)
			if err := a.store.removeTouchIDFor(id, legacy); err != nil {
				log.Printf("removing touch id enrollment: %v", err)
			}
		}
		a.prefs.TouchIDUnlock = false
		a.prefTouchID.Set(false)
		if sl != nil {
			sl.BioMode = bioModeNone
			sl.BioModeSig.Set(bioModeNone)
			sl.BioCanUnlock.Set(false)
		}
		a.bioMode = bioModeNone
		a.bioModeSig.Set(bioModeNone)
		a.bioCanUnlock.Set(false)
		a.savePreferences()
		return
	}

	if a.bioBusy.Peek() {
		return
	}
	if a.bio == nil {
		a.prefTouchID.Set(false)
		a.bioPrefsErr.Set(locales.AuthTouchIDErrUnavailable())
		return
	}
	sess := a.session
	if sess == nil || a.screen.Peek() != screenVault {
		a.prefTouchID.Set(false)
		a.bioPrefsErr.Set(locales.PrefsTouchIDNeedSignIn())
		return
	}
	if sess.Locked() || a.locked.Peek() {
		a.prefTouchID.Set(false)
		a.bioPrefsErr.Set(locales.PrefsTouchIDNeedUnlock())
		return
	}

	userKey, err := sess.ExportUserKey()
	if err != nil {
		a.prefTouchID.Set(false)
		a.bioPrefsErr.Set(locales.PrefsTouchIDNeedUnlock())
		return
	}

	a.cancelBiometricPrompt()
	ctx, cancel := context.WithCancel(context.Background())
	a.bioCancel = cancel
	a.bioBusy.Set(true)

	sl := a.activeSlot()
	slotID, slotLegacy := a.slotStoreKey(sl)
	userID, server, encHash := touchIDBinding(sess)
	info := touchIDInfo(userID, server)
	aad := touchIDAAD(userID, server, encHash)
	reason := locales.AuthTouchIDPromptEnable()
	tryHardware := a.bioStatus.HardwareBacked && a.store != nil

	go func() {
		defer clear(userKey)

		var (
			mode        string
			blob        biounlock.Blob
			degradedMsg bool
			err         error
		)
		if tryHardware {
			blob, err = a.bio.Enroll(ctx, userKey, info, aad, reason)
			switch {
			case err == nil:
				mode = bioModeHardware
			case errors.Is(err, biounlock.ErrHardwareFailed):
				// Touch ID pre-auth already succeeded; degrade cleanly to Route B.
				err = nil
				mode = bioModeSession
				degradedMsg = true
			}
		} else {
			if err = a.bio.Authenticate(ctx, reason); err == nil {
				mode = bioModeSession
				degradedMsg = true
			}
		}

		if err == nil && mode == bioModeHardware && a.store != nil {
			env := touchIDEnrollment{
				Version:              touchIDVersion,
				UserID:               userID,
				Server:               server,
				EncryptedUserKeyHash: encHash,
				SEBlob:               blob.SEBlob,
				EphemeralPublicKey:   blob.EphemeralPublicKey,
				Salt:                 blob.Salt,
				Nonce:                blob.Nonce,
				Ciphertext:           blob.Ciphertext,
				Tag:                  blob.Tag,
			}
			if saveErr := a.store.saveTouchIDFor(slotID, slotLegacy, env); saveErr != nil {
				log.Printf("saving touch id enrollment: %v", saveErr)
				mode = bioModeSession
				degradedMsg = true
			}
		}

		a.post(func() {
			a.bioCancel = nil
			a.bioBusy.Set(false)
			if a.session != sess {
				a.prefTouchID.Set(false)
				return
			}
			if err != nil {
				a.prefTouchID.Set(false)
				switch {
				case errors.Is(err, biounlock.ErrCanceled), errors.Is(err, context.Canceled):
					// User canceled the prompt; keep UI clean.
				case errors.Is(err, biounlock.ErrNotRecognized):
					a.bioPrefsErr.Set(locales.AuthTouchIDErrNotRecognized())
				case errors.Is(err, biounlock.ErrBiometryLockout):
					a.bioPrefsErr.Set(locales.AuthTouchIDErrLockout())
				default:
					a.bioPrefsErr.Set(locales.AuthTouchIDErrUnavailable())
				}
				return
			}

			a.prefs.TouchIDUnlock = true
			a.prefTouchID.Set(true)
			if sl != nil {
				sl.BioMode = mode
				sl.BioModeSig.Set(mode)
			}
			a.bioMode = mode
			a.bioModeSig.Set(mode)
			if mode == bioModeSession && a.store != nil {
				_ = a.store.removeTouchIDFor(slotID, slotLegacy)
			}
			if degradedMsg {
				a.bioPrefsNotice.Set(locales.PrefsTouchIDFallbackToast())
			}
			a.savePreferences()
			a.refreshBiometricState()
		})
	}()
}
