// Package theme names the color and icon of each vault type, so the main
// window and the quick-access panel show an item alike.
package theme

import (
	"vanguard/internal/vault"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// sshKeyColor and noteColor name the accent of the two types the theme's
// palette has no color for: an SSH key's violet and a note's teal, each a
// pair for the light and the dark appearance.
var (
	sshKeyColor = s.LightDark(s.Hex("#7c3aed"), s.Hex("#a78bfa"))
	noteColor   = s.LightDark(s.Hex("#0d9488"), s.Hex("#2dd4bf"))
)

// TypeColor is the color of a type: its icon in the list and the detail
// header, and the tint of its tile.
func TypeColor(t vault.CipherType) s.Color {
	switch t {
	case vault.TypeLogin:
		return s.Palette.Accent
	case vault.TypeCard:
		return s.Palette.Warning
	case vault.TypeIdentity:
		return s.Palette.Success
	case vault.TypeSSHKey:
		return sshKeyColor
	case vault.TypeNote:
		return noteColor
	}
	return s.Palette.TextMuted
}

var (
	AllIcon      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/></svg>`))
	LoginIcon    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.5 2.6 2.5 15.4 0 18M12 3c-2.5 2.6-2.5 15.4 0 18"/></svg>`))
	CardIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="5" width="20" height="14" rx="2.5"/><path d="M2 10h20"/></svg>`))
	IdentityIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="8" r="4"/><path d="M4 21c0-4 3.6-6 8-6s8 2 8 6"/></svg>`))
	SSHIcon      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="7.5" cy="15.5" r="3.5"/><path d="M10 13L20 3M17 6l3 3M14 9l3 3"/></svg>`))
	NoteIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6 3h9l5 5v13a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1z"/><path d="M14 3v6h6"/><path d="M8 14h8M8 18h5"/></svg>`))
)

// TypeIcon is the icon of a type: the list's rows, the detail's header and
// the quick-access panel.
func TypeIcon(t vault.CipherType) *ui.SVG {
	switch t {
	case vault.TypeLogin:
		return LoginIcon
	case vault.TypeCard:
		return CardIcon
	case vault.TypeIdentity:
		return IdentityIcon
	case vault.TypeSSHKey:
		return SSHIcon
	case vault.TypeNote:
		return NoteIcon
	}
	return AllIcon
}
