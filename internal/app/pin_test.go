package app

import (
	"os"
	"strings"
	"testing"
	"time"

	"vanguard/internal/crypto"

	"github.com/egoist/mygo/ui"
)

var fastTestPINKDF = crypto.PINKDFParams{
	Algorithm: "argon2id",
	Time:      1,
	MemoryKiB: 1024,
	Threads:   1,
}

func newTestPINApp(dir string) *app {
	a := newApp()
	a.store = newPersistStore(dir)
	a.pinKDFOverride = fastTestPINKDF
	return a
}

func waitFrame(t *testing.T, tt *ui.Tester, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted()
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for UI condition")
}

// Mode A (default): session-only PIN keeps no PIN-wrapped userKey on disk.
// Locking during the session unlocks with PIN; a cold restart requires the
// master password once, then silently re-hydrates the session PIN so later
// locks unlock with PIN without re-entering settings.
func TestPINSessionModeLockUnlockAndColdStartHydration(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "https://vault.alma-labs.dev"
		email    = "ada@alma-labs.dev"
		password = "correct-horse-battery-staple"
		pin      = "p!n42"
	)
	accessTok, refreshTok := seedPersistedOffline(t, dir, server, email, password, "my hint", true)

	// Launch 1: unlock with master password, enable default session-mode PIN.
	a1 := newTestPINApp(dir)
	if !a1.restorePersisted() {
		t.Fatal("restorePersisted failed")
	}
	a1.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a1.locked.Peek() })

	var enableErr string
	done := false
	a1.enablePIN(pin, true, func(msg string) {
		enableErr = msg
		done = true
	})
	waitUntil(t, func() bool { return done })
	if enableErr != "" {
		t.Fatalf("enablePIN error: %s", enableErr)
	}
	if !a1.prefs.PINUnlock || !a1.prefs.PINRequireMasterOnRestart {
		t.Fatalf("prefs = %+v, want PINUnlock=true PINRequireMasterOnRestart=true", a1.prefs)
	}

	// Verify pin.json permissions and that no PIN-wrapped userKey is on disk.
	info, err := os.Stat(a1.store.pinPath())
	if err != nil {
		t.Fatalf("pin.json missing: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("pin.json mode = %o, want 0600", perm)
	}
	rec, err := a1.store.loadPIN()
	if err != nil {
		t.Fatalf("loadPIN: %v", err)
	}
	if rec.Mode != pinModeSession || rec.Envelope != nil || rec.UserKeyEncryptedPIN == "" {
		t.Fatalf("session pin.json = %+v, want mode=session, envelope=nil, userKeyEncryptedPin non-empty", rec)
	}

	// Lock during the same session and unlock with PIN.
	a1.lock()
	if !a1.locked.Peek() || !a1.session.Locked() {
		t.Fatal("vault should be locked")
	}
	if !a1.canPINUnlock() {
		t.Fatal("expected session PIN to be ready after lock")
	}
	a1.remoteUnlockWithPIN(pin, nil)
	waitUntil(t, func() bool { return !a1.locked.Peek() })
	if got := a1.vault.Peek().Ciphers; len(got) != 1 || got[0].Name != "AWS Console" {
		t.Fatalf("decrypted vault after PIN unlock = %+v", got)
	}
	if a1.session.AccessToken != accessTok || a1.session.RefreshToken != refreshTok {
		t.Fatalf("unsealed tokens = (%q, %q)", a1.session.AccessToken, a1.session.RefreshToken)
	}

	// Launch 2 (cold restart): session PIN cannot unlock until master password unlocks once.
	a2 := newTestPINApp(dir)
	if !a2.restorePersisted() {
		t.Fatal("cold restart restorePersisted failed")
	}
	if !a2.locked.Peek() {
		t.Fatal("cold restart should start locked")
	}
	if a2.canPINUnlock() {
		t.Fatal("session-mode PIN must NOT allow direct cold-start unlock")
	}

	// Master password unlock silently hydrates the in-memory session PIN.
	a2.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a2.locked.Peek() })
	waitUntil(t, func() bool { return a2.canPINUnlock() })

	// Next lock can immediately unlock with the same PIN.
	a2.lock()
	if !a2.canPINUnlock() {
		t.Fatal("hydrated session PIN should be ready on next lock")
	}
	a2.remoteUnlockWithPIN(pin, nil)
	waitUntil(t, func() bool { return !a2.locked.Peek() })
}

// Mode B (persistent): supports cold-start PIN unlock offline and seamless
// switching between persistent and session modes while unlocked.
func TestPINPersistentModeColdStartAndModeSwitching(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "https://vault.alma-labs.dev"
		email    = "ada@alma-labs.dev"
		password = "correct-horse-battery-staple"
		pin      = "密码#9"
	)
	seedPersistedOffline(t, dir, server, email, password, "", true)

	a1 := newTestPINApp(dir)
	a1.restorePersisted()
	a1.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a1.locked.Peek() })

	done := false
	a1.enablePIN(pin, false, func(msg string) {
		if msg != "" {
			t.Errorf("enablePIN persistent failed: %s", msg)
		}
		done = true
	})
	waitUntil(t, func() bool { return done })

	rec, err := a1.store.loadPIN()
	if err != nil {
		t.Fatalf("loadPIN: %v", err)
	}
	if rec.Mode != pinModePersistent || rec.Envelope == nil {
		t.Fatalf("persistent pin.json = %+v", rec)
	}

	// Cold restart unlocks directly with PIN without master password.
	a2 := newTestPINApp(dir)
	a2.restorePersisted()
	if !a2.canPINUnlock() {
		t.Fatal("persistent PIN should allow cold-start unlock")
	}
	a2.remoteUnlockWithPIN(pin, nil)
	waitUntil(t, func() bool { return !a2.locked.Peek() })
	if got := a2.vault.Peek().Ciphers; len(got) != 1 || got[0].Name != "AWS Console" {
		t.Fatalf("decrypted vault after cold-start PIN = %+v", got)
	}

	// Switch Persistent -> Session while unlocked: strips disk envelope, keeps memory working.
	a2.setPINRequireMasterPreference(true)
	rec, err = a2.store.loadPIN()
	if err != nil {
		t.Fatalf("loadPIN after switch to session: %v", err)
	}
	if rec.Mode != pinModeSession || rec.Envelope != nil {
		t.Fatalf("after switch to session: %+v", rec)
	}
	a2.lock()
	if !a2.canPINUnlock() {
		t.Fatal("memory session PIN should still work right after switching mode")
	}
	a2.remoteUnlockWithPIN(pin, nil)
	waitUntil(t, func() bool { return !a2.locked.Peek() })

	// Switch Session -> Persistent while unlocked: restores disk envelope for cold start.
	a2.setPINRequireMasterPreference(false)
	waitUntil(t, func() bool { return !a2.pinBusy.Peek() && !a2.prefs.PINRequireMasterOnRestart })

	a3 := newTestPINApp(dir)
	a3.restorePersisted()
	if !a3.canPINUnlock() {
		t.Fatal("after switching back to persistent, cold start should allow PIN")
	}
	a3.remoteUnlockWithPIN(pin, nil)
	waitUntil(t, func() bool { return !a3.locked.Peek() })
}

// 5 consecutive wrong PIN attempts destroy PIN credentials and fall back to
// master password unlock (without signing out). In persistent mode the counter
// survives app restarts so restarting cannot reset the attempt limit.
func TestPINMaxAttemptsLockoutPersistsAcrossRestartAndFallsBack(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "https://vault.alma-labs.dev"
		email    = "ada@alma-labs.dev"
		password = "correct-horse-battery-staple"
		pin      = "9876ab"
	)
	seedPersistedOffline(t, dir, server, email, password, "", true)

	a1 := newTestPINApp(dir)
	a1.restorePersisted()
	a1.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a1.locked.Peek() })

	done := false
	a1.enablePIN(pin, false, func(string) { done = true })
	waitUntil(t, func() bool { return done })
	a1.lock()

	// 2 wrong attempts before restart.
	for i := range 2 {
		var errMsg string
		a1.remoteUnlockWithPIN("wrong", func(msg string) { errMsg = msg })
		waitUntil(t, func() bool { return !a1.unlocking.Peek() })
		if errMsg == "" {
			t.Fatalf("attempt %d: expected wrong PIN message", i+1)
		}
	}

	// Cold restart: remaining attempts must be 3, not reset to 5.
	a2 := newTestPINApp(dir)
	a2.restorePersisted()
	if !a2.canPINUnlock() {
		t.Fatal("should still allow remaining 3 attempts after restart")
	}

	for i := range 2 {
		var errMsg string
		a2.remoteUnlockWithPIN("wrong", func(msg string) { errMsg = msg })
		waitUntil(t, func() bool { return !a2.unlocking.Peek() })
		if errMsg == "" {
			t.Fatalf("post-restart attempt %d: expected wrong PIN message", i+1)
		}
		if !a2.canPINUnlock() {
			t.Fatalf("locked out too early on total attempt %d", i+3)
		}
	}

	// 5th total wrong attempt triggers lockout, destroys pin.json, disables PIN.
	a2.remoteUnlockWithPIN("wrong", nil)
	waitUntil(t, func() bool { return !a2.unlocking.Peek() })
	if a2.canPINUnlock() || a2.prefs.PINUnlock {
		t.Fatalf("expected PIN disabled after 5 failures: canUnlock=%v pref=%v", a2.canPINUnlock(), a2.prefs.PINUnlock)
	}
	if a2.pinErr.Peek() == "" {
		t.Fatal("expected lockout notice in pinErr")
	}
	if _, err := os.Stat(a2.store.pinPath()); !os.IsNotExist(err) {
		t.Fatalf("pin.json should be deleted on lockout, err=%v", err)
	}

	// Account remains signed in and unlocks cleanly with master password.
	if a2.screen.Peek() != screenVault || !a2.locked.Peek() {
		t.Fatalf("expected locked vault screen, got screen=%v locked=%v", a2.screen.Peek(), a2.locked.Peek())
	}
	a2.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a2.locked.Peek() })
}

// Server key rotation (EncryptedUserKey change) invalidates persisted PIN, and
// signing out removes pin.json and disables PIN preferences.
func TestPINKeyRotationAndSignOutCleanup(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "https://vault.alma-labs.dev"
		email    = "ada@alma-labs.dev"
		password = "correct-horse-battery-staple"
	)
	seedPersistedOffline(t, dir, server, email, password, "", true)

	a := newTestPINApp(dir)
	a.restorePersisted()
	a.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a.locked.Peek() })

	done := false
	a.enablePIN("abcd", false, func(string) { done = true })
	waitUntil(t, func() bool { return done })

	// Simulate key rotation by mutating EncryptedUserKeyHash in pin.json.
	rec, err := a.store.loadPIN()
	if err != nil {
		t.Fatal(err)
	}
	rec.EncryptedUserKeyHash = "rotated-hash"
	if err := a.store.savePIN(rec); err != nil {
		t.Fatal(err)
	}
	a.lock()
	if a.canPINUnlock() {
		t.Fatal("rotated key must invalidate PIN unlock")
	}
	if _, err := os.Stat(a.store.pinPath()); !os.IsNotExist(err) {
		t.Fatalf("stale pin.json should be removed, err=%v", err)
	}

	// Re-enable PIN, then sign out and confirm complete cleanup.
	a.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a.locked.Peek() })
	done = false
	a.enablePIN("abcd", true, func(string) { done = true })
	waitUntil(t, func() bool { return done })

	a.signOut()
	if a.prefs.PINUnlock || a.canPINUnlock() {
		t.Fatal("signOut must disable PIN unlock")
	}
	if _, err := os.Stat(a.store.pinPath()); !os.IsNotExist(err) {
		t.Fatalf("pin.json should be deleted on signOut, err=%v", err)
	}
}

// Coexistence with Touch ID: unlocking via Touch ID after a cold restart
// silently hydrates session-mode PIN and resets failed attempts.
func TestPINTouchIDCoexistence(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "https://vault.alma-labs.dev"
		email    = "ada@alma-labs.dev"
		password = "correct-horse-battery-staple"
		pin      = "k9!m"
	)
	seedPersistedOffline(t, dir, server, email, password, "", true)
	fake := newFakeBiounlock(true)

	a1 := newTestPINApp(dir)
	a1.bio = fake
	a1.restorePersisted()
	a1.initBiometrics()
	a1.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a1.locked.Peek() })

	a1.setTouchIDPreference(true)
	waitUntil(t, func() bool { return !a1.bioBusy.Peek() && a1.prefs.TouchIDUnlock })

	done := false
	a1.enablePIN(pin, true, func(string) { done = true })
	waitUntil(t, func() bool { return done })

	// Cold restart: unlock via Touch ID, which should hydrate session PIN.
	a2 := newTestPINApp(dir)
	a2.bio = fake
	a2.restorePersisted()
	a2.initBiometrics()
	if a2.canPINUnlock() || !a2.canBiometricUnlock() {
		t.Fatalf("cold restart state: pin=%v bio=%v, want false/true", a2.canPINUnlock(), a2.canBiometricUnlock())
	}
	a2.triggerBiometricUnlock()
	waitUntil(t, func() bool { return !a2.locked.Peek() })
	waitUntil(t, func() bool { return a2.canPINUnlock() })

	a2.lock()
	a2.remoteUnlockWithPIN(pin, nil)
	waitUntil(t, func() bool { return !a2.locked.Peek() })
}

// Headless UI test: configure PIN from Preferences -> Security (even without
// Touch ID available), switch between PIN and Master Password on the lock
// screen, verify validation, unlock with PIN, and confirm zero untracked reads.
func TestPINPreferencesAndLockScreenUI(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "https://vault.alma-labs.dev"
		email    = "ada@alma-labs.dev"
		password = "correct-horse-battery-staple"
		pin      = "ab!9"
	)
	seedPersistedOffline(t, dir, server, email, password, "secret hint", true)

	a := newTestPINApp(dir)
	a.restorePersisted()
	a.bioAvailable.Set(false) // simulate Windows/Linux or Mac without Touch ID

	// 1. Preferences -> Security while locked shows PIN switch and blocks enabling.
	pt := ui.NewTester(a.prefsView, 720, 560)
	pt.Frame()
	if err := pt.Click("Security"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("Unlock with PIN") {
		t.Fatalf("Security tab missing PIN toggle without Touch ID: %q", pt.Texts())
	}
	if err := pt.Click("Unlock with PIN"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("Unlock your vault with your master password before configuring PIN unlock.") {
		t.Fatalf("expected locked guard error: %q", pt.Texts())
	}

	// Unlock vault, then toggle Unlock with PIN to open setup dialog.
	a.remoteUnlock(password, nil)
	waitUntil(t, func() bool { return !a.locked.Peek() })

	if err := pt.Click("Unlock with PIN"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("Set up PIN unlock") {
		t.Fatalf("PIN setup dialog did not open: %q", pt.Texts())
	}

	// Too short PIN is rejected inline.
	pt.Type("123")
	if err := pt.Click("Save PIN"); err != nil {
		t.Fatal(err)
	}
	pt.Frame()
	if !pt.HasText("Use at least 4 characters.") {
		t.Fatalf("missing short PIN validation error: %q", pt.Texts())
	}

	// Enter matching 4-char non-numeric PIN and save.
	if err := pt.Click("PIN"); err != nil {
		t.Fatal(err)
	}
	pt.Key(ui.Cmd, ui.KeyA)
	pt.Type(pin)
	if err := pt.Click("Confirm PIN"); err != nil {
		t.Fatal(err)
	}
	pt.Type(pin)
	if err := pt.Click("Save PIN"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool { return !a.pinBusy.Peek() && a.prefs.PINUnlock })
	pt.Frame()
	if !pt.HasText("Require master password on restart") || !pt.HasText("Change PIN") {
		t.Fatalf("expected PIN sub-options after enabling: %q", pt.Texts())
	}
	if u := pt.Untracked(); len(u) > 0 {
		t.Errorf("prefsView untracked reads: %v", u)
	}
	if se := pt.StaticEffects(); len(se) > 0 {
		t.Errorf("prefsView static effects: %v", se)
	}

	// 2. Lock the vault and test the lock screen UI.
	a.lock()
	vt := ui.NewTester(a.view, 1080, 680)
	vt.Frame()
	if !vt.HasText("PIN") || !vt.HasText("Use master password") {
		t.Fatalf("lock screen did not default to PIN mode: %q", vt.Texts())
	}
	if vt.HasText("Master password hint: secret hint") {
		t.Fatalf("master password hint should stay hidden in PIN mode: %q", vt.Texts())
	}

	// Switch to Chinese to verify localized PIN UI strings.
	vt.SetLocale("en")
	vt.SetLocale("zh-Hans")
	if !vt.HasText("使用主密码解锁") {
		t.Fatalf("Chinese lock screen missing switch link: %q", vt.Texts())
	}
	vt.SetLocale("en")

	// Wrong PIN displays remaining attempts.
	vt.Type("wrong")
	if err := vt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, vt, func() bool { return !a.unlocking.Peek() })
	if !strings.Contains(strings.Join(vt.Texts(), "\n"), "4 attempts remaining") {
		t.Fatalf("expected remaining attempts error: %q", vt.Texts())
	}

	// Switch to Master Password and back to PIN.
	if err := vt.Click("Use master password"); err != nil {
		t.Fatal(err)
	}
	vt.Frame()
	if !vt.HasText("Use PIN") || !vt.HasText("Master password hint: secret hint") {
		t.Fatalf("expected master password mode with hint: %q", vt.Texts())
	}
	if err := vt.Click("Use PIN"); err != nil {
		t.Fatal(err)
	}
	vt.Frame()

	// Unlock with correct PIN.
	vt.Type(pin)
	if err := vt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	waitFrame(t, vt, func() bool { return !a.locked.Peek() })
	if !vt.HasText("All items") {
		t.Fatalf("vault did not open after PIN unlock: %q", vt.Texts())
	}
	if u := vt.Untracked(); len(u) > 0 {
		t.Errorf("view untracked reads: %v", u)
	}
	if se := vt.StaticEffects(); len(se) > 0 {
		t.Errorf("view static effects: %v", se)
	}
}
