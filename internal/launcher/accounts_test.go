package launcher

import (
	"testing"

	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

func TestQuickAccessMultiAccountScopeAndBadges(t *testing.T) {
	v := vault.Vault{
		Ciphers: []vault.Cipher{
			{ID: "c-p1", Type: vault.TypeLogin, Name: "GitHub Personal", Login: &vault.Login{Username: "avery-dev"}},
			{ID: "c-w1", Type: vault.TypeLogin, Name: "GitHub Work", Login: &vault.Login{Username: "avery-acme"}},
		},
	}
	vsig := ui.NewSignalFunc(v, func(vault.Vault, vault.Vault) bool { return false })
	l := New(vsig, func() bool { return true }, nil)
	l.Accounts = func() []AccountScope {
		return []AccountScope{
			{ID: "acc-p", Label: "Personal", Host: "vault.bitwarden.com"},
			{ID: "acc-w", Label: "Work", Host: "vw.acme.internal"},
		}
	}
	l.AccountOf = func(id string) string {
		if id == "c-p1" {
			return "acc-p"
		}
		return "acc-w"
	}
	l.AccountBadge = func(id string) string {
		if id == "c-p1" {
			return "Personal"
		}
		return "Work"
	}

	tt := ui.NewTester(l.view, panelWidth, maxHeight)
	tt.Frame()

	l.query.Set("GitHub")
	tt.Frame()
	if got := len(l.results.Peek()); got != 2 {
		t.Fatalf("results in All scope = %d, want 2", got)
	}
	if !tt.HasText("Personal") || !tt.HasText("Work") {
		t.Fatalf("expected account badges in Quick Access rows: %q", tt.Texts())
	}

	// Cycle scope to Personal only.
	l.cycleAccountScope()
	tt.Frame()
	if got := len(l.results.Peek()); got != 1 || l.results.Peek()[0].ID != "c-p1" {
		t.Fatalf("results in Personal scope = %+v, want only c-p1", l.results.Peek())
	}

	// Cycle scope to Work only.
	l.cycleAccountScope()
	tt.Frame()
	if got := len(l.results.Peek()); got != 1 || l.results.Peek()[0].ID != "c-w1" {
		t.Fatalf("results in Work scope = %+v, want only c-w1", l.results.Peek())
	}

	// Cycle wraps back to All.
	l.cycleAccountScope()
	tt.Frame()
	if got := len(l.results.Peek()); got != 2 {
		t.Fatalf("results after wrapping to All = %d, want 2", got)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked UI reads: %v", u)
	}
}
