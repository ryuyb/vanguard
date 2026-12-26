package crypto

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// Limits Bitwarden places on account KDF settings and master-passwords.
const (
	// MinimumNewMasterPasswordLength is the shortest master password this
	// client accepts when an account's master password or email is changed.
	MinimumNewMasterPasswordLength = 12
	// MinimumAccountPBKDF2Iterations is the PBKDF2 floor for changing an
	// account's KDF. Existing accounts below the floor can still unlock.
	MinimumAccountPBKDF2Iterations = 600000
	// MaxAccountPBKDF2Iterations caps PBKDF2 derivation time when changing KDF.
	MaxAccountPBKDF2Iterations = 2000000
	MinArgon2MemoryMiB         = 15
	MaxArgon2MemoryMiB         = 1024
	DefaultArgon2MemoryMiB     = 32
	DefaultArgon2Iterations    = 6
	// MaxArgon2Iterations caps Argon2id derivation time when changing KDF.
	MaxArgon2Iterations      = 100
	MaxArgon2Parallelism     = 16
	DefaultArgon2Parallelism = 4
)

// Errors returned when validating chosen account credentials and KDF settings.
var (
	// ErrInvalidAccountKDF reports KDF parameters outside the range this client
	// allows when changing an account's KDF.
	ErrInvalidAccountKDF = errors.New("invalid KDF parameters")
	// ErrMasterPasswordRequired reports an empty new master password.
	ErrMasterPasswordRequired = errors.New("new master password is required")
	// ErrMasterPasswordTooShort reports a new master password under the minimum.
	ErrMasterPasswordTooShort = errors.New("new master password is too short")
	// ErrMasterPasswordUnchanged reports a new master password equal to the old one.
	ErrMasterPasswordUnchanged = errors.New("new master password must differ from the current one")
)

// ValidateAccountKDF checks new KDF settings against Bitwarden's accepted
// range. It is only for settings the user chooses; existing accounts may
// still unlock with older parameters.
func ValidateAccountKDF(k KDFParams) error {
	switch k.Type {
	case KDFPBKDF2:
		if k.Iterations < MinimumAccountPBKDF2Iterations {
			return fmt.Errorf("%w: PBKDF2 iterations must be at least %d", ErrInvalidAccountKDF, MinimumAccountPBKDF2Iterations)
		}
		if k.Iterations > MaxAccountPBKDF2Iterations {
			return fmt.Errorf("%w: PBKDF2 iterations must be at most %d", ErrInvalidAccountKDF, MaxAccountPBKDF2Iterations)
		}
		return nil
	case KDFArgon2id:
		if k.Iterations < 1 {
			return fmt.Errorf("%w: Argon2 iterations must be at least 1", ErrInvalidAccountKDF)
		}
		if k.Iterations > MaxArgon2Iterations {
			return fmt.Errorf("%w: Argon2 iterations must be at most %d", ErrInvalidAccountKDF, MaxArgon2Iterations)
		}
		if k.Memory < MinArgon2MemoryMiB || k.Memory > MaxArgon2MemoryMiB {
			return fmt.Errorf("%w: Argon2 memory must be between %d and %d MiB", ErrInvalidAccountKDF, MinArgon2MemoryMiB, MaxArgon2MemoryMiB)
		}
		if k.Parallelism < 1 || k.Parallelism > MaxArgon2Parallelism {
			return fmt.Errorf("%w: Argon2 parallelism must be between 1 and %d", ErrInvalidAccountKDF, MaxArgon2Parallelism)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported KDF type %d", ErrInvalidAccountKDF, k.Type)
	}
}

// ValidateNewMasterPassword checks a chosen new master password.
func ValidateNewMasterPassword(current, next string) error {
	if strings.TrimSpace(next) == "" {
		return ErrMasterPasswordRequired
	}
	if utf8.RuneCountInString(next) < MinimumNewMasterPasswordLength {
		return fmt.Errorf("%w: must be at least %d characters", ErrMasterPasswordTooShort, MinimumNewMasterPasswordLength)
	}
	if next == current {
		return ErrMasterPasswordUnchanged
	}
	return nil
}

// WrapUserKey derives a master key from masterPassword, email and kdf and
// wraps the existing encoded user key (64-byte V1 or padded COSE V2) with it.
// It returns the new wrapped key, the master password hash to authenticate
// with, and the new master key (which the caller must clear). The user key is
// not changed.
func WrapUserKey(masterPassword, email string, k KDFParams, userKey []byte) (wrappedKey, masterPasswordHash string, masterKey []byte, err error) {
	parsed, err := ValidateEncodedUserKey(userKey)
	if err != nil {
		return "", "", nil, fmt.Errorf("invalid user key: %w", err)
	}
	parsed.Clear()
	mk, err := DeriveMasterKey(masterPassword, email, k)
	if err != nil {
		return "", "", nil, err
	}
	enc, mac := StretchMasterKey(mk)
	defer clear(enc)
	defer clear(mac)
	wrappedKey, err = EncryptBytes(userKey, enc, mac)
	if err != nil {
		clear(mk)
		return "", "", nil, err
	}
	return wrappedKey, MasterPasswordHash(mk, masterPassword), mk, nil
}

// UnwrapUserKey derives a master key from masterPassword, email and kdf and
// decrypts wrappedKey with it, returning the encoded user key (64-byte V1 or
// padded COSE V2) and master key (which the caller must clear).
func UnwrapUserKey(masterPassword, email string, k KDFParams, wrappedKey string) (userKey, masterKey []byte, err error) {
	mk, err := DeriveMasterKey(masterPassword, email, k)
	if err != nil {
		return nil, nil, err
	}
	enc, mac := StretchMasterKey(mk)
	defer clear(enc)
	defer clear(mac)
	uk, err := DecryptBytes(wrappedKey, enc, mac)
	if errors.Is(err, ErrUnsupportedV2Encryption) {
		clear(mk)
		return nil, nil, ErrUnsupportedV2Encryption
	}
	if err != nil {
		clear(uk)
		clear(mk)
		return nil, nil, errors.New("incorrect master password")
	}
	parsed, perr := ValidateEncodedUserKey(uk)
	if perr != nil {
		clear(uk)
		clear(mk)
		return nil, nil, errors.New("incorrect master password")
	}
	parsed.Clear()
	return uk, mk, nil
}
