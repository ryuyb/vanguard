package launcher

import (
	"time"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/i18n"
)

// The vault package keeps the names of a cipher's type in English: it holds
// no language. The panel translates them here, where it shows them.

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

// describeCipher names what a cipher is: its type, and its folder, as the
// header of an item's page says.
func describeCipher(c vault.Cipher, v vault.Vault) string {
	if name := v.FolderName(c.FolderID); name != "" {
		return locales.QaFieldSuffix(typeNounLabel(c.Type), name)
	}
	return typeNounLabel(c.Type)
}

// formatDate writes a date as the panel shows it: in the language the app
// shows, in the user's formats.
func formatDate(t time.Time) string {
	return i18n.FormatDate(i18n.Locale(), t, i18n.DateOptions{Date: i18n.MediumStyle})
}
