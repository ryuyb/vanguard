package crypto

import (
	"errors"
	"strings"
	"testing"
)

func TestWrapAndUnwrapUserKey(t *testing.T) {
	userKey, err := NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		email string
		kdf   KDFParams
	}{
		{"pbkdf2", "avery@example.com", KDFParams{Type: KDFPBKDF2, Iterations: 1000}},
		{"argon2", "avery@example.com", KDFParams{Type: KDFArgon2id, Iterations: 1, Memory: 15, Parallelism: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			wrapped, hash, mk, err := WrapUserKey("correct horse battery staple", tc.email, tc.kdf, userKey)
			if err != nil {
				t.Fatalf("WrapUserKey: %v", err)
			}
			if len(mk) != 32 || hash == "" || wrapped == "" {
				t.Fatalf("wrap results = len(mk) %d hash %q wrapped %q", len(mk), hash, wrapped)
			}
			gotKey, gotMK, err := UnwrapUserKey("correct horse battery staple", tc.email, tc.kdf, wrapped)
			if err != nil {
				t.Fatalf("UnwrapUserKey: %v", err)
			}
			defer clear(gotKey)
			if string(gotKey) != string(userKey) || string(gotMK) != string(mk) {
				t.Fatalf("unwrap returned different key material")
			}
			if _, _, err := UnwrapUserKey("wrong password!", tc.email, tc.kdf, wrapped); err == nil {
				t.Fatalf("wrong password unexpectedly unwrapped the user key")
			}
			// A different email is a different salt and must not unwrap either.
			if _, _, err := UnwrapUserKey("correct horse battery staple", "other@example.com", tc.kdf, wrapped); err == nil {
				t.Fatalf("wrong email unexpectedly unwrapped the user key")
			}
		})
	}
}

func TestValidateAccountKDF(t *testing.T) {
	valid := []KDFParams{
		{Type: KDFPBKDF2, Iterations: MinimumAccountPBKDF2Iterations},
		{Type: KDFPBKDF2, Iterations: MaxAccountPBKDF2Iterations},
		{Type: KDFArgon2id, Iterations: 1, Memory: MinArgon2MemoryMiB, Parallelism: 1},
		{Type: KDFArgon2id, Iterations: 6, Memory: DefaultArgon2MemoryMiB, Parallelism: DefaultArgon2Parallelism},
		{Type: KDFArgon2id, Iterations: MaxArgon2Iterations, Memory: MaxArgon2MemoryMiB, Parallelism: MaxArgon2Parallelism},
	}
	for _, k := range valid {
		if err := ValidateAccountKDF(k); err != nil {
			t.Errorf("ValidateAccountKDF(%+v) = %v, want nil", k, err)
		}
	}
	invalid := []KDFParams{
		{Type: KDFPBKDF2, Iterations: MinimumAccountPBKDF2Iterations - 1},
		{Type: KDFPBKDF2, Iterations: MaxAccountPBKDF2Iterations + 1},
		{Type: KDFArgon2id, Iterations: 0, Memory: 32, Parallelism: 4},
		{Type: KDFArgon2id, Iterations: MaxArgon2Iterations + 1, Memory: 32, Parallelism: 4},
		{Type: KDFArgon2id, Iterations: 6, Memory: MinArgon2MemoryMiB - 1, Parallelism: 4},
		{Type: KDFArgon2id, Iterations: 6, Memory: MaxArgon2MemoryMiB + 1, Parallelism: 4},
		{Type: KDFArgon2id, Iterations: 6, Memory: 32, Parallelism: 0},
		{Type: KDFArgon2id, Iterations: 6, Memory: 32, Parallelism: MaxArgon2Parallelism + 1},
		{Type: 9, Iterations: 1},
	}
	for _, k := range invalid {
		err := ValidateAccountKDF(k)
		if !errors.Is(err, ErrInvalidAccountKDF) {
			t.Errorf("ValidateAccountKDF(%+v) = %v, want ErrInvalidAccountKDF", k, err)
		}
	}
}

func TestValidateNewMasterPassword(t *testing.T) {
	if err := ValidateNewMasterPassword("old-password-123", "new-password-1234"); err != nil {
		t.Fatalf("valid password rejected: %v", err)
	}
	if err := ValidateNewMasterPassword("old-password-123", "old-password-123"); err == nil {
		t.Fatal("unchanged password accepted")
	}
	if err := ValidateNewMasterPassword("old-password-123", strings.Repeat("a", 11)); err == nil {
		t.Fatal("short password accepted")
	}
	if err := ValidateNewMasterPassword("", ""); err == nil {
		t.Fatal("empty password accepted")
	}
	// Count is in runes, so 12 multi-byte characters are enough.
	if err := ValidateNewMasterPassword("old-password-123", strings.Repeat("密", 12)); err != nil {
		t.Fatalf("12-rune password rejected: %v", err)
	}
}
