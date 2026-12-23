package crypto

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

func TestGeneratorHistorySealOpenRoundTrip(t *testing.T) {
	userKey, err := NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	plain := []byte(`{"entries":[{"id":"h1","value":"correct-horse-battery-staple"}]}`)
	env, err := SealGeneratorHistory(userKey, "acct-1", "user-1", "https://vault.example.com", plain, now)
	if err != nil {
		t.Fatal(err)
	}
	if env.Version != GeneratorHistoryVersion || env.Algorithm != GeneratorHistoryAlgorithm || env.KDF != GeneratorHistoryKDF {
		t.Fatalf("header = %+v", env)
	}
	if !env.UpdatedAt.Equal(now) {
		t.Fatalf("updatedAt = %v", env.UpdatedAt)
	}
	if bytes.Contains(env.Ciphertext, []byte("correct-horse")) || bytes.Contains(env.Ciphertext, []byte("entries")) {
		t.Fatal("ciphertext leaks plaintext")
	}
	if bytes.Contains(env.Nonce, []byte("correct-horse")) {
		t.Fatal("nonce contains plaintext")
	}

	got, err := OpenGeneratorHistory(userKey, env, "acct-1", "user-1", "https://vault.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("plain = %q, want %q", got, plain)
	}

	// A fresh seal uses a different nonce.
	env2, err := SealGeneratorHistory(userKey, "acct-1", "user-1", "https://vault.example.com", plain, now)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(env.Nonce, env2.Nonce) {
		t.Fatal("nonce reused across seals")
	}
}

func TestGeneratorHistoryRejectsMismatchesAndTampering(t *testing.T) {
	userKey, err := NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	otherKey, err := NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	env, err := SealGeneratorHistory(userKey, "acct-1", "user-1", "https://vault.example.com", []byte("secret payload"), time.Now())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := OpenGeneratorHistory(otherKey, env, "acct-1", "user-1", "https://vault.example.com"); !errors.Is(err, ErrGeneratorHistoryDecrypt) {
		t.Fatalf("wrong key = %v", err)
	}
	if _, err := OpenGeneratorHistory(userKey, env, "acct-2", "user-1", "https://vault.example.com"); !errors.Is(err, ErrGeneratorHistoryDecrypt) {
		t.Fatalf("wrong account = %v", err)
	}
	if _, err := OpenGeneratorHistory(userKey, env, "acct-1", "user-2", "https://vault.example.com"); !errors.Is(err, ErrGeneratorHistoryDecrypt) {
		t.Fatalf("wrong user = %v", err)
	}
	if _, err := OpenGeneratorHistory(userKey, env, "acct-1", "user-1", "https://other.example.com"); !errors.Is(err, ErrGeneratorHistoryDecrypt) {
		t.Fatalf("wrong server = %v", err)
	}

	tampered := env
	tampered.Ciphertext = append([]byte(nil), env.Ciphertext...)
	tampered.Ciphertext[0] ^= 0xff
	if _, err := OpenGeneratorHistory(userKey, tampered, "acct-1", "user-1", "https://vault.example.com"); !errors.Is(err, ErrGeneratorHistoryDecrypt) {
		t.Fatalf("tampered ciphertext = %v", err)
	}
	tamperedNonce := env
	tamperedNonce.Nonce = append([]byte(nil), env.Nonce...)
	tamperedNonce.Nonce[0] ^= 0xff
	if _, err := OpenGeneratorHistory(userKey, tamperedNonce, "acct-1", "user-1", "https://vault.example.com"); !errors.Is(err, ErrGeneratorHistoryDecrypt) {
		t.Fatalf("tampered nonce = %v", err)
	}
	badHeader := env
	badHeader.AccountID = "acct-2"
	if _, err := OpenGeneratorHistory(userKey, badHeader, "acct-1", "user-1", "https://vault.example.com"); !errors.Is(err, ErrGeneratorHistoryDecrypt) {
		t.Fatalf("tampered header = %v", err)
	}

	future := env
	future.Version = GeneratorHistoryVersion + 1
	if _, err := OpenGeneratorHistory(userKey, future, "acct-1", "user-1", "https://vault.example.com"); !errors.Is(err, ErrGeneratorHistoryVersion) {
		t.Fatalf("future version = %v", err)
	}
	if _, err := OpenGeneratorHistory(make([]byte, 16), env, "acct-1", "user-1", "https://vault.example.com"); !errors.Is(err, ErrGeneratorHistoryDecrypt) {
		t.Fatalf("short key = %v", err)
	}
}
