package launcher

import (
	"context"
	"log"
	"reflect"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"vanguard/internal/crypto"
	"vanguard/internal/kbd"
	"vanguard/internal/theme"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

// The icons the detail page draws, the same shapes the main window uses,
// each a stroke SVG in the current color.
var (
	eyeIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M2 12s3.5-7 10-7 10 7 10 7-3.5 7-10 7-10-7-10-7z"/><circle cx="12" cy="12" r="3"/></svg>`))

	eyeOffIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M10.6 5.2A10 10 0 0 1 12 5c6.5 0 10 7 10 7a17 17 0 0 1-2.6 3.6M6.7 6.7A17 17 0 0 0 2 12s3.5 7 10 7a10 10 0 0 0 4.3-.9"/><path d="M2 2l20 20"/></svg>`))

	openIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/><path d="M15 3h6v6M10 14 21 3"/></svg>`))

	chevronLeftIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m15 6-6 6 6 6"/></svg>`))
)

// The detail page's styles: the header over frameless field rows that share
// the list page's glass selection language, and subtle translucent actions at
// each row's end.
var (
	detailBar = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(12, 20, 10, 20))
	backBtn   = s.Of(
		s.Width(28), s.Height(28), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true),
		s.Radius(7), s.Background(glassBtnBg), s.BorderWidth(0.5), s.BorderColor(glassBtnBorder),
		s.TextColor(glassSecondary),
		s.Hover(s.Background(glassBtnHoverBg), s.TextColor(theme.TextPrimary)),
		glassColorAnim,
	)
	detailTitle   = s.Of(s.FontSize(17.5), s.FontWeight(s.Semibold), s.TextColor(theme.TextPrimary), s.SingleLine(true))
	detailSub     = s.Of(s.FontSize(11.5), s.TextColor(glassMuted), s.SingleLine(true))
	detailBodyPad = s.Of(s.Grow(0), s.Width(s.Fill), s.Padding(8, 10))
	detailRowBg   = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Padding(9, 12),
		s.Radius(9), s.Width(s.Fill), s.BorderWidth(1), s.BorderColor(s.Transparent),
		s.Hover(s.Background(glassHoverBg)),
		glassColorAnim,
	)
	// detailRowSel shares the list's translucent cobalt glass highlight;
	// detailRowCopied pulses a deeper cobalt glass tone when a field is copied.
	detailRowSel    = s.Of(detailRowBg, s.Background(glassSelBg), s.BorderColor(glassSelBorder), s.Hover(s.Background(glassSelBg)))
	detailRowCopied = s.Of(detailRowBg, s.Background(glassCopyBg), s.BorderColor(glassCopyBorder), s.Hover(s.Background(glassCopyBg)))
	detailLabel     = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(glassMuted), s.SingleLine(true))
	detailValue     = s.Of(s.FontSize(14.5), s.FontWeight(s.Medium), s.TextColor(theme.TextPrimary), s.SingleLine(true))
	detailMono      = s.Of(s.FontSize(14), s.Font("SF Mono"), s.LetterSpacing(0.6), s.TextColor(theme.TextPrimary), s.SingleLine(true))
	detailOTP       = s.Of(s.FontSize(17), s.Font("SF Mono"), s.FontWeight(s.Bold), s.LetterSpacing(1.2), s.TextColor(theme.Accent), s.SingleLine(true))
	detailURL       = s.Of(s.FontSize(13.5), s.Font("SF Mono"), s.FontWeight(s.Medium), s.TextColor(theme.Accent), s.SingleLine(true))
	detailWrap      = s.Of(s.FontSize(13.5), s.LineHeight(1.55), s.TextColor(glassSecondary), s.Wrap(true))
	detailWrapMono  = s.Of(s.FontSize(12), s.Font("SF Mono"), s.TextColor(glassSecondary), s.Wrap(true), s.BreakAll(true))
	detailBtn       = s.Of(
		s.Width(28), s.Height(28), s.Align(s.Center), s.Justify(s.Center), s.Radius(7), s.NoShrink(true),
		s.Background(glassBtnBg), s.BorderWidth(0.5), s.BorderColor(glassBtnBorder),
		s.TextColor(glassSecondary),
		s.Hover(s.Background(glassBtnHoverBg), s.TextColor(theme.TextPrimary)),
		glassColorAnim,
	)
	detailEmpty        = s.Of(s.Padding(12), s.FontSize(13), s.TextColor(glassMuted))
	detailSecurityWrap = s.Of(s.Width(s.Fill), s.Padding(6, 12, 0, 12))
	detailSecurityBar  = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Width(s.Fill), s.Padding(7, 12), s.Radius(9),
		s.BorderWidth(1), glassColorAnim,
	)
	detailSecurityText = s.Of(
		s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.TextPrimary),
		s.Grow(1), s.Basis(0), s.SingleLine(true),
	)
	detailSecurityAction = s.Of(
		s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(theme.Accent), s.NoShrink(true),
	)
)

// The heights of the detail page, in DIPs, as the list page's are measured:
// the header and footer, the room above and below the rows, one field row
// with its separator, and an extra line of a wrapped value.
const (
	detailHeaderH   = 61
	detailFooterH   = 37
	detailPadY      = 16 // the body's top and bottom padding
	detailRowH      = 52 // 9+9 padding, 1+1 border, label 13, gap 1, value 18, 1 separator
	detailLineH     = 22 // each wrapped line after the first
	detailMaxHeight = 560
	detailSecurityH = 40 // the compact safety strip above the fields
)

// copyFlash is how long the list footer shows its copy confirmation.
// detailCopyFlash is the brief row highlight flash on the detail page before
// the panel hides itself.
const (
	copyFlash               = 1200 * time.Millisecond
	detailCopyFlash         = 240 * time.Millisecond
	detailPermissionNoticeD = 900 * time.Millisecond
)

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
	// quick is the list's copy shortcut that copies this field, when one
	// does: the username, the password or the one-time code.
	quick quickKind
	// extra is how many wrapped lines the value takes after the first.
	extra int
}

func (f detailField) copyValue() string {
	if f.clip != "" {
		return f.clip
	}
	return f.value
}

// isSecret reports whether the field's value is confidential: a masked
// field (password, card number, security code, hidden custom field, SSN or
// passport number, private key) or a one-time code. A copy or paste of one
// carries the clipboard's concealed mark.
func (f detailField) isSecret() bool {
	return f.kind == fieldSecret || f.kind == fieldOTP
}

// pasteable reports whether Enter on this detail field pastes into the
// previously focused app instead of only copying (Username, Password, TOTP).
func (f detailField) pasteable() bool {
	if f.noCopy {
		return false
	}
	switch f.quick {
	case quickUsername, quickPassword, quickOTP:
		return true
	}
	return false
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
	hideSecrets := !c.CanViewPassword()
	hiddenField := func(label string) detailField {
		return detailField{label: label, value: locales.DetailHiddenByOrg(), kind: fieldInfo, noCopy: true}
	}
	switch {
	case c.Login != nil:
		l := c.Login
		if l.Username != "" {
			add(detailField{label: locales.QaFieldUsername(), value: l.Username, kind: fieldPlain, quick: quickUsername})
		}
		if l.Password != "" {
			if hideSecrets {
				add(hiddenField(locales.QaFieldPassword()))
			} else {
				add(detailField{label: locales.QaFieldPassword(), value: l.Password, mask: maskText(l.Password), kind: fieldSecret, mono: true, quick: quickPassword})
			}
		}
		for _, p := range l.Passkeys {
			created := locales.DetailCreated(formatDate(p.CreatedAt))
			value := created
			if site := p.RpID; site != "" {
				value = locales.PasskeySummary(site, created)
			}
			add(detailField{label: locales.QaFieldPasskey(), value: value, kind: fieldInfo, noCopy: true})
		}
		if l.TOTP != "" {
			if hideSecrets {
				add(hiddenField(locales.QaFieldOTP()))
			} else {
				add(detailField{label: locales.QaFieldOTP(), value: l.TOTP, kind: fieldOTP, mono: true, quick: quickOTP})
			}
		}
		for i, u := range l.URIs {
			label := ""
			if i == 0 {
				label = locales.QaFieldWebsite()
			}
			add(detailField{label: label, value: u.URI, kind: fieldOpen})
		}
	case c.Card != nil:
		k := c.Card
		if k.CardholderName != "" {
			add(detailField{label: locales.QaFieldCardholder(), value: k.CardholderName, kind: fieldPlain})
		}
		brand := k.Brand
		if brand == "" {
			brand = vault.DetectCardBrand(k.Number)
		}
		if brand != "" {
			add(detailField{label: locales.QaFieldBrand(), value: brand, kind: fieldPlain})
		}
		if k.Number != "" {
			if hideSecrets {
				add(hiddenField(locales.QaFieldNumber()))
			} else {
				add(detailField{label: locales.QaFieldNumber(), value: k.Number, shown: groupDigits(k.Number, 4), mask: maskNumber(k.Number), kind: fieldSecret, mono: true})
			}
		}
		if k.ExpMonth != "" || k.ExpYear != "" {
			add(detailField{label: locales.QaFieldExpiryDate(), value: strings.TrimPrefix(k.ExpMonth+"/"+k.ExpYear, "/"), kind: fieldInfo, mono: true})
		}
		if k.Code != "" {
			if hideSecrets {
				add(hiddenField(locales.QaFieldVerificationNumber()))
			} else {
				add(detailField{label: locales.QaFieldVerificationNumber(), value: k.Code, mask: maskText(k.Code), kind: fieldSecret, mono: true})
			}
		}
	case c.Identity != nil:
		v := c.Identity
		addID := func(label, text string, secret bool) {
			if text == "" {
				return
			}
			if secret && hideSecrets {
				add(hiddenField(label))
				return
			}
			f := detailField{label: label, value: text, kind: fieldPlain}
			if secret {
				f.kind, f.mono, f.mask = fieldSecret, true, maskText(text)
			}
			add(f)
		}
		addID(locales.QaFieldName(), joinNames(v.Title, v.FirstName, v.MiddleName, v.LastName), false)
		addID(locales.QaFieldUsername(), v.Username, false)
		addID(locales.QaFieldCompany(), v.Company, false)
		addID(locales.QaFieldSSN(), v.SSN, true)
		addID(locales.QaFieldPassportNumber(), v.PassportNumber, true)
		addID(locales.QaFieldLicenseNumber(), v.LicenseNumber, true)
		addID(locales.QaFieldEmail(), v.Email, false)
		addID(locales.QaFieldPhone(), v.Phone, false)
		if address := joinLines(
			v.Address1, v.Address2, v.Address3,
			joinComma(v.City, v.State, v.PostalCode),
			v.Country,
		); address != "" {
			add(detailField{label: locales.QaFieldAddress(), value: address, kind: fieldPlain, wrap: true})
		}
	case c.SSHKey != nil:
		k := c.SSHKey
		if k.PrivateKey != "" {
			if hideSecrets {
				add(hiddenField(locales.QaFieldPrivateKey()))
			} else {
				add(detailField{label: locales.QaFieldPrivateKey(), value: "-----BEGIN OPENSSH PRIVATE KEY-----", clip: k.PrivateKey, mask: maskText("1234567890123456"), kind: fieldSecret, mono: true})
			}
		}
		if k.PublicKey != "" {
			add(detailField{label: locales.QaFieldPublicKey(), value: k.PublicKey, kind: fieldPlain, mono: true, wrap: true})
		}
		if k.KeyFingerprint != "" {
			add(detailField{label: locales.QaFieldFingerprint(), value: k.KeyFingerprint, kind: fieldPlain, mono: true})
		}
	case c.BankAccount != nil:
		b := c.BankAccount
		addBank := func(label, text string, secret, mono bool) {
			if text == "" {
				return
			}
			lbl := strings.ToLower(label)
			if secret && hideSecrets {
				add(hiddenField(lbl))
				return
			}
			f := detailField{label: lbl, value: text, kind: fieldPlain, mono: mono}
			if secret {
				f.kind, f.mask = fieldSecret, maskText(text)
			}
			add(f)
		}
		addBank(locales.FieldBankName(), b.BankName, false, false)
		addBank(locales.FieldNameOnAccount(), b.NameOnAccount, false, false)
		addBank(locales.FieldBankAccountType(), b.AccountType, false, false)
		addBank(locales.FieldAccountNumber(), b.AccountNumber, true, true)
		addBank(locales.FieldRoutingNumber(), b.RoutingNumber, false, true)
		addBank(locales.FieldBranchNumber(), b.BranchNumber, false, true)
		addBank(locales.FieldPIN(), b.PIN, true, true)
		addBank(locales.FieldSwiftCode(), b.SwiftCode, true, true)
		addBank(locales.FieldIBAN(), b.IBAN, true, true)
		addBank(locales.FieldBankContactPhone(), b.BankContactPhone, false, false)
	case c.DriversLicense != nil:
		d := c.DriversLicense
		addDL := func(label, text string, secret, mono bool) {
			if text == "" {
				return
			}
			lbl := strings.ToLower(label)
			if secret && hideSecrets {
				add(hiddenField(lbl))
				return
			}
			f := detailField{label: lbl, value: text, kind: fieldPlain, mono: mono}
			if secret {
				f.kind, f.mask = fieldSecret, maskText(text)
			}
			add(f)
		}
		addDL(locales.FieldFirstName(), d.FirstName, false, false)
		addDL(locales.FieldMiddleName(), d.MiddleName, false, false)
		addDL(locales.FieldLastName(), d.LastName, false, false)
		addDL(locales.FieldLicenseNumber(), d.LicenseNumber, true, true)
		addDL(locales.FieldDateOfBirth(), d.DateOfBirth, false, false)
		addDL(locales.FieldIssuingCountry(), d.IssuingCountry, false, false)
		addDL(locales.FieldIssuingState(), d.IssuingState, false, false)
		addDL(locales.FieldIssuingAuthority(), d.IssuingAuthority, false, false)
		addDL(locales.FieldIssueDate(), d.IssueDate, false, false)
		addDL(locales.FieldExpirationDate(), d.ExpirationDate, false, false)
		addDL(locales.FieldLicenseClass(), d.LicenseClass, false, false)
	case c.Passport != nil:
		p := c.Passport
		addPP := func(label, text string, secret, mono bool) {
			if text == "" {
				return
			}
			lbl := strings.ToLower(label)
			if secret && hideSecrets {
				add(hiddenField(lbl))
				return
			}
			f := detailField{label: lbl, value: text, kind: fieldPlain, mono: mono}
			if secret {
				f.kind, f.mask = fieldSecret, maskText(text)
			}
			add(f)
		}
		addPP(locales.FieldGivenName(), p.GivenName, false, false)
		addPP(locales.FieldSurname(), p.Surname, false, false)
		addPP(locales.FieldDateOfBirth(), p.DateOfBirth, false, false)
		addPP(locales.FieldSex(), p.Sex, false, false)
		addPP(locales.FieldBirthPlace(), p.BirthPlace, false, false)
		addPP(locales.FieldNationality(), p.Nationality, false, false)
		addPP(locales.FieldPassportNumber(), p.PassportNumber, true, true)
		addPP(locales.FieldPassportType(), p.PassportType, false, false)
		addPP(locales.FieldNationalIDNumber(), p.NationalIdentificationNumber, true, true)
		addPP(locales.FieldIssuingCountry(), p.IssuingCountry, false, false)
		addPP(locales.FieldIssuingAuthority(), p.IssuingAuthority, false, false)
		addPP(locales.FieldIssueDate(), p.IssueDate, false, false)
		addPP(locales.FieldExpirationDate(), p.ExpirationDate, false, false)
	}
	for _, f := range c.Fields {
		if f.Type == vault.FieldLinked {
			val := locales.DetailLinkedUnknown(0)
			if f.LinkedID != nil {
				if lbl := vault.LinkedLabel(*f.LinkedID); lbl != "" {
					val = locales.DetailLinkedTo(lbl)
				} else {
					val = locales.DetailLinkedUnknown(*f.LinkedID)
				}
			}
			add(detailField{label: strings.ToLower(f.Name), value: val, kind: fieldInfo, noCopy: true})
			continue
		}
		if f.Type == vault.FieldHidden && hideSecrets {
			add(hiddenField(strings.ToLower(f.Name)))
			continue
		}
		df := detailField{label: strings.ToLower(f.Name), value: f.Value, kind: fieldPlain}
		if f.Type == vault.FieldHidden {
			df.kind, df.mono, df.mask = fieldSecret, true, maskText(f.Value)
		}
		add(df)
	}
	if c.Notes != "" {
		add(detailField{label: locales.QaFieldNotes(), value: c.Notes, kind: fieldPlain, wrap: true})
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
	h := detailHeaderH + detailFooterH + detailPadY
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
	for ln := range strings.SplitSeq(text, "\n") {
		n := utf8.RuneCountInString(ln)
		lines += max(1, (n+perLine-1)/perLine)
	}
	return max(0, lines-1)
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

// watchDetailSecurity asks for the detail page's height again when a finding
// appears or clears, since the safety strip adds or removes a row.
func (l *Launcher) watchDetailSecurity() {
	if l.SecurityRev == nil {
		return
	}
	ui.WatchFunc(func() int {
		return l.SecurityRev.Get()
	}, func(_, _ int) {
		if l.detailID.Peek() == "" || l.size == nil {
			return
		}
		if c := l.detail.Peek(); c.ID != "" {
			l.size.Want(l.detailHeightFor(c))
		}
	}, func(a, b int) bool { return a == b })
}

// enterDetail opens the chosen item's details, requesting the master password
// first when the item has Reprompt enabled.
func (l *Launcher) enterDetail() {
	results := l.results.Peek()
	i := slicesIndexCipher(results, l.chosen.Peek())
	if i < 0 {
		return
	}
	c := results[i]
	l.requireReprompt(c, func() {
		l.openDetailUnchecked(c)
	})
}

func (l *Launcher) openDetailUnchecked(c vault.Cipher) {
	l.resetReveal()
	l.copied.Set("")
	l.copiedNote.Set("")
	// The first field is chosen as the page opens, as the first row is
	// chosen on the list; set before the page shows so the first render
	// has it chosen.
	sel := 0
	if len(detailFields(c)) == 0 {
		sel = -1
	}
	l.fieldSel.Set(sel)
	l.detailID.Set(c.ID)
	if l.size != nil {
		l.size.Want(l.detailHeightFor(c))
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
	l.repromptUnlockedID = ""
	l.fieldSel.Set(-1)
	l.fieldEls = nil
	l.resetReveal()
	l.copied.Set("")
	l.copiedNote.Set("")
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
// moment: on the detail page the copied row flashes briefly and the panel
// then hides while preserving the detail view and search query; on the list
// page the footer shows the confirmation for copyFlash. concealed marks the
// clipboard content as confidential (a password, one-time code or other
// secret), so clipboard managers skip it.
func (l *Launcher) copyToClipboard(text, key string, concealed bool) {
	l.copyToClipboardWithNote(text, key, "", detailCopyFlash, concealed)
}

func (l *Launcher) copyToClipboardWithNote(text, key, note string, detailFlash time.Duration, concealed bool) {
	ctx := l.viewCtx
	if ctx == nil {
		ctx = ui.Current()
	}
	clipboardWrite(ctx, text, concealed)
	if l.OnCopy != nil {
		l.OnCopy(text)
	}
	if l.cancelCopy != nil {
		l.cancelCopy()
	}
	l.copiedNote.Set(note)
	l.copied.Set(key)
	if l.detailID.Peek() != "" {
		l.cancelCopy = ctx.After(detailFlash, func() {
			l.copied.Set("")
			l.copiedNote.Set("")
			l.cancelCopy = nil
			l.hide()
		})
		return
	}
	l.cancelCopy = ctx.After(copyFlash, func() {
		l.copied.Set("")
		l.copiedNote.Set("")
		l.cancelCopy = nil
	})
}

// fieldCopyText is the text a field's copy or paste takes: a one-time code's
// six raw digits (without spaces) for otp, the field's value otherwise.
func fieldCopyText(f detailField) string {
	if f.kind == fieldOTP {
		return crypto.TOTPRawCode(f.value, time.Now())
	}
	return f.copyValue()
}

// activateSelected runs on Enter on the detail page: for login Username,
// Password, and One-time code it pastes directly into the previous input field
// when auto-paste has a captured external target; otherwise it copies to the
// clipboard. A field with nothing to copy, as a passkey's date, does nothing.
func (l *Launcher) activateSelected() {
	c := l.detail.Peek()
	fields := detailFields(c)
	i := l.fieldSel.Peek()
	if i < 0 || i >= len(fields) || fields[i].noCopy {
		return
	}
	f := fields[i]
	text := fieldCopyText(f)
	key := detailKey(c.ID, i)
	if f.pasteable() && l.pasteReady.Peek() && l.Paster != nil {
		l.pasteField(f, text, key)
		return
	}
	l.copyToClipboard(text, key, f.isSecret())
}

// pasteField pastes text into the previously focused application, falling back
// cleanly to copying to the clipboard if Accessibility permission is missing
// or the target window is no longer available.
func (l *Launcher) pasteField(f detailField, text, key string) {
	st := l.Paster.Status()
	if !st.Supported || !l.Paster.HasTarget() {
		l.pasteReady.Set(false)
		l.copyToClipboard(text, key, f.isSecret())
		return
	}
	if st.NeedsPermission && !st.HasPermission {
		if !l.permissionPrompted {
			l.permissionPrompted = true
			l.Paster.RequestPermission()
		}
		l.copyToClipboardWithNote(text, key, locales.QaCopiedNeedAccessibility(), detailPermissionNoticeD, f.isSecret())
		return
	}

	// Usernames and websites are not secrets, so a pasted one is written
	// plainly; a password and a one-time code carry the concealed mark.
	concealed := f.isSecret()
	paster := l.Paster
	onCopy := l.OnCopy
	viewCtx := ui.Current()
	// Hide immediately so focus returns to the target input field without delay.
	l.hide()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := paster.Paste(ctx, text, concealed); err != nil {
			log.Printf("autopaste failed, falling back to clipboard: %v", err)
			switch {
			case mygo.App.IsReady():
				_ = mygo.Clipboard.Write(transfer.TextData(text), mygo.ClipboardOptions{Concealed: concealed})
				if onCopy != nil {
					onCopy(text)
				}
			case viewCtx != nil:
				// In a test (no window): write and note the copy on the UI
				// thread, as the window's own copy path does.
				viewCtx.Post(func() {
					viewCtx.WriteClipboard(text)
					if onCopy != nil {
						onCopy(text)
					}
				})
			case onCopy != nil:
				onCopy(text)
			}
		}
	}()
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
		l.copiedNote.Set("")
	}
	if i < len(l.fieldEls) && l.fieldEls[i].Valid() {
		l.fieldEls[i].ScrollIntoView(ui.ScrollIntoViewOptions{Align: 0, Animation: &ui.Smooth})
	}
}

// fieldActionFor returns the label and whether Enter pastes (rather than only
// copies) the field ↑↓ is on; empty label when the field has nothing to copy.
func (l *Launcher) fieldActionFor() (label string, paste bool) {
	c := l.detail.Get()
	fields := detailFields(c)
	i := l.fieldSel.Get()
	if i < 0 || i >= len(fields) {
		return "", false
	}
	f := fields[i]
	if f.noCopy {
		return "", false
	}
	paste = f.pasteable() && l.pasteReady.Get()
	if f.kind == fieldOTP {
		return locales.QaFieldOneTimeCode(), paste
	}
	if f.label != "" {
		return f.label, paste
	}
	return locales.QaFieldWebsite(), paste
}

// detailPage is the item's page: the header, the fields in one card, and
// the footer. ← and esc go back, ↑↓ choose a field, Enter copies the one
// chosen.
func (l *Launcher) detailPage() {
	ui.Shortcut(0, ui.KeyLeft, l.back)
	ui.Shortcut(0, ui.KeyEscape, l.back)
	ui.Shortcut(0, ui.KeyUp, func() { l.moveField(-1) })
	ui.Shortcut(0, ui.KeyDown, func() { l.moveField(1) })
	ui.Shortcut(0, ui.KeyEnter, l.activateSelected)

	c := l.detail.Peek()
	if c.ID == "" {
		return
	}
	ui.Column().Style(detailPageEnter).Children(func() {
		l.detailHeader(c)
		ui.Divider().Style(s.Background(glassDivider))
		l.detailSecurityStrip(c)
		l.detailFieldsView(c)
		l.detailFooter()
	})
}

// detailHeightFor is DetailHeightFor plus the safety strip when the item
// has a Watchtower finding.
func (l *Launcher) detailHeightFor(c vault.Cipher) int {
	h := DetailHeightFor(c)
	if l.ItemSecurity != nil {
		if text, _ := l.ItemSecurity(c.ID); text != "" {
			h += detailSecurityH
		}
	}
	return detailClamp(h)
}

func securityTone(tone string) (s.Color, s.Color) {
	switch tone {
	case "danger":
		return theme.DangerSoft, theme.Danger
	case "warning":
		return theme.WarningSoft, theme.Warning
	case "success":
		return theme.SuccessSoft, theme.Success
	default:
		return theme.InputBg, theme.TextMuted
	}
}

// detailSecurityStrip is the compact safety line above an item's fields:
// only items with a Watchtower finding show it, so an all-clear item stays
// quiet.
func (l *Launcher) detailSecurityStrip(c vault.Cipher) {
	if l.ItemSecurity == nil {
		return
	}
	ui.DynamicOn(func() string {
		if l.SecurityRev != nil {
			l.SecurityRev.Get()
		}
		text, tone := l.ItemSecurity(c.ID)
		return tone + "|" + text
	}, func(string) {
		text, tone := l.ItemSecurity(c.ID)
		if text == "" {
			return
		}
		bg, fg := securityTone(tone)
		ui.Row().Style(detailSecurityWrap).Children(func() {
			ui.Row().Style(
				detailSecurityBar,
				s.Background(bg), s.BorderColor(fg.Alpha(0.25)),
				s.Hover(s.Background(fg.Alpha(0.16))),
			).Role(ui.RoleButton).Label(locales.QaSecurityView()).Focusable().
				OnClick(func() {
					l.hide()
					if l.OpenSecurityItem != nil {
						l.OpenSecurityItem(c.ID)
					}
				}).Children(func() {
				ui.Icon(warnIcon).Style(s.Width(14), s.Height(14), s.TextColor(fg), s.NoShrink(true))
				ui.Text(text).Style(detailSecurityText)
				ui.Text(locales.QaSecurityView()).Style(detailSecurityAction)
			})
		})
	})
}

// detailHeader is the back button, the type/monogram tile, the name and what
// the item is (its type and folder).
func (l *Launcher) detailHeader(c vault.Cipher) {
	ui.Row().Style(detailBar).Children(func() {
		ui.Row().Style(backBtn).Tooltip(locales.QaBack()).Label(locales.QaBack()).Role(ui.RoleButton).
			OnClick(l.back).Children(func() {
			ui.Icon(chevronLeftIcon).Style(s.Width(15), s.Height(15))
		})
		theme.CipherTile(c, 34, 9, 17, 14, false)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(c.Name).Style(detailTitle)
			ui.Text(describeCipher(c, l.vault.Peek())).Style(detailSub)
		})
	})
}

// detailFieldsView lays out frameless field rows inside a scroll view, matching
// the list page's glass rhythm so a long item scrolls cleanly under the header.
func (l *Launcher) detailFieldsView(c vault.Cipher) {
	fields := detailFields(c)
	ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
		ui.Column().Style(s.Grow(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(detailBodyPad).Children(func() {
				if len(fields) == 0 {
					ui.Text(locales.QaNoFields()).Style(detailEmpty)
					return
				}
				l.fieldEls = make([]ui.Element, len(fields))
				for i, f := range fields {
					if i > 0 {
						idx := i
						ui.Box().Style(s.Height(1), s.Margin(0, 12), s.Dynamic(func() s.Attr {
							sel := l.fieldSel.Get()
							copied := l.copied.Get()
							if sel == idx || sel == idx-1 || copied == detailKey(c.ID, idx) || copied == detailKey(c.ID, idx-1) {
								return s.Background(s.Transparent)
							}
							return s.Background(glassSubDivider)
						}))
					}
					l.fieldEls[i] = l.detailFieldRow(c, i, f)
				}
			})
		})
	})
}

// detailFieldRow is one field: its label over its value, and its actions
// at the end of the row. The field ↑↓ chose is tinted with the accent, and
// a field just copied pulses a deeper accent tone before the panel hides.
func (l *Launcher) detailFieldRow(c vault.Cipher, idx int, f detailField) ui.Element {
	key := detailKey(c.ID, idx)
	revealed := l.reveal(key)
	var tick *ui.Signal[int]
	if f.kind == fieldOTP {
		tick = otpTicker(crypto.TOTPPeriod(f.value))
	}
	return ui.Row().Style(s.Dynamic(func() s.Attr {
		if l.copied.Get() == key {
			return detailRowCopied
		}
		if l.fieldSel.Get() == idx {
			return detailRowSel
		}
		return detailRowBg
	})).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
			if f.label != "" {
				ui.Text(f.label).Style(detailLabel)
			}
			ui.Text(l.fieldText(f, revealed, tick)).Style(fieldTextStyle(f))
		})
		// The keys that copy the field sit before its buttons: [⌘C] copies
		// the username while the list is not showing, as the button does
		// with the mouse.
		if q, ok := quickFor(f.quick); ok && !f.noCopy {
			ui.Row().Style(s.NoShrink(true), s.Opacity(0.85)).Children(func() {
				kbd.Combo(q.mods, q.key)
			})
		}
		if f.kind == fieldSecret || f.kind == fieldOpen {
			ui.Row().Style(s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(func() {
				l.fieldActions(f, revealed)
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
	case f.kind == fieldOTP:
		return detailOTP
	case f.kind == fieldOpen:
		return detailURL
	case f.wrap && f.mono:
		return detailWrapMono
	case f.wrap:
		return detailWrap
	case f.mono:
		return detailMono
	}
	return detailValue
}

// fieldActions adds the buttons at the row's end: show/hide for a secret,
// open for a website. Copying is Enter on the chosen field, or its shortcut.
func (l *Launcher) fieldActions(f detailField, revealed *ui.Signal[bool]) {
	name := f.label
	if name == "" {
		name = locales.QaFieldWebsite()
	}
	switch f.kind {
	case fieldSecret:
		l.eyeAction(name, revealed)
	case fieldOpen:
		l.openAction(f.value)
	}
}

func (l *Launcher) eyeAction(name string, revealed *ui.Signal[bool]) {
	label := func() string {
		if revealed.Get() {
			return locales.QaHideField(name)
		}
		return locales.QaShowField(name)
	}
	ui.Row().Style(detailBtn).Tooltip(label).Label(label).Role(ui.RoleButton).
		OnClick(func() { revealed.Update(func(v bool) bool { return !v }) }).Children(func() {
		ui.Icon(func() *ui.SVG {
			if revealed.Get() {
				return eyeOffIcon
			}
			return eyeIcon
		}).Style(s.Width(14), s.Height(14), s.TextColor(glassSecondary))
	})
}

func (l *Launcher) openAction(uri string) {
	ui.Row().Style(detailBtn).Tooltip(locales.QaOpenWebsite()).Label(locales.QaOpenWebsite()).Role(ui.RoleButton).
		OnClick(func() { _ = mygo.Shell.OpenExternal(uri) }).Children(func() {
		ui.Icon(openIcon).Style(s.Width(14), s.Height(14), s.TextColor(glassSecondary))
	})
}

// detailFooter says the keys the detail page takes — ← back to the list,
// ↑↓ choose a field, Enter copies the one chosen — or that a field was
// copied a moment ago.
func (l *Launcher) detailFooter() {
	ui.Row().Style(footer).Children(func() {
		kbd.HintKeys(locales.QaBack(), kbd.Binding{Key: ui.KeyLeft}, kbd.Binding{Key: ui.KeyEscape})
		kbd.HintKeys(locales.QaChooseField(), kbd.Binding{Key: ui.KeyUp}, kbd.Binding{Key: ui.KeyDown})
		ui.Text(func() string {
			if l.copied.Get() != "" {
				if note := l.copiedNote.Get(); note != "" {
					return note
				}
				return locales.QaCopied()
			}
			if label, paste := l.fieldActionFor(); label != "" {
				if paste {
					return locales.QaPasteField(label)
				}
				return locales.QaCopyField(label)
			}
			return ""
		}).Style(hint, s.Grow(1), s.TextAlign(s.End), s.TextColor(func() s.Color {
			if l.copied.Get() != "" {
				return theme.Success
			}
			return glassMuted
		}))
	})
}

// otpTicker is the signal of seconds left in the current code's period:
// the code row reads it, so its digits turn over each period.
func otpTicker(period int) *ui.Signal[int] {
	tick := ui.NewSignal(secondsLeft(period))
	keep := ui.NewSignal(true)
	ui.OnCleanup(func() { keep.Set(false) })
	var step func()
	step = func() {
		if !keep.Peek() {
			return
		}
		if n := secondsLeft(period); n != tick.Peek() {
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

func secondsLeft(period int) int {
	return crypto.TOTPSecondsLeft(period, time.Now())
}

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
