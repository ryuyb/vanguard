package launcher

import (
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"vanguard/internal/crypto"
	"vanguard/internal/theme"
	"vanguard/internal/vault"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The icons the detail page draws, the same shapes the main window uses,
// each a stroke SVG in the current color.
var (
	copyIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg>`))

	eyeIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7z"/><circle cx="12" cy="12" r="3"/></svg>`))

	eyeOffIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M10.6 5.2A10 10 0 0 1 12 5c6.5 0 10 7 10 7a17 17 0 0 1-2.6 3.6M6.7 6.7A17 17 0 0 0 2 12s3.5 7 10 7a10 10 0 0 0 4.3-.9"/><path d="M2 2l20 20"/></svg>`))

	openIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/><path d="M15 3h6v6M10 14 21 3"/></svg>`))

	chevronLeftIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 6-6 6 6 6"/></svg>`))

	checkIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg>`))
)

// The detail page's styles: the header over the fields, one card holding
// every field (the main window's field card), and the actions that sit at
// each row's end.
var (
	detailBar = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(12, 20, 10, 20))
	backBtn   = s.Of(
		s.Width(28), s.Height(28), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Radius(7), s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfaceHover), s.TextColor(s.Palette.Text)),
	)
	detailTile    = s.Of(s.Width(32), s.Height(32), s.NoShrink(true), s.Radius(9), s.Align(s.Center), s.Justify(s.Center))
	detailTitle   = s.Of(s.FontSize(18), s.FontWeight(s.Semibold), s.SingleLine(true))
	detailSub     = s.Of(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
	detailBodyPad = s.Of(s.Grow(0), s.Width(s.Fill), s.Padding(10, 20))
	detailCard    = s.Of(
		s.Width(s.Fill), s.BorderWidth(0.5), s.BorderColor(s.Palette.Border),
		s.Radius(10), s.Overflow(s.Clip), s.Background(s.Palette.Background),
	)
	detailRowBg = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Padding(10, 14),
		s.BorderWidth(0.5, 0, 0, 0), s.BorderColor(s.Palette.Border),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
	detailRowFirstBg = s.Of(detailRowBg, s.BorderWidth(0))
	// detailRowSel is the field ↑↓ chose: a tint of the accent, as a
	// chosen row in the list is.
	detailRowSel      = s.Of(detailRowBg, s.Background(s.Palette.Accent.Alpha(0.12)), s.Hover(s.Background(s.Palette.Accent.Alpha(0.16))))
	detailRowFirstSel = s.Of(detailRowSel, s.BorderWidth(0))
	detailLabel       = s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.LetterSpacing(0.2), s.SingleLine(true))
	detailValue       = s.Of(s.FontSize(15), s.SingleLine(true))
	detailMono        = s.Of(s.FontSize(14.5), s.Font("SF Mono"), s.SingleLine(true))
	detailWrap        = s.Of(s.FontSize(14), s.LineHeight(1.55), s.Wrap(true))
	detailWrapMono    = s.Of(s.FontSize(12), s.Font("SF Mono"), s.TextColor(s.Palette.TextMuted), s.Wrap(true), s.BreakAll(true))
	detailBtn         = s.Of(
		s.Width(26), s.Height(26), s.Align(s.Center), s.Justify(s.Center), s.Radius(6), s.NoShrink(true),
		s.TextColor(s.Palette.TextMuted),
		s.Hover(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text)),
	)
	detailEmpty = s.Of(s.Padding(12), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
)

// The heights of the detail page, in DIPs, as the list page's are measured:
// the header and footer, the room above and below the card, one field row,
// and an extra line of a wrapped value.
const (
	detailHeaderH    = 61
	detailFooterH    = 37
	detailPadY       = 20 // the body's top and bottom padding
	detailRowH       = 52 // 10+10 padding, label 13, gap 1, value 18
	detailLineH      = 22 // each wrapped line after the first
	detailCardBorder = 1  // the card's top and bottom 0.5
	detailMaxHeight  = 560
)

// copyFlash is how long a copied field shows its check mark.
const copyFlash = 1200 * time.Millisecond

// fieldKind is how a field's row acts: copy it, show and copy it, open and
// copy it, copy a one-time code, or nothing.
type fieldKind int

const (
	fieldPlain fieldKind = iota
	fieldSecret
	fieldOpen
	fieldOTP
	fieldInfo
)

// detailField is one field of the detail page: its label, the value it
// shows, what hides it while it is a secret, and how its row acts.
type detailField struct {
	label string
	value string
	// mask is shown in place of value while a secret is hidden; shown is
	// shown once it is revealed, when it differs from value.
	mask  string
	shown string
	// clip is the text copying takes, when it differs from value.
	clip string
	kind fieldKind
	// noCopy marks a field with nothing to copy, as a passkey's date: ↑↓
	// still chooses it, and Enter does nothing.
	noCopy bool
	mono   bool
	wrap   bool
	// extra is how many wrapped lines the value takes after the first.
	extra int
}

func (f detailField) copyValue() string {
	if f.clip != "" {
		return f.clip
	}
	return f.value
}

// detailFields are the fields of a cipher, in the order the main window's
// detail pane lays them out: the credentials of a login, the numbers of a
// card, the details of an identity, the keys of an SSH key, then custom
// fields and notes.
func detailFields(c vault.Cipher) []detailField {
	var fields []detailField
	add := func(f detailField) {
		if f.wrap {
			f.extra = wrapExtra(f.value)
		}
		fields = append(fields, f)
	}
	switch {
	case c.Login != nil:
		l := c.Login
		if l.Username != "" {
			add(detailField{label: "username", value: l.Username, kind: fieldPlain})
		}
		if l.Password != "" {
			add(detailField{label: "password", value: l.Password, mask: maskText(l.Password), kind: fieldSecret, mono: true})
		}
		for _, p := range l.Passkeys {
			add(detailField{label: "passkey", value: "Created " + p.CreatedAt.Format("Jan 2, 2006"), kind: fieldInfo, noCopy: true})
		}
		if l.TOTP != "" {
			add(detailField{label: "otp", value: l.TOTP, kind: fieldOTP, mono: true})
		}
		for i, u := range l.URIs {
			label := ""
			if i == 0 {
				label = "website"
			}
			add(detailField{label: label, value: u.URI, kind: fieldOpen})
		}
	case c.Card != nil:
		k := c.Card
		if k.CardholderName != "" {
			add(detailField{label: "cardholder", value: k.CardholderName, kind: fieldPlain})
		}
		if k.Number != "" {
			add(detailField{label: "number", value: k.Number, shown: groupDigits(k.Number, 4), mask: maskNumber(k.Number), kind: fieldSecret, mono: true})
		}
		if k.ExpMonth != "" || k.ExpYear != "" {
			add(detailField{label: "expiry date", value: strings.TrimPrefix(k.ExpMonth+"/"+k.ExpYear, "/"), kind: fieldInfo, mono: true})
		}
		if k.Code != "" {
			add(detailField{label: "verification number", value: k.Code, mask: maskText(k.Code), kind: fieldSecret, mono: true})
		}
	case c.Identity != nil:
		v := c.Identity
		addID := func(label, text string, secret bool) {
			if text == "" {
				return
			}
			f := detailField{label: label, value: text, kind: fieldPlain}
			if secret {
				f.kind, f.mono, f.mask = fieldSecret, true, maskText(text)
			}
			add(f)
		}
		addID("name", joinNames(v.Title, v.FirstName, v.MiddleName, v.LastName), false)
		addID("username", v.Username, false)
		addID("company", v.Company, false)
		addID("ssn", v.SSN, true)
		addID("passport number", v.PassportNumber, true)
		addID("license number", v.LicenseNumber, true)
		addID("email", v.Email, false)
		addID("phone", v.Phone, false)
		if address := joinLines(
			v.Address1, v.Address2, v.Address3,
			joinComma(v.City, v.State, v.PostalCode),
			v.Country,
		); address != "" {
			add(detailField{label: "address", value: address, kind: fieldPlain, wrap: true})
		}
	case c.SSHKey != nil:
		k := c.SSHKey
		if k.PrivateKey != "" {
			add(detailField{label: "private key", value: "-----BEGIN OPENSSH PRIVATE KEY-----", clip: k.PrivateKey, mask: maskText("1234567890123456"), kind: fieldSecret, mono: true})
		}
		if k.PublicKey != "" {
			add(detailField{label: "public key", value: k.PublicKey, kind: fieldPlain, mono: true, wrap: true})
		}
		if k.KeyFingerprint != "" {
			add(detailField{label: "fingerprint", value: k.KeyFingerprint, kind: fieldPlain, mono: true})
		}
	}
	for _, f := range c.Fields {
		df := detailField{label: strings.ToLower(f.Name), value: f.Value, kind: fieldPlain}
		if f.Type == vault.FieldHidden {
			df.kind, df.mono, df.mask = fieldSecret, true, maskText(f.Value)
		}
		add(df)
	}
	if c.Notes != "" {
		add(detailField{label: "notes", value: c.Notes, kind: fieldPlain, wrap: true})
	}
	return fields
}

// DetailHeightFor is the detail page's height for c: its header and footer,
// the card's rows, and the extra lines a wrapped value takes, within the
// same bounds as the list.
func DetailHeightFor(c vault.Cipher) int {
	fields := detailFields(c)
	if len(fields) == 0 {
		return detailClamp(detailHeaderH + detailFooterH + detailPadY + 30)
	}
	h := detailHeaderH + detailFooterH + detailPadY + detailCardBorder
	for _, f := range fields {
		h += detailRowH + f.extra*detailLineH
	}
	return detailClamp(h)
}

func detailClamp(h int) int {
	return max(minHeight, min(h, detailMaxHeight))
}

// wrapExtra is how many lines past the first a wrapped value takes, at
// about 56 characters a line.
func wrapExtra(text string) int {
	const perLine = 56
	lines := 0
	for _, ln := range strings.Split(text, "\n") {
		n := utf8.RuneCountInString(ln)
		lines += max(1, (n+perLine-1)/perLine)
	}
	return max(0, lines-1)
}

// primaryField is the field a cipher's Enter copies and its footer names:
// the login's password, the card's number, the identity's name, the SSH
// key's public key, the note's text.
func primaryField(c vault.Cipher) (label, text string) {
	switch {
	case c.Login != nil:
		if c.Login.Password != "" {
			return "password", c.Login.Password
		}
		if c.Login.Username != "" {
			return "username", c.Login.Username
		}
		if len(c.Login.URIs) > 0 && c.Login.URIs[0].URI != "" {
			return "website", c.Login.URIs[0].URI
		}
	case c.Card != nil:
		if c.Card.Number != "" {
			return "number", c.Card.Number
		}
		if c.Card.CardholderName != "" {
			return "cardholder", c.Card.CardholderName
		}
		if c.Card.Code != "" {
			return "verification number", c.Card.Code
		}
	case c.Identity != nil:
		if name := joinNames(c.Identity.Title, c.Identity.FirstName, c.Identity.MiddleName, c.Identity.LastName); name != "" {
			return "name", name
		}
		if c.Identity.Email != "" {
			return "email", c.Identity.Email
		}
		if c.Identity.Phone != "" {
			return "phone", c.Identity.Phone
		}
	case c.SSHKey != nil:
		if c.SSHKey.PublicKey != "" {
			return "public key", c.SSHKey.PublicKey
		}
		if c.SSHKey.PrivateKey != "" {
			return "private key", c.SSHKey.PrivateKey
		}
		if c.SSHKey.KeyFingerprint != "" {
			return "fingerprint", c.SSHKey.KeyFingerprint
		}
	}
	if c.Notes != "" {
		return "notes", c.Notes
	}
	return "", ""
}

// detailCipher is the cipher the detail page shows: the one detailID
// names, or the zero cipher when it is gone, in the trash, or the vault
// is locked.
func (l *Launcher) detailCipher() vault.Cipher {
	id := l.detailID.Get()
	if id == "" {
		return vault.Cipher{}
	}
	if l.enabled != nil && !l.enabled() {
		return vault.Cipher{}
	}
	c := l.vault.Get().ByID(id)
	if c.ID == "" || c.Deleted() {
		return vault.Cipher{}
	}
	return c
}

func sameCipherValue(a, b vault.Cipher) bool { return reflect.DeepEqual(a, b) }

// watchDetail leaves the detail page when its cipher goes: deleted, moved
// to the trash, or the vault locked. The key pairs the page's ID with the
// cipher it resolves to, so an ID that finds no cipher sends the page back
// too.
func (l *Launcher) watchDetail() {
	ui.WatchFunc(func() string {
		return l.detailID.Get() + "\x00" + l.detail.Get().ID
	}, func(key, _ string) {
		id, cid, _ := strings.Cut(key, "\x00")
		if id != "" && cid == "" {
			l.resetDetail()
			l.Fit()
		}
	}, func(a, b string) bool { return a == b })
}

// enterDetail opens the chosen item's details.
func (l *Launcher) enterDetail() {
	results := l.results.Peek()
	i := slicesIndexCipher(results, l.chosen.Peek())
	if i < 0 {
		return
	}
	c := results[i]
	l.resetReveal()
	l.copied.Set("")
	// The primary field is chosen as the page opens, so Enter copies it at
	// once; set before the page shows so the first render has it chosen.
	l.fieldSel.Set(primaryIndex(c))
	l.detailID.Set(c.ID)
	if l.size != nil {
		l.size.Want(DetailHeightFor(c))
	}
}

func slicesIndexCipher(list []vault.Cipher, id string) int {
	for i := range list {
		if list[i].ID == id {
			return i
		}
	}
	return -1
}

// back closes the detail page and returns to the list, where it was.
func (l *Launcher) back() {
	if l.detailID.Peek() == "" {
		return
	}
	l.resetDetail()
	l.Fit()
}

// resetDetail goes back to the list page and forgets what the detail page
// held: the revealed secrets and the copy mark.
func (l *Launcher) resetDetail() {
	l.detailID.Set("")
	l.fieldSel.Set(-1)
	l.fieldEls = nil
	l.resetReveal()
	l.copied.Set("")
	if l.cancelCopy != nil {
		l.cancelCopy()
		l.cancelCopy = nil
	}
}

// reveal returns the signal that says whether the field with key shows,
// making it the first time it is shown.
func (l *Launcher) reveal(key string) *ui.Signal[bool] {
	sig, ok := l.revealed[key]
	if !ok {
		sig = ui.NewSignal(false)
		l.revealed[key] = sig
	}
	return sig
}

// resetReveal hides every revealed field.
func (l *Launcher) resetReveal() {
	for _, sig := range l.revealed {
		sig.Set(false)
	}
	l.revealed = map[string]*ui.Signal[bool]{}
}

func detailKey(id string, idx int) string { return id + ":" + strconv.Itoa(idx) }

// copyToClipboard copies text and marks the row key as copied for a
// moment: its button shows a check and the footer says so.
func (l *Launcher) copyToClipboard(text, key string) {
	ui.Current().WriteClipboard(text)
	if l.cancelCopy != nil {
		l.cancelCopy()
	}
	l.copied.Set(key)
	l.cancelCopy = ui.Current().After(copyFlash, func() {
		l.copied.Set("")
		l.cancelCopy = nil
	})
}

// primaryIndex is the index of the field the cipher's primary copy takes,
// which the detail page chooses as it opens; -1 when it has none.
func primaryIndex(c vault.Cipher) int {
	label, text := primaryField(c)
	if text == "" {
		return -1
	}
	for i, f := range detailFields(c) {
		if f.label == label && f.copyValue() == text {
			return i
		}
	}
	return -1
}

// fieldCopyText is the text a field's copy takes: a one-time code's
// current digits for otp, the field's value otherwise.
func fieldCopyText(f detailField) string {
	if f.kind == fieldOTP {
		return crypto.TOTPCode(f.value, time.Now())
	}
	return f.copyValue()
}

// copySelected copies the field ↑↓ chose: its text to the clipboard, its
// key flashing the check mark. With no field chosen it copies the primary
// field.
func (l *Launcher) copySelected() {
	c := l.detail.Peek()
	fields := detailFields(c)
	i := l.fieldSel.Peek()
	if i < 0 || i >= len(fields) {
		l.copyPrimary()
		return
	}
	if fields[i].noCopy {
		return
	}
	l.copyToClipboard(fieldCopyText(fields[i]), detailKey(c.ID, i))
}

// copyPrimary copies the cipher's primary field.
func (l *Launcher) copyPrimary() {
	c := l.detail.Peek()
	_, text := primaryField(c)
	if text == "" {
		return
	}
	key := "primary"
	if i := primaryIndex(c); i >= 0 {
		key = detailKey(c.ID, i)
	}
	l.copyToClipboard(text, key)
}

// moveField chooses the field by delta from the chosen one, wrapping around
// the ends as the list does, and scrolls it into view.
func (l *Launcher) moveField(by int) {
	n := len(detailFields(l.detail.Peek()))
	if n == 0 {
		return
	}
	i := l.fieldSel.Peek()
	if i < 0 {
		i = 0
		if by > 0 {
			i = -1
		}
	}
	i = ((i+by)%n + n) % n
	l.fieldSel.Set(i)
	// The footer names the field chosen now, not the one just copied.
	if l.copied.Peek() != "" {
		if l.cancelCopy != nil {
			l.cancelCopy()
			l.cancelCopy = nil
		}
		l.copied.Set("")
	}
	if i < len(l.fieldEls) && l.fieldEls[i].Valid() {
		l.fieldEls[i].ScrollIntoView(ui.ScrollIntoViewOptions{Align: 0, Animation: &ui.Smooth})
	}
}

// fieldLabelFor is the name the footer's copy note gives the field the
// page is on: the chosen field's label, else the cipher's primary one.
func (l *Launcher) fieldLabelFor() string {
	c := l.detail.Get()
	fields := detailFields(c)
	i := l.fieldSel.Get()
	if i >= 0 && i < len(fields) {
		f := fields[i]
		if f.noCopy {
			return ""
		}
		if f.kind == fieldOTP {
			return "one-time code"
		}
		if f.label != "" {
			return f.label
		}
		return "website"
	}
	label, _ := primaryField(c)
	return label
}

// detailPage is the item's page: the header, the fields in one card, and
// the footer. ← and esc go back, ↑↓ choose a field, Enter copies the one
// chosen.
func (l *Launcher) detailPage() {
	ui.Shortcut(0, ui.KeyLeft, l.back)
	ui.Shortcut(0, ui.KeyEscape, l.back)
	ui.Shortcut(0, ui.KeyUp, func() { l.moveField(-1) })
	ui.Shortcut(0, ui.KeyDown, func() { l.moveField(1) })
	ui.Shortcut(0, ui.KeyEnter, l.copySelected)

	c := l.detail.Peek()
	if c.ID == "" {
		return
	}
	l.detailHeader(c)
	ui.Divider()
	l.detailFieldsView(c)
	l.detailFooter()
}

// detailHeader is the back button, the type tile, the name and what the
// item is (its type and folder).
func (l *Launcher) detailHeader(c vault.Cipher) {
	fg := theme.TypeColor(c.Type)
	ui.Row().Style(detailBar).Children(func() {
		ui.Row().Style(backBtn).Tooltip("Back").Label("Back").Role(ui.RoleButton).
			OnClick(l.back).Children(func() {
			ui.Icon(chevronLeftIcon).Style(s.Width(16), s.Height(16))
		})
		ui.Box().Style(detailTile, s.Background(fg.Alpha(0.13))).Children(func() {
			ui.Icon(theme.TypeIcon(c.Type)).Style(s.Width(17), s.Height(17), s.TextColor(fg))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(c.Name).Style(detailTitle)
			ui.Text(vault.Describe(c, l.vault.Peek())).Style(detailSub)
		})
	})
}

// detailFieldsView is the fields in one card inside a scroll view, so a
// long item scrolls under the header.
func (l *Launcher) detailFieldsView(c vault.Cipher) {
	fields := detailFields(c)
	ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Grow(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(detailBodyPad).Children(func() {
				if len(fields) == 0 {
					ui.Text("No fields to show.").Style(detailEmpty)
					return
				}
				ui.Column().Style(detailCard).Children(func() {
					l.fieldEls = make([]ui.Element, len(fields))
					for i, f := range fields {
						l.fieldEls[i] = l.detailFieldRow(c, i, f)
					}
				})
			})
		})
	})
}

// detailFieldRow is one field: its label over its value, and its actions
// at the end of the row. The field ↑↓ chose is tinted with the accent.
func (l *Launcher) detailFieldRow(c vault.Cipher, idx int, f detailField) ui.Element {
	key := detailKey(c.ID, idx)
	revealed := l.reveal(key)
	var tick *ui.Signal[int]
	if f.kind == fieldOTP {
		tick = otpTicker()
	}
	return ui.Row().Style(s.Dynamic(func() s.Attr {
		sel := l.fieldSel.Get() == idx
		switch {
		case sel && idx == 0:
			return detailRowFirstSel
		case sel:
			return detailRowSel
		case idx == 0:
			return detailRowFirstBg
		}
		return detailRowBg
	})).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
			if f.label != "" {
				ui.Text(f.label).Style(detailLabel)
			}
			ui.Text(l.fieldText(f, revealed, tick)).Style(fieldTextStyle(f))
		})
		if f.kind != fieldInfo {
			ui.Row().Style(s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(func() {
				l.fieldActions(f, key, revealed)
			})
		}
	})
}

// fieldText is the value's text as it shows: the plain value, a secret
// masked or revealed, or the current one-time code.
func (l *Launcher) fieldText(f detailField, revealed *ui.Signal[bool], tick *ui.Signal[int]) func() string {
	switch f.kind {
	case fieldOTP:
		return func() string {
			tick.Get()
			return crypto.TOTPCode(f.value, time.Now())
		}
	case fieldSecret:
		return func() string {
			if revealed.Get() {
				if f.shown != "" {
					return f.shown
				}
				return f.value
			}
			if f.mask != "" {
				return f.mask
			}
			return maskText(f.value)
		}
	}
	return func() string { return f.value }
}

func fieldTextStyle(f detailField) s.Attr {
	switch {
	case f.wrap && f.mono:
		return detailWrapMono
	case f.wrap:
		return detailWrap
	case f.mono:
		return detailMono
	}
	return detailValue
}

// fieldActions adds the buttons at the row's end: show/hide and copy for a
// secret, open and copy for a website, copy for the rest.
func (l *Launcher) fieldActions(f detailField, key string, revealed *ui.Signal[bool]) {
	name := f.label
	if name == "" {
		name = "website"
	}
	switch f.kind {
	case fieldSecret:
		l.eyeAction(name, revealed)
		l.copyAction(func() string { return f.copyValue() }, key, "Copy "+name)
	case fieldOpen:
		l.openAction(f.value)
		l.copyAction(func() string { return f.value }, key, "Copy "+name)
	case fieldOTP:
		l.copyAction(func() string { return crypto.TOTPCode(f.value, time.Now()) }, key, "Copy one-time code")
	case fieldPlain:
		l.copyAction(func() string { return f.copyValue() }, key, "Copy "+name)
	}
}

func (l *Launcher) eyeAction(name string, revealed *ui.Signal[bool]) {
	label := func() string {
		if revealed.Get() {
			return "Hide " + name
		}
		return "Show " + name
	}
	ui.Row().Style(detailBtn).Tooltip(label).Label(label).Role(ui.RoleButton).
		OnClick(func() { revealed.Update(func(v bool) bool { return !v }) }).Children(func() {
		ui.Icon(func() *ui.SVG {
			if revealed.Get() {
				return eyeOffIcon
			}
			return eyeIcon
		}).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
	})
}

func (l *Launcher) copyAction(text func() string, key, label string) {
	ui.Row().Style(detailBtn).Tooltip(label).Label(label).Role(ui.RoleButton).
		OnClick(func() { l.copyToClipboard(text(), key) }).Children(func() {
		ui.Icon(func() *ui.SVG {
			if l.copied.Get() == key {
				return checkIcon
			}
			return copyIcon
		}).Style(s.Width(15), s.Height(15), s.TextColor(func() s.Color {
			if l.copied.Get() == key {
				return s.Palette.Success
			}
			return s.Palette.TextMuted
		}))
	})
}

func (l *Launcher) openAction(uri string) {
	ui.Row().Style(detailBtn).Tooltip("Open website").Label("Open website").Role(ui.RoleButton).
		OnClick(func() { _ = mygo.Shell.OpenExternal(uri) }).Children(func() {
		ui.Icon(openIcon).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.TextMuted))
	})
}

// detailFooter says the keys the detail page takes — ↑↓ choose a field,
// Enter copies the one chosen — or that a field was copied a moment ago.
func (l *Launcher) detailFooter() {
	ui.Row().Style(footer).Children(func() {
		ui.Text("← Back").Style(hint, s.Grow(1))
		ui.Text("↑↓ Choose field").Style(hint)
		ui.Text(func() string {
			if l.copied.Get() != "" {
				return "✓ Copied"
			}
			if label := l.fieldLabelFor(); label != "" {
				return "↵ Copy " + label
			}
			return ""
		}).Style(hint, s.TextColor(func() s.Color {
			if l.copied.Get() != "" {
				return s.Palette.Success
			}
			return s.Palette.TextMuted
		}))
	})
}

// otpTicker is the signal of seconds left in the current code's period:
// the code row reads it, so its digits turn over each period.
func otpTicker() *ui.Signal[int] {
	tick := ui.NewSignal(secondsLeft())
	keep := ui.NewSignal(true)
	ui.OnCleanup(func() { keep.Set(false) })
	var step func()
	step = func() {
		if !keep.Peek() {
			return
		}
		if n := secondsLeft(); n != tick.Peek() {
			tick.Set(n)
		}
		ui.Current().After(time.Until(nextSecond()), step)
	}
	step()
	return tick
}

func nextSecond() time.Time {
	return time.Now().Truncate(time.Second).Add(time.Second)
}

func secondsLeft() int {
	left := otpPeriod - time.Now().Second()%otpPeriod
	if left == 0 {
		return otpPeriod
	}
	return left
}

const otpPeriod = 30

// maskText is a secret as dots, one per rune.
func maskText(s string) string { return strings.Repeat("•", utf8.RuneCountInString(s)) }

// maskNumber is a card number with its last four digits.
func maskNumber(n string) string {
	if len(n) <= 4 {
		return maskText(n)
	}
	return "•••• •••• •••• " + n[len(n)-4:]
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
