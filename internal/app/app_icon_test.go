package app

import (
	"image/png"
	"os"
	"testing"
)

// The app icon stays on the macOS icon grid: a 1024x1024 canvas with
// transparent corners and an 824x824 rounded tile at (100,100)-(923,923).
func TestAppIcon(t *testing.T) {
	f, err := os.Open("../../resources/icon.png")
	if err != nil {
		t.Fatalf("open app icon: %v", err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode app icon: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != 1024 || b.Dy() != 1024 {
		t.Fatalf("app icon = %dx%d, want 1024x1024", b.Dx(), b.Dy())
	}
	for _, pt := range [][2]int{{0, 0}, {1023, 0}, {0, 1023}, {1023, 1023}} {
		if _, _, _, a := img.At(pt[0], pt[1]).RGBA(); a != 0 {
			t.Errorf("app icon corner (%d,%d) is not transparent: alpha %d", pt[0], pt[1], a>>8)
		}
	}
	// The soft shadow stays below 50% alpha, so a 50% threshold measures
	// the opaque tile itself.
	minx, miny := 1024, 1024
	maxx, maxy := -1, -1
	for y := range 1024 {
		for x := range 1024 {
			_, _, _, a := img.At(x, y).RGBA()
			if a>>8 < 128 {
				continue
			}
			if x < minx {
				minx = x
			}
			if y < miny {
				miny = y
			}
			if x > maxx {
				maxx = x
			}
			if y > maxy {
				maxy = y
			}
		}
	}
	if minx != 100 || miny != 100 || maxx != 923 || maxy != 923 {
		t.Errorf("app icon tile bbox = (%d,%d)-(%d,%d), want (100,100)-(923,923)",
			minx, miny, maxx, maxy)
	}
}
