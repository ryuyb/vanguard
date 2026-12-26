package crypto

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/fxamacker/cbor/v2"
)

const sealedCipherBlobFormatVersion = 1

// SealedCipherBlob is the JSON object serialized into a V2 cipher's `data`
// string field.
type SealedCipherBlob struct {
	FormatVersion uint8  `json:"format_version"`
	WrappedCEK    string `json:"wrapped_cek"`
	Envelope      string `json:"envelope"`
}

// versionedCipherBlob matches Bitwarden's generate_versioned_sealable! CBOR
// envelope: {"version": "1", "content": <CipherBlobV1>}.
type versionedCipherBlob struct {
	Version string          `cbor:"version"`
	Content cbor.RawMessage `cbor:"content"`
}

// CipherBlobV1 mirrors Bitwarden SDK's `bitwarden_vault::cipher::blob::v1::CipherBlobV1`.
type CipherBlobV1 struct {
	Name            string                  `cbor:"name"`
	Notes           *string                 `cbor:"notes,omitempty"`
	TypeData        cbor.RawMessage         `cbor:"typeData"`
	Fields          []BlobFieldV1           `cbor:"fields,omitempty"`
	PasswordHistory []BlobPasswordHistoryV1 `cbor:"passwordHistory,omitempty"`
}

// BlobTypeTag extracts the "type" discriminator from CipherBlobV1.TypeData.
type BlobTypeTag struct {
	Type string `cbor:"type"`
}

// BlobLoginDataV1 mirrors LoginDataV1.
type BlobLoginDataV1 struct {
	Type                      string            `cbor:"type"`
	Username                  *string           `cbor:"username,omitempty"`
	Password                  *string           `cbor:"password,omitempty"`
	PasswordRevisionDate      *string           `cbor:"passwordRevisionDate,omitempty"`
	URIs                      []BlobLoginURIV1  `cbor:"uris,omitempty"`
	TOTP                      *string           `cbor:"totp,omitempty"`
	AutofillOnPageLoad        *bool             `cbor:"autofillOnPageLoad,omitempty"`
	HTTPAuthenticationEnabled bool              `cbor:"httpAuthenticationEnabled,omitempty"`
	Fido2Credentials          []BlobFido2CredV1 `cbor:"fido2Credentials,omitempty"`
}

// BlobLoginURIV1 mirrors LoginUriDataV1.
type BlobLoginURIV1 struct {
	URI   *string `cbor:"uri,omitempty"`
	Match *int    `cbor:"match,omitempty"`
}

// BlobFido2CredV1 mirrors Fido2CredentialDataV1.
type BlobFido2CredV1 struct {
	CredentialID    string  `cbor:"credentialId"`
	KeyType         string  `cbor:"keyType"`
	KeyAlgorithm    string  `cbor:"keyAlgorithm"`
	KeyCurve        string  `cbor:"keyCurve"`
	KeyValue        string  `cbor:"keyValue"`
	RPID            string  `cbor:"rpId"`
	UserHandle      *string `cbor:"userHandle,omitempty"`
	UserName        *string `cbor:"userName,omitempty"`
	Counter         uint64  `cbor:"counter"`
	RPName          *string `cbor:"rpName,omitempty"`
	UserDisplayName *string `cbor:"userDisplayName,omitempty"`
	Discoverable    bool    `cbor:"discoverable"`
	CreationDate    string  `cbor:"creationDate"`
}

// BlobCardDataV1 mirrors CardDataV1.
type BlobCardDataV1 struct {
	Type           string  `cbor:"type"`
	CardholderName *string `cbor:"cardholderName,omitempty"`
	ExpMonth       *string `cbor:"expMonth,omitempty"`
	ExpYear        *string `cbor:"expYear,omitempty"`
	Code           *string `cbor:"code,omitempty"`
	Brand          *string `cbor:"brand,omitempty"`
	Number         *string `cbor:"number,omitempty"`
}

// BlobIdentityDataV1 mirrors IdentityDataV1.
type BlobIdentityDataV1 struct {
	Type           string  `cbor:"type"`
	Title          *string `cbor:"title,omitempty"`
	FirstName      *string `cbor:"firstName,omitempty"`
	MiddleName     *string `cbor:"middleName,omitempty"`
	LastName       *string `cbor:"lastName,omitempty"`
	Address1       *string `cbor:"address1,omitempty"`
	Address2       *string `cbor:"address2,omitempty"`
	Address3       *string `cbor:"address3,omitempty"`
	City           *string `cbor:"city,omitempty"`
	State          *string `cbor:"state,omitempty"`
	PostalCode     *string `cbor:"postalCode,omitempty"`
	Country        *string `cbor:"country,omitempty"`
	Company        *string `cbor:"company,omitempty"`
	Email          *string `cbor:"email,omitempty"`
	Phone          *string `cbor:"phone,omitempty"`
	SSN            *string `cbor:"ssn,omitempty"`
	Username       *string `cbor:"username,omitempty"`
	PassportNumber *string `cbor:"passportNumber,omitempty"`
	LicenseNumber  *string `cbor:"licenseNumber,omitempty"`
}

// BlobSecureNoteDataV1 mirrors SecureNoteDataV1.
type BlobSecureNoteDataV1 struct {
	Type           string `cbor:"type"`
	SecureNoteType int    `cbor:"secureNoteType"`
}

// BlobSSHKeyDataV1 mirrors SshKeyDataV1.
type BlobSSHKeyDataV1 struct {
	Type        string `cbor:"type"`
	PrivateKey  string `cbor:"privateKey"`
	PublicKey   string `cbor:"publicKey"`
	Fingerprint string `cbor:"fingerprint"`
}

// BlobBankAccountDataV1 mirrors BankAccountDataV1.
type BlobBankAccountDataV1 struct {
	Type             string  `cbor:"type"`
	BankName         *string `cbor:"bankName,omitempty"`
	NameOnAccount    *string `cbor:"nameOnAccount,omitempty"`
	AccountType      *string `cbor:"accountType,omitempty"`
	AccountNumber    *string `cbor:"accountNumber,omitempty"`
	RoutingNumber    *string `cbor:"routingNumber,omitempty"`
	BranchNumber     *string `cbor:"branchNumber,omitempty"`
	PIN              *string `cbor:"pin,omitempty"`
	SwiftCode        *string `cbor:"swiftCode,omitempty"`
	IBAN             *string `cbor:"iban,omitempty"`
	BankContactPhone *string `cbor:"bankContactPhone,omitempty"`
}

// BlobPassportDataV1 mirrors PassportDataV1.
type BlobPassportDataV1 struct {
	Type                         string  `cbor:"type"`
	Surname                      *string `cbor:"surname,omitempty"`
	GivenName                    *string `cbor:"givenName,omitempty"`
	DateOfBirth                  *string `cbor:"dateOfBirth,omitempty"`
	Sex                          *string `cbor:"sex,omitempty"`
	BirthPlace                   *string `cbor:"birthPlace,omitempty"`
	Nationality                  *string `cbor:"nationality,omitempty"`
	IssuingCountry               *string `cbor:"issuingCountry,omitempty"`
	PassportNumber               *string `cbor:"passportNumber,omitempty"`
	PassportType                 *string `cbor:"passportType,omitempty"`
	NationalIdentificationNumber *string `cbor:"nationalIdentificationNumber,omitempty"`
	IssuingAuthority             *string `cbor:"issuingAuthority,omitempty"`
	IssueDate                    *string `cbor:"issueDate,omitempty"`
	ExpirationDate               *string `cbor:"expirationDate,omitempty"`
}

// BlobDriversLicenseDataV1 mirrors DriversLicenseDataV1.
type BlobDriversLicenseDataV1 struct {
	Type             string  `cbor:"type"`
	FirstName        *string `cbor:"firstName,omitempty"`
	MiddleName       *string `cbor:"middleName,omitempty"`
	LastName         *string `cbor:"lastName,omitempty"`
	DateOfBirth      *string `cbor:"dateOfBirth,omitempty"`
	LicenseNumber    *string `cbor:"licenseNumber,omitempty"`
	IssuingCountry   *string `cbor:"issuingCountry,omitempty"`
	IssuingState     *string `cbor:"issuingState,omitempty"`
	IssueDate        *string `cbor:"issueDate,omitempty"`
	ExpirationDate   *string `cbor:"expirationDate,omitempty"`
	IssuingAuthority *string `cbor:"issuingAuthority,omitempty"`
	LicenseClass     *string `cbor:"licenseClass,omitempty"`
}

// BlobFieldV1 mirrors FieldDataV1.
type BlobFieldV1 struct {
	Name     *string `cbor:"name,omitempty"`
	Value    *string `cbor:"value,omitempty"`
	Type     int     `cbor:"type"`
	LinkedID *int    `cbor:"linkedId,omitempty"`
}

// BlobPasswordHistoryV1 mirrors PasswordHistoryDataV1.
type BlobPasswordHistoryV1 struct {
	Password     string `cbor:"password"`
	LastUsedDate string `cbor:"lastUsedDate"`
}

// ParseSealedCipherBlob decodes an opaque cipher.data JSON string into a
// SealedCipherBlob, requiring a top-level "format_version" key.
func ParseSealedCipherBlob(opaque string) (*SealedCipherBlob, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(opaque), &obj); err != nil {
		return nil, fmt.Errorf("decode sealed cipher blob json: %w", err)
	}
	if _, ok := obj["format_version"]; !ok {
		return nil, errors.New("missing format_version in cipher data")
	}
	var out SealedCipherBlob
	if err := json.Unmarshal([]byte(opaque), &out); err != nil {
		return nil, fmt.Errorf("decode sealed cipher blob: %w", err)
	}
	return &out, nil
}

// UnsealCipherBlobEnvelope opens a base64 DataEnvelope directly with cek and
// decodes its versioned CipherBlobV1 payload.
func UnsealCipherBlobEnvelope(b64Envelope string, cek *SymmetricKey) (*CipherBlobV1, error) {
	var env versionedCipherBlob
	if err := UnsealDataEnvelope(b64Envelope, cek, DataEnvelopeNamespaceVaultItem, &env); err != nil {
		return nil, err
	}
	if env.Version != "1" {
		return nil, fmt.Errorf("unsupported cipher blob version %q", env.Version)
	}
	var v1 CipherBlobV1
	if err := cborDecMode.Unmarshal(env.Content, &v1); err != nil {
		return nil, fmt.Errorf("decode CipherBlobV1: %w", err)
	}
	return &v1, nil
}

// EncodeBlobTypeData encodes a typed CipherBlobV1 typeData struct into
// deterministic CBOR bytes suitable for CipherBlobV1.TypeData.
func EncodeBlobTypeData(v any) (cbor.RawMessage, error) {
	if v == nil {
		return nil, errors.New("nil blob typeData")
	}
	b, err := cborDetEncMode.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("encode blob typeData: %w", err)
	}
	return cbor.RawMessage(b), nil
}

// SealSealedCipherBlob seals blob into a Bitwarden V2 SealedCipherBlob JSON
// string (format_version 1) using a fresh single-use AES-256-GCM CEK wrapped
// under wrappingKey.
func SealSealedCipherBlob(blob *CipherBlobV1, wrappingKey *SymmetricKey) (string, error) {
	if blob == nil {
		return "", errors.New("nil cipher blob")
	}
	if wrappingKey == nil {
		return "", errors.New("missing wrapping key")
	}
	contentBytes, err := cborDetEncMode.Marshal(blob)
	if err != nil {
		return "", fmt.Errorf("encode CipherBlobV1: %w", err)
	}
	defer clear(contentBytes)

	cek, err := NewAes256GCMKey()
	if err != nil {
		return "", err
	}
	defer cek.Clear()

	env, err := SealDataEnvelope(versionedCipherBlob{
		Version: "1",
		Content: cbor.RawMessage(contentBytes),
	}, cek, DataEnvelopeNamespaceVaultItem)
	if err != nil {
		return "", err
	}

	// Match Bitwarden SDK DataEnvelope::seal: restrict the wrapped CEK to
	// decryption only before wrapping it under the cipher key.
	cek.KeyOps = []int64{coseKeyOpDecrypt}
	wrappedCEK, err := wrappingKey.WrapSymmetricKey(cek)
	if err != nil {
		return "", fmt.Errorf("wrap cipher blob CEK: %w", err)
	}

	raw, err := json.Marshal(SealedCipherBlob{
		FormatVersion: sealedCipherBlobFormatVersion,
		WrappedCEK:    wrappedCEK,
		Envelope:      env,
	})
	if err != nil {
		return "", fmt.Errorf("marshal sealed cipher blob: %w", err)
	}
	return string(raw), nil
}

// UnsealSealedCipherBlob unwraps the CEK with wrappingKey and decrypts the
// inner DataEnvelope into a CipherBlobV1.
func UnsealSealedCipherBlob(opaque string, wrappingKey *SymmetricKey) (*CipherBlobV1, error) {
	sealed, err := ParseSealedCipherBlob(opaque)
	if err != nil {
		return nil, err
	}
	if sealed.FormatVersion != sealedCipherBlobFormatVersion {
		return nil, fmt.Errorf("unsupported sealed cipher blob format_version %d", sealed.FormatVersion)
	}
	cek, err := wrappingKey.UnwrapSymmetricKey(sealed.WrappedCEK)
	if err != nil {
		return nil, fmt.Errorf("unwrap cipher blob CEK: %w", err)
	}
	defer cek.Clear()
	return UnsealCipherBlobEnvelope(sealed.Envelope, cek)
}

// DecodeBlobTypeData extracts the "type" discriminator and unmarshals TypeData
// into the matching typed struct pointer (*BlobLoginDataV1, *BlobCardDataV1, ...).
func DecodeBlobTypeData(raw cbor.RawMessage) (string, any, error) {
	var tag BlobTypeTag
	if err := cborDecMode.Unmarshal(raw, &tag); err != nil {
		return "", nil, fmt.Errorf("decode blob typeData tag: %w", err)
	}
	switch tag.Type {
	case "login":
		var d BlobLoginDataV1
		if err := cborDecMode.Unmarshal(raw, &d); err != nil {
			return "", nil, err
		}
		return tag.Type, &d, nil
	case "card":
		var d BlobCardDataV1
		if err := cborDecMode.Unmarshal(raw, &d); err != nil {
			return "", nil, err
		}
		return tag.Type, &d, nil
	case "identity":
		var d BlobIdentityDataV1
		if err := cborDecMode.Unmarshal(raw, &d); err != nil {
			return "", nil, err
		}
		return tag.Type, &d, nil
	case "secureNote":
		var d BlobSecureNoteDataV1
		if err := cborDecMode.Unmarshal(raw, &d); err != nil {
			return "", nil, err
		}
		return tag.Type, &d, nil
	case "sshKey":
		var d BlobSSHKeyDataV1
		if err := cborDecMode.Unmarshal(raw, &d); err != nil {
			return "", nil, err
		}
		return tag.Type, &d, nil
	case "bankAccount":
		var d BlobBankAccountDataV1
		if err := cborDecMode.Unmarshal(raw, &d); err != nil {
			return "", nil, err
		}
		return tag.Type, &d, nil
	case "passport":
		var d BlobPassportDataV1
		if err := cborDecMode.Unmarshal(raw, &d); err != nil {
			return "", nil, err
		}
		return tag.Type, &d, nil
	case "driversLicense":
		var d BlobDriversLicenseDataV1
		if err := cborDecMode.Unmarshal(raw, &d); err != nil {
			return "", nil, err
		}
		return tag.Type, &d, nil
	default:
		return tag.Type, nil, fmt.Errorf("unsupported blob typeData type %q", tag.Type)
	}
}
