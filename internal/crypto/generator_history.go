package crypto

import (
	"crypto/aes"
	cipherpkg "crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strconv"
	"time"

	"golang.org/x/crypto/hkdf"
)

// The generator history is persisted per account as a versioned JSON
// envelope whose payload is sealed with AES-256-GCM under a key derived from
// the unlocked session's 64-byte userKey. The envelope's non-secret header
// fields are bound into the AAD so a file moved to another account, server,
// or user fails authentication.
const (
	GeneratorHistoryVersion    = 1
	GeneratorHistoryAlgorithm  = "aes-256-gcm"
	GeneratorHistoryKDF        = "hkdf-sha256"
	generatorHistoryInfo       = "vanguard/generator-history/v1"
	generatorHistoryAADPrefix  = "vanguard/generator-history"
	GeneratorHistoryMaxSize    = 256 << 10
	generatorHistoryKeyLen     = 32
	generatorHistoryNonceSize  = 12
	generatorHistoryTagSize    = 16
	GeneratorHistoryMaxEntries = 20
)

// GeneratorHistoryEnvelope is the on-disk JSON header plus ciphertext of the
// generator history. Only Ciphertext is secret.
type GeneratorHistoryEnvelope struct {
	Version    int       `json:"version"`
	Algorithm  string    `json:"algorithm"`
	KDF        string    `json:"kdf"`
	AccountID  string    `json:"accountId"`
	UserID     string    `json:"userId"`
	Server     string    `json:"server"`
	Nonce      []byte    `json:"nonce"`
	Ciphertext []byte    `json:"ciphertext"`
	UpdatedAt  time.Time `json:"updatedAt,omitzero"`
}

// ErrGeneratorHistoryDecrypt is returned for a truncated, tampered, or
// wrong-account generator history envelope.
var ErrGeneratorHistoryDecrypt = errors.New("generator history cannot be decrypted")

// ErrGeneratorHistoryVersion is returned when an envelope was written by a
// newer app version this build does not understand; callers must not
// overwrite it.
var ErrGeneratorHistoryVersion = errors.New("unsupported generator history version")

// generatorHistoryKey derives the 32-byte AES key for the history payload
// from the unlocked session's userKey using HKDF-SHA256.
func generatorHistoryKey(userKey []byte) ([]byte, error) {
	parsed, err := ValidateEncodedUserKey(userKey)
	if err != nil {
		return nil, errors.New("generator history key requires a valid user key")
	}
	parsed.Clear()
	key := make([]byte, generatorHistoryKeyLen)
	if _, err := io.ReadFull(hkdf.New(sha256.New, userKey, nil, []byte(generatorHistoryInfo)), key); err != nil {
		clear(key)
		return nil, fmt.Errorf("derive generator history key: %w", err)
	}
	return key, nil
}

// generatorHistoryAAD binds the header fields to the ciphertext. Each field
// is length-delimited by NUL separators; the prefix includes the key domain.
func generatorHistoryAAD(version int, accountID, userID, server string) []byte {
	parts := []string{
		generatorHistoryAADPrefix,
		strconv.Itoa(version),
		accountID,
		userID,
		server,
	}
	n := 0
	for _, p := range parts {
		n += len(p) + 1
	}
	out := make([]byte, 0, n)
	for _, p := range parts {
		out = append(out, p...)
		out = append(out, 0)
	}
	return out
}

// SealGeneratorHistory encrypts plaintext as a versioned envelope bound to
// the given account identity and userKey. A fresh random 96-bit nonce is
// generated for every seal.
func SealGeneratorHistory(userKey []byte, accountID, userID, server string, plaintext []byte, updatedAt time.Time) (GeneratorHistoryEnvelope, error) {
	if len(plaintext) > GeneratorHistoryMaxSize {
		return GeneratorHistoryEnvelope{}, errors.New("generator history payload too large")
	}
	key, err := generatorHistoryKey(userKey)
	if err != nil {
		return GeneratorHistoryEnvelope{}, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return GeneratorHistoryEnvelope{}, err
	}
	gcm, err := cipherpkg.NewGCM(block)
	if err != nil {
		return GeneratorHistoryEnvelope{}, err
	}
	nonce := make([]byte, generatorHistoryNonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return GeneratorHistoryEnvelope{}, err
	}
	aad := generatorHistoryAAD(GeneratorHistoryVersion, accountID, userID, server)
	ct := gcm.Seal(nil, nonce, plaintext, aad)
	return GeneratorHistoryEnvelope{
		Version:    GeneratorHistoryVersion,
		Algorithm:  GeneratorHistoryAlgorithm,
		KDF:        GeneratorHistoryKDF,
		AccountID:  accountID,
		UserID:     userID,
		Server:     server,
		Nonce:      nonce,
		Ciphertext: ct,
		UpdatedAt:  updatedAt.UTC(),
	}, nil
}

// OpenGeneratorHistory validates the envelope's header against the expected
// account identity and decrypts its payload. A newer envelope version returns
// ErrGeneratorHistoryVersion so callers can avoid overwriting it.
func OpenGeneratorHistory(userKey []byte, env GeneratorHistoryEnvelope, accountID, userID, server string) ([]byte, error) {
	if env.Version > GeneratorHistoryVersion {
		return nil, ErrGeneratorHistoryVersion
	}
	if env.Version != GeneratorHistoryVersion ||
		env.Algorithm != GeneratorHistoryAlgorithm ||
		env.KDF != GeneratorHistoryKDF ||
		env.AccountID != accountID ||
		env.UserID != userID ||
		env.Server != server {
		return nil, ErrGeneratorHistoryDecrypt
	}
	if len(env.Nonce) != generatorHistoryNonceSize ||
		len(env.Ciphertext) <= generatorHistoryTagSize ||
		len(env.Ciphertext) > GeneratorHistoryMaxSize {
		return nil, ErrGeneratorHistoryDecrypt
	}
	key, err := generatorHistoryKey(userKey)
	if err != nil {
		return nil, ErrGeneratorHistoryDecrypt
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrGeneratorHistoryDecrypt
	}
	gcm, err := cipherpkg.NewGCM(block)
	if err != nil {
		return nil, ErrGeneratorHistoryDecrypt
	}
	aad := generatorHistoryAAD(env.Version, accountID, userID, server)
	plain, err := gcm.Open(nil, env.Nonce, env.Ciphertext, aad)
	if err != nil {
		clear(plain)
		return nil, ErrGeneratorHistoryDecrypt
	}
	if len(plain) > GeneratorHistoryMaxSize {
		clear(plain)
		return nil, ErrGeneratorHistoryDecrypt
	}
	return plain, nil
}
