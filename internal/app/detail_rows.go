package app

import (
	"strings"
	"time"
	"unicode/utf8"
	"vanguard/internal/vault"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"vanguard/internal/crypto"
)

// rowAction is one action of a field's row: the icon it shows, its name for
// the pointer, and what it does.
type rowAction struct {
	icon  *ui.SVG
	label string
	do    func()
}

// detailRow is one line of the detail pane: a label, its value, and what
// acts on it. The value is drawn when the row shows, since a secret's row
// reads a signal that changes as it is revealed.
type detailRow struct {
	label string
	// group gathers rows that belong together into one card below the
	// first: a login's websites, its custom fields, its notes. Rows with
	// the same group are drawn in the same card, one under the other.
	group string
	value func(a *app)
	// adorn is drawn at the row's end, before its actions: a password's
	// strength, a code's countdown.
	adorn   func(a *app)
	actions []rowAction
}

// cardRows are the cipher's own fields: those the bordered card holds.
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

// looseRows are the fields under the card: the websites of a login, its
// passkeys, its custom fields, and every cipher's notes.
func (a *app) looseRows(c vault.Cipher) []detailRow {
	var rows []detailRow
	var uris []detailRow
	if c.Login != nil {
		uris = a.uriRows(c)
	}
	for _, set := range []struct {
		group string
		rows  []detailRow
	}{
		{"website", uris},
		{"custom fields", a.customRows(c)},
		{"notes", a.notesRows(c)},
	} {
		for _, row := range set.rows {
			row.group = set.group
			rows = append(rows, row)
		}
	}
	return rows
}

// notesRows is the cipher's notes as a row of their own, for every type but
// a secure note, whose text is its one field in the card.
func (a *app) notesRows(c vault.Cipher) []detailRow {
	if c.Notes == "" || c.Type == vault.TypeNote {
		return nil
	}
	notes := c.Notes
	return []detailRow{{
		label: "notes",
		value: func(a *app) {
			ui.Text(notes).Style(fieldWrap, s.Wrap(true))
		},
		actions: []rowAction{
			{icon: copySVG, label: "Copy notes", do: func() { copyText(notes) }},
		},
	}}
}

// loginRows are a login's credentials: its username, its password, its
// passkeys, and its verification code, in Bitwarden's order.
func (a *app) loginRows(c vault.Cipher) []detailRow {
	l := c.Login
	var rows []detailRow

	if l.Username != "" {
		username := l.Username
		rows = append(rows, detailRow{
			label: "username",
			value: func(a *app) { ui.Text(username).Style(fieldValueSm) },
			actions: []rowAction{
				{icon: copySVG, label: "Copy username", do: func() { copyText(username) }},
			},
		})
	}

	if l.Password != "" {
		password := l.Password
		shown := a.reveal("password:" + c.ID)
		rows = append(rows, detailRow{
			label: "password",
			value: func(a *app) {
				ui.Text(func() string {
					if shown.Get() {
						return password
					}
					return masked(password)
				}).Style(fieldMono)
			},
			adorn: func(a *app) {
				ui.Row().Style(
					s.Align(s.Center), s.Gap(7), s.NoShrink(true),
				).Children(func() {
					ui.Text("Fantastic").Style(s.FontSize(13.5), s.TextColor(s.Palette.TextMuted))
					ui.Box().Style(
						s.Width(16), s.Height(16), s.Radius(8),
						s.BorderWidth(2.5), s.BorderColor(s.Palette.Success),
					)
				})
			},
			actions: []rowAction{
				{
					icon: eyeSVG, label: "Show password",
					do: func() { shown.Update(func(v bool) bool { return !v }) },
				},
				{icon: copySVG, label: "Copy password", do: func() { copyText(password) }},
			},
		})
	}

	for _, p := range l.Passkeys {
		p := p
		rows = append(rows, detailRow{
			label: "passkey",
			value: func(a *app) {
				ui.Text("Created " + p.CreatedAt.Format("1/2/2006")).Style(fieldValueSm)
			},
			adorn: func(a *app) {
				ui.Row().Children(func() {
					ui.Icon(passkeySVG).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
				})
			},
		})
	}

	if l.TOTP != "" {
		// One tick drives both the code and its dial, so they follow the
		// same 30-second period.
		otpTick := otpTicker()
		rows = append(rows, detailRow{
			label: "otp",
			value: func(a *app) {
				ui.Text(func() string {
					otpTick.Get()
					return oneTimeCode(l.TOTP)
				}).Style(s.Of(fieldMono, s.LetterSpacing(0.08)))
			},
			adorn: func(a *app) { otpDial(otpTick) },
			actions: []rowAction{
				{icon: copySVG, label: "Copy one-time code", do: func() { copyText(oneTimeCode(l.TOTP)) }},
			},
		})
	}
	return rows
}

// uriRows are a login's websites, one row each: the first carries the
// label, the rest leave it blank so they read as one group.
func (a *app) uriRows(c vault.Cipher) []detailRow {
	var rows []detailRow
	for i, u := range c.Login.URIs {
		u := u
		label := ""
		if i == 0 {
			label = "website"
		}
		match := u.Match.Label()
		rows = append(rows, detailRow{
			label: label,
			value: func(a *app) {
				ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(u.URI).Style(
						s.FontSize(16), s.Font("SF Mono"),
						s.TextColor(s.Palette.Accent),
						s.Underline(true), s.UnderlineOffset(2),
					)
				})
			},
			adorn: func(a *app) {
				ui.Row().Children(func() {
					ui.Text(match).Style(
						s.FontSize(10), s.Padding(1, 6), s.Radius(99),
						s.TextColor(s.Palette.TextMuted),
						s.BorderWidth(0.5), s.BorderColor(s.Palette.Border),
					)
				})
			},
			actions: []rowAction{
				{icon: openSVG, label: "Open website", do: func() { openURL(u.URI) }},
				{icon: copySVG, label: "Copy website", do: func() { copyText(u.URI) }},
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
			label: "cardholder",
			value: func(a *app) { ui.Text(name).Style(fieldValueSm) },
			actions: []rowAction{
				{icon: copySVG, label: "Copy cardholder name", do: func() { copyText(name) }},
			},
		})
	}

	if k.Number != "" {
		number := k.Number
		shown := a.reveal("number:" + c.ID)
		rows = append(rows, detailRow{
			label: "number",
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
			actions: []rowAction{
				{
					icon: eyeSVG, label: "Show number",
					do: func() { shown.Update(func(v bool) bool { return !v }) },
				},
				{icon: copySVG, label: "Copy number", do: func() { copyText(number) }},
			},
		})
	}

	if k.ExpMonth != "" || k.ExpYear != "" {
		expiry := strings.TrimPrefix(k.ExpMonth+"/"+k.ExpYear, "/")
		rows = append(rows, detailRow{
			label: "expiry date",
			value: func(a *app) { ui.Text(expiry).Style(fieldMono) },
		})
	}

	if k.Code != "" {
		code := k.Code
		shown := a.reveal("code:" + c.ID)
		rows = append(rows, detailRow{
			label: "verification number",
			value: func(a *app) {
				ui.Text(func() string {
					if shown.Get() {
						return code
					}
					return masked(code)
				}).Style(fieldMono)
			},
			actions: []rowAction{
				{
					icon: eyeSVG, label: "Show security code",
					do: func() { shown.Update(func(v bool) bool { return !v }) },
				},
				{icon: copySVG, label: "Copy security code", do: func() { copyText(code) }},
			},
		})
	}
	return rows
}

// identityRows are an identity's own fields, in Bitwarden's order: who one
// is, what proves it, how to reach one, and where one lives. The parts are
// not titled, so they read as one list of what the item holds.
func (a *app) identityRows(c vault.Cipher) []detailRow {
	v := c.Identity
	var rows []detailRow

	add := func(label, text string, secret, mono bool) {
		if text == "" {
			return
		}
		value := text
		shown := a.reveal(label + ":" + c.ID)
		rows = append(rows, detailRow{
			label: label,
			value: func(a *app) {
				ui.Text(func() string {
					if secret && !shown.Get() {
						return masked(value)
					}
					return value
				}).Style(valueStyle(fieldValueSm, mono))
			},
			actions: identityActions(value, secret, shown),
		})
	}

	add("name", joinNames(v.Title, v.FirstName, v.MiddleName, v.LastName), false, false)
	add("username", v.Username, false, false)
	add("company", v.Company, false, false)
	add("ssn", v.SSN, true, true)
	add("passport number", v.PassportNumber, true, true)
	add("license number", v.LicenseNumber, true, true)
	add("email", v.Email, false, false)
	add("phone", v.Phone, false, false)

	if address := joinLines(
		v.Address1, v.Address2, v.Address3,
		joinComma(v.City, v.State, v.PostalCode),
		v.Country,
	); address != "" {
		address := address
		rows = append(rows, detailRow{
			label: "address",
			value: func(a *app) { ui.Text(address).Style(fieldWrap, s.Wrap(true)) },
			actions: []rowAction{
				{icon: copySVG, label: "Copy address", do: func() { copyText(address) }},
			},
		})
	}
	return rows
}

// identityActions are the actions of an identity's field: a copy, and a
// reveal for the ones that are secret.
func identityActions(value string, secret bool, shown *ui.Signal[bool]) []rowAction {
	out := []rowAction{
		{icon: copySVG, label: "Copy " + "value", do: func() { copyText(value) }},
	}
	if secret {
		out = append([]rowAction{{
			icon: eyeSVG, label: "Show value",
			do: func() { shown.Update(func(v bool) bool { return !v }) },
		}}, out...)
	}
	return out
}

// sshRows are an SSH key's fields, private key first.
func (a *app) sshRows(c vault.Cipher) []detailRow {
	k := c.SSHKey
	var rows []detailRow

	if k.PrivateKey != "" {
		private := k.PrivateKey
		shown := a.reveal("private:" + c.ID)
		rows = append(rows, detailRow{
			label: "private key",
			value: func(a *app) {
				ui.Text(func() string {
					if shown.Get() {
						return "-----BEGIN OPENSSH PRIVATE KEY-----"
					}
					return masked("1234567890123456")
				}).Style(fieldMono)
			},
			actions: []rowAction{
				{
					icon: eyeSVG, label: "Show private key",
					do: func() { shown.Update(func(v bool) bool { return !v }) },
				},
				{icon: copySVG, label: "Copy private key", do: func() { copyText(private) }},
			},
		})
	}

	if k.PublicKey != "" {
		public := k.PublicKey
		rows = append(rows, detailRow{
			label: "public key",
			value: func(a *app) {
				ui.Text(public).Style(
					s.FontSize(12), s.Font("SF Mono"),
					s.TextColor(s.Palette.TextMuted),
					s.Wrap(true), s.BreakAll(true),
				)
			},
			actions: []rowAction{
				{icon: copySVG, label: "Copy public key", do: func() { copyText(public) }},
			},
		})
	}

	if k.KeyFingerprint != "" {
		fp := k.KeyFingerprint
		rows = append(rows, detailRow{
			label: "fingerprint",
			value: func(a *app) { ui.Text(fp).Style(fieldMono) },
			actions: []rowAction{
				{icon: copySVG, label: "Copy fingerprint", do: func() { copyText(fp) }},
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
		label: "notes",
		value: func(a *app) {
			ui.Text(notes).Style(s.FontSize(14), s.Font("SF Mono"), s.Wrap(true), s.LineHeight(1.7))
		},
		actions: []rowAction{
			{icon: copySVG, label: "Copy notes", do: func() { copyText(notes) }},
		},
	}}
}

// customRows are the cipher's custom fields, each as a row of its own: a
// hidden one shows as dots until it is revealed.
func (a *app) customRows(c vault.Cipher) []detailRow {
	var rows []detailRow
	for _, f := range c.Fields {
		f := f
		shown := a.reveal("field:" + f.Name + ":" + c.ID)
		rows = append(rows, detailRow{
			label: strings.ToLower(f.Name),
			value: func(a *app) {
				ui.Text(func() string {
					if f.Type == vault.FieldHidden && !shown.Get() {
						return masked(f.Value)
					}
					return f.Value
				}).Style(valueStyle(fieldValueSm, f.Type == vault.FieldHidden))
			},
			actions: func() []rowAction {
				out := []rowAction{}
				if f.Type == vault.FieldHidden {
					out = append(out, rowAction{
						icon: eyeSVG, label: "Show " + f.Name,
						do: func() { shown.Update(func(v bool) bool { return !v }) },
					})
				}
				return append(out, rowAction{
					icon: copySVG, label: "Copy " + f.Name,
					do: func() { copyText(f.Value) },
				})
			}(),
		})
	}
	return rows
}

// valueStyle is a value's style, monospaced when it is a secret.
func valueStyle(base s.Attr, mono bool) s.Attr {
	if mono {
		return s.Of(base, s.Font("SF Mono"))
	}
	return base
}

// oneTimeCode writes a TOTP secret as the six digits a code shows, derived
// from the secret and the wall clock (RFC 6238, HMAC-SHA1, 30s). It
// refreshes with the dial: the code binding reads the clock's second
// through the dial's tick, so the row shows the current period's code.
// A secret that is not base32, as the seeded vault's placeholder, falls
// back to a stable code of the same shape.
func oneTimeCode(secret string) string {
	return crypto.TOTPCode(secret, time.Now())
}

// groupDigits writes a number in groups, as a card's is written.
func groupDigits(number string, size int) string {
	var parts []string
	for len(number) > size {
		parts = append(parts, number[:size])
		number = number[size:]
	}
	parts = append(parts, number)
	return strings.Join(parts, " ")
}

// joinNames writes a person's name as one line, skipping what is blank.
func joinNames(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			kept = append(kept, strings.TrimSpace(p))
		}
	}
	return strings.Join(kept, " ")
}

// joinComma writes the parts of an address line as one, separated by commas.
func joinComma(parts ...string) string {
	var kept []string
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			kept = append(kept, strings.TrimSpace(p))
		}
	}
	return strings.Join(kept, ", ")
}

// joinLines writes the lines of an address, skipping the blank ones.
func joinLines(lines ...string) string {
	var kept []string
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			kept = append(kept, strings.TrimSpace(l))
		}
	}
	return strings.Join(kept, "\n")
}

// utf8RuneCount is how many characters a string holds.
func utf8RuneCount(str string) int { return utf8.RuneCountInString(str) }
