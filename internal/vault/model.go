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
	TypeLogin    CipherType = 1
	TypeNote     CipherType = 2
	TypeCard     CipherType = 3
	TypeIdentity CipherType = 4
	TypeSSHKey   CipherType = 5
)

// Supported reports whether this app models the type's payload: treats,
// encrypts and edits it. Newer servers add types (bank account, driver's
// licence, passport, ...) this version does not know; an item of one is
// shown read-only, its encrypted payload left untouched.
func (t CipherType) Supported() bool {
	switch t {
	case TypeLogin, TypeNote, TypeCard, TypeIdentity, TypeSSHKey:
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
}

// Passkey is one credential a login holds: the site it signs in to, and when
// it was made.
type Passkey struct {
	RpID      string
	UserName  string
	CreatedAt time.Time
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
// a folder, and the data of its type. Only the data of its type is set.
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

	Login    *Login
	Card     *Card
	Identity *Identity
	SSHKey   *SSHKey

	Fields      []Field
	Attachments []Attachment

	// PasswordHistory stores previous decrypted passwords for a login cipher,
	// newest first (up to MaxPasswordHistory entries).
	PasswordHistory []PasswordHistoryEntry
}

// ReadOnly reports whether the item is shown but cannot be changed: its
// type is newer than this version understands, so its payload is not
// decrypted and writing it back would drop data. Such an item is visible
// (name, folder, favorite) and searchable, but editing, moving, trashing,
// deleting, cloning and exporting it are refused.
func (c Cipher) ReadOnly() bool { return !c.Type.Supported() }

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
// attachments, passkeys, password history, trash state, and timestamps are
// cleared, and suffix (e.g. " - Clone") is appended to the name.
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
	return cp
}

// Folder is a vault Folder: a group its owner made, which holds any type.
type Folder struct {
	ID   string
	Name string
}

// Scope is the rail's choice: the whole vault, its favorites, or its trash.
// It is not a type and not a folder: those filter within it.
type Scope string

const (
	ScopeAll       Scope = "all"
	ScopeFavorites Scope = "favorites"
	ScopeTrash     Scope = "trash"
)
