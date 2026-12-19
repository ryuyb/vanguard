package app

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
)

// normalizeServer trims a server address and reports whether it is one:
// an http or https URL with a host and no spaces. Its trailing slashes
// are trimmed.
func normalizeServer(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	return strings.TrimRight(s, "/"), true
}

// serverHost is a server address as a line under a name shows it: its
// host, without the scheme or a trailing slash.
func serverHost(s string) string {
	u, err := url.Parse(strings.TrimSpace(s))
	if err == nil && u.Host != "" {
		return u.Host
	}
	return s
}

// displayName makes a name from an email address's local part, as a mock
// server that knows nothing else would: "ryuyb@example.com" is "Ryuyb",
// and "ada.lovelace@example.com" is "Ada Lovelace".
func displayName(email string) string {
	local, _, _ := strings.Cut(strings.TrimSpace(email), "@")
	parts := strings.FieldsFunc(local, func(r rune) bool {
		return r == '.' || r == '_' || r == '-' || r == '+'
	})
	for i, p := range parts {
		r, n := utf8.DecodeRuneInString(p)
		parts[i] = string(unicode.ToUpper(r)) + p[n:]
	}
	if len(parts) == 0 {
		return locales.AuthYou()
	}
	return strings.Join(parts, " ")
}

// validEmail reports whether s looks like an email address: one @, a
// local part and a domain with a dot in it, and no spaces.
func validEmail(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || strings.ContainsAny(s, " \t\r\n") {
		return false
	}
	local, domain, ok := strings.Cut(s, "@")
	if !ok || local == "" || domain == "" || strings.Contains(domain, "@") {
		return false
	}
	dot := strings.Index(domain, ".")
	return dot > 0 && dot < len(domain)-1 && !strings.HasSuffix(domain, ".")
}

// passwordScore rates a master password from 0 (weak) to 4 (fantastic)
// for the sign-up form's meter: its length and the kinds of characters it
// mixes. An empty password is -1, and shows no meter.
func passwordScore(pw string) int {
	n := utf8.RuneCountInString(pw)
	if n == 0 {
		return -1
	}
	var lower, upper, digit, symbol bool
	for _, r := range pw {
		switch {
		case unicode.IsLower(r):
			lower = true
		case unicode.IsUpper(r):
			upper = true
		case unicode.IsDigit(r):
			digit = true
		case !unicode.IsSpace(r):
			symbol = true
		}
	}
	kinds := 0
	for _, has := range []bool{lower, upper, digit, symbol} {
		if has {
			kinds++
		}
	}
	score := 0
	switch {
	case n >= 16:
		score += 3
	case n >= 12:
		score += 2
	case n >= 8:
		score++
	}
	if kinds >= 4 {
		score += 2
	} else if kinds >= 2 {
		score++
	}
	if score > 4 {
		score = 4
	}
	return score
}

// passwordScoreLabel is the word beside the sign-up form's meter.
func passwordScoreLabel(score int) string {
	switch score {
	case 0:
		return locales.AuthStrengthWeak()
	case 1:
		return locales.AuthStrengthFair()
	case 2:
		return locales.AuthStrengthGood()
	case 3:
		return locales.AuthStrengthStrong()
	case 4:
		return locales.AuthStrengthFantastic()
	}
	return ""
}

// passwordScoreColor is the color of the meter's bars and word.
func passwordScoreColor(score int) s.Color {
	switch {
	case score <= 0:
		return s.Palette.Danger
	case score <= 2:
		return s.Palette.Warning
	}
	return s.Palette.Success
}
