package main

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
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

	// fido2 is the encrypted fido2Credentials array as the server keeps it:
	// carried back on save so another client's passkeys survive an edit.
	fido2 json.RawMessage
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

	// passwordHistory is the encrypted password history as the server
	// keeps it, carried back on save.
	passwordHistory json.RawMessage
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

// keeps reports whether the filter shows c. folders is the filter's folder
// and the folders under it (vault.folderSet): a folder's choice shows what
// its subfolders hold too.
func (f filter) keeps(c cipher, folders map[string]bool) bool {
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
	if f.Folder != "" && !folders[c.FolderID] {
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

// folderByID returns the folder with id and whether there is one.
func (v vault) folderByID(id string) (folder, bool) {
	for _, f := range v.folders {
		if f.ID == id {
			return f, true
		}
	}
	return folder{}, false
}

// folderName is the name of a folder, for the detail header: its path, as
// Vaultwarden stores a folder's levels in the name itself.
func (v vault) folderName(id string) string {
	if f, ok := v.folderByID(id); ok {
		return f.Name
	}
	return ""
}

// folderSet returns the folder IDs that a folder choice at id covers: the
// folder itself and every folder under it, as choosing Work shows what is
// in Work/Dev too. A choice that names no folder covers itself alone.
func (v vault) folderSet(id string) map[string]bool {
	out := map[string]bool{}
	if id == "" {
		return out
	}
	root, ok := v.folderByID(id)
	if !ok {
		out[id] = true
		return out
	}
	prefix := root.Name
	for _, f := range v.folders {
		if f.ID == id || f.Name == prefix || strings.HasPrefix(f.Name, prefix+"/") {
			out[f.ID] = true
		}
	}
	return out
}

// folderTree is the vault's folders as a tree: the levels come from the
// slashes in each folder's name, top-level folders first, each level
// sorted by name.
func (v vault) folderTree() []folderNode {
	byPath := make(map[string]folder, len(v.folders))
	for _, f := range v.folders {
		byPath[f.Name] = f
	}
	children := map[string][]folder{}
	for _, f := range v.folders {
		parent := folderParent(f.Name)
		if parent != "" {
			if _, ok := byPath[parent]; !ok {
				// A name whose parent is missing shows at the top level.
				parent = ""
			}
		}
		children[parent] = append(children[parent], f)
	}
	var build func(path string) []folderNode
	build = func(path string) []folderNode {
		kids := slices.Clone(children[path])
		slices.SortFunc(kids, func(a, b folder) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
		out := make([]folderNode, len(kids))
		for i, f := range kids {
			out[i] = folderNode{Folder: f, Children: build(f.Name)}
		}
		return out
	}
	return build("")
}

// folderNode is one folder in the rail's tree, with the folders under it.
type folderNode struct {
	Folder   folder
	Children []folderNode
}

// folderBase is the folder's own name: the last level of its path.
func folderBase(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[i+1:]
	}
	return name
}

// folderParent is the path of a folder's parent, or "" for a top-level
// folder.
func folderParent(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[:i]
	}
	return ""
}

// folderSegments splits a folder name into its levels: a forward or a back
// slash separates them, as Vaultwarden stores them, and spaces around a
// level are trimmed. Empty levels are dropped.
func folderSegments(name string) []string {
	name = strings.ReplaceAll(name, "\\", "/")
	var out []string
	for _, part := range strings.Split(name, "/") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// folderPath normalizes a folder name to its levels joined by a forward
// slash; ok is false when the name has no level at all.
func folderPath(name string) (string, bool) {
	parts := folderSegments(name)
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "/"), true
}

// folderByPath returns the folder with the normalized path, and whether
// there is one.
func (v vault) folderByPath(path string) (folder, bool) {
	for _, f := range v.folders {
		if f.Name == path {
			return f, true
		}
	}
	return folder{}, false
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
	folders := v.folderSet(f.Folder)
	var out []match
	for _, c := range v.ciphers {
		if !f.keeps(c, folders) {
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
	folders := v.folderSet(f.Folder)
	n := 0
	for _, c := range v.ciphers {
		if f.keeps(c, folders) {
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

// add returns the vault with c added and the cipher as it was stored, its
// ID made if it has none and its times set: a new item starts at the top
// of its section only when it is a favorite, so its place is its name's.
func (v vault) add(c cipher) (vault, cipher) {
	now := time.Now()
	if c.ID == "" {
		c.ID = v.nextID()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	return vault{ciphers: append(slices.Clone(v.ciphers), c), folders: v.folders}, c
}

// put returns the vault with the cipher of ID replaced by c, its UpdatedAt
// set; the item's CreatedAt and DeletedAt stay as they were. A cipher the
// vault does not hold is left alone.
func (v vault) put(c cipher) vault {
	ciphers := slices.Clone(v.ciphers)
	for i := range ciphers {
		if ciphers[i].ID == c.ID {
			c.CreatedAt = ciphers[i].CreatedAt
			c.DeletedAt = ciphers[i].DeletedAt
			c.UpdatedAt = time.Now()
			ciphers[i] = c
			return vault{ciphers: ciphers, folders: v.folders}
		}
	}
	return v
}

// remove returns the vault without the cipher of ID: the trash's Delete
// forever takes it out for good.
func (v vault) remove(id string) vault {
	ciphers := slices.Clone(v.ciphers)
	ciphers = slices.DeleteFunc(ciphers, func(c cipher) bool { return c.ID == id })
	return vault{ciphers: ciphers, folders: v.folders}
}

// trash puts the cipher of ID in the trash, or takes it out when back is
// true. Its UpdatedAt stays where it was: moving to the trash is not an
// edit of what the item holds.
func (v vault) trash(id string, to bool) vault {
	ciphers := slices.Clone(v.ciphers)
	for i := range ciphers {
		if ciphers[i].ID != id {
			continue
		}
		ciphers[i].DeletedAt = nil
		if to {
			now := time.Now()
			ciphers[i].DeletedAt = &now
		}
		break
	}
	return vault{ciphers: ciphers, folders: v.folders}
}

// setFavorite sets the favorite flag of the cipher of ID: the item's
// UpdatedAt stays where it was, as the flag is not part of its content.
func (v vault) setFavorite(id string, on bool) vault {
	ciphers := slices.Clone(v.ciphers)
	for i := range ciphers {
		if ciphers[i].ID == id {
			ciphers[i].Favorite = on
			break
		}
	}
	return vault{ciphers: ciphers, folders: v.folders}
}

// addFolder returns the vault with a folder of path added: the path's
// levels, with any parent the vault does not hold yet added above it, as
// Vaultwarden lets a folder be "Work/Dev" and makes its levels itself. A
// path already in the vault changes nothing.
func (v vault) addFolder(name string) vault {
	levels := folderSegments(name)
	if len(levels) == 0 {
		return v
	}
	folders := slices.Clone(v.folders)
	for i := range levels {
		p := strings.Join(levels[:i+1], "/")
		if _, exists := v.folderByPath(p); exists {
			continue
		}
		base := slug(levels[i])
		id := base
		for n := 2; v.hasFolderID(id); n++ {
			id = base + "-" + strconv.Itoa(n)
		}
		folders = append(folders, folder{ID: id, Name: p})
	}
	return vault{ciphers: v.ciphers, folders: folders}
}

// hasFolderID reports whether a folder already uses id.
func (v vault) hasFolderID(id string) bool {
	_, ok := v.folderByID(id)
	return ok
}

// renameFolder returns the vault with the folder of ID renamed to name:
// the levels below it move with it, so renaming Work to Job renames
// Work/Dev to Job/Dev. A folder with no name keeps its name.
func (v vault) renameFolder(id, name string) vault {
	f, ok := v.folderByID(id)
	if !ok {
		return v
	}
	path, ok := folderPath(name)
	if !ok {
		return v
	}
	oldPath := f.Name
	folders := slices.Clone(v.folders)
	for i := range folders {
		switch {
		case folders[i].ID == id:
			folders[i].Name = path
		case strings.HasPrefix(folders[i].Name, oldPath+"/"):
			folders[i].Name = path + folders[i].Name[len(oldPath):]
		}
	}
	return vault{ciphers: v.ciphers, folders: folders}
}

// removeFolder returns the vault without the folder of ID and the folders
// under it: their ciphers stay, with no folder, as removing a folder does
// not delete what it held.
func (v vault) removeFolder(id string) vault {
	f, ok := v.folderByID(id)
	if !ok {
		return v
	}
	drop := map[string]bool{id: true}
	for _, g := range v.folders {
		if strings.HasPrefix(g.Name, f.Name+"/") {
			drop[g.ID] = true
		}
	}
	folders := slices.DeleteFunc(slices.Clone(v.folders), func(g folder) bool { return drop[g.ID] })
	ciphers := slices.Clone(v.ciphers)
	for i := range ciphers {
		if drop[ciphers[i].FolderID] {
			ciphers[i].FolderID = ""
		}
	}
	return vault{ciphers: ciphers, folders: folders}
}

// nextID returns an ID no cipher has: one past the largest number the
// seeded vault's IDs reach.
func (v vault) nextID() string {
	max := 0
	for _, c := range v.ciphers {
		if n, err := strconv.Atoi(c.ID); err == nil && n > max {
			max = n
		}
	}
	return strconv.Itoa(max + 1)
}

// slug makes a folder's ID from its name: the name lowered, every run of
// characters that is not a letter or a digit joined by one hyphen, and the
// hyphens trimmed off both ends. A name with none, as only symbols, gets
// "folder".
func slug(name string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			hyphen = false
			continue
		}
		if !hyphen && b.Len() > 0 {
			b.WriteByte('-')
			hyphen = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "folder"
	}
	return s
}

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
