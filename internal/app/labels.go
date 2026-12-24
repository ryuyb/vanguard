package app

import (
	"fmt"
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
	case vault.TypeBankAccount:
		return locales.TypeBankAccounts()
	case vault.TypeDriversLicense:
		return locales.TypeDriversLicenses()
	case vault.TypePassport:
		return locales.TypePassports()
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
	case vault.TypeBankAccount:
		return locales.TypeNounBankAccount()
	case vault.TypeDriversLicense:
		return locales.TypeNounDriversLicense()
	case vault.TypePassport:
		return locales.TypeNounPassport()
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
	if c.ReadOnly() {
		kind = locales.TypeUnsupportedItem()
	}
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
	case vault.MatchDomain:
		return locales.UriMatchDomain()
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

// linkedFieldTargetLabel returns a localized label for a Bitwarden LinkedIdType.
func linkedFieldTargetLabel(id *int) string {
	if id == nil {
		return locales.DetailLinkedUnknown(0)
	}
	switch *id {
	case vault.LinkedLoginUsername, vault.LinkedIdentityUsername:
		return locales.FieldUsername()
	case vault.LinkedLoginPassword:
		return locales.FieldPassword()
	case vault.LinkedCardCardholderName:
		return locales.EditorCardholderName()
	case vault.LinkedCardExpMonth:
		return locales.EditorExpMonth()
	case vault.LinkedCardExpYear:
		return locales.EditorExpYear()
	case vault.LinkedCardCode:
		return locales.EditorSecurityCode()
	case vault.LinkedCardBrand:
		return locales.FieldCardBrand()
	case vault.LinkedCardNumber:
		return locales.FieldCardNumber()
	case vault.LinkedIdentityTitle:
		return locales.EditorTitle()
	case vault.LinkedIdentityMiddleName:
		return locales.EditorMiddleName()
	case vault.LinkedIdentityFirstName:
		return locales.EditorFirstName()
	case vault.LinkedIdentityLastName:
		return locales.EditorLastName()
	case vault.LinkedIdentityAddress1:
		return locales.EditorAddress()
	case vault.LinkedIdentityAddress2:
		return locales.EditorAddress2()
	case vault.LinkedIdentityAddress3:
		return locales.EditorAddress3()
	case vault.LinkedIdentityCity:
		return locales.EditorCity()
	case vault.LinkedIdentityState:
		return locales.EditorState()
	case vault.LinkedIdentityPostalCode:
		return locales.EditorPostalCode()
	case vault.LinkedIdentityCountry:
		return locales.EditorCountry()
	case vault.LinkedIdentityCompany:
		return locales.FieldCompany()
	case vault.LinkedIdentityEmail:
		return locales.FieldEmail()
	case vault.LinkedIdentityPhone:
		return locales.FieldPhone()
	case vault.LinkedIdentitySSN:
		return locales.FieldSSN()
	case vault.LinkedIdentityPassportNumber:
		return locales.FieldPassportNumber()
	case vault.LinkedIdentityLicenseNumber:
		return locales.FieldLicenseNumber()
	}
	return fmt.Sprintf("#%d", *id)
}

// linkedFieldDisplay returns the human-readable detail text for a Linked field.
func linkedFieldDisplay(id *int) string {
	if id == nil {
		return locales.DetailLinkedUnknown(0)
	}
	if vault.LinkedLabel(*id) == "" {
		return locales.DetailLinkedUnknown(*id)
	}
	return locales.DetailLinkedTo(linkedFieldTargetLabel(id))
}
