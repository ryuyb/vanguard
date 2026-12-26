package crypto

import (
	"crypto/aes"
	cipherpkg "crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"strings"

	"golang.org/x/crypto/hkdf"
)

const (
	// FingerprintMinimumEntropyBits matches Bitwarden's 64-bit floor, which
	// maps to 5 words from the 7,776-word EFF large word list.
	FingerprintMinimumEntropyBits = 64

	// AccessCodeLength matches Bitwarden's 25-character alphanumeric
	// auth-request access code (~149 bits of entropy).
	AccessCodeLength = 25

	// MinimumAuthRequestRSABits refuses weak RSA public keys in auth requests.
	MinimumAuthRequestRSABits = 2048

	deviceTrustEnvelopeVersion = 1
	deviceTrustHKDFInfo        = "vanguard/device-trust/v1"
)

const accessCodeAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

// FingerprintPhrase derives Bitwarden's deterministic 5-word verification
// phrase from the account identifier (lowercased email) and SPKI DER RSA
// public key bytes:
//
//	keyFingerprint  = SHA-256(spkiDER)
//	userFingerprint = HKDF-Expand(SHA-256, prk=keyFingerprint, info=email, 32)
//	words           = hashPhrase(userFingerprint, 64 bits, EFF large wordlist)
//
// The matching phrase is strictly for human visual comparison across devices
// and is never used as a sole authentication credential.
func FingerprintPhrase(identifier string, spkiDER []byte) ([]string, error) {
	ident := strings.ToLower(strings.TrimSpace(identifier))
	if ident == "" {
		return nil, errors.New("fingerprint identifier is required")
	}
	if len(spkiDER) == 0 {
		return nil, errors.New("fingerprint public key is required")
	}
	words, err := generatorWords()
	if err != nil {
		return nil, err
	}
	keyFP := sha256.Sum256(spkiDER)
	userFP := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.Expand(sha256.New, keyFP[:], []byte(ident)), userFP); err != nil {
		return nil, err
	}
	defer clear(userFP)
	return hashPhrase(userFP, words, FingerprintMinimumEntropyBits), nil
}

// FormatFingerprintPhrase joins fingerprint words with hyphens as Bitwarden
// displays them.
func FormatFingerprintPhrase(words []string) string {
	return strings.Join(words, "-")
}

// hashPhrase maps hash bytes into words from the EFF large word list using
// big-endian unsigned division by len(words), matching Bitwarden's jslib.
func hashPhrase(hashBytes []byte, words []string, minEntropy int) []string {
	entropyPerWord := math.Log2(float64(len(words)))
	numWords := max(int(math.Ceil(float64(minEntropy)/entropyPerWord)), 1)
	n := new(big.Int).SetBytes(hashBytes)
	base := big.NewInt(int64(len(words)))
	rem := new(big.Int)
	out := make([]string, 0, numWords)
	for range numWords {
		n.QuoRem(n, base, rem)
		out = append(out, words[rem.Int64()])
	}
	return out
}

// GenerateEphemeralRSAKey creates a fresh 2048-bit RSA key pair for a single
// Login-with-Device auth request and returns the private key, the raw SPKI DER
// public key bytes, and the base64-encoded SPKI string sent on the wire.
func GenerateEphemeralRSAKey() (priv *rsa.PrivateKey, spkiDER []byte, spkiB64 string, err error) {
	priv, err = rsa.GenerateKey(rand.Reader, MinimumAuthRequestRSABits)
	if err != nil {
		return nil, nil, "", err
	}
	spkiDER, err = x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		ZeroRSAPrivateKey(priv)
		return nil, nil, "", err
	}
	return priv, spkiDER, base64.StdEncoding.EncodeToString(spkiDER), nil
}

// ParsePublicKeySPKI decodes a base64 SPKI DER RSA public key and rejects
// non-RSA or weak (<2048-bit) keys.
func ParsePublicKeySPKI(spkiB64 string) (*rsa.PublicKey, []byte, error) {
	trimmed := strings.TrimSpace(spkiB64)
	if trimmed == "" {
		return nil, nil, errors.New("missing RSA public key")
	}
	der, err := base64.StdEncoding.DecodeString(trimmed)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid base64 public key: %w", err)
	}
	pubAny, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return nil, nil, fmt.Errorf("invalid SPKI public key: %w", err)
	}
	pub, ok := pubAny.(*rsa.PublicKey)
	if !ok || pub == nil {
		return nil, nil, errors.New("public key is not RSA")
	}
	if pub.N.BitLen() < MinimumAuthRequestRSABits {
		return nil, nil, fmt.Errorf("RSA public key too short (%d bits)", pub.N.BitLen())
	}
	return pub, der, nil
}

// ZeroRSAPrivateKey scrubs sensitive big-integer words in an ephemeral RSA
// private key once an auth request finishes, cancels, denies, or expires.
func ZeroRSAPrivateKey(priv *rsa.PrivateKey) {
	if priv == nil {
		return
	}
	zeroBigInt(priv.D)
	for _, p := range priv.Primes {
		zeroBigInt(p)
	}
	zeroBigInt(priv.Precomputed.Dp)
	zeroBigInt(priv.Precomputed.Dq)
	zeroBigInt(priv.Precomputed.Qinv)
}

func zeroBigInt(n *big.Int) {
	if n == nil {
		return
	}
	clear(n.Bits())
	n.SetInt64(0)
}

// GenerateAccessCode returns a cryptographically random 25-character
// alphanumeric access code for an auth request.
func GenerateAccessCode() (string, error) {
	maxIdx := big.NewInt(int64(len(accessCodeAlphabet)))
	out := make([]byte, AccessCodeLength)
	for i := range out {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			clear(out)
			return "", err
		}
		out[i] = accessCodeAlphabet[n.Int64()]
	}
	return string(out), nil
}

// DeviceTrustEnvelope stores per-account local trusted-device material on disk
// (0600), encrypted with AES-256-GCM under an HKDF key derived from the
// account's user key and bound to account/server/email/device via AAD.
type DeviceTrustEnvelope struct {
	Version    int    `json:"version"`
	AccountID  string `json:"accountId"`
	Server     string `json:"server"`
	Email      string `json:"email"`
	DeviceID   string `json:"deviceId"`
	Nonce      []byte `json:"nonce"`
	Ciphertext []byte `json:"ciphertext"`
}

func deviceTrustAAD(version int, accountID, server, email, deviceID string) []byte {
	b, _ := json.Marshal([]any{
		version,
		strings.TrimSpace(accountID),
		strings.ToLower(strings.TrimRight(strings.TrimSpace(server), "/")),
		strings.ToLower(strings.TrimSpace(email)),
		strings.TrimSpace(deviceID),
	})
	return b
}

func deriveDeviceTrustKey(userKey []byte) ([]byte, error) {
	parsed, err := ValidateEncodedUserKey(userKey)
	if err != nil {
		return nil, errors.New("invalid user key")
	}
	parsed.Clear()
	key := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, userKey, nil, []byte(deviceTrustHKDFInfo)), key); err != nil {
		return nil, err
	}
	return key, nil
}

// SealDeviceTrust encrypts local trusted-device metadata under an HKDF key
// derived from userKey, authenticating account/server/email/device in AAD.
func SealDeviceTrust(userKey []byte, accountID, server, email, deviceID string, payload []byte) (*DeviceTrustEnvelope, error) {
	key, err := deriveDeviceTrustKey(userKey)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipherpkg.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	normServer := strings.ToLower(strings.TrimRight(strings.TrimSpace(server), "/"))
	normEmail := strings.ToLower(strings.TrimSpace(email))
	aad := deviceTrustAAD(deviceTrustEnvelopeVersion, accountID, normServer, normEmail, deviceID)
	ct := gcm.Seal(nil, nonce, payload, aad)
	return &DeviceTrustEnvelope{
		Version:    deviceTrustEnvelopeVersion,
		AccountID:  strings.TrimSpace(accountID),
		Server:     normServer,
		Email:      normEmail,
		DeviceID:   strings.TrimSpace(deviceID),
		Nonce:      nonce,
		Ciphertext: ct,
	}, nil
}

// OpenDeviceTrust verifies AAD binding and decrypts a DeviceTrustEnvelope.
func OpenDeviceTrust(userKey []byte, env *DeviceTrustEnvelope, accountID, server, email, deviceID string) ([]byte, error) {
	if env == nil || env.Version != deviceTrustEnvelopeVersion {
		return nil, errors.New("invalid device trust envelope")
	}
	key, err := deriveDeviceTrustKey(userKey)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipherpkg.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(env.Nonce) != gcm.NonceSize() {
		return nil, errors.New("invalid device trust nonce")
	}
	aad := deviceTrustAAD(env.Version, accountID, server, email, deviceID)
	plain, err := gcm.Open(nil, env.Nonce, env.Ciphertext, aad)
	if err != nil {
		return nil, errors.New("device trust authentication failed")
	}
	return plain, nil
}
