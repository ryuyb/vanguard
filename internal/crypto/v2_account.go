package crypto

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"fmt"
	"strings"
)

// SignatureAlgorithmMLDSA44 is the Vaultwarden / Bitwarden wire identifier
// for ML-DSA-44 account signature key pairs.
const SignatureAlgorithmMLDSA44 = "mldsa44"

// SecurityVersionV2 is the attested security state version for V2 accounts.
const SecurityVersionV2 = 2

// V2AccountBundle holds the freshly generated cryptographic material needed
// to register a Bitwarden / Vaultwarden V2 account.
type V2AccountBundle struct {
	UserKey                *SymmetricKey
	UserKeyID              string
	WrappedUserKey         string
	MasterPasswordHash     string
	WrappedPrivateKey      string
	PublicKeySPKIB64       string
	SignedPublicKeyB64     string
	WrappedSigningKey      string
	VerifyingKeyCOSEB64    string
	SignatureAlgorithm     string
	SignedSecurityStateB64 string
	SecurityVersion        int
}

// Clear zeroes sensitive key material held in b.
func (b *V2AccountBundle) Clear() {
	if b == nil {
		return
	}
	b.UserKey.Clear()
	b.UserKey = nil
}

// NewV2AccountKeys generates a fresh V2 account cryptographic state:
//   - an XAES-256-GCM UserKey wrapped as Type 2 under the stretched master key
//   - an RSA-2048 key pair (PKCS#8 wrapped as Type 7 under UserKey + SPKI public key)
//   - an ML-DSA-44 SigningKey (COSE_Key wrapped as Type 7 under UserKey + verifying key)
//   - SignedPublicKey (COSE_Sign1, namespace 1) attesting the RSA SPKI public key
//   - SignedSecurityState (COSE_Sign1, namespace 2) attesting security version 2
func NewV2AccountKeys(password, email string, k KDFParams) (*V2AccountBundle, error) {
	normEmail := strings.ToLower(strings.TrimSpace(email))
	mk, err := DeriveMasterKey(password, normEmail, k)
	if err != nil {
		return nil, err
	}
	defer clear(mk)

	mpHash := MasterPasswordHash(mk, password)
	stretchEnc, stretchMac := StretchMasterKey(mk)
	defer clear(stretchEnc)
	defer clear(stretchMac)

	userKey, err := NewXAes256GCMKey()
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			userKey.Clear()
		}
	}()

	encodedUK, err := userKey.ToEncoded()
	if err != nil {
		return nil, err
	}
	defer clear(encodedUK)

	wrappedUK, err := EncryptBytes(encodedUK, stretchEnc, stretchMac)
	if err != nil {
		return nil, err
	}

	rsaPriv, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, fmt.Errorf("generate account RSA key: %w", err)
	}
	defer ZeroRSAPrivateKey(rsaPriv)

	pkcs8, err := x509.MarshalPKCS8PrivateKey(rsaPriv)
	if err != nil {
		return nil, fmt.Errorf("marshal account PKCS#8 private key: %w", err)
	}
	defer clear(pkcs8)

	spki, err := x509.MarshalPKIXPublicKey(&rsaPriv.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("marshal account SPKI public key: %w", err)
	}

	wrappedPriv, err := userKey.WrapPrivateKey(pkcs8)
	if err != nil {
		return nil, fmt.Errorf("wrap account private key: %w", err)
	}

	sk, err := NewMLDSA44SigningKey()
	if err != nil {
		return nil, fmt.Errorf("generate ML-DSA-44 signing key: %w", err)
	}
	defer sk.Clear()

	wrappedSK, err := userKey.WrapSigningKey(sk)
	if err != nil {
		return nil, fmt.Errorf("wrap ML-DSA-44 signing key: %w", err)
	}

	vkCOSE, err := sk.VerifyingKey().ToCOSE()
	if err != nil {
		return nil, fmt.Errorf("encode ML-DSA-44 verifying key: %w", err)
	}

	signedPub, err := sk.SignObject(SignedPublicKeyPayload{
		Algorithm:     PublicKeyAlgRSAOAEPSha1,
		ContentFormat: PublicKeyFormatSPKI,
		PublicKey:     spki,
	}, SigningNamespaceSignedPublicKey)
	if err != nil {
		return nil, fmt.Errorf("sign account public key: %w", err)
	}

	signedState, err := sk.SignObject(securityStatePayload{
		Version: SecurityVersionV2,
	}, SigningNamespaceSecurityState)
	if err != nil {
		return nil, fmt.Errorf("sign security state: %w", err)
	}

	ok = true
	return &V2AccountBundle{
		UserKey:                userKey,
		UserKeyID:              userKey.KeyIDHex(),
		WrappedUserKey:         wrappedUK,
		MasterPasswordHash:     mpHash,
		WrappedPrivateKey:      wrappedPriv,
		PublicKeySPKIB64:       b64(spki),
		SignedPublicKeyB64:     b64(signedPub),
		WrappedSigningKey:      wrappedSK,
		VerifyingKeyCOSEB64:    b64(vkCOSE),
		SignatureAlgorithm:     SignatureAlgorithmMLDSA44,
		SignedSecurityStateB64: b64(signedState),
		SecurityVersion:        SecurityVersionV2,
	}, nil
}
