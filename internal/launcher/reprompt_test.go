package launcher

import (
	"testing"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

func TestRepromptInQuickAccess(t *testing.T) {
	v := vault.Vault{
		Ciphers: []vault.Cipher{
			{
				ID: "p1", Type: vault.TypeLogin, Name: "Bank", Reprompt: 1,
				Login: &vault.Login{
					Username: "alice",
					Password: "bank-secret-password",
					TOTP:     "JBSWY3DPEHPK3PXP",
				},
			},
		},
	}
	sig := ui.NewSignalFunc(v, func(a, b vault.Vault) bool { return false })
	l := New(sig, func() bool { return true }, func(vault.Cipher) {})
	l.VerifyPassword = func(pw string, done func(bool)) {
		done(pw == "correct-master")
	}
	var copied string
	l.OnCopy = func(text string) { copied = text }

	tt := ui.NewTester(l.view, panelWidth, minHeight)
	tt.Frame()

	// Trying to enter details on a Reprompt item opens the inline reprompt view.
	l.enterDetail()
	tt.Frame()
	if l.repromptItem.Peek() == nil {
		t.Fatal("expected inline reprompt prompt before opening protected detail")
	}
	if l.detailID.Peek() != "" {
		t.Fatal("detail opened without master password verification")
	}

	// Wrong password keeps reprompt open and shows error.
	l.repromptInput.Set("wrong")
	l.submitReprompt()
	tt.Frame()
	if l.repromptItem.Peek() == nil || l.repromptErr.Peek() == "" {
		t.Fatalf("expected error on wrong password: err=%q", l.repromptErr.Peek())
	}

	// Correct password opens the detail view.
	l.repromptInput.Set("correct-master")
	l.submitReprompt()
	tt.Frame()
	if l.repromptItem.Peek() != nil || l.detailID.Peek() != "p1" {
		t.Fatalf("expected detail p1 after verify: reprompt=%v detail=%q", l.repromptItem.Peek(), l.detailID.Peek())
	}

	// Hiding resets reprompt unlock, so quick-copy password requires verification again.
	l.hide()
	tt.Frame()
	l.quickCopy(quickPassword)
	tt.Frame()
	if copied != "" {
		t.Fatalf("password copied without reprompt after hide: %q", copied)
	}
	if l.repromptItem.Peek() == nil {
		t.Fatal("expected reprompt on quickCopy password after hide")
	}

	l.repromptInput.Set("correct-master")
	l.submitReprompt()
	tt.Frame()
	if copied != "bank-secret-password" {
		t.Fatalf("copied = %q, want bank-secret-password", copied)
	}
}
