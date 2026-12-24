package crypto

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"strings"
	"testing"
)

func TestFingerprintPhraseDeterministicAndNormalized(t *testing.T) {
	priv, der, b64, err := GenerateEphemeralRSAKey()
	if err != nil {
		t.Fatalf("GenerateEphemeralRSAKey: %v", err)
	}
	defer ZeroRSAPrivateKey(priv)

	pub, parsedDER, err := ParsePublicKeySPKI(b64)
	if err != nil {
		t.Fatalf("ParsePublicKeySPKI: %v", err)
	}
	if !bytes.Equal(der, parsedDER) {
		t.Fatal("parsed DER differs from generated DER")
	}
	if pub.N.BitLen() < MinimumAuthRequestRSABits {
		t.Fatalf("key bits = %d", pub.N.BitLen())
	}

	w1, err := FingerprintPhrase("User@Example.COM", der)
	if err != nil {
		t.Fatalf("FingerprintPhrase: %v", err)
	}
	w2, err := FingerprintPhrase("  user@example.com  ", der)
	if err != nil {
		t.Fatalf("FingerprintPhrase normalized: %v", err)
	}
	if len(w1) != 5 {
		t.Fatalf("len(words) = %d, want 5 (%v)", len(w1), w1)
	}
	if FormatFingerprintPhrase(w1) != FormatFingerprintPhrase(w2) {
		t.Fatalf("phrase mismatch across normalization: %q vs %q", FormatFingerprintPhrase(w1), FormatFingerprintPhrase(w2))
	}

	// Distinct keys or accounts must produce distinct phrases.
	wOtherEmail, err := FingerprintPhrase("other@example.com", der)
	if err != nil {
		t.Fatal(err)
	}
	if FormatFingerprintPhrase(w1) == FormatFingerprintPhrase(wOtherEmail) {
		t.Fatal("different emails produced identical fingerprint phrase")
	}
	priv2, der2, _, err := GenerateEphemeralRSAKey()
	if err != nil {
		t.Fatal(err)
	}
	defer ZeroRSAPrivateKey(priv2)
	wOtherKey, err := FingerprintPhrase("user@example.com", der2)
	if err != nil {
		t.Fatal(err)
	}
	if FormatFingerprintPhrase(w1) == FormatFingerprintPhrase(wOtherKey) {
		t.Fatal("different keys produced identical fingerprint phrase")
	}
}

func TestParsePublicKeySPKIRejectsWeakOrMalformedKeys(t *testing.T) {
	if _, _, err := ParsePublicKeySPKI(""); err == nil {
		t.Fatal("expected error for empty key")
	}
	if _, _, err := ParsePublicKeySPKI("not-base64!!!"); err == nil {
		t.Fatal("expected error for invalid base64")
	}
	weak, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	weakDER, err := x509.MarshalPKIXPublicKey(&weak.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ParsePublicKeySPKI(base64.StdEncoding.EncodeToString(weakDER)); err == nil {
		t.Fatal("expected weak 1024-bit RSA key to be rejected")
	}
}

func TestZeroRSAPrivateKey(t *testing.T) {
	priv, _, _, err := GenerateEphemeralRSAKey()
	if err != nil {
		t.Fatal(err)
	}
	ZeroRSAPrivateKey(priv)
	if priv.D.Sign() != 0 {
		t.Fatal("private exponent D was not zeroed")
	}
	for i, p := range priv.Primes {
		if p.Sign() != 0 {
			t.Fatalf("prime %d was not zeroed", i)
		}
	}
}

func TestGenerateAccessCode(t *testing.T) {
	c1, err := GenerateAccessCode()
	if err != nil {
		t.Fatal(err)
	}
	c2, err := GenerateAccessCode()
	if err != nil {
		t.Fatal(err)
	}
	if len(c1) != AccessCodeLength {
		t.Fatalf("len = %d, want %d", len(c1), AccessCodeLength)
	}
	if c1 == c2 {
		t.Fatal("two access codes collided")
	}
	for i := range len(c1) {
		if strings.IndexByte(accessCodeAlphabet, c1[i]) < 0 {
			t.Fatalf("invalid character %q in access code", c1[i])
		}
	}
}

func TestDeviceTrustEnvelopeRoundTripAndAADBinding(t *testing.T) {
	uk, err := NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(uk)

	payload := []byte(`{"source":"email_otp","verifiedAt":"2026-12-24T00:00:00Z"}`)
	env, err := SealDeviceTrust(uk, "acc-1", "https://vault.example.com/", "User@Example.com", "dev-1", payload)
	if err != nil {
		t.Fatalf("SealDeviceTrust: %v", err)
	}
	if bytes.Contains(env.Ciphertext, []byte("email_otp")) {
		t.Fatal("plaintext leaked into ciphertext")
	}

	got, err := OpenDeviceTrust(uk, env, "acc-1", "https://vault.example.com", "user@example.com", "dev-1")
	if err != nil {
		t.Fatalf("OpenDeviceTrust: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("payload = %q, want %q", got, payload)
	}

	// Cross-account, cross-server, cross-device, or wrong-key opens must fail.
	if _, err := OpenDeviceTrust(uk, env, "acc-2", "https://vault.example.com", "user@example.com", "dev-1"); err == nil {
		t.Fatal("expected error for mismatched account ID")
	}
	if _, err := OpenDeviceTrust(uk, env, "acc-1", "https://other.example.com", "user@example.com", "dev-1"); err == nil {
		t.Fatal("expected error for mismatched server")
	}
	if _, err := OpenDeviceTrust(uk, env, "acc-1", "https://vault.example.com", "user@example.com", "dev-2"); err == nil {
		t.Fatal("expected error for mismatched device ID")
	}
	uk2, _ := NewUserKey()
	defer clear(uk2)
	if _, err := OpenDeviceTrust(uk2, env, "acc-1", "https://vault.example.com", "user@example.com", "dev-1"); err == nil {
		t.Fatal("expected error for wrong user key")
	}
}
