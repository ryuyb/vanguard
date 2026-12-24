package bitwarden

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/idna"
)

// ErrIconNotFound reports that the server has no website icon for the
// requested domain (404, empty body, or the server's generic fallback globe).
var ErrIconNotFound = errors.New("website icon not found")

const (
	// maxIconBytes caps a downloaded website icon payload so a malformed or
	// oversized response cannot exhaust memory.
	maxIconBytes = 512 << 10
	// iconFetchTimeout bounds a single icon fetch when the caller's context
	// does not carry a shorter deadline.
	iconFetchTimeout = 10 * time.Second
)

// knownFallbackIconSHA256 lists SHA-256 digests of generic placeholder icons
// served with 200 OK by Vaultwarden/Bitwarden when no real favicon exists or
// when DISABLE_ICON_DOWNLOAD is enabled. Matching payloads are treated as
// ErrIconNotFound so the client falls back to its monogram tile.
var knownFallbackIconSHA256 = map[string]struct{}{
	// Vaultwarden fallback-icon.png (483-byte globe placeholder, verified on 1.30.5 and 1.37.5).
	"01d7ddb3c3c46ca24f7d911abd32849aa19627c8be515273bdfb98100460aacb": {},
}

// isFallbackIcon reports whether data matches a known generic server
// placeholder icon.
func isFallbackIcon(data []byte) bool {
	if len(data) == 0 {
		return true
	}
	sum := sha256.Sum256(data)
	_, ok := knownFallbackIconSHA256[hex.EncodeToString(sum[:])]
	return ok
}

// normalizeIconHostname validates and canonicalizes a website hostname for
// the Bitwarden/Vaultwarden /icons/{host}/icon.png route.
func normalizeIconHostname(raw string) (string, bool) {
	host := strings.TrimSpace(raw)
	host = strings.TrimSuffix(host, ".")
	if host == "" || len(host) > 253 {
		return "", false
	}
	if strings.ContainsAny(host, "/\\?#%:@ \t\r\n") || strings.Contains(host, "..") {
		return "", false
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil || ascii == "" || len(ascii) > 253 {
		return "", false
	}
	ascii = strings.ToLower(ascii)
	if !strings.Contains(ascii, ".") {
		return "", false
	}
	for i := range len(ascii) {
		ch := ascii[i]
		valid := (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-'
		if !valid {
			return "", false
		}
	}
	if strings.HasPrefix(ascii, ".") || strings.HasSuffix(ascii, ".") || strings.HasPrefix(ascii, "-") || strings.HasSuffix(ascii, "-") {
		return "", false
	}
	return ascii, true
}

// IconsBaseURL returns the server's configured website icons base URL (from
// /api/config environment.icons, falling back to <server>/icons).
func (c *Client) IconsBaseURL() string {
	return c.iconsBaseURL()
}

// FetchIcon downloads the website icon for hostname from the server's icons
// endpoint ({icons}/{hostname}/icon.png). The request is unauthenticated so
// access tokens are never sent to external icon hosts such as
// icons.bitwarden.net, while the client's transport still applies a private
// CA and server-host-only proxy headers.
func (c *Client) FetchIcon(ctx context.Context, hostname string) ([]byte, error) {
	host, ok := normalizeIconHostname(hostname)
	if !ok {
		return nil, ErrIconNotFound
	}
	base := strings.TrimRight(c.iconsBaseURL(), "/")
	if base == "" {
		return nil, ErrIconNotFound
	}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, iconFetchTimeout)
		defer cancel()
	}
	rawURL := base + "/" + url.PathEscape(host) + "/icon.png"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "image/png, image/webp, image/x-icon, image/svg+xml, image/*;q=0.8")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not fetch website icon: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusNoContent {
		return nil, ErrIconNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &APIError{Status: resp.StatusCode}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxIconBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, ErrIconNotFound
	}
	if len(data) > maxIconBytes {
		return nil, errors.New("website icon exceeds size limit")
	}
	if isFallbackIcon(data) {
		return nil, ErrIconNotFound
	}
	return data, nil
}

// IconsBaseURL returns the session's icons base URL, or empty when unavailable.
func (s *Session) IconsBaseURL() string {
	if s == nil || s.API == nil {
		return ""
	}
	return s.API.IconsBaseURL()
}

// FetchIcon downloads the website icon for hostname using this session's
// configured icons endpoint and HTTP transport.
func (s *Session) FetchIcon(ctx context.Context, hostname string) ([]byte, error) {
	if s == nil || s.API == nil {
		return nil, ErrIconNotFound
	}
	return s.API.FetchIcon(ctx, hostname)
}
