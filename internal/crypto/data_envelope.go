package crypto

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/fxamacker/cbor/v2"
)

const dataEnvelopePaddingSize = 64

// SealDataEnvelope CBOR-encodes payload, pads it to 64 bytes, and seals it in a
// base64-encoded Bitwarden DataEnvelope using an AES-256-GCM CEK.
func SealDataEnvelope(payload any, cek *SymmetricKey, namespace int64) (string, error) {
	if cek == nil || cek.Alg != SymAlgAes256GCM {
		return "", errors.New("DataEnvelope sealing requires an AES-256-GCM CEK")
	}
	rawCBOR, err := cborDetEncMode.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode DataEnvelope CBOR: %w", err)
	}
	padded, err := padBytes(rawCBOR, dataEnvelopePaddingSize)
	clear(rawCBOR)
	if err != nil {
		return "", err
	}
	defer clear(padded)

	coseBytes, err := coseEncrypt0Seal(coseAlgA256GCM, cek.KeyID[:], map[int64]any{
		coseHeaderContentType:          contentTypePaddedCBOR,
		coseHeaderSafeObjectNamespace:  safeObjectNamespaceDataEnvelope,
		coseHeaderSafeContentNamespace: namespace,
	}, cek.Raw, padded)
	if err != nil {
		return "", err
	}
	return b64(coseBytes), nil
}

// UnsealDataEnvelope opens a base64-encoded Bitwarden DataEnvelope using cek
// (AES-256-GCM, XAES-256-GCM, or legacy XChaCha20-Poly1305), verifying its kid,
// content type, namespaces, and exact algorithm match, then CBOR-unmarshals the
// unpadded payload into dst.
func UnsealDataEnvelope(b64Envelope string, cek *SymmetricKey, expectedNamespace int64, dst any) error {
	if cek == nil || !cek.IsV2() {
		return errors.New("DataEnvelope requires a COSE AEAD CEK")
	}
	if !cek.hasOp(coseKeyOpDecrypt) {
		return errors.New("CEK does not permit decryption")
	}
	coseBytes, err := unb64(b64Envelope)
	if err != nil {
		return fmt.Errorf("decode DataEnvelope base64: %w", err)
	}
	expectedAlg, err := cek.coseAlgorithm()
	if err != nil {
		return err
	}

	// Inspect protected header before decrypting.
	var peek coseEncrypt0Raw
	if err := cborDecMode.Unmarshal(coseBytes, &peek); err != nil {
		return fmt.Errorf("decode DataEnvelope COSE_Encrypt0: %w", err)
	}
	var prot map[int64]cbor.RawMessage
	if err := cborDecMode.Unmarshal(peek.Protected, &prot); err != nil {
		return fmt.Errorf("decode DataEnvelope protected header: %w", err)
	}
	var kid []byte
	if rawKid, ok := prot[coseHeaderKid]; !ok || cborDecMode.Unmarshal(rawKid, &kid) != nil || !bytes.Equal(kid, cek.KeyID[:]) {
		return errors.New("DataEnvelope kid mismatch")
	}
	var ct string
	if rawCT, ok := prot[coseHeaderContentType]; !ok || cborDecMode.Unmarshal(rawCT, &ct) != nil || ct != contentTypePaddedCBOR {
		return errors.New("unsupported DataEnvelope content_type")
	}
	// Match Bitwarden SDK validate_safe_namespaces: missing namespace labels
	// are allowed for backward compatibility, but any present value must match.
	if rawObjNS, ok := prot[coseHeaderSafeObjectNamespace]; ok {
		var objNS int64
		if err := cborDecMode.Unmarshal(rawObjNS, &objNS); err != nil || objNS != safeObjectNamespaceDataEnvelope {
			return errors.New("DataEnvelope object namespace mismatch")
		}
	}
	if rawContentNS, ok := prot[coseHeaderSafeContentNamespace]; ok {
		var contentNS int64
		if err := cborDecMode.Unmarshal(rawContentNS, &contentNS); err != nil || contentNS != expectedNamespace {
			return errors.New("DataEnvelope content namespace mismatch")
		}
	}

	padded, _, err := coseEncrypt0Open(coseBytes, expectedAlg, cek.Raw)
	if err != nil {
		return err
	}
	defer clear(padded)

	unpadded, err := unpadBytes(padded)
	if err != nil {
		return fmt.Errorf("unpad DataEnvelope CBOR: %w", err)
	}
	if dst != nil {
		if err := cborDecMode.Unmarshal(unpadded, dst); err != nil {
			return fmt.Errorf("decode DataEnvelope CBOR: %w", err)
		}
	}
	return nil
}
