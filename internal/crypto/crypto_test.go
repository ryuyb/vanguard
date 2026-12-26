package crypto

import (
	"errors"
	"testing"
	"time"
)

// The test vector is from Vaultwarden's own seeder
// (src/api/test_seeder.rs, sdk-internal's v1-pbkdf2-min-iterations user):
// the same email, password and iterations must give the same master
// password hash and unwrap the same user key.
func TestMasterKeyVector(t *testing.T) {
	const (
		email      = "v1-pbkdf2-min-iterations@test.bitwarden.com"
		password   = "password-v1-pbkdf2-min-iterations"
		wantHash   = "4HcwTg4bQKEbuINCJGMqrij1yipl63Ugu/RazH2y7Qw="
		wrappedKey = "2.tl+DrZdn+fVyBVu+0c/Gvg==|9ivOLNtKbvirNaUnkGsEtysp9de53ibTSu88HLkDOGLig3t8nhvK5JIqxSY1/ukcr2Y/Ly9OJ12tXUGjIlJ/PtIEIdYj3gZDwhAflPUwtW8=|FD5WuIvviib3yWYcI3slmqBSqMf38Z0CMwttPG1w5DY="
		wantKey    = "49LghK4AVIybWSZFikb4nAn/BofxxBIoXv83EJWOP4taVMbR5XCfrbF2m/eUmfZdeFW7VybPYSGT/bmv5eeMBg=="
	)
	kdf := KDFParams{Type: KDFPBKDF2, Iterations: 5000}
	mk, err := DeriveMasterKey(password, email, kdf)
	if err != nil {
		t.Fatal(err)
	}
	if got := MasterPasswordHash(mk, password); got != wantHash {
		t.Fatalf("master password hash = %q, want %q", got, wantHash)
	}
	enc, mac := StretchMasterKey(mk)
	userKey, err := DecryptBytes(wrappedKey, enc, mac)
	if err != nil {
		t.Fatalf("unwrap user key: %v", err)
	}
	if b64(userKey) != wantKey {
		t.Fatalf("user key = %q, want %q", b64(userKey), wantKey)
	}
	// The email's case and spaces do not change the salt.
	mk2, err := DeriveMasterKey(password, "  "+uppercase(email)+" ", kdf)
	if err != nil || !ConstTimeEqual(mk, mk2) {
		t.Errorf("the salt did not normalize the email")
	}
}

func uppercase(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'a' && b[i] <= 'z' {
			b[i] -= 'a' - 'A'
		}
	}
	return string(b)
}

// A type 2 EncString round-trips, and tampering with its ciphertext or MAC
// is refused.
func TestEncStringRoundTrip(t *testing.T) {
	encKey := make([]byte, 32)
	macKey := make([]byte, 32)
	for i := range encKey {
		encKey[i] = byte(i)
		macKey[i] = byte(i + 32)
	}
	for _, plain := range []string{"", "hello", "密码 with unicode", "a line\nand another"} {
		s, err := EncryptString(plain, encKey, macKey)
		if err != nil {
			t.Fatalf("encrypt %q: %v", plain, err)
		}
		if got, err := DecryptString(s, encKey, macKey); err != nil || got != plain {
			t.Errorf("roundtrip %q = %q, %v", plain, got, err)
		}
		// Flip a byte of the ciphertext: the MAC fails.
		bad := []byte(s)
		bad[len(bad)-30] ^= 1
		if _, err := DecryptString(string(bad), encKey, macKey); err == nil {
			t.Errorf("tampered %q decrypted", plain)
		}
		// The wrong MAC key fails.
		if _, err := DecryptString(s, encKey, make([]byte, 32)); err == nil {
			t.Errorf("wrong mac key decrypted %q", plain)
		}
	}
}

// A type 0 EncString (the older format) decrypts without a MAC, which is
// what an old cipher in the vault may hold.
func TestEncStringType0(t *testing.T) {
	encKey := make([]byte, 32)
	macKey := make([]byte, 32)
	s, err := EncryptString("legacy", encKey, macKey)
	if err != nil {
		t.Fatal(err)
	}
	// Rewrite it as type 0: drop the MAC.
	parts := splitEnc(s)
	typ0 := "0." + parts[0] + "|" + parts[1]
	got, err := DecryptString(typ0, encKey, macKey)
	if err != nil || got != "legacy" {
		t.Fatalf("type 0 = %q, %v", got, err)
	}
}

func splitEnc(s string) [2]string {
	// "2.iv|ct|mac" -> iv, ct
	rest := s[2:]
	var out [2]string
	i, j := -1, -1
	for k := range len(rest) {
		if rest[k] == '|' {
			if i < 0 {
				i = k
			} else {
				j = k
			}
		}
	}
	out[0], out[1] = rest[:i], rest[i+1:j]
	return out
}

// NewAccountKeys makes an RSA key pair the server accepts: the private key
// is wrapped by the user key and the public key is base64 SPKI.
func TestNewAccountKeys(t *testing.T) {
	userKey, err := NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	encPriv, pub, err := NewAccountKeys(userKey)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := unb64(pub); err != nil {
		t.Fatalf("public key not base64: %v", err)
	}
	privDER, err := DecryptBytes(encPriv, userKey[:32], userKey[32:])
	if err != nil {
		t.Fatalf("private key does not unwrap: %v", err)
	}
	priv, err := ParsePrivateKey(privDER)
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}
	orgKey, err := NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	for _, encType := range []int{EncTypeRSA2048OAEP256, EncTypeRSA2048OAEP1} {
		wrapped, err := EncryptRSA(orgKey, &priv.PublicKey, encType)
		if err != nil {
			t.Fatalf("EncryptRSA(type=%d): %v", encType, err)
		}
		got, err := DecryptRSA(wrapped, priv)
		if err != nil {
			t.Fatalf("DecryptRSA(type=%d): %v", encType, err)
		}
		if !ConstTimeEqual(got, orgKey) {
			t.Fatalf("DecryptRSA(type=%d) mismatch", encType)
		}
	}
	if _, err := DecryptRSA("2.abc|def|ghi", priv); err == nil {
		t.Fatalf("DecryptRSA accepted symmetric type 2")
	}
}

// The TOTP code is RFC 6238 with SHA-1 and six digits: the RFC's test
// secret at a known time gives the expected code.
func TestTOTP(t *testing.T) {
	const secret = "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" // "12345678901234567890" in base32
	// RFC 6238 appendix B, T = 59s: 8 digits 94287082 -> 6 digits 287082.
	got, ok := TOTPAt(secret, time.Unix(59, 0))
	if !ok {
		t.Fatal("TOTPAt failed")
	}
	if got != "287 082" {
		t.Errorf("code at T=59 = %q, want %q", got, "287 082")
	}
	// A secret that is not base32 falls back to the placeholder shape.
	if code := TOTPCode("JBSWY3DPEHPK3PXP", time.Unix(0, 0)); len(code) != 7 || code[3] != ' ' {
		t.Errorf("placeholder code = %q", code)
	}
}

// JWTSubject reads the account ID out of an access token's payload.
func TestJWTSubject(t *testing.T) {
	// header {"alg":"HS256"}, payload {"sub":"abc-123","name":"N"}
	tok := "eyJhbGciOiJIUzI1NiJ9." +
		"eyJzdWIiOiJhYmMtMTIzIiwibmFtZSI6Ik4ifQ" +
		".sig"
	if got := JWTSubject(tok); got != "abc-123" {
		t.Errorf("JWTSubject = %q", got)
	}
	if got := JWTSubject("not-a-jwt"); got != "" {
		t.Errorf("JWTSubject(bad) = %q", got)
	}
}

func TestEncryptDecryptFileBytes(t *testing.T) {
	encKey := make([]byte, 32)
	macKey := make([]byte, 32)
	for i := range encKey {
		encKey[i] = byte(i + 5)
		macKey[i] = byte(i + 55)
	}
	samples := [][]byte{
		{},
		[]byte("short"),
		[]byte("exact-16-bytes!!"),
		make([]byte, 4099),
	}
	for i := range samples[3] {
		samples[3][i] = byte(i * 31)
	}
	for _, plain := range samples {
		blob, err := EncryptFileBytes(plain, encKey, macKey)
		if err != nil {
			t.Fatalf("EncryptFileBytes(len=%d): %v", len(plain), err)
		}
		if blob[0] != encTypeAesCbc256Hmac256 {
			t.Fatalf("blob[0] = %d, want 2", blob[0])
		}
		got, err := DecryptFileBytes(blob, encKey, macKey)
		if err != nil {
			t.Fatalf("DecryptFileBytes(len=%d): %v", len(plain), err)
		}
		if !ConstTimeEqual(got, plain) {
			t.Fatalf("round-trip mismatch for len=%d", len(plain))
		}
		// Flipping a ciphertext byte fails MAC verification.
		tampered := append([]byte(nil), blob...)
		tampered[len(tampered)-1] ^= 0xFF
		if _, err := DecryptFileBytes(tampered, encKey, macKey); err == nil {
			t.Fatalf("tampered blob (len=%d) unexpectedly decrypted", len(plain))
		}
		// Legacy type 0 (strip MAC bytes [17:49]) also decrypts cleanly.
		legacy := make([]byte, 0, len(blob)-32)
		legacy = append(legacy, encTypeAesCbc256)
		legacy = append(legacy, blob[1:17]...)
		legacy = append(legacy, blob[49:]...)
		gotLegacy, err := DecryptFileBytes(legacy, encKey, nil)
		if err != nil || !ConstTimeEqual(gotLegacy, plain) {
			t.Fatalf("legacy type 0 decrypt (len=%d) failed: %v", len(plain), err)
		}
	}
}

func TestV2COSEDetectionAndErrors(t *testing.T) {
	if !IsCOSEEncString("7.dGVzdA==") || !IsCOSEEncString("  7.dGVzdA==  ") {
		t.Fatal("IsCOSEEncString rejected valid type 7 string")
	}
	for _, s := range []string{"", "7.", "7.   ", "2.a|b|c", "0.a|b"} {
		if IsCOSEEncString(s) {
			t.Fatalf("IsCOSEEncString(%q) = true, want false", s)
		}
	}
	if IsCOSEEncodedKey(nil) || IsCOSEEncodedKey(make([]byte, 64)) {
		t.Fatal("IsCOSEEncodedKey flagged V1 64-byte or nil key")
	}
	if !IsCOSEEncodedKey(make([]byte, 65)) || !IsCOSEEncodedKey(make([]byte, 96)) {
		t.Fatal("IsCOSEEncodedKey missed padded COSE key (> 64 bytes)")
	}

	encKey := make([]byte, 32)
	macKey := make([]byte, 32)
	if _, err := DecryptBytes("7.dGVzdA==", encKey, macKey); !errors.Is(err, ErrUnsupportedV2Encryption) {
		t.Fatalf("DecryptBytes(7.) error = %v, want ErrUnsupportedV2Encryption", err)
	}
	if _, err := DecryptFileBytes([]byte{7, 0x01, 0x02, 0x03}, encKey, macKey); !errors.Is(err, ErrUnsupportedV2Encryption) {
		t.Fatalf("DecryptFileBytes(7) error = %v, want ErrUnsupportedV2Encryption", err)
	}

	// UnwrapUserKey now supports V2 padded COSE user keys (>64 bytes) wrapped
	// under Type 2, while Type 7 wrapped user keys still return ErrUnsupportedV2Encryption.
	kdf := KDFParams{Type: KDFPBKDF2, Iterations: 1000}
	v2Key, err := NewXAes256GCMKey()
	if err != nil {
		t.Fatal(err)
	}
	v2Encoded, err := v2Key.ToEncoded()
	if err != nil {
		t.Fatal(err)
	}
	wrappedCOSE, _, _, err := WrapUserKey("correct-horse", "v2@example.com", kdf, v2Encoded)
	if err != nil {
		t.Fatalf("WrapUserKey(V2 COSE): %v", err)
	}
	gotV2, gotMK, err := UnwrapUserKey("correct-horse", "v2@example.com", kdf, wrappedCOSE)
	if err != nil {
		t.Fatalf("UnwrapUserKey(V2 COSE): %v", err)
	}
	defer clear(gotV2)
	defer clear(gotMK)
	if !ConstTimeEqual(gotV2, v2Encoded) {
		t.Fatal("UnwrapUserKey(V2 COSE) returned mismatched key bytes")
	}
	if _, _, err := UnwrapUserKey("correct-horse", "v2@example.com", kdf, "7.dGVzdA=="); !errors.Is(err, ErrUnsupportedV2Encryption) {
		t.Fatalf("UnwrapUserKey(7.) error = %v, want ErrUnsupportedV2Encryption", err)
	}

	// Local envelopes (PIN, generator history, device trust, account keys) all
	// work transparently with V2 padded COSE user keys.
	pinEnv, err := SealUserKeyWithPIN([]byte("1234"), v2Encoded, []byte("aad"), PINKDFParams{Algorithm: "argon2id", Time: 1, MemoryKiB: 1024, Threads: 1})
	if err != nil {
		t.Fatalf("SealUserKeyWithPIN(V2): %v", err)
	}
	gotPinUK, err := OpenUserKeyWithPIN([]byte("1234"), pinEnv, []byte("aad"))
	if err != nil || !ConstTimeEqual(gotPinUK, v2Encoded) {
		t.Fatalf("OpenUserKeyWithPIN(V2) failed: %v", err)
	}
	encPIN, err := EncryptPINWithUserKey([]byte("9876"), v2Encoded)
	if err != nil || !IsCOSEEncString(encPIN) {
		t.Fatalf("EncryptPINWithUserKey(V2) = (%q, %v)", encPIN, err)
	}
	decPIN, err := DecryptPINWithUserKey(encPIN, v2Encoded)
	if err != nil || string(decPIN) != "9876" {
		t.Fatalf("DecryptPINWithUserKey(V2) = (%q, %v)", decPIN, err)
	}
	histEnv, err := SealGeneratorHistory(v2Encoded, "acc", "uid", "https://vault.example", []byte(`[]`), time.Now())
	if err != nil {
		t.Fatalf("SealGeneratorHistory(V2): %v", err)
	}
	if gotHist, err := OpenGeneratorHistory(v2Encoded, histEnv, "acc", "uid", "https://vault.example"); err != nil || string(gotHist) != "[]" {
		t.Fatalf("OpenGeneratorHistory(V2) = (%q, %v)", gotHist, err)
	}
	dtEnv, err := SealDeviceTrust(v2Encoded, "acc", "https://vault.example", "v2@example.com", "dev-1", []byte("trust"))
	if err != nil {
		t.Fatalf("SealDeviceTrust(V2): %v", err)
	}
	if gotDT, err := OpenDeviceTrust(v2Encoded, dtEnv, "acc", "https://vault.example", "v2@example.com", "dev-1"); err != nil || string(gotDT) != "trust" {
		t.Fatalf("OpenDeviceTrust(V2) = (%q, %v)", gotDT, err)
	}
	encPriv, pubSPKI, err := NewAccountKeys(v2Encoded)
	if err != nil || !IsCOSEEncString(encPriv) || pubSPKI == "" {
		t.Fatalf("NewAccountKeys(V2) = (%q, %q, %v)", encPriv, pubSPKI, err)
	}
}
