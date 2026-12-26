package vault

import (
	"encoding/json"
	"time"
)

// CipherType is what a cipher holds, as Bitwarden numbers it: the one field
// that says which of the data fields is filled.
//
// See https://github.com/bitwarden/server/blob/main/src/Core/Vault/Enums/CipherType.cs
type CipherType int

const (
	TypeLogin          CipherType = 1
	TypeNote           CipherType = 2
	TypeCard           CipherType = 3
	TypeIdentity       CipherType = 4
	TypeSSHKey         CipherType = 5
	TypeBankAccount    CipherType = 6
	TypeDriversLicense CipherType = 7
	TypePassport       CipherType = 8
)

// AccountSecurity is the account-level, non-secret security metadata the
// server's /sync profile reports. It holds no scan results and no secrets.
// TwoFactorEnabled is nil when the server did not include the field (older
// servers or an offline snapshot), so the UI can say "unknown" instead of
// warning.
type AccountSecurity struct {
	TwoFactorEnabled *bool
	SyncedAt         time.Time
}

// Supported reports whether this app models the type's payload: treats,
// encrypts and edits it. The eight Bitwarden types through passport are
// modelled; a newer server's unknown type is shown read-only, its encrypted
// payload left untouched.
func (t CipherType) Supported() bool {
	switch t {
	case TypeLogin, TypeNote, TypeCard, TypeIdentity, TypeSSHKey,
		TypeBankAccount, TypeDriversLicense, TypePassport:
		return true
	}
	return false
}

// Label is the name of a type, as the type filter shows it.
func (t CipherType) Label() string {
	switch t {
	case TypeLogin:
		return "Logins"
	case TypeNote:
		return "Notes"
	case TypeCard:
		return "Cards"
	case TypeIdentity:
		return "Identities"
	case TypeSSHKey:
		return "SSH keys"
	case TypeBankAccount:
		return "Bank accounts"
	case TypeDriversLicense:
		return "Driver's licenses"
	case TypePassport:
		return "Passports"
	}
	return "Items"
}

// Noun is the type in one item's line, as the detail header shows it.
func (t CipherType) Noun() string {
	switch t {
	case TypeLogin:
		return "Login"
	case TypeNote:
		return "Secure note"
	case TypeCard:
		return "Card"
	case TypeIdentity:
		return "Identity"
	case TypeSSHKey:
		return "SSH key"
	case TypeBankAccount:
		return "Bank account"
	case TypeDriversLicense:
		return "Driver's license"
	case TypePassport:
		return "Passport"
	}
	return "Item"
}

// URIMatch is how a login's URI is matched: nil in the vault is the default,
// a domain match.
type URIMatch int

const (
	MatchDomain URIMatch = 0
	MatchHost   URIMatch = 1
	MatchStart  URIMatch = 2
	MatchExact  URIMatch = 3
	MatchRegex  URIMatch = 4
	MatchNever  URIMatch = 5
)

// Label is the match as the URI row shows it, in a word.
func (m *URIMatch) Label() string {
	if m == nil {
		return "Default"
	}
	switch *m {
	case MatchDomain:
		return "Base domain"
	case MatchHost:
		return "Host"
	case MatchStart:
		return "Starts with"
	case MatchExact:
		return "Exact"
	case MatchRegex:
		return "Regex"
	case MatchNever:
		return "Never"
	}
	return "Default"
}

// LoginURI is one website a login fills, and how it matches it.
type LoginURI struct {
	URI   string
	Match *URIMatch
}

// Login is the data of a Login: what it opens, for whom.
type Login struct {
	Username string
	Password string
	TOTP     string
	// PasswordRevisionDate is when the password last changed, which the
	// detail pane shows beside the times of the item.
	PasswordRevisionDate time.Time
	URIs                 []LoginURI
	// Passkeys are the credentials the login holds for signing in without
	// a password. A passkey's private key never leaves the device, so what
	// is kept is when it was made.
	Passkeys []Passkey

	// Fido2 is the encrypted fido2Credentials array as the server keeps it:
	// carried back on save so another client's passkeys survive an edit.
	Fido2 json.RawMessage
	// UnreadablePasskeys holds credential objects from fido2Credentials that
	// could not be decoded (for example a corrupt encrypted field from another
	// client). They stay raw and are written back unchanged so one bad
	// credential never fails sync or loses the other credentials.
	UnreadablePasskeys []json.RawMessage
}

// Passkey is one WebAuthn credential a login holds, in the shape Bitwarden
// stores in login.fido2Credentials. The private key (KeyValue) and user
// handle are secrets kept only in memory and encrypted with the vault key on
// the server; they must never be logged or written to unencrypted files.
type Passkey struct {
	// CredentialID is the WebAuthn credential ID: a UUID string, or a
	// "b64." prefixed base64url value for credentials made by other clients.
	CredentialID string
	// KeyType is "public-key"; KeyAlgorithm is "ECDSA"; KeyCurve is
	// "P-256", "P-384" or "P-521".
	KeyType      string
	KeyAlgorithm string
	KeyCurve     string
	// KeyValue is the base64url PKCS#8 DER private key. Treat as secret.
	KeyValue string
	// RpID is the relying party the credential signs in to.
	RpID            string
	RpName          string
	UserHandle      string
	UserName        string
	UserDisplayName string
	// Counter is the WebAuthn signature counter; zero means not enforced.
	Counter      uint32
	Discoverable bool
	CreatedAt    time.Time
	// Raw is the credential's server JSON object (encrypted fields as sent),
	// kept so unknown fields survive edits and deletions of other passkeys.
	Raw json.RawMessage
}

// Clone returns a deep copy of the passkey's mutable byte slices.
func (p Passkey) Clone() Passkey {
	if p.Raw != nil {
		p.Raw = append(json.RawMessage(nil), p.Raw...)
	}
	return p
}

// Card is the data of a Card. Its number and code are secrets.
type Card struct {
	CardholderName string
	Brand          string
	Number         string
	ExpMonth       string
	ExpYear        string
	Code           string
}

// Identity is the data of an Identity: who one is, where one lives, and what
// proves it.
type Identity struct {
	Title, FirstName, MiddleName, LastName string
	Address1, Address2, Address3           string
	City, State, PostalCode, Country       string
	Company, Email, Phone                  string
	SSN, Username                          string
	PassportNumber, LicenseNumber          string
}

// SSHKey is the data of an SSH key. Its private key is a secret.
type SSHKey struct {
	PrivateKey     string
	PublicKey      string
	KeyFingerprint string
}

// BankAccount is the data of a bank account. Its account number, PIN, SWIFT
// code and IBAN are secrets.
type BankAccount struct {
	BankName, NameOnAccount, AccountType       string
	AccountNumber, RoutingNumber, BranchNumber string
	PIN, SwiftCode, IBAN, BankContactPhone     string
}

// DriversLicense is the data of a driver's license. Its license number is a
// secret.
type DriversLicense struct {
	FirstName, MiddleName, LastName string
	DateOfBirth, LicenseNumber      string
	IssuingCountry, IssuingState    string
	IssueDate, ExpirationDate       string
	IssuingAuthority, LicenseClass  string
}

// Passport is the data of a passport. Its passport number and national
// identification number are secrets.
type Passport struct {
	Surname, GivenName, DateOfBirth             string
	Sex, BirthPlace, Nationality                string
	IssuingCountry, PassportNumber              string
	PassportType, NationalIdentificationNumber  string
	IssuingAuthority, IssueDate, ExpirationDate string
}

// FieldType is how a custom field shows its value.
type FieldType int

const (
	FieldText    FieldType = 0
	FieldHidden  FieldType = 1
	FieldBoolean FieldType = 2
	FieldLinked  FieldType = 3
)

// Official Bitwarden LinkedIdType values for custom Linked fields (type=3).
const (
	LinkedLoginUsername = 100
	LinkedLoginPassword = 101

	LinkedCardCardholderName = 300
	LinkedCardExpMonth       = 301
	LinkedCardExpYear        = 302
	LinkedCardCode           = 303
	LinkedCardBrand          = 304
	LinkedCardNumber         = 305

	LinkedIdentityTitle          = 400
	LinkedIdentityMiddleName     = 401
	LinkedIdentityFirstName      = 402
	LinkedIdentityLastName       = 403
	LinkedIdentityAddress1       = 404
	LinkedIdentityAddress2       = 405
	LinkedIdentityAddress3       = 406
	LinkedIdentityCity           = 407
	LinkedIdentityState          = 408
	LinkedIdentityPostalCode     = 409
	LinkedIdentityCountry        = 410
	LinkedIdentityCompany        = 411
	LinkedIdentityEmail          = 412
	LinkedIdentityPhone          = 413
	LinkedIdentitySSN            = 414
	LinkedIdentityUsername       = 415
	LinkedIdentityPassportNumber = 416
	LinkedIdentityLicenseNumber  = 417
)

// LinkedOption pairs a Bitwarden LinkedIdType with its default English name.
type LinkedOption struct {
	ID   int
	Name string
}

// LinkedOptionsFor returns the valid LinkedIdType targets for a cipher type.
func LinkedOptionsFor(t CipherType) []LinkedOption {
	switch t {
	case TypeLogin:
		return []LinkedOption{
			{LinkedLoginUsername, "Username"},
			{LinkedLoginPassword, "Password"},
		}
	case TypeCard:
		return []LinkedOption{
			{LinkedCardCardholderName, "Cardholder name"},
			{LinkedCardExpMonth, "Expiration month"},
			{LinkedCardExpYear, "Expiration year"},
			{LinkedCardCode, "Security code"},
			{LinkedCardBrand, "Brand"},
			{LinkedCardNumber, "Number"},
		}
	case TypeIdentity:
		return []LinkedOption{
			{LinkedIdentityTitle, "Title"},
			{LinkedIdentityMiddleName, "Middle name"},
			{LinkedIdentityFirstName, "First name"},
			{LinkedIdentityLastName, "Last name"},
			{LinkedIdentityAddress1, "Address 1"},
			{LinkedIdentityAddress2, "Address 2"},
			{LinkedIdentityAddress3, "Address 3"},
			{LinkedIdentityCity, "City / Town"},
			{LinkedIdentityState, "State / Province"},
			{LinkedIdentityPostalCode, "Zip / Postal code"},
			{LinkedIdentityCountry, "Country"},
			{LinkedIdentityCompany, "Company"},
			{LinkedIdentityEmail, "Email"},
			{LinkedIdentityPhone, "Phone"},
			{LinkedIdentitySSN, "Social Security number"},
			{LinkedIdentityUsername, "Username"},
			{LinkedIdentityPassportNumber, "Passport number"},
			{LinkedIdentityLicenseNumber, "License number"},
		}
	}
	return nil
}

// LinkedLabel returns the English name of a LinkedIdType, or "" if unknown.
func LinkedLabel(id int) string {
	for _, t := range []CipherType{TypeLogin, TypeCard, TypeIdentity} {
		for _, opt := range LinkedOptionsFor(t) {
			if opt.ID == id {
				return opt.Name
			}
		}
	}
	return ""
}

// Field is a custom Field of a cipher, as its owner named it.
type Field struct {
	Name     string
	Value    string
	Type     FieldType
	LinkedID *int
}

// PasswordHistoryEntry is a previous password of a login cipher and when it
// was last used before being replaced.
type PasswordHistoryEntry struct {
	Password     string
	LastUsedDate time.Time
}

// MaxPasswordHistory is the maximum number of previous passwords retained on
// a cipher, matching Bitwarden/Vaultwarden.
const MaxPasswordHistory = 5

// Attachment is one encrypted file attached to a cipher. Its binary content
// is stored separately on the server and downloaded on demand.
type Attachment struct {
	ID       string
	FileName string
	Size     int64
	SizeName string
	// Key is the server's EncString wrapping the attachment's 64-byte symmetric
	// key under the account user key (empty for legacy attachments encrypted
	// directly with the user key).
	Key string
	// URL is the last-known download URL reported by the server.
	URL string
}

// Cipher is one item of the vault, as Vaultwarden keeps it: a type, a name,
// a folder, optional organization and collection memberships, and the data of
// its type. Only the data of its type is set.
type Cipher struct {
	ID       string
	Type     CipherType
	Name     string
	Notes    string
	FolderID string
	Favorite bool
	// Reprompt is 0 for none, 1 to ask for the master password again before
	// the item's secrets show.
	Reprompt int
	// DeletedAt is when the item went to the trash, nil while it shows.
	DeletedAt *time.Time
	// ArchivedAt is when the item was moved to the archive, nil while active.
	ArchivedAt *time.Time

	// OrganizationID is empty for personal items and the owning organization's
	// UUID for shared organization items. CollectionIDs lists the collections
	// within that organization the cipher is assigned to.
	OrganizationID string
	CollectionIDs  []string

	// Key is the server's encrypted per-cipher symmetric key (EncString),
	// wrapped under the user key or organization key. Empty for ciphers
	// encrypted directly under the user or organization key.
	Key string

	// Permission flags populated for organization ciphers (personal ciphers
	// always have full access regardless of zero values).
	Edit                bool
	ViewPassword        bool
	HasPermissions      bool
	PermDelete          bool
	PermRestore         bool
	OrganizationUseTotp bool

	CreatedAt time.Time
	UpdatedAt time.Time

	// Raw is the cipher's wire JSON exactly as the server last sent it,
	// and RevisionDate is that JSON's revisionDate as the server wrote it.
	// An edit is patched onto Raw (so fields this app does not model — a
	// per-item key, a newer server's property, an unknown type's payload —
	// survive the save) and sends RevisionDate back as lastKnownRevisionDate
	// so the server refuses an edit made from a stale copy. Empty for an
	// item this app made itself before its first save.
	Raw          json.RawMessage
	RevisionDate string

	// BlobEncrypted marks a Bitwarden V2 sealed-blob cipher whose sensitive
	// fields live inside the server's `data` blob (carrying `format_version`)
	// instead of legacy structured fields.
	BlobEncrypted bool

	// BlobUnreadable marks a blob-encrypted cipher whose sealed payload could
	// not be unsealed (for example a future format_version). The item is kept
	// read-only so writes never overwrite or drop its encrypted blob.
	BlobUnreadable bool

	Login          *Login
	Card           *Card
	Identity       *Identity
	SSHKey         *SSHKey
	BankAccount    *BankAccount
	DriversLicense *DriversLicense
	Passport       *Passport

	Fields      []Field
	Attachments []Attachment

	// PasswordHistory stores previous decrypted passwords for a login cipher,
	// newest first (up to MaxPasswordHistory entries).
	PasswordHistory []PasswordHistoryEntry
}

// IsOrg reports whether the cipher belongs to an organization.
func (c Cipher) IsOrg() bool { return c.OrganizationID != "" }

func (c Cipher) unsupported() bool { return !c.Type.Supported() || c.BlobUnreadable }

// ReadOnly reports whether the item cannot be safely modified by this version
// — either its type is newer than this version understands or its V2 blob
// payload could not be unsealed — so its encrypted data is left untouched.
// Organization view-only permissions are checked separately via CanEdit.
func (c Cipher) ReadOnly() bool { return c.unsupported() }

// CanViewPassword reports whether the user is allowed to view, reveal, copy,
// or auto-paste secret fields (password, TOTP, card code, SSH private key,
// hidden custom fields, password history) of this cipher.
func (c Cipher) CanViewPassword() bool {
	return c.OrganizationID == "" || c.ViewPassword
}

// CanEdit reports whether the user can edit this cipher's fields and
// attachments.
func (c Cipher) CanEdit() bool {
	return !c.unsupported() && (c.OrganizationID == "" || c.Edit)
}

// CanClone reports whether the user can clone this cipher. Bitwarden forbids
// cloning items whose passwords are hidden to prevent bypassing hidePasswords.
func (c Cipher) CanClone() bool {
	return !c.unsupported() && c.CanViewPassword()
}

// CanModifyPersonalMeta reports whether the user can change per-user metadata
// (personal folder and favorite) on this cipher. In Bitwarden, users can star
// and organize even read-only organization ciphers into personal folders.
func (c Cipher) CanModifyPersonalMeta() bool {
	return !c.unsupported()
}

// CanArchive reports whether the user can archive or unarchive this cipher.
// Unsupported newer cipher types, trashed ciphers, and view-only organization
// ciphers cannot be archived or unarchived.
func (c Cipher) CanArchive() bool {
	return c.CanEdit() && !c.Deleted()
}

// CanDeleteIn reports whether the user can soft-delete (trash) or permanently
// delete this cipher within vault v.
func (c Cipher) CanDeleteIn(v Vault) bool {
	if c.unsupported() {
		return false
	}
	if c.OrganizationID == "" {
		return true
	}
	if c.HasPermissions {
		return c.PermDelete
	}
	org, ok := v.OrganizationByID(c.OrganizationID)
	if !ok || !org.LimitItemDeletion {
		return c.Edit
	}
	if org.IsAdminOrOwner() && org.AllowAdminAccessToAllCollectionItems {
		return true
	}
	if org.Permissions.DeleteAnyCollection {
		return true
	}
	for _, cid := range c.CollectionIDs {
		if col, found := v.CollectionByID(cid); found && col.Manage {
			return true
		}
	}
	return false
}

// CanRestoreIn reports whether the user can restore this cipher from trash.
func (c Cipher) CanRestoreIn(v Vault) bool {
	if c.unsupported() {
		return false
	}
	if c.OrganizationID == "" {
		return true
	}
	if c.HasPermissions {
		return c.PermRestore
	}
	return c.CanDeleteIn(v)
}

// CanAssignCollectionsIn reports whether the user can modify collection
// assignments for this organization cipher.
func (c Cipher) CanAssignCollectionsIn(v Vault) bool {
	if c.unsupported() || c.OrganizationID == "" || !c.Edit {
		return false
	}
	return len(v.WritableCollections(c.OrganizationID)) > 0
}

// RecordPasswordHistory prepends oldPassword to PasswordHistory and trims
// the history to MaxPasswordHistory entries.
func (c *Cipher) RecordPasswordHistory(oldPassword string, at time.Time) {
	if oldPassword == "" {
		return
	}
	if at.IsZero() {
		at = time.Now().UTC()
	}
	entry := PasswordHistoryEntry{Password: oldPassword, LastUsedDate: at}
	next := make([]PasswordHistoryEntry, 0, min(len(c.PasswordHistory)+1, MaxPasswordHistory))
	next = append(next, entry)
	for _, existing := range c.PasswordHistory {
		if len(next) >= MaxPasswordHistory {
			break
		}
		next = append(next, existing)
	}
	c.PasswordHistory = next
}

// Clone returns a deep copy of c ready to be saved as a new item: ID,
// attachments, passkeys, password history, trash state, archive state, and
// timestamps are cleared, and suffix (e.g. " - Clone") is appended to the name.
func (c Cipher) Clone(suffix string) Cipher {
	cp := Cipher{
		Type:     c.Type,
		Name:     c.Name + suffix,
		Notes:    c.Notes,
		FolderID: c.FolderID,
		Favorite: c.Favorite,
		Reprompt: c.Reprompt,
	}
	if len(c.Fields) > 0 {
		cp.Fields = make([]Field, len(c.Fields))
		for i, f := range c.Fields {
			fc := f
			if f.LinkedID != nil {
				v := *f.LinkedID
				fc.LinkedID = &v
			}
			cp.Fields[i] = fc
		}
	}
	if c.Login != nil {
		l := &Login{
			Username: c.Login.Username,
			Password: c.Login.Password,
			TOTP:     c.Login.TOTP,
		}
		if len(c.Login.URIs) > 0 {
			l.URIs = make([]LoginURI, len(c.Login.URIs))
			for i, u := range c.Login.URIs {
				lu := LoginURI{URI: u.URI}
				if u.Match != nil {
					m := *u.Match
					lu.Match = &m
				}
				l.URIs[i] = lu
			}
		}
		cp.Login = l
	}
	if c.Card != nil {
		k := *c.Card
		cp.Card = &k
	}
	if c.Identity != nil {
		id := *c.Identity
		cp.Identity = &id
	}
	if c.SSHKey != nil {
		sk := *c.SSHKey
		cp.SSHKey = &sk
	}
	if c.BankAccount != nil {
		ba := *c.BankAccount
		cp.BankAccount = &ba
	}
	if c.DriversLicense != nil {
		dl := *c.DriversLicense
		cp.DriversLicense = &dl
	}
	if c.Passport != nil {
		pp := *c.Passport
		cp.Passport = &pp
	}
	return cp
}

// Folder is a vault Folder: a group its owner made, which holds any type.
type Folder struct {
	ID   string
	Name string
}

// Organization user role types, matching Bitwarden OrganizationUserType.
const (
	OrgRoleOwner   = 0
	OrgRoleAdmin   = 1
	OrgRoleUser    = 2
	OrgRoleManager = 3
	OrgRoleCustom  = 4
)

// Organization membership statuses, matching Bitwarden OrganizationUserStatusType.
const (
	OrgStatusRevoked   = -1
	OrgStatusInvited   = 0
	OrgStatusAccepted  = 1
	OrgStatusConfirmed = 2
)

// OrgPermissions captures custom organization role permissions relevant to
// collections and vault items.
type OrgPermissions struct {
	CreateNewCollections      bool
	EditAnyCollection         bool
	DeleteAnyCollection       bool
	EditAssignedCollections   bool
	DeleteAssignedCollections bool
}

// Organization is a Bitwarden organization the account belongs to.
type Organization struct {
	ID                                   string
	Name                                 string
	Type                                 int
	Status                               int
	Enabled                              bool
	UseTotp                              bool
	LimitCollectionCreation              bool
	LimitCollectionDeletion              bool
	LimitItemDeletion                    bool
	AllowAdminAccessToAllCollectionItems bool
	// UseGroups reports whether the server offers organization user groups
	// to this organization's plan; false degrades group pages to a notice.
	UseGroups   bool
	Permissions OrgPermissions
}

// Active reports whether the user's membership is confirmed and the
// organization is enabled.
func (o Organization) Active() bool {
	return o.Enabled && o.Status == OrgStatusConfirmed
}

// IsAdminOrOwner reports whether the user is an Owner or Admin of o.
func (o Organization) IsAdminOrOwner() bool {
	return o.Type == OrgRoleOwner || o.Type == OrgRoleAdmin
}

// CanCreateCollections reports whether the user can create collections in o.
func (o Organization) CanCreateCollections() bool {
	if !o.Active() {
		return false
	}
	if o.IsAdminOrOwner() || o.Permissions.CreateNewCollections {
		return true
	}
	return !o.LimitCollectionCreation
}

// CanEditCollection reports whether the user can rename or edit col in o.
func (o Organization) CanEditCollection(col Collection) bool {
	if !o.Active() || col.OrganizationID != o.ID {
		return false
	}
	if col.Manage || o.Permissions.EditAnyCollection {
		return true
	}
	if o.IsAdminOrOwner() && o.AllowAdminAccessToAllCollectionItems {
		return true
	}
	return o.Permissions.EditAssignedCollections && !col.ReadOnly
}

// CanDeleteCollection reports whether the user can delete col in o.
func (o Organization) CanDeleteCollection(col Collection) bool {
	if !o.Active() || col.OrganizationID != o.ID {
		return false
	}
	if o.IsAdminOrOwner() || o.Permissions.DeleteAnyCollection {
		return true
	}
	if o.Permissions.DeleteAssignedCollections && col.Manage {
		return true
	}
	return !o.LimitCollectionDeletion && col.Manage
}

// Collection is a shared collection within a Bitwarden organization.
// Like Folder, its Name may use "/" separators to denote nested collections.
type Collection struct {
	ID             string
	OrganizationID string
	Name           string
	ExternalID     string
	ReadOnly       bool
	HidePasswords  bool
	Manage         bool
}

// CanEditItems reports whether the user can create, edit, or assign items in c.
func (c Collection) CanEditItems() bool {
	return !c.ReadOnly || c.Manage
}

// Scope is the rail's choice: the whole vault, its favorites, its archive,
// its sends, or its trash. It is not a type and not a folder: those filter
// within it.
type Scope string

const (
	ScopeAll       Scope = "all"
	ScopeFavorites Scope = "favorites"
	ScopeArchive   Scope = "archive"
	ScopeSend      Scope = "send"
	ScopeTrash     Scope = "trash"
)
