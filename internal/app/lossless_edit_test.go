package app

import (
	"testing"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

// newRemoteApp opens an app on the fake server's account, with the seeded
// vault replaced by the server's sync, and returns its tester.
func newRemoteApp(t *testing.T, f *fakeServer) (*app, *ui.Tester) {
	t.Helper()
	if _, err := bitwarden.RegisterAccount(t.Context(), f.url(), "Fake User", fakeEmail, fakePassword, ""); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	a := newApp()
	a.session = bitwarden.NewSession(bitwarden.NewClient(f.url()), fakeEmail,
		crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: bitwarden.MinimumPBKDF2},
		f.key, f.access, f.refresh, f.userID)
	if err := a.session.UnlockWith(fakePassword); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	a.account = account{Name: "Fake User", Email: fakeEmail, Server: f.url()}
	a.user = user{Name: "Fake User", Email: fakeEmail}
	a.screen.Set(screenVault)
	a.applySyncedVault(vault.Vault{})
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()
	return a, tt
}

// An edit on a synced item sends the revision it was synced at as
// lastKnownRevisionDate, so the server can refuse a stale copy.
func TestRemoteEditSendsLastKnownRevisionDate(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()
	f.enforceRevision = true
	a, tt := newRemoteApp(t, f)

	// Create an item through the editor: the server stores it with a
	// revision and the vault adopts it (with the server's raw JSON).
	if err := tt.Click("New item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("Rev Login")
	clickLabel(t, tt, "Username")
	tt.Type("me@x.com")
	clickLabel(t, tt, "Password")
	tt.Type("secret")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return len(a.vault.Peek().Ciphers) == 1 })
	c := a.vault.Peek().Ciphers[0]
	if c.RevisionDate == "" || len(c.Raw) == 0 {
		t.Fatalf("synced cipher lost its raw/revision: revision=%q raw=%d", c.RevisionDate, len(c.Raw))
	}

	// Rename: with the matching revision the server accepts the update.
	a.editCipher(c)
	tt.Frame()
	clickLabel(t, tt, "Name")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Rev Renamed")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return a.vault.Peek().ByID(c.ID).Name == "Rev Renamed" })
	if got := a.vault.Peek().ByID(c.ID).Name; got != "Rev Renamed" {
		t.Fatalf("name = %q after edit", got)
	}
}

// A stale edit — the item changed on the server since this copy synced —
// is refused by the server, named in a toast, and the editor closes so
// the user can reopen the refreshed copy.
func TestStaleEditIsRefusedAndReported(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()
	f.enforceRevision = true
	a, tt := newRemoteApp(t, f)

	if err := tt.Click("New item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("Stale Login")
	clickLabel(t, tt, "Username")
	tt.Type("me@x.com")
	clickLabel(t, tt, "Password")
	tt.Type("secret")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return len(a.vault.Peek().Ciphers) == 1 })
	c := a.vault.Peek().Ciphers[0]

	var toasts []string
	a.toastFn = func(title, description, kind string) { toasts = append(toasts, description) }

	// Someone else changes the item: the server's copy moves on, while
	// this app still holds the old revision.
	f.mu.Lock()
	f.ciphers[0].RevisionDate = "2026-12-31T23:59:59.999999Z"
	f.mu.Unlock()

	a.editCipher(c)
	tt.Frame()
	clickLabel(t, tt, "Name")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("My Stale Rename")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return len(toasts) > 0 && a.editing.Peek() == nil })
	if len(toasts) == 0 || toasts[0] != "Someone changed this item since it was synced. It has been refreshed; try again." {
		t.Fatalf("toasts = %q", toasts)
	}
}
