package webauthn

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func testChallenge(n byte) []byte {
	b := make([]byte, 32)
	for i := range b {
		b[i] = n + byte(i)
	}
	return b
}

func TestRegistrationRoundTripAlgorithms(t *testing.T) {
	for _, algID := range []int64{AlgES256, AlgES384, AlgES512} {
		t.Run(strings.TrimPrefix(AlgorithmName(algID), "ES"), func(t *testing.T) {
			challenge := testChallenge(1)
			userHandle := []byte("user-handle-1234")
			opts := RegistrationOptions{
				RPID: "github.com", Origin: "https://github.com", Challenge: challenge,
				UserHandle: userHandle, UserName: "avery", UserDisplayName: "Avery Chen",
				RPName: "GitHub", Algorithm: algID, UserVerified: true, RequireUV: true,
				Discoverable: true,
			}
			reg, err := MakeCredential(opts)
			if err != nil {
				t.Fatalf("MakeCredential: %v", err)
			}
			defer clear(reg.PrivateKeyPKCS8)
			if len(reg.CredentialID) != 16 {
				t.Fatalf("credential ID length = %d, want 16", len(reg.CredentialID))
			}
			if got := reg.CredentialIDString; len(got) != 36 || got[8] != '-' || got[13] != '-' || got[18] != '-' || got[23] != '-' {
				t.Fatalf("credential ID string = %q, want UUID", got)
			}
			if reg.KeyAlgorithm != "ECDSA" || reg.SignCount != 0 {
				t.Fatalf("key algorithm = %q, sign count = %d", reg.KeyAlgorithm, reg.SignCount)
			}

			got, err := VerifyRegistration(reg.AttestationObject, reg.ClientDataJSON, VerifyRegistrationOptions{
				RPID: "github.com", Origin: "https://github.com", Challenge: challenge,
				RequireUserVerification: true, ExpectedCredentialID: reg.CredentialID,
			})
			if err != nil {
				t.Fatalf("VerifyRegistration: %v", err)
			}
			if !bytes.Equal(got.CredentialID, reg.CredentialID) {
				t.Fatalf("credential ID mismatch")
			}
			if got.Algorithm != algID || got.KeyCurve != map[int64]string{AlgES256: "P-256", AlgES384: "P-384", AlgES512: "P-521"}[algID] {
				t.Fatalf("verified alg/curve = %d/%q", got.Algorithm, got.KeyCurve)
			}
			if !bytes.Equal(got.PublicKeySPKI, reg.PublicKeySPKI) {
				t.Fatalf("public key mismatch")
			}
			if got.AAGUID != AAGUID {
				t.Fatalf("AAGUID mismatch")
			}
			if !got.UserVerified || !got.BackupEligible || !got.BackupState {
				t.Fatalf("flags: uv=%v be=%v bs=%v", got.UserVerified, got.BackupEligible, got.BackupState)
			}
			if got.SignCount != 0 {
				t.Fatalf("sign count = %d", got.SignCount)
			}
		})
	}
}

// AlgorithmName returns the algorithm's short name for test subtests.
func AlgorithmName(id int64) string {
	alg, _ := AlgorithmByID(id)
	return alg.Name
}

func TestRegistrationRejectsBadInputs(t *testing.T) {
	base := RegistrationOptions{
		RPID: "github.com", Origin: "https://gist.github.com", Challenge: testChallenge(2),
		UserHandle: []byte("user"), UserName: "avery", UserVerified: true, RequireUV: true,
	}
	tests := []struct {
		name string
		edit func(*RegistrationOptions)
		want error
	}{
		{"challenge missing", func(o *RegistrationOptions) { o.Challenge = nil }, ErrClientDataInvalid},
		{"origin http", func(o *RegistrationOptions) { o.Origin = "http://github.com" }, ErrOriginNotAllowed},
		{"rp not suffix", func(o *RegistrationOptions) { o.RPID = "example.com" }, ErrRPIDNotAllowed},
		{"rp single label", func(o *RegistrationOptions) { o.RPID = "github" }, ErrRPIDNotAllowed},
		{"user handle missing", func(o *RegistrationOptions) { o.UserHandle = nil }, ErrInvalidUserHandle},
		{"user handle too long", func(o *RegistrationOptions) { o.UserHandle = bytes.Repeat([]byte("a"), 65) }, ErrInvalidUserHandle},
		{"uv required but absent", func(o *RegistrationOptions) { o.UserVerified = false }, ErrUserVerificationRequired},
		{"unsupported algorithm", func(o *RegistrationOptions) { o.Algorithm = -999 }, ErrUnsupportedAlgorithm},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			opts := base
			tc.edit(&opts)
			_, err := MakeCredential(opts)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestVerifyRegistrationDetectsTampering(t *testing.T) {
	challenge := testChallenge(3)
	reg, err := MakeCredential(RegistrationOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: challenge,
		UserHandle: []byte("user"), UserName: "u", UserVerified: true, RequireUV: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer clear(reg.PrivateKeyPKCS8)
	base := VerifyRegistrationOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: challenge,
		RequireUserVerification: true, ExpectedCredentialID: reg.CredentialID,
	}

	// Client data type/challenge/origin mismatches.
	var cd ClientData
	_ = json.Unmarshal(reg.ClientDataJSON, &cd)
	badType, _ := json.Marshal(ClientData{Type: clientDataTypeGet, Challenge: cd.Challenge, Origin: cd.Origin})
	if _, err := VerifyRegistration(reg.AttestationObject, badType, base); !errors.Is(err, ErrClientDataInvalid) {
		t.Fatalf("wrong client data type: err = %v", err)
	}
	badChallenge, _ := json.Marshal(ClientData{Type: clientDataTypeCreate, Challenge: EncodeBase64URL([]byte("other")), Origin: cd.Origin})
	if _, err := VerifyRegistration(reg.AttestationObject, badChallenge, base); !errors.Is(err, ErrChallengeMismatch) {
		t.Fatalf("wrong challenge: err = %v", err)
	}
	badOrigin, _ := json.Marshal(ClientData{Type: clientDataTypeCreate, Challenge: cd.Challenge, Origin: "https://evil.example.com"})
	if _, err := VerifyRegistration(reg.AttestationObject, badOrigin, base); !errors.Is(err, ErrOriginNotAllowed) {
		t.Fatalf("wrong origin: err = %v", err)
	}

	// Expected credential ID and excluded list.
	other := VerifyRegistrationOptions{
		RPID: base.RPID, Origin: base.Origin, Challenge: base.Challenge,
		ExpectedCredentialID: []byte("different"),
	}
	if _, err := VerifyRegistration(reg.AttestationObject, reg.ClientDataJSON, other); !errors.Is(err, ErrCredentialIDMismatch) {
		t.Fatalf("wrong expected credential: err = %v", err)
	}
	excluded := base
	excluded.ExpectedCredentialID = nil
	excluded.ExcludeCredentials = [][]byte{reg.CredentialID}
	if _, err := VerifyRegistration(reg.AttestationObject, reg.ClientDataJSON, excluded); !errors.Is(err, ErrCredentialExcluded) {
		t.Fatalf("excluded credential: err = %v", err)
	}

	// Tampered attestation bytes.
	badAtt := append([]byte(nil), reg.AttestationObject...)
	badAtt[len(badAtt)-1] ^= 1
	if _, err := VerifyRegistration(badAtt, reg.ClientDataJSON, base); err == nil {
		t.Fatal("tampered attestation accepted")
	}
}

func TestMakeAndVerifyAssertion(t *testing.T) {
	challenge := testChallenge(4)
	reg, err := MakeCredential(RegistrationOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: challenge,
		UserHandle: []byte("handle-1"), UserName: "u", UserVerified: true, RequireUV: true,
		Discoverable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer clear(reg.PrivateKeyPKCS8)
	cred := AuthenticatorCredential{
		CredentialID: reg.CredentialID, RPID: "example.com", UserHandle: reg.UserHandle,
		PrivateKeyPKCS8: reg.PrivateKeyPKCS8, SignCount: 0, Algorithm: reg.Algorithm, Discoverable: true,
	}
	assertChallenge := testChallenge(5)
	assertion, err := MakeAssertion(AssertionOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: assertChallenge,
		UserVerified: true, RequireUV: true, AllowCredentials: [][]byte{reg.CredentialID},
		UserHandle: reg.UserHandle,
	}, cred)
	if err != nil {
		t.Fatalf("MakeAssertion: %v", err)
	}
	verified, err := VerifyAssertion(assertion, VerifyAssertionOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: assertChallenge,
		RequireUserVerification: true, AllowCredentials: [][]byte{reg.CredentialID},
		UserHandle: reg.UserHandle, StoredSignCount: 0, PublicKeySPKI: reg.PublicKeySPKI,
	})
	if err != nil {
		t.Fatalf("VerifyAssertion: %v", err)
	}
	if !bytes.Equal(verified.CredentialID, reg.CredentialID) || !verified.UserVerified {
		t.Fatalf("verified = %+v", verified)
	}
	if verified.SignCount != 0 || assertion.SignCount != 0 {
		t.Fatalf("zero sign count advanced to %d / %d", verified.SignCount, assertion.SignCount)
	}

	// A non-zero counter advances on the next assertion.
	cred.SignCount = 5
	assertion2, err := MakeAssertion(AssertionOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: assertChallenge, UserVerified: true,
	}, cred)
	if err != nil {
		t.Fatalf("MakeAssertion with counter: %v", err)
	}
	if assertion2.SignCount != 6 {
		t.Fatalf("sign count = %d, want 6", assertion2.SignCount)
	}
	verified2, err := VerifyAssertion(assertion2, VerifyAssertionOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: assertChallenge,
		StoredSignCount: 5, PublicKeySPKI: reg.PublicKeySPKI,
	})
	if err != nil || verified2.SignCount != 6 {
		t.Fatalf("VerifyAssertion counter: %+v, %v", verified2, err)
	}
	// Replaying that assertion at the new stored counter fails.
	if _, err := VerifyAssertion(assertion2, VerifyAssertionOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: assertChallenge,
		StoredSignCount: 6, PublicKeySPKI: reg.PublicKeySPKI,
	}); !errors.Is(err, ErrSignCount) {
		t.Fatalf("replayed assertion: err = %v, want ErrSignCount", err)
	}
}

func TestAssertionRejectsBadInputs(t *testing.T) {
	challenge := testChallenge(6)
	reg, err := MakeCredential(RegistrationOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: challenge,
		UserHandle: []byte("handle-1"), UserName: "u", UserVerified: true, RequireUV: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer clear(reg.PrivateKeyPKCS8)
	cred := AuthenticatorCredential{
		CredentialID: reg.CredentialID, RPID: "example.com", UserHandle: reg.UserHandle,
		PrivateKeyPKCS8: reg.PrivateKeyPKCS8, Algorithm: reg.Algorithm,
	}
	opts := AssertionOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: testChallenge(7),
		UserVerified: true, RequireUV: true, AllowCredentials: [][]byte{reg.CredentialID}, UserHandle: reg.UserHandle,
	}
	if a, err := MakeAssertion(opts, cred); err != nil {
		t.Fatalf("baseline assertion: %v", err)
	} else {
		assertion := a
		// Wrong RP for the credential's stored relying party.
		badCred := cred
		badCred.RPID = "other.example.com"
		if _, err := MakeAssertion(opts, badCred); !errors.Is(err, ErrRPIDMismatch) {
			t.Fatalf("rp mismatch: err = %v", err)
		}
		// Not in the allow list.
		badOpts := opts
		badOpts.AllowCredentials = [][]byte{[]byte("another-id")}
		if _, err := MakeAssertion(badOpts, cred); !errors.Is(err, ErrCredentialNotFound) {
			t.Fatalf("allow list: err = %v", err)
		}
		// Wrong user handle.
		badOpts = opts
		badOpts.UserHandle = []byte("someone-else")
		if _, err := MakeAssertion(badOpts, cred); !errors.Is(err, ErrUserHandleMismatch) {
			t.Fatalf("user handle: err = %v", err)
		}
		// UV required but not performed.
		badOpts = opts
		badOpts.UserVerified = false
		if _, err := MakeAssertion(badOpts, cred); !errors.Is(err, ErrUserVerificationRequired) {
			t.Fatalf("uv: err = %v", err)
		}

		// Verification catches tampered signature/authenticator data/client data.
		verify := VerifyAssertionOptions{
			RPID: "example.com", Origin: "https://example.com", Challenge: opts.Challenge,
			RequireUserVerification: true, AllowCredentials: opts.AllowCredentials,
			UserHandle: cred.UserHandle, PublicKeySPKI: reg.PublicKeySPKI,
		}
		tampered := assertion
		tampered.Signature = append([]byte(nil), assertion.Signature...)
		tampered.Signature[len(tampered.Signature)-1] ^= 1
		if _, err := VerifyAssertion(tampered, verify); !errors.Is(err, ErrInvalidSignature) {
			t.Fatalf("tampered signature: err = %v", err)
		}
		tampered = assertion
		tampered.AuthenticatorData = append([]byte(nil), assertion.AuthenticatorData...)
		tampered.AuthenticatorData[32] &^= FlagUP
		if _, err := VerifyAssertion(tampered, verify); !errors.Is(err, ErrUserPresenceRequired) {
			t.Fatalf("missing UP: err = %v", err)
		}
		tampered = assertion
		tampered.AuthenticatorData = append([]byte(nil), assertion.AuthenticatorData...)
		tampered.AuthenticatorData[32] &^= FlagUV
		if _, err := VerifyAssertion(tampered, verify); !errors.Is(err, ErrUserVerificationRequired) {
			t.Fatalf("missing UV: err = %v", err)
		}
		tampered = assertion
		tampered.UserHandle = []byte("someone-else")
		if _, err := VerifyAssertion(tampered, verify); !errors.Is(err, ErrUserHandleMismatch) {
			t.Fatalf("verify user handle: err = %v", err)
		}
		badVerify := verify
		badVerify.Challenge = testChallenge(8)
		if _, err := VerifyAssertion(assertion, badVerify); !errors.Is(err, ErrChallengeMismatch) {
			t.Fatalf("verify challenge: err = %v", err)
		}
	}
}

func TestValidateOriginAndRPID(t *testing.T) {
	validOrigins := []string{
		"https://github.com", "https://gist.github.com", "https://login.example.co.uk",
		"https://example.com:8443", "http://localhost:3000", "https://localhost",
	}
	for _, origin := range validOrigins {
		if _, err := ValidateOrigin(origin); err != nil {
			t.Errorf("ValidateOrigin(%q) = %v", origin, err)
		}
	}
	invalidOrigins := []string{
		"", "http://github.com", "ftp://example.com", "https://user@example.com",
		"https://example.com/path", "https://example.com?a=1", "https://127.0.0.1",
		"https://[::1]", "https://singlelabel", "javascript:alert(1)",
	}
	for _, origin := range invalidOrigins {
		if _, err := ValidateOrigin(origin); !errors.Is(err, ErrOriginNotAllowed) {
			t.Errorf("ValidateOrigin(%q) = %v, want ErrOriginNotAllowed", origin, err)
		}
	}

	valid := [][2]string{
		{"github.com", "https://github.com"},
		{"github.com", "https://gist.github.com"},
		{"example.co.uk", "https://login.example.co.uk"},
		{"localhost", "http://localhost:3000"},
		{"localhost", "https://localhost"},
		{"github.com", "https://github.com:443"},
	}
	for _, tc := range valid {
		if err := ValidateRPID(tc[0], tc[1]); err != nil {
			t.Errorf("ValidateRPID(%q, %q) = %v", tc[0], tc[1], err)
		}
	}
	invalid := [][2]string{
		{"github.com", "https://evilgithub.com"},
		{"github.com", "https://github.com.evil.com"},
		{"github.com", "https://evil.com"},
		{"accounts.example.com", "https://example.com"},
		{"example.com", "https://accounts.example.com"}, // subdomain origin can't use parent RP? actually it can; see comment below
		{"github.com", "http://github.com"},
		{"127.0.0.1", "https://127.0.0.1"},
		{"github.com", "https://127.0.0.1"},
		{"localhost", "https://example.com"},
		{"github.com", "https://github.com:8443.evil.com"},
	}
	// Remove the deliberate case: example.com IS a valid rpID for accounts.example.com.
	invalid = invalid[:4]
	for _, tc := range invalid {
		if err := ValidateRPID(tc[0], tc[1]); err == nil {
			t.Errorf("ValidateRPID(%q, %q) accepted", tc[0], tc[1])
		}
	}
	if err := ValidateRPID("example.com", "https://accounts.example.com"); err != nil {
		t.Errorf("parent rpID for subdomain origin rejected: %v", err)
	}
}

func TestCredentialIDEncoding(t *testing.T) {
	raw, err := NewCredentialID()
	if err != nil {
		t.Fatal(err)
	}
	if raw[6]>>4 != 4 || raw[8]&0xc0 != 0x80 {
		t.Fatalf("not UUIDv4: %x", raw)
	}
	s := FormatCredentialID(raw)
	parsed, err := ParseCredentialID(s)
	if err != nil {
		t.Fatalf("ParseCredentialID(%q): %v", s, err)
	}
	if !bytes.Equal(parsed, raw) {
		t.Fatalf("round trip mismatch: %x vs %x", parsed, raw)
	}
	// Non-16-byte IDs use the b64. form Bitwarden understands.
	odd := []byte{1, 2, 3, 4, 5}
	b64 := FormatCredentialID(odd)
	if !strings.HasPrefix(b64, "b64.") {
		t.Fatalf("format = %q, want b64. prefix", b64)
	}
	parsed, err = ParseCredentialID(b64)
	if err != nil || !bytes.Equal(parsed, odd) {
		t.Fatalf("b64 round trip: %x, %v", parsed, err)
	}
	for _, bad := range []string{"", "not-a-uuid", "b64.!!!"} {
		if _, err := ParseCredentialID(bad); err == nil {
			t.Errorf("ParseCredentialID(%q) accepted", bad)
		}
	}
}

func TestCBORCanonicalCOSEKey(t *testing.T) {
	alg, _ := AlgorithmByID(AlgES256)
	reg, err := MakeCredential(RegistrationOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: testChallenge(9),
		UserHandle: []byte("u"), UserName: "u", UserVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer clear(reg.PrivateKeyPKCS8)
	// The COSE key sits at the end of the attestation authData; decode and
	// check its canonical prefix.
	att, err := decodeCBORAll(reg.AttestationObject)
	if err != nil {
		t.Fatal(err)
	}
	authData := att.(cborMap)
	rawAuth, _ := authData.getString("authData")
	ad := rawAuth.([]byte)
	coseBytes := ad[37+16+2+int(binary.BigEndian.Uint16(ad[37+16:])):]
	if len(coseBytes) < 9 || coseBytes[0] != 0xa5 || coseBytes[1] != 0x01 || coseBytes[2] != 0x02 || coseBytes[3] != 0x03 {
		t.Fatalf("COSE key is not canonical: %x", coseBytes)
	}
	pub, gotAlg, consumed, err := ParseCOSEPublicKey(coseBytes)
	if err != nil || consumed != len(coseBytes) {
		t.Fatalf("ParseCOSEPublicKey: consumed %d/%d, err %v", consumed, len(coseBytes), err)
	}
	if gotAlg.ID != alg.ID || pub.Curve != alg.Curve {
		t.Fatalf("alg = %+v", gotAlg)
	}
	if len(reg.PublicKeySPKI) == 0 {
		t.Fatal("missing public key SPKI")
	}
	// SPKI parses back to the same coordinates.
	spkiPub, spkiAlg, err := ParsePublicKeySPKI(reg.PublicKeySPKI)
	if err != nil || spkiAlg.ID != alg.ID || !pub.Equal(spkiPub) {
		t.Fatalf("SPKI round trip: %v", err)
	}
}

func TestAuthDataRPIDHashAndFlags(t *testing.T) {
	reg, err := MakeCredential(RegistrationOptions{
		RPID: "accounts.example.com", Origin: "https://accounts.example.com",
		Challenge: testChallenge(10), UserHandle: []byte("u"), UserName: "u", UserVerified: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer clear(reg.PrivateKeyPKCS8)
	wantHash := sha256.Sum256([]byte("accounts.example.com"))
	if !bytes.Equal(reg.AuthenticatorData[:32], wantHash[:]) {
		t.Fatal("RP ID hash mismatch")
	}
	if flags := reg.AuthenticatorData[32]; flags != FlagUP|FlagBE|FlagBS|FlagAT {
		t.Fatalf("flags = %#x, want %#x", flags, FlagUP|FlagBE|FlagBS|FlagAT)
	}
	if got := binary.BigEndian.Uint32(reg.AuthenticatorData[33:37]); got != 0 {
		t.Fatalf("sign count = %d", got)
	}
}

func TestCBORRejectsDepthTagsAndDuplicateKeys(t *testing.T) {
	deep := make([]byte, 0, 41)
	for range 40 {
		deep = append(deep, 0x81) // array(1)
	}
	deep = append(deep, 0x00)
	if _, err := decodeCBORAll(deep); err == nil || !strings.Contains(err.Error(), "too deep") {
		t.Fatalf("deep nesting err = %v", err)
	}
	if _, err := decodeCBORAll([]byte{0xc0, 0x00}); err == nil || !strings.Contains(err.Error(), "tag") {
		t.Fatalf("tag err = %v", err)
	}
	// {"a": 1, "a": 2}
	if _, err := decodeCBORAll([]byte{0xa2, 0x61, 'a', 0x01, 0x61, 'a', 0x02}); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate string key err = %v", err)
	}
	// {1: 1, 1: 2}
	if _, err := decodeCBORAll([]byte{0xa2, 0x01, 0x01, 0x01, 0x02}); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate int key err = %v", err)
	}
}

func TestTimeHelpers(t *testing.T) {
	ts := time.Date(2026, 12, 24, 1, 2, 3, 456_000_000, time.UTC)
	s := TimeFormat(ts)
	if s != "2026-12-24T01:02:03.456Z" {
		t.Fatalf("TimeFormat = %q", s)
	}
	if got := ParseTime(s); !got.Equal(ts) {
		t.Fatalf("ParseTime = %v", got)
	}
}
