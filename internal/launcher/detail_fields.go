package launcher

import (
	"strings"
	"unicode/utf8"

	"vanguard/internal/vault"
	"vanguard/locales"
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
