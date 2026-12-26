package bitwarden

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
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

// WireCipherData is a cipher's `data` field. Bitwarden V2 servers send a
// string holding a SealedCipherBlob; Vaultwarden 1.30.5 answers with a
// PascalCase object mirroring the cipher's decrypted details instead. Only
// the string form is a V2 blob — the legacy object is ignored so older
// servers still decode.
type WireCipherData string

func (d *WireCipherData) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		*d = ""
		return nil
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err != nil {
			return err
		}
		*d = WireCipherData(s)
		return nil
	}
	// Legacy object form (Vaultwarden 1.30.5's Data mirror): not a blob.
	*d = ""
	return nil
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
	Data                WireCipherData         `json:"data,omitempty"`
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
	ArchivedDate        *string                `json:"archivedDate,omitempty"`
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

// keyPair holds one symmetric key (personal user key, organization key, or
// per-cipher symmetric key), supporting both V1 AES-256-CBC-HMAC and V2 COSE
// symmetric keys.
type keyPair struct {
	sym *crypto.SymmetricKey
	enc []byte
	mac []byte
}

func newKeyPair(sym *crypto.SymmetricKey) keyPair {
	if sym == nil {
		return keyPair{}
	}
	enc, mac, _ := sym.EncMacKeys()
	return keyPair{sym: sym, enc: enc, mac: mac}
}

func (k keyPair) symmetricKey() (*crypto.SymmetricKey, error) {
	if k.sym != nil {
		return k.sym, nil
	}
	if len(k.enc) == 32 && len(k.mac) == 32 {
		return crypto.NewAes256CBCHMACKey(k.enc, k.mac)
	}
	return nil, errors.New("missing symmetric key")
}

func (k keyPair) dec(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	if k.sym != nil {
		return k.sym.DecryptString(v)
	}
	return crypto.DecryptString(v, k.enc, k.mac)
}

func (k keyPair) decOpt(v *string) (string, error) {
	if v == nil || *v == "" {
		return "", nil
	}
	return k.dec(*v)
}

func (k keyPair) encStr(v string) (string, error) {
	if k.sym != nil {
		return k.sym.EncryptString(v)
	}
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

func (k keyPair) unwrapSymmetricKey(wrapped string) (*crypto.SymmetricKey, error) {
	sym, err := k.symmetricKey()
	if err != nil {
		return nil, err
	}
	return sym.UnwrapSymmetricKey(wrapped)
}

func (k keyPair) wrapSymmetricKey(target *crypto.SymmetricKey) (string, error) {
	sym, err := k.symmetricKey()
	if err != nil {
		return "", err
	}
	return sym.WrapSymmetricKey(target)
}

// Dec decrypts a string the session's key encrypts; an empty string stays
// empty without touching the cipher.
func (s *Session) Dec(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	uk, err := s.userSymmetricKey()
	if err != nil {
		return "", err
	}
	return uk.DecryptString(v)
}

// Enc encrypts a string under the session's personal user key.
func (s *Session) Enc(v string) (string, error) {
	uk, err := s.userSymmetricKey()
	if err != nil {
		return "", err
	}
	return uk.EncryptString(v)
}

// decryptOrganizations converts wire organizations into domain organizations
// and unwraps each active organization's symmetric key via the user's RSA
// private key. An organization whose key cannot be unwrapped is kept in the
// list without an active key in memory so personal items remain usable.
func (s *Session) decryptOrganizations(wires []WireOrganization) []vault.Organization {
	out := make([]vault.Organization, 0, len(wires))
	priv, _ := s.ensurePrivateKey()
	unwrapped := make(map[string]*crypto.SymmetricKey, len(wires))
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
		orgKeyBytes, err := crypto.DecryptRSA(w.Key, priv)
		if err != nil {
			continue
		}
		orgSym, perr := crypto.ValidateEncodedUserKey(orgKeyBytes)
		clear(orgKeyBytes)
		if perr != nil {
			continue
		}
		unwrapped[w.ID] = orgSym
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
