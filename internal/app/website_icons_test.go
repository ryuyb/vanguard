package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"vanguard/internal/bitwarden"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

func makeTestPNG(t *testing.T, w, h int, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func makeTestICOEmbeddedPNG(t *testing.T, pngData []byte, side byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	// ICONDIR: reserved(2)=0, type(2)=1, count(2)=1
	buf.Write([]byte{0, 0, 1, 0, 1, 0})
	// ICONDIRENTRY (16 bytes)
	entry := make([]byte, 16)
	entry[0] = side
	entry[1] = side
	binary.LittleEndian.PutUint16(entry[4:6], 1)
	binary.LittleEndian.PutUint16(entry[6:8], 32)
	binary.LittleEndian.PutUint32(entry[8:12], uint32(len(pngData)))
	binary.LittleEndian.PutUint32(entry[12:16], 22)
	buf.Write(entry)
	buf.Write(pngData)
	return buf.Bytes()
}

func makeTestICODIB32(w, h int) []byte {
	xorSize := w * h * 4
	andStride := ((w + 31) / 32) * 4
	andSize := andStride * h
	dibSize := 40 + xorSize + andSize

	var buf bytes.Buffer
	buf.Write([]byte{0, 0, 1, 0, 1, 0})
	entry := make([]byte, 16)
	entry[0] = byte(w)
	entry[1] = byte(h)
	binary.LittleEndian.PutUint16(entry[4:6], 1)
	binary.LittleEndian.PutUint16(entry[6:8], 32)
	binary.LittleEndian.PutUint32(entry[8:12], uint32(dibSize))
	binary.LittleEndian.PutUint32(entry[12:16], 22)
	buf.Write(entry)

	hdr := make([]byte, 40)
	binary.LittleEndian.PutUint32(hdr[0:4], 40)
	binary.LittleEndian.PutUint32(hdr[4:8], uint32(w))
	binary.LittleEndian.PutUint32(hdr[8:12], uint32(h*2)) // XOR + AND height
	binary.LittleEndian.PutUint16(hdr[12:14], 1)
	binary.LittleEndian.PutUint16(hdr[14:16], 32)
	buf.Write(hdr)

	// BGRA pixels (blue opaque)
	for range w * h {
		buf.Write([]byte{0xee, 0x77, 0x22, 0xff})
	}
	// AND mask (all opaque)
	buf.Write(make([]byte, andSize))
	return buf.Bytes()
}

func TestWebsiteIconHostExtraction(t *testing.T) {
	cases := []struct {
		name string
		c    vault.Cipher
		want string
	}{
		{
			name: "standard https url",
			c: vault.Cipher{
				Type:  vault.TypeLogin,
				Login: &vault.Login{URIs: []vault.LoginURI{{URI: "https://GitHub.com/login?next=1"}}},
			},
			want: "github.com",
		},
		{
			name: "bare domain without scheme",
			c: vault.Cipher{
				Type:  vault.TypeLogin,
				Login: &vault.Login{URIs: []vault.LoginURI{{URI: "dash.cloudflare.com:8443/account"}}},
			},
			want: "dash.cloudflare.com",
		},
		{
			name: "skips app scheme and local host to find public domain",
			c: vault.Cipher{
				Type: vault.TypeLogin,
				Login: &vault.Login{URIs: []vault.LoginURI{
					{URI: "androidapp://com.github.android"},
					{URI: "http://localhost:3000"},
					{URI: "http://192.168.1.10/admin"},
					{URI: "https://linear.app"},
				}},
			},
			want: "linear.app",
		},
		{
			name: "rejects local and single-label hosts",
			c: vault.Cipher{
				Type: vault.TypeLogin,
				Login: &vault.Login{URIs: []vault.LoginURI{
					{URI: "https://router.local"},
					{URI: "http://intranet"},
					{URI: "mailto:user@example.com"},
				}},
			},
			want: "",
		},
		{
			name: "non-login cipher ignored",
			c: vault.Cipher{
				Type:  vault.TypeCard,
				Login: &vault.Login{URIs: []vault.LoginURI{{URI: "https://example.com"}}},
			},
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := websiteIconHost(tc.c); got != tc.want {
				t.Fatalf("websiteIconHost = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestDecodeWebsiteIconFormats(t *testing.T) {
	// Standard PNG.
	pngSmall := makeTestPNG(t, 32, 32, color.RGBA{R: 36, G: 87, B: 214, A: 255})
	src, err := decodeWebsiteIcon(pngSmall)
	if err != nil {
		t.Fatalf("decode PNG: %v", err)
	}
	if w, h := ui.ImageSize(src); w != 32 || h != 32 {
		t.Fatalf("PNG size = %v×%v, want 32×32", w, h)
	}

	// Oversized PNG is scaled down to websiteIconMaxSide.
	pngLarge := makeTestPNG(t, 512, 256, color.RGBA{R: 16, G: 163, B: 74, A: 255})
	src, err = decodeWebsiteIcon(pngLarge)
	if err != nil {
		t.Fatalf("decode large PNG: %v", err)
	}
	if w, h := ui.ImageSize(src); w != websiteIconMaxSide || h != websiteIconMaxSide/2 {
		t.Fatalf("scaled PNG size = %v×%v, want %d×%d", w, h, websiteIconMaxSide, websiteIconMaxSide/2)
	}

	// ICO containing an embedded PNG frame.
	icoPNG := makeTestICOEmbeddedPNG(t, pngSmall, 32)
	src, err = decodeWebsiteIcon(icoPNG)
	if err != nil {
		t.Fatalf("decode ICO(PNG): %v", err)
	}
	if w, h := ui.ImageSize(src); w != 32 || h != 32 {
		t.Fatalf("ICO(PNG) size = %v×%v, want 32×32", w, h)
	}

	// ICO containing a 32bpp DIB frame.
	icoDIB := makeTestICODIB32(24, 24)
	src, err = decodeWebsiteIcon(icoDIB)
	if err != nil {
		t.Fatalf("decode ICO(DIB): %v", err)
	}
	if w, h := ui.ImageSize(src); w != 24 || h != 24 {
		t.Fatalf("ICO(DIB) size = %v×%v, want 24×24", w, h)
	}

	// SVG icon.
	svgData := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><circle cx="12" cy="12" r="10" fill="#2457D6"/></svg>`)
	src, err = decodeWebsiteIcon(svgData)
	if err != nil {
		t.Fatalf("decode SVG: %v", err)
	}
	if w, h := ui.ImageSize(src); w != 24 || h != 24 {
		t.Fatalf("SVG size = %v×%v, want 24×24", w, h)
	}

	// Garbage bytes rejected.
	if _, err := decodeWebsiteIcon([]byte("not an image")); err == nil {
		t.Fatal("expected error for invalid image payload")
	}
}

func TestWebsiteIconManagerMemoryAndDiskCache(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "icon-cache")
	pngData := makeTestPNG(t, 32, 32, color.RGBA{R: 36, G: 87, B: 214, A: 255})

	var calls atomic.Int32
	var updates atomic.Int32
	mgr := newWebsiteIconManager(func() string { return dir }, func() {
		updates.Add(1)
	})
	mgr.flushDelay = 0

	fetch := func(_ context.Context, host string) ([]byte, error) {
		calls.Add(1)
		if host == "github.com" {
			return pngData, nil
		}
		return nil, bitwarden.ErrIconNotFound
	}

	// First lookup schedules background fetch.
	if img := mgr.lookupOrSchedule("https://vault.example/icons", "github.com", fetch); img != nil {
		t.Fatal("first lookup should return nil before background fetch completes")
	}
	mgr.waitIdle()

	if calls.Load() != 1 {
		t.Fatalf("fetch calls = %d, want 1", calls.Load())
	}
	// Memory hit returns decoded image immediately without another fetch.
	if img := mgr.lookupOrSchedule("https://vault.example/icons", "github.com", fetch); img == nil {
		t.Fatal("expected memory cache hit after fetch")
	}

	// Disk file must exist with 0600 permissions and hashed name (never plaintext domain).
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%s): %v", dir, err)
	}
	if len(entries) != 1 {
		t.Fatalf("disk cache entries = %d, want 1", len(entries))
	}
	if strings.Contains(entries[0].Name(), "github") {
		t.Fatalf("disk cache filename %q leaks plaintext hostname", entries[0].Name())
	}
	info, err := entries[0].Info()
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("disk cache perm = %o, want 0600", perm)
	}

	// resetMemory (lock) clears RAM cache but preserves hashed disk cache.
	mgr.resetMemory()
	offlineFetch := func(_ context.Context, _ string) ([]byte, error) {
		return nil, errors.New("offline")
	}
	if img := mgr.lookupOrSchedule("https://vault.example/icons", "github.com", offlineFetch); img != nil {
		t.Fatal("expected nil before disk cache reloads asynchronously")
	}
	mgr.waitIdle()
	if img := mgr.lookupOrSchedule("https://vault.example/icons", "github.com", offlineFetch); img == nil {
		t.Fatal("expected icon reloaded from disk cache while offline")
	}

	// clearAll (disable switch / sign out / clear cache) wipes memory and disk.
	mgr.clearAll()
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected icon-cache dir removed after clearAll, got err=%v", err)
	}
}

func TestWebsiteIconsPreferenceAndViews(t *testing.T) {
	dir := t.TempDir()
	pngData := makeTestPNG(t, 32, 32, color.RGBA{R: 36, G: 87, B: 214, A: 255})

	a := openVault()
	a.store = newPersistStore(dir)
	a.websiteIcons.flushDelay = 0
	var fetches atomic.Int32
	a.iconFetchFn = func(_ context.Context, _ string) ([]byte, error) {
		fetches.Add(1)
		return pngData, nil
	}

	// Off by default: rendering the vault makes zero icon fetches.
	if a.prefs.ShowWebsiteIcons || a.prefShowWebsiteIcons.Peek() {
		t.Fatal("ShowWebsiteIcons must default to false")
	}
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()
	if fetches.Load() != 0 {
		t.Fatalf("fetches while disabled = %d, want 0", fetches.Load())
	}
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("untracked reads with icons disabled = %v", got)
	}

	// Enable via Preferences UI toggle and verify persistence across restart.
	prefsTT := ui.NewTester(a.prefsView, 720, 520)
	prefsTT.Frame()
	if !prefsTT.HasText("Website icons") {
		t.Fatalf("General tab missing Website icons setting: %q", prefsTT.Texts())
	}
	if err := prefsTT.Click("Website icons"); err != nil {
		t.Fatalf("click Website icons switch: %v", err)
	}
	prefsTT.Frame()
	if !a.prefs.ShowWebsiteIcons || !a.prefShowWebsiteIcons.Peek() {
		t.Fatal("clicking Website icons switch did not enable preference")
	}
	if got := prefsTT.Untracked(); len(got) != 0 {
		t.Fatalf("prefs untracked reads = %v", got)
	}

	// Main vault renders again, queues fetches, and updates cleanly on completion.
	tt.Frame()
	a.websiteIcons.waitIdle()
	drainPosted()
	tt.Frame()
	if fetches.Load() == 0 {
		t.Fatal("expected website icon fetches after enabling preference")
	}
	if got := tt.Untracked(); len(got) != 0 {
		t.Fatalf("untracked reads with icons enabled = %v", got)
	}

	// Preference survives restart; turning it off clears disk cache.
	a2 := newApp()
	a2.store = newPersistStore(dir)
	a2.restorePersisted()
	if !a2.prefs.ShowWebsiteIcons || !a2.prefShowWebsiteIcons.Peek() {
		t.Fatal("ShowWebsiteIcons did not persist across restart")
	}

	a.setShowWebsiteIconsPreference(false)
	tt.Frame()
	if _, err := os.Stat(a.store.iconCacheDir()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("disabling Website icons should clear disk cache, err=%v", err)
	}
}
