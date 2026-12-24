package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

func makeRemoteSlotForTimeoutTest(t *testing.T, dir, server, userID, email, name, password, cipherID, cipherName string) *bitwarden.Session {
	t.Helper()
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		t.Fatal(err)
	}
	se, sm := crypto.StretchMasterKey(mk)
	uk, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := crypto.EncryptBytes(uk, se, sm)
	if err != nil {
		t.Fatal(err)
	}
	sess := bitwarden.RestoreSession(bitwarden.RestoreParams{
		Server:           server,
		DeviceID:         "dev-timeout-1",
		Endpoints:        bitwarden.Endpoints{API: server + "/api", Identity: server + "/identity", Notifications: server + "/notifications"},
		Email:            email,
		UserID:           userID,
		Name:             name,
		KDF:              kdf,
		EncryptedUserKey: wrapped,
	})
	if err := sess.UnlockWith(password); err != nil {
		t.Fatal(err)
	}
	sess.AccessToken = "access-tok-" + userID
	sess.RefreshToken = "refresh-tok-" + userID
	sess.API.SetTokens(sess.AccessToken, sess.RefreshToken)
	sealed, err := sess.SealTokens()
	if err != nil {
		t.Fatal(err)
	}
	sess.EncryptedTokens = sealed

	encName, err := sess.Enc(cipherName)
	if err != nil {
		t.Fatal(err)
	}
	snap := bitwarden.VaultSnapshot{
		Version:  2,
		UserID:   userID,
		SyncedAt: time.Now().UTC(),
		Ciphers:  []bitwarden.WireCipher{{ID: cipherID, Type: int(vault.TypeLogin), Name: encName}},
	}
	if _, err := sess.DecodeSnapshot(snap); err != nil {
		t.Fatal(err)
	}
	_ = dir
	return sess
}

// Default timeout action is Lock, Preferences Security UI switches between Lock
// and Log out cleanly without untracked reads, and the selection persists across
// restarts and sign-outs.
func TestTimeoutActionPreferencesUIAndPersistence(t *testing.T) {
	dir := t.TempDir()
	a := openVault()
	a.store = newPersistStore(dir)

	if a.prefs.AutoLockAction != TimeoutActionLock {
		t.Fatalf("default AutoLockAction = %q, want %q", a.prefs.AutoLockAction, TimeoutActionLock)
	}

	tt := ui.NewTester(a.prefsView, 720, 520)
	tt.Frame()
	if err := tt.Click("Security"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Timeout action") || !tt.HasText("Lock") || !tt.HasText("Log out") {
		t.Fatalf("Security tab missing timeout action controls: %q", tt.Texts())
	}

	if err := tt.Click("Log out"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.prefs.AutoLockAction != TimeoutActionLogout {
		t.Fatalf("AutoLockAction after click = %q, want %q", a.prefs.AutoLockAction, TimeoutActionLogout)
	}
	if !tt.HasText("Your account on the server is never deleted.") {
		t.Fatalf("missing logout timeout note: %q", tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked UI reads: %v", u)
	}

	// Choice persists across restart.
	a2 := newApp()
	a2.store = newPersistStore(dir)
	a2.restorePersisted()
	if a2.prefs.AutoLockAction != TimeoutActionLogout || a2.prefTimeoutAction.Peek() != TimeoutActionLogout {
		t.Fatalf("restored AutoLockAction = %q / sig=%q, want logout", a2.prefs.AutoLockAction, a2.prefTimeoutAction.Peek())
	}
}

// When timeout action is Log out, inactivity/screen-lock/sleep clears in-memory
// keys, OAuth tokens, PIN/biometric wrappers, and sensitive caches, returns to
// login while preserving non-secret re-login info, and never calls server
// account deletion.
func TestTimeoutActionLogoutSecurityCleanupAndNoServerDelete(t *testing.T) {
	var serverDeleteHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			serverDeleteHits.Add(1)
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	dir := t.TempDir()
	const (
		email    = "ada@example.com"
		password = "correct-horse-battery"
	)
	sess := makeRemoteSlotForTimeoutTest(t, dir, srv.URL, "uid-1", email, "Ada", password, "c-1", "Secret Item")

	a := newApp()
	a.online = true
	a.store = newPersistStore(dir)
	a.server = srv.URL
	a.rememberEmail = true
	a.savedEmail = email
	a.deviceID = "dev-timeout-1"
	a.pinKDFOverride = fastTestPINKDF

	v, err := sess.DecodeSnapshot(sess.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	sl := a.registerSlot(account{Name: "Ada", Email: email, Server: srv.URL}, sess, v, false)
	a.screen.Set(screenVault)
	a.locked.Set(false)
	a.persistSlotSession(sl)

	// Enroll PIN, Touch ID, generator history, recent items, and icon cache.
	if err := a.store.saveTouchIDFor(sl.ID, sl.LegacyRoot, touchIDEnrollment{
		Version:              touchIDVersion,
		UserID:               "uid-1",
		Server:               srv.URL,
		EncryptedUserKeyHash: encUserKeyHash(sess.EncryptedUserKey),
		SEBlob:               []byte("blob"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.store.savePINFor(sl.ID, sl.LegacyRoot, pinEnrollment{
		Version:              pinVersion,
		Mode:                 pinModePersistent,
		UserID:               "uid-1",
		Server:               srv.URL,
		EncryptedUserKeyHash: encUserKeyHash(sess.EncryptedUserKey),
	}); err != nil {
		t.Fatal(err)
	}
	uk, err := sess.ExportUserKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := sl.BioSessionKey.seal("uid-1", srv.URL, encUserKeyHash(sess.EncryptedUserKey), uk); err != nil {
		t.Fatal(err)
	}
	clear(uk)
	sl.PINSessionKey.set("uid-1", srv.URL, encUserKeyHash(sess.EncryptedUserKey), crypto.PINEnvelope{Salt: []byte{1}})
	if err := a.store.writeGeneratorHistoryFor(sl.ID, sl.LegacyRoot, []byte(`{"version":1}`)); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "recent-apps.json"), []byte(`["c-1"]`), 0o600)
	_ = os.MkdirAll(filepath.Join(dir, "icon-cache"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "icon-cache", "abc.png"), []byte("png"), 0o600)

	// Configure timeout = 5m and action = Log out.
	a.setAutoLockPreference(5)
	a.setTimeoutActionPreference(TimeoutActionLogout)

	// Below threshold does nothing.
	a.checkIdleLock(4 * time.Minute)
	drainPosted()
	if a.screen.Peek() != screenVault || len(a.slots) != 1 {
		t.Fatal("timed out before idle threshold")
	}

	// At threshold: logs out cleanly and wipes secrets & caches.
	a.checkIdleLock(5 * time.Minute)
	drainPosted()

	if a.screen.Peek() != screenLogin {
		t.Fatalf("screen = %v, want screenLogin", a.screen.Peek())
	}
	if len(a.slots) != 0 || a.session != nil {
		t.Fatalf("session not cleared: slots=%d session=%v", len(a.slots), a.session)
	}
	if !sess.Locked() || sess.HasTokens() || sess.SealedTokens() != "" {
		t.Fatalf("session secrets still in memory: locked=%v hasTokens=%v sealed=%q",
			sess.Locked(), sess.HasTokens(), sess.SealedTokens())
	}
	if sl.BioSessionKey.hasMatch("uid-1", srv.URL, encUserKeyHash(sess.EncryptedUserKey)) {
		t.Fatal("in-memory biometric envelope was not cleared")
	}
	if sl.PINSessionKey.hasMatch("uid-1", srv.URL, encUserKeyHash(sess.EncryptedUserKey)) {
		t.Fatal("in-memory PIN envelope was not cleared")
	}
	for _, rel := range []string{"vault-cache.json", "touchid.json", "pin.json", "generator-history.json", "recent-apps.json", "icon-cache"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); !os.IsNotExist(err) {
			t.Errorf("%s still exists after timeout logout: %v", rel, err)
		}
	}
	if serverDeleteHits.Load() != 0 {
		t.Fatalf("timeout logout sent %d DELETE requests to server, want 0", serverDeleteHits.Load())
	}

	// Non-secret re-login info and preferences are preserved across restart.
	a2 := newApp()
	a2.online = true
	a2.store = newPersistStore(dir)
	if a2.restorePersisted() {
		t.Fatal("restorePersisted should return false after timeout logout")
	}
	if a2.screen.Peek() != screenLogin {
		t.Fatalf("restart screen = %v, want screenLogin", a2.screen.Peek())
	}
	if a2.server != srv.URL || a2.savedEmail != email || !a2.rememberEmail || a2.deviceID != "dev-timeout-1" {
		t.Fatalf("preserved login info = server:%q email:%q remember:%v dev:%q",
			a2.server, a2.savedEmail, a2.rememberEmail, a2.deviceID)
	}
	if a2.prefs.AutoLockAction != TimeoutActionLogout {
		t.Fatalf("restored AutoLockAction = %q, want logout", a2.prefs.AutoLockAction)
	}
}

// Single-account timeout isolation in multi-account mode: timing out one
// account (whether Lock or Log out) must not affect other accounts' sessions,
// unlocked state, vault data, PIN/Touch ID, or persisted caches.
func TestTimeoutActionMultiAccountIsolationAndPerAccountRestart(t *testing.T) {
	dir := t.TempDir()
	sess1 := makeRemoteSlotForTimeoutTest(t, dir, "http://127.0.0.1:1", "uid-1", "personal@example.com", "Personal", "pass-one", "cid-1", "Personal Secret")
	sess2 := makeRemoteSlotForTimeoutTest(t, dir, "http://127.0.0.1:2", "uid-2", "work@acme.dev", "Work", "pass-two", "cid-2", "Work Secret")

	v1, err := sess1.DecodeSnapshot(sess1.Snapshot())
	if err != nil {
		t.Fatal(err)
	}
	v2, err := sess2.DecodeSnapshot(sess2.Snapshot())
	if err != nil {
		t.Fatal(err)
	}

	a := newApp()
	a.online = true
	a.store = newPersistStore(dir)
	sl1 := a.registerSlot(account{Name: "Personal", Email: "personal@example.com", Server: "http://127.0.0.1:1"}, sess1, v1, false)
	a.persistSlotSession(sl1)
	sl2 := a.registerSlot(account{Name: "Work", Email: "work@acme.dev", Server: "http://127.0.0.1:2"}, sess2, v2, false)
	a.persistSlotSession(sl2)
	a.screen.Set(screenVault)
	a.locked.Set(false)

	// Configure Personal = Lock, Work = Log out, and verify persistence across restart.
	a.setSlotTimeoutAction(sl1, TimeoutActionLock)
	a.setSlotTimeoutAction(sl2, TimeoutActionLogout)

	aRestart := newApp()
	aRestart.online = true
	aRestart.store = newPersistStore(dir)
	if !aRestart.restorePersisted() {
		t.Fatal("restorePersisted failed")
	}
	if len(aRestart.slots) != 2 {
		t.Fatalf("restored slots = %d, want 2", len(aRestart.slots))
	}
	if aRestart.slotTimeoutAction(aRestart.slots[0]) != TimeoutActionLock ||
		aRestart.slotTimeoutAction(aRestart.slots[1]) != TimeoutActionLogout {
		t.Fatalf("restored per-account timeout actions = (%q, %q), want (lock, logout)",
			aRestart.slotTimeoutAction(aRestart.slots[0]), aRestart.slotTimeoutAction(aRestart.slots[1]))
	}

	// Unlock both accounts on aRestart and add PIN files for each.
	if !aRestart.unlockSlot(aRestart.slots[0], "pass-one") || !aRestart.unlockSlot(aRestart.slots[1], "pass-two") {
		t.Fatal("failed to unlock restored accounts")
	}
	aRestart.switchAccount(aRestart.slots[0].ID)
	rSl1 := aRestart.slots[0]
	rSl2 := aRestart.slots[1]
	rSess2 := rSl2.Session
	_ = aRestart.store.savePINFor(rSl1.ID, rSl1.LegacyRoot, pinEnrollment{Version: pinVersion, Mode: pinModePersistent, UserID: "uid-1"})
	_ = aRestart.store.savePINFor(rSl2.ID, rSl2.LegacyRoot, pinEnrollment{Version: pinVersion, Mode: pinModePersistent, UserID: "uid-2"})

	cache1 := aRestart.store.vaultCachePathFor(rSl1.ID, rSl1.LegacyRoot)
	cache2 := aRestart.store.vaultCachePathFor(rSl2.ID, rSl2.LegacyRoot)
	pin1 := aRestart.store.pinPathFor(rSl1.ID, rSl1.LegacyRoot)
	pin2 := aRestart.store.pinPathFor(rSl2.ID, rSl2.LegacyRoot)

	// Single-account timeout on Work (Log out) must leave Personal completely
	// untouched: unlocked, active, with its cache and PIN intact.
	aRestart.handleTimeoutSlot(rSl2)
	if len(aRestart.slots) != 1 || aRestart.slots[0].ID != rSl1.ID {
		t.Fatalf("remaining slots = %d, want only Personal", len(aRestart.slots))
	}
	if aRestart.screen.Peek() != screenVault || rSl1.Locked.Peek() || rSl1.Session.Locked() {
		t.Fatalf("Personal was affected by Work timeout: screen=%v locked=%v", aRestart.screen.Peek(), rSl1.Locked.Peek())
	}
	if rSl1.Vault.Peek().ByID("cid-1").Name != "Personal Secret" {
		t.Fatal("Personal vault data was disturbed")
	}
	if !rSess2.Locked() || rSess2.HasTokens() || rSess2.SealedTokens() != "" {
		t.Fatal("Work session secrets were not cleared")
	}
	if _, err := os.Stat(cache2); !os.IsNotExist(err) {
		t.Errorf("Work cache still exists: %v", err)
	}
	if _, err := os.Stat(pin2); !os.IsNotExist(err) {
		t.Errorf("Work PIN still exists: %v", err)
	}
	if _, err := os.Stat(cache1); err != nil {
		t.Errorf("Personal cache was unexpectedly removed: %v", err)
	}
	if _, err := os.Stat(pin1); err != nil {
		t.Errorf("Personal PIN was unexpectedly removed: %v", err)
	}

	// Now timeout Personal (configured as Lock): Personal locks while keeping
	// its session, cache, and PIN intact.
	aRestart.handleTimeoutSlot(rSl1)
	if aRestart.screen.Peek() != screenVault || !rSl1.Locked.Peek() || len(aRestart.slots) != 1 {
		t.Fatalf("Personal lock timeout failed: screen=%v locked=%v slots=%d",
			aRestart.screen.Peek(), rSl1.Locked.Peek(), len(aRestart.slots))
	}
	if _, err := os.Stat(cache1); err != nil {
		t.Errorf("Personal cache removed on lock: %v", err)
	}
	if _, err := os.Stat(pin1); err != nil {
		t.Errorf("Personal PIN removed on lock: %v", err)
	}
	aRestart.stopPush()
}
