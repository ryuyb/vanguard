package launcher

import (
	"time"
	"vanguard/internal/uikit"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/i18n"
)

func typeNounLabel(t vault.CipherType) string { return uikit.TypeNounLabel(t) }
func cipherDisplayName(c vault.Cipher) string { return uikit.CipherDisplayName(c) }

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
