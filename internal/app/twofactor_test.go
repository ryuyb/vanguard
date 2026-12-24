package app

import (
	"testing"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

// waitScreen frames until cond holds or the timeout passes.
func waitScreen(t *testing.T, tt *ui.Tester, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(3 * time.Millisecond)
	}
	t.Fatalf("condition never held; texts=%q", tt.Texts())
}

// A sign-in that answers two-step verification shows the code screen, and
// a correct code opens the vault.
func TestTwoFactorSignInFlow(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()
	if _, err := bitwarden.RegisterAccount(t.Context(), f.url(), "Fake User", fakeEmail, fakePassword, ""); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	// Turn two-step verification on for the account after seeding it.
	f.twoFactorCode = "123456"

	a := newApp()
	a.online = true
	tt := ui.NewTester(a.view, 1080, 680)
	clickLabel(t, tt, "Server address")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(f.url())
	clickLabel(t, tt, "Email address")
	tt.Type(fakeEmail)
	clickLabel(t, tt, "Master password")
	tt.Type(fakePassword)
	if err := tt.Click("Log in"); err != nil {
		t.Fatal(err)
	}
	// The password grant answers the 2FA challenge: the code screen shows.
	waitScreen(t, tt, func() bool { return a.twoFactor.Peek() != nil })
	tt.Frame()
	if !tt.HasText("Two-step verification") || !tt.HasText("Verification code") {
		t.Fatalf("2FA screen missing texts: %q", tt.Texts())
	}
	if a.screen.Peek() != screenLogin {
		t.Fatalf("screen = %v, want login screen with 2FA step", a.screen.Peek())
	}

	// A wrong code is refused and the screen stays.
	clickLabel(t, tt, "Verification code")
	tt.Type("000000")
	if err := tt.Click("Verify"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool {
		tt.Frame()
		return a.authErr.Peek() != "" && !a.loggingIn.Peek()
	})
	tt.Frame()
	if !tt.HasText("That code was not accepted. Try again.") {
		t.Fatalf("missing wrong-code message: %q", tt.Texts())
	}
	if a.twoFactor.Peek() == nil {
		t.Fatal("2FA screen closed after a wrong code")
	}

	// The right code opens the vault.
	clickLabel(t, tt, "Verification code")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("123456")
	if err := tt.Click("Verify"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool { return a.screen.Peek() == screenVault })
	if a.session == nil || a.session.Locked() {
		t.Fatalf("no open session after the two-factor sign-in")
	}
	if a.twoFactor.Peek() != nil {
		t.Fatal("2FA pending value left behind")
	}
}

// "Use password instead" returns to the log-in form and clears the pending
// 2FA state.
func TestTwoFactorBackToPassword(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()
	if _, err := bitwarden.RegisterAccount(t.Context(), f.url(), "Fake User", fakeEmail, fakePassword, ""); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	// Turn two-step verification on for the account after seeding it.
	f.twoFactorCode = "123456"
	a := newApp()
	a.online = true
	tt := ui.NewTester(a.view, 1080, 680)
	clickLabel(t, tt, "Server address")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(f.url())
	clickLabel(t, tt, "Email address")
	tt.Type(fakeEmail)
	clickLabel(t, tt, "Master password")
	tt.Type(fakePassword)
	if err := tt.Click("Log in"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool { return a.twoFactor.Peek() != nil })
	tt.Frame()
	if err := tt.Click("Use password instead"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.twoFactor.Peek() != nil {
		t.Fatal("pending 2FA not cleared by the back link")
	}
	if !tt.HasText("Log in") {
		t.Fatalf("back link did not return to the log-in form: %q", tt.Texts())
	}
}

// The email provider: the code screen offers "Send code", which asks the
// server for an email code. After the send the subtitle says so.
func TestTwoFactorEmailProviderSendsCode(t *testing.T) {
	a := newApp()
	a.twoFactor.Set(&twoFactorPending{
		Server:    "https://vault.example.com",
		Email:     "avery@example.com",
		Password:  "pw",
		Providers: []string{"1"},
		Provider:  bitwarden.TwoFactorEmail,
	})
	// A client that is not ready fails the send; the button must still
	// exist and the screen must render without a window connection.
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()
	if !tt.HasText("Send code") || !tt.HasText("Send a code to your email, then enter it here.") {
		t.Fatalf("email provider texts missing: %q", tt.Texts())
	}
	// One provider: no switcher to choose from.
	if tt.HasText("Authenticator") || tt.HasText("Recovery code") {
		t.Fatalf("provider switcher shown with a single provider: %q", tt.Texts())
	}

	// Both providers present: the switcher offers Authenticator and Email.
	a.twoFactor.Set(&twoFactorPending{
		Server: "https://vault.example.com", Email: "avery@example.com", Password: "pw",
		Providers: []string{"0", "1"}, Provider: bitwarden.TwoFactorAuthenticator,
	})
	tt.Frame()
	if !tt.HasText("Authenticator") || !tt.HasText("Email") {
		t.Fatalf("provider switcher missing options: %q", tt.Texts())
	}
}

// A read-only item (a type this version does not support) is shown with
// the read-only badge and hint, has no Edit button, and edit/trash/delete
// refuse it with an explanation.
func TestReadOnlyItemIsNotEditable(t *testing.T) {
	a := openVault()
	future := vault.Cipher{ID: "future", Type: vault.CipherType(9), Name: "Future item"}
	a.vault.Update(func(v vault.Vault) vault.Vault {
		return v.Upsert(future)
	})
	a.selected.Set("future")
	var toasts []string
	a.toastFn = func(title, description, kind string) { toasts = append(toasts, description) }
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()
	if !tt.HasText("Read-only") || !tt.HasText("This item was saved by a newer version of the server and can't be edited here.") {
		t.Fatalf("read-only badge/hint missing: %q", tt.Texts())
	}
	if !tt.HasText("Unsupported item") {
		t.Fatalf("read-only item not described as unsupported: %q", tt.Texts())
	}
	if err := tt.Click("Edit item"); err == nil {
		t.Fatal("Edit item control is clickable on a read-only item")
	}

	c := a.vault.Peek().ByID("future")
	a.editCipher(c)
	if a.editing.Peek() != nil {
		t.Fatal("edit dialog opened for a read-only item")
	}
	a.TrashCipher(c, true)
	if len(toasts) == 0 {
		t.Fatal("trashing a read-only item did not explain itself")
	}
	if a.vault.Peek().ByID("future").Deleted() {
		t.Fatal("read-only item was trashed")
	}
	a.deleteForever(c)
	if a.confirmOpen.Peek() {
		t.Fatal("delete confirmation opened for a read-only item")
	}
}
