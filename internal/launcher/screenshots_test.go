package launcher

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

func writePNG(t *testing.T, dir, name string, img image.Image) {
	t.Helper()
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	t.Log("wrote", path)
}

// TestWriteScreenshots renders the quick-access panel for the README:
//
//	SCREENSHOTS=docs/screenshots go test ./internal/launcher -run TestWriteScreenshots
func TestWriteScreenshots(t *testing.T) {
	dir := os.Getenv("SCREENSHOTS")
	if dir == "" {
		t.Skip("set SCREENSHOTS to a directory to write screenshots into")
	}
	v := ui.NewSignalFunc(vault.SeededVault(), func(a, b vault.Vault) bool { return false })

	// The list page, as summoning the panel shows it: the items opened last,
	// or when there are none yet, favorites and the latest changed.
	l := New(v, func() bool { return true }, func(vault.Cipher) {})
	tt := ui.NewTester(l.view, 680, 420)
	tt.Frame()
	writePNG(t, dir, "quick-access-list.png", tt.Image())

	// Typing narrows the list.
	tt.Key(0, 0)
	tt.Type("git")
	tt.Frame()
	writePNG(t, dir, "quick-access-search.png", tt.Image())

	// → opens GitHub's detail page in the panel.
	l = New(v, func() bool { return true }, func(vault.Cipher) {})
	tt = ui.NewTester(l.view, 680, 420)
	tt.Frame()
	tt.Type("git")
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	writePNG(t, dir, "quick-access-detail.png", tt.Image())
}
