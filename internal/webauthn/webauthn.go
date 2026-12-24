// Package webauthn implements the WebAuthn authenticator operations this app
// needs for passkeys: creating credentials, creating assertions and checking
// the responses a relying party receives. It is pure Go and keeps all private
// key material in memory only.
package webauthn

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// AAGUID identifies this authenticator model to relying parties. It uses the
// Bitwarden-compatible AAGUID so servers that know Bitwarden's synced passkey
// model treat the credentials as backup-eligible passkeys.
var AAGUID = [16]byte{0xd5, 0x48, 0x82, 0x6e, 0x79, 0xb4, 0xdb, 0x40, 0xa3, 0xd8, 0x11, 0x11, 0x6f, 0x7e, 0x83, 0x49}

// Authenticator data flag bits (WebAuthn §6.1).
const (
	FlagUP byte = 0x01 // user present
	FlagUV byte = 0x04 // user verified
	FlagBE byte = 0x08 // backup eligible
	FlagBS byte = 0x10 // backup state
	FlagAT byte = 0x40 // attested credential data included
	FlagED byte = 0x80 // extension data included
)

const (
	clientDataTypeCreate = "webauthn.create"
	clientDataTypeGet    = "webauthn.get"
)

var (
	// ErrOriginNotAllowed reports an origin that is not a valid WebAuthn
	// origin (HTTPS, or localhost for development).
	ErrOriginNotAllowed = errors.New("webauthn: origin is not allowed")
	// ErrRPIDNotAllowed reports a relying party ID that is not valid for the
	// request's origin.
	ErrRPIDNotAllowed = errors.New("webauthn: relying party ID is not valid for this origin")
	// ErrRPIDMismatch reports a credential that belongs to another relying
	// party.
	ErrRPIDMismatch = errors.New("webauthn: credential belongs to another relying party")
	// ErrChallengeMismatch reports client data whose challenge does not match
	// the expected challenge.
	ErrChallengeMismatch = errors.New("webauthn: challenge does not match")
	// ErrClientDataInvalid reports malformed or wrong-typed client data.
	ErrClientDataInvalid = errors.New("webauthn: invalid client data")
	// ErrUserPresenceRequired reports authenticator data without the user
	// presence flag.
	ErrUserPresenceRequired = errors.New("webauthn: user presence is required")
	// ErrUserVerificationRequired reports a request that needs user
	// verification which did not happen.
	ErrUserVerificationRequired = errors.New("webauthn: user verification is required")
	// ErrCredentialNotFound reports a credential the request did not allow or
	// that does not exist.
	ErrCredentialNotFound = errors.New("webauthn: credential not found")
	// ErrCredentialExcluded reports a credential ID the relying party asked
	// to exclude.
	ErrCredentialExcluded = errors.New("webauthn: credential is excluded")
	// ErrCredentialIDMismatch reports a registration whose credential ID does
	// not match the expected ID.
	ErrCredentialIDMismatch = errors.New("webauthn: credential ID does not match")
	// ErrUserHandleMismatch reports an assertion for a different user
	// handle than the one requested.
	ErrUserHandleMismatch = errors.New("webauthn: user handle does not match")
	// ErrSignCount reports a signature counter that did not increase, which
	// can indicate a cloned authenticator.
	ErrSignCount = errors.New("webauthn: signature counter did not increase")
	// ErrInvalidSignature reports an assertion signature that did not verify.
	ErrInvalidSignature = errors.New("webauthn: invalid signature")
	// ErrInvalidAttestation reports a malformed registration response.
	ErrInvalidAttestation = errors.New("webauthn: invalid attestation")
	// ErrInvalidAuthenticatorData reports malformed authenticator data.
	ErrInvalidAuthenticatorData = errors.New("webauthn: invalid authenticator data")
	// ErrInvalidUserHandle reports a user handle that is not valid UTF-8 or
	// too long to be a WebAuthn user handle.
	ErrInvalidUserHandle = errors.New("webauthn: invalid user handle")
)

// ClientData is the JSON object a client sends to both the authenticator and
// the relying party.
type ClientData struct {
	Type        string `json:"type"`
	Challenge   string `json:"challenge"`
	Origin      string `json:"origin"`
	CrossOrigin bool   `json:"crossOrigin,omitempty"`
}

// ClientDataJSON builds the collectedClientData JSON for typ, challenge and
// origin. The challenge is encoded as base64url without padding.
func ClientDataJSON(typ string, challenge []byte, origin string) ([]byte, error) {
	if typ != clientDataTypeCreate && typ != clientDataTypeGet {
		return nil, fmt.Errorf("%w: unknown type %q", ErrClientDataInvalid, typ)
	}
	if len(challenge) == 0 {
		return nil, fmt.Errorf("%w: empty challenge", ErrClientDataInvalid)
	}
	if _, err := ValidateOrigin(origin); err != nil {
		return nil, err
	}
	return json.Marshal(ClientData{
		Type:      typ,
		Challenge: EncodeBase64URL(challenge),
		Origin:    origin,
	})
}

// ValidateOrigin checks that origin is a serialized WebAuthn origin:
// https://host[:port] (http is allowed only for localhost), with no path,
// query, fragment, or credentials. It returns the lower-case hostname.
func ValidateOrigin(origin string) (string, error) {
	if origin == "" {
		return "", fmt.Errorf("%w: empty origin", ErrOriginNotAllowed)
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("%w: malformed origin", ErrOriginNotAllowed)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("%w: origin must not carry credentials, query or fragment", ErrOriginNotAllowed)
	}
	if u.Path != "" && u.Path != "/" {
		return "", fmt.Errorf("%w: origin must not carry a path", ErrOriginNotAllowed)
	}
	if u.Opaque != "" || u.ForceQuery {
		return "", fmt.Errorf("%w: malformed origin", ErrOriginNotAllowed)
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", fmt.Errorf("%w: missing host", ErrOriginNotAllowed)
	}
	if net.ParseIP(host) != nil {
		return "", fmt.Errorf("%w: IP address origins are not allowed", ErrOriginNotAllowed)
	}
	switch scheme {
	case "https":
	case "http":
		if host != "localhost" {
			return "", fmt.Errorf("%w: only https origins (or localhost) are allowed", ErrOriginNotAllowed)
		}
	default:
		return "", fmt.Errorf("%w: unsupported scheme %q", ErrOriginNotAllowed, scheme)
	}
	if host != "localhost" && !validDomainName(host) {
		return "", fmt.Errorf("%w: invalid host %q", ErrOriginNotAllowed, host)
	}
	return host, nil
}

// ValidateRPID checks the WebAuthn rule that rpID is a registrable domain
// suffix of origin's host: both must be domain names in the same registrable
// domain (eTLD+1), and origin's host must equal rpID or be a subdomain of it.
// localhost is allowed when both are localhost.
func ValidateRPID(rpID, origin string) error {
	rpID, err := ValidateRPIDName(rpID)
	if err != nil {
		return err
	}
	host, err := ValidateOrigin(origin)
	if err != nil {
		return err
	}
	if rpID == "localhost" || host == "localhost" {
		if rpID == "localhost" && host == "localhost" {
			return nil
		}
		return fmt.Errorf("%w: localhost rpID requires a localhost origin", ErrRPIDNotAllowed)
	}
	if !validDomainName(rpID) || !validDomainName(host) {
		return fmt.Errorf("%w: rpID must be a multi-label domain name", ErrRPIDNotAllowed)
	}
	if host != rpID && !strings.HasSuffix(host, "."+rpID) {
		return fmt.Errorf("%w: origin host %q is not %q or a subdomain", ErrRPIDNotAllowed, host, rpID)
	}
	// The registrable domain (eTLD+1) must match: evil.example.com is not an
	// acceptable origin for rpID github.com even if a crafted suffix matched.
	originReg, err1 := publicsuffix.EffectiveTLDPlusOne(host)
	rpReg, err2 := publicsuffix.EffectiveTLDPlusOne(rpID)
	if err1 != nil || err2 != nil || originReg != rpReg {
		return fmt.Errorf("%w: registrable domains differ", ErrRPIDNotAllowed)
	}
	return nil
}

// ValidateRPIDName checks a relying party ID on its own, as system
// integrations (macOS AutoFill) receive an rpID without an origin. It
// accepts a multi-label DNS name or localhost and returns the normalized
// lower-case form.
func ValidateRPIDName(rpID string) (string, error) {
	rpID = strings.ToLower(strings.TrimSpace(rpID))
	if rpID == "" || strings.HasSuffix(rpID, ".") || strings.HasPrefix(rpID, ".") {
		return "", fmt.Errorf("%w: malformed rpID", ErrRPIDNotAllowed)
	}
	if strings.ContainsAny(rpID, "/:?#@[] ") || net.ParseIP(rpID) != nil {
		return "", fmt.Errorf("%w: rpID must be a domain name", ErrRPIDNotAllowed)
	}
	if rpID != "localhost" && !validDomainName(rpID) {
		return "", fmt.Errorf("%w: rpID must be a multi-label domain name", ErrRPIDNotAllowed)
	}
	return rpID, nil
}

func validDomainName(host string) bool {
	if host == "" || len(host) > 253 || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return false
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return false
	}
	for _, label := range labels {
		if label == "" || len(label) > 63 || strings.HasPrefix(label, "-") || strings.HasSuffix(label, "-") {
			return false
		}
		for i := range len(label) {
			c := label[i]
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	return true
}

func validateClientData(raw []byte, wantType string, challenge []byte, origin, rpID string) error {
	var cd ClientData
	if err := json.Unmarshal(raw, &cd); err != nil {
		return fmt.Errorf("%w: %w", ErrClientDataInvalid, err)
	}
	if cd.Type != wantType {
		return fmt.Errorf("%w: type %q, want %q", ErrClientDataInvalid, cd.Type, wantType)
	}
	got, err := DecodeBase64URL(cd.Challenge)
	if err != nil {
		return fmt.Errorf("%w: challenge is not base64url", ErrClientDataInvalid)
	}
	if len(got) != len(challenge) || subtle.ConstantTimeCompare(got, challenge) != 1 {
		return ErrChallengeMismatch
	}
	if err := ValidateRPID(rpID, cd.Origin); err != nil {
		return err
	}
	if !sameOrigin(cd.Origin, origin) {
		return fmt.Errorf("%w: client data origin differs from the request", ErrOriginNotAllowed)
	}
	return nil
}

func sameOrigin(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	if errA != nil || errB != nil {
		return false
	}
	return strings.EqualFold(ua.Scheme, ub.Scheme) &&
		strings.EqualFold(ua.Hostname(), ub.Hostname()) &&
		effectivePort(ua) == effectivePort(ub)
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

// RegistrationOptions carries the relying party's registration request and
// the local user-verification outcome.
type RegistrationOptions struct {
	RPID               string
	Origin             string
	Challenge          []byte
	UserHandle         []byte
	UserName           string
	UserDisplayName    string
	RPName             string
	Algorithm          int64 // 0 means ES256
	UserVerified       bool
	RequireUV          bool
	Discoverable       bool
	ExcludeCredentials [][]byte
}

// Registration is a newly created passkey credential. PrivateKeyPKCS8 is the
// secret key material and must stay in memory; callers should clear it and
// never log it.
type Registration struct {
	CredentialID       []byte
	CredentialIDString string
	AttestationObject  []byte
	AuthenticatorData  []byte
	ClientDataJSON     []byte
	PublicKeySPKI      []byte
	PrivateKeyPKCS8    []byte
	Algorithm          int64
	KeyAlgorithm       string
	KeyCurve           string
	SignCount          uint32
	UserHandle         []byte
	UserVerified       bool
	Discoverable       bool
}

// MakeCredential creates a new ES256/ES384/ES512 credential and an
// attestation object in the "none" format. It validates the relying party
// and origin before generating any key material.
func MakeCredential(opts RegistrationOptions) (Registration, error) {
	if err := ValidateRPID(opts.RPID, opts.Origin); err != nil {
		return Registration{}, err
	}
	if len(opts.Challenge) == 0 {
		return Registration{}, fmt.Errorf("%w: empty challenge", ErrClientDataInvalid)
	}
	if opts.RequireUV && !opts.UserVerified {
		return Registration{}, ErrUserVerificationRequired
	}
	clientData, err := ClientDataJSON(clientDataTypeCreate, opts.Challenge, opts.Origin)
	if err != nil {
		return Registration{}, err
	}
	return buildRegistration(opts.RPID, opts.UserHandle, opts.Algorithm, opts.UserVerified, opts.Discoverable, opts.ExcludeCredentials, clientData)
}

// RegistrationHashOptions is a registration request from a system extension
// (macOS AutoFill) that receives only the client data hash rather than the
// clientDataJSON and origin. The relying party ID is still validated, and
// no key material is generated before every check passes.
type RegistrationHashOptions struct {
	RPID               string
	ClientDataHash     []byte
	UserHandle         []byte
	Algorithm          int64 // 0 means ES256
	UserVerified       bool
	RequireUV          bool
	Discoverable       bool
	ExcludeCredentials [][]byte
}

// MakeCredentialForClientDataHash creates a credential for a system WebAuthn
// extension that is handed the client data hash. The attestation is "none",
// which does not embed the client data, so the returned ClientDataJSON is
// nil and the caller completes the system request with the attestation and
// credential ID.
func MakeCredentialForClientDataHash(opts RegistrationHashOptions) (Registration, error) {
	if len(opts.ClientDataHash) != sha256.Size {
		return Registration{}, fmt.Errorf("%w: client data hash must be SHA-256", ErrClientDataInvalid)
	}
	if opts.RequireUV && !opts.UserVerified {
		return Registration{}, ErrUserVerificationRequired
	}
	return buildRegistration(opts.RPID, opts.UserHandle, opts.Algorithm, opts.UserVerified, opts.Discoverable, opts.ExcludeCredentials, nil)
}

func buildRegistration(rpID string, userHandle []byte, algID int64, userVerified, discoverable bool, exclude [][]byte, clientData []byte) (Registration, error) {
	rpID, err := ValidateRPIDName(rpID)
	if err != nil {
		return Registration{}, err
	}
	if len(userHandle) == 0 || len(userHandle) > 64 {
		return Registration{}, ErrInvalidUserHandle
	}
	if algID == 0 {
		algID = AlgES256
	}
	alg, ok := AlgorithmByID(algID)
	if !ok {
		return Registration{}, fmt.Errorf("%w: COSE alg %d", ErrUnsupportedAlgorithm, algID)
	}
	credentialID, err := NewCredentialID()
	if err != nil {
		return Registration{}, err
	}
	if containsCredential(exclude, credentialID) {
		return Registration{}, ErrCredentialExcluded
	}
	pkcs8, pub, coseKey, err := GenerateKey(alg)
	if err != nil {
		return Registration{}, err
	}
	spki, err := PublicKeySPKI(pub)
	if err != nil {
		clear(pkcs8)
		return Registration{}, err
	}
	authData := buildAttestedAuthData(rpID, alg, credentialID, coseKey, userVerified)
	attestation, err := encodeCBOR(cborMap{entries: []cborEntry{
		{key: "fmt", value: "none"},
		{key: "attStmt", value: cborMap{}},
		{key: "authData", value: authData},
	}})
	if err != nil {
		clear(pkcs8)
		return Registration{}, err
	}
	return Registration{
		CredentialID:       credentialID,
		CredentialIDString: FormatCredentialID(credentialID),
		AttestationObject:  attestation,
		AuthenticatorData:  authData,
		ClientDataJSON:     clientData,
		PublicKeySPKI:      spki,
		PrivateKeyPKCS8:    pkcs8,
		Algorithm:          alg.ID,
		KeyAlgorithm:       alg.KeyAlgorithm,
		KeyCurve:           alg.KeyCurve,
		SignCount:          0,
		UserHandle:         append([]byte(nil), userHandle...),
		UserVerified:       userVerified,
		Discoverable:       discoverable,
	}, nil
}

// RPIDHash is SHA-256 of the lower-cased relying party ID, the first 32
// bytes of WebAuthn authenticator data.
func RPIDHash(rpID string) [32]byte {
	return sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(rpID))))
}

func buildAttestedAuthData(rpID string, alg Algorithm, credentialID, coseKey []byte, uv bool) []byte {
	rpHash := RPIDHash(rpID)
	flags := FlagUP | FlagBE | FlagBS | FlagAT
	if uv {
		flags |= FlagUV
	}
	authData := make([]byte, 0, 37+16+2+len(credentialID)+len(coseKey))
	authData = append(authData, rpHash[:]...)
	authData = append(authData, flags)
	authData = binary.BigEndian.AppendUint32(authData, 0)
	authData = append(authData, AAGUID[:]...)
	// Credential IDs this app creates are 16-byte UUIDs; clamp to the CBOR
	// two-byte length field so malformed stored IDs can never truncate it.
	idLen := min(len(credentialID), 0xffff)
	authData = binary.BigEndian.AppendUint16(authData, uint16(idLen)) //nolint:gosec // clamped above
	authData = append(authData, credentialID[:idLen]...)
	authData = append(authData, coseKey...)
	return authData
}

// VerifyRegistrationOptions are the relying party's checks for a
// registration response.
type VerifyRegistrationOptions struct {
	RPID                    string
	Origin                  string
	Challenge               []byte
	RequireUserVerification bool
	ExpectedCredentialID    []byte
	ExcludeCredentials      [][]byte
}

// VerifiedRegistration is the result of checking a registration response.
type VerifiedRegistration struct {
	CredentialID   []byte
	PublicKey      *ecdsa.PublicKey
	PublicKeySPKI  []byte
	Algorithm      int64
	KeyAlgorithm   string
	KeyCurve       string
	SignCount      uint32
	AAGUID         [16]byte
	UserVerified   bool
	BackupEligible bool
	BackupState    bool
}

// VerifyRegistration validates a WebAuthn registration response the way a
// relying party does: client data (type, challenge, origin/rpID), attestation
// statement (none), authenticator data flags and RP ID hash, credential ID,
// and the COSE public key.
func VerifyRegistration(attestationObject, clientDataJSON []byte, opts VerifyRegistrationOptions) (VerifiedRegistration, error) {
	if err := ValidateRPID(opts.RPID, opts.Origin); err != nil {
		return VerifiedRegistration{}, err
	}
	if err := validateClientData(clientDataJSON, clientDataTypeCreate, opts.Challenge, opts.Origin, opts.RPID); err != nil {
		return VerifiedRegistration{}, err
	}
	att, err := decodeCBORAll(attestationObject)
	if err != nil {
		return VerifiedRegistration{}, fmt.Errorf("%w: %w", ErrInvalidAttestation, err)
	}
	attMap, ok := att.(cborMap)
	if !ok {
		return VerifiedRegistration{}, fmt.Errorf("%w: attestation is not a map", ErrInvalidAttestation)
	}
	fmtRaw, _ := attMap.getString("fmt")
	if fmtName, _ := fmtRaw.(string); fmtName != "none" {
		return VerifiedRegistration{}, fmt.Errorf("%w: unsupported attestation format %v", ErrInvalidAttestation, fmtRaw)
	}
	stmtRaw, _ := attMap.getString("attStmt")
	stmt, ok := stmtRaw.(cborMap)
	if !ok || len(stmt.entries) != 0 {
		return VerifiedRegistration{}, fmt.Errorf("%w: none attestation must have an empty statement", ErrInvalidAttestation)
	}
	authDataRaw, _ := attMap.getString("authData")
	authData, ok := authDataRaw.([]byte)
	if !ok {
		return VerifiedRegistration{}, fmt.Errorf("%w: missing authenticator data", ErrInvalidAttestation)
	}
	if len(authData) < 37 {
		return VerifiedRegistration{}, ErrInvalidAuthenticatorData
	}
	rpHash := RPIDHash(opts.RPID)
	if subtle.ConstantTimeCompare(authData[:32], rpHash[:]) != 1 {
		return VerifiedRegistration{}, fmt.Errorf("%w: RP ID hash mismatch", ErrInvalidAuthenticatorData)
	}
	flags := authData[32]
	if flags&FlagUP == 0 {
		return VerifiedRegistration{}, ErrUserPresenceRequired
	}
	userVerified := flags&FlagUV != 0
	if opts.RequireUserVerification && !userVerified {
		return VerifiedRegistration{}, ErrUserVerificationRequired
	}
	if flags&FlagAT == 0 {
		return VerifiedRegistration{}, fmt.Errorf("%w: missing attested credential data", ErrInvalidAuthenticatorData)
	}
	if flags&FlagED != 0 {
		return VerifiedRegistration{}, fmt.Errorf("%w: extension data is not supported", ErrInvalidAuthenticatorData)
	}
	signCount := binary.BigEndian.Uint32(authData[33:37])
	rest := authData[37:]
	if len(rest) < 18 {
		return VerifiedRegistration{}, ErrInvalidAuthenticatorData
	}
	var aaguid [16]byte
	copy(aaguid[:], rest[:16])
	credLen := int(binary.BigEndian.Uint16(rest[16:18]))
	rest = rest[18:]
	if credLen == 0 || credLen > len(rest) {
		return VerifiedRegistration{}, ErrInvalidAuthenticatorData
	}
	credentialID := append([]byte(nil), rest[:credLen]...)
	rest = rest[credLen:]
	pub, alg, consumed, err := ParseCOSEPublicKey(rest)
	if err != nil {
		return VerifiedRegistration{}, fmt.Errorf("%w: %w", ErrInvalidAttestation, err)
	}
	if consumed != len(rest) {
		return VerifiedRegistration{}, fmt.Errorf("%w: trailing bytes after credential public key", ErrInvalidAuthenticatorData)
	}
	if len(opts.ExpectedCredentialID) > 0 && !credentialIDsEqual(credentialID, opts.ExpectedCredentialID) {
		return VerifiedRegistration{}, ErrCredentialIDMismatch
	}
	if containsCredential(opts.ExcludeCredentials, credentialID) {
		return VerifiedRegistration{}, ErrCredentialExcluded
	}
	spki, err := PublicKeySPKI(pub)
	if err != nil {
		return VerifiedRegistration{}, err
	}
	return VerifiedRegistration{
		CredentialID:   credentialID,
		PublicKey:      pub,
		PublicKeySPKI:  spki,
		Algorithm:      alg.ID,
		KeyAlgorithm:   alg.KeyAlgorithm,
		KeyCurve:       alg.KeyCurve,
		SignCount:      signCount,
		AAGUID:         aaguid,
		UserVerified:   userVerified,
		BackupEligible: flags&FlagBE != 0,
		BackupState:    flags&FlagBS != 0,
	}, nil
}

// AuthenticatorCredential is the stored credential material an assertion is
// made with. PrivateKeyPKCS8 is only held in memory.
type AuthenticatorCredential struct {
	CredentialID    []byte
	RPID            string
	UserHandle      []byte
	PrivateKeyPKCS8 []byte
	SignCount       uint32
	Algorithm       int64 // 0 derives it from the private key
	Discoverable    bool
}

// AssertionOptions carries the relying party's assertion request and the
// local user-verification outcome.
type AssertionOptions struct {
	RPID             string
	Origin           string
	Challenge        []byte
	UserVerified     bool
	RequireUV        bool
	AllowCredentials [][]byte
	UserHandle       []byte
}

// Assertion is a passkey assertion ready for the relying party.
type Assertion struct {
	CredentialID       []byte
	CredentialIDString string
	AuthenticatorData  []byte
	Signature          []byte
	UserHandle         []byte
	ClientDataJSON     []byte
	SignCount          uint32
	UserVerified       bool
}

// MakeAssertion signs an assertion with the stored credential. It checks the
// relying party, allowed credential list, user handle, and user verification
// before touching the private key. The signature counter advances only when
// it was already non-zero, matching Bitwarden's synced passkey behavior.
func MakeAssertion(opts AssertionOptions, cred AuthenticatorCredential) (Assertion, error) {
	if err := ValidateRPID(opts.RPID, opts.Origin); err != nil {
		return Assertion{}, err
	}
	if len(opts.Challenge) == 0 {
		return Assertion{}, fmt.Errorf("%w: empty challenge", ErrClientDataInvalid)
	}
	if !strings.EqualFold(strings.TrimSpace(cred.RPID), strings.TrimSpace(opts.RPID)) {
		return Assertion{}, ErrRPIDMismatch
	}
	if len(cred.CredentialID) == 0 {
		return Assertion{}, ErrCredentialNotFound
	}
	if len(opts.AllowCredentials) > 0 && !containsCredential(opts.AllowCredentials, cred.CredentialID) {
		return Assertion{}, ErrCredentialNotFound
	}
	if len(opts.UserHandle) > 0 && subtle.ConstantTimeCompare(opts.UserHandle, cred.UserHandle) != 1 {
		return Assertion{}, ErrUserHandleMismatch
	}
	if opts.RequireUV && !opts.UserVerified {
		return Assertion{}, ErrUserVerificationRequired
	}
	if len(cred.PrivateKeyPKCS8) == 0 {
		return Assertion{}, errors.New("webauthn: credential has no private key")
	}
	pub, keyAlg, err := PublicKeyFromPrivateKey(cred.PrivateKeyPKCS8)
	if err != nil {
		return Assertion{}, err
	}
	_ = pub
	alg := keyAlg
	if cred.Algorithm != 0 {
		want, ok := AlgorithmByID(cred.Algorithm)
		if !ok || want.ID != alg.ID {
			return Assertion{}, ErrUnsupportedAlgorithm
		}
		alg = want
	}
	if cred.UserHandle == nil {
		cred.UserHandle = []byte{}
	}
	clientData, err := ClientDataJSON(clientDataTypeGet, opts.Challenge, opts.Origin)
	if err != nil {
		return Assertion{}, err
	}
	counter := cred.SignCount
	if counter > 0 {
		if counter == ^uint32(0) {
			return Assertion{}, errors.New("webauthn: signature counter overflow")
		}
		counter++
	}
	rpHash := RPIDHash(opts.RPID)
	flags := FlagUP | FlagBE | FlagBS
	if opts.UserVerified {
		flags |= FlagUV
	}
	authData := make([]byte, 37)
	copy(authData[:32], rpHash[:])
	authData[32] = flags
	binary.BigEndian.PutUint32(authData[33:37], counter)
	clientHash := sha256.Sum256(clientData)
	toSign := append(append([]byte(nil), authData...), clientHash[:]...)
	sig, err := Sign(cred.PrivateKeyPKCS8, toSign, alg)
	clear(toSign)
	if err != nil {
		return Assertion{}, err
	}
	return Assertion{
		CredentialID:       append([]byte(nil), cred.CredentialID...),
		CredentialIDString: FormatCredentialID(cred.CredentialID),
		AuthenticatorData:  authData,
		Signature:          sig,
		UserHandle:         append([]byte(nil), cred.UserHandle...),
		ClientDataJSON:     clientData,
		SignCount:          counter,
		UserVerified:       opts.UserVerified,
	}, nil
}

// VerifyAssertionOptions are the relying party's checks for an assertion.
type VerifyAssertionOptions struct {
	RPID                    string
	Origin                  string
	Challenge               []byte
	RequireUserVerification bool
	AllowCredentials        [][]byte
	UserHandle              []byte
	StoredSignCount         uint32
	PublicKeySPKI           []byte
}

// VerifiedAssertion is the result of checking an assertion.
type VerifiedAssertion struct {
	CredentialID []byte
	UserHandle   []byte
	SignCount    uint32
	UserVerified bool
}

// VerifyAssertion validates an assertion as a relying party: client data,
// authenticator data flags/rpID hash, credential and user handle, signature
// counter monotonicity, and the ECDSA signature over authenticatorData ||
// SHA-256(clientDataJSON).
func VerifyAssertion(assertion Assertion, opts VerifyAssertionOptions) (VerifiedAssertion, error) {
	if err := ValidateRPID(opts.RPID, opts.Origin); err != nil {
		return VerifiedAssertion{}, err
	}
	if err := validateClientData(assertion.ClientDataJSON, clientDataTypeGet, opts.Challenge, opts.Origin, opts.RPID); err != nil {
		return VerifiedAssertion{}, err
	}
	if len(opts.AllowCredentials) > 0 && !containsCredential(opts.AllowCredentials, assertion.CredentialID) {
		return VerifiedAssertion{}, ErrCredentialNotFound
	}
	if len(opts.UserHandle) > 0 && subtle.ConstantTimeCompare(opts.UserHandle, assertion.UserHandle) != 1 {
		return VerifiedAssertion{}, ErrUserHandleMismatch
	}
	if len(assertion.AuthenticatorData) < 37 {
		return VerifiedAssertion{}, ErrInvalidAuthenticatorData
	}
	rpHash := RPIDHash(opts.RPID)
	if subtle.ConstantTimeCompare(assertion.AuthenticatorData[:32], rpHash[:]) != 1 {
		return VerifiedAssertion{}, fmt.Errorf("%w: RP ID hash mismatch", ErrInvalidAuthenticatorData)
	}
	flags := assertion.AuthenticatorData[32]
	if flags&FlagUP == 0 {
		return VerifiedAssertion{}, ErrUserPresenceRequired
	}
	if flags&FlagED != 0 || len(assertion.AuthenticatorData) != 37 {
		return VerifiedAssertion{}, fmt.Errorf("%w: unexpected assertion authenticator data", ErrInvalidAuthenticatorData)
	}
	userVerified := flags&FlagUV != 0
	if opts.RequireUserVerification && !userVerified {
		return VerifiedAssertion{}, ErrUserVerificationRequired
	}
	newCount := binary.BigEndian.Uint32(assertion.AuthenticatorData[33:37])
	if opts.StoredSignCount != 0 && newCount <= opts.StoredSignCount {
		return VerifiedAssertion{}, ErrSignCount
	}
	if len(opts.PublicKeySPKI) == 0 {
		return VerifiedAssertion{}, errors.New("webauthn: no public key to verify with")
	}
	pub, alg, err := ParsePublicKeySPKI(opts.PublicKeySPKI)
	if err != nil {
		return VerifiedAssertion{}, err
	}
	clientHash := sha256.Sum256(assertion.ClientDataJSON)
	signed := append(append([]byte(nil), assertion.AuthenticatorData...), clientHash[:]...)
	defer clear(signed)
	if err := Verify(pub, alg, signed, assertion.Signature); err != nil {
		return VerifiedAssertion{}, err
	}
	return VerifiedAssertion{
		CredentialID: append([]byte(nil), assertion.CredentialID...),
		UserHandle:   append([]byte(nil), assertion.UserHandle...),
		SignCount:    newCount,
		UserVerified: userVerified,
	}, nil
}

// NewCredentialID generates a random 16-byte UUIDv4 credential ID, which is
// the raw form Bitwarden's fido2Credentials store as a UUID string.
func NewCredentialID() ([]byte, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	return b, nil
}

// ParseCredentialID turns a stored Bitwarden credentialId into raw bytes: a
// standard UUID string, or a "b64." prefixed base64url value for credentials
// created by other clients.
func ParseCredentialID(stored string) ([]byte, error) {
	stored = strings.TrimSpace(stored)
	if strings.HasPrefix(stored, "b64.") {
		b, err := DecodeBase64URL(stored[4:])
		if err != nil || len(b) == 0 {
			return nil, fmt.Errorf("%w: malformed credential ID", ErrCredentialNotFound)
		}
		return b, nil
	}
	clean := strings.ReplaceAll(stored, "-", "")
	if len(clean) != 32 {
		return nil, fmt.Errorf("%w: malformed credential ID", ErrCredentialNotFound)
	}
	b, err := hex.DecodeString(clean)
	if err != nil || len(b) != 16 {
		return nil, fmt.Errorf("%w: malformed credential ID", ErrCredentialNotFound)
	}
	return b, nil
}

// FormatCredentialID writes raw 16-byte credential IDs as lower-case UUID
// strings, which is how Bitwarden stores newly created passkeys. Other
// lengths use the "b64." base64url form Bitwarden reads.
func FormatCredentialID(raw []byte) string {
	if len(raw) == 16 {
		h := hex.EncodeToString(raw)
		return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
	}
	return "b64." + base64.RawURLEncoding.EncodeToString(raw)
}

func credentialIDsEqual(a, b []byte) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare(a, b) == 1
}

func containsCredential(list [][]byte, id []byte) bool {
	for _, c := range list {
		if credentialIDsEqual(c, id) {
			return true
		}
	}
	return false
}

// ParsePublicKeyFromPrivateKey is a convenience for tests and callers that
// hold only the stored PKCS#8 key.
func ParsePublicKeyFromPrivateKey(pkcs8 []byte) (*ecdsa.PublicKey, []byte, error) {
	pub, _, err := PublicKeyFromPrivateKey(pkcs8)
	if err != nil {
		return nil, nil, err
	}
	spki, err := PublicKeySPKI(pub)
	if err != nil {
		return nil, nil, err
	}
	return pub, spki, nil
}

// RandomChallenge returns 32 random bytes for a local registration or
// assertion request.
func RandomChallenge() ([]byte, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	return b, err
}

// TimeFormat is the ISO 8601 form Bitwarden stores in creationDate.
func TimeFormat(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// ParseTime parses a creationDate written by Bitwarden or this app.
func ParseTime(s string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.000Z", "2006-01-02T15:04:05Z"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
