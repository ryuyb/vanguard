//go:build ignore

// Command gen regenerates the app and tray icons from design/icon/logo.png.
//
// Run from anywhere in the repository:
//
//	go run design/icon/gen.go
//
// It writes:
//   - resources/icon.png: the macOS app icon (1024 canvas, 824 tile on the
//     100-point icon grid, with a subtle shadow and the V mark centered).
//   - internal/app/assets/tray-color.png: the color tray mark, 36x36 for
//     18pt at 2x.
//   - internal/app/assets/tray-template.png: the black template silhouette
//     with the same alpha.
package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
)

// App icon geometry, following the macOS icon grid.
const (
	iconCanvas = 1024
	tileInset  = 100.0
	tileSize   = 824.0
	tileRadius = 186.0
	markHeight = 604.0 // V mark height inside the tile

	shadowOffsetY = 10.0
	shadowSigma   = 16.0
	shadowAlpha   = 0.22
)

// Tray icon geometry: the V mark is 28px of the 36px canvas, leaving 4px
// breathing room, and the keyhole is drawn 20% larger with a stronger
// alpha so it stays readable at 18pt.
const (
	traySize          = 36
	trayMarkHeight    = 28.0
	keyholeScale      = 1.2
	keyholeAlphaBoost = 1.35
)

func main() {
	root, err := findRoot()
	if err != nil {
		fatal(err)
	}
	logo, err := decodeLogo(filepath.Join(root, "design", "icon", "logo.png"))
	if err != nil {
		fatal(err)
	}
	writePNG(filepath.Join(root, "resources", "icon.png"), buildDockIcon(logo))
	color, template := buildTrayIcons(logo)
	writePNG(filepath.Join(root, "internal", "app", "assets", "tray-color.png"), color)
	writePNG(filepath.Join(root, "internal", "app", "assets", "tray-template.png"), template)
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "gen:", err)
	os.Exit(1)
}

func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.mod not found above %s", dir)
		}
		dir = parent
	}
}

func decodeLogo(path string) (*image.NRGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			dst.Set(x, y, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst, nil
}

func writePNG(path string, img image.Image) {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		fatal(err)
	}
	fmt.Printf("wrote %s (%d bytes)\n", path, b.Len())
}

func clamp8(v float64) uint8 {
	if v < 0 {
		return 0
	}
	if v > 255 {
		return 255
	}
	return uint8(math.Round(v))
}

func alphaBounds(img *image.NRGBA) image.Rectangle {
	b := img.Bounds()
	minx, miny, maxx, maxy := b.Max.X, b.Max.Y, b.Min.X, b.Min.Y
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if img.Pix[y*img.Stride+x*4+3] > 2 {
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
	}
	return image.Rect(minx, miny, maxx+1, maxy+1)
}

// compositeOver composites src over dst using straight alpha.
func compositeOver(dst, src *image.NRGBA, at image.Point) {
	for sy := 0; sy < src.Bounds().Dy(); sy++ {
		for sx := 0; sx < src.Bounds().Dx(); sx++ {
			so := sy*src.Stride + sx*4
			sa := float64(src.Pix[so+3]) / 255
			if sa == 0 {
				continue
			}
			dx, dy := at.X+sx, at.Y+sy
			if !image.Pt(dx, dy).In(dst.Bounds()) {
				continue
			}
			do := dy*dst.Stride + dx*4
			da := float64(dst.Pix[do+3]) / 255
			oa := sa + da*(1-sa)
			if oa == 0 {
				continue
			}
			for k := 0; k < 3; k++ {
				sc := float64(src.Pix[so+k])
				dc := float64(dst.Pix[do+k])
				dst.Pix[do+k] = clamp8((sc*sa + dc*da*(1-sa)) / oa)
			}
			dst.Pix[do+3] = clamp8(oa * 255)
		}
	}
}

// ---------- resampling ----------

func sinc(x float64) float64 {
	if x == 0 {
		return 1
	}
	x *= math.Pi
	return math.Sin(x) / x
}

func lanczos(x float64) float64 {
	const a = 3.0
	x = math.Abs(x)
	if x >= a {
		return 0
	}
	return sinc(x) * sinc(x/a)
}

// resizeLanczos resizes src to dstW x dstH with a Lanczos3 filter on
// premultiplied alpha. It is used for the large app icon mark, where the
// gentle downscale keeps the logo crisp.
func resizeLanczos(src *image.NRGBA, dstW, dstH int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	indices := make([][]int, dstW)
	weights := make([][]float64, dstW)
	hscale := float64(sw) / float64(dstW)
	support := 3.0 * hscale
	for dx := 0; dx < dstW; dx++ {
		center := (float64(dx)+0.5)*hscale - 0.5
		lo := int(math.Floor(center - support))
		hi := int(math.Ceil(center + support))
		var idx []int
		var w []float64
		sum := 0.0
		for i := lo; i <= hi; i++ {
			wt := lanczos((center - float64(i)) / hscale)
			if wt == 0 || i < 0 || i >= sw {
				continue
			}
			idx = append(idx, i)
			w = append(w, wt)
			sum += wt
		}
		for k := range w {
			w[k] /= sum
		}
		indices[dx], weights[dx] = idx, w
	}
	tmp := make([]float64, dstW*sh*4)
	for y := 0; y < sh; y++ {
		for dx := 0; dx < dstW; dx++ {
			var r, g, b, a float64
			for k, sx := range indices[dx] {
				off := y*src.Stride + sx*4
				af := float64(src.Pix[off+3]) / 255
				wt := weights[dx][k]
				r += float64(src.Pix[off+0]) * af * wt
				g += float64(src.Pix[off+1]) * af * wt
				b += float64(src.Pix[off+2]) * af * wt
				a += float64(src.Pix[off+3]) * wt
			}
			o := (y*dstW + dx) * 4
			tmp[o], tmp[o+1], tmp[o+2], tmp[o+3] = r, g, b, a
		}
	}
	vscale := float64(sh) / float64(dstH)
	vsupport := 3.0 * vscale
	for dy := 0; dy < dstH; dy++ {
		center := (float64(dy)+0.5)*vscale - 0.5
		lo := int(math.Floor(center - vsupport))
		hi := int(math.Ceil(center + vsupport))
		type tap struct {
			i int
			w float64
		}
		var ws []tap
		sum := 0.0
		for i := lo; i <= hi; i++ {
			wt := lanczos((center - float64(i)) / vscale)
			if wt == 0 || i < 0 || i >= sh {
				continue
			}
			ws = append(ws, tap{i, wt})
			sum += wt
		}
		for k := range ws {
			ws[k].w /= sum
		}
		for dx := 0; dx < dstW; dx++ {
			var r, g, b, a float64
			for _, v := range ws {
				o := (v.i*dstW + dx) * 4
				r += tmp[o] * v.w
				g += tmp[o+1] * v.w
				b += tmp[o+2] * v.w
				a += tmp[o+3] * v.w
			}
			if a < 0.01 {
				continue
			}
			af := a / 255
			o := (dy*dstW + dx) * 4
			dst.Pix[o] = clamp8(r / af)
			dst.Pix[o+1] = clamp8(g / af)
			dst.Pix[o+2] = clamp8(b / af)
			dst.Pix[o+3] = clamp8(a)
		}
	}
	return dst
}

// resizeArea resizes src to dstW x dstH with an exact area (box) filter on
// premultiplied alpha. It is used for the small tray marks, where it keeps
// thin strokes solid without ringing.
func resizeArea(src *image.NRGBA, dstW, dstH int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	for dy := 0; dy < dstH; dy++ {
		y0 := float64(dy) * float64(sh) / float64(dstH)
		y1 := float64(dy+1) * float64(sh) / float64(dstH)
		for dx := 0; dx < dstW; dx++ {
			x0 := float64(dx) * float64(sw) / float64(dstW)
			x1 := float64(dx+1) * float64(sw) / float64(dstW)
			var r, g, b, a float64
			for y := int(math.Floor(y0)); y < int(math.Ceil(y1)); y++ {
				wy := math.Min(y1, float64(y+1)) - math.Max(y0, float64(y))
				if wy <= 0 || y < 0 || y >= sh {
					continue
				}
				for x := int(math.Floor(x0)); x < int(math.Ceil(x1)); x++ {
					wx := math.Min(x1, float64(x+1)) - math.Max(x0, float64(x))
					if wx <= 0 || x < 0 || x >= sw {
						continue
					}
					w := wx * wy
					o := y*src.Stride + x*4
					af := float64(src.Pix[o+3]) / 255
					r += float64(src.Pix[o+0]) * af * w
					g += float64(src.Pix[o+1]) * af * w
					b += float64(src.Pix[o+2]) * af * w
					a += float64(src.Pix[o+3]) * w
				}
			}
			if a <= 0.01 {
				continue
			}
			o := dy*dst.Stride + dx*4
			dst.Pix[o] = clamp8(r / (a / 255))
			dst.Pix[o+1] = clamp8(g / (a / 255))
			dst.Pix[o+2] = clamp8(b / (a / 255))
			dst.Pix[o+3] = clamp8(a / ((x1 - x0) * (y1 - y0)))
		}
	}
	return dst
}

// ---------- app icon ----------

func sdRoundRect(px, py, hx, hy, r float64) float64 {
	qx := math.Abs(px) - hx + r
	qy := math.Abs(py) - hy + r
	return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
}

func coverage(d float64) float64 {
	v := 0.5 - d
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func gaussianBlur(src []float64, w, h int, sigma float64) []float64 {
	radius := int(math.Ceil(sigma * 3))
	kernel := make([]float64, 2*radius+1)
	sum := 0.0
	for i := -radius; i <= radius; i++ {
		v := math.Exp(-float64(i*i) / (2 * sigma * sigma))
		kernel[i+radius] = v
		sum += v
	}
	for i := range kernel {
		kernel[i] /= sum
	}
	tmp := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s := 0.0
			for i := -radius; i <= radius; i++ {
				xx := x + i
				if xx < 0 || xx >= w {
					continue
				}
				s += src[y*w+xx] * kernel[i+radius]
			}
			tmp[y*w+x] = s
		}
	}
	out := make([]float64, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			s := 0.0
			for i := -radius; i <= radius; i++ {
				yy := y + i
				if yy < 0 || yy >= h {
					continue
				}
				s += tmp[yy*w+x] * kernel[i+radius]
			}
			out[y*w+x] = s
		}
	}
	return out
}

func buildDockIcon(logo *image.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, iconCanvas, iconCanvas))

	cx := tileInset + tileSize/2
	cy := tileInset + tileSize/2
	hx, hy := tileSize/2, tileSize/2

	// Soft drop shadow under the tile, kept inside the transparent margin.
	shadow := make([]float64, iconCanvas*iconCanvas)
	for y := 0; y < iconCanvas; y++ {
		for x := 0; x < iconCanvas; x++ {
			d := sdRoundRect(float64(x)+0.5-cx, float64(y)+0.5-(cy+shadowOffsetY), hx, hy, tileRadius)
			shadow[y*iconCanvas+x] = coverage(d)
		}
	}
	shadow = gaussianBlur(shadow, iconCanvas, iconCanvas, shadowSigma)
	for y := 0; y < iconCanvas; y++ {
		for x := 0; x < iconCanvas; x++ {
			a := shadow[y*iconCanvas+x] * shadowAlpha
			if a <= 0.002 {
				continue
			}
			o := y*img.Stride + x*4
			img.Pix[o+3] = clamp8(a * 255)
		}
	}

	// Tile: near-white vertical gradient with a hairline inner edge.
	tile := image.NewNRGBA(image.Rect(0, 0, iconCanvas, iconCanvas))
	const edgeInkR, edgeInkG, edgeInkB = 10.0, 30.0, 90.0
	for y := 0; y < iconCanvas; y++ {
		for x := 0; x < iconCanvas; x++ {
			d := sdRoundRect(float64(x)+0.5-cx, float64(y)+0.5-cy, hx, hy, tileRadius)
			cov := coverage(d)
			if cov == 0 {
				continue
			}
			t := (float64(y) - tileInset) / tileSize
			t = math.Max(0, math.Min(1, t))
			baseR := 255 + (237-255)*t
			baseG := 255 + (244-255)*t
			baseB := 255.0
			edge := 0.0
			if d > -2.5 && d < 0 {
				edge = (1 - (-d)/2.5) * 0.10
			}
			o := y*tile.Stride + x*4
			tile.Pix[o] = clamp8(baseR*(1-edge) + edgeInkR*edge)
			tile.Pix[o+1] = clamp8(baseG*(1-edge) + edgeInkG*edge)
			tile.Pix[o+2] = clamp8(baseB*(1-edge) + edgeInkB*edge)
			tile.Pix[o+3] = clamp8(cov * 255)
		}
	}
	compositeOver(img, tile, image.Point{})

	// Center the V mark in the tile at ~73% of its height.
	b := alphaBounds(logo)
	scale := markHeight / float64(b.Dy())
	tw := int(math.Round(float64(b.Dx()) * scale))
	th := int(math.Round(float64(b.Dy()) * scale))
	mark := resizeLanczos(crop(logo, b), tw, th)
	compositeOver(img, mark, image.Pt((iconCanvas-tw)/2, (iconCanvas-th)/2))
	return img
}

func crop(src *image.NRGBA, r image.Rectangle) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := 0; y < r.Dy(); y++ {
		for x := 0; x < r.Dx(); x++ {
			dst.Set(x, y, src.At(r.Min.X+x, r.Min.Y+y))
		}
	}
	return dst
}

// ---------- tray icons ----------

type component struct {
	minx, miny, maxx, maxy int
	pix                    []image.Point
}

// logoComponents splits the logo into its two connected shapes: the V
// ribbon and the floating keyhole.
func logoComponents(img *image.NRGBA) (v, keyhole component, err error) {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	seen := make([]bool, w*h)
	alpha := func(x, y int) uint8 { return img.Pix[y*img.Stride+x*4+3] }
	var comps []component
	queue := make([]image.Point, 0, 1024)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if seen[y*w+x] || alpha(x, y) == 0 {
				continue
			}
			c := component{minx: x, miny: y, maxx: x, maxy: y}
			seen[y*w+x] = true
			queue = append(queue[:0], image.Pt(x, y))
			for len(queue) > 0 {
				p := queue[len(queue)-1]
				queue = queue[:len(queue)-1]
				c.pix = append(c.pix, p)
				if p.X < c.minx {
					c.minx = p.X
				}
				if p.X > c.maxx {
					c.maxx = p.X
				}
				if p.Y < c.miny {
					c.miny = p.Y
				}
				if p.Y > c.maxy {
					c.maxy = p.Y
				}
				for _, d := range []image.Point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
					nx, ny := p.X+d.X, p.Y+d.Y
					if nx < 0 || ny < 0 || nx >= w || ny >= h || seen[ny*w+nx] || alpha(nx, ny) == 0 {
						continue
					}
					seen[ny*w+nx] = true
					queue = append(queue, image.Pt(nx, ny))
				}
			}
			comps = append(comps, c)
		}
	}
	if len(comps) < 2 {
		return component{}, component{}, fmt.Errorf("expected the V and keyhole shapes, found %d components", len(comps))
	}
	// The V ribbon is the largest shape; the keyhole is the next largest.
	// Isolated antialias specks may form tiny extra components, so sort
	// rather than trusting traversal order.
	sort.Slice(comps, func(i, j int) bool { return len(comps[i].pix) > len(comps[j].pix) })
	return comps[0], comps[1], nil
}

func componentImage(img *image.NRGBA, c component) *image.NRGBA {
	r := image.Rect(c.minx, c.miny, c.maxx+1, c.maxy+1)
	dst := image.NewNRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	for _, p := range c.pix {
		srcOff := p.Y*img.Stride + p.X*4
		dstOff := (p.Y-r.Min.Y)*dst.Stride + (p.X-r.Min.X)*4
		copy(dst.Pix[dstOff:dstOff+4], img.Pix[srcOff:srcOff+4])
	}
	return dst
}

func buildTrayIcons(logo *image.NRGBA) (color, template *image.NRGBA) {
	vComp, kComp, err := logoComponents(logo)
	if err != nil {
		fatal(err)
	}
	vImg := componentImage(logo, vComp)
	kImg := componentImage(logo, kComp)

	canvas := image.NewNRGBA(image.Rect(0, 0, traySize, traySize))

	// Scale the V ribbon to 28px tall and center it.
	scale := trayMarkHeight / float64(vImg.Bounds().Dy())
	vw := int(math.Round(float64(vImg.Bounds().Dx()) * scale))
	vh := int(math.Round(trayMarkHeight))
	vRes := resizeArea(vImg, vw, vh)
	compositeOver(canvas, vRes, image.Pt((traySize-vw)/2, (traySize-vh)/2))

	// Scale the keyhole 20% larger around its own center, keeping the same
	// position relative to the V, and strengthen its alpha so its stem and
	// head stay solid at 18pt.
	kw := int(math.Round(float64(kImg.Bounds().Dx()) * scale * keyholeScale))
	kh := int(math.Round(float64(kImg.Bounds().Dy()) * scale * keyholeScale))
	kRes := resizeArea(kImg, kw, kh)
	for i := 3; i < len(kRes.Pix); i += 4 {
		a := math.Min(1, float64(kRes.Pix[i])/255*keyholeAlphaBoost)
		kRes.Pix[i] = uint8(math.Round(a * 255))
	}
	vcx := float64(vComp.minx+vComp.maxx+1) / 2
	vcy := float64(vComp.miny+vComp.maxy+1) / 2
	kcx := float64(kComp.minx+kComp.maxx+1) / 2
	kcy := float64(kComp.miny+kComp.maxy+1) / 2
	px := float64(traySize)/2 + (kcx-vcx)*scale
	py := float64(traySize)/2 + (kcy-vcy)*scale
	compositeOver(canvas, kRes, image.Pt(
		int(math.Round(px-float64(kw)/2)),
		int(math.Round(py-float64(kh)/2)),
	))

	// The template uses the same alpha silhouette, in black.
	tmpl := image.NewNRGBA(image.Rect(0, 0, traySize, traySize))
	for y := 0; y < traySize; y++ {
		for x := 0; x < traySize; x++ {
			o := y*canvas.Stride + x*4
			tmpl.Pix[o+3] = canvas.Pix[o+3]
			if canvas.Pix[o+3] > 0 {
				tmpl.Pix[o+0], tmpl.Pix[o+1], tmpl.Pix[o+2] = 0, 0, 0
			}
		}
	}
	return canvas, tmpl
}
