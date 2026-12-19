package crypto

import (
	"bytes"
	"errors"
	"testing"
)

var fastTestPINKDF = PINKDFParams{
	Algorithm: "argon2id",
	Time:      1,
	MemoryKiB: 1024,
	Threads:   1,
}

func TestValidatePIN(t *testing.T) {
	cases := []struct {
		pin  string
		want bool
	}{
		{"", false},
		{"123", false},
		{"abc", false},
		{"1234", true},
		{"ab!9", true},
		{"密码12", true},
		{"my-long-pin-passphrase", true},
	}
	for _, tc := range cases {
		if got := ValidatePIN(tc.pin); got != tc.want {
			t.Errorf("ValidatePIN(%q) = %v, want %v", tc.pin, got, tc.want)
		}
	}
}

func TestPINEnvelopeRoundTripAndAADBinding(t *testing.T) {
	userKey, err := NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	aad := []byte("vanguard.pin.v1|user-1|https://vault.example.com|hash-abc")

	env, err := SealUserKeyWithPIN([]byte("p!n42"), userKey, aad, fastTestPINKDF)
	if err != nil {
		t.Fatalf("SealUserKeyWithPIN: %v", err)
	}

	got, err := OpenUserKeyWithPIN([]byte("p!n42"), env, aad)
	if err != nil {
		t.Fatalf("OpenUserKeyWithPIN: %v", err)
	}
	if !bytes.Equal(got, userKey) {
		t.Fatalf("unwrapped userKey mismatch")
	}

	if _, err := OpenUserKeyWithPIN([]byte("wrong"), env, aad); !errors.Is(err, ErrPINDecrypt) {
		t.Fatalf("wrong PIN err = %v, want ErrPINDecrypt", err)
	}
	if _, err := OpenUserKeyWithPIN([]byte("p!n42"), env, []byte("vanguard.pin.v1|user-1|https://vault.example.com|rotated")); !errors.Is(err, ErrPINDecrypt) {
		t.Fatalf("mismatched AAD err = %v, want ErrPINDecrypt", err)
	}
}

func TestUserKeyEncryptedPINRoundTrip(t *testing.T) {
	userKey, err := NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	otherKey, err := NewUserKey()
	if err != nil {
		t.Fatal(err)
	}

	enc, err := EncryptPINWithUserKey([]byte("αβγ9"), userKey)
	if err != nil {
		t.Fatalf("EncryptPINWithUserKey: %v", err)
	}
	got, err := DecryptPINWithUserKey(enc, userKey)
	if err != nil {
		t.Fatalf("DecryptPINWithUserKey: %v", err)
	}
	if string(got) != "αβγ9" {
		t.Fatalf("decrypted PIN = %q, want %q", string(got), "αβγ9")
	}
	if _, err := DecryptPINWithUserKey(enc, otherKey); err == nil {
		t.Fatalf("expected error with different userKey")
	}
}
