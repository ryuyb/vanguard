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
	MatchHost  URIMatch = 1
	MatchStart URIMatch = 2
	MatchExact URIMatch = 3
	MatchRegex URIMatch = 4
	MatchNever URIMatch = 5
)

// label is the match as the URI row shows it, in a word.
func (m *URIMatch) Label() string {
	if m == nil {
		return "Default"
	}
	switch *m {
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
	FieldText FieldType = iota
	FieldHidden
	FieldBoolean
)

// Field is a custom Field of a cipher, as its owner named it.
type Field struct {
	Name  string
	Value string
	Type  FieldType
}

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

	Login    *Login
	Card     *Card
	Identity *Identity
	SSHKey   *SSHKey

	Fields      []Field
	Attachments []Attachment

	// PasswordHistory is the encrypted password history as the server
	// keeps it, carried back on save.
	PasswordHistory json.RawMessage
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
