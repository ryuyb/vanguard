package passkey

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"
	"vanguard/internal/vault"
	"vanguard/internal/webauthn"
)

func registered(t *testing.T, algorithm int64) Registration {
	t.Helper()
	challenge := bytes.Repeat([]byte{7}, 32)
	reg, err := Create(CreateOptions{
		RPID: "example.com", Origin: "https://login.example.com", Challenge: challenge,
		UserName: "avery", UserDisplayName: "Avery Chen", RPName: "Example",
		Algorithm: algorithm, UserVerified: true, RequireUV: true, Discoverable: true,
		Now: time.Date(2026, 12, 24, 1, 2, 3, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if reg.Passkey.CredentialID == "" || reg.Passkey.KeyValue == "" || reg.Passkey.UserHandle == "" {
		t.Fatalf("passkey missing material: %+v", reg.Passkey)
	}
	if reg.Passkey.KeyType != "public-key" || reg.Passkey.KeyAlgorithm != "ECDSA" {
		t.Fatalf("key metadata = %+v", reg.Passkey)
	}
	if !reg.Passkey.Discoverable || reg.Passkey.Counter != 0 {
		t.Fatalf("flags = discoverable %v counter %d", reg.Passkey.Discoverable, reg.Passkey.Counter)
	}
	if !reg.Passkey.CreatedAt.Equal(time.Date(2026, 12, 24, 1, 2, 3, 0, time.UTC)) {
		t.Fatalf("created at = %v", reg.Passkey.CreatedAt)
	}
	verified, err := webauthn.VerifyRegistration(reg.AttestationObject, reg.ClientDataJSON, webauthn.VerifyRegistrationOptions{
		RPID: "example.com", Origin: "https://login.example.com", Challenge: challenge,
		RequireUserVerification: true, ExpectedCredentialID: reg.CredentialID,
	})
	if err != nil {
		t.Fatalf("VerifyRegistration: %v", err)
	}
	if !bytes.Equal(verified.PublicKeySPKI, reg.PublicKeySPKI) {
		t.Fatal("registration public key mismatch")
	}
	return reg
}

func TestCreateVerifyAndAssert(t *testing.T) {
	for _, alg := range []int64{0, webauthn.AlgES384, webauthn.AlgES512} {
		reg := registered(t, alg)
		challenge := bytes.Repeat([]byte{9}, 32)
		assertion, counter, err := MakeAssertion(reg.Passkey, webauthn.AssertionOptions{
			RPID: "example.com", Origin: "https://login.example.com", Challenge: challenge,
			UserVerified: true, RequireUV: true, AllowCredentials: [][]byte{reg.CredentialID},
		})
		if err != nil {
			t.Fatalf("MakeAssertion: %v", err)
		}
		if counter != 0 || assertion.SignCount != 0 {
			t.Fatalf("counter = %d / %d, want 0", counter, assertion.SignCount)
		}
		spki, err := PublicKeySPKI(reg.Passkey)
		if err != nil {
			t.Fatalf("PublicKeySPKI: %v", err)
		}
		verified, err := webauthn.VerifyAssertion(assertion, webauthn.VerifyAssertionOptions{
			RPID: "example.com", Origin: "https://login.example.com", Challenge: challenge,
			RequireUserVerification: true, AllowCredentials: [][]byte{reg.CredentialID},
			StoredSignCount: 0, PublicKeySPKI: spki,
		})
		if err != nil {
			t.Fatalf("VerifyAssertion: %v", err)
		}
		if !verified.UserVerified || !bytes.Equal(verified.CredentialID, reg.CredentialID) {
			t.Fatalf("verified = %+v", verified)
		}
	}
}

func TestAssertionCounterAdvancesOnlyWhenStarted(t *testing.T) {
	reg := registered(t, 0)
	p := reg.Passkey
	challenge := bytes.Repeat([]byte{1}, 32)
	opts := webauthn.AssertionOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: challenge, UserVerified: true,
	}
	_, c, err := MakeAssertion(p, opts)
	if err != nil || c != 0 {
		t.Fatalf("first counter = %d, err %v", c, err)
	}
	p.Counter = c
	_, c, err = MakeAssertion(p, opts)
	if err != nil || c != 0 {
		t.Fatalf("zero counter changed: %d, %v", c, err)
	}
	p.Counter = 5
	a, c, err := MakeAssertion(p, opts)
	if err != nil || c != 6 || a.SignCount != 6 {
		t.Fatalf("counter = %d / %d, want 6 (err %v)", c, a.SignCount, err)
	}
	spki, _ := PublicKeySPKI(p)
	if _, err := webauthn.VerifyAssertion(a, webauthn.VerifyAssertionOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: challenge,
		StoredSignCount: 5, PublicKeySPKI: spki,
	}); err != nil {
		t.Fatalf("verify incremented assertion: %v", err)
	}
	if _, err := webauthn.VerifyAssertion(a, webauthn.VerifyAssertionOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: challenge,
		StoredSignCount: 6, PublicKeySPKI: spki,
	}); !errors.Is(err, webauthn.ErrSignCount) {
		t.Fatalf("replay err = %v, want ErrSignCount", err)
	}
}

func TestMakeAssertionRejectsMismatches(t *testing.T) {
	reg := registered(t, 0)
	challenge := bytes.Repeat([]byte{2}, 32)
	base := webauthn.AssertionOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: challenge,
		UserVerified: true, RequireUV: true, AllowCredentials: [][]byte{reg.CredentialID},
	}
	tests := []struct {
		name string
		opts webauthn.AssertionOptions
		cred vault.Passkey
		want error
	}{
		{"wrong rp", base, func() vault.Passkey { p := reg.Passkey; p.RpID = "evil.example.org"; return p }(), webauthn.ErrRPIDMismatch},
		{"not allowed", base, reg.Passkey, webauthn.ErrCredentialNotFound},
		{"uv required", func() webauthn.AssertionOptions { o := base; o.UserVerified = false; return o }(), reg.Passkey, webauthn.ErrUserVerificationRequired},
	}
	// not allowed uses another allow list.
	notAllowed := base
	notAllowed.AllowCredentials = [][]byte{[]byte("other")}
	tests[1].opts = notAllowed
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := MakeAssertion(tc.cred, tc.opts); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
	badHandle := base
	badHandle.UserHandle = []byte("wrong-handle")
	if _, _, err := MakeAssertion(reg.Passkey, badHandle); !errors.Is(err, webauthn.ErrUserHandleMismatch) {
		t.Fatalf("user handle err = %v", err)
	}
}

func TestSignAssertionHashForAutoFill(t *testing.T) {
	reg := registered(t, webauthn.AlgES256)
	challenge := bytes.Repeat([]byte{3}, 32)
	clientData, err := webauthn.ClientDataJSON("webauthn.get", challenge, "https://login.example.com")
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(clientData)
	opts := webauthn.AssertionOptions{
		RPID: "example.com", Origin: "https://login.example.com",
		RequireUV: true, AllowCredentials: [][]byte{reg.CredentialID},
	}
	assertion, counter, err := SignAssertionHash(reg.Passkey, "example.com", hash[:], opts, true)
	if err != nil {
		t.Fatalf("SignAssertionHash: %v", err)
	}
	assertion.ClientDataJSON = clientData
	spki, _ := PublicKeySPKI(reg.Passkey)
	if _, err := webauthn.VerifyAssertion(assertion, webauthn.VerifyAssertionOptions{
		RPID: "example.com", Origin: "https://login.example.com", Challenge: challenge,
		RequireUserVerification: true, AllowCredentials: [][]byte{reg.CredentialID},
		StoredSignCount: 0, PublicKeySPKI: spki,
	}); err != nil || counter != 0 {
		t.Fatalf("AutoFill assertion did not verify: %v (counter %d)", err, counter)
	}
	if _, _, err := SignAssertionHash(reg.Passkey, "other.example.com", hash[:], opts, true); !errors.Is(err, webauthn.ErrRPIDMismatch) {
		t.Fatalf("wrong rp err = %v", err)
	}
	if _, _, err := SignAssertionHash(reg.Passkey, "example.com", hash[:], opts, false); !errors.Is(err, webauthn.ErrUserVerificationRequired) {
		t.Fatalf("uv err = %v", err)
	}
	if _, _, err := SignAssertionHash(reg.Passkey, "example.com", hash[:], opts, true); err != nil {
		// still valid with a fresh call
		t.Fatalf("second call: %v", err)
	}
	if _, _, err := SignAssertionHash(reg.Passkey, "example.com", hash[:4], opts, true); err == nil {
		t.Fatal("short client data hash accepted")
	}
	badAllow := opts
	badAllow.AllowCredentials = [][]byte{[]byte("nope")}
	if _, _, err := SignAssertionHash(reg.Passkey, "example.com", hash[:], badAllow, true); !errors.Is(err, webauthn.ErrCredentialNotFound) {
		t.Fatalf("allowed list err = %v", err)
	}
	badHandle := opts
	badHandle.UserHandle = []byte("other")
	if _, _, err := SignAssertionHash(reg.Passkey, "example.com", hash[:], badHandle, true); !errors.Is(err, webauthn.ErrUserHandleMismatch) {
		t.Fatalf("user handle err = %v", err)
	}
}

func TestCipherPasskeyMutationsCopy(t *testing.T) {
	reg := registered(t, 0)
	orig := vault.Cipher{ID: "c-1", Type: vault.TypeLogin, Name: "Site", Login: &vault.Login{
		Passkeys: []vault.Passkey{reg.Passkey},
	}}
	renamed := ApplyRename(reg.Passkey, Rename{UserName: "  new-user ", UserDisplayName: "New Name", RPName: "New Site"})
	if err := ValidateRename(Rename{UserName: "short"}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateRename(Rename{UserName: strings.Repeat("x", 257)}); err == nil {
		t.Fatal("overlong rename accepted")
	}
	updated, ok := Replace(orig, renamed)
	if !ok {
		t.Fatal("Replace did not find passkey")
	}
	if orig.Login.Passkeys[0].UserName != "avery" {
		t.Fatal("Replace mutated the original cipher")
	}
	if updated.Login.Passkeys[0].UserName != "new-user" || updated.Login.Passkeys[0].UserDisplayName != "New Name" {
		t.Fatalf("renamed = %+v", updated.Login.Passkeys[0])
	}
	if updated.Login.Passkeys[0].KeyValue != reg.Passkey.KeyValue {
		t.Fatal("rename changed private key")
	}
	// Replace with a credential ID that is not present.
	if _, ok := Replace(orig, ApplyRename(reg.Passkey, Rename{UserName: "x"})); !ok {
		// same ID is present: expected true
		t.Fatal("unexpected miss")
	}
	other := reg.Passkey
	other.CredentialID = "99999999-9999-4999-8999-999999999999"
	if _, ok := Replace(orig, other); ok {
		t.Fatal("Replace found a passkey that is not in the cipher")
	}
	if _, ok := WithPasskey(orig, other); !ok {
		t.Fatal("WithPasskey rejected a new credential")
	}
	if _, ok := WithPasskey(orig, reg.Passkey); ok {
		t.Fatal("WithPasskey accepted a duplicate credential ID")
	}
	removed, ok := Remove(orig, reg.Passkey.CredentialID)
	if !ok || len(removed.Login.Passkeys) != 0 {
		t.Fatalf("Remove: ok=%v passkeys=%d", ok, len(removed.Login.Passkeys))
	}
	if len(orig.Login.Passkeys) != 1 {
		t.Fatal("Remove mutated the original cipher")
	}
	if p, idx, ok := Find(orig, reg.Passkey.CredentialID); !ok || idx != 0 || p.UserName != "avery" {
		t.Fatalf("Find = %+v, %d, %v", p, idx, ok)
	}
	if _, _, ok := Find(orig, "missing"); ok {
		t.Fatal("Find found a missing credential")
	}
}

func TestCreateValidatesInputs(t *testing.T) {
	_, err := Create(CreateOptions{
		RPID: "example.com", Origin: "http://example.com", Challenge: []byte{1},
	})
	if !errors.Is(err, webauthn.ErrOriginNotAllowed) {
		t.Fatalf("http origin err = %v", err)
	}
	_, err = Create(CreateOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: []byte{1},
		RequireUV: true, UserVerified: false,
	})
	if !errors.Is(err, webauthn.ErrUserVerificationRequired) {
		t.Fatalf("uv err = %v", err)
	}
	// A randomly generated 16-byte user handle need not be UTF-8.
	reg, err := Create(CreateOptions{
		RPID: "example.com", Origin: "https://example.com",
		Challenge:  bytes.Repeat([]byte{1}, 32),
		UserHandle: []byte{0xff, 0xfe, 0x00, 0x01},
	})
	if err != nil {
		t.Fatalf("opaque user handle rejected: %v", err)
	}
	handle, err := UserHandleBytes(reg.Passkey)
	if err != nil || !bytes.Equal(handle, []byte{0xff, 0xfe, 0x00, 0x01}) {
		t.Fatalf("user handle round trip = %x, %v", handle, err)
	}
}

func TestCredentialRejectsCorruptStorage(t *testing.T) {
	reg := registered(t, 0)
	p := reg.Passkey
	p.KeyValue = "!!!"
	if _, _, err := MakeAssertion(p, webauthn.AssertionOptions{RPID: "example.com", Origin: "https://example.com", Challenge: []byte{1}}); err == nil {
		t.Fatal("corrupt private key accepted")
	}
	p = reg.Passkey
	p.KeyCurve = "P-384"
	if _, _, err := MakeAssertion(p, webauthn.AssertionOptions{RPID: "example.com", Origin: "https://example.com", Challenge: []byte{1}}); !errors.Is(err, webauthn.ErrUnsupportedAlgorithm) {
		t.Fatalf("curve mismatch err = %v", err)
	}
	p = reg.Passkey
	p.KeyValue = ""
	if _, _, err := MakeAssertion(p, webauthn.AssertionOptions{RPID: "example.com", Origin: "https://example.com", Challenge: []byte{1}}); err == nil {
		t.Fatal("missing private key accepted")
	}
}
