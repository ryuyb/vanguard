package launcher

import (
	"image"
	"image/color"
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

func TestPanelWebsiteIconHookUpdatesCleanly(t *testing.T) {
	v := ui.NewSignalFunc(testVault(), func(a, b vault.Vault) bool { return false })
	l := New(v, func() bool { return true }, func(vault.Cipher) {})
	rev := ui.NewSignal(0)
	var icon ui.ImageSource
	l.WebsiteIconRev = rev
	l.WebsiteIcon = func(c vault.Cipher) ui.ImageSource {
		if c.ID == "1" {
			return icon
		}
		return nil
	}

	tt := ui.NewTester(l.view, 680, 320)
	tt.Frame()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("untracked reads before icon = %v", got)
	}

	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	img.SetRGBA(0, 0, color.RGBA{R: 36, G: 87, B: 214, A: 255})
	icon = ui.NewBitmap(img)
	rev.Set(1)
	tt.Frame()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("untracked reads with icon = %v", got)
	}

	// Open detail page for the login item with a website icon.
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("untracked reads on detail page = %v", got)
	}

	// Clearing the icon falls back to monogram cleanly.
	icon = nil
	rev.Set(2)
	tt.Frame()
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("untracked reads after clearing icon = %v", got)
	}
}
