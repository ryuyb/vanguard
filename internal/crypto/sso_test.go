package crypto

import (
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

func TestGeneratePKCE(t *testing.T) {
	v1, c1, err := GeneratePKCE()
	if err != nil {
		t.Fatalf("GeneratePKCE: %v", err)
	}
	if len(v1) < 43 || len(v1) > 128 {
		t.Fatalf("verifier length = %d, want [43, 128]", len(v1))
	}
	if strings.ContainsAny(v1, "+/=") || strings.ContainsAny(c1, "+/=") {
		t.Fatalf("PKCE must be unpadded base64url: verifier=%q challenge=%q", v1, c1)
	}
	sum := sha256.Sum256([]byte(v1))
	wantChallenge := base64.RawURLEncoding.EncodeToString(sum[:])
	if c1 != wantChallenge {
		t.Fatalf("challenge = %q, want %q", c1, wantChallenge)
	}
	if got := PKCEChallengeS256(v1); got != wantChallenge {
		t.Fatalf("PKCEChallengeS256 = %q, want %q", got, wantChallenge)
	}

	v2, c2, err := GeneratePKCE()
	if err != nil {
		t.Fatalf("second GeneratePKCE: %v", err)
	}
	if v1 == v2 || c1 == c2 {
		t.Fatal("GeneratePKCE produced duplicate verifier/challenge")
	}
}

func TestRandomURLToken(t *testing.T) {
	tok1, err := RandomURLToken(16) // clamped up to DefaultOAuthTokenBytes (32 bytes -> 43 chars)
	if err != nil {
		t.Fatalf("RandomURLToken: %v", err)
	}
	if len(tok1) < 43 {
		t.Fatalf("token length = %d, want >= 43", len(tok1))
	}
	if strings.ContainsAny(tok1, "+/=") {
		t.Fatalf("token not unpadded base64url: %q", tok1)
	}
	tok2, err := RandomURLToken(32)
	if err != nil {
		t.Fatalf("second RandomURLToken: %v", err)
	}
	if tok1 == tok2 {
		t.Fatal("RandomURLToken produced duplicate values")
	}
}

func TestParseJWTClaims(t *testing.T) {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"user-123","email":"ada@acme.test","name":"Ada","nonce":"nonce-abc","iss":"https://idp.acme.test","aud":["desktop","api"],"exp":1900000000}`))
	tok := header + "." + payload + ".sig"

	claims, err := ParseJWTClaims(tok)
	if err != nil {
		t.Fatalf("ParseJWTClaims: %v", err)
	}
	if claims.Subject != "user-123" || claims.Email != "ada@acme.test" || claims.Name != "Ada" || claims.Nonce != "nonce-abc" {
		t.Fatalf("unexpected claims: %+v", claims)
	}
	if claims.Issuer != "https://idp.acme.test" || len(claims.Audience) != 2 || claims.Expiry != 1900000000 {
		t.Fatalf("unexpected metadata claims: %+v", claims)
	}

	// Single string audience also supported.
	payload2 := base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"u2","aud":"desktop"}`))
	claims2, err := ParseJWTClaims(header + "." + payload2 + ".sig")
	if err != nil {
		t.Fatalf("ParseJWTClaims single aud: %v", err)
	}
	if len(claims2.Audience) != 1 || claims2.Audience[0] != "desktop" {
		t.Fatalf("aud = %v, want [desktop]", claims2.Audience)
	}

	// Reject malformed JWTs.
	for _, bad := range []string{"", "not-a-jwt", "a.b", "a.!!!.c", "a." + base64.RawURLEncoding.EncodeToString([]byte("not-json")) + ".c"} {
		if _, err := ParseJWTClaims(bad); err == nil {
			t.Errorf("ParseJWTClaims(%q) succeeded, want error", bad)
		}
	}
}
