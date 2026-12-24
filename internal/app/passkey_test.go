package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"vanguard/internal/bitwarden"
	"vanguard/internal/passkey"
	"vanguard/internal/vault"
	"vanguard/internal/webauthn"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

func setDialogField(t *testing.T, tt *ui.Tester, label, value string) {
	t.Helper()
	clickLabel(t, tt, label)
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(value)
}

func clickMoreOptions(t *testing.T, tt *ui.Tester, subject string) {
	t.Helper()
	info, ok := tt.AccessNamed("More options for " + subject)
	if !ok {
		t.Fatalf("no row menu for %q: %q", subject, tt.Texts())
	}
	tt.ClickAt(info.Bounds.Center())
	tt.Frame()
}

func TestPasskeyCreateRenameDeleteLocal(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	a.selected.Set("1") // GitHub login
	tt.Frame()

	if !tt.HasText("Add passkey…") {
		t.Fatalf("login detail has no add-passkey action: %q", tt.Texts())
	}
	if err := tt.Click("Add passkey…"); err != nil {
		t.Fatalf("click Add passkey: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Create passkey") {
		t.Fatalf("create passkey dialog did not open: %q", tt.Texts())
	}
	// The dialog derives the relying party and origin from the login's first
	// website and pre-fills the login's username.
	if !tt.HasText("github.com") || !tt.HasText("https://github.com") {
		t.Fatalf("defaults missing: %q", tt.Texts())
	}
	setDialogField(t, tt, "Site", "GitHub Work")
	setDialogField(t, tt, "Display name", "Avery Work")
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("save passkey: %v", err)
	}
	tt.Frame()

	c := a.vault.Peek().ByID("1")
	if len(c.Login.Passkeys) != 2 {
		t.Fatalf("passkeys = %d, want 2", len(c.Login.Passkeys))
	}
	var added *vault.Passkey
	for i := range c.Login.Passkeys {
		if c.Login.Passkeys[i].CredentialID != "" {
			added = &c.Login.Passkeys[i]
		}
	}
	if added == nil {
		t.Fatalf("created passkey not stored: %+v", c.Login.Passkeys)
	}
	if added.RpID != "github.com" || added.UserName != "avery" || added.UserDisplayName != "Avery Work" ||
		added.RpName != "GitHub Work" || added.KeyCurve != "P-256" || added.KeyAlgorithm != "ECDSA" ||
		added.KeyType != "public-key" || !added.Discoverable || added.Counter != 0 {
		t.Fatalf("created passkey = %+v", *added)
	}
	if added.KeyValue == "" || len(added.UserHandle) == 0 || added.CreatedAt.IsZero() {
		t.Fatalf("created passkey lacks key material or dates: %+v", *added)
	}
	if added.Raw != nil {
		t.Fatalf("new passkey unexpectedly carries raw server JSON")
	}

	// The stored credential signs a real WebAuthn assertion that verifies
	// with its own public key.
	challenge := []byte("0123456789abcdef0123456789abcdef")
	assertion, _, err := passkey.MakeAssertion(*added, webauthn.AssertionOptions{
		RPID: "github.com", Origin: "https://github.com", Challenge: challenge, UserVerified: true,
	})
	if err != nil {
		t.Fatalf("MakeAssertion: %v", err)
	}
	spki, err := passkey.PublicKeySPKI(*added)
	if err != nil {
		t.Fatalf("PublicKeySPKI: %v", err)
	}
	if _, err := webauthn.VerifyAssertion(assertion, webauthn.VerifyAssertionOptions{
		RPID: "github.com", Origin: "https://github.com", Challenge: challenge, PublicKeySPKI: spki,
	}); err != nil {
		t.Fatalf("VerifyAssertion: %v", err)
	}

	// Rename through the passkey row's menu.
	clickMoreOptions(t, tt, "GitHub Work")
	if err := tt.Click("Rename passkey…"); err != nil {
		t.Fatalf("click Rename passkey: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Passkey details") {
		t.Fatalf("passkey details dialog did not open: %q", tt.Texts())
	}
	setDialogField(t, tt, "Account name", "avery@work.example")
	setDialogField(t, tt, "Display name", "Avery at Work")
	setDialogField(t, tt, "Site", "GitHub Work 2")
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("save rename: %v", err)
	}
	tt.Frame()
	c = a.vault.Peek().ByID("1")
	if len(c.Login.Passkeys) != 2 {
		t.Fatalf("passkeys after rename = %d", len(c.Login.Passkeys))
	}
	var renamed vault.Passkey
	for _, p := range c.Login.Passkeys {
		if p.CredentialID == added.CredentialID {
			renamed = p
		}
	}
	if renamed.UserName != "avery@work.example" || renamed.UserDisplayName != "Avery at Work" || renamed.RpName != "GitHub Work 2" {
		t.Fatalf("renamed passkey = %+v", renamed)
	}
	if renamed.KeyValue != added.KeyValue || renamed.RpID != added.RpID || renamed.Counter != added.Counter {
		t.Fatalf("rename changed immutable credential fields: %+v", renamed)
	}

	// Delete needs the confirmation; cancelling leaves the passkey.
	clickMoreOptions(t, tt, "GitHub Work 2")
	if err := tt.Click("Delete passkey"); err != nil {
		t.Fatalf("click Delete passkey: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Delete passkey for GitHub Work 2?") {
		t.Fatalf("delete confirmation missing: %q", tt.Texts())
	}
	if err := tt.Click("Cancel"); err != nil {
		t.Fatalf("cancel delete: %v", err)
	}
	tt.Frame()
	if len(a.vault.Peek().ByID("1").Login.Passkeys) != 2 {
		t.Fatal("cancelling delete removed the passkey")
	}
	clickMoreOptions(t, tt, "GitHub Work 2")
	if err := tt.Click("Delete passkey"); err != nil {
		t.Fatalf("click Delete passkey again: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("confirm delete: %v", err)
	}
	tt.Frame()
	c = a.vault.Peek().ByID("1")
	if len(c.Login.Passkeys) != 1 || c.Login.Passkeys[0].CredentialID != "" {
		t.Fatalf("passkeys after delete = %+v", c.Login.Passkeys)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

func TestPasskeyCreateShowsValidationError(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	a.selected.Set("1")
	tt.Frame()
	if err := tt.Click("Add passkey…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// A non-localhost http origin is not a WebAuthn origin.
	setDialogField(t, tt, "Origin", "http://github.com")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.PasskeyErrOrigin()) {
		t.Fatalf("origin error not shown: %q", tt.Texts())
	}
	if a.passkeyDialog.Peek() == nil {
		t.Fatal("dialog closed on validation error")
	}
	if got := len(a.vault.Peek().ByID("1").Login.Passkeys); got != 1 {
		t.Fatalf("passkeys = %d after failed create", got)
	}
	// A relying party from another domain is refused too.
	setDialogField(t, tt, "Origin", "https://example.com")
	setDialogField(t, tt, "Relying party ID", "github.com")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(locales.PasskeyErrOriginMismatch()) {
		t.Fatalf("rp/origin mismatch error not shown: %q", tt.Texts())
	}
	if a.passkeyDialog.Peek() == nil {
		t.Fatal("dialog closed on mismatch error")
	}
}

func TestPasskeyRemoteCreateRenameDelete(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()
	f.enforceRevision = true
	a, tt := newRemoteApp(t, f)

	// Seed a login on the server and in the vault.
	stored, err := a.session.CreateCipher(context.Background(), vault.Cipher{
		Type: vault.TypeLogin, Name: "Passkey Site",
		Login: &vault.Login{Username: "avery", URIs: []vault.LoginURI{{URI: "https://example.com"}}},
	})
	if err != nil {
		t.Fatalf("seed cipher: %v", err)
	}
	a.vault.Update(func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
	tt.Frame()
	a.selected.Set(stored.ID)
	tt.Frame()

	if err := tt.Click("Add passkey…"); err != nil {
		t.Fatalf("Add passkey: %v", err)
	}
	tt.Frame()
	if !tt.HasText("example.com") || !tt.HasText("https://example.com") {
		t.Fatalf("defaults missing: %q", tt.Texts())
	}
	setDialogField(t, tt, "Display name", "Avery at Example")
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("Save passkey: %v", err)
	}
	waitFor(t, tt, func() bool {
		c := a.vault.Peek().ByID(stored.ID)
		return c.Login != nil && len(c.Login.Passkeys) == 1 && c.Login.Passkeys[0].CredentialID != ""
	})
	c := a.vault.Peek().ByID(stored.ID)
	p := c.Login.Passkeys[0]
	if p.RpID != "example.com" || p.UserName != "avery" || p.KeyValue == "" {
		t.Fatalf("synced passkey = %+v", p)
	}

	// The server stored the encrypted passkey and a fresh sync returns it.
	f.mu.Lock()
	serverCiphers := append([]bitwarden.WireCipher(nil), f.ciphers...)
	f.mu.Unlock()
	var wire bitwarden.WireCipher
	for _, w := range serverCiphers {
		if w.ID == stored.ID {
			wire = w
		}
	}
	if wire.Login == nil || len(wire.Login.Fido2Credentials) == 0 || string(wire.Login.Fido2Credentials) == "null" {
		t.Fatalf("server cipher has no passkey data: %+v", wire.Login)
	}
	fidoJSON := string(wire.Login.Fido2Credentials)
	if strings.Contains(fidoJSON, p.KeyValue) || strings.Contains(fidoJSON, "Avery at Example") || strings.Contains(fidoJSON, "example.com") {
		t.Fatalf("plaintext passkey data reached the server: %s", fidoJSON)
	}
	synced, err := a.session.Sync(context.Background())
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if got := synced.ByID(stored.ID); len(got.Login.Passkeys) != 1 || got.Login.Passkeys[0].CredentialID != p.CredentialID || got.Login.Passkeys[0].KeyValue != p.KeyValue {
		t.Fatalf("synced passkey mismatch: %+v", got.Login.Passkeys)
	}

	// Rename syncs to the server.
	clickMoreOptions(t, tt, "Passkey Site")
	if err := tt.Click("Rename passkey…"); err != nil {
		t.Fatalf("Rename passkey: %v", err)
	}
	tt.Frame()
	setDialogField(t, tt, "Account name", "avery@example.com")
	setDialogField(t, tt, "Display name", "Avery Renamed")
	if err := tt.Click("Save"); err != nil {
		t.Fatalf("Save rename: %v", err)
	}
	waitFor(t, tt, func() bool {
		c := a.vault.Peek().ByID(stored.ID)
		return len(c.Login.Passkeys) == 1 && c.Login.Passkeys[0].UserName == "avery@example.com" && c.Login.Passkeys[0].UserDisplayName == "Avery Renamed"
	})
	synced, err = a.session.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := synced.ByID(stored.ID).Login.Passkeys; len(got) != 1 || got[0].UserName != "avery@example.com" {
		t.Fatalf("renamed passkey not synced: %+v", got)
	}

	// Delete syncs an empty fido2Credentials array to the server.
	clickMoreOptions(t, tt, "Passkey Site")
	if err := tt.Click("Delete passkey"); err != nil {
		t.Fatalf("Delete passkey: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatalf("confirm delete: %v", err)
	}
	waitFor(t, tt, func() bool {
		c := a.vault.Peek().ByID(stored.ID)
		return c.Login != nil && len(c.Login.Passkeys) == 0
	})
	synced, err = a.session.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := synced.ByID(stored.ID).Login.Passkeys; len(got) != 0 {
		t.Fatalf("deleted passkey still synced: %+v", got)
	}
	f.mu.Lock()
	for _, w := range f.ciphers {
		if w.ID == stored.ID && (w.Login == nil || string(w.Login.Fido2Credentials) != "[]") {
			t.Fatalf("server did not receive empty passkey array: %+v", w.Login)
		}
	}
	f.mu.Unlock()
}

func TestPasskeyRemoteStaleEditRefreshes(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()
	f.enforceRevision = true
	a, tt := newRemoteApp(t, f)

	stored, err := a.session.CreateCipher(context.Background(), vault.Cipher{
		Type: vault.TypeLogin, Name: "Stale Passkey",
		Login: &vault.Login{Username: "avery", URIs: []vault.LoginURI{{URI: "https://example.com"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.vault.Update(func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
	tt.Frame()

	// Add a passkey locally in the vault copy and save it once so the
	// server holds a revision this copy knows.
	challenge := []byte("0123456789abcdef0123456789abcdef")
	reg, err := passkey.Create(passkey.CreateOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: challenge,
		UserName: "avery", RPName: "Example", UserVerified: true, Discoverable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	withPasskey, _ := passkey.WithPasskey(stored, reg.Passkey)
	saved, err := a.session.UpdateCipher(context.Background(), withPasskey)
	if err != nil {
		t.Fatal(err)
	}
	a.vault.Update(func(v vault.Vault) vault.Vault { return v.Upsert(saved) })
	tt.Frame()

	var toasts []string
	a.toastFn = func(title, description, kind string) { toasts = append(toasts, description) }
	// Someone else edits the item on the server.
	f.mu.Lock()
	for i := range f.ciphers {
		if f.ciphers[i].ID == stored.ID {
			f.ciphers[i].RevisionDate = "2026-12-31T23:59:59.999999Z"
		}
	}
	f.mu.Unlock()

	if err := a.renamePasskey(stored.ID, reg.Passkey.CredentialID, "changed", "Changed", "Example"); err != nil {
		t.Fatalf("renamePasskey: %v", err)
	}
	waitFor(t, tt, func() bool { return len(toasts) > 0 })
	if toasts[0] != locales.ToastStaleEditBody() {
		t.Fatalf("toast = %q, want stale edit message", toasts[0])
	}
	if a.passkeyDialog.Peek() != nil {
		t.Fatal("passkey dialog left open after stale edit")
	}
}

func TestPasskeyErrorsAreLocalizedWithoutSecrets(t *testing.T) {
	reg, err := passkey.Create(passkey.CreateOptions{
		RPID: "example.com", Origin: "https://example.com",
		Challenge: []byte("0123456789abcdef0123456789abcdef"),
		UserName:  "avery", UserVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		err  error
		want string
	}{
		{webauthn.ErrOriginNotAllowed, locales.PasskeyErrOrigin()},
		{webauthn.ErrUnsupportedAlgorithm, locales.PasskeyErrAlgorithm()},
		{webauthn.ErrInvalidUserHandle, locales.PasskeyErrUserHandle()},
		{bitwarden.ErrPasskeyNotSupported, locales.PasskeyErrServerUnsupported()},
		{passkey.ValidateRename(passkey.Rename{UserName: strings.Repeat("x", 300)}), locales.PasskeyErrNameTooLong()},
		{errPasskeyNotFound, locales.PasskeyErrNotFound()},
	}
	for _, tc := range cases {
		got := passkeyErrorMessage(tc.err, "example.com")
		if got != tc.want {
			t.Errorf("passkeyErrorMessage(%v) = %q, want %q", tc.err, got, tc.want)
		}
		if reg.Passkey.KeyValue != "" && strings.Contains(got, reg.Passkey.KeyValue) {
			t.Errorf("error message leaked key material: %q", got)
		}
	}
	if got := passkeyErrorMessage(webauthn.ErrRPIDNotAllowed, "not a domain"); got != locales.PasskeyErrRPID() {
		t.Errorf("invalid rpID message = %q", got)
	}
	if got := passkeyErrorMessage(webauthn.ErrRPIDNotAllowed, "example.com"); got != locales.PasskeyErrOriginMismatch() {
		t.Errorf("mismatch message = %q", got)
	}
	if got := passkeyErrorMessage(errors.New("unexpected"), "example.com"); got != locales.PasskeyErrInvalid() {
		t.Errorf("generic message = %q", got)
	}
}

func TestPasskeyServerDroppedToastSaysItemWasSaved(t *testing.T) {
	a := newApp()
	var title, body string
	a.toastFn = func(t1, t2, _ string) { title, body = t1, t2 }
	a.reportWriteErrorForSlot(nil, bitwarden.ErrPasskeyNotSupported)
	if title != locales.ToastPasskeyServerDroppedTitle() {
		t.Fatalf("toast title = %q, want %q", title, locales.ToastPasskeyServerDroppedTitle())
	}
	if body != locales.PasskeyErrServerUnsupported() {
		t.Fatalf("toast body = %q", body)
	}
	if !strings.Contains(body, "saved") {
		t.Fatalf("dropped-passkey toast must say the item was saved: %q", body)
	}
}

// Creating a passkey needs an editable login whose secrets are visible.
func TestPasskeyPermissions(t *testing.T) {
	org := vault.Cipher{ID: "org-1", Type: vault.TypeLogin, Name: "Org", OrganizationID: "o1", Edit: true, ViewPassword: false,
		Login: &vault.Login{Username: "u"}}
	if canManagePasskeys(org) {
		t.Fatal("hidePasswords org login allowed passkey management")
	}
	org.ViewPassword = true
	org.Edit = false
	if canManagePasskeys(org) {
		t.Fatal("view-only org login allowed passkey management")
	}
	org.Edit = true
	if !canManagePasskeys(org) {
		t.Fatal("editable org login refused passkey management")
	}
	del := org
	now := time.Now()
	del.DeletedAt = &now
	if canManagePasskeys(del) {
		t.Fatal("trashed login allowed passkey management")
	}
	if canManagePasskeys(vault.Cipher{Type: vault.TypeNote, Name: "Note"}) {
		t.Fatal("note allowed passkey management")
	}
}
