package webauthn

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
)

// COSE algorithm identifiers used by WebAuthn (RFC 9053 / IANA COSE).
const (
	AlgES256 int64 = -7
	AlgES384 int64 = -35
	AlgES512 int64 = -36
)

// Algorithm describes one supported credential key type and how Bitwarden
// names it in fido2Credentials.
type Algorithm struct {
	ID           int64
	Name         string // "ES256", ...
	KeyAlgorithm string // Bitwarden's keyAlgorithm: "ECDSA"
	KeyCurve     string // Bitwarden's keyCurve: "P-256", ...
	COSECurve    int64  // COSE crv: 1, 2, 3
	Curve        elliptic.Curve
	Hash         crypto.Hash
	CoordLen     int
}

var algorithms = []Algorithm{
	{ID: AlgES256, Name: "ES256", KeyAlgorithm: "ECDSA", KeyCurve: "P-256", COSECurve: 1, Curve: elliptic.P256(), Hash: crypto.SHA256, CoordLen: 32},
	{ID: AlgES384, Name: "ES384", KeyAlgorithm: "ECDSA", KeyCurve: "P-384", COSECurve: 2, Curve: elliptic.P384(), Hash: crypto.SHA384, CoordLen: 48},
	{ID: AlgES512, Name: "ES512", KeyAlgorithm: "ECDSA", KeyCurve: "P-521", COSECurve: 3, Curve: elliptic.P521(), Hash: crypto.SHA512, CoordLen: 66},
}

// ErrUnsupportedAlgorithm reports a COSE algorithm or curve this app cannot
// create or verify credentials for.
var ErrUnsupportedAlgorithm = errors.New("webauthn: unsupported algorithm or curve")

// AlgorithmByID returns the algorithm for a COSE identifier.
func AlgorithmByID(id int64) (Algorithm, bool) {
	for _, a := range algorithms {
		if a.ID == id {
			return a, true
		}
	}
	return Algorithm{}, false
}

// AlgorithmByCurve returns the algorithm for a Bitwarden keyCurve name.
func AlgorithmByCurve(curve string) (Algorithm, bool) {
	for _, a := range algorithms {
		if a.KeyCurve == curve {
			return a, true
		}
	}
	return Algorithm{}, false
}

// AlgorithmByPublicKey returns the algorithm matching an ECDSA key's curve.
func AlgorithmByPublicKey(pub *ecdsa.PublicKey) (Algorithm, bool) {
	if pub == nil {
		return Algorithm{}, false
	}
	for _, a := range algorithms {
		if a.Curve == pub.Curve {
			return a, true
		}
	}
	return Algorithm{}, false
}

// GenerateKey makes a new ECDSA key pair, returning its PKCS#8 DER private
// key, public key and CTAP2-canonical COSE public key. The caller owns the
// returned slices and should clear the private key when finished.
func GenerateKey(alg Algorithm) (pkcs8 []byte, pub *ecdsa.PublicKey, coseKey []byte, err error) {
	priv, err := ecdsa.GenerateKey(alg.Curve, rand.Reader)
	if err != nil {
		return nil, nil, nil, err
	}
	pkcs8, err = x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return nil, nil, nil, err
	}
	coseKey, err = EncodeCOSEPublicKey(&priv.PublicKey, alg)
	if err != nil {
		clear(pkcs8)
		return nil, nil, nil, err
	}
	return pkcs8, &priv.PublicKey, coseKey, nil
}

// PublicKeyFromPrivateKey parses a PKCS#8 ECDSA private key and returns its
// public key and algorithm.
func PublicKeyFromPrivateKey(pkcs8 []byte) (*ecdsa.PublicKey, Algorithm, error) {
	key, err := x509.ParsePKCS8PrivateKey(pkcs8)
	if err != nil {
		return nil, Algorithm{}, fmt.Errorf("webauthn: parse PKCS#8 key: %w", err)
	}
	priv, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, Algorithm{}, fmt.Errorf("%w: %T", ErrUnsupportedAlgorithm, key)
	}
	alg, ok := AlgorithmByPublicKey(&priv.PublicKey)
	if !ok {
		return nil, Algorithm{}, ErrUnsupportedAlgorithm
	}
	return &priv.PublicKey, alg, nil
}

// PublicKeySPKI encodes an ECDSA public key as SubjectPublicKeyInfo DER.
func PublicKeySPKI(pub *ecdsa.PublicKey) ([]byte, error) {
	return x509.MarshalPKIXPublicKey(pub)
}

// ParsePublicKeySPKI parses a SubjectPublicKeyInfo ECDSA public key.
func ParsePublicKeySPKI(spki []byte) (*ecdsa.PublicKey, Algorithm, error) {
	key, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		return nil, Algorithm{}, fmt.Errorf("webauthn: parse public key: %w", err)
	}
	pub, ok := key.(*ecdsa.PublicKey)
	if !ok {
		return nil, Algorithm{}, fmt.Errorf("%w: %T", ErrUnsupportedAlgorithm, key)
	}
	alg, ok := AlgorithmByPublicKey(pub)
	if !ok {
		return nil, Algorithm{}, ErrUnsupportedAlgorithm
	}
	return pub, alg, nil
}

// EncodeCOSEPublicKey encodes an EC2 public key in the canonical CBOR map
// order WebAuthn requires ({1:2, 3:-alg, -1:crv, -2:x, -3:y}).
func EncodeCOSEPublicKey(pub *ecdsa.PublicKey, alg Algorithm) ([]byte, error) {
	if pub == nil {
		return nil, errors.New("webauthn: invalid ECDSA public key")
	}
	keyAlg, ok := AlgorithmByPublicKey(pub)
	if !ok || keyAlg.ID != alg.ID {
		return nil, ErrUnsupportedAlgorithm
	}
	uncompressed, err := pub.Bytes()
	if err != nil || len(uncompressed) != 1+2*alg.CoordLen || uncompressed[0] != 0x04 {
		return nil, errors.New("webauthn: invalid ECDSA public key")
	}
	x := uncompressed[1 : 1+alg.CoordLen]
	y := uncompressed[1+alg.CoordLen:]
	m := cborMap{entries: []cborEntry{
		{key: int64(1), value: int64(2)},       // kty: EC2
		{key: int64(3), value: alg.ID},         // alg
		{key: int64(-1), value: alg.COSECurve}, // crv
		{key: int64(-2), value: x},             // x
		{key: int64(-3), value: y},             // y
	}}
	return encodeCBOR(m)
}

// ParseCOSEPublicKey decodes a COSE EC2 public key and returns the key, the
// matching algorithm, and the bytes consumed.
func ParseCOSEPublicKey(data []byte) (*ecdsa.PublicKey, Algorithm, int, error) {
	v, n, err := decodeCBOR(data)
	if err != nil {
		return nil, Algorithm{}, 0, err
	}
	m, ok := v.(cborMap)
	if !ok {
		return nil, Algorithm{}, 0, errors.New("webauthn: COSE key is not a map")
	}
	ktyRaw, ok := m.getInt(1)
	if !ok {
		return nil, Algorithm{}, 0, errors.New("webauthn: COSE key has no kty")
	}
	if kty := asInt64(ktyRaw); kty != 2 {
		return nil, Algorithm{}, 0, fmt.Errorf("%w: COSE key type %v", ErrUnsupportedAlgorithm, ktyRaw)
	}
	algRaw, ok := m.getInt(3)
	if !ok {
		return nil, Algorithm{}, 0, errors.New("webauthn: COSE key has no alg")
	}
	algID := asInt64(algRaw)
	alg, ok := AlgorithmByID(algID)
	if !ok {
		return nil, Algorithm{}, 0, fmt.Errorf("%w: COSE alg %d", ErrUnsupportedAlgorithm, algID)
	}
	crvRaw, ok := m.getInt(-1)
	if !ok || asInt64(crvRaw) != alg.COSECurve {
		return nil, Algorithm{}, 0, fmt.Errorf("%w: COSE curve does not match %s", ErrUnsupportedAlgorithm, alg.Name)
	}
	x, ok := m.getInt(-2)
	if !ok {
		return nil, Algorithm{}, 0, errors.New("webauthn: COSE key has no x coordinate")
	}
	y, ok := m.getInt(-3)
	if !ok {
		return nil, Algorithm{}, 0, errors.New("webauthn: COSE key has no y coordinate")
	}
	xb, ok1 := x.([]byte)
	yb, ok2 := y.([]byte)
	if !ok1 || !ok2 || len(xb) != alg.CoordLen || len(yb) != alg.CoordLen {
		return nil, Algorithm{}, 0, errors.New("webauthn: COSE key coordinates have the wrong length")
	}
	uncompressed := make([]byte, 0, 1+len(xb)+len(yb))
	uncompressed = append(uncompressed, 0x04)
	uncompressed = append(uncompressed, xb...)
	uncompressed = append(uncompressed, yb...)
	pub, err := ecdsa.ParseUncompressedPublicKey(alg.Curve, uncompressed)
	if err != nil {
		return nil, Algorithm{}, 0, errors.New("webauthn: COSE key is not on its curve")
	}
	return pub, alg, n, nil
}

func asInt64(v any) int64 {
	n, _ := v.(int64)
	return n
}

func hashFor(alg Algorithm, data []byte) ([]byte, error) {
	switch alg.Hash {
	case crypto.SHA256:
		sum := sha256.Sum256(data)
		return sum[:], nil
	case crypto.SHA384:
		sum := sha512.Sum384(data)
		return sum[:], nil
	case crypto.SHA512:
		sum := sha512.Sum512(data)
		return sum[:], nil
	}
	return nil, ErrUnsupportedAlgorithm
}

// Sign signs data with a PKCS#8 ECDSA private key and returns an ASN.1 DER
// signature, as WebAuthn assertions carry.
func Sign(pkcs8, data []byte, alg Algorithm) ([]byte, error) {
	key, err := x509.ParsePKCS8PrivateKey(pkcs8)
	if err != nil {
		return nil, fmt.Errorf("webauthn: parse signing key: %w", err)
	}
	priv, ok := key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, ErrUnsupportedAlgorithm
	}
	if keyAlg, ok := AlgorithmByPublicKey(&priv.PublicKey); !ok || keyAlg.ID != alg.ID {
		return nil, ErrUnsupportedAlgorithm
	}
	digest, err := hashFor(alg, data)
	if err != nil {
		return nil, err
	}
	return ecdsa.SignASN1(rand.Reader, priv, digest)
}

// Verify checks an ASN.1 DER ECDSA signature over data with a public key.
func Verify(pub *ecdsa.PublicKey, alg Algorithm, data, sig []byte) error {
	if pub == nil {
		return errors.New("webauthn: no public key")
	}
	digest, err := hashFor(alg, data)
	if err != nil {
		return err
	}
	if !ecdsa.VerifyASN1(pub, digest, sig) {
		return ErrInvalidSignature
	}
	return nil
}

// EncodeBase64URL encodes bytes the way WebAuthn and Bitwarden store them:
// base64url without padding.
func EncodeBase64URL(b []byte) string {
	return base64.RawURLEncoding.EncodeToString(b)
}

// DecodeBase64URL decodes base64url with or without padding.
func DecodeBase64URL(s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	if b, err := base64.RawURLEncoding.DecodeString(s); err == nil {
		return b, nil
	}
	return base64.URLEncoding.DecodeString(s)
}
