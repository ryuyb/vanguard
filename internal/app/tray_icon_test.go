package app

import (
	"bytes"
	"image"
	"image/png"
	"runtime"
	"testing"
)

// The tray icon is the embedded V mark at menu bar size: a black template
// silhouette on macOS and the blue gradient mark elsewhere. Both share the
// same alpha silhouette and leave 4px of padding around the 28px glyph.
func TestTrayIcon(t *testing.T) {
	color, err := png.Decode(bytes.NewReader(trayColorIcon))
	if err != nil {
		t.Fatalf("color tray icon is not a PNG: %v", err)
	}
	template, err := png.Decode(bytes.NewReader(trayTemplateIcon))
	if err != nil {
		t.Fatalf("template tray icon is not a PNG: %v", err)
	}

	for _, tc := range []struct {
		name string
		img  image.Image
	}{
		{"color", color},
		{"template", template},
	} {
		b := tc.img.Bounds()
		if b.Dx() != 36 || b.Dy() != 36 {
			t.Errorf("%s tray icon = %dx%d, want 36x36", tc.name, b.Dx(), b.Dy())
		}
		minx, miny := b.Max.X, b.Max.Y
		maxx, maxy := b.Min.X, b.Min.Y
		opaque := 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				r, g, bl, a := tc.img.At(x, y).RGBA()
				if a>>8 >= 128 {
					opaque++
				}
				if a == 0 {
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
				if tc.name == "template" && (r != 0 || g != 0 || bl != 0) {
					t.Errorf("template tray icon pixel (%d,%d) is not black", x, y)
				}
			}
		}
		if minx != 4 || miny != 4 || maxx != 31 || maxy != 31 {
			t.Errorf("%s tray icon glyph bbox = (%d,%d)-(%d,%d), want 4px inset (4,4)-(31,31)",
				tc.name, minx, miny, maxx, maxy)
		}
		if opaque < 400 {
			t.Errorf("%s tray icon has only %d opaque pixels", tc.name, opaque)
		}
	}

	// The template must keep the color icon's exact silhouette.
	for y := range 36 {
		for x := range 36 {
			_, _, _, ca := color.At(x, y).RGBA()
			_, _, _, ta := template.At(x, y).RGBA()
			if ca != ta {
				t.Fatalf("alpha differs at (%d,%d): color %d, template %d", x, y, ca>>8, ta>>8)
			}
		}
	}

	// The color mark carries the logo's blue gradient, not a flat black shape.
	colored := 0
	for y := range 36 {
		for x := range 36 {
			r, g, b, a := color.At(x, y).RGBA()
			if a>>8 >= 128 && (r != g || g != b) {
				colored++
			}
		}
	}
	if colored == 0 {
		t.Error("color tray icon has no colored pixels")
	}

	want := trayColorIcon
	if runtime.GOOS == "darwin" {
		want = trayTemplateIcon
	}
	if got := trayIcon(); !bytes.Equal(got, want) {
		t.Error("trayIcon() returned the icon for another platform")
	}
}
