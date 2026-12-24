package portability

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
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

func parseBitwardenJSON(data []byte, opts ParseOptions) (*ImportBundle, error) {
	clean := bytes.TrimSpace(stripUTF8BOM(data))
	var probe struct {
		Encrypted         bool `json:"encrypted"`
		PasswordProtected bool `json:"passwordProtected"`
	}
	if err := json.Unmarshal(clean, &probe); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON", ErrUnsupportedFormat)
	}

	if probe.Encrypted {
		if probe.PasswordProtected {
			return parseBitwardenPasswordEncryptedJSON(clean, opts.Password)
		}
		return parseBitwardenAccountEncryptedJSON(clean, opts.DecryptWithAccount)
	}

	var doc bwPlainDoc
	if err := json.Unmarshal(clean, &doc); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnsupportedFormat, err)
	}
	return convertPlainBWDoc(doc, FormatBitwardenJSON, false, false)
}

func parseBitwardenPasswordEncryptedJSON(data []byte, password string) (*ImportBundle, error) {
	var doc bwEncryptedDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnsupportedFormat, err)
	}
	if doc.Salt == "" || doc.Data == "" {
		return nil, ErrUnsupportedFormat
	}
	if password == "" {
		return nil, ErrPasswordRequired
	}

	kdf := crypto.KDFParams{
		Type:       doc.KDFType,
		Iterations: doc.KDFIterations,
	}
	if doc.KDFMemory != nil {
		kdf.Memory = *doc.KDFMemory
	}
	if doc.KDFParallelism != nil {
		kdf.Parallelism = *doc.KDFParallelism
	}
	encKey, macKey, err := deriveExportKey(password, doc.Salt, kdf)
	if err != nil {
		return nil, err
	}
	defer clear(encKey)
	defer clear(macKey)

	if doc.EncKeyValidation != "" {
		if _, err := crypto.DecryptString(doc.EncKeyValidation, encKey, macKey); err != nil {
			return nil, ErrWrongPassword
		}
	}
	plainBytes, err := crypto.DecryptBytes(doc.Data, encKey, macKey)
	if err != nil {
		return nil, ErrWrongPassword
	}
	defer clear(plainBytes)

	var plainDoc bwPlainDoc
	if err := json.Unmarshal(plainBytes, &plainDoc); err != nil {
		return nil, fmt.Errorf("decrypted export payload is invalid JSON: %w", err)
	}
	return convertPlainBWDoc(plainDoc, FormatBitwardenEncryptedJSON, true, true)
}

func parseBitwardenAccountEncryptedJSON(data []byte, decFn func(string) (string, error)) (*ImportBundle, error) {
	var doc bwEncryptedDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnsupportedFormat, err)
	}
	if decFn == nil {
		return nil, ErrAccountKeyMismatch
	}
	if doc.EncKeyValidation != "" {
		if _, err := decFn(doc.EncKeyValidation); err != nil {
			return nil, ErrAccountKeyMismatch
		}
	}

	decOpt := func(p *string) (*string, error) {
		if p == nil || *p == "" {
			return nil, nil
		}
		v, err := decFn(*p)
		if err != nil {
			return nil, err
		}
		return &v, nil
	}

	plainDoc := bwPlainDoc{
		Encrypted: false,
		Folders:   make([]bwExportFolder, 0, len(doc.Folders)),
		Items:     make([]bwExportItem, 0, len(doc.Items)),
	}
	for _, f := range doc.Folders {
		name, err := decFn(f.Name)
		if err != nil {
			return nil, ErrAccountKeyMismatch
		}
		plainDoc.Folders = append(plainDoc.Folders, bwExportFolder{ID: f.ID, Name: name})
	}
	for _, it := range doc.Items {
		if it.OrganizationID != nil && *it.OrganizationID != "" {
			continue
		}
		out := bwExportItem{
			ID:       it.ID,
			FolderID: it.FolderID,
			Type:     it.Type,
			Reprompt: it.Reprompt,
			Favorite: it.Favorite,
		}
		var err error
		if out.Name, err = decFn(it.Name); err != nil {
			return nil, ErrAccountKeyMismatch
		}
		if out.Notes, err = decOpt(it.Notes); err != nil {
			return nil, ErrAccountKeyMismatch
		}
		for _, f := range it.Fields {
			fn, err := decFn(f.Name)
			if err != nil {
				return nil, ErrAccountKeyMismatch
			}
			fv, err := decOpt(f.Value)
			if err != nil {
				return nil, ErrAccountKeyMismatch
			}
			var linkedID *int
			if f.LinkedID != nil {
				v := *f.LinkedID
				linkedID = &v
			}
			out.Fields = append(out.Fields, bwExportField{Name: fn, Value: fv, Type: f.Type, LinkedID: linkedID})
		}
		for _, ph := range it.PasswordHistory {
			pw, err := decFn(ph.Password)
			if err != nil {
				return nil, ErrAccountKeyMismatch
			}
			out.PasswordHistory = append(out.PasswordHistory, bwExportPasswordHistory{
				Password:     pw,
				LastUsedDate: ph.LastUsedDate,
			})
		}
		if it.Login != nil {
			l := &bwExportLogin{}
			if l.Username, err = decOpt(it.Login.Username); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if l.Password, err = decOpt(it.Login.Password); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if l.TOTP, err = decOpt(it.Login.TOTP); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			for _, u := range it.Login.URIs {
				du, err := decFn(u.URI)
				if err != nil {
					return nil, ErrAccountKeyMismatch
				}
				l.URIs = append(l.URIs, bwExportURI{URI: du, Match: u.Match})
			}
			out.Login = l
		}
		if it.SecureNote != nil {
			out.SecureNote = &bwExportSecureNote{Type: it.SecureNote.Type}
		}
		if it.Card != nil {
			k := &bwExportCard{}
			if k.CardholderName, err = decOpt(it.Card.CardholderName); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if k.Brand, err = decOpt(it.Card.Brand); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if k.Number, err = decOpt(it.Card.Number); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if k.ExpMonth, err = decOpt(it.Card.ExpMonth); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if k.ExpYear, err = decOpt(it.Card.ExpYear); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if k.Code, err = decOpt(it.Card.Code); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			out.Card = k
		}
		if it.Identity != nil {
			src := it.Identity
			dst := &bwExportIdentity{}
			pairs := []struct {
				dst **string
				src *string
			}{
				{&dst.Title, src.Title}, {&dst.FirstName, src.FirstName}, {&dst.MiddleName, src.MiddleName},
				{&dst.LastName, src.LastName}, {&dst.Address1, src.Address1}, {&dst.Address2, src.Address2},
				{&dst.Address3, src.Address3}, {&dst.City, src.City}, {&dst.State, src.State},
				{&dst.PostalCode, src.PostalCode}, {&dst.Country, src.Country}, {&dst.Company, src.Company},
				{&dst.Email, src.Email}, {&dst.Phone, src.Phone}, {&dst.SSN, src.SSN},
				{&dst.Username, src.Username}, {&dst.PassportNumber, src.PassportNumber}, {&dst.LicenseNumber, src.LicenseNumber},
			}
			for _, p := range pairs {
				v, err := decOpt(p.src)
				if err != nil {
					return nil, ErrAccountKeyMismatch
				}
				*p.dst = v
			}
			out.Identity = dst
		}
		if it.SSHKey != nil {
			sk := &bwExportSSHKey{}
			if sk.PrivateKey, err = decOpt(it.SSHKey.PrivateKey); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if sk.PublicKey, err = decOpt(it.SSHKey.PublicKey); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if sk.KeyFingerprint, err = decOpt(it.SSHKey.KeyFingerprint); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			out.SSHKey = sk
		}
		if it.BankAccount != nil {
			src, dst := it.BankAccount, &bwExportBankAccount{}
			for _, pair := range []struct {
				dst **string
				src *string
			}{
				{&dst.BankName, src.BankName}, {&dst.NameOnAccount, src.NameOnAccount},
				{&dst.AccountType, src.AccountType}, {&dst.AccountNumber, src.AccountNumber},
				{&dst.RoutingNumber, src.RoutingNumber}, {&dst.BranchNumber, src.BranchNumber},
				{&dst.PIN, src.PIN}, {&dst.SwiftCode, src.SwiftCode},
				{&dst.IBAN, src.IBAN}, {&dst.BankContactPhone, src.BankContactPhone},
			} {
				if *pair.dst, err = decOpt(pair.src); err != nil {
					return nil, ErrAccountKeyMismatch
				}
			}
			// Carry the source payload's keys so unknown-field warnings still
			// fire for account-key-encrypted exports.
			dst.raw = src.raw
			out.BankAccount = dst
		}
		if it.DriversLicense != nil {
			src, dst := it.DriversLicense, &bwExportDriversLicense{}
			for _, pair := range []struct {
				dst **string
				src *string
			}{
				{&dst.FirstName, src.FirstName}, {&dst.MiddleName, src.MiddleName},
				{&dst.LastName, src.LastName}, {&dst.DateOfBirth, src.DateOfBirth},
				{&dst.LicenseNumber, src.LicenseNumber}, {&dst.IssuingCountry, src.IssuingCountry},
				{&dst.IssuingState, src.IssuingState}, {&dst.IssueDate, src.IssueDate},
				{&dst.ExpirationDate, src.ExpirationDate}, {&dst.IssuingAuthority, src.IssuingAuthority},
				{&dst.LicenseClass, src.LicenseClass},
			} {
				if *pair.dst, err = decOpt(pair.src); err != nil {
					return nil, ErrAccountKeyMismatch
				}
			}
			dst.raw = src.raw
			out.DriversLicense = dst
		}
		if it.Passport != nil {
			src, dst := it.Passport, &bwExportPassport{}
			for _, pair := range []struct {
				dst **string
				src *string
			}{
				{&dst.Surname, src.Surname}, {&dst.GivenName, src.GivenName},
				{&dst.DateOfBirth, src.DateOfBirth}, {&dst.Sex, src.Sex},
				{&dst.BirthPlace, src.BirthPlace}, {&dst.Nationality, src.Nationality},
				{&dst.IssuingCountry, src.IssuingCountry}, {&dst.PassportNumber, src.PassportNumber},
				{&dst.PassportType, src.PassportType},
				{&dst.NationalIdentificationNumber, src.NationalIdentificationNumber},
				{&dst.IssuingAuthority, src.IssuingAuthority}, {&dst.IssueDate, src.IssueDate},
				{&dst.ExpirationDate, src.ExpirationDate},
			} {
				if *pair.dst, err = decOpt(pair.src); err != nil {
					return nil, ErrAccountKeyMismatch
				}
			}
			dst.raw = src.raw
			out.Passport = dst
		}
		plainDoc.Items = append(plainDoc.Items, out)
	}

	return convertPlainBWDoc(plainDoc, FormatBitwardenEncryptedJSON, true, false)
}

func convertPlainBWDoc(doc bwPlainDoc, format Format, encrypted, passwordProtected bool) (*ImportBundle, error) {
	bundle := &ImportBundle{
		Format:            format,
		Encrypted:         encrypted,
		PasswordProtected: passwordProtected,
	}

	folderByID := make(map[string]string, len(doc.Folders))
	seenFolders := make(map[string]bool, len(doc.Folders))
	for _, f := range doc.Folders {
		norm := normalizeFolderPath(f.Name)
		if norm == "" {
			continue
		}
		if f.ID != "" {
			folderByID[f.ID] = norm
		}
		if !seenFolders[norm] {
			seenFolders[norm] = true
			bundle.Folders = append(bundle.Folders, norm)
		}
	}

	for i, it := range doc.Items {
		if it.OrganizationID != nil && *it.OrganizationID != "" {
			bundle.Warnings = append(bundle.Warnings, ImportWarning{
				Row:      i + 1,
				ItemName: it.Name,
				Message:  "Skipped organization item (personal vault import only)",
			})
			continue
		}
		ct := vault.CipherType(it.Type)
		if !ct.Supported() {
			bundle.Warnings = append(bundle.Warnings, ImportWarning{
				Row:      i + 1,
				ItemName: it.Name,
				Message:  fmt.Sprintf("Skipped unsupported cipher type %d", it.Type),
			})
			continue
		}

		c := vault.Cipher{
			Type:     ct,
			Name:     strings.TrimSpace(it.Name),
			Notes:    derefStr(it.Notes),
			Favorite: it.Favorite,
			Reprompt: it.Reprompt,
		}
		for _, f := range it.Fields {
			ft := vault.FieldText
			var linkedID *int
			switch f.Type {
			case 1:
				ft = vault.FieldHidden
			case 2:
				ft = vault.FieldBoolean
			case 3:
				ft = vault.FieldLinked
				if f.LinkedID != nil {
					v := *f.LinkedID
					linkedID = &v
				}
			}
			c.Fields = append(c.Fields, vault.Field{
				Name:     f.Name,
				Value:    derefStr(f.Value),
				Type:     ft,
				LinkedID: linkedID,
			})
		}
		for _, ph := range it.PasswordHistory {
			ts, _ := time.Parse(time.RFC3339Nano, ph.LastUsedDate)
			c.PasswordHistory = append(c.PasswordHistory, vault.PasswordHistoryEntry{
				Password:     ph.Password,
				LastUsedDate: ts,
			})
		}

		var firstURI, firstUser string
		switch ct {
		case vault.TypeLogin:
			l := &vault.Login{}
			if it.Login != nil {
				l.Username = derefStr(it.Login.Username)
				l.Password = derefStr(it.Login.Password)
				l.TOTP = derefStr(it.Login.TOTP)
				firstUser = l.Username
				for _, u := range it.Login.URIs {
					uri := strings.TrimSpace(u.URI)
					if uri == "" {
						continue
					}
					if firstURI == "" {
						firstURI = uri
					}
					lu := vault.LoginURI{URI: uri}
					if u.Match != nil {
						m := vault.URIMatch(*u.Match)
						lu.Match = &m
					}
					l.URIs = append(l.URIs, lu)
				}
			}
			c.Login = l
		case vault.TypeCard:
			k := &vault.Card{}
			if it.Card != nil {
				k.CardholderName = derefStr(it.Card.CardholderName)
				k.Brand = derefStr(it.Card.Brand)
				k.Number = derefStr(it.Card.Number)
				k.ExpMonth = derefStr(it.Card.ExpMonth)
				k.ExpYear = derefStr(it.Card.ExpYear)
				k.Code = derefStr(it.Card.Code)
			}
			c.Card = k
		case vault.TypeIdentity:
			id := &vault.Identity{}
			if it.Identity != nil {
				id.Title = derefStr(it.Identity.Title)
				id.FirstName = derefStr(it.Identity.FirstName)
				id.MiddleName = derefStr(it.Identity.MiddleName)
				id.LastName = derefStr(it.Identity.LastName)
				id.Address1 = derefStr(it.Identity.Address1)
				id.Address2 = derefStr(it.Identity.Address2)
				id.Address3 = derefStr(it.Identity.Address3)
				id.City = derefStr(it.Identity.City)
				id.State = derefStr(it.Identity.State)
				id.PostalCode = derefStr(it.Identity.PostalCode)
				id.Country = derefStr(it.Identity.Country)
				id.Company = derefStr(it.Identity.Company)
				id.Email = derefStr(it.Identity.Email)
				id.Phone = derefStr(it.Identity.Phone)
				id.SSN = derefStr(it.Identity.SSN)
				id.Username = derefStr(it.Identity.Username)
				id.PassportNumber = derefStr(it.Identity.PassportNumber)
				id.LicenseNumber = derefStr(it.Identity.LicenseNumber)
			}
			c.Identity = id
		case vault.TypeSSHKey:
			sk := &vault.SSHKey{}
			if it.SSHKey != nil {
				sk.PrivateKey = derefStr(it.SSHKey.PrivateKey)
				sk.PublicKey = derefStr(it.SSHKey.PublicKey)
				sk.KeyFingerprint = derefStr(it.SSHKey.KeyFingerprint)
			}
			c.SSHKey = sk
		case vault.TypeBankAccount:
			b := &vault.BankAccount{}
			if src := it.BankAccount; src != nil {
				b.BankName = derefStr(src.BankName)
				b.NameOnAccount = derefStr(src.NameOnAccount)
				b.AccountType = derefStr(src.AccountType)
				b.AccountNumber = derefStr(src.AccountNumber)
				b.RoutingNumber = derefStr(src.RoutingNumber)
				b.BranchNumber = derefStr(src.BranchNumber)
				b.PIN = derefStr(src.PIN)
				b.SwiftCode = derefStr(src.SwiftCode)
				b.IBAN = derefStr(src.IBAN)
				b.BankContactPhone = derefStr(src.BankContactPhone)
				warnUnknownPayload(bundle, i+1, c.Name, "bank account", src.raw,
					"bankName", "nameOnAccount", "accountType", "accountNumber",
					"routingNumber", "branchNumber", "pin", "swiftCode", "iban", "bankContactPhone")
			}
			c.BankAccount = b
		case vault.TypeDriversLicense:
			d := &vault.DriversLicense{}
			if src := it.DriversLicense; src != nil {
				d.FirstName = derefStr(src.FirstName)
				d.MiddleName = derefStr(src.MiddleName)
				d.LastName = derefStr(src.LastName)
				d.DateOfBirth = derefStr(src.DateOfBirth)
				d.LicenseNumber = derefStr(src.LicenseNumber)
				d.IssuingCountry = derefStr(src.IssuingCountry)
				d.IssuingState = derefStr(src.IssuingState)
				d.IssueDate = derefStr(src.IssueDate)
				d.ExpirationDate = derefStr(src.ExpirationDate)
				d.IssuingAuthority = derefStr(src.IssuingAuthority)
				d.LicenseClass = derefStr(src.LicenseClass)
				warnUnknownPayload(bundle, i+1, c.Name, "driver's license", src.raw,
					"firstName", "middleName", "lastName", "dateOfBirth", "licenseNumber",
					"issuingCountry", "issuingState", "issueDate", "expirationDate",
					"issuingAuthority", "licenseClass")
			}
			c.DriversLicense = d
		case vault.TypePassport:
			p := &vault.Passport{}
			if src := it.Passport; src != nil {
				p.Surname = derefStr(src.Surname)
				p.GivenName = derefStr(src.GivenName)
				p.DateOfBirth = derefStr(src.DateOfBirth)
				p.Sex = derefStr(src.Sex)
				p.BirthPlace = derefStr(src.BirthPlace)
				p.Nationality = derefStr(src.Nationality)
				p.IssuingCountry = derefStr(src.IssuingCountry)
				p.PassportNumber = derefStr(src.PassportNumber)
				p.PassportType = derefStr(src.PassportType)
				p.NationalIdentificationNumber = derefStr(src.NationalIdentificationNumber)
				p.IssuingAuthority = derefStr(src.IssuingAuthority)
				p.IssueDate = derefStr(src.IssueDate)
				p.ExpirationDate = derefStr(src.ExpirationDate)
				warnUnknownPayload(bundle, i+1, c.Name, "passport", src.raw,
					"surname", "givenName", "dateOfBirth", "sex", "birthPlace", "nationality",
					"issuingCountry", "passportNumber", "passportType",
					"nationalIdentificationNumber", "issuingAuthority", "issueDate", "expirationDate")
			}
			c.Passport = p
		}
		c.Name = fallbackItemName(c.Name, firstURI, firstUser)

		folderPath := ""
		if it.FolderID != nil && *it.FolderID != "" {
			folderPath = folderByID[*it.FolderID]
		}
		bundle.Items = append(bundle.Items, ImportItem{
			Cipher:     c,
			FolderPath: folderPath,
		})
	}

	if len(bundle.Items) == 0 && len(bundle.Folders) == 0 {
		return nil, ErrEmptyImport
	}
	return bundle, nil
}

// warnUnknownPayload records one warning per source field a new-type payload
// carries that this version does not map, so an import never silently drops
// data from a newer client's export.
func warnUnknownPayload(bundle *ImportBundle, row int, itemName, kind string, raw json.RawMessage, known ...string) {
	if len(raw) == 0 || bundle == nil {
		return
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return
	}
	var unknown []string
	for k := range m {
		if !slices.Contains(known, k) {
			unknown = append(unknown, k)
		}
	}
	slices.Sort(unknown)
	for _, k := range unknown {
		bundle.Warnings = append(bundle.Warnings, ImportWarning{
			Row:      row,
			ItemName: itemName,
			Message:  fmt.Sprintf("Unsupported %s field %q was skipped", kind, k),
		})
	}
}
