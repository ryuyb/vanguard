package crypto

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/fxamacker/cbor/v2"
	"golang.org/x/crypto/chacha20poly1305"
)

// COSE algorithm identifiers (RFC 9053 + Bitwarden private-use allocations).
const (
	coseAlgA256GCM           int64 = 3
	coseAlgMLDSA44           int64 = -48
	coseAlgXChaCha20Poly1305 int64 = -70000
	coseAlgXAes256GCM        int64 = -70010
	coseAlgAes256CBCHMACAEAD int64 = -70011
)

// COSE key types and parameters (RFC 9052 / draft-ietf-cose-dilithium).
const (
	coseKtySymmetric int64 = 4
	coseKtyAKP       int64 = 7

	coseKeyParamKty    int64 = 1
	coseKeyParamKid    int64 = 2
	coseKeyParamAlg    int64 = 3
	coseKeyParamKeyOps int64 = 4
	coseKeyParamK      int64 = -1 // Symmetric k / AKP pub
	coseKeyParamPriv   int64 = -2 // AKP priv (ML-DSA seed)
)

// IANA COSE Key Operations (RFC 9052 §7.1).
const (
	coseKeyOpSign      int64 = 1
	coseKeyOpVerify    int64 = 2
	coseKeyOpEncrypt   int64 = 3
	coseKeyOpDecrypt   int64 = 4
	coseKeyOpWrapKey   int64 = 5
	coseKeyOpUnwrapKey int64 = 6
)

// COSE header labels (RFC 9052 + Bitwarden private-use domain separation).
const (
	coseHeaderAlg         int64 = 1
	coseHeaderContentType int64 = 3
	coseHeaderKid         int64 = 4
	coseHeaderIV          int64 = 5

	coseHeaderSigningNamespace     int64 = -80000
	coseHeaderSafeContentNamespace int64 = -80001
	coseHeaderSafeObjectNamespace  int64 = -80002
)

// Bitwarden COSE safe object namespaces (label -80002).
const (
	safeObjectNamespaceDataEnvelope int64 = 2
)

// Bitwarden DataEnvelope content namespaces (label -80001).
const (
	DataEnvelopeNamespaceVaultItem int64 = 1
)

// CoAP content format identifiers used in COSE protected header label 3.
const (
	coapContentCoseEncrypt0 int64 = 16
	coapContentCoseSign1    int64 = 18
	coapContentOctetStream  int64 = 42
	coapContentCbor         int64 = 60
	coapContentCoseKey      int64 = 104
	coapContentPkcs8        int64 = 284
)

// Bitwarden unregistered media types used in COSE protected header label 3.
const (
	contentTypePaddedUTF8         = "application/x.bitwarden.utf8-padded"
	contentTypePaddedCBOR         = "application/x.bitwarden.cbor-padded"
	contentTypeBitwardenLegacyKey = "application/x.bitwarden.legacy-key"
	contentTypeSPKIPublicKey      = "application/x.bitwarden.spki-public-key"
)

const textPadBlockSize = 32

// ContentFormat identifies how a COSE_Encrypt0 payload is framed and padded.
type ContentFormat int

const (
	ContentFormatUnknown ContentFormat = iota
	ContentFormatUTF8
	ContentFormatPKCS8PrivateKey
	ContentFormatSPKIPublicKeyDER
	ContentFormatCOSEKey
	ContentFormatCOSESign1
	ContentFormatCOSEEncrypt0
	ContentFormatBitwardenLegacyKey
	ContentFormatOctetStream
	ContentFormatCBOR
)

// SymmetricAlg identifies the symmetric cipher algorithm of a SymmetricKey.
type SymmetricAlg int

const (
	SymAlgAes256CBC SymmetricAlg = iota
	SymAlgAes256CBCHMAC
	SymAlgXAes256GCM
	SymAlgXChaCha20Poly1305
	SymAlgAes256GCM
)

var (
	cborDetEncMode cbor.EncMode
	cborDecMode    cbor.DecMode
)

func init() {
	var err error
	cborDetEncMode, err = cbor.CoreDetEncOptions().EncMode()
	if err != nil {
		panic("cbor det enc mode: " + err.Error())
	}
	decOpts := cbor.DecOptions{
		// Bitwarden CBOR payloads use standard definite-length maps and arrays.
		MaxNestedLevels:  64,
		MaxArrayElements: 100000,
		MaxMapPairs:      100000,
	}
	cborDecMode, err = decOpts.DecMode()
	if err != nil {
		panic("cbor dec mode: " + err.Error())
	}
}

// SymmetricKey is a Bitwarden symmetric key supporting both V1
// (AES-256-CBC-HMAC-SHA256, 64 bytes) and V2 COSE-encoded keys
// (XAES-256-GCM, XChaCha20-Poly1305, AES-256-GCM).
type SymmetricKey struct {
	Alg    SymmetricAlg
	KeyID  [16]byte
	Raw    []byte
	KeyOps []int64
}

var defaultSymmetricKeyOps = []int64{
	coseKeyOpDecrypt,
	coseKeyOpEncrypt,
	coseKeyOpWrapKey,
	coseKeyOpUnwrapKey,
}

// NewAes256CBCHMACKey constructs a V1 64-byte symmetric key from its 32-byte
// encryption and 32-byte MAC halves.
func NewAes256CBCHMACKey(encKey, macKey []byte) (*SymmetricKey, error) {
	if len(encKey) != 32 || len(macKey) != 32 {
		return nil, errors.New("aes-256-cbc-hmac key halves must be 32 bytes each")
	}
	raw := make([]byte, 64)
	copy(raw[:32], encKey)
	copy(raw[32:], macKey)
	k := &SymmetricKey{
		Alg:    SymAlgAes256CBCHMAC,
		Raw:    raw,
		KeyOps: slices.Clone(defaultSymmetricKeyOps),
	}
	tp := symmetricKeyThumbprint(raw)
	copy(k.KeyID[:], tp[:16])
	return k, nil
}

// NewXAes256GCMKey generates a fresh V2 XAES-256-GCM symmetric key with a
// random 256-bit key and random 128-bit KeyID.
func NewXAes256GCMKey() (*SymmetricKey, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	var kid [16]byte
	if _, err := rand.Read(kid[:]); err != nil {
		clear(raw)
		return nil, err
	}
	return &SymmetricKey{
		Alg:    SymAlgXAes256GCM,
		KeyID:  kid,
		Raw:    raw,
		KeyOps: slices.Clone(defaultSymmetricKeyOps),
	}, nil
}

// NewAes256GCMKey generates a fresh single-use AES-256-GCM CEK with a random
// 256-bit key and random 128-bit KeyID.
func NewAes256GCMKey() (*SymmetricKey, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return nil, err
	}
	var kid [16]byte
	if _, err := rand.Read(kid[:]); err != nil {
		clear(raw)
		return nil, err
	}
	return &SymmetricKey{
		Alg:    SymAlgAes256GCM,
		KeyID:  kid,
		Raw:    raw,
		KeyOps: slices.Clone(defaultSymmetricKeyOps),
	}, nil
}

// Clone returns a deep copy of k.
func (k *SymmetricKey) Clone() *SymmetricKey {
	if k == nil {
		return nil
	}
	return &SymmetricKey{
		Alg:    k.Alg,
		KeyID:  k.KeyID,
		Raw:    slices.Clone(k.Raw),
		KeyOps: slices.Clone(k.KeyOps),
	}
}

// Clear zeroes k's raw key bytes in memory.
func (k *SymmetricKey) Clear() {
	if k == nil {
		return
	}
	clear(k.Raw)
	clear(k.KeyID[:])
	k.Raw = nil
}

// Equal compares two SymmetricKeys in constant time for key material.
func (k *SymmetricKey) Equal(other *SymmetricKey) bool {
	if k == nil || other == nil {
		return k == other
	}
	if k.Alg != other.Alg || len(k.Raw) != len(other.Raw) {
		return false
	}
	return ConstTimeEqual(k.Raw, other.Raw) && ConstTimeEqual(k.KeyID[:], other.KeyID[:])
}

// IsV2 reports whether k is a V2 COSE symmetric key (XAES-256-GCM,
// XChaCha20-Poly1305, or AES-256-GCM).
func (k *SymmetricKey) IsV2() bool {
	if k == nil {
		return false
	}
	return k.Alg == SymAlgXAes256GCM || k.Alg == SymAlgXChaCha20Poly1305 || k.Alg == SymAlgAes256GCM
}

// KeyIDHex returns the lowercase 32-character hex representation of k's KeyID.
func (k *SymmetricKey) KeyIDHex() string {
	if k == nil || k.Alg == SymAlgAes256CBC {
		return ""
	}
	return hex.EncodeToString(k.KeyID[:])
}

// EncMacKeys returns the V1 32-byte enc and mac halves when k is an
// AES-256-CBC-HMAC key.
func (k *SymmetricKey) EncMacKeys() (enc, mac []byte, ok bool) {
	if k == nil || k.Alg != SymAlgAes256CBCHMAC || len(k.Raw) != 64 {
		return nil, nil, false
	}
	return k.Raw[:32], k.Raw[32:], true
}

// coseAlgorithm returns the COSE algorithm integer for k.
func (k *SymmetricKey) coseAlgorithm() (int64, error) {
	switch k.Alg {
	case SymAlgAes256CBCHMAC:
		return coseAlgAes256CBCHMACAEAD, nil
	case SymAlgXAes256GCM:
		return coseAlgXAes256GCM, nil
	case SymAlgXChaCha20Poly1305:
		return coseAlgXChaCha20Poly1305, nil
	case SymAlgAes256GCM:
		return coseAlgA256GCM, nil
	default:
		return 0, errors.New("unsupported symmetric key algorithm for COSE")
	}
}

// symmetricKeyThumbprint computes the RFC 9679 SHA-256 COSE Key Thumbprint
// for a Symmetric COSE_Key (required params: kty=4, k=keyBytes).
func symmetricKeyThumbprint(keyBytes []byte) [32]byte {
	return coseThumbprintFromMap(map[int64]any{
		coseKeyParamKty: coseKtySymmetric,
		coseKeyParamK:   keyBytes,
	})
}

// coseThumbprintFromMap computes SHA-256 over the RFC 8949 §4.2.1 canonical
// CBOR encoding of required key parameters (RFC 9679).
func coseThumbprintFromMap(params map[int64]any) [32]byte {
	enc, err := cborDetEncMode.Marshal(params)
	if err != nil {
		panic("cose thumbprint marshal: " + err.Error())
	}
	return sha256.Sum256(enc)
}

// Thumbprint returns the RFC 9679 SHA-256 COSE Key Thumbprint of k.
func (k *SymmetricKey) Thumbprint() ([32]byte, error) {
	if k == nil || k.Alg == SymAlgAes256CBC {
		return [32]byte{}, errors.New("symmetric key has no COSE thumbprint")
	}
	return symmetricKeyThumbprint(k.Raw), nil
}

// ToCOSEKey serializes k as an untagged COSE_Key CBOR map.
func (k *SymmetricKey) ToCOSEKey() ([]byte, error) {
	alg, err := k.coseAlgorithm()
	if err != nil {
		return nil, err
	}
	ops := k.KeyOps
	if len(ops) == 0 {
		ops = defaultSymmetricKeyOps
	}
	m := map[int64]any{
		coseKeyParamKty:    coseKtySymmetric,
		coseKeyParamKid:    k.KeyID[:],
		coseKeyParamAlg:    alg,
		coseKeyParamKeyOps: ops,
		coseKeyParamK:      k.Raw,
	}
	return cborDetEncMode.Marshal(m)
}

// ToEncodedRaw returns the unpadded wire bytes and content format of k:
// V1 keys serialize as raw 32/64 bytes (ContentFormatBitwardenLegacyKey);
// V2 keys serialize as an unpadded COSE_Key (ContentFormatCOSEKey).
func (k *SymmetricKey) ToEncodedRaw() ([]byte, ContentFormat, error) {
	if k == nil {
		return nil, ContentFormatUnknown, errors.New("nil symmetric key")
	}
	switch k.Alg {
	case SymAlgAes256CBC, SymAlgAes256CBCHMAC:
		return slices.Clone(k.Raw), ContentFormatBitwardenLegacyKey, nil
	case SymAlgXAes256GCM, SymAlgXChaCha20Poly1305, SymAlgAes256GCM:
		raw, err := k.ToCOSEKey()
		if err != nil {
			return nil, ContentFormatUnknown, err
		}
		return raw, ContentFormatCOSEKey, nil
	default:
		return nil, ContentFormatUnknown, errors.New("unsupported symmetric key algorithm")
	}
}

// ToEncoded serializes k in BitwardenLegacyKeyBytes format:
//   - 32 bytes for Aes256CBC
//   - 64 bytes for Aes256CBCHMAC (V1)
//   - >= 65 bytes (padded COSE_Key) for V2 COSE keys
func (k *SymmetricKey) ToEncoded() ([]byte, error) {
	raw, format, err := k.ToEncodedRaw()
	if err != nil {
		return nil, err
	}
	if format == ContentFormatBitwardenLegacyKey {
		return raw, nil
	}
	padded, err := padBytes(raw, 65)
	clear(raw)
	if err != nil {
		return nil, err
	}
	return padded, nil
}

// ParseSymmetricKey parses BitwardenLegacyKeyBytes:
//   - 32 bytes: Aes256CBC
//   - 64 bytes: Aes256CBCHMAC (V1)
//   - > 64 bytes: padded COSE_Key (V2)
func ParseSymmetricKey(encoded []byte) (*SymmetricKey, error) {
	switch {
	case len(encoded) == 32:
		return &SymmetricKey{
			Alg: SymAlgAes256CBC,
			Raw: slices.Clone(encoded),
		}, nil
	case len(encoded) == 64:
		return NewAes256CBCHMACKey(encoded[:32], encoded[32:])
	case len(encoded) > 64:
		unpadded, err := unpadBytes(encoded)
		if err != nil {
			return nil, fmt.Errorf("unpad COSE key: %w", err)
		}
		return ParseCOSEKey(unpadded)
	default:
		return nil, fmt.Errorf("invalid symmetric key length %d", len(encoded))
	}
}

// ValidateEncodedUserKey parses BitwardenLegacyKeyBytes and verifies it is a
// valid authenticated user key (V1 64-byte AES-256-CBC-HMAC or V2 padded
// COSE_Key).
func ValidateEncodedUserKey(encoded []byte) (*SymmetricKey, error) {
	k, err := ParseSymmetricKey(encoded)
	if err != nil {
		return nil, err
	}
	if k.Alg == SymAlgAes256CBC {
		k.Clear()
		return nil, errors.New("unauthenticated AES-256-CBC key is not a valid user key")
	}
	return k, nil
}

// ParseCOSEKey parses an unpadded CBOR-encoded symmetric COSE_Key.
func ParseCOSEKey(coseBytes []byte) (*SymmetricKey, error) {
	var m map[int64]cbor.RawMessage
	if err := cborDecMode.Unmarshal(coseBytes, &m); err != nil {
		return nil, fmt.Errorf("decode COSE_Key: %w", err)
	}
	var kty int64
	if rawKty, ok := m[coseKeyParamKty]; !ok || cborDecMode.Unmarshal(rawKty, &kty) != nil || kty != coseKtySymmetric {
		return nil, errors.New("invalid COSE_Key kty")
	}
	var alg int64
	if rawAlg, ok := m[coseKeyParamAlg]; !ok || cborDecMode.Unmarshal(rawAlg, &alg) != nil {
		return nil, errors.New("missing COSE_Key alg")
	}
	var kidBytes []byte
	if rawKid, ok := m[coseKeyParamKid]; !ok || cborDecMode.Unmarshal(rawKid, &kidBytes) != nil || len(kidBytes) != 16 {
		return nil, errors.New("invalid COSE_Key kid")
	}
	var keyBytes []byte
	if rawK, ok := m[coseKeyParamK]; !ok || cborDecMode.Unmarshal(rawK, &keyBytes) != nil {
		return nil, errors.New("missing COSE_Key k")
	}
	var keyOps []int64
	if rawOps, ok := m[coseKeyParamKeyOps]; ok {
		if err := cborDecMode.Unmarshal(rawOps, &keyOps); err != nil {
			return nil, errors.New("invalid COSE_Key key_ops")
		}
		for _, op := range keyOps {
			switch op {
			case coseKeyOpEncrypt, coseKeyOpDecrypt, coseKeyOpWrapKey, coseKeyOpUnwrapKey:
			default:
				return nil, fmt.Errorf("unsupported COSE symmetric key_op %d", op)
			}
		}
	}

	var kid [16]byte
	copy(kid[:], kidBytes)

	switch alg {
	case coseAlgXAes256GCM:
		if len(keyBytes) != 32 {
			return nil, errors.New("invalid XAES-256-GCM key length")
		}
		return &SymmetricKey{Alg: SymAlgXAes256GCM, KeyID: kid, Raw: keyBytes, KeyOps: keyOps}, nil
	case coseAlgXChaCha20Poly1305:
		if len(keyBytes) != 32 {
			return nil, errors.New("invalid XChaCha20-Poly1305 key length")
		}
		return &SymmetricKey{Alg: SymAlgXChaCha20Poly1305, KeyID: kid, Raw: keyBytes, KeyOps: keyOps}, nil
	case coseAlgA256GCM:
		if len(keyBytes) != 32 {
			return nil, errors.New("invalid A256GCM key length")
		}
		return &SymmetricKey{Alg: SymAlgAes256GCM, KeyID: kid, Raw: keyBytes, KeyOps: keyOps}, nil
	case coseAlgAes256CBCHMACAEAD:
		if len(keyBytes) != 64 {
			return nil, errors.New("invalid AES-256-CBC-HMAC key length")
		}
		k, err := NewAes256CBCHMACKey(keyBytes[:32], keyBytes[32:])
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(k.KeyID[:], kid[:]) {
			return nil, errors.New("AES-256-CBC-HMAC COSE_Key kid mismatch")
		}
		if !slices.Equal(keyOps, defaultSymmetricKeyOps) {
			return nil, errors.New("AES-256-CBC-HMAC COSE_Key key_ops mismatch")
		}
		return k, nil
	default:
		return nil, fmt.Errorf("unsupported COSE symmetric alg %d", alg)
	}
}

func (k *SymmetricKey) hasOp(op int64) bool {
	if k.Alg == SymAlgAes256CBCHMAC {
		return true
	}
	return slices.Contains(k.KeyOps, op)
}

// coseEncrypt0Raw matches RFC 9052 untagged COSE_Encrypt0:
// [protected_bstr, unprotected_map, ciphertext_bstr].
type coseEncrypt0Raw struct {
	_           struct{}                  `cbor:",toarray"`
	Protected   []byte                    `cbor:"1"`
	Unprotected map[int64]cbor.RawMessage `cbor:"2"`
	Ciphertext  []byte                    `cbor:"3"`
}

func coseEncStructureAAD(protectedBytes []byte) ([]byte, error) {
	if protectedBytes == nil {
		protectedBytes = []byte{}
	}
	return cborDetEncMode.Marshal([]any{"Encrypt0", protectedBytes, []byte{}})
}

func contentTypeHeaderValue(format ContentFormat) (any, error) {
	switch format {
	case ContentFormatUTF8:
		return contentTypePaddedUTF8, nil
	case ContentFormatPKCS8PrivateKey:
		return coapContentPkcs8, nil
	case ContentFormatSPKIPublicKeyDER:
		return contentTypeSPKIPublicKey, nil
	case ContentFormatCOSEKey:
		return coapContentCoseKey, nil
	case ContentFormatCOSESign1:
		return coapContentCoseSign1, nil
	case ContentFormatCOSEEncrypt0:
		return coapContentCoseEncrypt0, nil
	case ContentFormatBitwardenLegacyKey:
		return contentTypeBitwardenLegacyKey, nil
	case ContentFormatOctetStream:
		return coapContentOctetStream, nil
	case ContentFormatCBOR:
		return coapContentCbor, nil
	default:
		return nil, errors.New("unsupported COSE content format")
	}
}

func parseContentFormat(raw cbor.RawMessage) (ContentFormat, error) {
	if len(raw) == 0 {
		return ContentFormatUnknown, errors.New("missing COSE content_type")
	}
	var text string
	if err := cborDecMode.Unmarshal(raw, &text); err == nil {
		switch text {
		case contentTypePaddedUTF8:
			return ContentFormatUTF8, nil
		case contentTypeBitwardenLegacyKey:
			return ContentFormatBitwardenLegacyKey, nil
		case contentTypeSPKIPublicKey:
			return ContentFormatSPKIPublicKeyDER, nil
		default:
			return ContentFormatUnknown, fmt.Errorf("unsupported COSE content_type %q", text)
		}
	}
	var coap int64
	if err := cborDecMode.Unmarshal(raw, &coap); err == nil {
		switch coap {
		case coapContentPkcs8:
			return ContentFormatPKCS8PrivateKey, nil
		case coapContentCoseKey:
			return ContentFormatCOSEKey, nil
		case coapContentCoseSign1:
			return ContentFormatCOSESign1, nil
		case coapContentCoseEncrypt0:
			return ContentFormatCOSEEncrypt0, nil
		case coapContentOctetStream:
			return ContentFormatOctetStream, nil
		case coapContentCbor:
			return ContentFormatCBOR, nil
		default:
			return ContentFormatUnknown, fmt.Errorf("unsupported COSE CoAP content_type %d", coap)
		}
	}
	return ContentFormatUnknown, errors.New("invalid COSE content_type")
}

func coseEncrypt0Seal(alg int64, kid []byte, protectedExtra map[int64]any, key, plaintext []byte) ([]byte, error) {
	prot := map[int64]any{
		coseHeaderAlg: alg,
		coseHeaderKid: kid,
	}
	maps.Copy(prot, protectedExtra)
	protBytes, err := cborDetEncMode.Marshal(prot)
	if err != nil {
		return nil, err
	}
	aad, err := coseEncStructureAAD(protBytes)
	if err != nil {
		return nil, err
	}

	var iv, ct []byte
	switch alg {
	case coseAlgXAes256GCM:
		iv = make([]byte, xaesNonceSize)
		if _, err := rand.Read(iv); err != nil {
			return nil, err
		}
		ct, err = xaes256GCMEncrypt(key, iv, plaintext, aad)
	case coseAlgXChaCha20Poly1305:
		iv = make([]byte, chacha20poly1305.NonceSizeX)
		if _, err := rand.Read(iv); err != nil {
			return nil, err
		}
		var aead cipher.AEAD
		aead, err = chacha20poly1305.NewX(key)
		if err == nil {
			ct = aead.Seal(nil, iv, plaintext, aad)
		}
	case coseAlgA256GCM:
		iv = make([]byte, 12)
		if _, err := rand.Read(iv); err != nil {
			return nil, err
		}
		var block cipher.Block
		block, err = aes.NewCipher(key)
		if err == nil {
			var gcm cipher.AEAD
			gcm, err = cipher.NewGCM(block)
			if err == nil {
				ct = gcm.Seal(nil, iv, plaintext, aad)
			}
		}
	case coseAlgAes256CBCHMACAEAD:
		iv = make([]byte, aesCBCHMACAEADNonceSize)
		if _, err := rand.Read(iv); err != nil {
			return nil, err
		}
		ct, err = aes256CBCHMACAEADEncrypt(key, iv, plaintext, aad)
	default:
		return nil, fmt.Errorf("unsupported COSE encryption alg %d", alg)
	}
	if err != nil {
		return nil, err
	}

	rawIV, err := cborDetEncMode.Marshal(iv)
	if err != nil {
		return nil, err
	}
	msg := coseEncrypt0Raw{
		Protected:   protBytes,
		Unprotected: map[int64]cbor.RawMessage{coseHeaderIV: rawIV},
		Ciphertext:  ct,
	}
	return cborDetEncMode.Marshal(msg)
}

func coseEncrypt0Open(coseBytes []byte, expectedAlg int64, key []byte) ([]byte, map[int64]cbor.RawMessage, error) {
	var msg coseEncrypt0Raw
	if err := cborDecMode.Unmarshal(coseBytes, &msg); err != nil {
		return nil, nil, fmt.Errorf("decode COSE_Encrypt0: %w", err)
	}
	var prot map[int64]cbor.RawMessage
	if err := cborDecMode.Unmarshal(msg.Protected, &prot); err != nil {
		return nil, nil, fmt.Errorf("decode COSE_Encrypt0 protected header: %w", err)
	}
	var alg int64
	rawAlg, ok := prot[coseHeaderAlg]
	if !ok || cborDecMode.Unmarshal(rawAlg, &alg) != nil {
		return nil, nil, errors.New("missing COSE_Encrypt0 alg")
	}
	if alg != expectedAlg {
		return nil, nil, fmt.Errorf("COSE_Encrypt0 alg mismatch: got %d, want %d", alg, expectedAlg)
	}
	var iv []byte
	rawIV, ok := msg.Unprotected[coseHeaderIV]
	if !ok || cborDecMode.Unmarshal(rawIV, &iv) != nil {
		return nil, nil, errors.New("missing COSE_Encrypt0 iv")
	}
	if len(msg.Ciphertext) == 0 {
		return nil, nil, errors.New("missing COSE_Encrypt0 ciphertext")
	}
	aad, err := coseEncStructureAAD(msg.Protected)
	if err != nil {
		return nil, nil, err
	}

	var plain []byte
	switch alg {
	case coseAlgXAes256GCM:
		plain, err = xaes256GCMDecrypt(key, iv, msg.Ciphertext, aad)
	case coseAlgXChaCha20Poly1305:
		if len(iv) != chacha20poly1305.NonceSizeX {
			return nil, nil, errors.New("invalid XChaCha20-Poly1305 nonce length")
		}
		var aead cipher.AEAD
		aead, err = chacha20poly1305.NewX(key)
		if err == nil {
			plain, err = aead.Open(nil, iv, msg.Ciphertext, aad)
		}
	case coseAlgA256GCM:
		if len(iv) != 12 {
			return nil, nil, errors.New("invalid A256GCM nonce length")
		}
		var block cipher.Block
		block, err = aes.NewCipher(key)
		if err == nil {
			var gcm cipher.AEAD
			gcm, err = cipher.NewGCM(block)
			if err == nil {
				plain, err = gcm.Open(nil, iv, msg.Ciphertext, aad)
			}
		}
	case coseAlgAes256CBCHMACAEAD:
		plain, err = aes256CBCHMACAEADDecrypt(key, iv, msg.Ciphertext, aad)
	default:
		return nil, nil, fmt.Errorf("unsupported COSE alg %d", alg)
	}
	if err != nil {
		return nil, nil, err
	}
	return plain, prot, nil
}

// EncryptBytesWithFormat encrypts plain with k using the given content format.
// V1 keys emit Type 2 EncStrings; V2 keys (XAES-256-GCM / XChaCha20-Poly1305)
// emit Type 7 COSE_Encrypt0 EncStrings.
func (k *SymmetricKey) EncryptBytesWithFormat(plain []byte, format ContentFormat) (string, error) {
	if k == nil {
		return "", errors.New("missing symmetric key")
	}
	switch k.Alg {
	case SymAlgAes256CBCHMAC:
		return EncryptBytes(plain, k.Raw[:32], k.Raw[32:])
	case SymAlgXAes256GCM, SymAlgXChaCha20Poly1305:
		if !k.hasOp(coseKeyOpEncrypt) {
			return "", errors.New("symmetric key does not allow encryption")
		}
		ctVal, err := contentTypeHeaderValue(format)
		if err != nil {
			return "", err
		}
		body := plain
		if format == ContentFormatUTF8 {
			minLen := textPadBlockSize * (1 + len(plain)/textPadBlockSize)
			body, err = padBytes(plain, minLen)
			if err != nil {
				return "", err
			}
			defer clear(body)
		}
		alg, err := k.coseAlgorithm()
		if err != nil {
			return "", err
		}
		coseBytes, err := coseEncrypt0Seal(alg, k.KeyID[:], map[int64]any{
			coseHeaderContentType: ctVal,
		}, k.Raw, body)
		if err != nil {
			return "", err
		}
		return "7." + b64(coseBytes), nil
	default:
		return "", errors.New("encryption not supported for this symmetric key type")
	}
}

// EncryptString encrypts UTF-8 text s with k.
func (k *SymmetricKey) EncryptString(s string) (string, error) {
	return k.EncryptBytesWithFormat([]byte(s), ContentFormatUTF8)
}

// DecryptBytesWithFormat decrypts a Type 0, Type 2, or Type 7 EncString with k.
func (k *SymmetricKey) DecryptBytesWithFormat(enc string) ([]byte, ContentFormat, error) {
	if k == nil {
		return nil, ContentFormatUnknown, errors.New("missing symmetric key")
	}
	if enc == "" {
		return nil, ContentFormatUnknown, nil
	}
	typ, rest, ok := strings.Cut(strings.TrimSpace(enc), ".")
	if !ok {
		return nil, ContentFormatUnknown, errors.New("missing encryption type")
	}
	switch typ {
	case "0":
		switch k.Alg {
		case SymAlgAes256CBCHMAC:
			b, err := DecryptBytes(enc, k.Raw[:32], k.Raw[32:])
			return b, ContentFormatOctetStream, err
		case SymAlgAes256CBC:
			b, err := DecryptBytes(enc, k.Raw, nil)
			return b, ContentFormatOctetStream, err
		default:
			return nil, ContentFormatUnknown, errors.New("wrong key type for encstring type 0")
		}
	case "2":
		if k.Alg != SymAlgAes256CBCHMAC {
			return nil, ContentFormatUnknown, errors.New("wrong key type for encstring type 2")
		}
		b, err := DecryptBytes(enc, k.Raw[:32], k.Raw[32:])
		return b, ContentFormatOctetStream, err
	case "7":
		if strings.TrimSpace(rest) == "" {
			return nil, ContentFormatUnknown, errors.New("missing COSE ciphertext")
		}
		coseBytes, err := unb64(rest)
		if err != nil {
			return nil, ContentFormatUnknown, fmt.Errorf("decode COSE base64: %w", err)
		}
		return k.decryptCOSEEncrypt0(coseBytes)
	default:
		return nil, ContentFormatUnknown, fmt.Errorf("unsupported encryption type %q", typ)
	}
}

func (k *SymmetricKey) decryptCOSEEncrypt0(coseBytes []byte) ([]byte, ContentFormat, error) {
	if !k.hasOp(coseKeyOpDecrypt) {
		return nil, ContentFormatUnknown, errors.New("symmetric key does not allow decryption")
	}
	alg, err := k.coseAlgorithm()
	if err != nil {
		return nil, ContentFormatUnknown, err
	}
	// Validate kid before decrypting so key mismatches are caught cleanly.
	var peek coseEncrypt0Raw
	if err := cborDecMode.Unmarshal(coseBytes, &peek); err != nil {
		return nil, ContentFormatUnknown, fmt.Errorf("decode COSE_Encrypt0: %w", err)
	}
	var prot map[int64]cbor.RawMessage
	if err := cborDecMode.Unmarshal(peek.Protected, &prot); err != nil {
		return nil, ContentFormatUnknown, fmt.Errorf("decode COSE_Encrypt0 protected header: %w", err)
	}
	var kid []byte
	if rawKid, ok := prot[coseHeaderKid]; !ok || cborDecMode.Unmarshal(rawKid, &kid) != nil {
		return nil, ContentFormatUnknown, errors.New("missing COSE_Encrypt0 kid")
	}
	if !bytes.Equal(kid, k.KeyID[:]) {
		return nil, ContentFormatUnknown, errors.New("COSE_Encrypt0 kid mismatch")
	}
	format, err := parseContentFormat(prot[coseHeaderContentType])
	if err != nil {
		return nil, ContentFormatUnknown, err
	}
	plain, _, err := coseEncrypt0Open(coseBytes, alg, k.Raw)
	if err != nil {
		return nil, ContentFormatUnknown, err
	}
	if format == ContentFormatUTF8 {
		unpadded, uerr := unpadBytes(plain)
		if uerr != nil {
			clear(plain)
			return nil, ContentFormatUnknown, uerr
		}
		out := slices.Clone(unpadded)
		clear(plain)
		return out, format, nil
	}
	return plain, format, nil
}

// DecryptString decrypts a Type 0, Type 2, or Type 7 EncString to UTF-8 text.
func (k *SymmetricKey) DecryptString(enc string) (string, error) {
	if enc == "" {
		return "", nil
	}
	b, _, err := k.DecryptBytesWithFormat(enc)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// EncryptFileBytes encrypts an attachment binary payload as a Bitwarden
// EncArrayBuffer (0x02 for V1 keys, 0x07 || COSE_Encrypt0 for V2 keys).
func (k *SymmetricKey) EncryptFileBytes(plain []byte) ([]byte, error) {
	if k == nil {
		return nil, errors.New("missing symmetric key")
	}
	if k.Alg == SymAlgAes256CBCHMAC {
		return EncryptFileBytes(plain, k.Raw[:32], k.Raw[32:])
	}
	encStr, err := k.EncryptBytesWithFormat(plain, ContentFormatOctetStream)
	if err != nil {
		return nil, err
	}
	_, rest, _ := strings.Cut(encStr, ".")
	coseBytes, err := unb64(rest)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 1+len(coseBytes))
	out[0] = encTypeCoseEncrypt0
	copy(out[1:], coseBytes)
	return out, nil
}

// DecryptFileBytes decrypts a Bitwarden EncArrayBuffer (0x00, 0x02, or 0x07).
func (k *SymmetricKey) DecryptFileBytes(blob []byte) ([]byte, error) {
	if k == nil {
		return nil, errors.New("missing symmetric key")
	}
	if len(blob) == 0 {
		return nil, errors.New("empty attachment blob")
	}
	if blob[0] == encTypeCoseEncrypt0 {
		plain, _, err := k.decryptCOSEEncrypt0(blob[1:])
		return plain, err
	}
	switch k.Alg {
	case SymAlgAes256CBCHMAC:
		return DecryptFileBytes(blob, k.Raw[:32], k.Raw[32:])
	case SymAlgAes256CBC:
		return DecryptFileBytes(blob, k.Raw, nil)
	default:
		return nil, errors.New("wrong key type for binary attachment")
	}
}

// WrapSymmetricKey wraps target under k following Bitwarden SDK rules:
//   - V1 wrapping key: Type 2 over target.ToEncoded() (COSE keys padded >=65B)
//   - V2 wrapping key: Type 7 over target.ToEncodedRaw() with explicit content format
func (k *SymmetricKey) WrapSymmetricKey(target *SymmetricKey) (string, error) {
	if k == nil || target == nil {
		return "", errors.New("missing key")
	}
	if k.Alg == SymAlgAes256CBCHMAC {
		enc, err := target.ToEncoded()
		if err != nil {
			return "", err
		}
		defer clear(enc)
		return EncryptBytes(enc, k.Raw[:32], k.Raw[32:])
	}
	if !k.hasOp(coseKeyOpWrapKey) {
		return "", errors.New("symmetric key does not allow key wrapping")
	}
	raw, format, err := target.ToEncodedRaw()
	if err != nil {
		return "", err
	}
	defer clear(raw)
	// WrapKey uses the same COSE_Encrypt0 construction with key_op WrapKey checked above.
	ctVal, err := contentTypeHeaderValue(format)
	if err != nil {
		return "", err
	}
	alg, err := k.coseAlgorithm()
	if err != nil {
		return "", err
	}
	coseBytes, err := coseEncrypt0Seal(alg, k.KeyID[:], map[int64]any{
		coseHeaderContentType: ctVal,
	}, k.Raw, raw)
	if err != nil {
		return "", err
	}
	return "7." + b64(coseBytes), nil
}

// UnwrapSymmetricKey unwraps a Type 2 or Type 7 wrapped symmetric key under k.
func (k *SymmetricKey) UnwrapSymmetricKey(wrapped string) (*SymmetricKey, error) {
	if k == nil {
		return nil, errors.New("missing wrapping key")
	}
	typ, rest, ok := strings.Cut(strings.TrimSpace(wrapped), ".")
	if !ok {
		return nil, errors.New("missing encryption type")
	}
	switch typ {
	case "2":
		if k.Alg != SymAlgAes256CBCHMAC {
			return nil, errors.New("wrong key type for wrapped key type 2")
		}
		raw, err := DecryptBytes(wrapped, k.Raw[:32], k.Raw[32:])
		if err != nil {
			return nil, err
		}
		defer clear(raw)
		return ParseSymmetricKey(raw)
	case "7":
		if !k.hasOp(coseKeyOpUnwrapKey) {
			return nil, errors.New("symmetric key does not allow key unwrapping")
		}
		coseBytes, err := unb64(rest)
		if err != nil {
			return nil, fmt.Errorf("decode wrapped COSE key: %w", err)
		}
		raw, format, err := k.decryptCOSEEncrypt0(coseBytes)
		if err != nil {
			return nil, err
		}
		defer clear(raw)
		switch format {
		case ContentFormatBitwardenLegacyKey:
			return ParseSymmetricKey(raw)
		case ContentFormatCOSEKey:
			return ParseCOSEKey(raw)
		default:
			return nil, fmt.Errorf("unexpected wrapped key content format %d", format)
		}
	default:
		return nil, fmt.Errorf("unsupported wrapped key type %q", typ)
	}
}

// WrapPrivateKey wraps a PKCS#8 DER private key under k (Type 2 for V1, Type 7
// with CoAP Pkcs8 content format for V2).
func (k *SymmetricKey) WrapPrivateKey(pkcs8DER []byte) (string, error) {
	if k == nil {
		return "", errors.New("missing wrapping key")
	}
	if k.Alg == SymAlgAes256CBCHMAC {
		return EncryptBytes(pkcs8DER, k.Raw[:32], k.Raw[32:])
	}
	return k.EncryptBytesWithFormat(pkcs8DER, ContentFormatPKCS8PrivateKey)
}

// UnwrapPrivateKey decrypts a wrapped private key under k. It supports both V1
// Type 2 and V2 Type 7 PKCS#8 RSA keys; composite PQ COSE private keys return
// ErrUnsupportedV2Encryption.
func (k *SymmetricKey) UnwrapPrivateKey(wrapped string) ([]byte, error) {
	raw, format, err := k.DecryptBytesWithFormat(wrapped)
	if err != nil {
		return nil, err
	}
	if format == ContentFormatCOSEKey {
		clear(raw)
		return nil, ErrUnsupportedV2Encryption
	}
	return raw, nil
}

// WrapSigningKey wraps an ML-DSA-44 SigningKey as a Type 7 COSE_Key EncString.
func (k *SymmetricKey) WrapSigningKey(sk *SigningKey) (string, error) {
	if k == nil || sk == nil {
		return "", errors.New("missing key")
	}
	coseKey, err := sk.ToCOSE()
	if err != nil {
		return "", err
	}
	defer clear(coseKey)
	return k.EncryptBytesWithFormat(coseKey, ContentFormatCOSEKey)
}

// UnwrapSigningKey decrypts and parses a wrapped ML-DSA-44 SigningKey.
func (k *SymmetricKey) UnwrapSigningKey(wrapped string) (*SigningKey, error) {
	raw, format, err := k.DecryptBytesWithFormat(wrapped)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	if format != ContentFormatCOSEKey {
		return nil, fmt.Errorf("unexpected signing key content format %d", format)
	}
	return ParseSigningKeyCOSE(raw)
}
