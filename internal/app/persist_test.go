package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

func waitUntil(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted()
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for condition")
}

// seedPersistedOffline writes a realistic persisted session and encrypted
// vault cache into dir without touching any network socket.
func seedPersistedOffline(t *testing.T, dir, server, email, password, hint string, remember bool) (accessTok, refreshTok string) {
	t.Helper()
	accessTok = "access-secret-jwt-value"
	refreshTok = "refresh-secret-token-value"

	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		t.Fatal(err)
	}
	stretchEnc, stretchMac := crypto.StretchMasterKey(mk)
	userKey, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := crypto.EncryptBytes(userKey, stretchEnc, stretchMac)
	if err != nil {
		t.Fatal(err)
	}

	sess := bitwarden.RestoreSession(bitwarden.RestoreParams{
		Server:           server,
		DeviceID:         "device-persist-1",
		Endpoints:        bitwarden.Endpoints{API: server + "/api", Identity: server + "/identity", Notifications: server + "/notifications"},
		Email:            email,
		UserID:           "user-offline-1",
		Name:             "Ada Lovelace",
		Hint:             hint,
		KDF:              kdf,
		EncryptedUserKey: wrapped,
	})
	if err := sess.UnlockWith(password); err != nil {
		t.Fatal(err)
	}
	sess.AccessToken = accessTok
	sess.RefreshToken = refreshTok
	sess.API.SetTokens(accessTok, refreshTok)
	sealed, err := sess.SealTokens()
	if err != nil {
		t.Fatal(err)
	}
	sess.EncryptedTokens = sealed

	encFolder, err := sess.Enc("Work")
	if err != nil {
		t.Fatal(err)
	}
	encName, err := sess.Enc("AWS Console")
	if err != nil {
		t.Fatal(err)
	}
	encUser, err := sess.Enc("admin@alma-labs.dev")
	if err != nil {
		t.Fatal(err)
	}
	encPass, err := sess.Enc("super-secret-aws-pass")
	if err != nil {
		t.Fatal(err)
	}
	encNotes, err := sess.Enc("Offline break-glass note")
	if err != nil {
		t.Fatal(err)
	}
	folderID := "folder-1"
	snap := bitwarden.VaultSnapshot{
		Version:  1,
		UserID:   "user-offline-1",
		SyncedAt: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC),
		Folders: []bitwarden.WireFolder{
			{ID: folderID, Name: encFolder},
		},
		Ciphers: []bitwarden.WireCipher{
			{
				ID:       "cipher-1",
				Type:     int(vault.TypeLogin),
				Name:     encName,
				Notes:    &encNotes,
				FolderID: &folderID,
				Login: &bitwarden.WireLogin{
					Username: encUser,
					Password: encPass,
				},
			},
		},
	}

	a := newApp()
	a.store = newPersistStore(dir)
	a.server = server
	a.rememberEmail = remember
	if remember {
		a.savedEmail = email
	}
	a.account = account{Name: "Ada Lovelace", Email: email, Hint: hint, Server: server}
	if _, err := sess.DecodeSnapshot(snap); err != nil {
		t.Fatal(err)
	}
	a.persistActiveSession(sess)
	return accessTok, refreshTok
}

// Persisted files contain no plaintext secrets, restart opens on the unlock
// screen, offline unlock decrypts the cached vault, locking clears RAM
// plaintext, and signing out wipes the cache while preserving remembered info.
func TestPersistRestartOfflineUnlockLockAndSignOut(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "http://127.0.0.1:1" // unreachable: simulates offline
		email    = "ada@example.com"
		password = "correct-horse-battery"
		hint     = "four words"
	)
	accessTok, refreshTok := seedPersistedOffline(t, dir, server, email, password, hint, true)

	// Verify on-disk security: neither state.json nor vault-cache.json holds
	// plaintext secrets, and both are written with 0600 permissions.
	for _, name := range []string{"state.json", "vault-cache.json"} {
		p := filepath.Join(dir, name)
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("stat %s: %v", name, err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("%s mode = %o, want 0600", name, perm)
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		body := string(raw)
		for _, secret := range []string{password, accessTok, refreshTok, "AWS Console", "super-secret-aws-pass", "Offline break-glass note"} {
			if strings.Contains(body, secret) {
				t.Errorf("%s leaked plaintext secret %q", name, secret)
			}
		}
	}

	// Simulate app restart: a fresh app restores into the locked screen.
	a := newApp()
	a.online = true
	a.store = newPersistStore(dir)
	if !a.restorePersisted() {
		t.Fatal("restorePersisted returned false, want true")
	}
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()

	if a.screen.Peek() != screenVault || !a.locked.Peek() {
		t.Fatalf("after restart: screen=%v locked=%v, want screenVault+locked", a.screen.Peek(), a.locked.Peek())
	}
	if len(a.vault.Peek().Ciphers) != 0 {
		t.Fatalf("vault has %d plaintext ciphers while locked", len(a.vault.Peek().Ciphers))
	}
	if !tt.HasText("Unlock your vault") || !tt.HasText("Ada Lovelace · "+email) || !tt.HasText("Master password hint: "+hint) {
		t.Fatalf("unlock screen missing restored account details: %q", tt.Texts())
	}

	// Wrong password is rejected offline without unlocking.
	tt.Type("wrong-password")
	if err := tt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		tt.Frame()
		return !a.unlocking.Peek() && tt.HasText("Incorrect master password. Try again.")
	})
	if !a.locked.Peek() {
		t.Fatal("wrong password unlocked the vault")
	}

	// Right password unlocks completely offline from vault-cache.json.
	clickLabel(t, tt, "Master password")
	tt.Type(password)
	if err := tt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		tt.Frame()
		return !a.locked.Peek() && !a.unlocking.Peek()
	})
	if !tt.HasText("AWS Console") || !tt.HasText("Work") {
		t.Fatalf("cached items not shown after offline unlock: %q", tt.Texts())
	}
	if got := a.vault.Peek().ByID("cipher-1").Login.Password; got != "super-secret-aws-pass" {
		t.Fatalf("cached password = %q", got)
	}
	// Background sync fails offline without logging out or clearing the cache.
	waitUntil(t, func() bool {
		tt.Frame()
		return !a.syncingSig.Peek() && strings.HasPrefix(a.syncStatus.Peek(), "Offline")
	})
	if a.screen.Peek() != screenVault || a.locked.Peek() {
		t.Fatal("offline sync failure unexpectedly locked or signed out")
	}

	// Locking drops plaintext ciphers and tokens from RAM, and unlocking restores them.
	a.lock()
	tt.Frame()
	if len(a.vault.Peek().Ciphers) != 0 {
		t.Fatalf("lock left %d ciphers in RAM", len(a.vault.Peek().Ciphers))
	}
	if a.session.HasTokens() {
		t.Fatal("lock left plaintext tokens in RAM")
	}
	if !a.unlock(password) {
		t.Fatal("re-unlock failed")
	}
	if len(a.vault.Peek().Ciphers) != 1 {
		t.Fatalf("re-unlock restored %d ciphers, want 1", len(a.vault.Peek().Ciphers))
	}

	// Signing out removes vault-cache.json and persisted Account, while
	// preserving remembered email, server, and device ID.
	_ = os.WriteFile(filepath.Join(dir, "recent-apps.json"), []byte(`["cipher-1"]`), 0o644)
	a.signOut()
	tt.Frame()
	if _, err := os.Stat(filepath.Join(dir, "vault-cache.json")); !os.IsNotExist(err) {
		t.Errorf("vault-cache.json still exists after signOut: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "recent-apps.json")); !os.IsNotExist(err) {
		t.Errorf("recent-apps.json still exists after signOut: %v", err)
	}

	// Restart after sign-out opens on login with remembered email & server.
	a2 := newApp()
	a2.online = true
	a2.store = newPersistStore(dir)
	if a2.restorePersisted() {
		t.Fatal("restorePersisted returned true after signOut")
	}
	if a2.screen.Peek() != screenLogin {
		t.Fatalf("screen = %v, want screenLogin", a2.screen.Peek())
	}
	if a2.savedEmail != email || !a2.rememberEmail || a2.server != server || a2.deviceID != "device-persist-1" {
		t.Fatalf("preserved prefs = email:%q remember:%v server:%q device:%q", a2.savedEmail, a2.rememberEmail, a2.server, a2.deviceID)
	}
}

// End-to-end online login -> create cipher -> restart with server down ->
// unlock offline -> restart with server back & rotated tokens -> sync updates
// both vault and persisted sealed tokens.
func TestPersistOnlineSyncAndOfflineRestart(t *testing.T) {
	srv := newFakeServer(t)
	defer srv.close()
	dir := t.TempDir()

	// Register and log in against fakeServer, persisting session & cache.
	ctx := context.Background()
	sess, err := bitwarden.RegisterAccountWithDevice(ctx, srv.url(), "Ada", fakeEmail, fakePassword, "hint", "dev-e2e")
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	v, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	a1 := newApp()
	a1.online = true
	a1.store = newPersistStore(dir)
	a1.server = srv.url()
	a1.openRemoteSession(sess, v)

	// Create a cipher online; the session's OnSnapshot hook persists it.
	created, err := a1.session.CreateCipher(ctx, vault.Cipher{
		Type:  vault.TypeLogin,
		Name:  "Persisted GitHub",
		Login: &vault.Login{Username: "ada", Password: "ghp_secret"},
	})
	if err != nil {
		t.Fatalf("CreateCipher: %v", err)
	}
	a1.stopPush()

	// Simulate token expiry + server rotation before restart.
	srv.mu.Lock()
	srv.access = "access-rotated"
	srv.mu.Unlock()

	// Restart while server is online: unlock restores cached item immediately
	// and background sync refreshes the expired token & persists new sealed tokens.
	stBefore, err := a1.store.loadState()
	if err != nil {
		t.Fatal(err)
	}
	a2 := newApp()
	a2.online = true
	a2.store = newPersistStore(dir)
	if !a2.restorePersisted() {
		t.Fatal("restorePersisted failed")
	}
	tt := ui.NewTester(a2.view, 1080, 680)
	tt.Frame()
	tt.Type(fakePassword)
	if err := tt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		tt.Frame()
		return !a2.locked.Peek() && !a2.syncingSig.Peek() && strings.HasPrefix(a2.syncStatus.Peek(), "Synced ")
	})
	if got := a2.vault.Peek().ByID(created.ID); got.Name != "Persisted GitHub" {
		t.Fatalf("restored cipher = %+v, want Persisted GitHub", got)
	}
	stAfter, err := a2.store.loadState()
	if err != nil {
		t.Fatal(err)
	}
	if stAfter.Account.EncryptedTokens == stBefore.Account.EncryptedTokens {
		t.Error("refreshed tokens were not re-sealed and persisted to state.json")
	}
	a2.stopPush()

	// Now take the server completely offline and restart a third time:
	// unlocking still recovers "Persisted GitHub" offline.
	srv.close()
	a3 := newApp()
	a3.online = true
	a3.store = newPersistStore(dir)
	if !a3.restorePersisted() {
		t.Fatal("third restorePersisted failed")
	}
	if !a3.unlock(fakePassword) {
		t.Fatal("offline unlock failed after server closed")
	}
	if got := a3.vault.Peek().ByID(created.ID); got.Name != "Persisted GitHub" || got.Login.Password != "ghp_secret" {
		t.Fatalf("offline restored cipher = %+v", got)
	}
	a3.stopPush()
}
