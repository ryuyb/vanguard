package app

import (
	"image"
	"os"
	"testing"
	"time"

	"vanguard/internal/bitwarden"

	"github.com/egoist/mygo/ui"
)

func cropTopRight(img image.Image, w, h int) image.Image {
	b := img.Bounds()
	x0 := max(b.Min.X, b.Max.X-w)
	y0 := b.Min.Y
	x1 := b.Max.X
	y1 := min(b.Max.Y, b.Min.Y+h)
	type subImager interface {
		SubImage(r image.Rectangle) image.Image
	}
	if si, ok := img.(subImager); ok {
		return si.SubImage(image.Rect(x0, y0, x1, y1))
	}
	return img
}

func TestUserMenuRenderAndInteractions(t *testing.T) {
	a := openVault()
	a.selected.Set("1")
	a.user = user{Name: "Avery Chen", Email: "avery.chen@example.com"}
	a.session = &bitwarden.Session{}
	a.syncStatus.Set("Synced 21:04")

	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()
	a.userMenuOpen.Set(true)
	tt.Advance(300 * time.Millisecond)
	tt.Frame()

	for _, want := range []string{"Avery Chen", "avery.chen@example.com", "Unlocked · Synced 21:04", "Lock now", "Sync now", "Preferences…", "Sign out"} {
		if !tt.HasText(want) {
			t.Errorf("user menu missing %q: %q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}

	if dir := os.Getenv("USERMENU_SHOT"); dir != "" {
		_ = os.MkdirAll(dir, 0o755)
		writePNG(t, dir, "usermenu-en-light.png", cropTopRight(tt.Image(), 440, 480))

		tt.SetDark(true)
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		writePNG(t, dir, "usermenu-en-dark.png", cropTopRight(tt.Image(), 440, 480))

		tt.SetDark(false)
		tt.SetLocale("en")
		tt.SetLocale("zh-Hans")
		a.syncStatus.Set("已同步 21:04")
		tt.Advance(300 * time.Millisecond)
		tt.Frame()
		writePNG(t, dir, "usermenu-zh-light.png", cropTopRight(tt.Image(), 440, 480))
		tt.SetLocale("en")
	}
}
