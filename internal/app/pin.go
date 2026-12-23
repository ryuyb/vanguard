package app

import (
	"log"
	"sync"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/locales"
)

const (
	pinModeNone       = ""
	pinModeSession    = "session"
	pinModePersistent = "persistent"
	maxPINAttempts    = 5
)

// pinSessionVault holds an in-memory Argon2id + AES-256-GCM PIN envelope
// wrapping the 64-byte userKey for session-mode PIN unlock. It never stores
// plaintext PIN or plaintext userKey.
type pinSessionVault struct {
	mu             sync.Mutex
	userID         string
	server         string
	encUserKeyHash string
	envelope       crypto.PINEnvelope
	failedAttempts int
	valid          bool
}

func clonePINEnvelope(env crypto.PINEnvelope) crypto.PINEnvelope {
	cp := crypto.PINEnvelope{KDF: env.KDF}
	if len(env.Salt) > 0 {
		cp.Salt = append([]byte(nil), env.Salt...)
	}
	if len(env.Nonce) > 0 {
		cp.Nonce = append([]byte(nil), env.Nonce...)
	}
	if len(env.Ciphertext) > 0 {
		cp.Ciphertext = append([]byte(nil), env.Ciphertext...)
	}
	return cp
}

func (v *pinSessionVault) set(userID, server, encHash string, env crypto.PINEnvelope) {
	cp := clonePINEnvelope(env)
	v.mu.Lock()
	v.clearLocked()
	v.userID = userID
	v.server = server
	v.encUserKeyHash = encHash
	v.envelope = cp
	v.failedAttempts = 0
	v.valid = true
	v.mu.Unlock()
}

func (v *pinSessionVault) hasMatch(userID, server, encHash string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.valid && v.failedAttempts < maxPINAttempts &&
		v.userID == userID && v.server == server && v.encUserKeyHash == encHash
}

func (v *pinSessionVault) snapshot(userID, server, encHash string) (crypto.PINEnvelope, bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.valid || v.failedAttempts >= maxPINAttempts ||
		v.userID != userID || v.server != server || v.encUserKeyHash != encHash {
		return crypto.PINEnvelope{}, false
	}
	return clonePINEnvelope(v.envelope), true
}

func (v *pinSessionVault) recordFailure(userID, server, encHash string) (remaining int, lockedOut bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.valid || v.userID != userID || v.server != server || v.encUserKeyHash != encHash {
		return 0, true
	}
	v.failedAttempts++
	if v.failedAttempts >= maxPINAttempts {
		v.clearLocked()
		return 0, true
	}
	return maxPINAttempts - v.failedAttempts, false
}

func (v *pinSessionVault) resetFailures() {
	v.mu.Lock()
	v.failedAttempts = 0
	v.mu.Unlock()
}

func (v *pinSessionVault) clear() {
	v.mu.Lock()
	v.clearLocked()
	v.mu.Unlock()
}

func (v *pinSessionVault) clearLocked() {
	clear(v.envelope.Salt)
	clear(v.envelope.Nonce)
	clear(v.envelope.Ciphertext)
	v.userID = ""
	v.server = ""
	v.encUserKeyHash = ""
	v.envelope = crypto.PINEnvelope{}
	v.failedAttempts = 0
	v.valid = false
}

func pinAAD(userID, server, encHash string) []byte {
	return []byte("vanguard.pin.v1|" + userID + "|" + server + "|" + encHash)
}

func pinBinding(sess *bitwarden.Session) (userID, server, encHash string) {
	return touchIDBinding(sess)
}

func (a *app) pinKDFParams() crypto.PINKDFParams {
	if a.pinKDFOverride.Algorithm != "" {
		return a.pinKDFOverride
	}
	return crypto.DefaultPINKDF
}

func (a *app) bumpPINGen() uint64 {
	return a.pinGen.Add(1)
}

func (a *app) hasMatchingPINEnvelope(env pinEnrollment, userID, server, encHash string) bool {
	return env.Version == pinVersion &&
		userID != "" &&
		env.UserID == userID &&
		env.Server == server &&
		env.EncryptedUserKeyHash == encHash
}

// canPINUnlock reports whether the locked vault can currently be unlocked with
// a PIN.
func (a *app) canPINUnlock() bool {
	return a.pinCanUnlock != nil && a.pinCanUnlock.Peek()
}

func (a *app) slotPINKey(sl *accountSlot) *pinSessionVault {
	if sl != nil {
		return &sl.PINSessionKey
	}
	return &a.pinSessionKey
}

// refreshPINState derives pinMode and pinCanUnlock from preferences, persisted
// pin.json, and the in-memory session PIN envelope.
func (a *app) refreshPINState() {
	if sl := a.activeSlot(); sl != nil {
		a.refreshSlotPINState(sl)
		return
	}
	if !a.prefs.PINUnlock || a.session == nil {
		if !a.prefs.PINUnlock {
			a.pinMode = pinModeNone
			a.pinModeSig.Set(pinModeNone)
		}
		a.pinCanUnlock.Set(false)
		return
	}

	userID, server, encHash := pinBinding(a.session)
	if a.store != nil {
		env, err := a.store.loadPIN()
		if err == nil {
			if !a.hasMatchingPINEnvelope(env, userID, server, encHash) {
				// Account changed or server rotated EncryptedUserKey; drop stale PIN.
				_ = a.store.removePIN()
				a.pinSessionKey.clear()
				a.pinMode = pinModeNone
				a.pinModeSig.Set(pinModeNone)
				a.pinCanUnlock.Set(false)
				return
			}
			switch env.Mode {
			case pinModePersistent:
				a.pinMode = pinModePersistent
				a.pinModeSig.Set(pinModePersistent)
				if a.prefs.PINRequireMasterOnRestart {
					a.prefs.PINRequireMasterOnRestart = false
					a.prefPINRequireMaster.Set(false)
				}
				ready := env.Envelope != nil && env.FailedAttempts < maxPINAttempts
				a.pinCanUnlock.Set(ready)
				return
			case pinModeSession:
				a.pinMode = pinModeSession
				a.pinModeSig.Set(pinModeSession)
				if !a.prefs.PINRequireMasterOnRestart {
					a.prefs.PINRequireMasterOnRestart = true
					a.prefPINRequireMaster.Set(true)
				}
				a.pinCanUnlock.Set(a.pinSessionKey.hasMatch(userID, server, encHash))
				return
			}
		}
	}

	if a.pinSessionKey.hasMatch(userID, server, encHash) {
		a.pinMode = pinModeSession
		a.pinModeSig.Set(pinModeSession)
		a.pinCanUnlock.Set(true)
		return
	}

	a.pinMode = pinModeNone
	a.pinModeSig.Set(pinModeNone)
	a.pinCanUnlock.Set(false)
}

func (a *app) refreshSlotPINState(sl *accountSlot) {
	if sl == nil {
		a.refreshPINState()
		return
	}
	syncActive := func() {
		if a.activeSlot() == sl {
			a.pinMode = sl.PINMode
			a.pinModeSig.Set(sl.PINModeSig.Peek())
			a.pinCanUnlock.Set(sl.PINCanUnlock.Peek())
		}
	}
	if !a.prefs.PINUnlock || sl.Session == nil {
		if !a.prefs.PINUnlock {
			sl.PINMode = pinModeNone
			sl.PINModeSig.Set(pinModeNone)
		}
		sl.PINCanUnlock.Set(false)
		syncActive()
		return
	}

	userID, server, encHash := pinBinding(sl.Session)
	if a.store != nil {
		env, err := a.store.loadPINFor(sl.ID, sl.LegacyRoot)
		if err == nil {
			if !a.hasMatchingPINEnvelope(env, userID, server, encHash) {
				_ = a.store.removePINFor(sl.ID, sl.LegacyRoot)
				sl.PINSessionKey.clear()
				sl.PINMode = pinModeNone
				sl.PINModeSig.Set(pinModeNone)
				sl.PINCanUnlock.Set(false)
				syncActive()
				return
			}
			switch env.Mode {
			case pinModePersistent:
				sl.PINMode = pinModePersistent
				sl.PINModeSig.Set(pinModePersistent)
				if a.activeSlot() == sl && a.prefs.PINRequireMasterOnRestart {
					a.prefs.PINRequireMasterOnRestart = false
					a.prefPINRequireMaster.Set(false)
				}
				ready := env.Envelope != nil && env.FailedAttempts < maxPINAttempts
				sl.PINCanUnlock.Set(ready)
				syncActive()
				return
			case pinModeSession:
				sl.PINMode = pinModeSession
				sl.PINModeSig.Set(pinModeSession)
				if a.activeSlot() == sl && !a.prefs.PINRequireMasterOnRestart {
					a.prefs.PINRequireMasterOnRestart = true
					a.prefPINRequireMaster.Set(true)
				}
				sl.PINCanUnlock.Set(sl.PINSessionKey.hasMatch(userID, server, encHash))
				syncActive()
				return
			}
		}
	}

	if sl.PINSessionKey.hasMatch(userID, server, encHash) {
		sl.PINMode = pinModeSession
		sl.PINModeSig.Set(pinModeSession)
		sl.PINCanUnlock.Set(true)
		syncActive()
		return
	}

	sl.PINMode = pinModeNone
	sl.PINModeSig.Set(pinModeNone)
	sl.PINCanUnlock.Set(false)
	syncActive()
}

// openPINDialog opens the PIN setup or change dialog after validating that a
// signed-in, unlocked server session is active. Returns false if blocked.
func (a *app) openPINDialog(changing bool) bool {
	a.pinPrefsErr.Set("")
	if a.pinBusy.Peek() {
		return false
	}
	sess := a.session
	if sess == nil || a.screen.Peek() != screenVault {
		a.pinPrefsErr.Set(locales.PrefsPINNeedSignIn())
		return false
	}
	if sess.Locked() || a.locked.Peek() {
		a.pinPrefsErr.Set(locales.PrefsPINNeedUnlock())
		return false
	}
	a.pinDialogChanging.Set(changing)
	a.pinDialogOpen.Set(true)
	return true
}

func (a *app) closePINDialog() {
	if a.pinDialogOpen != nil {
		a.pinDialogOpen.Set(false)
	}
}

// enablePIN wraps the current session's userKey with pin (Argon2id + AES-GCM)
// and persists pin.json in either session mode (default, requires master
// password on restart) or persistent mode (allows cold-start PIN unlock).
func (a *app) enablePIN(pin string, requireMasterOnRestart bool, onDone func(errMsg string)) {
	finish := func(msg string) {
		if onDone != nil {
			onDone(msg)
		}
	}
	a.pinPrefsErr.Set("")
	if a.pinBusy.Peek() {
		return
	}
	if !crypto.ValidatePIN(pin) {
		finish(locales.PrefsPINErrTooShort())
		return
	}
	sess := a.session
	if sess == nil || a.screen.Peek() != screenVault {
		finish(locales.PrefsPINNeedSignIn())
		return
	}
	if sess.Locked() || a.locked.Peek() {
		finish(locales.PrefsPINNeedUnlock())
		return
	}
	userKey, err := sess.ExportUserKey()
	if err != nil {
		finish(locales.PrefsPINNeedUnlock())
		return
	}

	sl := a.activeSlot()
	slotID, slotLegacy := a.slotStoreKey(sl)
	pinKey := a.slotPINKey(sl)
	gen := a.bumpPINGen()
	a.pinBusy.Set(true)
	userID, server, encHash := pinBinding(sess)
	aad := pinAAD(userID, server, encHash)
	kdf := a.pinKDFParams()
	pinBytes := []byte(pin)
	store := a.store

	go func() {
		defer clear(pinBytes)
		defer clear(userKey)

		env, err := crypto.SealUserKeyWithPIN(pinBytes, userKey, aad, kdf)
		if err != nil {
			a.post(func() {
				a.pinBusy.Set(false)
				finish(locales.PrefsPINErrSaveFailed())
			})
			return
		}
		encPin, err := crypto.EncryptPINWithUserKey(pinBytes, userKey)
		if err != nil {
			a.post(func() {
				a.pinBusy.Set(false)
				finish(locales.PrefsPINErrSaveFailed())
			})
			return
		}

		mode := pinModeSession
		if !requireMasterOnRestart {
			mode = pinModePersistent
		}

		if store != nil {
			rec := pinEnrollment{
				Version:              pinVersion,
				Mode:                 mode,
				UserID:               userID,
				Server:               server,
				EncryptedUserKeyHash: encHash,
				UserKeyEncryptedPIN:  encPin,
				FailedAttempts:       0,
			}
			if mode == pinModePersistent {
				cp := clonePINEnvelope(env)
				rec.Envelope = &cp
			}
			if err := store.savePINFor(slotID, slotLegacy, rec); err != nil {
				log.Printf("saving pin enrollment: %v", err)
				a.post(func() {
					a.pinBusy.Set(false)
					finish(locales.PrefsPINErrSaveFailed())
				})
				return
			}
		} else if mode == pinModePersistent {
			// Without disk storage, keep in-memory session mode.
			mode = pinModeSession
			requireMasterOnRestart = true
		}

		a.post(func() {
			a.pinBusy.Set(false)
			if a.session != sess || a.pinGen.Load() != gen {
				return
			}
			if mode == pinModeSession {
				pinKey.set(userID, server, encHash, env)
			} else {
				pinKey.clear()
			}
			a.prefs.PINUnlock = true
			a.prefs.PINRequireMasterOnRestart = requireMasterOnRestart
			a.prefPINUnlock.Set(true)
			a.prefPINRequireMaster.Set(requireMasterOnRestart)
			if sl != nil {
				sl.PINMode = mode
				sl.PINModeSig.Set(mode)
			}
			a.pinMode = mode
			a.pinModeSig.Set(mode)
			a.pinErr.Set("")
			a.pinPrefsErr.Set("")
			a.savePreferences()
			a.refreshPINState()
			finish("")
		})
	}()
}

// disablePIN destroys all in-memory and on-disk PIN unlock material and turns
// off PIN unlock in preferences.
func (a *app) disablePIN() {
	a.disableSlotPIN(a.activeSlot(), true)
}

func (a *app) disableSlotPIN(sl *accountSlot, disablePref bool) {
	a.bumpPINGen()
	a.slotPINKey(sl).clear()
	if a.store != nil {
		id, legacy := a.slotStoreKey(sl)
		if err := a.store.removePINFor(id, legacy); err != nil {
			log.Printf("removing pin enrollment: %v", err)
		}
	}
	if sl != nil {
		sl.PINMode = pinModeNone
		sl.PINModeSig.Set(pinModeNone)
		sl.PINCanUnlock.Set(false)
	}
	if sl == nil || a.activeSlot() == sl {
		a.pinMode = pinModeNone
		a.pinModeSig.Set(pinModeNone)
		a.pinErr.Set("")
		a.pinPrefsErr.Set("")
		a.pinCanUnlock.Set(false)
		a.closePINDialog()
	}
	if disablePref && a.prefs.PINUnlock {
		a.prefs.PINUnlock = false
		a.prefs.PINRequireMasterOnRestart = true
		a.prefPINUnlock.Set(false)
		a.prefPINRequireMaster.Set(true)
		a.savePreferences()
	}
}

// setPINRequireMasterPreference switches an already-enabled PIN between
// session-only mode (requireMaster = true) and persistent cold-start mode
// (requireMaster = false) without forcing the user to re-type their PIN.
func (a *app) setPINRequireMasterPreference(requireMaster bool) {
	a.pinPrefsErr.Set("")
	if !a.prefs.PINUnlock || a.pinBusy.Peek() {
		a.prefPINRequireMaster.Set(a.prefs.PINRequireMasterOnRestart)
		return
	}
	sess := a.session
	if sess == nil || a.screen.Peek() != screenVault {
		a.prefPINRequireMaster.Set(a.prefs.PINRequireMasterOnRestart)
		a.pinPrefsErr.Set(locales.PrefsPINNeedSignIn())
		return
	}
	if sess.Locked() || a.locked.Peek() {
		a.prefPINRequireMaster.Set(a.prefs.PINRequireMasterOnRestart)
		a.pinPrefsErr.Set(locales.PrefsPINNeedUnlock())
		return
	}
	if a.store == nil {
		a.prefPINRequireMaster.Set(true)
		return
	}

	sl := a.activeSlot()
	slotID, slotLegacy := a.slotStoreKey(sl)
	pinKey := a.slotPINKey(sl)
	userID, server, encHash := pinBinding(sess)
	rec, err := a.store.loadPINFor(slotID, slotLegacy)
	if err != nil || !a.hasMatchingPINEnvelope(rec, userID, server, encHash) {
		a.disablePIN()
		a.pinPrefsErr.Set(locales.AuthPINErrInvalid())
		return
	}

	if requireMaster {
		// Persistent -> Session: move envelope into memory and strip it from disk.
		if rec.Mode == pinModePersistent && rec.Envelope != nil {
			env := clonePINEnvelope(*rec.Envelope)
			rec.Mode = pinModeSession
			rec.Envelope = nil
			rec.FailedAttempts = 0
			if err := a.store.savePINFor(slotID, slotLegacy, rec); err != nil {
				log.Printf("switching pin to session mode: %v", err)
				a.prefPINRequireMaster.Set(a.prefs.PINRequireMasterOnRestart)
				a.pinPrefsErr.Set(locales.PrefsPINErrSaveFailed())
				return
			}
			pinKey.set(userID, server, encHash, env)
		}
		a.prefs.PINRequireMasterOnRestart = true
		a.prefPINRequireMaster.Set(true)
		a.savePreferences()
		a.refreshPINState()
		return
	}

	// Session -> Persistent: prefer existing in-memory envelope; otherwise
	// re-derive from userKeyEncryptedPin off the UI thread.
	if env, ok := pinKey.snapshot(userID, server, encHash); ok {
		rec.Mode = pinModePersistent
		cp := clonePINEnvelope(env)
		rec.Envelope = &cp
		rec.FailedAttempts = 0
		if err := a.store.savePINFor(slotID, slotLegacy, rec); err != nil {
			log.Printf("switching pin to persistent mode: %v", err)
			a.prefPINRequireMaster.Set(a.prefs.PINRequireMasterOnRestart)
			a.pinPrefsErr.Set(locales.PrefsPINErrSaveFailed())
			return
		}
		pinKey.clear()
		a.prefs.PINRequireMasterOnRestart = false
		a.prefPINRequireMaster.Set(false)
		a.savePreferences()
		a.refreshPINState()
		return
	}

	if rec.UserKeyEncryptedPIN == "" {
		a.prefPINRequireMaster.Set(a.prefs.PINRequireMasterOnRestart)
		a.pinPrefsErr.Set(locales.AuthPINErrInvalid())
		return
	}
	userKey, err := sess.ExportUserKey()
	if err != nil {
		a.prefPINRequireMaster.Set(a.prefs.PINRequireMasterOnRestart)
		a.pinPrefsErr.Set(locales.PrefsPINNeedUnlock())
		return
	}

	gen := a.bumpPINGen()
	a.pinBusy.Set(true)
	aad := pinAAD(userID, server, encHash)
	kdf := a.pinKDFParams()
	store := a.store

	go func() {
		defer clear(userKey)
		pinBytes, err := crypto.DecryptPINWithUserKey(rec.UserKeyEncryptedPIN, userKey)
		if err != nil {
			a.post(func() {
				a.pinBusy.Set(false)
				a.prefPINRequireMaster.Set(a.prefs.PINRequireMasterOnRestart)
				a.pinPrefsErr.Set(locales.AuthPINErrInvalid())
			})
			return
		}
		defer clear(pinBytes)

		env, err := crypto.SealUserKeyWithPIN(pinBytes, userKey, aad, kdf)
		if err != nil {
			a.post(func() {
				a.pinBusy.Set(false)
				a.prefPINRequireMaster.Set(a.prefs.PINRequireMasterOnRestart)
				a.pinPrefsErr.Set(locales.PrefsPINErrSaveFailed())
			})
			return
		}
		rec.Mode = pinModePersistent
		cp := clonePINEnvelope(env)
		rec.Envelope = &cp
		rec.FailedAttempts = 0
		if err := store.savePINFor(slotID, slotLegacy, rec); err != nil {
			log.Printf("saving persistent pin envelope: %v", err)
			a.post(func() {
				a.pinBusy.Set(false)
				a.prefPINRequireMaster.Set(a.prefs.PINRequireMasterOnRestart)
				a.pinPrefsErr.Set(locales.PrefsPINErrSaveFailed())
			})
			return
		}
		a.post(func() {
			a.pinBusy.Set(false)
			if a.session != sess || a.pinGen.Load() != gen {
				return
			}
			pinKey.clear()
			a.prefs.PINRequireMasterOnRestart = false
			a.prefPINRequireMaster.Set(false)
			a.savePreferences()
			a.refreshPINState()
		})
	}()
}

// hydrateSessionPIN runs after a successful unlock (master password, Touch ID,
// or PIN): it resets failed attempt counters and, in session mode after a cold
// restart, silently rebuilds the in-memory PIN envelope from
// userKeyEncryptedPin so subsequent locks during this run can unlock with PIN.
func (a *app) hydrateSessionPIN(sess *bitwarden.Session) {
	a.hydrateSessionPINForSlot(a.slotForSession(sess), sess)
}

func (a *app) hydrateSessionPINForSlot(sl *accountSlot, sess *bitwarden.Session) {
	if !a.prefs.PINUnlock || sess == nil || sess.Locked() || a.store == nil {
		a.refreshSlotPINState(sl)
		return
	}
	slotID, slotLegacy := a.slotStoreKey(sl)
	pinKey := a.slotPINKey(sl)
	userID, server, encHash := pinBinding(sess)
	rec, err := a.store.loadPINFor(slotID, slotLegacy)
	if err != nil {
		a.refreshSlotPINState(sl)
		return
	}
	if !a.hasMatchingPINEnvelope(rec, userID, server, encHash) {
		a.disableSlotPIN(sl, len(a.slots) <= 1)
		return
	}

	if rec.Mode == pinModePersistent {
		if rec.FailedAttempts > 0 {
			rec.FailedAttempts = 0
			_ = a.store.savePINFor(slotID, slotLegacy, rec)
		}
		a.refreshSlotPINState(sl)
		return
	}

	if rec.Mode != pinModeSession {
		a.refreshSlotPINState(sl)
		return
	}

	pinKey.resetFailures()
	if pinKey.hasMatch(userID, server, encHash) || rec.UserKeyEncryptedPIN == "" {
		a.refreshSlotPINState(sl)
		return
	}

	userKey, err := sess.ExportUserKey()
	if err != nil {
		a.refreshSlotPINState(sl)
		return
	}
	gen := a.pinGen.Load()
	aad := pinAAD(userID, server, encHash)
	kdf := a.pinKDFParams()

	go func() {
		defer clear(userKey)
		pinBytes, err := crypto.DecryptPINWithUserKey(rec.UserKeyEncryptedPIN, userKey)
		if err != nil {
			log.Printf("decrypting session PIN for hydration: %v", err)
			return
		}
		defer clear(pinBytes)

		env, err := crypto.SealUserKeyWithPIN(pinBytes, userKey, aad, kdf)
		if err != nil {
			log.Printf("hydrating session PIN envelope: %v", err)
			return
		}
		a.post(func() {
			if a.pinGen.Load() != gen || !a.prefs.PINUnlock {
				return
			}
			if sl != nil && sl.Session != sess {
				return
			}
			if sl == nil && a.session != sess {
				return
			}
			pinKey.set(userID, server, encHash, env)
			a.refreshSlotPINState(sl)
		})
	}()
}

// remoteUnlockWithPIN unlocks the server session off the UI thread using the
// configured PIN envelope, enforces the 5-attempt lockout limit, and decrypts
// the local offline vault cache.
func (a *app) remoteUnlockWithPIN(pin string, onErr func(string)) {
	sl := a.activeSlot()
	sess := a.session
	if sl != nil {
		sess = sl.Session
	}
	if sess == nil || !a.canPINUnlock() || a.unlocking.Peek() {
		return
	}
	a.cancelBiometricPrompt()
	a.bioErr.Set("")
	a.pinErr.Set("")
	a.unlocking.Set(true)

	mode := a.pinMode
	slotID, slotLegacy := a.slotStoreKey(sl)
	pinKey := a.slotPINKey(sl)
	bioKey := a.slotBioKey(sl)
	gen := a.pinGen.Load()
	userID, server, encHash := pinBinding(sess)
	aad := pinAAD(userID, server, encHash)
	pinBytes := []byte(pin)
	store := a.store

	go func() {
		defer clear(pinBytes)

		var (
			env     crypto.PINEnvelope
			envOK   bool
			persRec pinEnrollment
		)
		switch mode {
		case pinModeSession:
			env, envOK = pinKey.snapshot(userID, server, encHash)
		case pinModePersistent:
			if store != nil {
				if rec, err := store.loadPINFor(slotID, slotLegacy); err == nil &&
					a.hasMatchingPINEnvelope(rec, userID, server, encHash) &&
					rec.Mode == pinModePersistent &&
					rec.Envelope != nil &&
					rec.FailedAttempts < maxPINAttempts {
					persRec = rec
					env = clonePINEnvelope(*rec.Envelope)
					envOK = true
				}
			}
		}

		if !envOK {
			a.post(func() {
				a.unlocking.Set(false)
				if a.session != sess || !a.locked.Peek() {
					return
				}
				a.disablePIN()
				a.pinErr.Set(locales.AuthPINErrInvalid())
			})
			return
		}

		userKey, err := crypto.OpenUserKeyWithPIN(pinBytes, env, aad)
		if err != nil {
			var (
				remaining int
				lockedOut bool
			)
			if mode == pinModeSession {
				remaining, lockedOut = pinKey.recordFailure(userID, server, encHash)
			} else {
				persRec.FailedAttempts++
				if persRec.FailedAttempts >= maxPINAttempts {
					lockedOut = true
					if store != nil {
						_ = store.removePINFor(slotID, slotLegacy)
					}
				} else {
					remaining = maxPINAttempts - persRec.FailedAttempts
					if store != nil {
						_ = store.savePINFor(slotID, slotLegacy, persRec)
					}
				}
			}

			a.post(func() {
				a.unlocking.Set(false)
				if a.session != sess || !a.locked.Peek() || a.pinGen.Load() != gen {
					return
				}
				if lockedOut {
					a.disablePIN()
					a.pinErr.Set(locales.AuthPINErrLockedOut())
					return
				}
				if onErr != nil {
					onErr(locales.AuthPINErrWrong(remaining))
				}
			})
			return
		}

		unlockErr := sess.UnlockWithUserKey(userKey)
		clear(userKey)
		if unlockErr != nil {
			a.post(func() {
				a.unlocking.Set(false)
				if a.session != sess || !a.locked.Peek() {
					return
				}
				a.disablePIN()
				a.pinErr.Set(locales.AuthPINErrInvalid())
			})
			return
		}

		if mode == pinModeSession {
			pinKey.resetFailures()
		} else if persRec.FailedAttempts > 0 && store != nil {
			persRec.FailedAttempts = 0
			_ = store.savePINFor(slotID, slotLegacy, persRec)
		}

		cached, syncedAt, hasCache := a.loadCachedVaultForSlot(sl, sess)
		a.post(func() {
			a.unlocking.Set(false)
			if a.session != sess {
				return
			}
			a.pinErr.Set("")
			a.bioErr.Set("")
			bioKey.clear()
			a.finishRemoteUnlock(sess, cached, syncedAt, hasCache)
		})
	}()
}

// clearPINOnSignOut forgets persisted and in-memory PIN unlock material and
// resets PIN preferences for the signed-out account.
func (a *app) clearPINOnSignOut() {
	a.disableSlotPIN(a.activeSlot(), len(a.slots) <= 1)
}

func (a *app) clearSlotPINOnSignOut(sl *accountSlot, disablePref bool) {
	a.disableSlotPIN(sl, disablePref)
}

// onVaultLockedPIN clears transient lock-screen PIN errors and refreshes PIN
// unlock availability when transitioning into the locked state.
func (a *app) onVaultLockedPIN() {
	a.pinErr.Set("")
	a.refreshPINState()
}
