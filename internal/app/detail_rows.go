package app

import (
	"strings"
	"time"
	"unicode/utf8"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// rowAction is the primary click action of a detail row: the short hover cue
// ("Copy" or "Open"), its accessible label, and what clicking executes.
type rowAction struct {
	cue   string
	label string
	do    func()
}

// rowMenuAction is a secondary action placed inside the row's right-hand
// dropdown menu (e.g. Show/Hide secret, Copy website).
type rowMenuAction struct {
	label func() string
	do    func()
}

// detailRow is one line of the detail pane: its label, value, optional idle
// adornment, primary click-row action, and optional secondary menu actions.
type detailRow struct {
	label       string
	moreSubject string
	value       func(a *app)
	adorn       func(a *app)
	primary     *rowAction
	more        []rowMenuAction
}

func revealMenuAction(shown *ui.Signal[bool], showLabel, hideLabel string) rowMenuAction {
	return rowMenuAction{
		label: func() string {
			if shown.Peek() {
				return hideLabel
			}
			return showLabel
		},
		do: func() {
			shown.Update(func(v bool) bool { return !v })
		},
	}
}

func staticMenuAction(label string, do func()) rowMenuAction {
	return rowMenuAction{
		label: func() string { return label },
		do:    do,
	}
}

// cardRows are the cipher's own fields: those the primary card holds.
func (a *app) cardRows(c vault.Cipher) []detailRow {
	switch {
	case c.Login != nil:
		return a.loginRows(c)
	case c.Card != nil:
		return a.cardRowsOf(c)
	case c.Identity != nil:
		return a.identityRows(c)
	case c.SSHKey != nil:
		return a.sshRows(c)
	case c.Type == vault.TypeNote:
		return a.noteRows(c)
	}
	return nil
}

// notesRows is the cipher's notes as a row of their own, for every type but
// a secure note, whose text is its one field in the card.
func (a *app) notesRows(c vault.Cipher) []detailRow {
	if c.Notes == "" || c.Type == vault.TypeNote {
		return nil
	}
	notes := c.Notes
	return []detailRow{{
		label: "Notes",
		value: func(a *app) {
			ui.Text(notes).Style(fieldWrap, s.Wrap(true))
		},
		primary: &rowAction{
			cue: "Copy", label: "Copy notes",
			do: func() { a.copyText(notes) },
		},
	}}
}

// loginRows are a login's credentials: its username, its password, its
// verification code, and its passkeys.
func (a *app) loginRows(c vault.Cipher) []detailRow {
	l := c.Login
	var rows []detailRow

	if l.Username != "" {
		username := l.Username
		rows = append(rows, detailRow{
			label: "Username",
			value: func(a *app) { ui.Text(username).Style(fieldValueSm) },
			primary: &rowAction{
				cue: "Copy", label: "Copy username",
				do: func() { a.copyText(username) },
			},
		})
	}

	if l.Password != "" {
		password := l.Password
		shown := a.reveal("password:" + c.ID)
		score := passwordScore(password)
		label := passwordScoreLabel(score)
		dotColor, bgColor, fgColor := strengthBadgeColors(score)
		rows = append(rows, detailRow{
			label: "Password",
			value: func(a *app) {
				ui.Text(func() string {
					if shown.Get() {
						return password
					}
					return masked(password)
				}).Style(fieldMono)
			},
			adorn: func(a *app) {
				ui.Row().Style(strengthPill, s.Background(bgColor)).Children(func() {
					ui.Box().Style(strengthDot, s.Background(dotColor))
					ui.Text(label).Style(strengthText, s.TextColor(fgColor))
				})
			},
			primary: &rowAction{
				cue: "Copy", label: "Copy password",
				do: func() { a.copyText(password) },
			},
			more: []rowMenuAction{
				revealMenuAction(shown, "Show password", "Hide password"),
			},
		})
	}

	if l.TOTP != "" {
		// One tick drives both the code and its dial, so they follow the
		// same 30-second period.
		otpTick := otpTicker()
		rows = append(rows, detailRow{
			label: "One-Time Code",
			value: func(a *app) {
				ui.Text(func() string {
					otpTick.Get()
					return oneTimeCode(l.TOTP)
				}).Style(fieldOTP)
			},
			adorn: func(a *app) { otpDial(otpTick) },
			primary: &rowAction{
				cue: "Copy", label: "Copy one-time code",
				do: func() { a.copyText(oneTimeCode(l.TOTP)) },
			},
		})
	}

	for _, p := range l.Passkeys {
		p := p
		rows = append(rows, detailRow{
			label: "Passkey",
			value: func(a *app) {
				ui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
					ui.Icon(passkeySVG).Style(s.Width(14), s.Height(14), s.TextColor(cTextMuted), s.NoShrink(true))
					ui.Text("Created " + p.CreatedAt.Format("Jan 2, 2006")).Style(fieldValueSm)
				})
			},
		})
	}
	return rows
}

func strengthBadgeColors(score int) (dot, bg, fg s.Color) {
	switch {
	case score >= 3:
		return cSuccess, cSuccessSoft, cSuccess
	case score == 2:
		return cWarning, cWarning.Alpha(0.12), cWarning
	default:
		return cDanger, cDanger.Alpha(0.12), cDanger
	}
}

// uriRows are a login's websites, one row each: clicking opens the URL, and
// the dropdown offers copying it.
func (a *app) uriRows(c vault.Cipher) []detailRow {
	var rows []detailRow
	for i, u := range c.Login.URIs {
		u := u
		label := ""
		if i == 0 {
			label = "Websites"
		}
		match := u.Match.Label()
		rows = append(rows, detailRow{
			label:       label,
			moreSubject: u.URI,
			value: func(a *app) {
				ui.Text(u.URI).Style(
					s.FontSize(13.5), s.Font("SF Mono"), s.FontWeight(s.Medium),
					s.TextColor(cAccent), s.SingleLine(true),
				)
			},
			adorn: func(a *app) {
				ui.Text(match).Style(
					s.FontSize(10.5), s.Font("SF Mono"), s.Padding(2, 7), s.Radius(99),
					s.TextColor(cTextMuted), s.Background(cInputBg),
					s.BorderWidth(0.5), s.BorderColor(cCardBorder),
				)
			},
			primary: &rowAction{
				cue: "Open", label: "Open website",
				do: func() { openURL(u.URI) },
			},
			more: []rowMenuAction{
				staticMenuAction("Copy website", func() { a.copyText(u.URI) }),
			},
		})
	}
	return rows
}

// cardRowsOf are a card's own fields.
func (a *app) cardRowsOf(c vault.Cipher) []detailRow {
	k := c.Card
	var rows []detailRow

	if k.CardholderName != "" {
		name := k.CardholderName
		rows = append(rows, detailRow{
			label: "Cardholder",
			value: func(a *app) { ui.Text(name).Style(fieldValueSm) },
			primary: &rowAction{
				cue: "Copy", label: "Copy cardholder name",
				do: func() { a.copyText(name) },
			},
		})
	}

	if k.Number != "" {
		number := k.Number
		shown := a.reveal("number:" + c.ID)
		rows = append(rows, detailRow{
			label: "Card Number",
			value: func(a *app) {
				ui.Text(func() string {
					if shown.Get() {
						return groupDigits(number, 4)
					}
					return strings.Repeat("•", 4) + " " +
						strings.Repeat("•", 4) + " " +
						strings.Repeat("•", 4) + " " + number[len(number)-4:]
				}).Style(fieldMono)
			},
			primary: &rowAction{
				cue: "Copy", label: "Copy number",
				do: func() { a.copyText(number) },
			},
			more: []rowMenuAction{
				revealMenuAction(shown, "Show number", "Hide number"),
			},
		})
	}

	if k.ExpMonth != "" || k.ExpYear != "" {
		expiry := strings.TrimPrefix(k.ExpMonth+"/"+k.ExpYear, "/")
		rows = append(rows, detailRow{
			label: "Expiry Date",
			value: func(a *app) { ui.Text(expiry).Style(fieldMono) },
			primary: &rowAction{
				cue: "Copy", label: "Copy expiry date",
				do: func() { a.copyText(expiry) },
			},
		})
	}

	if k.Code != "" {
		code := k.Code
		shown := a.reveal("code:" + c.ID)
		rows = append(rows, detailRow{
			label: "Verification Number",
			value: func(a *app) {
				ui.Text(func() string {
					if shown.Get() {
						return code
					}
					return masked(code)
				}).Style(fieldMono)
			},
			primary: &rowAction{
				cue: "Copy", label: "Copy security code",
				do: func() { a.copyText(code) },
			},
			more: []rowMenuAction{
				revealMenuAction(shown, "Show security code", "Hide security code"),
			},
		})
	}
	return rows
}

// identityRows are an identity's own fields, in Bitwarden's order.
func (a *app) identityRows(c vault.Cipher) []detailRow {
	v := c.Identity
	var rows []detailRow

	add := func(label, text string, secret, mono bool) {
		if text == "" {
			return
		}
		value := text
		shown := a.reveal(label + ":" + c.ID)
		row := detailRow{
			label: label,
			value: func(a *app) {
				ui.Text(func() string {
					if secret && !shown.Get() {
						return masked(value)
					}
					return value
				}).Style(valueStyle(fieldValueSm, mono))
			},
			primary: &rowAction{
				cue: "Copy", label: "Copy " + strings.ToLower(label),
				do: func() { a.copyText(value) },
			},
		}
		if secret {
			row.more = []rowMenuAction{
				revealMenuAction(shown, "Show value", "Hide value"),
			}
		}
		rows = append(rows, row)
	}

	add("Name", joinNames(v.Title, v.FirstName, v.MiddleName, v.LastName), false, false)
	add("Username", v.Username, false, false)
	add("Company", v.Company, false, false)
	add("SSN", v.SSN, true, true)
	add("Passport Number", v.PassportNumber, true, true)
	add("License Number", v.LicenseNumber, true, true)
	add("Email", v.Email, false, false)
	add("Phone", v.Phone, false, false)

	if address := joinLines(
		v.Address1, v.Address2, v.Address3,
		joinComma(v.City, v.State, v.PostalCode),
		v.Country,
	); address != "" {
		address := address
		rows = append(rows, detailRow{
			label: "Address",
			value: func(a *app) { ui.Text(address).Style(fieldWrap, s.Wrap(true)) },
			primary: &rowAction{
				cue: "Copy", label: "Copy address",
				do: func() { a.copyText(address) },
			},
		})
	}
	return rows
}

// sshRows are an SSH key's fields, private key first.
func (a *app) sshRows(c vault.Cipher) []detailRow {
	k := c.SSHKey
	var rows []detailRow

	if k.PrivateKey != "" {
		private := k.PrivateKey
		shown := a.reveal("private:" + c.ID)
		rows = append(rows, detailRow{
			label: "Private Key",
			value: func(a *app) {
				ui.Text(func() string {
					if shown.Get() {
						return "-----BEGIN OPENSSH PRIVATE KEY-----"
					}
					return masked("1234567890123456")
				}).Style(fieldMono)
			},
			primary: &rowAction{
				cue: "Copy", label: "Copy private key",
				do: func() { a.copyText(private) },
			},
			more: []rowMenuAction{
				revealMenuAction(shown, "Show private key", "Hide private key"),
			},
		})
	}

	if k.PublicKey != "" {
		public := k.PublicKey
		rows = append(rows, detailRow{
			label: "Public Key",
			value: func(a *app) {
				ui.Text(public).Style(
					s.FontSize(12), s.Font("SF Mono"),
					s.TextColor(cTextSecondary),
					s.Wrap(true), s.BreakAll(true),
				)
			},
			primary: &rowAction{
				cue: "Copy", label: "Copy public key",
				do: func() { a.copyText(public) },
			},
		})
	}

	if k.KeyFingerprint != "" {
		fp := k.KeyFingerprint
		rows = append(rows, detailRow{
			label: "Fingerprint",
			value: func(a *app) { ui.Text(fp).Style(fieldMono) },
			primary: &rowAction{
				cue: "Copy", label: "Copy fingerprint",
				do: func() { a.copyText(fp) },
			},
		})
	}
	return rows
}

// noteRows are a note's own field: its text, which is the whole of it.
func (a *app) noteRows(c vault.Cipher) []detailRow {
	if c.Notes == "" {
		return nil
	}
	notes := c.Notes
	return []detailRow{{
		label: "Notes",
		value: func(a *app) {
			ui.Text(notes).Style(s.FontSize(13.5), s.Font("SF Mono"), s.TextColor(cTextPrimary), s.Wrap(true), s.LineHeight(1.7))
		},
		primary: &rowAction{
			cue: "Copy", label: "Copy notes",
			do: func() { a.copyText(notes) },
		},
	}}
}

// customRows are the cipher's custom fields, each as a row of its own: a
// hidden one shows as dots until it is revealed via its dropdown.
func (a *app) customRows(c vault.Cipher) []detailRow {
	var rows []detailRow
	for _, f := range c.Fields {
		f := f
		shown := a.reveal("field:" + f.Name + ":" + c.ID)
		row := detailRow{
			label: f.Name,
			value: func(a *app) {
				ui.Text(func() string {
					if f.Type == vault.FieldHidden && !shown.Get() {
						return masked(f.Value)
					}
					return f.Value
				}).Style(valueStyle(fieldValueSm, f.Type == vault.FieldHidden))
			},
			primary: &rowAction{
				cue: "Copy", label: "Copy " + f.Name,
				do: func() { a.copyText(f.Value) },
			},
		}
		if f.Type == vault.FieldHidden {
			row.more = []rowMenuAction{
				revealMenuAction(shown, "Show "+f.Name, "Hide "+f.Name),
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// valueStyle is a value's style, monospaced when it is a secret.
func valueStyle(base s.Attr, mono bool) s.Attr {
	if mono {
		return s.Of(base, s.Font("SF Mono"), s.LetterSpacing(0.8))
	}
	return base
}

func oneTimeCode(secret string) string {
	return crypto.TOTPCode(secret, time.Now())
}

func groupDigits(number string, size int) string {
	var parts []string
	for len(number) > size {
		parts = append(parts, number[:size])
		number = number[size:]
	}
	parts = append(parts, number)
	return strings.Join(parts, " ")
}

func joinNames(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			kept = append(kept, strings.TrimSpace(p))
		}
	}
	return strings.Join(kept, " ")
}

func joinComma(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			kept = append(kept, strings.TrimSpace(p))
		}
	}
	return strings.Join(kept, ", ")
}

func joinLines(lines ...string) string {
	var kept []string
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			kept = append(kept, strings.TrimSpace(l))
		}
	}
	return strings.Join(kept, "\n")
}

func utf8RuneCount(str string) int { return utf8.RuneCountInString(str) }
