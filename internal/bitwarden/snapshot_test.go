package bitwarden

import (
	"strings"
	"testing"
	"time"

	"vanguard/internal/crypto"
)

// Sealing tokens encrypts them with the user key; locking drops both keys
// and plaintext tokens from memory, and UnlockWith restores both offline.
func TestSessionSealUnsealAndDropKeys(t *testing.T) {
	const (
		email    = "ada@example.com"
		password = "correct-horse-battery"
		access   = "eyJ-access-secret-token"
		refresh  = "refresh-secret-token-42"
	)
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		t.Fatal(err)
	}
	stretchEnc, stretchMac := crypto.StretchMasterKey(mk)
	userKey, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := crypto.EncryptBytes(userKey, stretchEnc, stretchMac)
	if err != nil {
		t.Fatal(err)
	}

	s := RestoreSession(RestoreParams{
		Server:           "https://vault.example.com",
		DeviceID:         "dev-123",
		Endpoints:        Endpoints{API: "https://api.example.com", Identity: "https://id.example.com", Notifications: "https://ws.example.com"},
		Email:            email,
		UserID:           "user-1",
		KDF:              kdf,
		EncryptedUserKey: wrapped,
	})
	if !s.Locked() {
		t.Fatal("restored session should start locked")
	}
	if err := s.UnlockWith("wrong-password"); err == nil {
		t.Fatal("wrong password unlocked session")
	}
	if err := s.UnlockWith(password); err != nil {
		t.Fatalf("UnlockWith: %v", err)
	}

	s.AccessToken = access
	s.RefreshToken = refresh
	s.tokenExpiry = time.Now().Add(30 * time.Minute)
	s.API.SetTokens(access, refresh)

	sealed, err := s.SealTokens()
	if err != nil {
		t.Fatalf("SealTokens: %v", err)
	}
	if strings.Contains(sealed, access) || strings.Contains(sealed, refresh) {
		t.Fatal("sealed tokens contain plaintext token")
	}
	s.EncryptedTokens = sealed

	// Locking clears both crypto keys and plaintext tokens from RAM.
	s.DropKeys()
	if !s.Locked() {
		t.Fatal("session still unlocked after DropKeys")
	}
	if s.HasTokens() || s.API.currentAccess() != "" || s.API.currentRefresh() != "" {
		t.Fatal("plaintext tokens remained in RAM after DropKeys")
	}

	// Restoring a fresh session with sealed tokens and unlocking recovers them offline.
	s2 := RestoreSession(RestoreParams{
		Server:           "https://vault.example.com",
		DeviceID:         s.DeviceID(),
		Endpoints:        s.Endpoints(),
		Email:            email,
		UserID:           "user-1",
		KDF:              kdf,
		EncryptedUserKey: wrapped,
		EncryptedTokens:  sealed,
	})
	if err := s2.UnlockWith(password); err != nil {
		t.Fatalf("second UnlockWith: %v", err)
	}
	if s2.AccessToken != access || s2.RefreshToken != refresh {
		t.Fatalf("unsealed tokens = (%q, %q), want (%q, %q)", s2.AccessToken, s2.RefreshToken, access, refresh)
	}
	if s2.Endpoints().API != "https://api.example.com" || s2.DeviceID() != "dev-123" {
		t.Fatalf("endpoints/device not preserved: %+v %q", s2.Endpoints(), s2.DeviceID())
	}
}
