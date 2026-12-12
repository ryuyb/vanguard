package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"runtime"
)

// trayIcon draws the icon of the menu bar item: a V for vanguard, black on
// transparent, which macOS tints to match the menu bar (IconIsTemplate).
// Elsewhere a blue V stays visible on light and dark taskbars.
func trayIcon() []byte {
	const size = 32 // 16pt at 2x, as macOS wants
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	ink := color.NRGBA{R: 79, G: 124, B: 255, A: 255}
	if runtime.GOOS == "darwin" {
		ink = color.NRGBA{A: 255}
	}
	// Each arm of the V, 4 wide, from its top corner down to the point.
	arm := func(top image.Point) {
		for y := top.Y; y <= 25; y++ {
			t := float64(y-top.Y) / float64(25-top.Y)
			center := float64(top.X) + t*float64(16-top.X)
			for x := int(center) - 3; x <= int(center)+3; x++ {
				if d := float64(x) - center; d < -2 || d > 2 {
					continue
				}
				img.SetNRGBA(x, y, ink)
			}
		}
	}
	arm(image.Pt(6, 7))
	arm(image.Pt(26, 7))
	// A square on the point, so the two arms meet cleanly.
	draw.Draw(img, image.Rect(14, 22, 19, 25), image.NewUniform(ink), image.Point{}, draw.Src)

	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}
