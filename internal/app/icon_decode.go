package app

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"slices"

	"github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	// websiteIconMaxSide bounds decoded raster icon dimensions in pixels so
	// large apple-touch-icons stay crisp on HiDPI screens without wasting RAM.
	websiteIconMaxSide = 128
	// maxDecodedIconDim rejects decompression bombs before allocating pixels.
	maxDecodedIconDim = 4096
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

// decodeWebsiteIcon decodes a website icon fetched from Vaultwarden/Bitwarden
// (ICO, PNG, JPEG, GIF, WebP, BMP, or SVG) into a MyGo ImageSource scaled to
// websiteIconMaxSide.
func decodeWebsiteIcon(data []byte) (ui.ImageSource, error) {
	if len(data) == 0 {
		return nil, errors.New("empty icon payload")
	}
	if isICOHeader(data) {
		if img, err := decodeICO(data); err == nil {
			return bitmapFromImage(img), nil
		}
	}
	if img, err := decodeRaster(data); err == nil {
		return bitmapFromImage(img), nil
	}
	if svg, err := ui.ParseSVG(data); err == nil {
		w, h := ui.ImageSize(svg)
		if w > 0 && h > 0 {
			return svg, nil
		}
	}
	return nil, errors.New("unsupported website icon format")
}

func decodeRaster(data []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxDecodedIconDim || cfg.Height > maxDecodedIconDim {
		return nil, errors.New("website icon dimensions out of bounds")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return img, nil
}

func bitmapFromImage(img image.Image) *ui.Bitmap {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= websiteIconMaxSide && h <= websiteIconMaxSide {
		return ui.NewBitmap(img)
	}
	dw, dh := websiteIconMaxSide, websiteIconMaxSide
	if w > h {
		dh = max(h*websiteIconMaxSide/w, 1)
	} else {
		dw = max(w*websiteIconMaxSide/h, 1)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return ui.NewBitmap(dst)
}

func isICOHeader(data []byte) bool {
	return len(data) >= 6 &&
		data[0] == 0 && data[1] == 0 &&
		data[2] == 1 && data[3] == 0 &&
		binary.LittleEndian.Uint16(data[4:6]) > 0
}

type icoEntry struct {
	width  int
	height int
	bpp    int
	offset int
	size   int
}

// decodeICO parses a Windows ICO container and decodes the best-sized entry
// (preferring the smallest entry >= 64px, or the largest available below 64px).
func decodeICO(data []byte) (image.Image, error) {
	if !isICOHeader(data) {
		return nil, errors.New("not an ICO image")
	}
	count := min(int(binary.LittleEndian.Uint16(data[4:6])), 64)
	if len(data) < 6+count*16 {
		return nil, errors.New("truncated ICO directory")
	}
	entries := make([]icoEntry, 0, count)
	for i := range count {
		off := 6 + i*16
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		h := int(data[off+1])
		if h == 0 {
			h = 256
		}
		bpp := int(binary.LittleEndian.Uint16(data[off+6 : off+8]))
		size := int(binary.LittleEndian.Uint32(data[off+8 : off+12]))
		imgOff := int(binary.LittleEndian.Uint32(data[off+12 : off+16]))
		if size <= 0 || imgOff < 6+count*16 || imgOff+size > len(data) {
			continue
		}
		entries = append(entries, icoEntry{
			width:  w,
			height: h,
			bpp:    bpp,
			offset: imgOff,
			size:   size,
		})
	}
	if len(entries) == 0 {
		return nil, errors.New("no valid entries in ICO")
	}

	const preferredSide = 64
	slices.SortStableFunc(entries, func(a, b icoEntry) int {
		as := max(a.width, a.height)
		bs := max(b.width, b.height)
		aLarge := as >= preferredSide
		bLarge := bs >= preferredSide
		if aLarge != bLarge {
			if aLarge {
				return -1
			}
			return 1
		}
		if aLarge {
			if as != bs {
				return as - bs // smallest >= 64
			}
		} else if as != bs {
			return bs - as // largest < 64
		}
		return b.bpp - a.bpp
	})

	for _, e := range entries {
		frame := data[e.offset : e.offset+e.size]
		if bytes.HasPrefix(frame, pngSignature) {
			if img, err := decodeRaster(frame); err == nil {
				return img, nil
			}
			continue
		}
		if img, err := decodeICODIB(frame); err == nil {
			return img, nil
		}
	}
	return nil, errors.New("could not decode any ICO entry")
}

// decodeICODIB decodes an uncompressed BMP DIB frame stored inside an ICO
// container (32, 24, 8, 4, or 1 bpp with optional AND transparency mask).
func decodeICODIB(frame []byte) (image.Image, error) {
	if len(frame) < 40 {
		return nil, errors.New("truncated DIB header")
	}
	headerSize := int(binary.LittleEndian.Uint32(frame[0:4]))
	if headerSize < 40 || headerSize > len(frame) {
		return nil, errors.New("invalid DIB header size")
	}
	wU := binary.LittleEndian.Uint32(frame[4:8])
	if wU == 0 || wU > maxDecodedIconDim {
		return nil, errors.New("invalid DIB dimensions")
	}
	w := int(wU)
	hU := binary.LittleEndian.Uint32(frame[8:12])
	topDown := hU >= 0x80000000
	if topDown {
		hU = ^hU + 1
	}
	// ICO DIB headers double biHeight to account for the XOR + AND masks.
	if hU < 2 || hU > maxDecodedIconDim*2 {
		return nil, errors.New("invalid DIB dimensions")
	}
	h := int(hU / 2)
	bpp := int(binary.LittleEndian.Uint16(frame[14:16]))
	compression := binary.LittleEndian.Uint32(frame[16:20])
	if compression != 0 && (compression != 3 || bpp != 32) {
		return nil, errors.New("unsupported DIB compression")
	}
	colorsUsed := int(binary.LittleEndian.Uint32(frame[32:36]))

	var palette []color.NRGBA
	paletteBytes := 0
	if bpp <= 8 {
		if bpp != 1 && bpp != 4 && bpp != 8 {
			return nil, errors.New("unsupported indexed DIB bit depth")
		}
		nColors := colorsUsed
		if nColors <= 0 || nColors > (1<<bpp) {
			nColors = 1 << bpp
		}
		paletteBytes = nColors * 4
		if headerSize+paletteBytes > len(frame) {
			return nil, errors.New("truncated DIB palette")
		}
		palette = make([]color.NRGBA, nColors)
		for i := range nColors {
			p := headerSize + i*4
			palette[i] = color.NRGBA{
				R: frame[p+2],
				G: frame[p+1],
				B: frame[p],
				A: 0xff,
			}
		}
	} else if bpp != 24 && bpp != 32 {
		return nil, errors.New("unsupported DIB bit depth")
	}

	xorOff := headerSize + paletteBytes
	xorStride := ((w*bpp + 31) / 32) * 4
	if xorOff+xorStride*h > len(frame) {
		return nil, errors.New("truncated DIB pixel data")
	}
	andOff := xorOff + xorStride*h
	andStride := ((w + 31) / 32) * 4
	hasAND := andOff+andStride*h <= len(frame)

	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	anyAlpha := false
	for row := range h {
		dstY := h - 1 - row
		if topDown {
			dstY = row
		}
		srcRow := frame[xorOff+row*xorStride:]
		for x := range w {
			var px color.NRGBA
			switch bpp {
			case 32:
				p := x * 4
				px = color.NRGBA{R: srcRow[p+2], G: srcRow[p+1], B: srcRow[p], A: srcRow[p+3]}
				if px.A != 0 {
					anyAlpha = true
				}
			case 24:
				p := x * 3
				px = color.NRGBA{R: srcRow[p+2], G: srcRow[p+1], B: srcRow[p], A: 0xff}
			case 8:
				idx := int(srcRow[x])
				if idx < len(palette) {
					px = palette[idx]
				}
			case 4:
				b := srcRow[x/2]
				var idx int
				if x%2 == 0 {
					idx = int(b >> 4)
				} else {
					idx = int(b & 0x0f)
				}
				if idx < len(palette) {
					px = palette[idx]
				}
			case 1:
				idx := int((srcRow[x/8] >> uint(7-(x%8))) & 1)
				if idx < len(palette) {
					px = palette[idx]
				}
			}
			img.SetNRGBA(x, dstY, px)
		}
	}

	// Apply the AND transparency mask for non-alpha formats and legacy 32bpp
	// icons that leave all alpha bytes zero.
	if hasAND && (bpp != 32 || !anyAlpha) {
		for row := range h {
			dstY := h - 1 - row
			if topDown {
				dstY = row
			}
			maskRow := frame[andOff+row*andStride:]
			for x := range w {
				transparent := (maskRow[x/8]>>(uint(7-(x%8))))&1 != 0
				off := img.PixOffset(x, dstY)
				if transparent {
					img.Pix[off+3] = 0
				} else if bpp == 32 {
					img.Pix[off+3] = 0xff
				}
			}
		}
	}
	return img, nil
}
