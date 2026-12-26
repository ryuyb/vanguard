package crypto

import (
	"crypto/rand"
	"errors"
	"fmt"

	"github.com/cloudflare/circl/sign/mldsa/mldsa44"
	"github.com/fxamacker/cbor/v2"
)

// SigningNamespace separates Bitwarden COSE_Sign1 signatures by protocol domain
// (COSE protected header label -80000).
const (
	SigningNamespaceSignedPublicKey int64 = 1
	SigningNamespaceSecurityState   int64 = 2
)

// PublicKeyEncryptionAlgorithm matches Bitwarden's PublicKeyEncryptionAlgorithm enum.
const (
	PublicKeyAlgRSAOAEPSha1       uint8 = 0
	PublicKeyAlgMLKEM1024ECDHP384 uint8 = 1
)

// PublicKeyContentFormat matches Bitwarden's PublicKeyFormat enum in SignedPublicKeyMessage.
const (
	PublicKeyFormatSPKI    uint8 = 0
	PublicKeyFormatCOSEKey uint8 = 1
)

// SigningKey holds a Bitwarden V2 ML-DSA-44 signing key pair.
type SigningKey struct {
	KeyID [16]byte
	seed  [mldsa44.SeedSize]byte
	priv  *mldsa44.PrivateKey
	pub   *mldsa44.PublicKey
}

// VerifyingKey holds a Bitwarden V2 ML-DSA-44 public verifying key.
type VerifyingKey struct {
	KeyID [16]byte
	pub   *mldsa44.PublicKey
}

// NewMLDSA44SigningKey generates a fresh ML-DSA-44 signing key with a random
// 32-byte seed and 16-byte KeyID.
func NewMLDSA44SigningKey() (*SigningKey, error) {
	var seed [mldsa44.SeedSize]byte
	if _, err := rand.Read(seed[:]); err != nil {
		return nil, err
	}
	var kid [16]byte
	if _, err := rand.Read(kid[:]); err != nil {
		clear(seed[:])
		return nil, err
	}
	pub, priv := mldsa44.NewKeyFromSeed(&seed)
	return &SigningKey{
		KeyID: kid,
		seed:  seed,
		priv:  priv,
		pub:   pub,
	}, nil
}

// Clear zeroes the signing key seed in memory.
func (sk *SigningKey) Clear() {
	if sk == nil {
		return
	}
	clear(sk.seed[:])
	clear(sk.KeyID[:])
	sk.priv = nil
}

// VerifyingKey derives the matching public VerifyingKey from sk.
func (sk *SigningKey) VerifyingKey() *VerifyingKey {
	if sk == nil || sk.pub == nil {
		return nil
	}
	return &VerifyingKey{
		KeyID: sk.KeyID,
		pub:   sk.pub,
	}
}

// ToCOSE serializes sk as an untagged AKP COSE_Key (kty=7, alg=-48).
func (sk *SigningKey) ToCOSE() ([]byte, error) {
	if sk == nil || sk.pub == nil {
		return nil, errors.New("nil signing key")
	}
	pubBytes, err := sk.pub.MarshalBinary()
	if err != nil {
		return nil, err
	}
	m := map[int64]any{
		coseKeyParamKty:    coseKtyAKP,
		coseKeyParamKid:    sk.KeyID[:],
		coseKeyParamAlg:    coseAlgMLDSA44,
		coseKeyParamKeyOps: []int64{coseKeyOpSign},
		coseKeyParamK:      pubBytes,
		coseKeyParamPriv:   sk.seed[:],
	}
	return cborDetEncMode.Marshal(m)
}

// ToCOSE serializes vk as an untagged AKP COSE_Key (kty=7, alg=-48).
func (vk *VerifyingKey) ToCOSE() ([]byte, error) {
	if vk == nil || vk.pub == nil {
		return nil, errors.New("nil verifying key")
	}
	pubBytes, err := vk.pub.MarshalBinary()
	if err != nil {
		return nil, err
	}
	m := map[int64]any{
		coseKeyParamKty:    coseKtyAKP,
		coseKeyParamKid:    vk.KeyID[:],
		coseKeyParamAlg:    coseAlgMLDSA44,
		coseKeyParamKeyOps: []int64{coseKeyOpVerify},
		coseKeyParamK:      pubBytes,
	}
	return cborDetEncMode.Marshal(m)
}

// Thumbprint computes the RFC 9679 SHA-256 COSE Key Thumbprint for vk
// (AKP required parameters: kty=7, alg=-48, pub=-1).
func (vk *VerifyingKey) Thumbprint() ([32]byte, error) {
	if vk == nil || vk.pub == nil {
		return [32]byte{}, errors.New("nil verifying key")
	}
	pubBytes, err := vk.pub.MarshalBinary()
	if err != nil {
		return [32]byte{}, err
	}
	return coseThumbprintFromMap(map[int64]any{
		coseKeyParamKty: coseKtyAKP,
		coseKeyParamAlg: coseAlgMLDSA44,
		coseKeyParamK:   pubBytes,
	}), nil
}

// Thumbprint computes the RFC 9679 thumbprint of sk's public verifying key.
func (sk *SigningKey) Thumbprint() ([32]byte, error) {
	if sk == nil {
		return [32]byte{}, errors.New("nil signing key")
	}
	return sk.VerifyingKey().Thumbprint()
}

// ParseSigningKeyCOSE parses an untagged ML-DSA-44 AKP COSE_Key and expands
// its 32-byte seed into a usable SigningKey.
func ParseSigningKeyCOSE(coseBytes []byte) (*SigningKey, error) {
	var m map[int64]cbor.RawMessage
	if err := cborDecMode.Unmarshal(coseBytes, &m); err != nil {
		return nil, fmt.Errorf("decode signing COSE_Key: %w", err)
	}
	var kty, alg int64
	if rawKty, ok := m[coseKeyParamKty]; !ok || cborDecMode.Unmarshal(rawKty, &kty) != nil || kty != coseKtyAKP {
		return nil, errors.New("invalid signing COSE_Key kty")
	}
	if rawAlg, ok := m[coseKeyParamAlg]; !ok || cborDecMode.Unmarshal(rawAlg, &alg) != nil || alg != coseAlgMLDSA44 {
		return nil, errors.New("unsupported signing COSE_Key alg")
	}
	var kidBytes []byte
	if rawKid, ok := m[coseKeyParamKid]; !ok || cborDecMode.Unmarshal(rawKid, &kidBytes) != nil || len(kidBytes) != 16 {
		return nil, errors.New("invalid signing COSE_Key kid")
	}
	var seedBytes []byte
	if rawSeed, ok := m[coseKeyParamPriv]; !ok || cborDecMode.Unmarshal(rawSeed, &seedBytes) != nil || len(seedBytes) != mldsa44.SeedSize {
		return nil, errors.New("invalid ML-DSA-44 seed")
	}
	var seed [mldsa44.SeedSize]byte
	copy(seed[:], seedBytes)
	clear(seedBytes)

	var kid [16]byte
	copy(kid[:], kidBytes)
	pub, priv := mldsa44.NewKeyFromSeed(&seed)
	return &SigningKey{
		KeyID: kid,
		seed:  seed,
		priv:  priv,
		pub:   pub,
	}, nil
}

// ParseVerifyingKeyCOSE parses an untagged ML-DSA-44 AKP COSE_Key public key.
func ParseVerifyingKeyCOSE(coseBytes []byte) (*VerifyingKey, error) {
	var m map[int64]cbor.RawMessage
	if err := cborDecMode.Unmarshal(coseBytes, &m); err != nil {
		return nil, fmt.Errorf("decode verifying COSE_Key: %w", err)
	}
	var kty, alg int64
	if rawKty, ok := m[coseKeyParamKty]; !ok || cborDecMode.Unmarshal(rawKty, &kty) != nil || kty != coseKtyAKP {
		return nil, errors.New("invalid verifying COSE_Key kty")
	}
	if rawAlg, ok := m[coseKeyParamAlg]; !ok || cborDecMode.Unmarshal(rawAlg, &alg) != nil || alg != coseAlgMLDSA44 {
		return nil, errors.New("unsupported verifying COSE_Key alg")
	}
	var kidBytes []byte
	if rawKid, ok := m[coseKeyParamKid]; !ok || cborDecMode.Unmarshal(rawKid, &kidBytes) != nil || len(kidBytes) != 16 {
		return nil, errors.New("invalid verifying COSE_Key kid")
	}
	var pubBytes []byte
	if rawPub, ok := m[coseKeyParamK]; !ok || cborDecMode.Unmarshal(rawPub, &pubBytes) != nil || len(pubBytes) != mldsa44.PublicKeySize {
		return nil, errors.New("invalid ML-DSA-44 public key")
	}
	var pub mldsa44.PublicKey
	if err := pub.UnmarshalBinary(pubBytes); err != nil {
		return nil, fmt.Errorf("parse ML-DSA-44 public key: %w", err)
	}
	var kid [16]byte
	copy(kid[:], kidBytes)
	return &VerifyingKey{KeyID: kid, pub: &pub}, nil
}

// SignRaw computes a pure FIPS 204 ML-DSA-44 signature over data.
func (sk *SigningKey) SignRaw(data []byte) ([]byte, error) {
	if sk == nil || sk.priv == nil {
		return nil, errors.New("nil signing key")
	}
	sig := make([]byte, mldsa44.SignatureSize)
	if err := mldsa44.SignTo(sk.priv, data, nil, false, sig); err != nil {
		return nil, err
	}
	return sig, nil
}

// VerifyRaw checks a pure FIPS 204 ML-DSA-44 signature over data.
func (vk *VerifyingKey) VerifyRaw(sig, data []byte) error {
	if vk == nil || vk.pub == nil {
		return errors.New("nil verifying key")
	}
	if !mldsa44.Verify(vk.pub, data, nil, sig) {
		return errors.New("invalid ML-DSA-44 signature")
	}
	return nil
}

// coseSign1Raw matches RFC 9052 untagged COSE_Sign1:
// [protected_bstr, unprotected_map, payload_bstr, signature_bstr].
type coseSign1Raw struct {
	_           struct{}                  `cbor:",toarray"`
	Protected   []byte                    `cbor:"1"`
	Unprotected map[int64]cbor.RawMessage `cbor:"2"`
	Payload     []byte                    `cbor:"3"`
	Signature   []byte                    `cbor:"4"`
}

func coseSigStructure(protectedBytes, payload []byte) ([]byte, error) {
	if protectedBytes == nil {
		protectedBytes = []byte{}
	}
	if payload == nil {
		payload = []byte{}
	}
	return cborDetEncMode.Marshal([]any{"Signature1", protectedBytes, []byte{}, payload})
}

// SignObject CBOR-encodes payload and returns an untagged COSE_Sign1 message
// signed with sk under namespace.
func (sk *SigningKey) SignObject(payload any, namespace int64) ([]byte, error) {
	payloadBytes, err := cborDetEncMode.Marshal(payload)
	if err != nil {
		return nil, err
	}
	prot := map[int64]any{
		coseHeaderAlg:              coseAlgMLDSA44,
		coseHeaderContentType:      coapContentCbor,
		coseHeaderKid:              sk.KeyID[:],
		coseHeaderSigningNamespace: namespace,
	}
	protBytes, err := cborDetEncMode.Marshal(prot)
	if err != nil {
		return nil, err
	}
	toSign, err := coseSigStructure(protBytes, payloadBytes)
	if err != nil {
		return nil, err
	}
	sig, err := sk.SignRaw(toSign)
	if err != nil {
		return nil, err
	}
	msg := coseSign1Raw{
		Protected:   protBytes,
		Unprotected: map[int64]cbor.RawMessage{},
		Payload:     payloadBytes,
		Signature:   sig,
	}
	return cborDetEncMode.Marshal(msg)
}

// VerifyAndUnwrap verifies a COSE_Sign1 object against vk and expectedNamespace
// and CBOR-unmarshals its payload into dst.
func (vk *VerifyingKey) VerifyAndUnwrap(coseSign1Bytes []byte, expectedNamespace int64, dst any) error {
	if vk == nil || vk.pub == nil {
		return errors.New("nil verifying key")
	}
	var msg coseSign1Raw
	if err := cborDecMode.Unmarshal(coseSign1Bytes, &msg); err != nil {
		return fmt.Errorf("decode COSE_Sign1: %w", err)
	}
	var prot map[int64]cbor.RawMessage
	if err := cborDecMode.Unmarshal(msg.Protected, &prot); err != nil {
		return fmt.Errorf("decode COSE_Sign1 protected header: %w", err)
	}
	var alg int64
	if rawAlg, ok := prot[coseHeaderAlg]; !ok || cborDecMode.Unmarshal(rawAlg, &alg) != nil || alg != coseAlgMLDSA44 {
		return errors.New("invalid or missing COSE_Sign1 alg")
	}
	var ct int64
	if rawCT, ok := prot[coseHeaderContentType]; !ok || cborDecMode.Unmarshal(rawCT, &ct) != nil || ct != coapContentCbor {
		return errors.New("invalid COSE_Sign1 content_type")
	}
	var ns int64
	if rawNS, ok := prot[coseHeaderSigningNamespace]; !ok || cborDecMode.Unmarshal(rawNS, &ns) != nil || ns != expectedNamespace {
		return errors.New("COSE_Sign1 signing namespace mismatch")
	}
	if len(msg.Payload) == 0 {
		return errors.New("missing COSE_Sign1 payload")
	}
	toVerify, err := coseSigStructure(msg.Protected, msg.Payload)
	if err != nil {
		return err
	}
	if err := vk.VerifyRaw(msg.Signature, toVerify); err != nil {
		return err
	}
	if dst != nil {
		if err := cborDecMode.Unmarshal(msg.Payload, dst); err != nil {
			return fmt.Errorf("decode COSE_Sign1 payload: %w", err)
		}
	}
	return nil
}

type securityStatePayload struct {
	Version uint64 `cbor:"version"`
}

// VerifySignedSecurityState verifies a base64-encoded SignedSecurityState
// COSE_Sign1 against vk and returns its attested security version.
func VerifySignedSecurityState(b64State string, vk *VerifyingKey) (uint64, error) {
	raw, err := unb64(b64State)
	if err != nil {
		return 0, fmt.Errorf("decode signed security state: %w", err)
	}
	var payload securityStatePayload
	if err := vk.VerifyAndUnwrap(raw, SigningNamespaceSecurityState, &payload); err != nil {
		return 0, err
	}
	return payload.Version, nil
}

// SignedPublicKeyPayload is the verified claim inside a Bitwarden SignedPublicKey.
type SignedPublicKeyPayload struct {
	Algorithm     uint8  `cbor:"algorithm"`
	ContentFormat uint8  `cbor:"contentFormat"`
	PublicKey     []byte `cbor:"publicKey"`
}

// VerifySignedPublicKey verifies a base64-encoded SignedPublicKey COSE_Sign1
// against vk and validates its algorithm/format pairing.
func VerifySignedPublicKey(b64PubKey string, vk *VerifyingKey) (SignedPublicKeyPayload, error) {
	raw, err := unb64(b64PubKey)
	if err != nil {
		return SignedPublicKeyPayload{}, fmt.Errorf("decode signed public key: %w", err)
	}
	var payload SignedPublicKeyPayload
	if err := vk.VerifyAndUnwrap(raw, SigningNamespaceSignedPublicKey, &payload); err != nil {
		return SignedPublicKeyPayload{}, err
	}
	switch {
	case payload.Algorithm == PublicKeyAlgRSAOAEPSha1 && payload.ContentFormat == PublicKeyFormatSPKI:
		if len(payload.PublicKey) == 0 {
			return SignedPublicKeyPayload{}, errors.New("empty SPKI public key")
		}
		return payload, nil
	case payload.Algorithm == PublicKeyAlgMLKEM1024ECDHP384 && payload.ContentFormat == PublicKeyFormatCOSEKey:
		return payload, nil
	default:
		return SignedPublicKeyPayload{}, errors.New("signed public key algorithm/format mismatch")
	}
}
