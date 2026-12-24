package vault

import (
	"strings"
)

// SearchToken is one parsed clause of a search query: either a plain free-text
// term (Key == "") or a scoped operator like folder:work, type:login,
// is:favorite, has:totp, uri:github.com, optionally negated with "-".
type SearchToken struct {
	Key    string // "", "folder", "type", "is", "has", "name", "username", "uri", "notes"
	Value  string // lowercased value
	Negate bool
}

// SearchQuery is a parsed query of AND-combined tokens.
type SearchQuery struct {
	Raw    string
	Tokens []SearchToken
}

// Empty reports whether the query contains no tokens.
func (q SearchQuery) Empty() bool { return len(q.Tokens) == 0 }

// PlainTerms returns the concatenated non-operator positive terms for fuzzy
// name ranking (e.g. in Quick Access).
func (q SearchQuery) PlainTerms() string {
	var parts []string
	for _, tok := range q.Tokens {
		if tok.Key == "" && !tok.Negate && tok.Value != "" {
			parts = append(parts, tok.Value)
		}
	}
	return strings.Join(parts, " ")
}

// HasOperators reports whether any token uses a structured operator or negation.
func (q SearchQuery) HasOperators() bool {
	for _, tok := range q.Tokens {
		if tok.Key != "" || tok.Negate {
			return true
		}
	}
	return false
}

// ParseQuery parses raw into AND-combined search tokens supporting quoted
// phrases (e.g. folder:"Work/Dev" or "exact phrase") and "-" negation.
func ParseQuery(raw string) SearchQuery {
	s := strings.TrimSpace(raw)
	if s == "" {
		return SearchQuery{}
	}
	parts := splitQueryParts(s)
	tokens := make([]SearchToken, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			continue
		}
		neg := false
		if strings.HasPrefix(p, "-") && len(p) > 1 {
			neg = true
			p = p[1:]
		}
		if idx := strings.IndexByte(p, ':'); idx > 0 {
			key := strings.ToLower(p[:idx])
			val := strings.ToLower(unquote(p[idx+1:]))
			if isSearchOperator(key) {
				if val == "" {
					continue
				}
				tokens = append(tokens, SearchToken{Key: key, Value: val, Negate: neg})
				continue
			}
		}
		val := strings.ToLower(unquote(p))
		if val == "" {
			continue
		}
		tokens = append(tokens, SearchToken{Value: val, Negate: neg})
	}
	return SearchQuery{Raw: raw, Tokens: tokens}
}

func isSearchOperator(key string) bool {
	switch key {
	case "folder", "type", "is", "has", "name", "username", "uri", "url", "notes", "org", "organization", "vault", "collection":
		return true
	}
	return false
}

func splitQueryParts(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	for i := range len(s) {
		ch := s[i]
		switch {
		case ch == '"':
			inQuote = !inQuote
			cur.WriteByte(ch)
		case (ch == ' ' || ch == '\t') && !inQuote:
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteByte(ch)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func unquote(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return strings.Trim(s, `"`)
}

// Matches reports whether c satisfies every token in q within vault v.
func (q SearchQuery) Matches(c Cipher, v Vault) bool {
	for _, tok := range q.Tokens {
		ok := matchToken(tok, c, v)
		if tok.Negate {
			ok = !ok
		}
		if !ok {
			return false
		}
	}
	return true
}

func matchToken(tok SearchToken, c Cipher, v Vault) bool {
	switch tok.Key {
	case "":
		if c.Holds(tok.Value) {
			return true
		}
		if c.OrganizationID != "" && strings.Contains(strings.ToLower(v.OrganizationName(c.OrganizationID)), tok.Value) {
			return true
		}
		return false
	case "org", "organization":
		if c.OrganizationID == "" {
			return false
		}
		return strings.Contains(strings.ToLower(v.OrganizationName(c.OrganizationID)), tok.Value)
	case "vault":
		switch tok.Value {
		case "personal", "my", "mine", "个人":
			return c.OrganizationID == ""
		case "shared", "org", "organization", "组织", "共享":
			return c.OrganizationID != ""
		default:
			if c.OrganizationID == "" {
				return false
			}
			return strings.Contains(strings.ToLower(v.OrganizationName(c.OrganizationID)), tok.Value)
		}
	case "collection":
		for _, cid := range c.CollectionIDs {
			cname := strings.ToLower(v.CollectionName(cid))
			if cname != "" && (cname == tok.Value || strings.HasPrefix(cname, tok.Value+"/") || strings.Contains(cname, tok.Value)) {
				return true
			}
		}
		return false
	case "name":
		return strings.Contains(strings.ToLower(c.Name), tok.Value)
	case "notes":
		return strings.Contains(strings.ToLower(c.Notes), tok.Value)
	case "username":
		if c.Login != nil && strings.Contains(strings.ToLower(c.Login.Username), tok.Value) {
			return true
		}
		if c.Identity != nil && strings.Contains(strings.ToLower(c.Identity.Username), tok.Value) {
			return true
		}
		return false
	case "uri", "url":
		if c.Login == nil {
			return false
		}
		for _, u := range c.Login.URIs {
			if strings.Contains(strings.ToLower(u.URI), tok.Value) {
				return true
			}
		}
		return false
	case "folder":
		if tok.Value == "none" || tok.Value == "unassigned" || tok.Value == "未分类" || tok.Value == "无文件夹" {
			return c.FolderID == ""
		}
		if c.FolderID == "" {
			return false
		}
		fname := strings.ToLower(v.FolderName(c.FolderID))
		if fname == "" {
			return false
		}
		return fname == tok.Value || strings.HasPrefix(fname, tok.Value+"/") || strings.Contains(fname, tok.Value)
	case "type":
		return matchCipherType(c.Type, tok.Value)
	case "is":
		switch tok.Value {
		case "favorite", "fav", "starred":
			return c.Favorite
		case "reprompt", "protected":
			return c.Reprompt != 0
		case "trash", "deleted":
			return c.Deleted()
		case "archived", "archive":
			return c.Archived()
		case "shared", "org", "organization":
			return c.OrganizationID != ""
		case "personal", "mine":
			return c.OrganizationID == ""
		case "readonly", "viewonly":
			return !c.CanEdit()
		case "hidden", "hidepassword":
			return !c.CanViewPassword()
		}
		return false
	case "has":
		switch tok.Value {
		case "totp", "otp", "2fa":
			return c.Login != nil && strings.TrimSpace(c.Login.TOTP) != ""
		case "attachment", "attachments", "file":
			return len(c.Attachments) > 0
		case "passkey", "passkeys", "fido2":
			return c.Login != nil && len(c.Login.Passkeys) > 0
		case "notes", "note":
			return strings.TrimSpace(c.Notes) != ""
		case "uri", "url":
			return c.Login != nil && len(c.Login.URIs) > 0
		}
		return false
	}
	return false
}

func matchCipherType(t CipherType, val string) bool {
	switch val {
	case "login", "logins", "1":
		return t == TypeLogin
	case "note", "notes", "securenote", "2":
		return t == TypeNote
	case "card", "cards", "3":
		return t == TypeCard
	case "identity", "identities", "4":
		return t == TypeIdentity
	case "ssh", "sshkey", "sshkeys", "5":
		return t == TypeSSHKey
	case "bank", "bankaccount", "bankaccounts", "6":
		return t == TypeBankAccount
	case "license", "licence", "driverslicense", "driverlicense", "7":
		return t == TypeDriversLicense
	case "passport", "passports", "8":
		return t == TypePassport
	}
	return false
}
