package app

import (
	"net"
	"net/url"
	"strings"

	"vanguard/internal/vault"

	"golang.org/x/net/idna"
)

// websiteIconHost returns the first fetchable public web hostname from a
// login cipher's URIs, or "" when none applies. Non-web schemes (mobile app
// URIs, browser extensions, SSH), local/private hostnames, and raw IP
// addresses are skipped so the client only queries real domains.
func websiteIconHost(c vault.Cipher) string {
	if c.Type != vault.TypeLogin || c.Login == nil || len(c.Login.URIs) == 0 {
		return ""
	}
	for _, u := range c.Login.URIs {
		if host, ok := extractWebsiteIconHost(u.URI); ok {
			return host
		}
	}
	return ""
}

func extractWebsiteIconHost(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return "", false
	}

	var parsed *url.URL
	if rawScheme, _, ok := strings.Cut(s, "://"); ok {
		scheme := strings.ToLower(rawScheme)
		if scheme != "http" && scheme != "https" {
			return "", false
		}
		u, err := url.Parse(s)
		if err != nil {
			return "", false
		}
		parsed = u
	} else {
		// Reject explicit non-HTTP schemes like "mailto:a@b.com" or "urn:..."
		// while still accepting bare "host:port" values such as "example.com:8443".
		if colon := strings.IndexByte(s, ':'); colon >= 0 {
			slash := strings.IndexByte(s, '/')
			if slash < 0 || colon < slash {
				after := s[colon+1:]
				if slash >= 0 {
					after = s[colon+1 : slash]
				}
				if !isAllDigits(after) {
					return "", false
				}
			}
		}
		u, err := url.Parse("https://" + s)
		if err != nil {
			return "", false
		}
		parsed = u
	}

	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(parsed.Hostname())), ".")
	if host == "" || len(host) > 253 {
		return "", false
	}
	if net.ParseIP(host) != nil {
		return "", false
	}
	if host == "localhost" ||
		strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") ||
		strings.HasSuffix(host, ".internal") ||
		strings.HasSuffix(host, ".lan") {
		return "", false
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil || ascii == "" || len(ascii) > 253 || !strings.Contains(ascii, ".") {
		return "", false
	}
	ascii = strings.ToLower(ascii)
	if strings.Contains(ascii, "..") ||
		strings.HasPrefix(ascii, ".") || strings.HasSuffix(ascii, ".") ||
		strings.HasPrefix(ascii, "-") || strings.HasSuffix(ascii, "-") {
		return "", false
	}
	for i := range len(ascii) {
		ch := ascii[i]
		valid := (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-'
		if !valid {
			return "", false
		}
	}
	return ascii, true
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
