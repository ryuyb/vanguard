// Package biounlock implements macOS Touch ID unlock without requiring code
// signing or Keychain access-group entitlements.
//
// Primary mode (hardware-backed) wraps the 64-byte vault user key with a
// Secure Enclave P-256 ECDH key bound to .biometryCurrentSet and stores only
// the encrypted envelope on disk so Touch ID works across app restarts.
//
// Fallback mode (session-only) uses LocalAuthentication directly as a gate for
// an in-memory encrypted key when Secure Enclave hardware enrollment is
// unavailable.
package biounlock

import (
	"context"

	"github.com/egoist/mygo/native"
)

var (
	// ErrUnavailable reports that Touch ID hardware is absent, not enrolled, or disabled.
	ErrUnavailable = native.NewError("unavailable")
	// ErrCanceled reports that the user dismissed or canceled the Touch ID prompt.
	ErrCanceled = native.NewError("canceled")
	// ErrNotRecognized reports that the fingerprint was not recognized.
	ErrNotRecognized = native.NewError("not_recognized")
	// ErrBiometryLockout reports that Touch ID is locked out after too many failed attempts.
	ErrBiometryLockout = native.NewError("biometry_lockout")
	// ErrBiometryChanged reports that enrolled fingerprints changed, invalidating the SE key.
	ErrBiometryChanged = native.NewError("biometry_changed")
	// ErrHardwareFailed reports that Secure Enclave key creation or hardware policy failed
	// and the caller may fall back to session-only biometric unlock.
	ErrHardwareFailed = native.NewError("hardware_failed")
	// ErrInvalidEnrollment reports that the persisted envelope is corrupt, bound to another
	// machine/account, or failed AES-GCM authentication.
	ErrInvalidEnrollment = native.NewError("invalid_enrollment")
)

// Status describes what biometric capabilities are available on this machine.
type Status struct {
	Available       bool
	HardwareBacked  bool
	BiometryKind    string
	UnavailableCode string
}

// Blob holds the hardware-bound Secure Enclave handle and AES-256-GCM envelope
// produced by Enroll and consumed by Unlock.
type Blob struct {
	SEBlob             []byte
	EphemeralPublicKey []byte
	Salt               []byte
	Nonce              []byte
	Ciphertext         []byte
	Tag                []byte
}

// Unlocker provides native biometric status, Secure Enclave key wrapping, and
// standalone LocalAuthentication checks.
//
//mygo:native
type Unlocker interface {
	// Status reports current Touch ID and Secure Enclave availability.
	Status() (Status, error)
	// Enroll authenticates with Touch ID, generates a .biometryCurrentSet
	// Secure Enclave P-256 key, and wraps userKey under ECDH+HKDF+AES-256-GCM.
	Enroll(ctx context.Context, userKey []byte, info []byte, aad []byte, reason string) (Blob, error)
	// Unlock authenticates with Touch ID and unwraps userKey from blob.
	Unlock(ctx context.Context, blob Blob, info []byte, aad []byte, reason string) ([]byte, error)
	// Authenticate prompts Touch ID without touching the Secure Enclave
	// (used for session-only fallback mode).
	Authenticate(ctx context.Context, reason string) error
}
