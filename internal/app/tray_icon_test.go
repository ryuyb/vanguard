package app

import (
	"bytes"
	"image/png"
	"runtime"
	"testing"
)

// The tray icon is the embedded V mark at menu bar size: a black template
// silhouette on macOS and the blue gradient mark elsewhere.
func TestTrayIcon(t *testing.T) {
	for _, tc := range []struct {
		name     string
		data     []byte
		template bool
	}{
		{"color", trayColorIcon, false},
		{"template", trayTemplateIcon, true},
	} {
		img, err := png.Decode(bytes.NewReader(tc.data))
		if err != nil {
			t.Fatalf("%s tray icon is not a PNG: %v", tc.name, err)
		}
		if got := img.Bounds().Dx(); got != 36 {
			t.Errorf("%s tray icon width = %d, want 36", tc.name, got)
		}
		if got := img.Bounds().Dy(); got != 36 {
			t.Errorf("%s tray icon height = %d, want 36", tc.name, got)
		}
		var opaque, colored int
		for y := range 36 {
			for x := range 36 {
				r, g, b, a := img.At(x, y).RGBA()
				if a>>8 < 128 {
					continue
				}
				opaque++
				if tc.template && (r>>8 != 0 || g>>8 != 0 || b>>8 != 0) {
					t.Errorf("%s tray icon pixel (%d,%d) is not black", tc.name, x, y)
				}
				if !tc.template && (r != g || g != b) {
					colored++
				}
			}
		}
		if opaque < 100 {
			t.Errorf("%s tray icon has only %d opaque pixels", tc.name, opaque)
		}
		if !tc.template && colored == 0 {
			t.Errorf("%s tray icon is not colored", tc.name)
		}
	}

	want := trayColorIcon
	if runtime.GOOS == "darwin" {
		want = trayTemplateIcon
	}
	if got := trayIcon(); !bytes.Equal(got, want) {
		t.Errorf("trayIcon() returned the icon for another platform")
	}
}
