package vault

import (
	"slices"
	"strings"
)

// FolderNone is the sentinel folder filter value that matches only items with
// no folder assigned (FolderID == ""). An empty Folder filter means "any folder".
const FolderNone = "__none__"

// VaultPersonal is the sentinel vault filter value that matches only personal
// items (OrganizationID == ""). An empty Vault filter means "all vaults"; any
// other value matches items owned by that organization ID.
const VaultPersonal = "__personal__"

// SortBy controls how Vault.Matching orders ciphers.
type SortBy string

const (
	SortDefault     SortBy = "default" // favorites first, then name A-Z
	SortNameAsc     SortBy = "name_asc"
	SortNameDesc    SortBy = "name_desc"
	SortUpdatedDesc SortBy = "updated_desc"
	SortCreatedDesc SortBy = "created_desc"
)

// Filter is what the window shows: a vault scope (all, personal, or an org),
// a rail scope, a folder, a collection, and a type, each narrowing the others,
// and a query within all of them.
type Filter struct {
	Vault      string // "", VaultPersonal, or OrganizationID
	Scope      Scope
	Folder     string
	Collection string
	Type       CipherType // 0 for every type
	Query      string
	Sort       SortBy
}

// Keeps reports whether the filter shows c. folders is the filter's folder
// and the folders under it (vault.FolderSet): a folder's choice shows what
// its subfolders hold too.
func (f Filter) Keeps(c Cipher, folders map[string]bool) bool {
	return f.keepsIn(c, folders, nil, Vault{}, ParseQuery(f.Query))
}

func (f Filter) keepsIn(c Cipher, folders, collections map[string]bool, v Vault, parsed SearchQuery) bool {
	switch f.Vault {
	case "":
	case VaultPersonal:
		if c.OrganizationID != "" {
			return false
		}
	default:
		if c.OrganizationID != f.Vault {
			return false
		}
	}
	switch f.Scope {
	case ScopeSend:
		return false
	case ScopeFavorites:
		if !c.Favorite || c.DeletedAt != nil || c.ArchivedAt != nil {
			return false
		}
	case ScopeArchive:
		if c.ArchivedAt == nil || c.DeletedAt != nil {
			return false
		}
	case ScopeTrash:
		if c.DeletedAt == nil {
			return false
		}
	default:
		if c.DeletedAt != nil || c.ArchivedAt != nil {
			return false
		}
	}
	switch {
	case f.Folder == FolderNone:
		if c.FolderID != "" {
			return false
		}
	case f.Folder != "":
		if !folders[c.FolderID] {
			return false
		}
	}
	if f.Collection != "" && !CipherHasAnyCollection(c, collections) {
		return false
	}
	if f.Type != 0 && c.Type != f.Type {
		return false
	}
	if !parsed.Empty() && !parsed.Matches(c, v) {
		return false
	}
	return true
}

// Holds reports whether the lowercased query term appears in what the cipher
// says of itself (never searching secrets such as password, CVV, SSN, private
// key, or hidden custom field values).
func (c Cipher) Holds(q string) bool {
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
	if k := c.Card; k != nil {
		if strings.Contains(strings.ToLower(k.CardholderName), q) {
			return true
		}
		brand := k.Brand
		if brand == "" {
			brand = DetectCardBrand(k.Number)
		}
		if strings.Contains(strings.ToLower(brand), q) {
			return true
		}
		if len(k.Number) >= 4 && strings.Contains(strings.ToLower(k.Number[len(k.Number)-4:]), q) {
			return true
		}
	}
	if i := c.Identity; i != nil {
		for _, f := range []string{
			i.FirstName, i.MiddleName, i.LastName,
			i.Email, i.Company, i.Username, i.Phone,
			i.Address1, i.Address2, i.Address3, i.City, i.State, i.PostalCode, i.Country,
		} {
			if strings.Contains(strings.ToLower(f), q) {
				return true
			}
		}
	}
	if sk := c.SSHKey; sk != nil {
		if strings.Contains(strings.ToLower(sk.KeyFingerprint), q) {
			return true
		}
	}
	if b := c.BankAccount; b != nil {
		// Secrets (account number, PIN, SWIFT code, IBAN) stay out of search;
		// bank names, account type, routing/branch numbers and phone are
		// non-secret identifying fields, consistent with their plain copy.
		for _, f := range []string{
			b.BankName, b.NameOnAccount, b.AccountType, b.RoutingNumber,
			b.BranchNumber, b.BankContactPhone,
		} {
			if strings.Contains(strings.ToLower(f), q) {
				return true
			}
		}
	}
	if d := c.DriversLicense; d != nil {
		// The license number is a secret and stays out of search.
		for _, f := range []string{
			d.FirstName, d.MiddleName, d.LastName, d.IssuingCountry, d.IssuingState,
			d.IssuingAuthority, d.LicenseClass, d.DateOfBirth, d.IssueDate, d.ExpirationDate,
		} {
			if strings.Contains(strings.ToLower(f), q) {
				return true
			}
		}
	}
	if p := c.Passport; p != nil {
		// The passport number and national identification number are secrets.
		for _, f := range []string{
			p.Surname, p.GivenName, p.Sex, p.BirthPlace, p.Nationality, p.IssuingCountry,
			p.PassportType, p.IssuingAuthority, p.DateOfBirth, p.IssueDate, p.ExpirationDate,
		} {
			if strings.Contains(strings.ToLower(f), q) {
				return true
			}
		}
	}
	for _, f := range c.Fields {
		if strings.Contains(strings.ToLower(f.Name), q) {
			return true
		}
		if f.Type != FieldHidden && f.Type != FieldLinked && strings.Contains(strings.ToLower(f.Value), q) {
			return true
		}
	}
	return false
}

// Subtitle is the line under a cipher's name in the list: its username for a
// login, its holder for a card, its company for an identity, its type's name
// otherwise.
func (c Cipher) Subtitle() string {
	switch {
	case c.Login != nil && c.Login.Username != "":
		return c.Login.Username
	case c.Card != nil && c.Card.CardholderName != "":
		return c.Card.CardholderName
	case c.Identity != nil && c.Identity.Company != "":
		return c.Identity.Company
	case c.BankAccount != nil && c.BankAccount.BankName != "":
		return c.BankAccount.BankName
	case c.DriversLicense != nil:
		name := joinNonEmpty(" ", c.DriversLicense.FirstName, c.DriversLicense.LastName)
		state := c.DriversLicense.IssuingState
		switch {
		case name != "" && state != "":
			return name + ", " + state
		case name != "":
			return name
		case state != "":
			return state
		}
	case c.Passport != nil:
		name := joinNonEmpty(" ", c.Passport.GivenName, c.Passport.Surname)
		country := c.Passport.IssuingCountry
		switch {
		case name != "" && country != "":
			return name + ", " + country
		case name != "":
			return name
		case country != "":
			return country
		}
	}
	return c.Type.Noun()
}

// joinNonEmpty joins the non-empty parts with sep, trimming each.
func joinNonEmpty(sep string, parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			kept = append(kept, p)
		}
	}
	return strings.Join(kept, sep)
}

// Vault is the ciphers, folders, organizations and collections, as the window
// shows them. It is a plain value, not a signal: the signals the view reads
// live in app.
type Vault struct {
	Ciphers       []Cipher
	Folders       []Folder
	Organizations []Organization
	Collections   []Collection
	Sends         []Send
	Security      AccountSecurity
}

// Matching returns the ciphers the filter shows, ordered per f.Sort
// (defaulting to favorites first, then name A-Z).
func (v Vault) Matching(f Filter) []Cipher {
	// Each name is lowered once, as it is taken: sorting on it would
	// otherwise lower both sides of every comparison.
	type match struct {
		c    Cipher
		name string
	}
	folders := v.FolderSet(f.Folder)
	collections := v.CollectionSet(f.Collection)
	parsed := ParseQuery(f.Query)
	var out []match
	for _, c := range v.Ciphers {
		if !f.keepsIn(c, folders, collections, v, parsed) {
			continue
		}
		out = append(out, match{c, strings.ToLower(c.Name)})
	}
	slices.SortStableFunc(out, func(a, b match) int {
		switch f.Sort {
		case SortNameAsc:
			return strings.Compare(a.name, b.name)
		case SortNameDesc:
			return strings.Compare(b.name, a.name)
		case SortUpdatedDesc:
			if !a.c.UpdatedAt.Equal(b.c.UpdatedAt) {
				if a.c.UpdatedAt.After(b.c.UpdatedAt) {
					return -1
				}
				return 1
			}
			return strings.Compare(a.name, b.name)
		case SortCreatedDesc:
			if !a.c.CreatedAt.Equal(b.c.CreatedAt) {
				if a.c.CreatedAt.After(b.c.CreatedAt) {
					return -1
				}
				return 1
			}
			return strings.Compare(a.name, b.name)
		default:
			if a.c.Favorite != b.c.Favorite {
				if a.c.Favorite {
					return -1
				}
				return 1
			}
			return strings.Compare(a.name, b.name)
		}
	})
	ciphers := make([]Cipher, len(out))
	for i, m := range out {
		ciphers[i] = m.c
	}
	return ciphers
}

// Count is how many ciphers a filter's scope, folder and type hold, without
// a query: the rail's badges say what a section holds, not what a search
// found.
func (v Vault) Count(f Filter) int {
	f.Query = ""
	folders := v.FolderSet(f.Folder)
	collections := v.CollectionSet(f.Collection)
	n := 0
	for _, c := range v.Ciphers {
		if f.keepsIn(c, folders, collections, v, SearchQuery{}) {
			n++
		}
	}
	return n
}

// ByID is the cipher with that ID, or the zero cipher.
func (v Vault) ByID(id string) Cipher {
	for _, c := range v.Ciphers {
		if c.ID == id {
			return c
		}
	}
	return Cipher{}
}

// SearchAll returns every cipher matching query across the whole vault.
// Unless the query explicitly asks for is:trash or is:archived, trashed and
// archived items are excluded.
func (v Vault) SearchAll(query string) []Cipher {
	parsed := ParseQuery(query)
	if parsed.Empty() {
		return nil
	}
	includeTrash := false
	includeArchived := false
	for _, tok := range parsed.Tokens {
		if tok.Key == "is" && !tok.Negate {
			switch tok.Value {
			case "trash", "deleted":
				includeTrash = true
			case "archived", "archive":
				includeArchived = true
			}
		}
	}
	var out []Cipher
	for _, c := range v.Ciphers {
		if c.Deleted() && !includeTrash {
			continue
		}
		if c.Archived() && !c.Deleted() && !includeArchived {
			continue
		}
		if parsed.Matches(c, v) {
			out = append(out, c)
		}
	}
	slices.SortStableFunc(out, func(a, b Cipher) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// Describe names what the cipher is: its type, and its folder, as the
// header under its name says.
func Describe(c Cipher, v Vault) string {
	kind := c.Type.Noun()
	if name := v.FolderName(c.FolderID); name != "" {
		return kind + " · " + name
	}
	return kind
}
