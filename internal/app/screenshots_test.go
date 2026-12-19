package app

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// writePNG encodes img into dir/name.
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

// renderLight draws view at 2 device pixels per DIP.
func renderLight(t *testing.T, dir, name string, view func(), w, h int) {
	t.Helper()
	writePNG(t, dir, name, ui.Render(view, w, h, 2))
}

// renderDark draws view in the dark appearance, through a Tester.
func renderDark(t *testing.T, dir, name string, view func(), w, h int) {
	t.Helper()
	tt := ui.NewTester(view, float32(w), float32(h))
	tt.SetDark(true)
	tt.Frame()
	writePNG(t, dir, name, tt.Image())
}

// TestWriteScreenshots renders the README's screenshots into SCREENSHOTS:
//
//	SCREENSHOTS=docs/screenshots go test ./internal/app -run TestWriteScreenshots
func TestWriteScreenshots(t *testing.T) {
	dir := os.Getenv("SCREENSHOTS")
	if dir == "" {
		t.Skip("set SCREENSHOTS to a directory to write screenshots into")
	}

	// Log-in and sign-up: the forms a new install opens on.
	a := newApp()
	renderLight(t, dir, "login.png", a.view, 1080, 680)
	a.screen.Set(screenRegister)
	renderLight(t, dir, "register.png", a.view, 1080, 680)

	// The vault: the three columns with a login chosen.
	a = openVault()
	a.selected.Set("1")
	renderLight(t, dir, "vault.png", a.view, 1080, 680)
	renderDark(t, dir, "vault-dark.png", a.view, 1080, 680)

	// Global search open over the vault.
	a = openVault()
	a.selected.Set("1")
	a.globalOpen.Set(true)
	a.globalQuery.Set("avery")
	renderLight(t, dir, "search.png", a.view, 1080, 680)

	// The New item dialog.
	a = openVault()
	a.newOpen.Set(true)
	renderLight(t, dir, "new-item.png", a.view, 1080, 680)

	// The lock screen after Lock now.
	a = openVault()
	a.account.Hint = "the one from my notebook"
	a.lock()
	renderLight(t, dir, "locked.png", a.view, 1080, 680)

	// Preferences: General, Security and About tabs.
	a = openVault()
	a.prefsTab.Set(prefsGeneral)
	renderLight(t, dir, "preferences-general.png", a.prefsView, 720, 520)
	a.prefsTab.Set(prefsSecurity)
	renderLight(t, dir, "preferences-security.png", a.prefsView, 720, 520)
	a.prefsTab.Set(prefsAbout)
	renderLight(t, dir, "preferences-about.png", a.prefsView, 720, 520)

	// Quick access's panel is rendered by TestWriteScreenshots in package
	// launcher: l.view is unexported there.
}
