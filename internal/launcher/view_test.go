package launcher

import (
	"testing"

	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

// The panel shows the vault's items before a search, filters them as the
// query types, and Enter chooses the item highlighted.
func TestPanelShowsVaultItems(t *testing.T) {
	v := ui.NewSignalFunc(testVault(), func(a, b vault.Vault) bool { return false })
	var picked vault.Cipher
	l := New(v, func() bool { return true }, func(c vault.Cipher) { picked = c })
	tt := ui.NewTester(l.view, 680, 300)

	tt.Frame()
	if !tt.HasText("GitHub") || !tt.HasText("Recovery codes") {
		t.Fatalf("no vault items in the panel: %q", tt.Texts())
	}
	if tt.HasText("Trashed") {
		t.Fatal("a trashed item shows")
	}
	if !tt.HasText("Recent") {
		t.Errorf("no Recent heading: %q", tt.Texts())
	}

	// Typing narrows the list.
	l.query.Set("rec")
	tt.Frame()
	if len(l.results.Peek()) != 1 || l.results.Peek()[0].ID != "3" {
		t.Fatalf("results for rec = %+v", l.results.Peek())
	}
	tt.Frame()
	if tt.HasText("GitHub") {
		t.Errorf("GitHub still shows with the query rec: %q", tt.Texts())
	}

	// Enter chooses the highlighted one.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if picked.ID != "3" {
		t.Fatalf("chose %+v, want the note", picked)
	}

	// A locked vault says to unlock it.
	l.query.Set("")
	locked := New(v, func() bool { return false }, func(vault.Cipher) {})
	lt := ui.NewTester(locked.view, 680, 300)
	lt.Frame()
	if !lt.HasText("Unlock the vault") {
		t.Fatalf("a locked vault does not say so: %q", lt.Texts())
	}
	if lt.HasText("GitHub") {
		t.Errorf("a locked vault still lists items: %q", lt.Texts())
	}
}
