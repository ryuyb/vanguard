package crypto

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultOTPPeriod = 30
	defaultOTPDigits = 6
	steamAlphabet    = "23456789BCDFGHJKMNPQRTVWXY"
)

// TOTPConfig holds the parsed parameters for generating a TOTP or Steam Guard
// one-time code.
type TOTPConfig struct {
	Secret    []byte
	Algorithm string // "SHA1", "SHA256", or "SHA512"
	Digits    int    // 5..10 (5 for Steam)
	Period    int    // seconds (> 0)
	Steam     bool
}

// ParseTOTP parses a raw TOTP input supported by Bitwarden:
//   - "steam://<base32>" (5-char Steam Guard code, SHA1, 30s)
//   - "otpauth://totp/..." (with secret, algorithm, digits, period, encoder=steam)
//   - plain base32 secret (SHA1, 6 digits, 30s)
func ParseTOTP(raw string) (TOTPConfig, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return TOTPConfig{}, errors.New("empty TOTP secret")
	}

	cfg := TOTPConfig{
		Algorithm: "SHA1",
		Digits:    defaultOTPDigits,
		Period:    defaultOTPPeriod,
	}

	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "steam://"):
		cfg.Steam = true
		cfg.Digits = 5
		secretStr := s[len("steam://"):]
		key, err := decodeBase32Secret(secretStr)
		if err != nil {
			return TOTPConfig{}, err
		}
		cfg.Secret = key
		return cfg, nil

	case strings.HasPrefix(lower, "otpauth://"):
		u, err := url.Parse(s)
		if err != nil {
			return TOTPConfig{}, fmt.Errorf("invalid otpauth URI: %w", err)
		}
		if !strings.EqualFold(u.Host, "totp") {
			return TOTPConfig{}, fmt.Errorf("unsupported otpauth type %q", u.Host)
		}
		q := u.Query()
		secretStr := q.Get("secret")
		if secretStr == "" {
			return TOTPConfig{}, errors.New("otpauth URI missing secret")
		}
		key, err := decodeBase32Secret(secretStr)
		if err != nil {
			return TOTPConfig{}, err
		}
		cfg.Secret = key

		if alg := strings.ToUpper(strings.TrimSpace(q.Get("algorithm"))); alg != "" {
			switch alg {
			case "SHA1", "SHA-1":
				cfg.Algorithm = "SHA1"
			case "SHA256", "SHA-256":
				cfg.Algorithm = "SHA256"
			case "SHA512", "SHA-512":
				cfg.Algorithm = "SHA512"
			default:
				return TOTPConfig{}, fmt.Errorf("unsupported TOTP algorithm %q", alg)
			}
		}

		if enc := strings.ToLower(strings.TrimSpace(q.Get("encoder"))); enc == "steam" {
			cfg.Steam = true
			cfg.Digits = 5
		}

		if ds := strings.TrimSpace(q.Get("digits")); ds != "" {
			d, err := strconv.Atoi(ds)
			if err != nil || d < 5 || d > 10 {
				return TOTPConfig{}, fmt.Errorf("invalid TOTP digits %q", ds)
			}
			cfg.Digits = d
		}

		if ps := strings.TrimSpace(q.Get("period")); ps != "" {
			p, err := strconv.Atoi(ps)
			if err != nil || p <= 0 {
				return TOTPConfig{}, fmt.Errorf("invalid TOTP period %q", ps)
			}
			cfg.Period = p
		}
		return cfg, nil

	default:
		key, err := decodeBase32Secret(s)
		if err != nil {
			return TOTPConfig{}, err
		}
		cfg.Secret = key
		return cfg, nil
	}
}

func decodeBase32Secret(s string) ([]byte, error) {
	clean := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '-' {
			return -1
		}
		return r
	}, s)
	clean = strings.ToUpper(strings.TrimRight(clean, "="))
	if clean == "" {
		return nil, errors.New("empty base32 secret")
	}
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(clean)
	if err != nil || len(key) == 0 {
		return nil, errors.New("invalid base32 secret")
	}
	return key, nil
}

// TOTPPeriod returns the rotation period in seconds for raw (defaulting to 30
// when raw is not a valid custom-period URI).
func TOTPPeriod(raw string) int {
	cfg, err := ParseTOTP(raw)
	if err != nil || cfg.Period <= 0 {
		return defaultOTPPeriod
	}
	return cfg.Period
}

// TOTPSecondsLeft returns how many seconds remain in the current period at t.
func TOTPSecondsLeft(period int, t time.Time) int {
	if period <= 0 {
		period = defaultOTPPeriod
	}
	rem := int(t.Unix() % int64(period))
	if rem < 0 {
		rem += period
	}
	left := period - rem
	if left == 0 {
		return period
	}
	return left
}

// CodeAt computes the unformatted one-time code for cfg at time t.
func (cfg TOTPConfig) CodeAt(t time.Time) string {
	period := cfg.Period
	if period <= 0 {
		period = defaultOTPPeriod
	}
	var counter [8]byte
	//nolint:gosec // G115: Unix seconds divided by a positive period is non-negative
	binary.BigEndian.PutUint64(counter[:], uint64(t.Unix()/int64(period)))

	var hFn func() hash.Hash
	switch cfg.Algorithm {
	case "SHA256":
		hFn = sha256.New
	case "SHA512":
		hFn = sha512.New
	default:
		hFn = sha1.New
	}

	mac := hmac.New(hFn, cfg.Secret)
	mac.Write(counter[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := binary.BigEndian.Uint32(sum[offset:offset+4]) & 0x7fffffff

	if cfg.Steam {
		digits := cfg.Digits
		if digits <= 0 {
			digits = 5
		}
		buf := make([]byte, digits)
		for i := range digits {
			buf[i] = steamAlphabet[value%uint32(len(steamAlphabet))]
			value /= uint32(len(steamAlphabet))
		}
		return string(buf)
	}

	digits := cfg.Digits
	if digits <= 0 {
		digits = defaultOTPDigits
	}
	mod := uint64(math.Pow10(digits))
	code := uint64(value) % mod
	return fmt.Sprintf("%0*d", digits, code)
}

// FormatTOTPCode adds a visual space in standard 6-digit ("123 456") or
// 8-digit ("1234 5678") numeric codes; Steam codes and other lengths stay
// unsplit.
func FormatTOTPCode(code string, steam bool) string {
	if steam {
		return code
	}
	switch len(code) {
	case 6:
		return code[:3] + " " + code[3:]
	case 8:
		return code[:4] + " " + code[4:]
	}
	return code
}

// TOTPAt computes the display-formatted code for the period containing t.
func TOTPAt(secret string, t time.Time) (string, bool) {
	cfg, err := ParseTOTP(secret)
	if err != nil {
		return "", false
	}
	return FormatTOTPCode(cfg.CodeAt(t), cfg.Steam), true
}

// TOTPRawAt computes the unformatted (clipboard-ready) code for t.
func TOTPRawAt(secret string, t time.Time) (string, bool) {
	cfg, err := ParseTOTP(secret)
	if err != nil {
		return "", false
	}
	return cfg.CodeAt(t), true
}

// TOTPCode computes the display-formatted current code, falling back to a
// deterministic placeholder for non-TOTP mock strings.
func TOTPCode(secret string, now time.Time) string {
	code, ok := TOTPAt(secret, now)
	if !ok {
		return placeholderCode(secret)
	}
	return code
}

// TOTPRawCode computes the unformatted (no spaces) current code for clipboard
// copying, falling back to the unspaced placeholder for mock strings.
func TOTPRawCode(secret string, now time.Time) string {
	code, ok := TOTPRawAt(secret, now)
	if !ok {
		return strings.ReplaceAll(placeholderCode(secret), " ", "")
	}
	return code
}

// placeholderCode is the stable code of the same shape a secret that is not
// base32 gets, as the seeded vault's placeholder uses.
func placeholderCode(secret string) string {
	sum := 0
	for _, r := range secret {
		sum += int(r)
	}
	code := fmt.Sprintf("%06d", sum*7919%1000000)
	return code[:3] + " " + code[3:]
}
