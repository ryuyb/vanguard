package bitwarden

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"
	"vanguard/internal/vault"

	"vanguard/internal/crypto"
)

// The wire shapes are what Vaultwarden's /sync and cipher endpoints answer
// with. Every value that carries content is an EncString: the server never
// sees the plaintext. The JSON keys are lower camel case, as the server
// lower-cases the first letter of each key.

type WireFolder struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	RevisionDate string `json:"revisionDate"`
	Object       string `json:"object"`
}

type WireOrgPermissions struct {
	CreateNewCollections      bool `json:"createNewCollections"`
	EditAnyCollection         bool `json:"editAnyCollection"`
	DeleteAnyCollection       bool `json:"deleteAnyCollection"`
	EditAssignedCollections   bool `json:"editAssignedCollections"`
	DeleteAssignedCollections bool `json:"deleteAssignedCollections"`
}

type WireOrganization struct {
	ID                                   string              `json:"id"`
	Name                                 string              `json:"name"`
	Key                                  string              `json:"key"`
	Status                               int                 `json:"status"`
	Type                                 int                 `json:"type"`
	Enabled                              bool                `json:"enabled"`
	UseTotp                              bool                `json:"useTotp"`
	LimitCollectionCreation              bool                `json:"limitCollectionCreation"`
	LimitCollectionDeletion              bool                `json:"limitCollectionDeletion"`
	LimitItemDeletion                    bool                `json:"limitItemDeletion"`
	AllowAdminAccessToAllCollectionItems bool                `json:"allowAdminAccessToAllCollectionItems"`
	UseGroups                            bool                `json:"useGroups"`
	Permissions                          *WireOrgPermissions `json:"permissions,omitempty"`
}

type WireCollection struct {
	ID             string  `json:"id"`
	OrganizationID string  `json:"organizationId"`
	Name           string  `json:"name"`
	ExternalID     *string `json:"externalId,omitempty"`
	ReadOnly       bool    `json:"readOnly"`
	HidePasswords  bool    `json:"hidePasswords"`
	Manage         bool    `json:"manage"`
}

type WireCipherPermissions struct {
	Delete  bool `json:"delete"`
	Restore bool `json:"restore"`
}

type WireURI struct {
	URI   string `json:"uri"`
	Match *int   `json:"match"`
}

type WireLogin struct {
	Username             string          `json:"username"`
	Password             string          `json:"password"`
	Totp                 *string         `json:"totp"`
	PasswordRevisionDate *string         `json:"passwordRevisionDate"`
	URIs                 []WireURI       `json:"uris"`
	Fido2Credentials     json.RawMessage `json:"fido2Credentials"`
}

type WireCard struct {
	CardholderName string `json:"cardholderName"`
	Brand          string `json:"brand"`
	Number         string `json:"number"`
	ExpMonth       string `json:"expMonth"`
	ExpYear        string `json:"expYear"`
	Code           string `json:"code"`
}

type WireIdentity struct {
	Title          string `json:"title"`
	FirstName      string `json:"firstName"`
	MiddleName     string `json:"middleName"`
	LastName       string `json:"lastName"`
	Address1       string `json:"address1"`
	Address2       string `json:"address2"`
	Address3       string `json:"address3"`
	City           string `json:"city"`
	State          string `json:"state"`
	PostalCode     string `json:"postalCode"`
	Country        string `json:"country"`
	Company        string `json:"company"`
	Email          string `json:"email"`
	Phone          string `json:"phone"`
	SSN            string `json:"ssn"`
	Username       string `json:"username"`
	PassportNumber string `json:"passportNumber"`
	LicenseNumber  string `json:"licenseNumber"`
}

type WireSSHKey struct {
	PrivateKey     string `json:"privateKey"`
	PublicKey      string `json:"publicKey"`
	KeyFingerprint string `json:"keyFingerprint"`
}

type WireBankAccount struct {
	BankName         string `json:"bankName"`
	NameOnAccount    string `json:"nameOnAccount"`
	AccountType      string `json:"accountType"`
	AccountNumber    string `json:"accountNumber"`
	RoutingNumber    string `json:"routingNumber"`
	BranchNumber     string `json:"branchNumber"`
	PIN              string `json:"pin"`
	SwiftCode        string `json:"swiftCode"`
	IBAN             string `json:"iban"`
	BankContactPhone string `json:"bankContactPhone"`
}

type WireDriversLicense struct {
	FirstName        string `json:"firstName"`
	MiddleName       string `json:"middleName"`
	LastName         string `json:"lastName"`
	DateOfBirth      string `json:"dateOfBirth"`
	LicenseNumber    string `json:"licenseNumber"`
	IssuingCountry   string `json:"issuingCountry"`
	IssuingState     string `json:"issuingState"`
	IssueDate        string `json:"issueDate"`
	ExpirationDate   string `json:"expirationDate"`
	IssuingAuthority string `json:"issuingAuthority"`
	LicenseClass     string `json:"licenseClass"`
}

type WirePassport struct {
	Surname                      string `json:"surname"`
	GivenName                    string `json:"givenName"`
	DateOfBirth                  string `json:"dateOfBirth"`
	Sex                          string `json:"sex"`
	BirthPlace                   string `json:"birthPlace"`
	Nationality                  string `json:"nationality"`
	IssuingCountry               string `json:"issuingCountry"`
	PassportNumber               string `json:"passportNumber"`
	PassportType                 string `json:"passportType"`
	NationalIdentificationNumber string `json:"nationalIdentificationNumber"`
	IssuingAuthority             string `json:"issuingAuthority"`
	IssueDate                    string `json:"issueDate"`
	ExpirationDate               string `json:"expirationDate"`
}

type WireField struct {
	Name     string  `json:"name"`
	Value    *string `json:"value"`
	Type     int     `json:"type"`
	LinkedID *int    `json:"linkedId,omitempty"`
}

type WirePasswordHistory struct {
	Password     string `json:"password"`
	LastUsedDate string `json:"lastUsedDate"`
}

// FlexSize unmarshals Bitwarden's attachment size field, which servers emit
// as either a JSON string ("1234") or an integer (1234).
type FlexSize int64

func (fs *FlexSize) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		*fs = 0
		return nil
	}
	var n int64
	if err := json.Unmarshal(data, &n); err == nil {
		*fs = FlexSize(n)
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		if s == "" {
			*fs = 0
			return nil
		}
		var parsed int64
		if _, err := fmt.Sscan(s, &parsed); err != nil {
			return err
		}
		*fs = FlexSize(parsed)
		return nil
	}
	return fmt.Errorf("invalid attachment size %s", string(data))
}

func (fs FlexSize) MarshalJSON() ([]byte, error) {
	return json.Marshal(fmt.Sprintf("%d", int64(fs)))
}

type WireAttachment struct {
	ID       string   `json:"id"`
	URL      string   `json:"url"`
	FileName string   `json:"fileName"`
	Size     FlexSize `json:"size"`
	SizeName string   `json:"sizeName"`
	Key      *string  `json:"key"`
}

type WireCipher struct {
	ID                  string                 `json:"id"`
	Type                int                    `json:"type"`
	Name                string                 `json:"name"`
	Notes               *string                `json:"notes"`
	FolderID            *string                `json:"folderId"`
	Favorite            bool                   `json:"favorite"`
	Reprompt            int                    `json:"reprompt"`
	Key                 *string                `json:"key,omitempty"`
	Fields              []WireField            `json:"fields"`
	Attachments         []WireAttachment       `json:"attachments"`
	Login               *WireLogin             `json:"login"`
	Card                *WireCard              `json:"card"`
	Identity            *WireIdentity          `json:"identity"`
	SSHKey              *WireSSHKey            `json:"sshKey"`
	BankAccount         *WireBankAccount       `json:"bankAccount"`
	DriversLicense      *WireDriversLicense    `json:"driversLicense"`
	Passport            *WirePassport          `json:"passport"`
	OrganizationID      *string                `json:"organizationId"`
	CollectionIDs       []string               `json:"collectionIds"`
	Edit                bool                   `json:"edit"`
	ViewPassword        bool                   `json:"viewPassword"`
	OrganizationUseTotp bool                   `json:"organizationUseTotp"`
	Permissions         *WireCipherPermissions `json:"permissions,omitempty"`
	CreationDate        string                 `json:"creationDate"`
	RevisionDate        string                 `json:"revisionDate"`
	DeletedDate         *string                `json:"deletedDate"`
	PasswordHistory     []WirePasswordHistory  `json:"passwordHistory"`
	// Raw is the cipher's JSON exactly as the server sent it, captured by
	// UnmarshalJSON. An edit patches this object instead of rebuilding one
	// from the fields above, so keys this version does not model survive a
	// save. Nil for a WireCipher built in Go (tests) rather than decoded.
	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON keeps the object's raw bytes as well as its known fields.
func (w *WireCipher) UnmarshalJSON(data []byte) error {
	type plain WireCipher
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*w = WireCipher(p)
	w.Raw = append(json.RawMessage(nil), data...)
	return nil
}

// MarshalJSON writes the cipher as the server sent it when its raw bytes
// are known — so the encrypted offline cache round-trips every field,
// including keys this version does not model — and otherwise writes the
// known fields.
func (w WireCipher) MarshalJSON() ([]byte, error) {
	if len(w.Raw) > 0 {
		return w.Raw, nil
	}
	type plain WireCipher
	p := plain(w)
	p.Raw = nil
	return json.Marshal(p)
}

// patchRaw applies fn to the cipher's raw JSON object, when its raw bytes
// are known, so a local snapshot change (trash, move, attachment removal)
// stays in step with the fields beside it. A cipher decoded from a server
// response always has the raw; one built in Go has none to patch.
func patchRaw(w *WireCipher, fn func(m map[string]any)) {
	if len(w.Raw) == 0 {
		return
	}
	var m map[string]any
	if json.Unmarshal(w.Raw, &m) != nil {
		return
	}
	fn(m)
	if b, err := json.Marshal(m); err == nil {
		w.Raw = b
	}
}

// parseWireTime reads a server timestamp; a timestamp that is not one
// leaves the zero time.
func parseWireTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// FormatWireTime writes a time as the server writes one: RFC 3339 in UTC
// with microseconds.
func FormatWireTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000000Z")
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// keyPair holds one 32-byte encryption key + 32-byte MAC key pair (personal
// user key, organization key, or per-cipher symmetric key).
type keyPair struct {
	enc []byte
	mac []byte
}

func (k keyPair) dec(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	return crypto.DecryptString(v, k.enc, k.mac)
}

func (k keyPair) decOpt(v *string) (string, error) {
	if v == nil || *v == "" {
		return "", nil
	}
	return crypto.DecryptString(*v, k.enc, k.mac)
}

func (k keyPair) encStr(v string) (string, error) {
	return crypto.EncryptString(v, k.enc, k.mac)
}

func (k keyPair) encPtr(v string, keepEmpty bool) (*string, error) {
	if v == "" && !keepEmpty {
		return nil, nil
	}
	e, err := k.encStr(v)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// Dec decrypts a string the session's key encrypts; an empty string stays
// empty without touching the cipher.
func (s *Session) Dec(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	enc, mac := s.keys()
	return crypto.DecryptString(v, enc, mac)
}

// Enc encrypts a string under the session's personal user key.
func (s *Session) Enc(v string) (string, error) {
	enc, mac := s.keys()
	return crypto.EncryptString(v, enc, mac)
}

// decryptOrganizations converts wire organizations into domain organizations
// and unwraps each active organization's symmetric key via the user's RSA
// private key. An organization whose key cannot be unwrapped is kept in the
// list without an active key in memory so personal items remain usable.
func (s *Session) decryptOrganizations(wires []WireOrganization) []vault.Organization {
	out := make([]vault.Organization, 0, len(wires))
	priv, _ := s.ensurePrivateKey()
	unwrapped := make(map[string][]byte, len(wires))
	for _, w := range wires {
		org := vault.Organization{
			ID:                                   w.ID,
			Name:                                 w.Name,
			Type:                                 w.Type,
			Status:                               w.Status,
			Enabled:                              w.Enabled,
			UseTotp:                              w.UseTotp,
			LimitCollectionCreation:              w.LimitCollectionCreation,
			LimitCollectionDeletion:              w.LimitCollectionDeletion,
			LimitItemDeletion:                    w.LimitItemDeletion,
			AllowAdminAccessToAllCollectionItems: w.AllowAdminAccessToAllCollectionItems,
			UseGroups:                            w.UseGroups,
		}
		if w.Permissions != nil {
			org.Permissions = vault.OrgPermissions{
				CreateNewCollections:      w.Permissions.CreateNewCollections,
				EditAnyCollection:         w.Permissions.EditAnyCollection,
				DeleteAnyCollection:       w.Permissions.DeleteAnyCollection,
				EditAssignedCollections:   w.Permissions.EditAssignedCollections,
				DeleteAssignedCollections: w.Permissions.DeleteAssignedCollections,
			}
		}
		out = append(out, org)
		if !org.Active() || w.Key == "" || priv == nil {
			continue
		}
		orgKey, err := crypto.DecryptRSA(w.Key, priv)
		if err != nil || len(orgKey) != 64 {
			continue
		}
		unwrapped[w.ID] = orgKey
	}
	s.setOrgKeys(unwrapped)
	return out
}

// decryptCollections decrypts collection names using their owning organization's
// unwrapped key. Collections whose organization key is unavailable are skipped.
func (s *Session) decryptCollections(wires []WireCollection) []vault.Collection {
	out := make([]vault.Collection, 0, len(wires))
	for _, w := range wires {
		kp, ok := s.orgKeyPair(w.OrganizationID)
		if !ok {
			continue
		}
		name, err := kp.dec(w.Name)
		if err != nil {
			continue
		}
		out = append(out, vault.Collection{
			ID:             w.ID,
			OrganizationID: w.OrganizationID,
			Name:           name,
			ExternalID:     derefString(w.ExternalID),
			ReadOnly:       w.ReadOnly,
			HidePasswords:  w.HidePasswords,
			Manage:         w.Manage,
		})
	}
	return out
}

// decryptFolders turns the wire folders into the vault's: names are
// decrypted, and a folder whose name cannot be decrypted is left out.
func (s *Session) decryptFolders(wires []WireFolder) ([]vault.Folder, error) {
	out := make([]vault.Folder, 0, len(wires))
	for _, w := range wires {
		name, err := s.Dec(w.Name)
		if err != nil {
			return nil, fmt.Errorf("folder %s: %w", w.ID, err)
		}
		out = append(out, vault.Folder{ID: w.ID, Name: name})
	}
	return out, nil
}

// decryptCiphers turns the wire ciphers into the vault's. Organization ciphers
// whose organization key is unavailable (unconfirmed/disabled org) are skipped;
// a cipher whose content fails to decrypt with an available key is reported as
// an error rather than shown as garbage.
func (s *Session) decryptCiphers(wires []WireCipher) ([]vault.Cipher, error) {
	out := make([]vault.Cipher, 0, len(wires))
	for _, w := range wires {
		if orgID := derefString(w.OrganizationID); orgID != "" {
			if _, ok := s.orgKeyPair(orgID); !ok {
				continue
			}
		}
		c, err := s.decryptCipher(w)
		if err != nil {
			return nil, fmt.Errorf("cipher %s: %w", w.ID, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Session) decryptCipher(w WireCipher) (vault.Cipher, error) {
	orgID := derefString(w.OrganizationID)
	encKey := derefString(w.Key)
	kp, err := s.cipherKeyPair(orgID, encKey)
	if err != nil {
		return vault.Cipher{}, err
	}
	c := vault.Cipher{
		ID:                  w.ID,
		Type:                vault.CipherType(w.Type),
		Favorite:            w.Favorite,
		Reprompt:            w.Reprompt,
		OrganizationID:      orgID,
		CollectionIDs:       append([]string(nil), w.CollectionIDs...),
		Key:                 encKey,
		Edit:                w.Edit,
		ViewPassword:        w.ViewPassword,
		OrganizationUseTotp: w.OrganizationUseTotp,
		CreatedAt:           parseWireTime(w.CreationDate),
		UpdatedAt:           parseWireTime(w.RevisionDate),
		FolderID:            derefString(w.FolderID),
		Raw:                 append(json.RawMessage(nil), w.Raw...),
		RevisionDate:        w.RevisionDate,
	}
	if w.Permissions != nil {
		c.HasPermissions = true
		c.PermDelete = w.Permissions.Delete
		c.PermRestore = w.Permissions.Restore
	}
	name, err := kp.dec(w.Name)
	if err != nil {
		return vault.Cipher{}, err
	}
	c.Name = name
	if c.Notes, err = kp.decOpt(w.Notes); err != nil {
		return vault.Cipher{}, err
	}
	if w.DeletedDate != nil && *w.DeletedDate != "" {
		t := parseWireTime(*w.DeletedDate)
		c.DeletedAt = &t
	}
	if len(w.PasswordHistory) > 0 {
		c.PasswordHistory = make([]vault.PasswordHistoryEntry, 0, len(w.PasswordHistory))
		for _, ph := range w.PasswordHistory {
			pw, err := kp.dec(ph.Password)
			if err != nil {
				return vault.Cipher{}, err
			}
			c.PasswordHistory = append(c.PasswordHistory, vault.PasswordHistoryEntry{
				Password:     pw,
				LastUsedDate: parseWireTime(ph.LastUsedDate),
			})
		}
	}
	if len(w.Fields) > 0 {
		c.Fields = make([]vault.Field, 0, len(w.Fields))
		for _, f := range w.Fields {
			fn, err := kp.dec(f.Name)
			if err != nil {
				return vault.Cipher{}, err
			}
			fv, err := kp.decOpt(f.Value)
			if err != nil {
				return vault.Cipher{}, err
			}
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
			c.Fields = append(c.Fields, vault.Field{Name: fn, Value: fv, Type: ft, LinkedID: linkedID})
		}
	}
	if len(w.Attachments) > 0 {
		c.Attachments = make([]vault.Attachment, 0, len(w.Attachments))
		for _, a := range w.Attachments {
			fn, err := kp.dec(a.FileName)
			if err != nil {
				return vault.Cipher{}, err
			}
			c.Attachments = append(c.Attachments, vault.Attachment{
				ID:       a.ID,
				FileName: fn,
				Size:     int64(a.Size),
				SizeName: a.SizeName,
				Key:      derefString(a.Key),
				URL:      a.URL,
			})
		}
	}
	// A cipher type this version does not model keeps only its common
	// fields: its payload is left encrypted and unread, and the raw JSON is
	// kept for patching if the server ever accepts an edit from us (it will
	// not: the item is read-only, see vault.Cipher.ReadOnly).
	switch c.Type {
	case vault.TypeLogin:
		if w.Login != nil {
			l := &vault.Login{}
			if l.Username, err = kp.dec(w.Login.Username); err != nil {
				return vault.Cipher{}, err
			}
			if l.Password, err = kp.dec(w.Login.Password); err != nil {
				return vault.Cipher{}, err
			}
			if l.TOTP, err = kp.decOpt(w.Login.Totp); err != nil {
				return vault.Cipher{}, err
			}
			if w.Login.PasswordRevisionDate != nil {
				l.PasswordRevisionDate = parseWireTime(*w.Login.PasswordRevisionDate)
			}
			for _, u := range w.Login.URIs {
				uri, err := kp.dec(u.URI)
				if err != nil {
					return vault.Cipher{}, err
				}
				lu := vault.LoginURI{URI: uri}
				if u.Match != nil {
					m := vault.URIMatch(*u.Match)
					lu.Match = &m
				}
				l.URIs = append(l.URIs, lu)
			}
			if len(w.Login.Fido2Credentials) > 0 && string(w.Login.Fido2Credentials) != "null" {
				l.Fido2 = append(json.RawMessage(nil), w.Login.Fido2Credentials...)
				passkeys, unreadable, err := decryptPasskeys(kp, w.Login.Fido2Credentials)
				if err != nil {
					return vault.Cipher{}, err
				}
				l.Passkeys = passkeys
				l.UnreadablePasskeys = unreadable
			}
			c.Login = l
		}
	case vault.TypeCard:
		if w.Card != nil {
			k := &vault.Card{}
			if k.CardholderName, err = kp.dec(w.Card.CardholderName); err != nil {
				return vault.Cipher{}, err
			}
			if k.Brand, err = kp.dec(w.Card.Brand); err != nil {
				return vault.Cipher{}, err
			}
			if k.Number, err = kp.dec(w.Card.Number); err != nil {
				return vault.Cipher{}, err
			}
			if k.ExpMonth, err = kp.dec(w.Card.ExpMonth); err != nil {
				return vault.Cipher{}, err
			}
			if k.ExpYear, err = kp.dec(w.Card.ExpYear); err != nil {
				return vault.Cipher{}, err
			}
			if k.Code, err = kp.dec(w.Card.Code); err != nil {
				return vault.Cipher{}, err
			}
			c.Card = k
		}
	case vault.TypeIdentity:
		if w.Identity != nil {
			i := &vault.Identity{}
			for _, pair := range []struct {
				dst *string
				src string
			}{
				{&i.Title, w.Identity.Title}, {&i.FirstName, w.Identity.FirstName},
				{&i.MiddleName, w.Identity.MiddleName}, {&i.LastName, w.Identity.LastName},
				{&i.Address1, w.Identity.Address1}, {&i.Address2, w.Identity.Address2},
				{&i.Address3, w.Identity.Address3}, {&i.City, w.Identity.City},
				{&i.State, w.Identity.State}, {&i.PostalCode, w.Identity.PostalCode},
				{&i.Country, w.Identity.Country}, {&i.Company, w.Identity.Company},
				{&i.Email, w.Identity.Email}, {&i.Phone, w.Identity.Phone},
				{&i.SSN, w.Identity.SSN}, {&i.Username, w.Identity.Username},
				{&i.PassportNumber, w.Identity.PassportNumber}, {&i.LicenseNumber, w.Identity.LicenseNumber},
			} {
				v, err := kp.dec(pair.src)
				if err != nil {
					return vault.Cipher{}, err
				}
				*pair.dst = v
			}
			c.Identity = i
		}
	case vault.TypeSSHKey:
		if w.SSHKey != nil {
			sk := &vault.SSHKey{}
			if sk.PrivateKey, err = kp.dec(w.SSHKey.PrivateKey); err != nil {
				return vault.Cipher{}, err
			}
			if sk.PublicKey, err = kp.dec(w.SSHKey.PublicKey); err != nil {
				return vault.Cipher{}, err
			}
			if sk.KeyFingerprint, err = kp.dec(w.SSHKey.KeyFingerprint); err != nil {
				return vault.Cipher{}, err
			}
			c.SSHKey = sk
		}
	case vault.TypeBankAccount:
		if w.BankAccount != nil {
			b := &vault.BankAccount{}
			for _, pair := range []struct {
				dst *string
				src string
			}{
				{&b.BankName, w.BankAccount.BankName},
				{&b.NameOnAccount, w.BankAccount.NameOnAccount},
				{&b.AccountType, w.BankAccount.AccountType},
				{&b.AccountNumber, w.BankAccount.AccountNumber},
				{&b.RoutingNumber, w.BankAccount.RoutingNumber},
				{&b.BranchNumber, w.BankAccount.BranchNumber},
				{&b.PIN, w.BankAccount.PIN},
				{&b.SwiftCode, w.BankAccount.SwiftCode},
				{&b.IBAN, w.BankAccount.IBAN},
				{&b.BankContactPhone, w.BankAccount.BankContactPhone},
			} {
				v, err := kp.dec(pair.src)
				if err != nil {
					return vault.Cipher{}, err
				}
				*pair.dst = v
			}
			c.BankAccount = b
		}
	case vault.TypeDriversLicense:
		if w.DriversLicense != nil {
			d := &vault.DriversLicense{}
			for _, pair := range []struct {
				dst *string
				src string
			}{
				{&d.FirstName, w.DriversLicense.FirstName},
				{&d.MiddleName, w.DriversLicense.MiddleName},
				{&d.LastName, w.DriversLicense.LastName},
				{&d.DateOfBirth, w.DriversLicense.DateOfBirth},
				{&d.LicenseNumber, w.DriversLicense.LicenseNumber},
				{&d.IssuingCountry, w.DriversLicense.IssuingCountry},
				{&d.IssuingState, w.DriversLicense.IssuingState},
				{&d.IssueDate, w.DriversLicense.IssueDate},
				{&d.ExpirationDate, w.DriversLicense.ExpirationDate},
				{&d.IssuingAuthority, w.DriversLicense.IssuingAuthority},
				{&d.LicenseClass, w.DriversLicense.LicenseClass},
			} {
				v, err := kp.dec(pair.src)
				if err != nil {
					return vault.Cipher{}, err
				}
				*pair.dst = v
			}
			c.DriversLicense = d
		}
	case vault.TypePassport:
		if w.Passport != nil {
			p := &vault.Passport{}
			for _, pair := range []struct {
				dst *string
				src string
			}{
				{&p.Surname, w.Passport.Surname},
				{&p.GivenName, w.Passport.GivenName},
				{&p.DateOfBirth, w.Passport.DateOfBirth},
				{&p.Sex, w.Passport.Sex},
				{&p.BirthPlace, w.Passport.BirthPlace},
				{&p.Nationality, w.Passport.Nationality},
				{&p.IssuingCountry, w.Passport.IssuingCountry},
				{&p.PassportNumber, w.Passport.PassportNumber},
				{&p.PassportType, w.Passport.PassportType},
				{&p.NationalIdentificationNumber, w.Passport.NationalIdentificationNumber},
				{&p.IssuingAuthority, w.Passport.IssuingAuthority},
				{&p.IssueDate, w.Passport.IssueDate},
				{&p.ExpirationDate, w.Passport.ExpirationDate},
			} {
				v, err := kp.dec(pair.src)
				if err != nil {
					return vault.Cipher{}, err
				}
				*pair.dst = v
			}
			c.Passport = p
		}
	}
	return c, nil
}

// ErrUnsupportedType is returned when a write names a cipher type this
// version does not model: its payload cannot be encrypted back safely, so
// the item is read-only and the write is refused rather than made lossy.
var ErrUnsupportedType = errors.New("cipher type is not supported by this version")

// ErrServerUnsupportedType is returned when the server's API version is too
// old to store the dedicated bank account, driver's license or passport
// cipher types (Vaultwarden 1.30.5 and earlier refuse types 6-8).
var ErrServerUnsupportedType = errors.New("server does not support this item type")

// IsStaleEdit reports whether err is the server refusing an edit made from
// an out-of-date copy: an item someone else changed since it was synced.
// Vaultwarden answers 400 with "The client copy of this cipher is out of
// date"; some servers answer 412. The caller should resync and let the
// user try again on the fresh copy.
func IsStaleEdit(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	if ae.Status == http.StatusPreconditionFailed {
		return true
	}
	return ae.Status == http.StatusBadRequest && strings.Contains(strings.ToLower(ae.Message), "out of date")
}

// encryptCipher builds the JSON body the server stores: the common fields
// encrypted, and the type's own object encrypted under its key ("login",
// "card", "identity", "sshKey", "secureNote"). When c carries the server's
// raw object, the body is that object patched with the encrypted fields, so
// keys this version does not model (a per-item key, a newer server's
// property) survive the save. The revision the copy came from is sent as
// lastKnownRevisionDate so the server refuses the edit if the item changed
// meanwhile.
func (s *Session) encryptCipher(c vault.Cipher) (map[string]any, error) {
	if c.Type == 0 {
		c.Type = vault.TypeLogin
	}
	if !c.Type.Supported() {
		return nil, fmt.Errorf("%w (%d)", ErrUnsupportedType, int(c.Type))
	}
	if c.Type >= vault.TypeBankAccount && s.API != nil && !s.API.supportsNewCipherTypes() {
		return nil, fmt.Errorf("%w (%d)", ErrServerUnsupportedType, int(c.Type))
	}
	kp, err := s.cipherKeyPair(c.OrganizationID, c.Key)
	if err != nil {
		return nil, err
	}
	name, err := kp.encStr(c.Name)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, errors.New("the cipher has no name")
	}
	body := map[string]any{}
	if len(c.Raw) > 0 {
		var existing map[string]any
		if err := json.Unmarshal(c.Raw, &existing); err == nil {
			body = existing
		}
	}
	// Bitwarden serves the fields a second time sealed in a `data` blob
	// (v2 accounts). Sent back unchanged it would win over the fields just
	// edited, and the server would keep the old password; we edit the
	// fields themselves, so the stale blob never goes back.
	delete(body, "data")
	delete(body, "dataEnc")
	body["type"] = int(c.Type)
	body["name"] = name
	body["favorite"] = c.Favorite
	body["reprompt"] = c.Reprompt
	body["folderId"] = nil
	body["organizationId"] = nil
	body["notes"] = nil
	body["fields"] = nil
	if c.OrganizationID != "" {
		body["organizationId"] = c.OrganizationID
	}
	if c.Key != "" {
		body["key"] = c.Key
	} else {
		delete(body, "key")
	}
	if c.RevisionDate != "" {
		body["lastKnownRevisionDate"] = c.RevisionDate
	} else {
		body["lastKnownRevisionDate"] = nil
	}
	// Vaultwarden 2026.6 requires encryptedFor on every cipher write, the
	// account the cipher is written for. That includes organization items,
	// which Vaultwarden 1.37.5 answers 422 to without it.
	if s.UserID != "" {
		body["encryptedFor"] = s.UserID
	}
	if c.FolderID != "" {
		body["folderId"] = c.FolderID
	}
	if c.Notes != "" {
		n, err := kp.encStr(c.Notes)
		if err != nil {
			return nil, err
		}
		body["notes"] = n
	}
	if len(c.Fields) > 0 {
		fields := make([]map[string]any, 0, len(c.Fields))
		for _, f := range c.Fields {
			fn, err := kp.encStr(f.Name)
			if err != nil {
				return nil, err
			}
			if f.Type == vault.FieldLinked {
				entry := map[string]any{"name": fn, "value": nil, "type": 3, "linkedId": nil}
				if f.LinkedID != nil {
					entry["linkedId"] = *f.LinkedID
				}
				fields = append(fields, entry)
				continue
			}
			fv, err := kp.encPtr(f.Value, true)
			if err != nil {
				return nil, err
			}
			ft := 0
			switch f.Type {
			case vault.FieldHidden:
				ft = 1
			case vault.FieldBoolean:
				ft = 2
			}
			fields = append(fields, map[string]any{"name": fn, "value": *fv, "type": ft})
		}
		body["fields"] = fields
	}
	if len(c.PasswordHistory) > 0 {
		hist := make([]map[string]any, 0, len(c.PasswordHistory))
		for _, ph := range c.PasswordHistory {
			enc, err := kp.encStr(ph.Password)
			if err != nil {
				return nil, err
			}
			ts := ph.LastUsedDate
			if ts.IsZero() {
				ts = time.Now().UTC()
			}
			hist = append(hist, map[string]any{
				"password":     enc,
				"lastUsedDate": FormatWireTime(ts),
			})
		}
		body["passwordHistory"] = hist
	}
	switch c.Type {
	case vault.TypeLogin:
		l := c.Login
		if l == nil {
			l = &vault.Login{}
		}
		username, err := kp.encStr(l.Username)
		if err != nil {
			return nil, err
		}
		password, err := kp.encStr(l.Password)
		if err != nil {
			return nil, err
		}
		totp, err := kp.encPtr(l.TOTP, false)
		if err != nil {
			return nil, err
		}
		data := map[string]any{
			"username": username,
			"password": password,
			"totp":     nil,
		}
		if totp != nil {
			data["totp"] = *totp
		}
		if !l.PasswordRevisionDate.IsZero() {
			data["passwordRevisionDate"] = FormatWireTime(l.PasswordRevisionDate)
		}
		uris := make([]map[string]any, 0, len(l.URIs))
		for _, u := range l.URIs {
			enc, err := kp.encStr(u.URI)
			if err != nil {
				return nil, err
			}
			m := map[string]any{"uri": enc, "match": nil}
			if u.Match != nil {
				m["match"] = int(*u.Match)
			}
			uris = append(uris, m)
		}
		data["uris"] = uris
		passkeys, err := encryptPasskeys(kp, l.Passkeys, l.UnreadablePasskeys, len(l.Fido2) > 0)
		if err != nil {
			return nil, err
		}
		if passkeys != nil {
			data["fido2Credentials"] = passkeys
		} else {
			delete(data, "fido2Credentials")
		}
		body["login"] = mergeWireObject(takeRawObject(body, "login"), data)
	case vault.TypeNote:
		body["secureNote"] = map[string]any{"type": 0}
	case vault.TypeCard:
		k := c.Card
		if k == nil {
			k = &vault.Card{}
		}
		data := map[string]any{}
		for _, pair := range []struct {
			key string
			val string
		}{
			{"cardholderName", k.CardholderName}, {"brand", k.Brand}, {"number", k.Number},
			{"expMonth", k.ExpMonth}, {"expYear", k.ExpYear}, {"code", k.Code},
		} {
			enc, err := kp.encStr(pair.val)
			if err != nil {
				return nil, err
			}
			data[pair.key] = enc
		}
		body["card"] = mergeWireObject(takeRawObject(body, "card"), data)
	case vault.TypeIdentity:
		i := c.Identity
		if i == nil {
			i = &vault.Identity{}
		}
		data := map[string]any{}
		for _, pair := range []struct {
			key string
			val string
		}{
			{"title", i.Title}, {"firstName", i.FirstName}, {"middleName", i.MiddleName},
			{"lastName", i.LastName}, {"address1", i.Address1}, {"address2", i.Address2},
			{"address3", i.Address3}, {"city", i.City}, {"state", i.State},
			{"postalCode", i.PostalCode}, {"country", i.Country}, {"company", i.Company},
			{"email", i.Email}, {"phone", i.Phone}, {"ssn", i.SSN}, {"username", i.Username},
			{"passportNumber", i.PassportNumber}, {"licenseNumber", i.LicenseNumber},
		} {
			enc, err := kp.encStr(pair.val)
			if err != nil {
				return nil, err
			}
			data[pair.key] = enc
		}
		body["identity"] = mergeWireObject(takeRawObject(body, "identity"), data)
	case vault.TypeSSHKey:
		sk := c.SSHKey
		if sk == nil {
			sk = &vault.SSHKey{}
		}
		data := map[string]any{}
		for _, pair := range []struct {
			key string
			val string
		}{
			{"privateKey", sk.PrivateKey}, {"publicKey", sk.PublicKey}, {"keyFingerprint", sk.KeyFingerprint},
		} {
			enc, err := kp.encStr(pair.val)
			if err != nil {
				return nil, err
			}
			data[pair.key] = enc
		}
		body["sshKey"] = mergeWireObject(takeRawObject(body, "sshKey"), data)
	case vault.TypeBankAccount:
		b := c.BankAccount
		if b == nil {
			b = &vault.BankAccount{}
		}
		data := map[string]any{}
		for _, pair := range []struct {
			key string
			val string
		}{
			{"bankName", b.BankName}, {"nameOnAccount", b.NameOnAccount},
			{"accountType", b.AccountType}, {"accountNumber", b.AccountNumber},
			{"routingNumber", b.RoutingNumber}, {"branchNumber", b.BranchNumber},
			{"pin", b.PIN}, {"swiftCode", b.SwiftCode}, {"iban", b.IBAN},
			{"bankContactPhone", b.BankContactPhone},
		} {
			enc, err := kp.encStr(pair.val)
			if err != nil {
				return nil, err
			}
			data[pair.key] = enc
		}
		body["bankAccount"] = mergeWireObject(takeRawObject(body, "bankAccount"), data)
	case vault.TypeDriversLicense:
		d := c.DriversLicense
		if d == nil {
			d = &vault.DriversLicense{}
		}
		data := map[string]any{}
		for _, pair := range []struct {
			key string
			val string
		}{
			{"firstName", d.FirstName}, {"middleName", d.MiddleName},
			{"lastName", d.LastName}, {"dateOfBirth", d.DateOfBirth},
			{"licenseNumber", d.LicenseNumber}, {"issuingCountry", d.IssuingCountry},
			{"issuingState", d.IssuingState}, {"issueDate", d.IssueDate},
			{"expirationDate", d.ExpirationDate}, {"issuingAuthority", d.IssuingAuthority},
			{"licenseClass", d.LicenseClass},
		} {
			enc, err := kp.encStr(pair.val)
			if err != nil {
				return nil, err
			}
			data[pair.key] = enc
		}
		body["driversLicense"] = mergeWireObject(takeRawObject(body, "driversLicense"), data)
	case vault.TypePassport:
		p := c.Passport
		if p == nil {
			p = &vault.Passport{}
		}
		data := map[string]any{}
		for _, pair := range []struct {
			key string
			val string
		}{
			{"surname", p.Surname}, {"givenName", p.GivenName},
			{"dateOfBirth", p.DateOfBirth}, {"sex", p.Sex},
			{"birthPlace", p.BirthPlace}, {"nationality", p.Nationality},
			{"issuingCountry", p.IssuingCountry}, {"passportNumber", p.PassportNumber},
			{"passportType", p.PassportType},
			{"nationalIdentificationNumber", p.NationalIdentificationNumber},
			{"issuingAuthority", p.IssuingAuthority}, {"issueDate", p.IssueDate},
			{"expirationDate", p.ExpirationDate},
		} {
			enc, err := kp.encStr(pair.val)
			if err != nil {
				return nil, err
			}
			data[pair.key] = enc
		}
		body["passport"] = mergeWireObject(takeRawObject(body, "passport"), data)
	}
	return body, nil
}

// takeRawObject returns and removes a type object from a raw cipher map,
// matching the key case-insensitively: Vaultwarden 1.30.5 upper-cases the
// first letter of every key ("Login" vs "login"), and leaving the old key
// beside the lower-camel one would either lose its unknown fields or write
// duplicates. The lower-camel object is added back by the caller.
func takeRawObject(body map[string]any, key string) any {
	if obj, ok := body[key]; ok {
		delete(body, key)
		return obj
	}
	for k, v := range body {
		if strings.EqualFold(k, key) {
			delete(body, k)
			return v
		}
	}
	return nil
}

// mergeWireObject puts data's keys into the type's existing wire object
// when one came with the raw cipher, keeping any keys this version does not
// model; without an existing object (a new item) it is data itself. Keys
// match case-insensitively so a PascalCase object from Vaultwarden 1.30.5
// cannot leave both "Fido2Credentials" and "fido2Credentials" in one body.
func mergeWireObject(existing any, data map[string]any) map[string]any {
	obj, ok := existing.(map[string]any)
	if !ok {
		return data
	}
	out := make(map[string]any, len(obj)+len(data))
	maps.Copy(out, obj)
	for k, v := range data {
		for existingKey := range out {
			if strings.EqualFold(existingKey, k) {
				delete(out, existingKey)
			}
		}
		out[k] = v
	}
	return out
}
