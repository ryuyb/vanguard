package crypto

import (
	"crypto/aes"
	cipherpkg "crypto/cipher"
	"crypto/rand"
	"errors"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// MinPINLength is the minimum number of Unicode characters required for a
// vault unlock PIN. Any characters are permitted (digits, letters, symbols).
const MinPINLength = 4

// ErrPINDecrypt is returned when a PIN fails to authenticate and open a sealed
// user-key envelope (wrong PIN or mismatched account binding AAD).
var ErrPINDecrypt = errors.New("invalid PIN or envelope")

// PINKDFParams describes the Argon2id parameters stored alongside a sealed PIN
// envelope so future versions can raise parameters without breaking existing
// enrollments.
type PINKDFParams struct {
	Algorithm string `json:"kdf"`
	Time      uint32 `json:"time"`
	MemoryKiB uint32 `json:"memoryKiB"`
	Threads   uint8  `json:"threads"`
}

// DefaultPINKDF is the production Argon2id work factor for PIN wrapping:
// 64 MiB memory, 3 iterations, 4 lanes (~100-250ms on modern desktops).
var DefaultPINKDF = PINKDFParams{
	Algorithm: "argon2id",
	Time:      3,
	MemoryKiB: 65536,
	Threads:   4,
}

// PINEnvelope holds a 64-byte vault user key wrapped with an Argon2id key
// derived from the user's PIN and authenticated via AES-256-GCM.
type PINEnvelope struct {
	KDF        PINKDFParams `json:"kdf"`
	Salt       []byte       `json:"salt"`
	Nonce      []byte       `json:"nonce"`
	Ciphertext []byte       `json:"ciphertext"`
}

// ValidatePIN reports whether pin meets Vanguard's minimum length requirement.
func ValidatePIN(pin string) bool {
	return utf8.RuneCountInString(pin) >= MinPINLength
}

// SealUserKeyWithPIN wraps the encoded vault userKey (64-byte V1 or padded
// COSE V2) using an Argon2id key derived from pin and AES-256-GCM authenticated
// with aad.
func SealUserKeyWithPIN(pin []byte, userKey, aad []byte, params PINKDFParams) (PINEnvelope, error) {
	parsed, err := ValidateEncodedUserKey(userKey)
	if err != nil {
		return PINEnvelope{}, errors.New("invalid user key")
	}
	parsed.Clear()
	if !ValidatePIN(string(pin)) {
		return PINEnvelope{}, errors.New("PIN too short")
	}
	if params.Algorithm == "" {
		params = DefaultPINKDF
	}
	if params.Algorithm != "argon2id" || params.Time == 0 || params.MemoryKiB == 0 || params.Threads == 0 {
		return PINEnvelope{}, errors.New("invalid PIN KDF parameters")
	}

	salt := make([]byte, 32)
	if _, err := rand.Read(salt); err != nil {
		return PINEnvelope{}, err
	}
	wrapKey := argon2.IDKey(pin, salt, params.Time, params.MemoryKiB, params.Threads, 32)
	defer clear(wrapKey)

	block, err := aes.NewCipher(wrapKey)
	if err != nil {
		return PINEnvelope{}, err
	}
	gcm, err := cipherpkg.NewGCM(block)
	if err != nil {
		return PINEnvelope{}, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return PINEnvelope{}, err
	}
	ct := gcm.Seal(nil, nonce, userKey, aad)
	return PINEnvelope{
		KDF:        params,
		Salt:       salt,
		Nonce:      nonce,
		Ciphertext: ct,
	}, nil
}

// OpenUserKeyWithPIN unwraps the 64-byte vault user key from env using pin and
// the expected account-binding aad.
func OpenUserKeyWithPIN(pin []byte, env PINEnvelope, aad []byte) ([]byte, error) {
	if env.KDF.Algorithm != "argon2id" || env.KDF.Time == 0 || env.KDF.MemoryKiB == 0 || env.KDF.Threads == 0 {
		return nil, ErrPINDecrypt
	}
	if len(env.Salt) < 16 || len(env.Nonce) != 12 || len(env.Ciphertext) <= 16 {
		return nil, ErrPINDecrypt
	}
	wrapKey := argon2.IDKey(pin, env.Salt, env.KDF.Time, env.KDF.MemoryKiB, env.KDF.Threads, 32)
	defer clear(wrapKey)

	block, err := aes.NewCipher(wrapKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipherpkg.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, env.Nonce, env.Ciphertext, aad)
	if err != nil {
		clear(plain)
		return nil, ErrPINDecrypt
	}
	parsed, perr := ValidateEncodedUserKey(plain)
	if perr != nil {
		clear(plain)
		return nil, ErrPINDecrypt
	}
	parsed.Clear()
	return plain, nil
}

// EncryptPINWithUserKey encrypts pin under the encoded vault userKey so
// session-mode PINs can be silently re-hydrated after an app restart once the
// master password or Touch ID unlocks userKey.
func EncryptPINWithUserKey(pin []byte, userKey []byte) (string, error) {
	k, err := ValidateEncodedUserKey(userKey)
	if err != nil {
		return "", errors.New("invalid user key")
	}
	defer k.Clear()
	if !ValidatePIN(string(pin)) {
		return "", errors.New("PIN too short")
	}
	return k.EncryptBytesWithFormat(pin, ContentFormatUTF8)
}

// DecryptPINWithUserKey recovers the PIN bytes encrypted with
// EncryptPINWithUserKey. Callers should clear the returned slice after use.
func DecryptPINWithUserKey(enc string, userKey []byte) ([]byte, error) {
	k, err := ValidateEncodedUserKey(userKey)
	if err != nil {
		return nil, errors.New("invalid user key")
	}
	defer k.Clear()
	plain, _, err := k.DecryptBytesWithFormat(enc)
	if err != nil {
		return nil, err
	}
	if !ValidatePIN(string(plain)) {
		clear(plain)
		return nil, ErrPINDecrypt
	}
	return plain, nil
}
