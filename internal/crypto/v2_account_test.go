package crypto

import (
	"bytes"
	"crypto/x509"
	"encoding/base64"
	"slices"
	"strings"
	"testing"
)

func TestSealSealedCipherBlobRoundTripAllTypes(t *testing.T) {
	v2Wrap, err := NewXAes256GCMKey()
	if err != nil {
		t.Fatal(err)
	}
	defer v2Wrap.Clear()
	v1Raw, err := NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	defer clear(v1Raw)
	v1Wrap, err := ParseSymmetricKey(v1Raw)
	if err != nil {
		t.Fatal(err)
	}
	defer v1Wrap.Clear()

	typeCases := []struct {
		name     string
		typeData any
		wantType string
	}{
		{
			name: "login",
			typeData: &BlobLoginDataV1{
				Type:                 "login",
				Username:             new("alice@example.com"),
				Password:             new("hunter2"),
				PasswordRevisionDate: new("2026-12-26T00:00:00.000000Z"),
				URIs:                 []BlobLoginURIV1{{URI: new("https://example.com"), Match: new(3)}},
				TOTP:                 new("JBSWY3DPEHPK3PXP"),
				Fido2Credentials: []BlobFido2CredV1{{
					CredentialID:    "cred-1",
					KeyType:         "public-key",
					KeyAlgorithm:    "ECDSA",
					KeyCurve:        "P-256",
					KeyValue:        "priv-b64url",
					RPID:            "example.com",
					RPName:          new("Example"),
					UserHandle:      new("uh-1"),
					UserName:        new("alice"),
					UserDisplayName: new("Alice"),
					Counter:         7,
					Discoverable:    true,
					CreationDate:    "2026-12-26T00:00:00.000000Z",
				}},
			},
			wantType: "login",
		},
		{
			name:     "secureNote",
			typeData: &BlobSecureNoteDataV1{Type: "secureNote", SecureNoteType: 0},
			wantType: "secureNote",
		},
		{
			name: "card",
			typeData: &BlobCardDataV1{
				Type: "card", CardholderName: new("Alice"), Brand: new("Visa"),
				Number: new("4111111111111111"), ExpMonth: new("12"), ExpYear: new("2030"), Code: new("123"),
			},
			wantType: "card",
		},
		{
			name: "identity",
			typeData: &BlobIdentityDataV1{
				Type: "identity", FirstName: new("Alice"), LastName: new("Smith"),
				Email: new("alice@example.com"), Country: new("US"),
			},
			wantType: "identity",
		},
		{
			name: "sshKey",
			typeData: &BlobSSHKeyDataV1{
				Type: "sshKey", PrivateKey: "-----BEGIN OPENSSH PRIVATE KEY-----",
				PublicKey: "ssh-ed25519 AAAA", Fingerprint: "SHA256:abc",
			},
			wantType: "sshKey",
		},
		{
			name: "bankAccount",
			typeData: &BlobBankAccountDataV1{
				Type: "bankAccount", BankName: new("Acme Bank"), AccountNumber: new("123456"),
				IBAN: new("DE89370400440532013000"),
			},
			wantType: "bankAccount",
		},
		{
			name: "driversLicense",
			typeData: &BlobDriversLicenseDataV1{
				Type: "driversLicense", FirstName: new("Alice"), LastName: new("Smith"),
				LicenseNumber: new("DL-999"), IssuingState: new("CA"),
			},
			wantType: "driversLicense",
		},
		{
			name: "passport",
			typeData: &BlobPassportDataV1{
				Type: "passport", Surname: new("Smith"), GivenName: new("Alice"),
				PassportNumber: new("P1234567"), Nationality: new("US"),
			},
			wantType: "passport",
		},
	}

	for _, wrap := range []struct {
		label      string
		key        *SymmetricKey
		wantPrefix string
	}{
		{"v2-xaes", v2Wrap, "7."},
		{"v1-cbc-hmac", v1Wrap, "2."},
	} {
		for _, tc := range typeCases {
			t.Run(wrap.label+"/"+tc.name, func(t *testing.T) {
				rawTD, err := EncodeBlobTypeData(tc.typeData)
				if err != nil {
					t.Fatalf("EncodeBlobTypeData: %v", err)
				}
				in := &CipherBlobV1{
					Name:     "Item " + tc.name,
					Notes:    new("Secret note"),
					TypeData: rawTD,
					Fields: []BlobFieldV1{
						{Name: new("Pin"), Value: new("9999"), Type: 1},
						{Name: new("Linked"), Type: 3, LinkedID: new(100)},
					},
					PasswordHistory: []BlobPasswordHistoryV1{
						{Password: "old-pw", LastUsedDate: "2026-12-01T00:00:00.000000Z"},
					},
				}
				opaque, err := SealSealedCipherBlob(in, wrap.key)
				if err != nil {
					t.Fatalf("SealSealedCipherBlob: %v", err)
				}
				sealed, err := ParseSealedCipherBlob(opaque)
				if err != nil {
					t.Fatalf("ParseSealedCipherBlob: %v", err)
				}
				if sealed.FormatVersion != 1 {
					t.Fatalf("format_version = %d, want 1", sealed.FormatVersion)
				}
				if !strings.HasPrefix(sealed.WrappedCEK, wrap.wantPrefix) {
					t.Fatalf("wrapped_cek prefix = %q, want %q", sealed.WrappedCEK[:2], wrap.wantPrefix)
				}
				cek, err := wrap.key.UnwrapSymmetricKey(sealed.WrappedCEK)
				if err != nil {
					t.Fatalf("UnwrapSymmetricKey(CEK): %v", err)
				}
				defer cek.Clear()
				if cek.Alg != SymAlgAes256GCM || !slices.Equal(cek.KeyOps, []int64{coseKeyOpDecrypt}) {
					t.Fatalf("CEK alg=%v key_ops=%v, want A256GCM [Decrypt]", cek.Alg, cek.KeyOps)
				}

				out, err := UnsealSealedCipherBlob(opaque, wrap.key)
				if err != nil {
					t.Fatalf("UnsealSealedCipherBlob: %v", err)
				}
				if out.Name != in.Name || out.Notes == nil || *out.Notes != "Secret note" {
					t.Fatalf("header mismatch: %+v", out)
				}
				if len(out.Fields) != 2 || len(out.PasswordHistory) != 1 {
					t.Fatalf("fields/history mismatch: %+v", out)
				}
				gotType, _, err := DecodeBlobTypeData(out.TypeData)
				if err != nil {
					t.Fatalf("DecodeBlobTypeData: %v", err)
				}
				if gotType != tc.wantType {
					t.Fatalf("decoded type = %q, want %q", gotType, tc.wantType)
				}
			})
		}
	}
}

func TestNewV2AccountKeysRoundTrip(t *testing.T) {
	kdf := KDFParams{Type: KDFPBKDF2, Iterations: 1000}
	bundle, err := NewV2AccountKeys("correct-horse-battery-staple", "Alice@Example.COM ", kdf)
	if err != nil {
		t.Fatalf("NewV2AccountKeys: %v", err)
	}
	defer bundle.Clear()

	if !bundle.UserKey.IsV2() || bundle.UserKey.Alg != SymAlgXAes256GCM {
		t.Fatalf("UserKey alg = %v, want XAes256GCM", bundle.UserKey.Alg)
	}
	if len(bundle.UserKeyID) != 32 || bundle.UserKeyID != bundle.UserKey.KeyIDHex() {
		t.Fatalf("UserKeyID = %q, want %q", bundle.UserKeyID, bundle.UserKey.KeyIDHex())
	}
	if !strings.HasPrefix(bundle.WrappedUserKey, "2.") {
		t.Fatalf("WrappedUserKey must use Type 2, got %q", bundle.WrappedUserKey[:2])
	}
	if !strings.HasPrefix(bundle.WrappedPrivateKey, "7.") || !strings.HasPrefix(bundle.WrappedSigningKey, "7.") {
		t.Fatalf("V2 private/signing keys must use Type 7")
	}
	if bundle.SignatureAlgorithm != SignatureAlgorithmMLDSA44 || bundle.SecurityVersion != SecurityVersionV2 {
		t.Fatalf("alg=%q ver=%d", bundle.SignatureAlgorithm, bundle.SecurityVersion)
	}

	// Verify master password unwraps the UserKey.
	mk, err := DeriveMasterKey("correct-horse-battery-staple", "alice@example.com", kdf)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(mk)
	enc, mac := StretchMasterKey(mk)
	defer clear(enc)
	defer clear(mac)
	ukEncoded, err := DecryptBytes(bundle.WrappedUserKey, enc, mac)
	if err != nil {
		t.Fatalf("unwrap user key: %v", err)
	}
	defer clear(ukEncoded)
	uk, err := ValidateEncodedUserKey(ukEncoded)
	if err != nil {
		t.Fatalf("ValidateEncodedUserKey: %v", err)
	}
	defer uk.Clear()
	if !uk.Equal(bundle.UserKey) {
		t.Fatal("unwrapped UserKey does not match bundle.UserKey")
	}

	// Verify RSA PKCS#8 private key and SPKI public key match.
	der, err := uk.UnwrapPrivateKey(bundle.WrappedPrivateKey)
	if err != nil {
		t.Fatalf("UnwrapPrivateKey: %v", err)
	}
	defer clear(der)
	priv, err := ParsePrivateKey(der)
	if err != nil {
		t.Fatalf("ParsePrivateKey: %v", err)
	}
	defer ZeroRSAPrivateKey(priv)
	wantSPKI, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	gotSPKI, err := base64.StdEncoding.DecodeString(bundle.PublicKeySPKIB64)
	if err != nil || !bytes.Equal(gotSPKI, wantSPKI) {
		t.Fatalf("PublicKeySPKIB64 mismatch (err=%v)", err)
	}

	// Verify ML-DSA-44 signing/verifying keys and both COSE_Sign1 attestations.
	sk, err := uk.UnwrapSigningKey(bundle.WrappedSigningKey)
	if err != nil {
		t.Fatalf("UnwrapSigningKey: %v", err)
	}
	defer sk.Clear()
	vkRaw, err := base64.StdEncoding.DecodeString(bundle.VerifyingKeyCOSEB64)
	if err != nil {
		t.Fatal(err)
	}
	vk, err := ParseVerifyingKeyCOSE(vkRaw)
	if err != nil {
		t.Fatalf("ParseVerifyingKeyCOSE: %v", err)
	}
	signedPub, err := VerifySignedPublicKey(bundle.SignedPublicKeyB64, vk)
	if err != nil {
		t.Fatalf("VerifySignedPublicKey: %v", err)
	}
	if signedPub.Algorithm != PublicKeyAlgRSAOAEPSha1 || signedPub.ContentFormat != PublicKeyFormatSPKI || !bytes.Equal(signedPub.PublicKey, wantSPKI) {
		t.Fatalf("SignedPublicKey payload mismatch: %+v", signedPub)
	}
	secVer, err := VerifySignedSecurityState(bundle.SignedSecurityStateB64, vk)
	if err != nil {
		t.Fatalf("VerifySignedSecurityState: %v", err)
	}
	if secVer != 2 {
		t.Fatalf("SignedSecurityState version = %d, want 2", secVer)
	}
}
