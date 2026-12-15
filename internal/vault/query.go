package vault

import (
	"slices"
	"strings"
)

// Filter is what the window shows: a scope, a folder and a type, each
// narrowing the others, and a query within all of them. Every part is
// optional, and the parts are independent: Work's logins is a folder and a
// type at once.
type Filter struct {
	Scope  Scope
	Folder string
	Type   CipherType // 0 for every type
	Query  string
}

// Keeps reports whether the filter shows c. folders is the filter's folder
// and the folders under it (vault.folderSet): a folder's choice shows what
// its subfolders hold too.
func (f Filter) Keeps(c Cipher, folders map[string]bool) bool {
	switch f.Scope {
	case ScopeFavorites:
		if !c.Favorite || c.DeletedAt != nil {
			return false
		}
	case ScopeTrash:
		if c.DeletedAt == nil {
			return false
		}
	default:
		if c.DeletedAt != nil {
			return false
		}
	}
	if f.Folder != "" && !folders[c.FolderID] {
		return false
	}
	if f.Type != 0 && c.Type != f.Type {
		return false
	}
	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" && !c.Holds(q) {
		return false
	}
	return true
}

// Holds reports whether the query appears in what the cipher says of itself:
// its name, its notes, its username and its websites.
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
	if i := c.Identity; i != nil {
		for _, f := range []string{i.Email, i.Company, i.Username} {
			if strings.Contains(strings.ToLower(f), q) {
				return true
			}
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
	}
	return c.Type.Noun()
}

// Vault is the ciphers and folders, as the window shows them. It is a plain
// value, not a signal: the signals the view reads live in app.
type Vault struct {
	Ciphers []Cipher
	Folders []Folder
}

// Matching returns the ciphers the filter shows, favorites first, then by
// name.
func (v Vault) Matching(f Filter) []Cipher {
	// Each name is lowered once, as it is taken: sorting on it would
	// otherwise lower both sides of every comparison.
	type match struct {
		c    Cipher
		name string
	}
	folders := v.FolderSet(f.Folder)
	var out []match
	for _, c := range v.Ciphers {
		if !f.Keeps(c, folders) {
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
	n := 0
	for _, c := range v.Ciphers {
		if f.Keeps(c, folders) {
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

// SearchAll returns every cipher whose name, notes, username or websites
// hold the query, whatever the window's filter is: the global search looks
// through the whole vault.
func (v Vault) SearchAll(query string) []Cipher {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil
	}
	var out []Cipher
	for _, c := range v.Ciphers {
		if c.Deleted() {
			continue
		}
		if c.Holds(q) {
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
