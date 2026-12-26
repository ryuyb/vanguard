// Package uikit provides small UI helpers shared by the main window
// (internal/app) and the Quick Access panel (internal/launcher): concealed
// clipboard writes, localized cipher-type labels, live TOTP countdown timers,
// and human-readable value formatting.
package uikit

import (
	"strings"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// WriteClipboard puts text on the system clipboard. When concealed is true the
// write carries the platform's confidential-content mark so clipboard managers
// keep it out of their history. Without a running app (headless UI tests), the
// text goes to the window's clipboard, which the Tester reads.
func WriteClipboard(ctx *ui.Context, text string, concealed bool) {
	if mygo.App.IsReady() {
		if err := mygo.Clipboard.Write(transfer.TextData(text), mygo.ClipboardOptions{Concealed: concealed}); err == nil {
			return
		}
	}
	if ctx == nil {
		ctx = ui.Current()
	}
	ctx.WriteClipboard(text)
}

// TypeGroupLabel names a cipher type as a plural category label ("Logins").
func TypeGroupLabel(t vault.CipherType) string {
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

// TypeNounLabel names a cipher type as a singular noun ("Login").
func TypeNounLabel(t vault.CipherType) string {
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

// CipherDisplayName returns c's name, or a localized placeholder when c is an
// unreadable V2 blob-encrypted cipher whose name could not be decrypted.
func CipherDisplayName(c vault.Cipher) string {
	if strings.TrimSpace(c.Name) != "" {
		return c.Name
	}
	if c.BlobUnreadable || c.BlobEncrypted {
		return locales.CipherV2EncryptedName()
	}
	return c.Name
}

// OTPTicker returns a reactive signal tracking the seconds remaining in the
// current TOTP period, paced on the window's clock until the row unmounts.
func OTPTicker(period int) *ui.Signal[int] {
	if period <= 0 {
		period = 30
	}
	tick := ui.NewSignal(SecondsLeft(period))
	keep := ui.NewSignal(true)
	ui.OnCleanup(func() { keep.Set(false) })
	var step func()
	step = func() {
		if !keep.Peek() {
			return
		}
		if n := SecondsLeft(period); n != tick.Peek() {
			tick.Set(n)
		}
		ui.Current().After(time.Until(NextSecond()), step)
	}
	step()
	return tick
}

// NextSecond returns the next wall-clock second boundary.
func NextSecond() time.Time {
	return time.Now().Truncate(time.Second).Add(time.Second)
}

// SecondsLeft reports how many seconds remain in the current TOTP period.
func SecondsLeft(period int) int {
	return crypto.TOTPSecondsLeft(period, time.Now())
}

// GroupDigits splits number into space-separated chunks of size bytes.
func GroupDigits(number string, size int) string {
	var parts []string
	for len(number) > size {
		parts = append(parts, number[:size])
		number = number[size:]
	}
	parts = append(parts, number)
	return strings.Join(parts, " ")
}

// JoinNames joins non-empty trimmed strings with spaces.
func JoinNames(parts ...string) string {
	return joinNonEmpty(parts, " ")
}

// JoinComma joins non-empty trimmed strings with ", ".
func JoinComma(parts ...string) string {
	return joinNonEmpty(parts, ", ")
}

// JoinLines joins non-empty trimmed strings with newlines.
func JoinLines(lines ...string) string {
	return joinNonEmpty(lines, "\n")
}

func joinNonEmpty(items []string, sep string) string {
	var kept []string
	for _, s := range items {
		if t := strings.TrimSpace(s); t != "" {
			kept = append(kept, t)
		}
	}
	return strings.Join(kept, sep)
}
