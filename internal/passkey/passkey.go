// Package passkey connects the WebAuthn authenticator in internal/webauthn
// with the vault's stored login passkeys. It owns the conversion between the
// Bitwarden fido2Credentials shape and WebAuthn credential material, and keeps
// private key bytes local and cleared after every operation.
package passkey

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
	"vanguard/internal/vault"
	"vanguard/internal/webauthn"
)

// CreateOptions describes a passkey to register for a login item.
type CreateOptions struct {
	RPID            string
	Origin          string
	Challenge       []byte
	UserName        string
	UserDisplayName string
	RPName          string
	UserHandle      []byte // nil generates a random 16-byte handle
	Algorithm       int64  // 0 means ES256
	UserVerified    bool
	RequireUV       bool
	Discoverable    bool
	Now             time.Time // zero uses time.Now().UTC()
}

// Registration is the relying party's registration response material. The
// returned passkey carries the private key encrypted at rest; the response
// carries only what a relying party (or macOS AutoFill) needs.
type Registration struct {
	Passkey           vault.Passkey
	CredentialID      []byte
	AttestationObject []byte
	AuthenticatorData []byte
	ClientDataJSON    []byte
	PublicKeySPKI     []byte
	Algorithm         int64
	KeyAlgorithm      string
	KeyCurve          string
}

// Create generates a passkey credential for opts and returns both the vault
// entry and the registration response. The private key exists only in memory
// and as the base64url string inside the returned passkey.
func Create(opts CreateOptions) (Registration, error) {
	if opts.Challenge == nil {
		return Registration{}, fmt.Errorf("%w: empty challenge", webauthn.ErrClientDataInvalid)
	}
	userHandle := opts.UserHandle
	if len(userHandle) == 0 {
		userHandle = make([]byte, 16)
		if _, err := rand.Read(userHandle); err != nil {
			return Registration{}, err
		}
	}
	reg, err := webauthn.MakeCredential(webauthn.RegistrationOptions{
		RPID:            opts.RPID,
		Origin:          opts.Origin,
		Challenge:       opts.Challenge,
		UserHandle:      userHandle,
		UserName:        opts.UserName,
		UserDisplayName: opts.UserDisplayName,
		RPName:          opts.RPName,
		Algorithm:       opts.Algorithm,
		UserVerified:    opts.UserVerified,
		RequireUV:       opts.RequireUV,
		Discoverable:    opts.Discoverable,
	})
	if err != nil {
		return Registration{}, err
	}
	p, err := FromRegistration(reg, Metadata{
		RPID: opts.RPID, RPName: opts.RPName, UserName: opts.UserName,
		UserDisplayName: opts.UserDisplayName, Discoverable: opts.Discoverable, CreatedAt: opts.Now,
	})
	if err != nil {
		return Registration{}, err
	}
	return Registration{
		Passkey:           p,
		CredentialID:      append([]byte(nil), reg.CredentialID...),
		AttestationObject: reg.AttestationObject,
		AuthenticatorData: reg.AuthenticatorData,
		ClientDataJSON:    reg.ClientDataJSON,
		PublicKeySPKI:     reg.PublicKeySPKI,
		Algorithm:         reg.Algorithm,
		KeyAlgorithm:      reg.KeyAlgorithm,
		KeyCurve:          reg.KeyCurve,
	}, nil
}

// Metadata are the vault-side labels for a credential created by a system
// WebAuthn request (macOS AutoFill) that has no Origin or challenge.
type Metadata struct {
	RPID            string
	RPName          string
	UserName        string
	UserDisplayName string
	Discoverable    bool
	CreatedAt       time.Time
}

// FromRegistration stores a credential made by webauthn in vault form. It
// takes ownership of the registration's PKCS#8 private key bytes and clears
// them after encoding; callers must not use reg.PrivateKeyPKCS8 after it
// returns.
func FromRegistration(reg webauthn.Registration, meta Metadata) (vault.Passkey, error) {
	if len(reg.PrivateKeyPKCS8) == 0 {
		return vault.Passkey{}, errors.New("registration has no private key")
	}
	if reg.CredentialIDString == "" || reg.KeyCurve == "" {
		clear(reg.PrivateKeyPKCS8)
		return vault.Passkey{}, errors.New("registration is incomplete")
	}
	keyValue := webauthn.EncodeBase64URL(reg.PrivateKeyPKCS8)
	clear(reg.PrivateKeyPKCS8)
	created := meta.CreatedAt
	if created.IsZero() {
		created = time.Now().UTC()
	}
	return vault.Passkey{
		CredentialID:    reg.CredentialIDString,
		KeyType:         "public-key",
		KeyAlgorithm:    reg.KeyAlgorithm,
		KeyCurve:        reg.KeyCurve,
		KeyValue:        keyValue,
		RpID:            strings.ToLower(strings.TrimSpace(meta.RPID)),
		RpName:          meta.RPName,
		UserHandle:      webauthn.EncodeBase64URL(reg.UserHandle),
		UserName:        meta.UserName,
		UserDisplayName: meta.UserDisplayName,
		Counter:         0,
		Discoverable:    meta.Discoverable,
		CreatedAt:       created.UTC(),
	}, nil
}

// MakeAssertion creates a WebAuthn assertion with a stored passkey and
// returns the assertion plus the signature counter that should be stored.
// Private key material is decoded into a temporary buffer and cleared.
func MakeAssertion(p vault.Passkey, opts webauthn.AssertionOptions) (webauthn.Assertion, uint32, error) {
	cred, err := credential(p)
	if err != nil {
		return webauthn.Assertion{}, 0, err
	}
	defer clear(cred.PrivateKeyPKCS8)
	assertion, err := webauthn.MakeAssertion(opts, cred)
	if err != nil {
		return webauthn.Assertion{}, 0, err
	}
	return assertion, assertion.SignCount, nil
}

// PublicKeySPKI returns the stored credential's public key in SPKI form for
// verifying its assertions. Private key bytes are cleared before returning.
func PublicKeySPKI(p vault.Passkey) ([]byte, error) {
	cred, err := credential(p)
	if err != nil {
		return nil, err
	}
	defer clear(cred.PrivateKeyPKCS8)
	pub, alg, err := webauthn.PublicKeyFromPrivateKey(cred.PrivateKeyPKCS8)
	if err != nil {
		return nil, err
	}
	if cred.Algorithm != 0 && cred.Algorithm != alg.ID {
		return nil, webauthn.ErrUnsupportedAlgorithm
	}
	return webauthn.PublicKeySPKI(pub)
}

// StorageKeyValue returns the base64url PKCS#8 private key for storage.
// It is exported so callers that build a passkey outside Create can use the
// same encoding; values are secrets and must be encrypted at rest.
func StorageKeyValue(pkcs8 []byte) string {
	return webauthn.EncodeBase64URL(pkcs8)
}

// credential decodes the stored passkey into WebAuthn terms. The returned
// PrivateKeyPKCS8 is a fresh copy the caller must clear.
func credential(p vault.Passkey) (webauthn.AuthenticatorCredential, error) {
	if p.KeyValue == "" {
		return webauthn.AuthenticatorCredential{}, errors.New("passkey has no usable private key")
	}
	if p.KeyType != "" && p.KeyType != "public-key" {
		return webauthn.AuthenticatorCredential{}, fmt.Errorf("%w: key type %q", webauthn.ErrUnsupportedAlgorithm, p.KeyType)
	}
	if p.KeyAlgorithm != "" && p.KeyAlgorithm != "ECDSA" {
		return webauthn.AuthenticatorCredential{}, fmt.Errorf("%w: key algorithm %q", webauthn.ErrUnsupportedAlgorithm, p.KeyAlgorithm)
	}
	id, err := webauthn.ParseCredentialID(p.CredentialID)
	if err != nil {
		return webauthn.AuthenticatorCredential{}, err
	}
	pkcs8, err := webauthn.DecodeBase64URL(p.KeyValue)
	if err != nil || len(pkcs8) == 0 {
		return webauthn.AuthenticatorCredential{}, errors.New("passkey private key is not valid base64url")
	}
	_, alg, err := webauthn.PublicKeyFromPrivateKey(pkcs8)
	if err != nil {
		clear(pkcs8)
		return webauthn.AuthenticatorCredential{}, err
	}
	if p.KeyCurve != "" && p.KeyCurve != alg.KeyCurve {
		clear(pkcs8)
		return webauthn.AuthenticatorCredential{}, fmt.Errorf("%w: key curve %q does not match key", webauthn.ErrUnsupportedAlgorithm, p.KeyCurve)
	}
	userHandle, err := webauthn.DecodeBase64URL(p.UserHandle)
	if err != nil {
		clear(pkcs8)
		return webauthn.AuthenticatorCredential{}, errors.New("passkey user handle is not valid base64url")
	}
	return webauthn.AuthenticatorCredential{
		CredentialID:    id,
		RPID:            p.RpID,
		UserHandle:      userHandle,
		PrivateKeyPKCS8: pkcs8,
		SignCount:       p.Counter,
		Algorithm:       alg.ID,
		Discoverable:    p.Discoverable,
	}, nil
}

// Rename updates a passkey's editable labels. The credential binding (rpID,
// credential ID, key, user handle) is immutable; only the user-facing name
// fields change.
type Rename struct {
	UserName        string
	UserDisplayName string
	RPName          string
}

// ValidateRename checks the editable labels before they are saved.
func ValidateRename(r Rename) error {
	for _, field := range []struct{ name, value string }{
		{"user name", r.UserName},
		{"display name", r.UserDisplayName},
		{"relying party name", r.RPName},
	} {
		if utf8.RuneCountInString(field.value) > 256 {
			return fmt.Errorf("%s is too long", field.name)
		}
	}
	return nil
}

// ApplyRename returns a copy of p with the renamed labels.
func ApplyRename(p vault.Passkey, r Rename) vault.Passkey {
	out := p.Clone()
	out.UserName = strings.TrimSpace(r.UserName)
	out.UserDisplayName = strings.TrimSpace(r.UserDisplayName)
	out.RpName = strings.TrimSpace(r.RPName)
	return out
}

// Find locates a passkey by credential ID in a cipher's login. It returns
// the index and a clone so edits never mutate the vault's slices in place.
func Find(c vault.Cipher, credentialID string) (vault.Passkey, int, bool) {
	if c.Login == nil || credentialID == "" {
		return vault.Passkey{}, -1, false
	}
	for i, p := range c.Login.Passkeys {
		if p.CredentialID == credentialID {
			return p.Clone(), i, true
		}
	}
	return vault.Passkey{}, -1, false
}

// Replace returns the cipher with passkey credentialID replaced by p. Other
// passkeys keep their order and raw server fields.
func Replace(c vault.Cipher, p vault.Passkey) (vault.Cipher, bool) {
	if c.Login == nil {
		return c, false
	}
	out := c
	login := *c.Login
	login.Passkeys = append([]vault.Passkey(nil), c.Login.Passkeys...)
	found := false
	for i := range login.Passkeys {
		if login.Passkeys[i].CredentialID == p.CredentialID {
			// Keep the original raw object; encryptPasskeys patches it.
			if p.Raw == nil {
				p.Raw = login.Passkeys[i].Raw
			}
			login.Passkeys[i] = p.Clone()
			found = true
			break
		}
	}
	if !found {
		return c, false
	}
	out.Login = &login
	return out, true
}

// WithPasskey returns a copy of the cipher with p appended to its login's
// passkeys. Duplicate credential IDs are rejected.
func WithPasskey(c vault.Cipher, p vault.Passkey) (vault.Cipher, bool) {
	if c.Login == nil {
		return c, false
	}
	for _, existing := range c.Login.Passkeys {
		if existing.CredentialID == p.CredentialID {
			return c, false
		}
	}
	out := c
	login := *c.Login
	login.Passkeys = append(append([]vault.Passkey(nil), c.Login.Passkeys...), p.Clone())
	out.Login = &login
	return out, true
}

// Remove returns the cipher with passkey credentialID removed. The login and
// passkey slices are copied so the original vault value is left untouched.
func Remove(c vault.Cipher, credentialID string) (vault.Cipher, bool) {
	if c.Login == nil {
		return c, false
	}
	idx := -1
	for i, p := range c.Login.Passkeys {
		if p.CredentialID == credentialID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return c, false
	}
	out := c
	login := *c.Login
	login.Passkeys = make([]vault.Passkey, 0, len(c.Login.Passkeys)-1)
	for i, p := range c.Login.Passkeys {
		if i != idx {
			login.Passkeys = append(login.Passkeys, p.Clone())
		}
	}
	out.Login = &login
	return out, true
}

// MatchRPID reports whether a passkey signs in to rpID (case-insensitive).
func MatchRPID(p vault.Passkey, rpID string) bool {
	return strings.EqualFold(strings.TrimSpace(p.RpID), strings.TrimSpace(rpID))
}

// UserHandleBytes decodes a stored base64url user handle. An absent handle
// is a valid empty value for credentials created by other clients.
func UserHandleBytes(p vault.Passkey) ([]byte, error) {
	handle, err := webauthn.DecodeBase64URL(p.UserHandle)
	if err != nil {
		return nil, errors.New("passkey user handle is not valid base64url")
	}
	return handle, nil
}

// AssertionCredential exposes the raw credential material for macOS
// AutoFill's clientDataHash-based requests, which do not carry a full
// clientDataJSON. Callers must clear PrivateKeyPKCS8 after use.
func AssertionCredential(p vault.Passkey) (webauthn.AuthenticatorCredential, error) {
	return credential(p)
}

// SignAssertionHash signs WebAuthn's authenticatorData || clientDataHash for
// system integrations (macOS AutoFill) that receive only the client data
// hash. It enforces the RP ID, allowed credentials, user handle and user
// verification flags without needing the original clientDataJSON. The
// returned counter is the value that should be stored.
func SignAssertionHash(p vault.Passkey, rpID string, clientDataHash []byte, opts webauthn.AssertionOptions, userVerified bool) (webauthn.Assertion, uint32, error) {
	if len(clientDataHash) != 32 {
		return webauthn.Assertion{}, 0, errors.New("client data hash must be SHA-256 (32 bytes)")
	}
	if _, err := webauthn.ValidateRPIDName(rpID); err != nil {
		return webauthn.Assertion{}, 0, err
	}
	if !MatchRPID(p, rpID) {
		return webauthn.Assertion{}, 0, webauthn.ErrRPIDMismatch
	}
	if opts.RequireUV && !userVerified {
		return webauthn.Assertion{}, 0, webauthn.ErrUserVerificationRequired
	}
	cred, err := credential(p)
	if err != nil {
		return webauthn.Assertion{}, 0, err
	}
	defer clear(cred.PrivateKeyPKCS8)
	if len(opts.AllowCredentials) > 0 {
		allowed := false
		for _, id := range opts.AllowCredentials {
			if len(id) == len(cred.CredentialID) && subtle.ConstantTimeCompare(id, cred.CredentialID) == 1 {
				allowed = true
				break
			}
		}
		if !allowed {
			return webauthn.Assertion{}, 0, webauthn.ErrCredentialNotFound
		}
	}
	if len(opts.UserHandle) > 0 && (len(opts.UserHandle) != len(cred.UserHandle) || subtle.ConstantTimeCompare(opts.UserHandle, cred.UserHandle) != 1) {
		return webauthn.Assertion{}, 0, webauthn.ErrUserHandleMismatch
	}
	counter := cred.SignCount
	if counter > 0 {
		if counter == ^uint32(0) {
			return webauthn.Assertion{}, 0, errors.New("signature counter overflow")
		}
		counter++
	}
	flags := webauthn.FlagUP | webauthn.FlagBE | webauthn.FlagBS
	if userVerified {
		flags |= webauthn.FlagUV
	}
	authData := make([]byte, 37)
	rpHash := webauthn.RPIDHash(rpID)
	copy(authData[:32], rpHash[:])
	authData[32] = flags
	binary.BigEndian.PutUint32(authData[33:37], counter)
	data := make([]byte, 0, len(authData)+len(clientDataHash))
	data = append(data, authData...)
	data = append(data, clientDataHash...)
	sig, err := webauthn.Sign(cred.PrivateKeyPKCS8, data, mustAlgorithm(cred.Algorithm))
	clear(data)
	if err != nil {
		return webauthn.Assertion{}, 0, err
	}
	return webauthn.Assertion{
		CredentialID:       append([]byte(nil), cred.CredentialID...),
		CredentialIDString: webauthn.FormatCredentialID(cred.CredentialID),
		AuthenticatorData:  authData,
		Signature:          sig,
		UserHandle:         append([]byte(nil), cred.UserHandle...),
		SignCount:          counter,
		UserVerified:       userVerified,
	}, counter, nil
}

func mustAlgorithm(id int64) webauthn.Algorithm {
	alg, _ := webauthn.AlgorithmByID(id)
	return alg
}
