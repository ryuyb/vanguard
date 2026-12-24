package portability

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/pbkdf2"
)

type bwExportFolder struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type bwExportURI struct {
	Match *int   `json:"match"`
	URI   string `json:"uri"`
}

type bwExportLogin struct {
	URIs     []bwExportURI `json:"uris,omitempty"`
	Username *string       `json:"username"`
	Password *string       `json:"password"`
	TOTP     *string       `json:"totp"`
}

type bwExportSecureNote struct {
	Type int `json:"type"`
}

type bwExportCard struct {
	CardholderName *string `json:"cardholderName"`
	Brand          *string `json:"brand"`
	Number         *string `json:"number"`
	ExpMonth       *string `json:"expMonth"`
	ExpYear        *string `json:"expYear"`
	Code           *string `json:"code"`
}

type bwExportIdentity struct {
	Title          *string `json:"title"`
	FirstName      *string `json:"firstName"`
	MiddleName     *string `json:"middleName"`
	LastName       *string `json:"lastName"`
	Address1       *string `json:"address1"`
	Address2       *string `json:"address2"`
	Address3       *string `json:"address3"`
	City           *string `json:"city"`
	State          *string `json:"state"`
	PostalCode     *string `json:"postalCode"`
	Country        *string `json:"country"`
	Company        *string `json:"company"`
	Email          *string `json:"email"`
	Phone          *string `json:"phone"`
	SSN            *string `json:"ssn"`
	Username       *string `json:"username"`
	PassportNumber *string `json:"passportNumber"`
	LicenseNumber  *string `json:"licenseNumber"`
}

type bwExportSSHKey struct {
	PrivateKey     *string `json:"privateKey"`
	PublicKey      *string `json:"publicKey"`
	KeyFingerprint *string `json:"keyFingerprint"`
}

type bwExportBankAccount struct {
	BankName         *string `json:"bankName"`
	NameOnAccount    *string `json:"nameOnAccount"`
	AccountType      *string `json:"accountType"`
	AccountNumber    *string `json:"accountNumber"`
	RoutingNumber    *string `json:"routingNumber"`
	BranchNumber     *string `json:"branchNumber"`
	PIN              *string `json:"pin"`
	SwiftCode        *string `json:"swiftCode"`
	IBAN             *string `json:"iban"`
	BankContactPhone *string `json:"bankContactPhone"`
	raw              json.RawMessage
}

type bwExportDriversLicense struct {
	FirstName        *string `json:"firstName"`
	MiddleName       *string `json:"middleName"`
	LastName         *string `json:"lastName"`
	DateOfBirth      *string `json:"dateOfBirth"`
	LicenseNumber    *string `json:"licenseNumber"`
	IssuingCountry   *string `json:"issuingCountry"`
	IssuingState     *string `json:"issuingState"`
	IssueDate        *string `json:"issueDate"`
	ExpirationDate   *string `json:"expirationDate"`
	IssuingAuthority *string `json:"issuingAuthority"`
	LicenseClass     *string `json:"licenseClass"`
	raw              json.RawMessage
}

type bwExportPassport struct {
	Surname                      *string `json:"surname"`
	GivenName                    *string `json:"givenName"`
	DateOfBirth                  *string `json:"dateOfBirth"`
	Sex                          *string `json:"sex"`
	BirthPlace                   *string `json:"birthPlace"`
	Nationality                  *string `json:"nationality"`
	IssuingCountry               *string `json:"issuingCountry"`
	PassportNumber               *string `json:"passportNumber"`
	PassportType                 *string `json:"passportType"`
	NationalIdentificationNumber *string `json:"nationalIdentificationNumber"`
	IssuingAuthority             *string `json:"issuingAuthority"`
	IssueDate                    *string `json:"issueDate"`
	ExpirationDate               *string `json:"expirationDate"`
	raw                          json.RawMessage
}

func (b *bwExportBankAccount) UnmarshalJSON(data []byte) error {
	type plain bwExportBankAccount
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*b = bwExportBankAccount(p)
	b.raw = append(json.RawMessage(nil), data...)
	return nil
}

func (d *bwExportDriversLicense) UnmarshalJSON(data []byte) error {
	type plain bwExportDriversLicense
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*d = bwExportDriversLicense(p)
	d.raw = append(json.RawMessage(nil), data...)
	return nil
}

func (p *bwExportPassport) UnmarshalJSON(data []byte) error {
	type plain bwExportPassport
	var v plain
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*p = bwExportPassport(v)
	p.raw = append(json.RawMessage(nil), data...)
	return nil
}

type bwExportField struct {
	Name     string  `json:"name"`
	Value    *string `json:"value"`
	Type     int     `json:"type"`
	LinkedID *int    `json:"linkedId,omitempty"`
}

type bwExportPasswordHistory struct {
	Password     string `json:"password"`
	LastUsedDate string `json:"lastUsedDate"`
}

type bwExportAttachment struct {
	ID       string `json:"id,omitempty"`
	FileName string `json:"fileName"`
	Size     string `json:"size,omitempty"`
	SizeName string `json:"sizeName,omitempty"`
}

type bwExportItem struct {
	ID              string                    `json:"id,omitempty"`
	OrganizationID  *string                   `json:"organizationId"`
	FolderID        *string                   `json:"folderId"`
	Type            int                       `json:"type"`
	Reprompt        int                       `json:"reprompt"`
	Name            string                    `json:"name"`
	Notes           *string                   `json:"notes"`
	Favorite        bool                      `json:"favorite"`
	ArchivedDate    *string                   `json:"archivedDate,omitempty"`
	Fields          []bwExportField           `json:"fields,omitempty"`
	Attachments     []bwExportAttachment      `json:"attachments,omitempty"`
	PasswordHistory []bwExportPasswordHistory `json:"passwordHistory,omitempty"`
	Login           *bwExportLogin            `json:"login,omitempty"`
	SecureNote      *bwExportSecureNote       `json:"secureNote,omitempty"`
	Card            *bwExportCard             `json:"card,omitempty"`
	Identity        *bwExportIdentity         `json:"identity,omitempty"`
	SSHKey          *bwExportSSHKey           `json:"sshKey,omitempty"`
	BankAccount     *bwExportBankAccount      `json:"bankAccount,omitempty"`
	DriversLicense  *bwExportDriversLicense   `json:"driversLicense,omitempty"`
	Passport        *bwExportPassport         `json:"passport,omitempty"`
}

type bwPlainDoc struct {
	Encrypted bool             `json:"encrypted"`
	Folders   []bwExportFolder `json:"folders"`
	Items     []bwExportItem   `json:"items"`
}

type bwEncryptedDoc struct {
	Encrypted         bool             `json:"encrypted"`
	PasswordProtected bool             `json:"passwordProtected"`
	Salt              string           `json:"salt,omitempty"`
	KDFType           int              `json:"kdfType"`
	KDFIterations     int              `json:"kdfIterations,omitempty"`
	KDFMemory         *int             `json:"kdfMemory,omitempty"`
	KDFParallelism    *int             `json:"kdfParallelism,omitempty"`
	EncKeyValidation  string           `json:"encKeyValidation_DO_NOT_EDIT"`
	Data              string           `json:"data,omitempty"`
	Folders           []bwExportFolder `json:"folders,omitempty"`
	Items             []bwExportItem   `json:"items,omitempty"`
}

func strPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func buildPlainBWDoc(v vault.Vault, includeTrash bool) (bwPlainDoc, ExportStats) {
	doc := bwPlainDoc{
		Encrypted: false,
		Folders:   make([]bwExportFolder, 0, len(v.Folders)),
		Items:     make([]bwExportItem, 0, len(v.Ciphers)),
	}
	for _, f := range v.Folders {
		doc.Folders = append(doc.Folders, bwExportFolder{
			ID:   f.ID,
			Name: f.Name,
		})
	}

	stats := ExportStats{
		Folders: len(doc.Folders),
	}
	for _, c := range v.Ciphers {
		if c.Deleted() && !includeTrash {
			continue
		}
		stats.TotalCiphers++
		// A type this version does not know has no decrypted payload to
		// write, and an organization item with hidden passwords must not be
		// exported in plaintext or re-encrypted by the user.
		if !c.Type.Supported() || !c.CanViewPassword() {
			stats.SkippedCiphers++
			continue
		}
		item := bwExportItem{
			ID:       c.ID,
			FolderID: strPtrOrNil(c.FolderID),
			Type:     int(c.Type),
			Reprompt: c.Reprompt,
			Name:     c.Name,
			Notes:    strPtrOrNil(c.Notes),
			Favorite: c.Favorite,
		}
		if c.ArchivedAt != nil {
			ts := c.ArchivedAt.UTC().Format(time.RFC3339Nano)
			item.ArchivedDate = &ts
		}
		if len(c.Fields) > 0 {
			item.Fields = make([]bwExportField, 0, len(c.Fields))
			for _, f := range c.Fields {
				ef := bwExportField{
					Name: f.Name,
					Type: int(f.Type),
				}
				if f.Type == vault.FieldLinked {
					if f.LinkedID != nil {
						v := *f.LinkedID
						ef.LinkedID = &v
					}
				} else {
					val := f.Value
					ef.Value = &val
				}
				item.Fields = append(item.Fields, ef)
			}
		}
		if len(c.PasswordHistory) > 0 {
			item.PasswordHistory = make([]bwExportPasswordHistory, 0, len(c.PasswordHistory))
			for _, ph := range c.PasswordHistory {
				ts := ph.LastUsedDate
				if ts.IsZero() {
					ts = time.Now().UTC()
				}
				item.PasswordHistory = append(item.PasswordHistory, bwExportPasswordHistory{
					Password:     ph.Password,
					LastUsedDate: ts.UTC().Format(time.RFC3339Nano),
				})
			}
		}
		if len(c.Attachments) > 0 {
			item.Attachments = make([]bwExportAttachment, 0, len(c.Attachments))
			for _, a := range c.Attachments {
				item.Attachments = append(item.Attachments, bwExportAttachment{
					ID:       a.ID,
					FileName: a.FileName,
					Size:     fmt.Sprintf("%d", a.Size),
					SizeName: a.SizeName,
				})
			}
		}
		switch c.Type {
		case vault.TypeLogin:
			l := c.Login
			if l == nil {
				l = &vault.Login{}
			}
			bl := &bwExportLogin{
				Username: strPtrOrNil(l.Username),
				Password: strPtrOrNil(l.Password),
				TOTP:     strPtrOrNil(l.TOTP),
			}
			if len(l.URIs) > 0 {
				bl.URIs = make([]bwExportURI, 0, len(l.URIs))
				for _, u := range l.URIs {
					bu := bwExportURI{URI: u.URI}
					if u.Match != nil {
						m := int(*u.Match)
						bu.Match = &m
					}
					bl.URIs = append(bl.URIs, bu)
				}
			}
			item.Login = bl
		case vault.TypeNote:
			item.SecureNote = &bwExportSecureNote{Type: 0}
		case vault.TypeCard:
			k := c.Card
			if k == nil {
				k = &vault.Card{}
			}
			item.Card = &bwExportCard{
				CardholderName: strPtrOrNil(k.CardholderName),
				Brand:          strPtrOrNil(k.Brand),
				Number:         strPtrOrNil(k.Number),
				ExpMonth:       strPtrOrNil(k.ExpMonth),
				ExpYear:        strPtrOrNil(k.ExpYear),
				Code:           strPtrOrNil(k.Code),
			}
		case vault.TypeIdentity:
			i := c.Identity
			if i == nil {
				i = &vault.Identity{}
			}
			item.Identity = &bwExportIdentity{
				Title:          strPtrOrNil(i.Title),
				FirstName:      strPtrOrNil(i.FirstName),
				MiddleName:     strPtrOrNil(i.MiddleName),
				LastName:       strPtrOrNil(i.LastName),
				Address1:       strPtrOrNil(i.Address1),
				Address2:       strPtrOrNil(i.Address2),
				Address3:       strPtrOrNil(i.Address3),
				City:           strPtrOrNil(i.City),
				State:          strPtrOrNil(i.State),
				PostalCode:     strPtrOrNil(i.PostalCode),
				Country:        strPtrOrNil(i.Country),
				Company:        strPtrOrNil(i.Company),
				Email:          strPtrOrNil(i.Email),
				Phone:          strPtrOrNil(i.Phone),
				SSN:            strPtrOrNil(i.SSN),
				Username:       strPtrOrNil(i.Username),
				PassportNumber: strPtrOrNil(i.PassportNumber),
				LicenseNumber:  strPtrOrNil(i.LicenseNumber),
			}
		case vault.TypeSSHKey:
			sk := c.SSHKey
			if sk == nil {
				sk = &vault.SSHKey{}
			}
			item.SSHKey = &bwExportSSHKey{
				PrivateKey:     strPtrOrNil(sk.PrivateKey),
				PublicKey:      strPtrOrNil(sk.PublicKey),
				KeyFingerprint: strPtrOrNil(sk.KeyFingerprint),
			}
		case vault.TypeBankAccount:
			b := c.BankAccount
			if b == nil {
				b = &vault.BankAccount{}
			}
			item.BankAccount = &bwExportBankAccount{
				BankName:         strPtrOrNil(b.BankName),
				NameOnAccount:    strPtrOrNil(b.NameOnAccount),
				AccountType:      strPtrOrNil(b.AccountType),
				AccountNumber:    strPtrOrNil(b.AccountNumber),
				RoutingNumber:    strPtrOrNil(b.RoutingNumber),
				BranchNumber:     strPtrOrNil(b.BranchNumber),
				PIN:              strPtrOrNil(b.PIN),
				SwiftCode:        strPtrOrNil(b.SwiftCode),
				IBAN:             strPtrOrNil(b.IBAN),
				BankContactPhone: strPtrOrNil(b.BankContactPhone),
			}
		case vault.TypeDriversLicense:
			d := c.DriversLicense
			if d == nil {
				d = &vault.DriversLicense{}
			}
			item.DriversLicense = &bwExportDriversLicense{
				FirstName:        strPtrOrNil(d.FirstName),
				MiddleName:       strPtrOrNil(d.MiddleName),
				LastName:         strPtrOrNil(d.LastName),
				DateOfBirth:      strPtrOrNil(d.DateOfBirth),
				LicenseNumber:    strPtrOrNil(d.LicenseNumber),
				IssuingCountry:   strPtrOrNil(d.IssuingCountry),
				IssuingState:     strPtrOrNil(d.IssuingState),
				IssueDate:        strPtrOrNil(d.IssueDate),
				ExpirationDate:   strPtrOrNil(d.ExpirationDate),
				IssuingAuthority: strPtrOrNil(d.IssuingAuthority),
				LicenseClass:     strPtrOrNil(d.LicenseClass),
			}
		case vault.TypePassport:
			p := c.Passport
			if p == nil {
				p = &vault.Passport{}
			}
			item.Passport = &bwExportPassport{
				Surname:                      strPtrOrNil(p.Surname),
				GivenName:                    strPtrOrNil(p.GivenName),
				DateOfBirth:                  strPtrOrNil(p.DateOfBirth),
				Sex:                          strPtrOrNil(p.Sex),
				BirthPlace:                   strPtrOrNil(p.BirthPlace),
				Nationality:                  strPtrOrNil(p.Nationality),
				IssuingCountry:               strPtrOrNil(p.IssuingCountry),
				PassportNumber:               strPtrOrNil(p.PassportNumber),
				PassportType:                 strPtrOrNil(p.PassportType),
				NationalIdentificationNumber: strPtrOrNil(p.NationalIdentificationNumber),
				IssuingAuthority:             strPtrOrNil(p.IssuingAuthority),
				IssueDate:                    strPtrOrNil(p.IssueDate),
				ExpirationDate:               strPtrOrNil(p.ExpirationDate),
			}
		}
		doc.Items = append(doc.Items, item)
		stats.ExportedCiphers++
	}
	return doc, stats
}

func exportBitwardenJSON(v vault.Vault, opts ExportOptions) ([]byte, ExportStats, error) {
	doc, stats := buildPlainBWDoc(v, opts.IncludeTrash)
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, ExportStats{}, err
	}
	out = append(out, '\n')
	return out, stats, nil
}

// deriveExportKey derives the 64-byte (encKey, macKey) pair for Bitwarden
// password-protected JSON exports.
//
// Per Bitwarden's export spec:
//   - PBKDF2-SHA256 (kdfType 0): salt is the UTF-8 bytes of the base64 salt string (case preserved).
//   - Argon2id (kdfType 1): salt is SHA-256(UTF-8 bytes of the base64 salt string).
//   - Key stretching uses HKDF-Expand-SHA256 with info "enc" and "mac".
func deriveExportKey(password, saltStr string, kdf crypto.KDFParams) (encKey, macKey []byte, err error) {
	var rawKey []byte
	switch kdf.Type {
	case crypto.KDFPBKDF2:
		if kdf.Iterations <= 0 {
			return nil, nil, errors.New("invalid PBKDF2 iterations in export")
		}
		rawKey = pbkdf2.Key([]byte(password), []byte(saltStr), kdf.Iterations, 32, sha256.New)
	case crypto.KDFArgon2id:
		if kdf.Iterations <= 0 || kdf.Memory <= 0 || kdf.Parallelism <= 0 {
			return nil, nil, errors.New("invalid Argon2id parameters in export")
		}
		saltHash := sha256.Sum256([]byte(saltStr))
		//nolint:gosec // G115: KDF parameters come from the validated export header
		rawKey = argon2.IDKey(
			[]byte(password),
			saltHash[:],
			uint32(kdf.Iterations),
			uint32(kdf.Memory)*1024,
			uint8(kdf.Parallelism),
			32,
		)
	default:
		return nil, nil, fmt.Errorf("unsupported export KDF type %d", kdf.Type)
	}
	defer clear(rawKey)
	encKey, macKey = crypto.StretchMasterKey(rawKey)
	return encKey, macKey, nil
}

func exportBitwardenEncryptedJSON(v vault.Vault, opts ExportOptions) ([]byte, ExportStats, error) {
	if opts.Password == "" {
		return nil, ExportStats{}, ErrPasswordRequired
	}
	kdf := opts.KDF
	if kdf.Iterations == 0 {
		kdf = DefaultExportKDF
	}

	plainDoc, stats := buildPlainBWDoc(v, opts.IncludeTrash)
	plainBytes, err := json.Marshal(plainDoc)
	if err != nil {
		return nil, ExportStats{}, err
	}
	defer clear(plainBytes)

	var rawSalt [16]byte
	if _, err := rand.Read(rawSalt[:]); err != nil {
		return nil, ExportStats{}, err
	}
	saltStr := base64.StdEncoding.EncodeToString(rawSalt[:])

	encKey, macKey, err := deriveExportKey(opts.Password, saltStr, kdf)
	if err != nil {
		return nil, ExportStats{}, err
	}
	defer clear(encKey)
	defer clear(macKey)

	validation, err := crypto.EncryptString(crypto.RandomID(), encKey, macKey)
	if err != nil {
		return nil, ExportStats{}, err
	}
	encData, err := crypto.EncryptBytes(plainBytes, encKey, macKey)
	if err != nil {
		return nil, ExportStats{}, err
	}

	doc := bwEncryptedDoc{
		Encrypted:         true,
		PasswordProtected: true,
		Salt:              saltStr,
		KDFType:           kdf.Type,
		KDFIterations:     kdf.Iterations,
		EncKeyValidation:  validation,
		Data:              encData,
	}
	if kdf.Type == crypto.KDFArgon2id {
		mem := kdf.Memory
		par := kdf.Parallelism
		doc.KDFMemory = &mem
		doc.KDFParallelism = &par
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, ExportStats{}, err
	}
	out = append(out, '\n')
	return out, stats, nil
}
