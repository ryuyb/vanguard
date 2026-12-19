package app

import (
	"strings"
	"vanguard/internal/vault"
	"vanguard/locales"
)

// The vault package keeps the names of a cipher's type in English: it holds
// no language. The window translates them here, where it shows them.

// typeGroupLabel is a cipher type as the type filter names it: a group of
// items, as "Logins".
func typeGroupLabel(t vault.CipherType) string {
	switch t {
	case vault.TypeLogin:
		return locales.TypeLogins()
	case vault.TypeNote:
		return locales.TypeSecureNotes()
	case vault.TypeCard:
		return locales.TypeCards()
	case vault.TypeIdentity:
		return locales.TypeIdentities()
	case vault.TypeSSHKey:
		return locales.TypeSSHKeys()
	}
	return locales.TypeItems()
}

// typeNounLabel is a cipher type as one item's line names it: "Login".
func typeNounLabel(t vault.CipherType) string {
	switch t {
	case vault.TypeLogin:
		return locales.TypeNounLogin()
	case vault.TypeNote:
		return locales.TypeNounNote()
	case vault.TypeCard:
		return locales.TypeNounCard()
	case vault.TypeIdentity:
		return locales.TypeNounIdentity()
	case vault.TypeSSHKey:
		return locales.TypeNounSSHKey()
	}
	return locales.TypeNounItem()
}

// lowerNounLabel is typeNounLabel as a sentence writes it: "a new login".
func lowerNounLabel(t vault.CipherType) string {
	return strings.ToLower(typeNounLabel(t))
}

// describeCipher names what a cipher is: its type, and its folder, as the
// header under its name says.
func describeCipher(c vault.Cipher, v vault.Vault) string {
	kind := typeNounLabel(c.Type)
	if name := v.FolderName(c.FolderID); name != "" {
		return kind + " · " + name
	}
	return kind
}

// uriMatchLabel is how a login's website is matched, in a word.
func uriMatchLabel(m *vault.URIMatch) string {
	if m == nil {
		return locales.UriMatchDefault()
	}
	switch *m {
	case vault.MatchHost:
		return locales.UriMatchHost()
	case vault.MatchStart:
		return locales.UriMatchStart()
	case vault.MatchExact:
		return locales.UriMatchExact()
	case vault.MatchRegex:
		return locales.UriMatchRegex()
	case vault.MatchNever:
		return locales.UriMatchNever()
	}
	return locales.UriMatchDefault()
}
