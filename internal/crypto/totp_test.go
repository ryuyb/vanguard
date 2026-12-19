package crypto

import (
	"testing"
	"time"
)

// RFC 6238 test vector secret: ASCII "12345678901234567890" -> Base32 "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
// At t = 59s (step 1): SHA1 8-digit = 94287082, 6-digit = 287082.
func TestTOTPPlainAndOTPAuth(t *testing.T) {
	ts := time.Unix(59, 0).UTC()

	code, ok := TOTPAt("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", ts)
	if !ok || code != "287 082" {
		t.Fatalf("plain base32 = %q (ok=%v), want 287 082", code, ok)
	}
	if raw := TOTPRawCode("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", ts); raw != "287082" {
		t.Fatalf("raw = %q, want 287082", raw)
	}

	uri8 := "otpauth://totp/Example:alice@example.com?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&digits=8&period=30&algorithm=SHA1"
	code8, ok := TOTPAt(uri8, ts)
	if !ok || code8 != "9428 7082" {
		t.Fatalf("otpauth 8-digit = %q (ok=%v), want 9428 7082", code8, ok)
	}

	// Custom SHA256 + 60s period
	uri256 := "otpauth://totp/Test?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&algorithm=SHA256&digits=6&period=60"
	cfg, err := ParseTOTP(uri256)
	if err != nil {
		t.Fatalf("ParseTOTP sha256: %v", err)
	}
	if cfg.Algorithm != "SHA256" || cfg.Period != 60 || cfg.Digits != 6 {
		t.Fatalf("unexpected cfg: %+v", cfg)
	}
	if TOTPPeriod(uri256) != 60 {
		t.Errorf("TOTPPeriod = %d, want 60", TOTPPeriod(uri256))
	}
	if got, ok := TOTPAt(uri256, ts); !ok || len(got) != 7 {
		t.Errorf("sha256 code = %q, ok=%v", got, ok)
	}
}

func TestTOTPSteam(t *testing.T) {
	ts := time.Unix(1700000000, 0).UTC()
	steam1, ok1 := TOTPAt("steam://JBSWY3DPEHPK3PXP", ts)
	steam2, ok2 := TOTPAt("otpauth://totp/Steam:user?secret=JBSWY3DPEHPK3PXP&encoder=steam", ts)
	if !ok1 || !ok2 {
		t.Fatalf("steam failed: ok1=%v ok2=%v", ok1, ok2)
	}
	if steam1 != steam2 {
		t.Fatalf("steam:// (%q) != encoder=steam (%q)", steam1, steam2)
	}
	if len(steam1) != 5 {
		t.Fatalf("steam code len = %d (%q), want 5", len(steam1), steam1)
	}
	for _, ch := range steam1 {
		valid := false
		for _, a := range steamAlphabet {
			if ch == a {
				valid = true
				break
			}
		}
		if !valid {
			t.Errorf("invalid steam char %q in %q", ch, steam1)
		}
	}
}
