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
	"vanguard/internal/passkey"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

// Archiving hides items from normal lists, Favorites, Quick Access, Passkey
// AutoFill, SSH Agent, and Watchtower, surfaces them in Archive view with
// search and unarchive, and prevents Empty Trash from deleting them.
func TestArchiveLifecycleUIAndExclusions(t *testing.T) {
	a := openVault()
	now := time.Now().UTC()
	pk, err := passkey.Create(passkey.CreateOptions{
		RPID:      "example.com",
		Origin:    "https://example.com",
		Challenge: []byte("0123456789abcdef"),
		UserName:  "alice",
		Now:       now,
	})
	if err != nil {
		t.Fatal(err)
	}

	v := vault.Vault{
		Folders: []vault.Folder{{ID: "f-work", Name: "Work"}},
		Organizations: []vault.Organization{
			{ID: "org-1", Name: "Acme", Type: vault.OrgRoleUser, Status: vault.OrgStatusConfirmed, Enabled: true},
		},
		Collections: []vault.Collection{
			{ID: "col-ro", OrganizationID: "org-1", Name: "Shared RO", ReadOnly: true},
			{ID: "col-rw", OrganizationID: "org-1", Name: "Shared RW", ReadOnly: false},
		},
		Ciphers: []vault.Cipher{
			{
				ID:       "c-login",
				Type:     vault.TypeLogin,
				Name:     "Legacy GitHub",
				FolderID: "f-work",
				Favorite: true,
				Login: &vault.Login{
					Username: "alice",
					Password: "password123", // weak password for Watchtower check
					Passkeys: []vault.Passkey{pk.Passkey},
				},
			},
			{
				ID:    "c-note",
				Type:  vault.TypeNote,
				Name:  "Active Note",
				Notes: "active body",
			},
			{
				ID:   "c-ssh",
				Type: vault.TypeSSHKey,
				Name: "Legacy SSH Key",
				SSHKey: &vault.SSHKey{
					PrivateKey:     "-----BEGIN OPENSSH PRIVATE KEY-----\ntest\n-----END OPENSSH PRIVATE KEY-----",
					PublicKey:      "ssh-ed25519 AAAA test@host",
					KeyFingerprint: "SHA256:test",
				},
			},
			{
				ID:             "org-ro",
				Type:           vault.TypeLogin,
				Name:           "Org ReadOnly",
				OrganizationID: "org-1",
				CollectionIDs:  []string{"col-ro"},
				Edit:           false,
				ViewPassword:   true,
				Login:          &vault.Login{Username: "ro", Password: "X9!kP2#mQ7$vL4&nR8@zW3"},
			},
			{
				ID:             "org-rw",
				Type:           vault.TypeNote,
				Name:           "Org Writable",
				OrganizationID: "org-1",
				CollectionIDs:  []string{"col-rw"},
				Edit:           true,
				ViewPassword:   true,
			},
			{
				ID:   "c-future",
				Type: vault.CipherType(99),
				Name: "Future Item",
			},
			{
				ID:        "c-trash",
				Type:      vault.TypeNote,
				Name:      "Trashed Item",
				DeletedAt: &now,
			},
		},
	}
	a.setSlotVault(a.activeSlot(), v)
	tt := ui.NewTester(a.view, 1120, 720)
	tt.Frame()

	// Before archiving: Passkey AutoFill, SSH agent, and Watchtower see the items.
	env := a.passkeyAutoFillEnv()
	loginsBefore, err := env.Logins(context.Background())
	if err != nil {
		t.Fatalf("AutoFill Logins before archive: %v", err)
	}
	foundLogin := false
	for _, l := range loginsBefore {
		if l.CipherID == "c-login" {
			foundLogin = true
		}
	}
	if !foundLogin {
		t.Fatal("AutoFill missing active passkey login before archive")
	}
	if rep := analyzeVault(a.vault.Peek(), 2); rep.WeakCount() == 0 {
		t.Fatal("Watchtower should flag weak password before archive")
	}
	if keys := appendSSHKeys(nil, "", "", a.vault.Peek()); len(keys) != 1 {
		t.Fatalf("SSH keys before archive = %d, want 1", len(keys))
	}

	// Archive c-login and c-ssh.
	a.ArchiveCipher(a.vault.Peek().ByID("c-login"), true)
	a.ArchiveCipher(a.vault.Peek().ByID("c-ssh"), true)
	tt.Frame()

	if !a.vault.Peek().ByID("c-login").Archived() {
		t.Fatal("c-login was not archived")
	}
	// Hidden from All items, Favorites, and default global search.
	for _, c := range a.shown.Peek() {
		if c.ID == "c-login" || c.ID == "c-ssh" {
			t.Fatalf("archived item %s leaked into All items", c.ID)
		}
	}
	if got := a.vault.Peek().Count(vault.Filter{Scope: vault.ScopeFavorites}); got != 0 {
		t.Fatalf("archived favorite still counted in Favorites: %d", got)
	}
	a.globalQuery.Set("Legacy")
	tt.Frame()
	if got := len(a.globalItems.Peek()); got != 0 {
		t.Fatalf("default global search surfaced archived items: %+v", a.globalItems.Peek())
	}
	a.globalQuery.Set("is:archived Legacy")
	tt.Frame()
	if got := len(a.globalItems.Peek()); got != 2 {
		t.Fatalf("is:archived global search found %d, want 2", got)
	}
	a.globalQuery.Set("")
	tt.Frame()

	// Hidden from Passkey AutoFill, SSH agent, and Watchtower.
	loginsAfter, err := env.Logins(context.Background())
	if err != nil {
		t.Fatalf("AutoFill Logins after archive: %v", err)
	}
	for _, l := range loginsAfter {
		if l.CipherID == "c-login" {
			t.Fatal("archived login leaked into Passkey AutoFill candidates")
		}
	}
	if keys := appendSSHKeys(nil, "", "", a.vault.Peek()); len(keys) != 0 {
		t.Fatalf("archived SSH key leaked into SSH agent: %d", len(keys))
	}
	if rep := analyzeVault(a.vault.Peek(), 2); rep.WeakCount() != 0 {
		t.Fatalf("archived login still flagged in Watchtower: %d", rep.WeakCount())
	} else if _, found := rep.Finding("c-login"); found {
		t.Fatal("archived login c-login present in Watchtower report")
	}

	// Empty Trash MUST NOT delete archived items!
	a.emptyTrash()
	tt.Frame()
	if !a.confirmOpen.Peek() {
		t.Fatal("emptyTrash did not open confirm dialog for c-trash")
	}
	a.confirmDo()
	a.confirmOpen.Set(false)
	tt.Frame()
	if a.vault.Peek().ByID("c-trash").ID != "" {
		t.Fatal("c-trash was not removed by emptyTrash")
	}
	if !a.vault.Peek().ByID("c-login").Archived() || !a.vault.Peek().ByID("c-ssh").Archived() {
		t.Fatal("emptyTrash deleted or altered archived items")
	}

	// Switch to Archive view in sidebar, search within Archive, select c-login,
	// and unarchive via the detail banner button.
	a.scope.Set(vault.ScopeArchive)
	tt.Frame()
	if got := len(a.shown.Peek()); got != 2 {
		t.Fatalf("Archive view items = %d, want 2", got)
	}
	a.query.Set("GitHub")
	tt.Frame()
	if got := a.shown.Peek(); len(got) != 1 || got[0].ID != "c-login" {
		t.Fatalf("Archive view filtered = %+v, want [c-login]", got)
	}
	a.query.Set("")
	a.selected.Set("c-login")
	tt.Frame()
	if !tt.HasText("This item is archived") {
		t.Fatalf("archived banner missing in detail view: %q", tt.Texts())
	}
	if err := tt.Click("Unarchive"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.vault.Peek().ByID("c-login").Archived() {
		t.Fatal("Unarchive button did not restore c-login")
	}

	// Permission checks: org read-only and unsupported future type are refused;
	// bulk selection skips them without losing content.
	var toasts []string
	a.toastFn = func(title, desc, _ string) { toasts = append(toasts, title+": "+desc) }
	a.ArchiveCipher(a.vault.Peek().ByID("org-ro"), true)
	if a.vault.Peek().ByID("org-ro").Archived() {
		t.Fatal("org read-only cipher was archived")
	}
	a.ArchiveCipher(a.vault.Peek().ByID("c-future"), true)
	if a.vault.Peek().ByID("c-future").Archived() {
		t.Fatal("unsupported future cipher was archived")
	}
	if len(toasts) < 2 {
		t.Fatalf("expected permission/read-only refusal toasts, got %v", toasts)
	}

	// Bulk archive: archives eligible items (c-note, org-rw) and skips org-ro & c-future.
	a.archiveMany([]string{"c-note", "org-rw", "org-ro", "c-future"}, true)
	tt.Frame()
	if !a.vault.Peek().ByID("c-note").Archived() || !a.vault.Peek().ByID("org-rw").Archived() {
		t.Fatal("eligible items were not bulk archived")
	}
	if a.vault.Peek().ByID("org-ro").Archived() || a.vault.Peek().ByID("c-future").Archived() {
		t.Fatal("ineligible items were unexpectedly bulk archived")
	}

	// Bulk unarchive from Archive view.
	a.archiveMany([]string{"c-note", "org-rw"}, false)
	tt.Frame()
	if a.vault.Peek().ByID("c-note").Archived() || a.vault.Peek().ByID("org-rw").Archived() {
		t.Fatal("bulk unarchive failed")
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked UI reads: %v", u)
	}
}

// Offline vault cache preserves archivedDate and unknown server fields across
// app restart and offline unlock.
func TestArchiveOfflineCacheAndRestartPersistence(t *testing.T) {
	dir := t.TempDir()
	const (
		server   = "http://127.0.0.1:1"
		email    = "arch@example.com"
		password = "correct-horse-battery"
	)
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
		DeviceID:         "dev-arch-1",
		Endpoints:        bitwarden.Endpoints{API: server + "/api", Identity: server + "/identity", Notifications: server + "/notifications"},
		Email:            email,
		UserID:           "user-arch-1",
		Name:             "Arch User",
		KDF:              kdf,
		EncryptedUserKey: wrapped,
	})
	if err := sess.UnlockWith(password); err != nil {
		t.Fatal(err)
	}
	encName, err := sess.Enc("Archived Secret")
	if err != nil {
		t.Fatal(err)
	}
	var wc bitwarden.WireCipher
	raw := `{"id":"arch-1","type":2,"name":"` + encName + `","archivedDate":"2026-12-20T12:00:00.000000Z","deletedDate":null,"revisionDate":"2026-12-20T12:00:00.000000Z","secureNote":{"type":0},"unknownField":"stay"}`
	if err := wc.UnmarshalJSON([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	snap := bitwarden.VaultSnapshot{
		Version:  2,
		UserID:   "user-arch-1",
		SyncedAt: time.Now().UTC(),
		Ciphers:  []bitwarden.WireCipher{wc},
	}
	a1 := newApp()
	a1.online = true
	a1.store = newPersistStore(dir)
	a1.server = server
	v1, err := sess.DecodeSnapshot(snap)
	if err != nil {
		t.Fatal(err)
	}
	sl := a1.registerSlot(account{Name: "Arch User", Email: email, Server: server}, sess, v1, false)
	a1.persistSlotSession(sl)

	// Confirm raw cache file carries archivedDate and unknownField without plaintext.
	cacheBytes, err := os.ReadFile(filepath.Join(dir, "vault-cache.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(cacheBytes), `"archivedDate":"2026-12-20T12:00:00.000000Z"`) ||
		!strings.Contains(string(cacheBytes), `"unknownField":"stay"`) {
		t.Fatalf("vault-cache.json lost archivedDate or unknownField: %s", string(cacheBytes))
	}
	if strings.Contains(string(cacheBytes), "Archived Secret") {
		t.Fatal("vault-cache.json leaked plaintext name")
	}

	// Restart offline -> unlock -> item stays archived and hidden from ScopeAll.
	a2 := newApp()
	a2.online = true
	a2.store = newPersistStore(dir)
	if !a2.restorePersisted() {
		t.Fatal("restorePersisted failed")
	}
	if !a2.unlock(password) {
		t.Fatal("offline unlock failed")
	}
	got := a2.vault.Peek().ByID("arch-1")
	if !got.Archived() || got.Name != "Archived Secret" {
		t.Fatalf("after restart: %+v", got)
	}
	if a2.vault.Peek().Count(vault.Filter{Scope: vault.ScopeAll}) != 0 ||
		a2.vault.Peek().Count(vault.Filter{Scope: vault.ScopeArchive}) != 1 {
		t.Fatalf("counts after restart: all=%d archive=%d",
			a2.vault.Peek().Count(vault.Filter{Scope: vault.ScopeAll}),
			a2.vault.Peek().Count(vault.Filter{Scope: vault.ScopeArchive}))
	}
	a2.stopPush()
}
