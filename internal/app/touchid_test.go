package app

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"os"
	"sync"
	"testing"

	"vanguard/internal/biounlock"
	"vanguard/internal/vault"
)

// fakeBiounlock is an in-memory biounlock.Unlocker for deterministic tests of
// Route A (hardware envelope), Route B (session-only fallback), and error paths.
type fakeBiounlock struct {
	mu          sync.Mutex
	status      biounlock.Status
	enrollErr   error
	unlockErr   error
	authErr     error
	enrollCalls int
	unlockCalls int
	authCalls   int
	seKey       []byte // simulates hardware-bound SE key
}

func newFakeBiounlock(hwBacked bool) *fakeBiounlock {
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	return &fakeBiounlock{
		status: biounlock.Status{
			Available:      true,
			HardwareBacked: hwBacked,
			BiometryKind:   "touchid",
		},
		seKey: k,
	}
}

func (f *fakeBiounlock) Status() (biounlock.Status, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.status, nil
}

func (f *fakeBiounlock) Enroll(_ context.Context, userKey, info, aad []byte, _ string) (biounlock.Blob, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enrollCalls++
	if f.enrollErr != nil {
		return biounlock.Blob{}, f.enrollErr
	}
	block, err := aes.NewCipher(f.seKey)
	if err != nil {
		return biounlock.Blob{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return biounlock.Blob{}, err
	}
	nonce := make([]byte, gcm.NonceSize())
	_, _ = rand.Read(nonce)
	full := gcm.Seal(nil, nonce, userKey, append(append([]byte{}, info...), aad...))
	ct := full[:len(full)-16]
	tag := full[len(full)-16:]
	return biounlock.Blob{
		SEBlob:             []byte("fake-se-handle"),
		EphemeralPublicKey: []byte("fake-eph-pub"),
		Salt:               []byte("fake-salt-32-bytes-placeholder!!"),
		Nonce:              nonce,
		Ciphertext:         ct,
		Tag:                tag,
	}, nil
}

func (f *fakeBiounlock) Unlock(_ context.Context, blob biounlock.Blob, info, aad []byte, _ string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.unlockCalls++
	if f.unlockErr != nil {
		return nil, f.unlockErr
	}
	block, err := aes.NewCipher(f.seKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	combined := append(append([]byte{}, blob.Ciphertext...), blob.Tag...)
	plain, err := gcm.Open(nil, blob.Nonce, combined, append(append([]byte{}, info...), aad...))
	if err != nil {
		return nil, biounlock.ErrInvalidEnrollment
	}
	return plain, nil
}

func (f *fakeBiounlock) Authenticate(_ context.Context, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.authCalls++
	return f.authErr
}

func (f *fakeBiounlock) counts() (enroll, unlock, auth int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.enrollCalls, f.unlockCalls, f.authCalls
}

// Route A: enroll while unlocked, persist touchid.json (0600), simulate a cold
// restart into a fresh app instance, and unlock completely offline via Touch ID.
func TestTouchIDRouteAColdStartUnlock(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "https://vault.alma-labs.dev"
		email    = "ada@alma-labs.dev"
		password = "correct-horse-battery-staple"
	)
	accessTok, refreshTok := seedPersistedOffline(t, dir, server, email, password, "hint", true)

	fake := newFakeBiounlock(true)

	// Launch 1: unlock with master password, then enable Touch ID in Preferences.
	a1 := newApp()
	a1.store = newPersistStore(dir)
	a1.bio = fake
	if !a1.restorePersisted() {
		t.Fatal("restorePersisted failed")
	}
	a1.initBiometrics()
	if !a1.bioAvailable.Peek() {
		t.Fatal("expected biometrics available")
	}
	if a1.canBiometricUnlock() {
		t.Fatal("Touch ID should not be ready before enrollment")
	}

	a1.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a1.locked.Peek() })

	a1.setTouchIDPreference(true)
	waitUntil(t, func() bool { return !a1.bioBusy.Peek() && a1.prefs.TouchIDUnlock })

	if a1.bioMode != bioModeHardware {
		t.Fatalf("bioMode = %q, want %q", a1.bioMode, bioModeHardware)
	}
	info, err := os.Stat(a1.store.touchIDPath())
	if err != nil {
		t.Fatalf("touchid.json missing: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("touchid.json mode = %o, want 0600", perm)
	}

	// Launch 2 (cold restart): new app instance loads persisted state + touchid.json.
	a2 := newApp()
	a2.store = newPersistStore(dir)
	a2.bio = fake
	if !a2.restorePersisted() {
		t.Fatal("second restorePersisted failed")
	}
	a2.initBiometrics()

	if !a2.locked.Peek() {
		t.Fatal("cold restart should start locked")
	}
	if !a2.canBiometricUnlock() {
		t.Fatal("cold restart should allow Route A Touch ID unlock")
	}

	// Auto-prompt triggers Touch ID once and unlocks the offline vault cache.
	a2.maybeAutoPromptTouchID()
	waitUntil(t, func() bool { return !a2.locked.Peek() })

	if got := a2.vault.Peek().Ciphers; len(got) != 1 || got[0].Name != "AWS Console" {
		t.Fatalf("decrypted vault after Touch ID = %+v, want AWS Console", got)
	}
	if a2.session.AccessToken != accessTok || a2.session.RefreshToken != refreshTok {
		t.Fatalf("unsealed tokens = (%q, %q), want (%q, %q)", a2.session.AccessToken, a2.session.RefreshToken, accessTok, refreshTok)
	}
}

// Manual locks never auto-prompt Touch ID: the unlock screen offers the button
// but stays quiet until the user clicks it.
func TestTouchIDManualLockDoesNotAutoPrompt(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "https://vault.alma-labs.dev"
		email    = "ada@alma-labs.dev"
		password = "correct-horse-battery-staple"
	)
	seedPersistedOffline(t, dir, server, email, password, "", true)
	fake := newFakeBiounlock(true)

	a := newApp()
	a.store = newPersistStore(dir)
	a.bio = fake
	a.restorePersisted()
	a.initBiometrics()
	a.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a.locked.Peek() })

	a.setTouchIDPreference(true)
	waitUntil(t, func() bool { return !a.bioBusy.Peek() && a.prefs.TouchIDUnlock })

	a.lock()
	if !a.canBiometricUnlock() {
		t.Fatal("expected Touch ID ready after lock")
	}
	if a.bioAutoPromptArmed {
		t.Fatal("manual lock must not arm Touch ID auto-prompt")
	}
	a.maybeAutoPromptTouchID()
	if a.unlocking.Peek() {
		t.Fatal("manual lock auto-prompted Touch ID")
	}
	if _, u, _ := fake.counts(); u != 0 {
		t.Fatalf("manual lock auto-prompted Touch ID: unlockCalls = %d, want 0", u)
	}

	// The Touch ID button still works when the user chooses it.
	a.triggerBiometricUnlock()
	waitUntil(t, func() bool { return !a.locked.Peek() })
	if _, u, _ := fake.counts(); u != 1 {
		t.Fatalf("unlockCalls = %d, want 1", u)
	}

	// Auto-lock (lockAll) does not auto-prompt either.
	a.lockAll()
	if a.bioAutoPromptArmed {
		t.Fatal("lockAll must not arm Touch ID auto-prompt")
	}
	a.maybeAutoPromptTouchID()
	if a.unlocking.Peek() {
		t.Fatal("lockAll auto-prompted Touch ID")
	}
	if _, u, _ := fake.counts(); u != 1 {
		t.Fatalf("lockAll auto-prompted Touch ID: unlockCalls = %d, want 1", u)
	}
}

// Locking an inactive account must not arm or trigger Touch ID auto-prompt.
func TestTouchIDLockInactiveSlotDisarmsAutoPrompt(t *testing.T) {
	a := newApp()
	a.bio = newFakeBiounlock(true)
	sl1 := a.registerSlot(account{Name: "Personal", Email: "p@example.com", Server: "https://vault.example.com"}, nil, vault.Vault{}, false)
	sl2 := a.registerSlot(account{Name: "Work", Email: "w@example.com", Server: "https://vault.example.com"}, nil, vault.Vault{}, false)
	a.screen.Set(screenVault)
	a.locked.Set(false)
	a.switchAccount(sl1.ID)
	a.bioAutoPromptArmed = true

	a.lockSlot(sl2)
	if a.bioAutoPromptArmed {
		t.Fatal("locking an inactive slot must disarm Touch ID auto-prompt")
	}
	a.maybeAutoPromptTouchID()
	if a.unlocking.Peek() {
		t.Fatal("locking an inactive slot auto-prompted Touch ID")
	}
}

// Signing in and projecting a cleared slot also clear any stale auto-prompt arm.
func TestTouchIDSignInAndProjectSlotDisarmAutoPrompt(t *testing.T) {
	a := newApp()
	a.online = false
	a.bio = newFakeBiounlock(true)
	a.bioAutoPromptArmed = true

	a.signIn("Ada", "ada@example.com", "pw", "", "https://vault.example.com")
	if a.bioAutoPromptArmed {
		t.Fatal("signIn must disarm Touch ID auto-prompt")
	}

	a.bioAutoPromptArmed = true
	a.projectSlot(nil)
	if a.bioAutoPromptArmed {
		t.Fatal("projectSlot(nil) must disarm Touch ID auto-prompt")
	}
}

// Cold-start auto-prompt fires at most once; canceling stays quietly on the
// password screen until the user taps the Touch ID button.
func TestTouchIDColdStartAutoPromptOnceAndCancel(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "https://vault.alma-labs.dev"
		email    = "ada@alma-labs.dev"
		password = "correct-horse-battery-staple"
	)
	seedPersistedOffline(t, dir, server, email, password, "", true)
	fake := newFakeBiounlock(true)

	// Enroll in a first instance so the second one cold-starts with Touch ID ready.
	a1 := newApp()
	a1.store = newPersistStore(dir)
	a1.bio = fake
	a1.restorePersisted()
	a1.initBiometrics()
	a1.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a1.locked.Peek() })
	a1.setTouchIDPreference(true)
	waitUntil(t, func() bool { return !a1.bioBusy.Peek() && a1.prefs.TouchIDUnlock })

	a2 := newApp()
	a2.store = newPersistStore(dir)
	a2.bio = fake
	a2.restorePersisted()
	a2.initBiometrics()
	if !a2.locked.Peek() || !a2.canBiometricUnlock() {
		t.Fatal("cold start should be locked with Touch ID ready")
	}

	// Simulate the user canceling the cold-start Touch ID prompt.
	fake.unlockErr = biounlock.ErrCanceled
	a2.maybeAutoPromptTouchID()
	waitUntil(t, func() bool { return !a2.unlocking.Peek() })
	if !a2.locked.Peek() {
		t.Fatal("vault should remain locked after cancel")
	}
	if a2.bioErr.Peek() != "" {
		t.Fatalf("cancel should stay quiet, got bioErr = %q", a2.bioErr.Peek())
	}
	if _, u1, _ := fake.counts(); u1 != 1 {
		t.Fatalf("cold-start unlockCalls = %d, want 1", u1)
	}

	// Calling maybeAutoPromptTouchID again must not re-prompt.
	if a2.bioAutoPromptArmed {
		t.Fatal("cold-start auto-prompt should consume the arm")
	}
	a2.maybeAutoPromptTouchID()
	if a2.unlocking.Peek() {
		t.Fatal("second auto-prompt fired")
	}
	if _, u2, _ := fake.counts(); u2 != 1 {
		t.Fatalf("second auto-prompt fired: unlockCalls = %d, want 1", u2)
	}

	// Manual trigger still works and succeeds once the user accepts.
	fake.unlockErr = nil
	a2.triggerBiometricUnlock()
	waitUntil(t, func() bool { return !a2.locked.Peek() })
	if _, u3, _ := fake.counts(); u3 != 2 {
		t.Fatalf("unlockCalls = %d, want 2", u3)
	}

	// Locking afterwards must not auto-prompt again.
	a2.lock()
	if a2.bioAutoPromptArmed {
		t.Fatal("lock after cold start must not re-arm auto-prompt")
	}
	a2.maybeAutoPromptTouchID()
	if a2.unlocking.Peek() {
		t.Fatal("lock after cold start auto-prompted")
	}
	if _, u4, _ := fake.counts(); u4 != 2 {
		t.Fatalf("lock after cold start auto-prompted: unlockCalls = %d, want 2", u4)
	}
}

// Fingerprint set changes invalidate the SE enrollment, remove stale
// touchid.json, hide the Touch ID button, and surface an actionable message.
func TestTouchIDBiometryChangedClearsEnrollment(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "https://vault.alma-labs.dev"
		email    = "ada@alma-labs.dev"
		password = "correct-horse-battery-staple"
	)
	seedPersistedOffline(t, dir, server, email, password, "", true)
	fake := newFakeBiounlock(true)

	a := newApp()
	a.store = newPersistStore(dir)
	a.bio = fake
	a.restorePersisted()
	a.initBiometrics()
	a.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a.locked.Peek() })

	a.setTouchIDPreference(true)
	waitUntil(t, func() bool { return !a.bioBusy.Peek() && a.prefs.TouchIDUnlock })

	a.lock()
	fake.unlockErr = biounlock.ErrBiometryChanged
	a.triggerBiometricUnlock()
	waitUntil(t, func() bool { return !a.unlocking.Peek() })

	if !a.locked.Peek() {
		t.Fatal("vault should stay locked after biometry change")
	}
	if a.canBiometricUnlock() {
		t.Fatal("stale Touch ID button should be hidden after biometry change")
	}
	if a.bioErr.Peek() == "" {
		t.Fatal("expected user-facing error message after biometry change")
	}
	if _, err := os.Stat(a.store.touchIDPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("touchid.json should be removed, stat err = %v", err)
	}
}

// Route B automatic fallback: when Secure Enclave returns ErrHardwareFailed,
// Vanguard falls back to in-memory session-only mode, keeps Touch ID working
// while running, and requires the master password after a cold restart.
func TestTouchIDRouteBAutomaticFallback(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "https://vault.alma-labs.dev"
		email    = "ada@alma-labs.dev"
		password = "correct-horse-battery-staple"
	)
	seedPersistedOffline(t, dir, server, email, password, "", true)

	fake := newFakeBiounlock(true)
	fake.enrollErr = biounlock.ErrHardwareFailed

	a := newApp()
	a.store = newPersistStore(dir)
	a.bio = fake
	a.restorePersisted()
	a.initBiometrics()
	a.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a.locked.Peek() })

	a.setTouchIDPreference(true)
	waitUntil(t, func() bool { return !a.bioBusy.Peek() && a.prefs.TouchIDUnlock })

	if a.bioMode != bioModeSession || a.bioModeSig.Peek() != bioModeSession {
		t.Fatalf("bioMode = (%q, %q), want session", a.bioMode, a.bioModeSig.Peek())
	}
	if _, err := os.Stat(a.store.touchIDPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Route B must not write touchid.json, stat err = %v", err)
	}

	// Lock seals userKey into memory; Touch ID unlocks via Authenticate.
	a.lock()
	if !a.canBiometricUnlock() {
		t.Fatal("Route B should be ready after in-process lock")
	}
	a.triggerBiometricUnlock()
	waitUntil(t, func() bool { return !a.locked.Peek() })
	_, _, authCalls := fake.counts()
	if authCalls != 1 {
		t.Fatalf("authCalls = %d, want 1", authCalls)
	}

	// Simulate app restart: Route B memory is gone, so cold start needs password.
	a2 := newApp()
	a2.store = newPersistStore(dir)
	a2.bio = newFakeBiounlock(false)
	a2.restorePersisted()
	a2.initBiometrics()
	if a2.canBiometricUnlock() {
		t.Fatal("Route B must require master password on cold restart")
	}
	if a2.bioMode != bioModeSession {
		t.Fatalf("cold restart on non-SE machine should show session mode, got %q", a2.bioMode)
	}
}

// Signing out removes touchid.json, wipes any session-only key, and turns off
// the Touch ID preference.
func TestTouchIDSignOutClearsState(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "https://vault.alma-labs.dev"
		email    = "ada@alma-labs.dev"
		password = "correct-horse-battery-staple"
	)
	seedPersistedOffline(t, dir, server, email, password, "", true)
	fake := newFakeBiounlock(true)

	a := newApp()
	a.store = newPersistStore(dir)
	a.bio = fake
	a.restorePersisted()
	a.initBiometrics()
	a.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a.locked.Peek() })

	a.setTouchIDPreference(true)
	waitUntil(t, func() bool { return !a.bioBusy.Peek() && a.prefs.TouchIDUnlock })

	a.signOut()
	if a.prefs.TouchIDUnlock || a.prefTouchID.Peek() {
		t.Fatal("signOut should turn off Touch ID preference")
	}
	if a.canBiometricUnlock() {
		t.Fatal("signOut should disable biometric unlock")
	}
	if _, err := os.Stat(a.store.touchIDPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("signOut should remove touchid.json, stat err = %v", err)
	}
}

func TestSessionKeyVaultSealOpenAndClear(t *testing.T) {
	var v sessionKeyVault
	orig := bytes.Repeat([]byte{0x5a}, 64)
	if err := v.seal("u1", "https://s", "h1", orig); err != nil {
		t.Fatalf("seal: %v", err)
	}
	if !v.hasMatch("u1", "https://s", "h1") {
		t.Fatal("expected hasMatch true")
	}
	if v.hasMatch("u2", "https://s", "h1") {
		t.Fatal("expected hasMatch false for different user")
	}
	got, err := v.open("u1", "https://s", "h1")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if !bytes.Equal(got, orig) {
		t.Fatal("opened key mismatch")
	}
	if _, err := v.open("u1", "https://s", "wrong-hash"); err == nil {
		t.Fatal("open should reject mismatched AAD binding")
	}
	v.clear()
	if v.hasMatch("u1", "https://s", "h1") {
		t.Fatal("clear should wipe sealed key")
	}
}
