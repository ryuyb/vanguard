package main

import (
	"slices"
	"strings"
	"time"
)

// cipherType is what a cipher holds, as Bitwarden numbers it: the one field
// that says which of the data fields is filled.
//
// See https://github.com/bitwarden/server/blob/main/src/Core/Vault/Enums/CipherType.cs
type cipherType int

const (
	typeLogin    cipherType = 1
	typeNote     cipherType = 2
	typeCard     cipherType = 3
	typeIdentity cipherType = 4
	typeSSHKey   cipherType = 5
)

// label is the name of a type, as the type filter shows it.
func (t cipherType) label() string {
	switch t {
	case typeLogin:
		return "Logins"
	case typeNote:
		return "Notes"
	case typeCard:
		return "Cards"
	case typeIdentity:
		return "Identities"
	case typeSSHKey:
		return "SSH keys"
	}
	return "Items"
}

// noun is the type in one item's line, as the detail header shows it.
func (t cipherType) noun() string {
	switch t {
	case typeLogin:
		return "Login"
	case typeNote:
		return "Secure note"
	case typeCard:
		return "Card"
	case typeIdentity:
		return "Identity"
	case typeSSHKey:
		return "SSH key"
	}
	return "Item"
}

// uriMatch is how a login's URI is matched: nil in the vault is the default,
// a domain match.
type uriMatch int

const (
	matchHost  uriMatch = 1
	matchStart uriMatch = 2
	matchExact uriMatch = 3
	matchRegex uriMatch = 4
	matchNever uriMatch = 5
)

// label is the match as the URI row shows it, in a word.
func (m *uriMatch) label() string {
	if m == nil {
		return "Default"
	}
	switch *m {
	case matchHost:
		return "Host"
	case matchStart:
		return "Starts with"
	case matchExact:
		return "Exact"
	case matchRegex:
		return "Regex"
	case matchNever:
		return "Never"
	}
	return "Default"
}

// loginURI is one website a login fills, and how it matches it.
type loginURI struct {
	URI   string
	Match *uriMatch
}

// login is the data of a login: what it opens, for whom.
type login struct {
	Username string
	Password string
	TOTP     string
	// PasswordRevisionDate is when the password last changed, which the
	// detail pane shows beside the times of the item.
	PasswordRevisionDate time.Time
	URIs                 []loginURI
	// Passkeys are the credentials the login holds for signing in without
	// a password. A passkey's private key never leaves the device, so what
	// is kept is when it was made.
	Passkeys []passkey
}

// passkey is one credential a login holds: the site it signs in to, and when
// it was made.
type passkey struct {
	RpID      string
	UserName  string
	CreatedAt time.Time
}

// card is the data of a card. Its number and code are secrets.
type card struct {
	CardholderName string
	Brand          string
	Number         string
	ExpMonth       string
	ExpYear        string
	Code           string
}

// identity is the data of an identity: who one is, where one lives, and what
// proves it.
type identity struct {
	Title, FirstName, MiddleName, LastName string
	Address1, Address2, Address3           string
	City, State, PostalCode, Country       string
	Company, Email, Phone                  string
	SSN, Username                          string
	PassportNumber, LicenseNumber          string
}

// sshKey is the data of an SSH key. Its private key is a secret.
type sshKey struct {
	PrivateKey     string
	PublicKey      string
	KeyFingerprint string
}

// fieldType is how a custom field shows its value.
type fieldType int

const (
	fieldText fieldType = iota
	fieldHidden
	fieldBoolean
)

// field is a custom field of a cipher, as its owner named it.
type field struct {
	Name  string
	Value string
	Type  fieldType
}

// cipher is one item of the vault, as Vaultwarden keeps it: a type, a name,
// a folder, and the data of its type. Only the data of its type is set.
type cipher struct {
	ID       string
	Type     cipherType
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

	Login    *login
	Card     *card
	Identity *identity
	SSHKey   *sshKey

	Fields []field
}

// folder is a vault folder: a group its owner made, which holds any type.
type folder struct {
	ID   string
	Name string
}

// scope is the rail's choice: the whole vault, its favorites, or its trash.
// It is not a type and not a folder: those filter within it.
type scope string

const (
	scopeAll       scope = "all"
	scopeFavorites scope = "favorites"
	scopeTrash     scope = "trash"
)

// filter is what the window shows: a scope, a folder and a type, each
// narrowing the others, and a query within all of them. Every part is
// optional, and the parts are independent: Work's logins is a folder and a
// type at once.
type filter struct {
	Scope  scope
	Folder string
	Type   cipherType // 0 for every type
	Query  string
}

// keeps reports whether the filter shows c.
func (f filter) keeps(c cipher) bool {
	switch f.Scope {
	case scopeFavorites:
		if !c.Favorite || c.DeletedAt != nil {
			return false
		}
	case scopeTrash:
		if c.DeletedAt == nil {
			return false
		}
	default:
		if c.DeletedAt != nil {
			return false
		}
	}
	if f.Folder != "" && c.FolderID != f.Folder {
		return false
	}
	if f.Type != 0 && c.Type != f.Type {
		return false
	}
	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" && !c.holds(q) {
		return false
	}
	return true
}

// holds reports whether the query appears in what the cipher says of itself:
// its name, its notes, its username and its websites.
func (c cipher) holds(q string) bool {
	if strings.Contains(strings.ToLower(c.Name), q) {
		return true
	}
	if strings.Contains(strings.ToLower(c.Notes), q) {
		return true
	}
	if l := c.Login; l != nil {
		if strings.Contains(strings.ToLower(l.Username), q) {
			return true
		}
		for _, u := range l.URIs {
			if strings.Contains(strings.ToLower(u.URI), q) {
				return true
			}
		}
	}
	if i := c.Identity; i != nil {
		for _, f := range []string{i.Email, i.Company, i.Username} {
			if strings.Contains(strings.ToLower(f), q) {
				return true
			}
		}
	}
	return false
}

// subtitle is the line under a cipher's name in the list: its username for a
// login, its holder for a card, its company for an identity, its type's name
// otherwise.
func (c cipher) subtitle() string {
	switch {
	case c.Login != nil && c.Login.Username != "":
		return c.Login.Username
	case c.Card != nil && c.Card.CardholderName != "":
		return c.Card.CardholderName
	case c.Identity != nil && c.Identity.Company != "":
		return c.Identity.Company
	}
	return c.Type.noun()
}

// vault is the ciphers and folders, as the window shows them. It is a plain
// value, not a signal: the signals the view reads live in app.
type vault struct {
	ciphers []cipher
	folders []folder
}

// folderName is the name of a folder, for the detail header.
func (v vault) folderName(id string) string {
	for _, f := range v.folders {
		if f.ID == id {
			return f.Name
		}
	}
	return ""
}

// matching returns the ciphers the filter shows, favorites first, then by
// name.
func (v vault) matching(f filter) []cipher {
	// Each name is lowered once, as it is taken: sorting on it would
	// otherwise lower both sides of every comparison.
	type match struct {
		c    cipher
		name string
	}
	var out []match
	for _, c := range v.ciphers {
		if !f.keeps(c) {
			continue
		}
		out = append(out, match{c, strings.ToLower(c.Name)})
	}
	slices.SortStableFunc(out, func(a, b match) int {
		if a.c.Favorite != b.c.Favorite {
			if a.c.Favorite {
				return -1
			}
			return 1
		}
		return strings.Compare(a.name, b.name)
	})
	ciphers := make([]cipher, len(out))
	for i, m := range out {
		ciphers[i] = m.c
	}
	return ciphers
}

// count is how many ciphers a filter's scope, folder and type hold, without
// a query: the rail's badges say what a section holds, not what a search
// found.
func (v vault) count(f filter) int {
	f.Query = ""
	n := 0
	for _, c := range v.ciphers {
		if f.keeps(c) {
			n++
		}
	}
	return n
}

// byID is the cipher with that ID, or the zero cipher.
func (v vault) byID(id string) cipher {
	for _, c := range v.ciphers {
		if c.ID == id {
			return c
		}
	}
	return cipher{}
}

// searchAll returns every cipher whose name, notes, username or websites
// hold the query, whatever the window's filter is: the global search looks
// through the whole vault.
func (v vault) searchAll(query string) []cipher {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	var out []cipher
	for _, c := range v.ciphers {
		if c.deleted() {
			continue
		}
		if c.holds(q) {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b cipher) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// deleted reports whether the cipher is in the trash.
func (c cipher) deleted() bool { return c.DeletedAt != nil }

// day is a date at noon, so that a time zone never moves it a day.
func day(year int, month time.Month, d int) time.Time {
	return time.Date(year, month, d, 12, 0, 0, 0, time.Local)
}

// seededVault is the vault a new install shows, so the window has something
// to be. Its folders, its items and their fields are the shapes the UI is
// built for: one of each type, a login with two websites, a passkey and a
// code, a card and an identity with the fields a person fills.
func seededVault() vault {
	exact, host := matchExact, matchHost
	return vault{
		folders: []folder{
			{ID: "work", Name: "Work"},
			{ID: "personal", Name: "Personal"},
		},
		ciphers: []cipher{
			{
				ID: "1", Type: typeLogin, Name: "GitHub", FolderID: "work", Favorite: true,
				CreatedAt: day(2026, time.December, 2), UpdatedAt: day(2026, time.December, 14),
				Login: &login{
					Username:             "ryuyb",
					Password:             "gh-token-3f9a2c7e1b5d8406",
					TOTP:                 "JBSWY3DPEHPK3PXP",
					PasswordRevisionDate: day(2026, time.November, 30),
					URIs: []loginURI{
						{URI: "https://github.com", Match: &exact},
						{URI: "https://gist.github.com", Match: &host},
					},
					Passkeys: []passkey{
						{RpID: "github.com", UserName: "ryuyb", CreatedAt: day(2026, time.December, 2)},
					},
				},
				Fields: []field{
					{Name: "Recovery email", Value: "me@example.com", Type: fieldText},
					{Name: "PIN", Value: "4018", Type: fieldHidden},
				},
				Notes: "Personal account. 2FA lives in the Authenticator app.",
			},
			{
				ID: "2", Type: typeCard, Name: "Visa •••• 4021", FolderID: "personal", Favorite: true,
				CreatedAt: day(2026, time.September, 12), UpdatedAt: day(2026, time.December, 1),
				Card: &card{
					CardholderName: "RYUYB CHEN",
					Brand:          "Visa",
					Number:         "4021402140214021",
					ExpMonth:       "09",
					ExpYear:        "2028",
					Code:           "812",
				},
				Notes: "Billing address on file. Travel card.",
			},
			{
				ID: "3", Type: typeIdentity, Name: "Ryuyb Chen", FolderID: "work",
				CreatedAt: day(2026, time.August, 3), UpdatedAt: day(2026, time.November, 20),
				Identity: &identity{
					Title:      "Mr.",
					FirstName:  "Ryuyb",
					LastName:   "Chen",
					Address1:   "88 Zhongguancun St, Apt 402",
					City:       "Haidian",
					State:      "Beijing",
					PostalCode: "100080",
					Country:    "China",
					Company:    "Alma Labs",
					Email:      "ryuyb@example.com",
					Phone:      "+86 138 0000 0000",
					Username:   "ryuyb",
					SSN:        "123-45-6789",
				},
			},
			{
				ID: "4", Type: typeLogin, Name: "Cloudflare", FolderID: "work",
				CreatedAt: day(2026, time.July, 18), UpdatedAt: day(2026, time.October, 3),
				Login: &login{
					Username: "ryuyb",
					Password: "cf-9d21be7c40a3",
					URIs:     []loginURI{{URI: "https://dash.cloudflare.com"}},
				},
			},
			{
				ID: "5", Type: typeLogin, Name: "Alma", FolderID: "personal", Favorite: false,
				CreatedAt: day(2026, time.June, 1), UpdatedAt: day(2026, time.December, 10),
				Login: &login{
					Username: "ryuyb@example.com",
					Password: "correct-horse-battery",
					URIs:     []loginURI{{URI: "https://alma.app"}},
				},
			},
			{
				ID: "6", Type: typeSSHKey, Name: "Work SSH key", FolderID: "work",
				CreatedAt: day(2026, time.November, 5), UpdatedAt: day(2026, time.November, 5),
				SSHKey: &sshKey{
					PrivateKey:     "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA\n-----END OPENSSH PRIVATE KEY-----",
					PublicKey:      "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIH8x2Qk7mZ0pLr4vN1sT6yB3cU9aF5gH",
					KeyFingerprint: "SHA256:9fK2mQ1xVb7Lp0RtYc3nWz8dEa5hJg4sU1oX",
				},
			},
			{
				ID: "7", Type: typeNote, Name: "Recovery codes", FolderID: "personal",
				CreatedAt: day(2026, time.October, 1), UpdatedAt: day(2026, time.October, 1),
				Notes: "2f9a-11bc-7d3e\n4c81-9a02-ee5f\nb7d4-3a19-cc80\ne0f2-8b47-1d6a",
			},
			{
				ID: "8", Type: typeLogin, Name: "Linear", FolderID: "work",
				CreatedAt: day(2026, time.March, 22), UpdatedAt: day(2026, time.September, 8),
				Login: &login{
					Username: "ryuyb",
					Password: "lin-4c81a02e",
					URIs:     []loginURI{{URI: "https://linear.app", Match: &host}},
				},
			},
		},
	}
}
