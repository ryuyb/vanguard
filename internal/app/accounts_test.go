package app

import (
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

func seedLocalMultiAccountApp() (*app, *accountSlot, *accountSlot) {
	a := newApp()
	a.online = false

	v1 := vault.Vault{
		Folders: []vault.Folder{{ID: "f-p1", Name: "Personal"}},
		Ciphers: []vault.Cipher{
			{
				ID:       "c-p-gh",
				Type:     vault.TypeLogin,
				Name:     "GitHub Personal",
				FolderID: "f-p1",
				Favorite: true,
				Login:    &vault.Login{Username: "avery-dev", Password: "p1"},
			},
			{
				ID:       "c-p-apple",
				Type:     vault.TypeLogin,
				Name:     "Apple ID",
				FolderID: "f-p1",
				Login:    &vault.Login{Username: "avery@icloud.com", Password: "p2"},
			},
		},
	}
	v2 := vault.Vault{
		Folders: []vault.Folder{{ID: "f-w1", Name: "WorkOps"}},
		Ciphers: []vault.Cipher{
			{
				ID:       "c-w-gh",
				Type:     vault.TypeLogin,
				Name:     "GitHub Enterprise",
				FolderID: "f-w1",
				Favorite: true,
				Login:    &vault.Login{Username: "avery-acme", Password: "w1"},
			},
			{
				ID:       "c-w-aws",
				Type:     vault.TypeLogin,
				Name:     "AWS Prod",
				FolderID: "f-w1",
				Login:    &vault.Login{Username: "ops@acme.dev", Password: "w2"},
			},
		},
	}

	s1 := a.registerSlot(account{
		Name:           "Personal",
		Email:          "avery@icloud.com",
		MasterPassword: "pass-personal",
		Server:         "https://vault.bitwarden.com",
	}, nil, v1, false)
	s2 := a.registerSlot(account{
		Name:           "Work",
		Email:          "avery@acme.dev",
		MasterPassword: "pass-work",
		Server:         "https://vw.acme.internal",
	}, nil, v2, false)
	a.screen.Set(screenVault)
	a.locked.Set(false)
	a.selectAllAccounts()
	return a, s1, s2
}

// Continuous single-form login adds multiple accounts without signing out
// existing ones, switches cleanly via Scheme 1 rail switcher, and preserves
// every item of the original top-right user menu.
func TestMultiAccountContinuousAddSwitchAndMergedView(t *testing.T) {
	a := newApp()
	a.online = false
	tt := ui.NewTester(a.view, 1120, 720)
	tt.Frame()

	// Initial sign-in for account 1.
	a.signIn("Personal", "personal@example.com", "pw1", "", "https://vault.bitwarden.com")
	tt.Frame()
	if len(a.slots) != 1 {
		t.Fatalf("slots = %d, want 1", len(a.slots))
	}

	// Open Add Account with "continue adding" enabled and sign in two more accounts.
	a.openAddAccountDialog()
	a.addAccountContinue.Set(true)
	tt.Frame()
	if !tt.HasText("Add account") {
		t.Fatalf("Add account view not shown: %q", tt.Texts())
	}

	a.signIn("Work", "work@acme.dev", "pw2", "", "https://vw.acme.internal")
	tt.Frame()
	if len(a.slots) != 2 {
		t.Fatalf("slots after 2nd sign-in = %d, want 2", len(a.slots))
	}
	if !a.addAccountOpen.Peek() {
		t.Fatal("expected addAccountOpen to stay true while keepAdding is enabled")
	}
	if !tt.HasText("Added 1 account in this session") {
		t.Fatalf("continuous add banner missing: %q", tt.Texts())
	}

	a.signIn("Homelab", "admin@homelab.local", "pw3", "", "https://vault.homelab.local")
	tt.Frame()
	if len(a.slots) != 3 {
		t.Fatalf("slots after 3rd sign-in = %d, want 3", len(a.slots))
	}
	if !tt.HasText("Added 2 accounts in this session") {
		t.Fatalf("updated continuous add banner missing: %q", tt.Texts())
	}

	// Finish onboarding -> opens Merged View across all 3 accounts.
	if err := tt.Click("Done — open all accounts"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.isMergedViewPeek() {
		t.Fatal("expected merged view after finishing continuous add")
	}
	if !tt.HasText("All accounts (3)") {
		t.Fatalf("rail switcher missing merged title: %q", tt.Texts())
	}

	// Original top-right user menu retains all existing actions.
	a.userMenuOpen.Set(true)
	tt.Frame()
	for _, want := range []string{"All accounts", "Lock all accounts", "Sync all accounts", "Add account…", "Import Data…", "Export Vault…", "Preferences…", "About vanguard"} {
		if !tt.HasText(want) {
			t.Errorf("user menu missing %q in merged view", want)
		}
	}
	a.userMenuOpen.Set(false)
	tt.Frame()

	// Switching by index focuses single account, then back to merged.
	a.switchAccountByIndex(2)
	tt.Frame()
	if a.isMergedViewPeek() || a.activeSlot().Account.Email != "work@acme.dev" {
		t.Fatalf("switchAccountByIndex(2) -> merged=%v active=%q", a.isMergedViewPeek(), a.activeSlot().Account.Email)
	}
	a.switchAccountByIndex(0)
	tt.Frame()
	if !a.isMergedViewPeek() {
		t.Fatal("switchAccountByIndex(0) did not return to merged view")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked UI reads: %v", u)
	}
}

// Independent lock/unlock keeps other accounts unlocked, updates ⌘K merged
// search with a locked-account notice, and supports account chip filtering
// and grouped view.
func TestMultiAccountIndependentLockUnlockAndMergedSearch(t *testing.T) {
	a, s1, s2 := seedLocalMultiAccountApp()
	tt := ui.NewTester(a.view, 1120, 720)
	tt.Frame()

	// Cross-account ⌘K search finds GitHub items from both accounts.
	a.globalOpen.Set(true)
	a.globalQuery.Set("GitHub")
	tt.Frame()
	if got := len(a.globalItems.Peek()); got != 2 {
		t.Fatalf("globalItems = %d, want 2 across both accounts", got)
	}
	if !tt.HasText("GitHub Personal") || !tt.HasText("GitHub Enterprise") {
		t.Fatalf("merged search missing cross-account hits: %q", tt.Texts())
	}

	// Filter ⌘K search to Work account only.
	a.globalAccountFilter.Add(s2.ID)
	tt.Frame()
	if got := len(a.globalItems.Peek()); got != 1 || a.globalItems.Peek()[0].Cipher.ID != "c-w-gh" {
		t.Fatalf("filtered globalItems = %+v, want only c-w-gh", a.globalItems.Peek())
	}

	// Clear filter and switch to grouped view.
	a.globalAccountFilter.Clear()
	a.globalGrouped.Set(true)
	tt.Frame()
	if !tt.HasText("Personal · vault.bitwarden.com") || !tt.HasText("Work · vw.acme.internal") {
		t.Fatalf("grouped global search missing account headers: %q", tt.Texts())
	}

	// Lock ONLY Work account: Personal remains unlocked & searchable, and
	// ⌘K reports the locked account.
	a.lockSlot(s2)
	tt.Frame()
	if s1.Locked.Peek() {
		t.Fatal("locking Work unexpectedly locked Personal")
	}
	if !s2.Locked.Peek() {
		t.Fatal("Work should be locked")
	}
	if a.locked.Peek() {
		t.Fatal("merged view should stay open while Personal is unlocked")
	}
	a.globalOpen.Set(true)
	a.globalQuery.Set("GitHub")
	tt.Frame()
	if got := len(a.globalItems.Peek()); got != 1 || a.globalItems.Peek()[0].Cipher.ID != "c-p-gh" {
		t.Fatalf("globalItems with Work locked = %+v, want only c-p-gh", a.globalItems.Peek())
	}
	if !tt.HasText("1 locked account not searched") {
		t.Fatalf("locked account notice missing in global search: %q", tt.Texts())
	}

	// Switching to locked Work shows its unlock screen with a link back to unlocked accounts.
	a.switchAccount(s2.ID)
	tt.Frame()
	if !a.locked.Peek() {
		t.Fatal("switching to locked Work should show unlock screen")
	}
	if !tt.HasText("Switch to unlocked account") || !tt.HasText("vw.acme.internal") {
		t.Fatalf("locked account screen missing expected context: %q", tt.Texts())
	}

	// Unlock Work with its master password -> both accounts unlocked again.
	if !a.unlockSlot(s2, "pass-work") {
		t.Fatal("unlockSlot(s2) failed")
	}
	tt.Frame()
	if s2.Locked.Peek() || a.locked.Peek() {
		t.Fatal("Work should be unlocked now")
	}

	// Sign out ONLY Work -> Personal stays signed in and unlocked.
	a.signOutSlot(s2)
	tt.Frame()
	if len(a.slots) != 1 || a.slots[0].ID != s1.ID {
		t.Fatalf("slots after signing out Work = %d, want only Personal", len(a.slots))
	}
	if a.screen.Peek() != screenVault || a.locked.Peek() {
		t.Fatalf("Personal should stay open after Work signs out: screen=%v locked=%v", a.screen.Peek(), a.locked.Peek())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked UI reads: %v", u)
	}
}

// Creating a new item in merged view routes the write to targetAccountID and
// updates the Quick Access merged vault.
func TestMultiAccountCreateItemTargetsSelectedAccount(t *testing.T) {
	a, s1, s2 := seedLocalMultiAccountApp()
	a.targetAccountID.Set(s2.ID)

	created := a.commit(vault.Cipher{
		Type:  vault.TypeLogin,
		Name:  "Grafana Internal",
		Login: &vault.Login{Username: "ops", Password: "secret"},
	}, false)

	if s2.Vault.Peek().ByID(created.ID).Name != "Grafana Internal" {
		t.Fatalf("new cipher did not land in target slot s2")
	}
	if s1.Vault.Peek().ByID(created.ID).ID != "" {
		t.Fatalf("new cipher leaked into non-target slot s1")
	}
	if a.launcherVault.Peek().ByID(created.ID).Name != "Grafana Internal" {
		t.Fatalf("launcherVault missing newly created cipher")
	}
}

// Multi-account v2 persistence stores separate encrypted caches per account
// with 0600 permissions, restores all locked accounts on restart, supports
// independent offline unlock, and isolates sign-out cleanup per account.
func TestMultiAccountPersistenceMigrationAndIsolation(t *testing.T) {
	dir := t.TempDir()

	makeSession := func(server, userID, email, name, password, cipherID, cipherName string) *bitwarden.Session {
		kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
		mk, err := crypto.DeriveMasterKey(password, email, kdf)
		if err != nil {
			t.Fatal(err)
		}
		encKey, macKey := crypto.StretchMasterKey(mk)
		uk, err := crypto.NewUserKey()
		if err != nil {
			t.Fatal(err)
		}
		wrapped, err := crypto.EncryptBytes(uk, encKey, macKey)
		if err != nil {
			t.Fatal(err)
		}
		sess := bitwarden.RestoreSession(bitwarden.RestoreParams{
			Server:           server,
			DeviceID:         "dev-multi-1",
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
		encName, err := sess.Enc(cipherName)
		if err != nil {
			t.Fatal(err)
		}
		snap := bitwarden.VaultSnapshot{
			Version:  1,
			UserID:   userID,
			SyncedAt: time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
			Ciphers:  []bitwarden.WireCipher{{ID: cipherID, Type: int(vault.TypeLogin), Name: encName}},
		}
		if _, err := sess.DecodeSnapshot(snap); err != nil {
			t.Fatal(err)
		}
		return sess
	}

	sess1 := makeSession("http://127.0.0.1:1", "uid-1", "p@example.com", "Personal", "pass-one", "cid-1", "Personal Secret")
	sess2 := makeSession("http://127.0.0.1:2", "uid-2", "w@acme.dev", "Work", "pass-two", "cid-2", "Work Secret")

	a1 := newApp()
	a1.online = true
	a1.store = newPersistStore(dir)
	sl1 := a1.registerSlot(account{Name: "Personal", Email: "p@example.com", Server: "http://127.0.0.1:1"}, sess1, vault.Vault{}, false)
	a1.persistSlotSession(sl1)
	sl2 := a1.registerSlot(account{Name: "Work", Email: "w@acme.dev", Server: "http://127.0.0.1:2"}, sess2, vault.Vault{}, false)
	a1.persistSlotSession(sl2)

	// Verify per-account isolated cache files exist with 0600 perms and no plaintext leaks.
	cache1 := filepath.Join(dir, "vault-cache.json")
	cache2 := filepath.Join(dir, "accounts", sl2.ID, "vault-cache.json")
	for _, p := range []string{filepath.Join(dir, "state.json"), cache1, cache2} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("stat %s: %v", p, err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Errorf("%s mode = %o, want 0600", p, perm)
		}
		raw, _ := os.ReadFile(p)
		for _, secret := range []string{"pass-one", "pass-two", "Personal Secret", "Work Secret"} {
			if strings.Contains(string(raw), secret) {
				t.Errorf("%s leaked plaintext secret %q", p, secret)
			}
		}
	}

	// Simulate restart: both accounts restore in locked state.
	a2 := newApp()
	a2.online = true
	a2.store = newPersistStore(dir)
	if !a2.restorePersisted() {
		t.Fatal("restorePersisted returned false")
	}
	if len(a2.slots) != 2 {
		t.Fatalf("restored slots = %d, want 2", len(a2.slots))
	}
	if !a2.slots[0].Locked.Peek() || !a2.slots[1].Locked.Peek() {
		t.Fatal("both restored accounts must start locked")
	}

	// Unlock ONLY Work offline -> Work decrypts its cached item while Personal remains locked.
	if !a2.unlockSlot(a2.slots[1], "pass-two") {
		t.Fatal("offline unlock of Work failed")
	}
	if a2.slots[1].Vault.Peek().ByID("cid-2").Name != "Work Secret" {
		t.Fatalf("Work cached item missing: %+v", a2.slots[1].Vault.Peek().Ciphers)
	}
	if !a2.slots[0].Locked.Peek() || len(a2.slots[0].Vault.Peek().Ciphers) != 0 {
		t.Fatal("Personal should remain locked with empty RAM vault")
	}

	// Sign out ONLY Work -> deletes Work's account dir while keeping Personal's root cache intact.
	a2.signOutSlot(a2.slots[1])
	if _, err := os.Stat(cache2); !os.IsNotExist(err) {
		t.Errorf("Work cache still exists after signOutSlot: %v", err)
	}
	if _, err := os.Stat(cache1); err != nil {
		t.Errorf("Personal cache was unexpectedly removed: %v", err)
	}
	if len(a2.slots) != 1 || a2.slots[0].Account.Email != "p@example.com" {
		t.Fatalf("remaining slots = %d, want Personal only", len(a2.slots))
	}
	a2.stopPush()
}
