package crypto

import (
	"crypto/aes"
	cipherpkg "crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"strings"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/hkdf"
	"golang.org/x/crypto/pbkdf2"
)

// Bitwarden's key derivation: the master key comes from the master password
// and the email address with PBKDF2-SHA256 or Argon2id, the master password
// hash (what the server checks) is one more PBKDF2 round over it, and the
// stretched key (HKDF-SHA256, "enc" and "mac") wraps the user key.
//
// See https://bitwarden.com/help/what-encryption-is-used/

const (
	KDFPBKDF2   = 0
	KDFArgon2id = 1
)

// KDFParams is how the server says a master key is derived.
type KDFParams struct {
	Type        int
	Iterations  int
	Memory      int
	Parallelism int
}

// DeriveMasterKey turns the master password into the 32-byte master key.
// The salt is the email address, trimmed and lowered.
func DeriveMasterKey(password, email string, k KDFParams) ([]byte, error) {
	salt := []byte(strings.ToLower(strings.TrimSpace(email)))
	switch k.Type {
	case KDFPBKDF2:
		if k.Iterations <= 0 {
			return nil, errors.New("invalid PBKDF2 iterations")
		}
		return pbkdf2.Key([]byte(password), salt, k.Iterations, 32, sha256.New), nil
	case KDFArgon2id:
		if k.Iterations <= 0 || k.Memory <= 0 || k.Parallelism <= 0 {
			return nil, errors.New("invalid Argon2 parameters")
		}
		// The parameters are validated positive above and are the account's
		// own KDF settings (Bitwarden's range fits these widths).
		//nolint:gosec // G115: validated positive, bounded by the Bitwarden KDF range
		return argon2.IDKey([]byte(password), salt, uint32(k.Iterations), uint32(k.Memory)*1024, uint8(k.Parallelism), 32), nil
	}
	return nil, fmt.Errorf("unsupported KDF type %d", k.Type)
}

// MasterPasswordHash is the value the client sends to the server to log in:
// base64(PBKDF2-SHA256(masterKey, password, 1)).
func MasterPasswordHash(masterKey []byte, password string) string {
	sum := pbkdf2.Key(masterKey, []byte(password), 1, 32, sha256.New)
	return base64.StdEncoding.EncodeToString(sum)
}

// StretchMasterKey derives the 32-byte encrypt key and 32-byte MAC key from
// the master key with HKDF-SHA256.
func StretchMasterKey(masterKey []byte) (encKey, macKey []byte) {
	expand := func(info string) []byte {
		out := make([]byte, 32)
		if _, err := io.ReadFull(hkdf.Expand(sha256.New, masterKey, []byte(info)), out); err != nil {
			panic("hkdf: " + err.Error())
		}
		return out
	}
	return expand("enc"), expand("mac")
}

// EncString: Bitwarden's encrypted string. Type 0 is AES-256-CBC over the
// IV and ciphertext ("0.<iv>|<ct>"), type 2 adds an HMAC-SHA256 over both
// ("2.<iv>|<ct>|<mac>"). New values are written as type 2.
const (
	encTypeAesCbc256        = 0
	encTypeAesCbc256Hmac256 = 2
	// EncTypeRSA2048OAEP256 is Bitwarden's RSA-2048 OAEP-SHA256 EncString type (3).
	EncTypeRSA2048OAEP256 = 3
	// EncTypeRSA2048OAEP1 is Bitwarden's RSA-2048 OAEP-SHA1 EncString type (4).
	EncTypeRSA2048OAEP1 = 4
	// encTypeCoseEncrypt0 is Bitwarden's V2 COSE_Encrypt0 EncString type (7).
	encTypeCoseEncrypt0 = 7
)

// ErrUnsupportedV2Encryption reports an EncString or key wrapped with
// Bitwarden's V2 COSE encryption (EncString type 7 or a COSE-encoded user key),
// which this version cannot decrypt yet.
var ErrUnsupportedV2Encryption = errors.New("unsupported v2 encryption (COSE)")

// IsCOSEEncString reports whether s is a Bitwarden EncString type 7
// (COSE_Encrypt0) string.
func IsCOSEEncString(s string) bool {
	typ, rest, ok := strings.Cut(strings.TrimSpace(s), ".")
	return ok && typ == "7" && strings.TrimSpace(rest) != ""
}

// IsCOSEEncodedKey reports whether raw decrypted key bytes use Bitwarden's
// padded COSE_Key representation (> 64 bytes), as produced by V2 accounts
// inside a type 2 MasterKeyEncryptedUserKey.
func IsCOSEEncodedKey(raw []byte) bool {
	return len(raw) > 64
}

func b64(data []byte) string { return base64.StdEncoding.EncodeToString(data) }

func unb64(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }

// EncryptBytes encrypts plaintext as a type 2 EncString with the 32-byte
// encrypt key and 32-byte MAC key.
func EncryptBytes(plain []byte, encKey, macKey []byte) (string, error) {
	if len(encKey) != 32 || len(macKey) != 32 {
		return "", errors.New("encrypt keys must be 32 bytes")
	}
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	block, err := aes.NewCipher(encKey)
	if err != nil {
		return "", err
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	padded := make([]byte, len(plain)+pad)
	copy(padded, plain)
	for i := len(plain); i < len(padded); i++ {
		padded[i] = byte(pad)
	}
	ct := make([]byte, len(padded))
	cipherpkg.NewCBCEncrypter(block, iv).CryptBlocks(ct, padded)

	mac := hmac.New(sha256.New, macKey)
	mac.Write(iv)
	mac.Write(ct)
	return "2." + b64(iv) + "|" + b64(ct) + "|" + b64(mac.Sum(nil)), nil
}

// DecryptBytes decrypts a type 0 or type 2 EncString, checking the MAC of
// type 2 and the padding of the plaintext.
func DecryptBytes(s string, encKey, macKey []byte) ([]byte, error) {
	before, after, ok := strings.Cut(s, ".")
	if !ok {
		return nil, errors.New("not an EncString")
	}
	typ := before
	if typ == "7" && strings.TrimSpace(after) != "" {
		return nil, ErrUnsupportedV2Encryption
	}
	parts := strings.Split(after, "|")
	if len(parts) < 2 {
		return nil, errors.New("missing ciphertext")
	}
	iv, err := unb64(parts[0])
	if err != nil || len(iv) != aes.BlockSize {
		return nil, errors.New("invalid IV")
	}
	ct, err := unb64(parts[1])
	if err != nil || len(ct) == 0 || len(ct)%aes.BlockSize != 0 {
		return nil, errors.New("invalid ciphertext")
	}
	if len(encKey) != 32 {
		return nil, errors.New("missing key")
	}
	switch typ {
	case "0":
	case "2":
		if len(parts) < 3 {
			return nil, errors.New("missing MAC")
		}
		mac, err := unb64(parts[2])
		if err != nil || len(macKey) != 32 {
			return nil, errors.New("invalid MAC")
		}
		h := hmac.New(sha256.New, macKey)
		h.Write(iv)
		h.Write(ct)
		if !hmac.Equal(h.Sum(nil), mac) {
			return nil, errors.New("MAC mismatch")
		}
	default:
		return nil, fmt.Errorf("unsupported encryption type %q", typ)
	}
	block, err := aes.NewCipher(encKey)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(ct))
	cipherpkg.NewCBCDecrypter(block, iv).CryptBlocks(plain, ct)
	pad := int(plain[len(plain)-1])
	if pad < 1 || pad > aes.BlockSize || pad > len(plain) {
		return nil, errors.New("invalid padding")
	}
	for _, b := range plain[len(plain)-pad:] {
		if int(b) != pad {
			return nil, errors.New("invalid padding")
		}
	}
	return plain[:len(plain)-pad], nil
}

func EncryptString(plain string, encKey, macKey []byte) (string, error) {
	return EncryptBytes([]byte(plain), encKey, macKey)
}

func DecryptString(s string, encKey, macKey []byte) (string, error) {
	b, err := DecryptBytes(s, encKey, macKey)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// EncryptFileBytes encrypts binary attachment content in Bitwarden's
// EncArrayBuffer format (type 2):
//
//	[0x02] || IV (16 bytes) || MAC (32 bytes) || AES-256-CBC PKCS#7 ciphertext
//
// where MAC = HMAC-SHA256(macKey, IV || ciphertext).
func EncryptFileBytes(plain, encKey, macKey []byte) ([]byte, error) {
	if len(encKey) != 32 || len(macKey) != 32 {
		return nil, errors.New("encrypt keys must be 32 bytes")
	}
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(iv); err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(encKey)
	if err != nil {
		return nil, err
	}
	pad := aes.BlockSize - len(plain)%aes.BlockSize
	padded := make([]byte, len(plain)+pad)
	copy(padded, plain)
	for i := len(plain); i < len(padded); i++ {
		padded[i] = byte(pad)
	}
	ct := make([]byte, len(padded))
	cipherpkg.NewCBCEncrypter(block, iv).CryptBlocks(ct, padded)
	clear(padded)

	mac := hmac.New(sha256.New, macKey)
	mac.Write(iv)
	mac.Write(ct)
	sum := mac.Sum(nil)

	out := make([]byte, 0, 1+len(iv)+len(sum)+len(ct))
	out = append(out, encTypeAesCbc256Hmac256)
	out = append(out, iv...)
	out = append(out, sum...)
	out = append(out, ct...)
	return out, nil
}

// DecryptFileBytes decrypts a Bitwarden EncArrayBuffer attachment blob.
// Supports type 2 (AES-256-CBC + HMAC-SHA256) and legacy type 0 (AES-256-CBC).
func DecryptFileBytes(blob, encKey, macKey []byte) ([]byte, error) {
	if len(blob) > 0 && blob[0] == encTypeCoseEncrypt0 {
		return nil, ErrUnsupportedV2Encryption
	}
	if len(blob) < 1+aes.BlockSize {
		return nil, errors.New("attachment blob too short")
	}
	if len(encKey) != 32 {
		return nil, errors.New("missing key")
	}
	encType := blob[0]
	var iv, ct []byte
	switch encType {
	case encTypeAesCbc256:
		iv = blob[1 : 1+aes.BlockSize]
		ct = blob[1+aes.BlockSize:]
	case encTypeAesCbc256Hmac256:
		const macStart = 1 + aes.BlockSize
		const ctStart = macStart + sha256.Size
		if len(blob) < ctStart+aes.BlockSize {
			return nil, errors.New("attachment blob too short for MAC")
		}
		if len(macKey) != 32 {
			return nil, errors.New("invalid MAC key")
		}
		iv = blob[1:macStart]
		wantMAC := blob[macStart:ctStart]
		ct = blob[ctStart:]
		h := hmac.New(sha256.New, macKey)
		h.Write(iv)
		h.Write(ct)
		if !hmac.Equal(h.Sum(nil), wantMAC) {
			return nil, errors.New("attachment MAC mismatch")
		}
	case encTypeCoseEncrypt0:
		return nil, ErrUnsupportedV2Encryption
	default:
		return nil, fmt.Errorf("unsupported attachment encryption type %d", encType)
	}
	if len(ct) == 0 || len(ct)%aes.BlockSize != 0 {
		return nil, errors.New("invalid attachment ciphertext length")
	}
	block, err := aes.NewCipher(encKey)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(ct))
	cipherpkg.NewCBCDecrypter(block, iv).CryptBlocks(plain, ct)
	pad := int(plain[len(plain)-1])
	if pad < 1 || pad > aes.BlockSize || pad > len(plain) {
		return nil, errors.New("invalid attachment padding")
	}
	for _, b := range plain[len(plain)-pad:] {
		if int(b) != pad {
			return nil, errors.New("invalid attachment padding")
		}
	}
	return plain[:len(plain)-pad], nil
}

// NewUserKey makes the 64-byte user key: 32 bytes to encrypt with and 32 to
// compute the MAC with.
func NewUserKey() ([]byte, error) {
	key := make([]byte, 64)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	return key, nil
}

// NewAccountKeys makes the RSA-2048 key pair a new account registers with:
// the private key (PKCS#8) encrypted by the user key, and the public key in
// SPKI DER, base64 encoded.
func NewAccountKeys(userKey []byte) (encryptedPrivateKey, publicKey string, err error) {
	uk, err := ValidateEncodedUserKey(userKey)
	if err != nil {
		return "", "", errors.New("invalid user key")
	}
	defer uk.Clear()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return "", "", err
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return "", "", err
	}
	defer clear(pkcs8)
	encryptedPrivateKey, err = uk.WrapPrivateKey(pkcs8)
	if err != nil {
		return "", "", err
	}
	spki, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return "", "", err
	}
	return encryptedPrivateKey, b64(spki), nil
}

// ParsePrivateKey parses a PKCS#8 (or legacy PKCS#1) DER-encoded RSA private key.
func ParsePrivateKey(der []byte) (*rsa.PrivateKey, error) {
	if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		if rsaKey, ok := key.(*rsa.PrivateKey); ok {
			return rsaKey, nil
		}
		return nil, errors.New("private key is not RSA")
	}
	if rsaKey, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return rsaKey, nil
	}
	return nil, errors.New("invalid RSA private key")
}

// EncryptRSA encrypts plain with an RSA public key as a Bitwarden type 3
// (OAEP-SHA256) or type 4 (OAEP-SHA1) EncString.
func EncryptRSA(plain []byte, pub *rsa.PublicKey, encType int) (string, error) {
	if pub == nil {
		return "", errors.New("missing RSA public key")
	}
	var h hash.Hash
	var prefix string
	switch encType {
	case EncTypeRSA2048OAEP256:
		h = sha256.New()
		prefix = "3."
	case EncTypeRSA2048OAEP1:
		//nolint:gosec // G401: Bitwarden EncString type 4 specifies RSA-OAEP-SHA1.
		h = sha1.New()
		prefix = "4."
	default:
		return "", fmt.Errorf("unsupported RSA encryption type %d", encType)
	}
	ct, err := rsa.EncryptOAEP(h, rand.Reader, pub, plain, nil)
	if err != nil {
		return "", err
	}
	return prefix + b64(ct), nil
}

// DecryptRSA decrypts a Bitwarden RSA-OAEP EncString (type 3 SHA-256 or
// type 4 SHA-1), used to unwrap organization symmetric keys.
func DecryptRSA(s string, priv *rsa.PrivateKey) ([]byte, error) {
	if priv == nil {
		return nil, errors.New("missing RSA private key")
	}
	typ, rest, ok := strings.Cut(s, ".")
	if !ok {
		return nil, errors.New("not an EncString")
	}
	var h hash.Hash
	switch typ {
	case "3":
		h = sha256.New()
	case "4":
		//nolint:gosec // G401: Bitwarden EncString type 4 specifies RSA-OAEP-SHA1.
		h = sha1.New()
	default:
		return nil, fmt.Errorf("unsupported RSA encryption type %q", typ)
	}
	if strings.Contains(rest, "|") {
		return nil, errors.New("unexpected RSA EncString format")
	}
	ct, err := unb64(rest)
	if err != nil || len(ct) == 0 {
		return nil, errors.New("invalid RSA ciphertext")
	}
	return rsa.DecryptOAEP(h, rand.Reader, priv, ct, nil)
}

// RandomID makes a random UUIDv4 for the device identifier.
func RandomID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// ConstTimeEqual compares two byte strings in constant time.
func ConstTimeEqual(a, b []byte) bool { return subtle.ConstantTimeCompare(a, b) == 1 }

// JWTSubject reads the `sub` claim of a JWT without checking its signature:
// the token comes from the server we just spoke to, and the claim is only
// the account's ID for the encryptedFor field.
func JWTSubject(token string) string {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return ""
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return ""
	}
	var claims struct {
		Sub   string `json:"sub"`
		Name  string `json:"name"`
		Email string `json:"email"`
	}
	if json.Unmarshal(payload, &claims) != nil {
		return ""
	}
	return claims.Sub
}

// hashFn makes the signature of a hash constructor explicit in helpers.
type hashFn = func() hash.Hash

var _ hashFn = sha256.New
