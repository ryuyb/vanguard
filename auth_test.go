package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// A new install opens on the log-in form: the vault's columns do not show
// until an email and a master password are entered.
func TestLoginScreen(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1080, 680)

	if !tt.HasText("Log in to vanguard") {
		t.Fatalf("no log-in form: %q", tt.Texts())
	}
	if tt.HasText("All items") {
		t.Fatalf("the vault shows before logging in: %q", tt.Texts())
	}

	// An empty submit says what is missing and stays on the form.
	if err := tt.Click("Log in"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Enter your email address.") || !tt.HasText("Enter your master password.") {
		t.Fatalf("no validation messages: %q", tt.Texts())
	}
	if a.screen.Peek() != screenLogin {
		t.Fatalf("screen = %v after an empty submit", a.screen.Peek())
	}

	// An email that is not one is refused.
	clickLabel(t, tt, "Email address")
	tt.Type("not-an-email")
	if err := tt.Click("Log in"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Enter a valid email address.") {
		t.Fatalf("no email format message: %q", tt.Texts())
	}

	// A valid email with a password opens the vault.
	clickLabel(t, tt, "Email address")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("ada.lovelace@example.com")
	if err := tt.Click("Master password"); err != nil {
		t.Fatal(err)
	}
	tt.Type("correct horse")
	if err := tt.Click("Log in"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen.Peek() != screenVault {
		t.Fatalf("screen = %v after logging in", a.screen.Peek())
	}
	if !tt.HasText("All items") {
		t.Fatalf("the vault does not show after logging in: %q", tt.Texts())
	}
	if a.user.Name != "Ada Lovelace" || a.user.Email != "ada.lovelace@example.com" {
		t.Errorf("user = %+v", a.user)
	}
	if a.account.MasterPassword != "correct horse" {
		t.Errorf("master password = %q", a.account.MasterPassword)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// Remember my email keeps the address for the next log-in, and the check
// box being off keeps it from being kept.
func TestRememberEmail(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1080, 680)

	tt.Type("ryuyb@example.com")
	clickLabel(t, tt, "Master password")
	tt.Type("hunter22")
	if err := tt.Click("Remember my email"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Log in"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.savedEmail != "ryuyb@example.com" {
		t.Errorf("savedEmail = %q, want the address", a.savedEmail)
	}

	// Sign out returns to the log-in form with the email filled in.
	a.signOut()
	tt.Frame()
	if !tt.HasText("Log in to vanguard") {
		t.Fatalf("no log-in form after signing out: %q", tt.Texts())
	}
	if err := tt.Click("Email address"); err != nil {
		t.Fatal(err)
	}
	if got := tt.TextInputState().Text; got != "ryuyb@example.com" {
		t.Errorf("remembered email = %q, want ryuyb@example.com", got)
	}
	// Typing a new password and logging in again keeps the address.
	if err := tt.Click("Master password"); err != nil {
		t.Fatal(err)
	}
	tt.Type("hunter22")
	if err := tt.Click("Log in"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen.Peek() != screenVault {
		t.Fatalf("screen = %v after a second log-in", a.screen.Peek())
	}
}

// The sign-up form validates its fields, shows the master password's
// strength, and opens the vault for the new account.
func TestRegister(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1080, 680)

	if err := tt.Click("Create an account"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Create your account") {
		t.Fatalf("no sign-up form: %q", tt.Texts())
	}

	// Empty submit: every required field says what it wants.
	if err := tt.Click("Create account"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{
		"Enter your name.", "Enter your email address.",
		"Choose a master password.", "Confirm your master password.",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing validation %q: %q", want, tt.Texts())
		}
	}

	// Fill the form: a mismatch is refused.
	clickLabel(t, tt, "Name")
	tt.Type("Ada Lovelace")
	clickLabel(t, tt, "Email address")
	tt.Type("ada@example.com")
	clickLabel(t, tt, "Master password")
	tt.Type("correct horse battery")
	if !tt.HasText("Strength: Strong") {
		t.Errorf("no strength word for a long password: %q", tt.Texts())
	}
	clickLabel(t, tt, "Confirm password")
	tt.Type("correct horse")
	if err := tt.Click("Create account"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Passwords do not match.") {
		t.Fatalf("no mismatch message: %q", tt.Texts())
	}
	if a.screen.Peek() != screenRegister {
		t.Fatalf("screen = %v after a mismatched confirm", a.screen.Peek())
	}

	// A short password is refused.
	clickLabel(t, tt, "Master password")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("short")
	tt.Frame()
	if passwordScore("short") > 1 {
		t.Errorf("passwordScore(short) = %d", passwordScore("short"))
	}
	clickLabel(t, tt, "Confirm password")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("short")
	if err := tt.Click("Create account"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Use at least 8 characters.") {
		t.Fatalf("no short-password message: %q", tt.Texts())
	}

	// A long matching pair creates the account and opens the vault.
	clickLabel(t, tt, "Master password")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("correct horse battery")
	clickLabel(t, tt, "Confirm password")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("correct horse battery")
	clickLabel(t, tt, "Master password hint (optional)")
	tt.Type("the one with the horse")
	if err := tt.Click("Create account"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen.Peek() != screenVault {
		t.Fatalf("screen = %v after signing up", a.screen.Peek())
	}
	if a.user.Name != "Ada Lovelace" || a.user.Email != "ada@example.com" {
		t.Errorf("user = %+v", a.user)
	}
	if a.account.Hint != "the one with the horse" {
		t.Errorf("hint = %q", a.account.Hint)
	}
	if a.account.MasterPassword != "correct horse battery" {
		t.Errorf("master password = %q", a.account.MasterPassword)
	}
	if !tt.HasText("All items") {
		t.Fatalf("the vault does not show after signing up: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// Locking the vault shows the unlock form: a wrong password is refused,
// the right one opens the vault again, and the hint the account gave is
// shown.
func TestLockUnlock(t *testing.T) {
	a := newApp()
	a.signIn("Ada Lovelace", "ada@example.com", "correct horse", "the one with the horse", "")
	tt := ui.NewTester(a.view, 1080, 680)

	if !tt.HasText("All items") {
		t.Fatalf("no vault: %q", tt.Texts())
	}
	a.lock()
	tt.Frame()
	if !tt.HasText("Unlock your vault") {
		t.Fatalf("no unlock form: %q", tt.Texts())
	}
	if !tt.HasText("Master password hint: the one with the horse") {
		t.Errorf("the hint does not show: %q", tt.Texts())
	}
	if tt.HasText("All items") {
		t.Errorf("the vault shows while locked: %q", tt.Texts())
	}

	// A wrong password says so and clears the field.
	tt.Type("wrong password")
	if err := tt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Incorrect master password. Try again.") {
		t.Fatalf("no wrong-password message: %q", tt.Texts())
	}
	if a.locked.Peek() == false {
		t.Fatal("a wrong password unlocked the vault")
	}

	// The right one opens it.
	clickLabel(t, tt, "Master password")
	tt.Type("correct horse")
	if err := tt.Click("Unlock"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.locked.Peek() {
		t.Fatal("the vault is still locked")
	}
	if !tt.HasText("All items") {
		t.Fatalf("the vault does not show after unlocking: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// The user menu's Lock now locks, its Sign out returns to the log-in
// form, and Log out on the unlock form does the same.
func TestMenuLockAndSignOut(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	if err := tt.Click("Ryuyb"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Lock now"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.locked.Peek() || !tt.HasText("Unlock your vault") {
		t.Fatalf("Lock now: locked %v, texts %q", a.locked.Peek(), tt.Texts())
	}

	// Log out on the unlock form goes to the log-in form.
	if err := tt.Click("Log out"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen.Peek() != screenLogin {
		t.Fatalf("screen = %v after Log out", a.screen.Peek())
	}
	if !tt.HasText("Log in to vanguard") {
		t.Fatalf("no log-in form: %q", tt.Texts())
	}
	if a.locked.Peek() {
		t.Error("the unlock form's Log out left the vault locked")
	}

	// Log in again, then sign out from the user's menu.
	tt.Type("ryuyb@example.com")
	clickLabel(t, tt, "Master password")
	tt.Type("master-password")
	if err := tt.Click("Log in"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen.Peek() != screenVault {
		t.Fatalf("screen = %v after logging in", a.screen.Peek())
	}
	if err := tt.Click("Ryuyb"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Sign out"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen.Peek() != screenLogin {
		t.Fatalf("screen = %v after Sign out", a.screen.Peek())
	}
	if !tt.HasText("Log in to vanguard") {
		t.Fatalf("no log-in form after signing out: %q", tt.Texts())
	}
}

// Sending an empty field focuses it: Enter on the email goes to the
// password, and Enter on a password submits the form.
func TestEnterSubmits(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1080, 680)

	tt.Type("ryuyb@example.com")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if !tt.Focused("Master password") {
		t.Fatalf("Enter on the email did not move to the password")
	}
	tt.Type("master-password")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.screen.Peek() != screenVault {
		t.Fatalf("Enter on the password did not log in: screen %v", a.screen.Peek())
	}
}

// displayName makes a name from an email's local part, validEmail tells an
// address from what is not one, and passwordScore rates a password.
func TestAuthHelpers(t *testing.T) {
	for _, c := range []struct{ email, want string }{
		{"ryuyb@example.com", "Ryuyb"},
		{"ada.lovelace@example.com", "Ada Lovelace"},
		{"grace_hopper+work@navy.mil", "Grace Hopper Work"},
		{"@example.com", "You"},
	} {
		if got := displayName(c.email); got != c.want {
			t.Errorf("displayName(%q) = %q, want %q", c.email, got, c.want)
		}
	}
	for _, c := range []struct {
		email string
		ok    bool
	}{
		{"ryuyb@example.com", true},
		{"a@b.co", true},
		{"", false},
		{"ryuyb", false},
		{"ryuyb@", false},
		{"@example.com", false},
		{"ryuyb@example", false},
		{"ryuyb@@example.com", false},
		{"ryuyb @example.com", false},
		{"ryuyb@example.", false},
	} {
		if got := validEmail(c.email); got != c.ok {
			t.Errorf("validEmail(%q) = %v, want %v", c.email, got, c.ok)
		}
	}
	if got := passwordScore(""); got != -1 {
		t.Errorf("passwordScore(\"\") = %d, want -1", got)
	}
	if got := passwordScore("password"); got >= passwordScore("Tr0ub4dor&3-horse") {
		t.Errorf("a weak password scores as high as a strong one: %d vs %d",
			passwordScore("password"), passwordScore("Tr0ub4dor&3-horse"))
	}
	if got := passwordScore("Tr0ub4dor&3-horse"); got != 4 {
		t.Errorf("passwordScore(a long mixed password) = %d, want 4", got)
	}
}

// The server address sits first on the log-in and sign-up forms: a fresh
// form starts with the Bitwarden cloud, a custom address is validated,
// kept with the account, shown on the unlock screen, and used again by
// the next form.
func TestServerAddress(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1080, 680)

	// A fresh log-in form starts with the default server.
	if err := tt.Click("Server address"); err != nil {
		t.Fatal(err)
	}
	if got := tt.TextInputState().Text; got != defaultServer {
		t.Fatalf("default server = %q, want %q", got, defaultServer)
	}

	// A server address that is not an http(s) URL is refused.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("vault.example.com")
	clickLabel(t, tt, "Email address")
	tt.Type("ryuyb@example.com")
	clickLabel(t, tt, "Master password")
	tt.Type("master-password")
	if err := tt.Click("Log in"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Enter a server address like https://vault.example.com.") {
		t.Fatalf("no server validation message: %q", tt.Texts())
	}
	if a.screen.Peek() != screenLogin {
		t.Fatalf("screen = %v after a bad server address", a.screen.Peek())
	}

	// A self-hosted address is accepted, its trailing slash trimmed, and
	// kept with the account.
	clickLabel(t, tt, "Server address")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("https://vault.example.com/")
	if err := tt.Click("Log in"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen.Peek() != screenVault {
		t.Fatalf("screen = %v after logging in", a.screen.Peek())
	}
	if a.account.Server != "https://vault.example.com" {
		t.Errorf("account server = %q", a.account.Server)
	}

	// The unlock screen names the server.
	a.lock()
	tt.Frame()
	if !tt.HasText("vault.example.com") {
		t.Errorf("the server does not show on the unlock screen: %q", tt.Texts())
	}
	a.signOut()
	tt.Frame()

	// The next log-in form, and the sign-up form, start with the server
	// the account used.
	if err := tt.Click("Server address"); err != nil {
		t.Fatal(err)
	}
	if got := tt.TextInputState().Text; got != "https://vault.example.com" {
		t.Errorf("log-in server after sign out = %q", got)
	}
	if err := tt.Click("Create an account"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Server address"); err != nil {
		t.Fatal(err)
	}
	if got := tt.TextInputState().Text; got != "https://vault.example.com" {
		t.Errorf("sign-up server = %q", got)
	}

	// Signing up on another server from the sign-up form uses it.
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("http://localhost:8222")
	clickLabel(t, tt, "Name")
	tt.Type("Ada Lovelace")
	clickLabel(t, tt, "Email address")
	tt.Type("ada@example.com")
	clickLabel(t, tt, "Master password")
	tt.Type("correct horse battery")
	clickLabel(t, tt, "Confirm password")
	tt.Type("correct horse battery")
	if err := tt.Click("Create account"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.screen.Peek() != screenVault {
		t.Fatalf("screen = %v after signing up", a.screen.Peek())
	}
	if a.account.Server != "http://localhost:8222" {
		t.Errorf("account server after sign-up = %q", a.account.Server)
	}
}

// normalizeServer trims an address and accepts only an http or https URL
// with a host; serverHost shortens one to its host.
func TestServerHelpers(t *testing.T) {
	for _, c := range []struct {
		in   string
		want string
		ok   bool
	}{
		{"https://vault.bitwarden.com", "https://vault.bitwarden.com", true},
		{"https://vault.example.com/", "https://vault.example.com", true},
		{" http://localhost:8222 ", "http://localhost:8222", true},
		{"", "", false},
		{"vault.example.com", "", false},
		{"ftp://vault.example.com", "", false},
		{"https://", "", false},
		{"https://vault example.com", "", false},
	} {
		got, ok := normalizeServer(c.in)
		if got != c.want || ok != c.ok {
			t.Errorf("normalizeServer(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.ok)
		}
	}
	for _, c := range []struct{ in, want string }{
		{"https://vault.bitwarden.com", "vault.bitwarden.com"},
		{"http://localhost:8222/", "localhost:8222"},
		{"vault.example.com", "vault.example.com"},
	} {
		if got := serverHost(c.in); got != c.want {
			t.Errorf("serverHost(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
