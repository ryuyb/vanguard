package bitwarden

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestClientFetchIconAndEndpoints(t *testing.T) {
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00, 0x01, 0x02, 0x03}

	// Separate icon host to verify neither Authorization nor proxy headers leak.
	var iconAuth, iconProxy, iconPath string
	iconSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		iconAuth = r.Header.Get("Authorization")
		iconProxy = r.Header.Get("X-Proxy-Token")
		iconPath = r.URL.Path
		switch r.URL.Path {
		case "/example.com/icon.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case "/missing.example/icon.png":
			w.WriteHeader(http.StatusNotFound)
		case "/huge.example/icon.png":
			_, _ = w.Write(bytes.Repeat([]byte{0x42}, maxIconBytes+64))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer iconSrv.Close()

	// Main server announces external iconSrv in /api/config.
	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/config" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"version":"2026.6.0","environment":{"icons":"` + iconSrv.URL + `"}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer apiSrv.Close()

	cl := NewClient(apiSrv.URL)
	cl.SetTokens("secret-access-token", "secret-refresh-token")
	if err := cl.SetTransport(TransportOptions{
		Headers: map[string]string{"X-Proxy-Token": "proxy-secret"},
	}); err != nil {
		t.Fatalf("SetTransport: %v", err)
	}
	cl.initEndpoints(context.Background())

	if got := cl.IconsBaseURL(); got != iconSrv.URL {
		t.Fatalf("IconsBaseURL = %q, want %q", got, iconSrv.URL)
	}

	got, err := cl.FetchIcon(context.Background(), "Example.COM.")
	if err != nil {
		t.Fatalf("FetchIcon: %v", err)
	}
	if !bytes.Equal(got, pngBytes) {
		t.Fatalf("FetchIcon bytes mismatch")
	}
	if iconPath != "/example.com/icon.png" {
		t.Fatalf("icon request path = %q, want /example.com/icon.png", iconPath)
	}
	if iconAuth != "" {
		t.Fatalf("Authorization leaked to icon server: %q", iconAuth)
	}
	if iconProxy != "" {
		t.Fatalf("proxy header leaked to external icon host: %q", iconProxy)
	}

	if _, err := cl.FetchIcon(context.Background(), "missing.example"); !errors.Is(err, ErrIconNotFound) {
		t.Fatalf("missing icon err = %v, want ErrIconNotFound", err)
	}

	if _, err := cl.FetchIcon(context.Background(), "huge.example"); err == nil || errors.Is(err, ErrIconNotFound) {
		t.Fatalf("oversized icon err = %v, want size limit error", err)
	}

	// Invalid hostnames are rejected locally without making a network request.
	iconPath = ""
	for _, bad := range []string{"", "localhost", "../etc/passwd", "a/b.com", "bad host.com", "ex..ample.com"} {
		if _, err := cl.FetchIcon(context.Background(), bad); !errors.Is(err, ErrIconNotFound) {
			t.Fatalf("FetchIcon(%q) = %v, want ErrIconNotFound", bad, err)
		}
	}
	if iconPath != "" {
		t.Fatalf("invalid hostname triggered HTTP request: %q", iconPath)
	}
}

func TestClientFetchIconSameOriginProxyHeadersAndFallback(t *testing.T) {
	fakeFallback := []byte("generic-fallback-globe-image")
	sum := sha256.Sum256(fakeFallback)
	hash := hex.EncodeToString(sum[:])
	knownFallbackIconSHA256[hash] = struct{}{}
	defer delete(knownFallbackIconSHA256, hash)

	var gotAuth, gotProxy string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotProxy = r.Header.Get("X-Proxy-Token")
		switch r.URL.Path {
		case "/icons/github.com/icon.png":
			_, _ = w.Write([]byte("real-icon"))
		case "/icons/fallback.example/icon.png":
			_, _ = w.Write(fakeFallback)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cl := NewClient(srv.URL)
	cl.SetTokens("bearer-token", "refresh-token")
	if err := cl.SetTransport(TransportOptions{
		Headers: map[string]string{"X-Proxy-Token": "same-host-ok"},
	}); err != nil {
		t.Fatalf("SetTransport: %v", err)
	}

	if got := cl.IconsBaseURL(); got != srv.URL+"/icons" {
		t.Fatalf("default IconsBaseURL = %q, want %q", got, srv.URL+"/icons")
	}

	data, err := cl.FetchIcon(context.Background(), "github.com")
	if err != nil {
		t.Fatalf("FetchIcon same-origin: %v", err)
	}
	if string(data) != "real-icon" {
		t.Fatalf("data = %q, want real-icon", data)
	}
	if gotAuth != "" {
		t.Fatalf("Authorization should not be sent on icon requests, got %q", gotAuth)
	}
	if gotProxy != "same-host-ok" {
		t.Fatalf("same-origin proxy header = %q, want same-host-ok", gotProxy)
	}

	if _, err := cl.FetchIcon(context.Background(), "fallback.example"); !errors.Is(err, ErrIconNotFound) {
		t.Fatalf("fallback icon err = %v, want ErrIconNotFound", err)
	}
}
