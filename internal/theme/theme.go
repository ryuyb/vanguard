// Package theme names the Apple Atelier palette, type colors, icons, and
// login monogram helpers shared by the main window and quick-access panel.
package theme

import (
	"hash/fnv"
	"strings"
	"unicode"
	"unicode/utf8"

	"vanguard/internal/vault"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Shared Apple Atelier palette tokens for light and dark appearances.
var (
	RailBg           = s.LightDark(s.Hex("#F2F3F6"), s.Hex("#15171C"))
	ListBg           = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#1A1D24"))
	DetailBg         = s.LightDark(s.Hex("#F7F8FA"), s.Hex("#111318"))
	CardBg           = s.LightDark(s.Hex("#FFFFFF"), s.Hex("#1A1E26"))
	TopBarBg         = s.LightDark(s.Hex("#F4F5F8"), s.Hex("#15171C"))
	InputBg          = s.LightDark(s.Hex("#F1F3F7"), s.Hex("#222631"))
	HoverBg          = s.LightDark(s.Hex("#E9ECF2"), s.Hex("#242934"))
	PressedBg        = s.LightDark(s.Hex("#E1E5ED"), s.Hex("#2C3240"))
	RailActiveBg     = s.LightDark(s.Hex("#E2E7F2"), s.Hex("#252C3B"))
	ListActiveBg     = s.LightDark(s.Hex("#EEF3FE"), s.Hex("#1E283D"))
	Divider          = s.LightDark(s.Hex("#E6E8EE"), s.RGBA(255, 255, 255, 0.08))
	CardBorder       = s.LightDark(s.Hex("#E5E8F0"), s.RGBA(255, 255, 255, 0.09))
	InputBorder      = s.LightDark(s.Hex("#DFE3EC"), s.RGBA(255, 255, 255, 0.10))
	InputBorderFocus = s.LightDark(s.Hex("#2457D6"), s.Hex("#5B8DEF"))
	ListActiveBorder = s.LightDark(s.Hex("#C7D7FE"), s.Hex("#344E82"))

	TextPrimary   = s.LightDark(s.Hex("#111827"), s.Hex("#F3F5F8"))
	TextSecondary = s.LightDark(s.Hex("#4B5563"), s.Hex("#A6B0C2"))
	TextMuted     = s.LightDark(s.Hex("#7A8394"), s.Hex("#6F7A8F"))

	Accent      = s.LightDark(s.Hex("#2457D6"), s.Hex("#5B8DEF"))
	AccentHover = s.LightDark(s.Hex("#1D47B5"), s.Hex("#729DF5"))
	AccentSoft  = s.LightDark(s.Hex("#2457D6").Alpha(0.11), s.Hex("#5B8DEF").Alpha(0.18))
	AccentText  = s.Hex("#FFFFFF")

	Success     = s.LightDark(s.Hex("#16A34A"), s.Hex("#34D399"))
	SuccessSoft = s.LightDark(s.Hex("#16A34A").Alpha(0.11), s.Hex("#34D399").Alpha(0.16))
	Warning     = s.LightDark(s.Hex("#D97706"), s.Hex("#FBBF24"))
	WarningSoft = s.LightDark(s.Hex("#D97706").Alpha(0.12), s.Hex("#FBBF24").Alpha(0.16))
	Danger      = s.LightDark(s.Hex("#DC2626"), s.Hex("#F87171"))
	DangerSoft  = s.LightDark(s.Hex("#DC2626").Alpha(0.10), s.Hex("#F87171").Alpha(0.15))
	Teal        = s.LightDark(s.Hex("#0D9488"), s.Hex("#2DD4BF"))
	TealSoft    = s.LightDark(s.Hex("#0D9488").Alpha(0.12), s.Hex("#2DD4BF").Alpha(0.16))
	Org         = s.LightDark(s.Hex("#4F46E5"), s.Hex("#818CF8"))
	OrgSoft     = s.LightDark(s.Hex("#4F46E5").Alpha(0.10), s.Hex("#818CF8").Alpha(0.16))
)

var (
	sshKeyColor         = s.LightDark(s.Hex("#7C3AED"), s.Hex("#A78BFA"))
	noteColor           = Teal
	bankAccountColor    = s.LightDark(s.Hex("#0E7490"), s.Hex("#22D3EE"))
	driversLicenseColor = s.LightDark(s.Hex("#BE185D"), s.Hex("#F472B6"))
	passportColor       = s.LightDark(s.Hex("#4338CA"), s.Hex("#A5B4FC"))
)

// TypeColor is the color of a type: its icon in the list, the detail header,
// and the quick-access panel.
func TypeColor(t vault.CipherType) s.Color {
	switch t {
	case vault.TypeLogin:
		return Accent
	case vault.TypeCard:
		return Warning
	case vault.TypeIdentity:
		return Success
	case vault.TypeSSHKey:
		return sshKeyColor
	case vault.TypeNote:
		return noteColor
	case vault.TypeBankAccount:
		return bankAccountColor
	case vault.TypeDriversLicense:
		return driversLicenseColor
	case vault.TypePassport:
		return passportColor
	}
	return TextMuted
}

var loginHuePalette = []struct {
	bg s.Color
	fg s.Color
}{
	{s.LightDark(s.Hex("#24292F").Alpha(0.11), s.RGBA(255, 255, 255, 0.13)), s.LightDark(s.Hex("#24292F"), s.Hex("#F3F5F8"))},
	{s.LightDark(s.Hex("#4F46E5").Alpha(0.12), s.Hex("#818CF8").Alpha(0.20)), s.LightDark(s.Hex("#4338CA"), s.Hex("#A5B4FC"))},
	{s.LightDark(s.Hex("#EA580C").Alpha(0.12), s.Hex("#FB923C").Alpha(0.20)), s.LightDark(s.Hex("#C2410C"), s.Hex("#FDBA74"))},
	{s.LightDark(s.Hex("#2563EB").Alpha(0.12), s.Hex("#60A5FA").Alpha(0.20)), s.LightDark(s.Hex("#1D4ED8"), s.Hex("#93C5FD"))},
	{s.LightDark(s.Hex("#0D9488").Alpha(0.12), s.Hex("#2DD4BF").Alpha(0.20)), s.LightDark(s.Hex("#0F766E"), s.Hex("#5EEAD4"))},
	{s.LightDark(s.Hex("#7C3AED").Alpha(0.12), s.Hex("#A78BFA").Alpha(0.20)), s.LightDark(s.Hex("#6D28D9"), s.Hex("#C4B5FD"))},
	{s.LightDark(s.Hex("#DB2777").Alpha(0.11), s.Hex("#F472B6").Alpha(0.20)), s.LightDark(s.Hex("#BE185D"), s.Hex("#F9A8D4"))},
}

// CipherInitial returns the first visible letter or digit of name, uppercased.
func CipherInitial(name string) string {
	for _, r := range strings.TrimSpace(name) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return strings.ToUpper(string(r))
		}
	}
	if r, _ := utf8.DecodeRuneInString(strings.TrimSpace(name)); r != utf8.RuneError {
		return strings.ToUpper(string(r))
	}
	return "•"
}

// LoginBadgeColors picks a stable, refined tint and foreground color for a
// login's monogram tile.
func LoginBadgeColors(name string) (bg, fg s.Color) {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.Contains(lower, "github"):
		return loginHuePalette[0].bg, loginHuePalette[0].fg
	case strings.Contains(lower, "cloudflare"):
		return loginHuePalette[2].bg, loginHuePalette[2].fg
	case strings.Contains(lower, "linear"):
		return loginHuePalette[1].bg, loginHuePalette[1].fg
	case strings.Contains(lower, "alma"):
		return loginHuePalette[3].bg, loginHuePalette[3].fg
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(lower))
	p := loginHuePalette[int(h.Sum32())%len(loginHuePalette)]
	return p.bg, p.fg
}

// CipherTile renders a cipher's list or header icon tile: logins use a crisp
// monogram for instant scannability; other types use their tinted type icon.
func CipherTile(c vault.Cipher, size, radius, iconSz, fontSz float32, hero bool) {
	CipherTileWithIcon(c, nil, size, radius, iconSz, fontSz, hero)
}

// CipherTileWithIcon renders a cipher tile using icon when c is a login and
// icon is non-nil, falling back to CipherTile otherwise.
func CipherTileWithIcon(c vault.Cipher, icon ui.ImageSource, size, radius, iconSz, fontSz float32, hero bool) {
	if c.Type == vault.TypeLogin && icon != nil {
		CipherTileWithIconFunc(c, func() ui.ImageSource { return icon }, size, radius, iconSz, fontSz, hero)
		return
	}
	if c.Type == vault.TypeLogin && (!c.BlobUnreadable && (!c.BlobEncrypted || strings.TrimSpace(c.Name) != "")) {
		bg, fg := LoginBadgeColors(c.Name)
		if hero {
			bg = s.LightDark(s.Hex("#1F2937"), s.Hex("#252B37"))
			fg = s.Hex("#FFFFFF")
		}
		ui.Box().Style(
			s.Width(size), s.Height(size), s.Radius(radius), s.NoShrink(true),
			s.Align(s.Center), s.Justify(s.Center), s.Background(bg),
			s.BorderWidth(0.5), s.BorderColor(s.LightDark(s.RGBA(15, 23, 42, 0.07), s.RGBA(255, 255, 255, 0.09))),
		).Children(func() {
			ui.Text(CipherInitial(c.Name)).Style(
				s.FontSize(fontSz), s.FontWeight(s.Bold), s.TextColor(fg),
			)
		})
		return
	}
	fg := TypeColor(c.Type)
	ui.Box().Style(
		s.Width(size), s.Height(size), s.Radius(radius), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.Background(fg.Alpha(0.13)),
	).Children(func() {
		ui.Icon(TypeIcon(c.Type)).Style(s.Width(iconSz), s.Height(iconSz), s.TextColor(fg))
	})
}

// CipherTileWithIconFunc renders a login tile backed by a reactive website
// logo image source on a light neutral plate so dark transparent favicons
// stay legible in both light and dark appearances.
func CipherTileWithIconFunc(c vault.Cipher, icon func() ui.ImageSource, size, radius, iconSz, fontSz float32, hero bool) {
	if c.Type != vault.TypeLogin || icon == nil {
		CipherTile(c, size, radius, iconSz, fontSz, hero)
		return
	}
	pad := max(float32(3), size*0.16)
	imgSz := max(size-2*pad, 14)
	imgRadius := max(radius-pad*0.5, 2)
	ui.Box().Style(
		s.Width(size), s.Height(size), s.Radius(radius), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip),
		s.Background(s.LightDark(s.Hex("#FFFFFF"), s.Hex("#F3F4F6"))),
		s.BorderWidth(0.5), s.BorderColor(s.LightDark(s.RGBA(15, 23, 42, 0.08), s.RGBA(255, 255, 255, 0.14))),
	).Children(func() {
		ui.Image(icon).Fit(ui.Contain).Style(
			s.Width(imgSz), s.Height(imgSz), s.Radius(imgRadius),
		)
	})
}

var (
	AllIcon      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/></svg>`))
	LoginIcon    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.5 2.6 2.5 15.4 0 18M12 3c-2.5 2.6-2.5 15.4 0 18"/></svg>`))
	CardIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="5" width="20" height="14" rx="2.5"/><path d="M2 10h20"/></svg>`))
	IdentityIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="8" r="4"/><path d="M4 21c0-4 3.6-6 8-6s8 2 8 6"/></svg>`))
	SSHIcon      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="7.5" cy="15.5" r="3.5"/><path d="M10 13L20 3M17 6l3 3M14 9l3 3"/></svg>`))
	NoteIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M6 3h9l5 5v13a1 1 0 0 1-1 1H6a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1z"/><path d="M14 3v6h6"/><path d="M8 14h8M8 18h5"/></svg>`))
	OrgIcon      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M3 21h18"/><path d="M5 21V7l8-4v18"/><path d="M19 21V11l-6-4"/><path d="M9 9v.01M9 12v.01M9 15v.01M9 18v.01"/></svg>`))

	BankIcon     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M3 10 12 4l9 6"/><path d="M5 10v8M9 10v8M15 10v8M19 10v8"/><path d="M3 21h18M2 18h20"/></svg>`))
	LicenseIcon  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="2.5" y="5" width="19" height="14" rx="2.5"/><circle cx="8" cy="11" r="2.2"/><path d="M5 16c.4-1.4 1.6-2.2 3-2.2s2.6.8 3 2.2"/><path d="M14 9h4.5M14 12h4.5M14 15h3"/></svg>`))
	PassportIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><rect x="4.5" y="2.5" width="15" height="19" rx="2.5"/><circle cx="12" cy="10" r="3.2"/><path d="M8.8 10h6.4M12 6.8c1.2 1.4 1.2 5 0 6.4M12 6.8c-1.2 1.4-1.2 5 0 6.4"/><path d="M8 18h8"/></svg>`))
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
	case vault.TypeBankAccount:
		return BankIcon
	case vault.TypeDriversLicense:
		return LicenseIcon
	case vault.TypePassport:
		return PassportIcon
	}
	return AllIcon
}
