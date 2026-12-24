package app

import (
	"strings"
	"time"
	"unicode/utf8"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"
	"vanguard/locales"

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
	label  func() string
	do     func()
	danger bool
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

func (a *app) revealMenuAction(c vault.Cipher, shown *ui.Signal[bool], showLabel, hideLabel string) rowMenuAction {
	return rowMenuAction{
		label: func() string {
			if shown.Peek() {
				return hideLabel
			}
			return showLabel
		},
		do: func() {
			if shown.Peek() {
				shown.Set(false)
				return
			}
			a.withReprompt(c, func() {
				shown.Set(true)
			})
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
	case c.BankAccount != nil:
		return a.bankAccountRows(c)
	case c.DriversLicense != nil:
		return a.driversLicenseRows(c)
	case c.Passport != nil:
		return a.passportRows(c)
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
		label: locales.FieldNotes(),
		value: func(a *app) {
			ui.Text(notes).Style(fieldWrap, s.Wrap(true))
		},
		primary: &rowAction{
			cue: locales.DetailCopyCue(), label: locales.DetailCopyNotes(),
			do: func() { a.copySecretText(notes) },
		},
	}}
}

// hiddenSecretRow builds a non-copyable, non-revealable detail row for a
// secret field hidden by organization policy (viewPassword == false).
func hiddenSecretRow(label, maskText string) detailRow {
	return detailRow{
		label: label,
		value: func(a *app) {
			ui.Text(maskText).Style(fieldMono, s.TextColor(cTextMuted))
		},
		adorn: func(a *app) {
			ui.Row().Style(
				s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4),
				s.Padding(2, 8), s.Radius(99), s.Background(cInputBg),
				s.BorderWidth(0.5), s.BorderColor(cCardBorder),
			).Children(func() {
				ui.Icon(lockSVG).Style(s.Width(10), s.Height(10), s.TextColor(cTextMuted), s.NoShrink(true))
				ui.Text(locales.DetailHiddenByOrg()).Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.TextColor(cTextMuted))
			})
		},
	}
}

// loginRows are a login's credentials: its username, its password, its
// verification code, and its passkeys.
func (a *app) loginRows(c vault.Cipher) []detailRow {
	l := c.Login
	var rows []detailRow

	if l.Username != "" {
		username := l.Username
		rows = append(rows, detailRow{
			label: locales.FieldUsername(),
			value: func(a *app) { ui.Text(username).Style(fieldValueSm) },
			primary: &rowAction{
				cue: locales.DetailCopyCue(), label: locales.DetailCopyUsername(),
				do: func() { a.copyText(username) },
			},
		})
	}

	if l.Password != "" {
		if !c.CanViewPassword() {
			rows = append(rows, hiddenSecretRow(locales.FieldPassword(), "••••••••••••"))
		} else {
			password := l.Password
			shown := a.reveal("password:" + c.ID)
			score := passwordScore(password)
			label := passwordScoreLabel(score)
			dotColor, bgColor, fgColor := strengthBadgeColors(score)
			rows = append(rows, detailRow{
				label: locales.FieldPassword(),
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
					cue: locales.DetailCopyCue(), label: locales.DetailCopyPassword(),
					do: func() { a.withReprompt(c, func() { a.copySecretText(password) }) },
				},
				more: []rowMenuAction{
					a.revealMenuAction(c, shown, locales.AuthShowPassword(), locales.AuthHidePassword()),
				},
			})
		}
	}

	if l.TOTP != "" {
		if !c.CanViewPassword() {
			rows = append(rows, hiddenSecretRow(locales.FieldOneTimeCode(), "••• •••"))
		} else {
			// One tick drives both the code and its dial, following the secret's
			// configured period (30s by default, or custom via otpauth://).
			period := crypto.TOTPPeriod(l.TOTP)
			otpTick := otpTicker(period)
			totpSecret := l.TOTP
			rows = append(rows, detailRow{
				label: locales.FieldOneTimeCode(),
				value: func(a *app) {
					ui.Text(func() string {
						otpTick.Get()
						return oneTimeCode(totpSecret)
					}).Style(fieldOTP)
				},
				adorn: func(a *app) { otpDial(otpTick, period) },
				primary: &rowAction{
					cue: locales.DetailCopyCue(), label: locales.DetailCopyOneTimeCode(),
					do: func() {
						a.withReprompt(c, func() {
							a.copySecretText(crypto.TOTPRawCode(totpSecret, time.Now()))
						})
					},
				},
			})
		}
	}

	for _, p := range l.Passkeys {
		pk := p
		var more []rowMenuAction
		if canManagePasskeys(c) && pk.CredentialID != "" {
			more = append(more,
				staticMenuAction(locales.PasskeyRename(), func() { a.openEditPasskey(c, pk.CredentialID) }),
				rowMenuAction{
					label:  locales.PasskeyDelete,
					do:     func() { a.deletePasskey(c, pk.CredentialID) },
					danger: true,
				},
			)
		}
		site := pk.RpName
		if site == "" {
			site = pk.RpID
		}
		if site == "" {
			site = locales.FieldPasskey()
		}
		rows = append(rows, detailRow{
			label:       locales.FieldPasskey(),
			moreSubject: site,
			value: func(a *app) {
				ui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
					ui.Icon(passkeySVG).Style(s.Width(14), s.Height(14), s.TextColor(cTextMuted), s.NoShrink(true))
					ui.Text(site).Style(fieldValueSm)
					if pk.UserName != "" {
						ui.Text("· "+pk.UserName).Style(fieldValueSm, s.TextColor(cTextSecondary))
					}
					ui.Text(locales.DetailCreated(stamp(pk.CreatedAt))).Style(fieldValueSm, s.TextColor(cTextSecondary))
				})
			},
			more: more,
		})
	}
	if canManagePasskeys(c) {
		rows = append(rows, detailRow{
			label: locales.DetailPasskeys(),
			value: func(a *app) {
				ui.Row().Style(heroButton, s.NoShrink(true)).Role(ui.RoleButton).Label(locales.PasskeyAdd()).Focusable().
					OnClick(func() { a.openNewPasskey(c) }).Children(func() {
					ui.Icon(plusSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted), s.NoShrink(true))
					ui.Text(locales.PasskeyAdd()).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextPrimary))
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
	rows := make([]detailRow, 0, len(c.Login.URIs))
	for i, u := range c.Login.URIs {
		label := ""
		if i == 0 {
			label = locales.FieldWebsites()
		}
		match := uriMatchLabel(u.Match)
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
				cue: locales.DetailOpenCue(), label: locales.DetailOpenWebsite(),
				do: func() { openURL(u.URI) },
			},
			more: []rowMenuAction{
				staticMenuAction(locales.DetailCopyWebsite(), func() { a.copyText(u.URI) }),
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
			label: locales.FieldCardholder(),
			value: func(a *app) { ui.Text(name).Style(fieldValueSm) },
			primary: &rowAction{
				cue: locales.DetailCopyCue(), label: locales.DetailCopyCardholder(),
				do: func() { a.copyText(name) },
			},
		})
	}

	brand := k.Brand
	if brand == "" {
		brand = vault.DetectCardBrand(k.Number)
	}
	if brand != "" {
		rows = append(rows, detailRow{
			label: locales.FieldCardBrand(),
			value: func(a *app) { ui.Text(brand).Style(fieldValueSm) },
			primary: &rowAction{
				cue: locales.DetailCopyCue(), label: locales.DetailCopyCardBrand(),
				do: func() { a.copyText(brand) },
			},
		})
	}

	if k.Number != "" {
		if !c.CanViewPassword() {
			rows = append(rows, hiddenSecretRow(locales.FieldCardNumber(), "•••• •••• •••• ••••"))
		} else {
			number := k.Number
			shown := a.reveal("number:" + c.ID)
			rows = append(rows, detailRow{
				label: locales.FieldCardNumber(),
				value: func(a *app) {
					ui.Text(func() string {
						if shown.Get() {
							return groupDigits(number, 4)
						}
						if len(number) <= 4 {
							return masked(number)
						}
						return strings.Repeat("•", 4) + " " +
							strings.Repeat("•", 4) + " " +
							strings.Repeat("•", 4) + " " + number[len(number)-4:]
					}).Style(fieldMono)
				},
				primary: &rowAction{
					cue: locales.DetailCopyCue(), label: locales.DetailCopyCardNumber(),
					do: func() { a.withReprompt(c, func() { a.copySecretText(number) }) },
				},
				more: []rowMenuAction{
					a.revealMenuAction(c, shown, locales.DetailShowNumber(), locales.DetailHideNumber()),
				},
			})
		}
	}

	if k.ExpMonth != "" || k.ExpYear != "" {
		expiry := strings.TrimPrefix(k.ExpMonth+"/"+k.ExpYear, "/")
		rows = append(rows, detailRow{
			label: locales.FieldExpiryDate(),
			value: func(a *app) { ui.Text(expiry).Style(fieldMono) },
			primary: &rowAction{
				cue: locales.DetailCopyCue(), label: locales.DetailCopyExpiry(),
				do: func() { a.copyText(expiry) },
			},
		})
	}

	if k.Code != "" {
		if !c.CanViewPassword() {
			rows = append(rows, hiddenSecretRow(locales.FieldVerificationNumber(), "•••"))
		} else {
			code := k.Code
			shown := a.reveal("code:" + c.ID)
			rows = append(rows, detailRow{
				label: locales.FieldVerificationNumber(),
				value: func(a *app) {
					ui.Text(func() string {
						if shown.Get() {
							return code
						}
						return masked(code)
					}).Style(fieldMono)
				},
				primary: &rowAction{
					cue: locales.DetailCopyCue(), label: locales.DetailCopySecurityCode(),
					do: func() { a.withReprompt(c, func() { a.copySecretText(code) }) },
				},
				more: []rowMenuAction{
					a.revealMenuAction(c, shown, locales.DetailShowSecurityCode(), locales.DetailHideSecurityCode()),
				},
			})
		}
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
		if secret && !c.CanViewPassword() {
			rows = append(rows, hiddenSecretRow(label, "••••••••"))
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
				cue: locales.DetailCopyCue(), label: locales.DetailCopyField(strings.ToLower(label)),
				do: func() {
					if secret {
						a.withReprompt(c, func() { a.copySecretText(value) })
					} else {
						a.copyText(value)
					}
				},
			},
		}
		if secret {
			row.more = []rowMenuAction{
				a.revealMenuAction(c, shown, locales.DetailShowValue(), locales.DetailHideValue()),
			}
		}
		rows = append(rows, row)
	}

	add(locales.FieldName(), joinNames(v.Title, v.FirstName, v.MiddleName, v.LastName), false, false)
	add(locales.FieldUsername(), v.Username, false, false)
	add(locales.FieldCompany(), v.Company, false, false)
	add(locales.FieldSSN(), v.SSN, true, true)
	add(locales.FieldPassportNumber(), v.PassportNumber, true, true)
	add(locales.FieldLicenseNumber(), v.LicenseNumber, true, true)
	add(locales.FieldEmail(), v.Email, false, false)
	add(locales.FieldPhone(), v.Phone, false, false)

	if address := joinLines(
		v.Address1, v.Address2, v.Address3,
		joinComma(v.City, v.State, v.PostalCode),
		v.Country,
	); address != "" {
		address := address
		rows = append(rows, detailRow{
			label: locales.FieldAddress(),
			value: func(a *app) { ui.Text(address).Style(fieldWrap, s.Wrap(true)) },
			primary: &rowAction{
				cue: locales.DetailCopyCue(), label: locales.DetailCopyAddress(),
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
		if !c.CanViewPassword() {
			rows = append(rows, hiddenSecretRow(locales.FieldPrivateKey(), "••••••••••••••••"))
		} else {
			private := k.PrivateKey
			shown := a.reveal("private:" + c.ID)
			rows = append(rows, detailRow{
				label: locales.FieldPrivateKey(),
				value: func(a *app) {
					ui.Text(func() string {
						if shown.Get() {
							return "-----BEGIN OPENSSH PRIVATE KEY-----"
						}
						return masked("1234567890123456")
					}).Style(fieldMono)
				},
				primary: &rowAction{
					cue: locales.DetailCopyCue(), label: locales.DetailCopyPrivateKey(),
					do: func() { a.withReprompt(c, func() { a.copySecretText(private) }) },
				},
				more: []rowMenuAction{
					a.revealMenuAction(c, shown, locales.DetailShowPrivateKey(), locales.DetailHidePrivateKey()),
				},
			})
		}
	}

	if k.PublicKey != "" {
		public := k.PublicKey
		rows = append(rows, detailRow{
			label: locales.FieldPublicKey(),
			value: func(a *app) {
				ui.Text(public).Style(
					s.FontSize(12), s.Font("SF Mono"),
					s.TextColor(cTextSecondary),
					s.Wrap(true), s.BreakAll(true),
				)
			},
			primary: &rowAction{
				cue: locales.DetailCopyCue(), label: locales.DetailCopyPublicKey(),
				do: func() { a.copyText(public) },
			},
		})
	}

	if k.KeyFingerprint != "" {
		fp := k.KeyFingerprint
		rows = append(rows, detailRow{
			label: locales.FieldFingerprint(),
			value: func(a *app) { ui.Text(fp).Style(fieldMono) },
			primary: &rowAction{
				cue: locales.DetailCopyCue(), label: locales.DetailCopyFingerprint(),
				do: func() { a.copyText(fp) },
			},
		})
	}
	return rows
}

// plainRow builds a non-secret field row: its value copies normally.
func (a *app) plainRow(label, value string, mono bool) detailRow {
	return detailRow{
		label: label,
		value: func(a *app) { ui.Text(value).Style(valueStyle(fieldValueSm, mono)) },
		primary: &rowAction{
			cue: locales.DetailCopyCue(), label: locales.DetailCopyField(strings.ToLower(label)),
			do: func() { a.copyText(value) },
		},
	}
}

// bankAccountRows are a bank account's fields in Bitwarden's order.
func (a *app) bankAccountRows(c vault.Cipher) []detailRow {
	b := c.BankAccount
	var rows []detailRow
	add := func(label, value string, secret, mono bool) {
		if value == "" {
			return
		}
		if !secret {
			rows = append(rows, a.plainRow(label, value, mono))
			return
		}
		if !c.CanViewPassword() {
			rows = append(rows, hiddenSecretRow(label, "••••••••••••"))
			return
		}
		shown := a.reveal("bank:" + c.ID + ":" + label)
		rows = append(rows, detailRow{
			label: label,
			value: func(a *app) {
				ui.Text(func() string {
					if shown.Get() {
						return value
					}
					return masked(value)
				}).Style(valueStyle(fieldValueSm, mono))
			},
			primary: &rowAction{
				cue: locales.DetailCopyCue(), label: locales.DetailCopyField(strings.ToLower(label)),
				do: func() { a.withReprompt(c, func() { a.copySecretText(value) }) },
			},
			more: []rowMenuAction{
				a.revealMenuAction(c, shown, locales.DetailShowValue(), locales.DetailHideValue()),
			},
		})
	}
	add(locales.FieldBankName(), b.BankName, false, false)
	add(locales.FieldNameOnAccount(), b.NameOnAccount, false, false)
	add(locales.FieldBankAccountType(), b.AccountType, false, false)
	add(locales.FieldAccountNumber(), b.AccountNumber, true, true)
	add(locales.FieldRoutingNumber(), b.RoutingNumber, false, true)
	add(locales.FieldBranchNumber(), b.BranchNumber, false, true)
	add(locales.FieldPIN(), b.PIN, true, true)
	add(locales.FieldSwiftCode(), b.SwiftCode, true, true)
	add(locales.FieldIBAN(), b.IBAN, true, true)
	add(locales.FieldBankContactPhone(), b.BankContactPhone, false, false)
	return rows
}

// driversLicenseRows are a driver's license's fields in Bitwarden's order.
func (a *app) driversLicenseRows(c vault.Cipher) []detailRow {
	d := c.DriversLicense
	var rows []detailRow
	add := func(label, value string, secret, mono bool) {
		if value == "" {
			return
		}
		if !secret {
			rows = append(rows, a.plainRow(label, value, mono))
			return
		}
		if !c.CanViewPassword() {
			rows = append(rows, hiddenSecretRow(label, "••••••••••••"))
			return
		}
		shown := a.reveal("license:" + c.ID + ":" + label)
		rows = append(rows, detailRow{
			label: label,
			value: func(a *app) {
				ui.Text(func() string {
					if shown.Get() {
						return value
					}
					return masked(value)
				}).Style(valueStyle(fieldValueSm, mono))
			},
			primary: &rowAction{
				cue: locales.DetailCopyCue(), label: locales.DetailCopyField(strings.ToLower(label)),
				do: func() { a.withReprompt(c, func() { a.copySecretText(value) }) },
			},
			more: []rowMenuAction{
				a.revealMenuAction(c, shown, locales.DetailShowValue(), locales.DetailHideValue()),
			},
		})
	}
	add(locales.FieldFirstName(), d.FirstName, false, false)
	add(locales.FieldMiddleName(), d.MiddleName, false, false)
	add(locales.FieldLastName(), d.LastName, false, false)
	add(locales.FieldLicenseNumber(), d.LicenseNumber, true, true)
	add(locales.FieldDateOfBirth(), d.DateOfBirth, false, false)
	add(locales.FieldIssuingCountry(), d.IssuingCountry, false, false)
	add(locales.FieldIssuingState(), d.IssuingState, false, false)
	add(locales.FieldIssuingAuthority(), d.IssuingAuthority, false, false)
	add(locales.FieldIssueDate(), d.IssueDate, false, false)
	add(locales.FieldExpirationDate(), d.ExpirationDate, false, false)
	add(locales.FieldLicenseClass(), d.LicenseClass, false, false)
	return rows
}

// passportRows are a passport's fields in Bitwarden's order.
func (a *app) passportRows(c vault.Cipher) []detailRow {
	p := c.Passport
	var rows []detailRow
	add := func(label, value string, secret, mono bool) {
		if value == "" {
			return
		}
		if !secret {
			rows = append(rows, a.plainRow(label, value, mono))
			return
		}
		if !c.CanViewPassword() {
			rows = append(rows, hiddenSecretRow(label, "••••••••••••"))
			return
		}
		shown := a.reveal("passport:" + c.ID + ":" + label)
		rows = append(rows, detailRow{
			label: label,
			value: func(a *app) {
				ui.Text(func() string {
					if shown.Get() {
						return value
					}
					return masked(value)
				}).Style(valueStyle(fieldValueSm, mono))
			},
			primary: &rowAction{
				cue: locales.DetailCopyCue(), label: locales.DetailCopyField(strings.ToLower(label)),
				do: func() { a.withReprompt(c, func() { a.copySecretText(value) }) },
			},
			more: []rowMenuAction{
				a.revealMenuAction(c, shown, locales.DetailShowValue(), locales.DetailHideValue()),
			},
		})
	}
	add(locales.FieldGivenName(), p.GivenName, false, false)
	add(locales.FieldSurname(), p.Surname, false, false)
	add(locales.FieldDateOfBirth(), p.DateOfBirth, false, false)
	add(locales.FieldSex(), p.Sex, false, false)
	add(locales.FieldBirthPlace(), p.BirthPlace, false, false)
	add(locales.FieldNationality(), p.Nationality, false, false)
	add(locales.FieldPassportNumber(), p.PassportNumber, true, true)
	add(locales.FieldPassportType(), p.PassportType, false, false)
	add(locales.FieldNationalIDNumber(), p.NationalIdentificationNumber, true, true)
	add(locales.FieldIssuingCountry(), p.IssuingCountry, false, false)
	add(locales.FieldIssuingAuthority(), p.IssuingAuthority, false, false)
	add(locales.FieldIssueDate(), p.IssueDate, false, false)
	add(locales.FieldExpirationDate(), p.ExpirationDate, false, false)
	return rows
}

// noteRows are a note's own field: its text, which is the whole of it.
func (a *app) noteRows(c vault.Cipher) []detailRow {
	if c.Notes == "" {
		return nil
	}
	notes := c.Notes
	return []detailRow{{
		label: locales.FieldNotes(),
		value: func(a *app) {
			ui.Text(notes).Style(s.FontSize(13.5), s.Font("SF Mono"), s.TextColor(cTextPrimary), s.Wrap(true), s.LineHeight(1.7))
		},
		primary: &rowAction{
			cue: locales.DetailCopyCue(), label: locales.DetailCopyNotes(),
			do: func() { a.copySecretText(notes) },
		},
	}}
}

// customRows are the cipher's custom fields, each as a row of its own: a
// hidden one shows as dots until it is revealed via its dropdown; a linked one
// shows the built-in field it links to.
func (a *app) customRows(c vault.Cipher) []detailRow {
	var rows []detailRow
	for _, f := range c.Fields {
		if f.Type == vault.FieldLinked {
			display := linkedFieldDisplay(f.LinkedID)
			rows = append(rows, detailRow{
				label: f.Name,
				value: func(a *app) {
					ui.Text(display).Style(fieldValueSm, s.TextColor(cTextSecondary))
				},
			})
			continue
		}
		if f.Type == vault.FieldHidden && !c.CanViewPassword() {
			rows = append(rows, hiddenSecretRow(f.Name, "••••••••"))
			continue
		}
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
				cue: locales.DetailCopyCue(), label: locales.DetailCopyField(f.Name),
				do: func() {
					if f.Type == vault.FieldHidden {
						a.withReprompt(c, func() { a.copySecretText(f.Value) })
					} else {
						a.copyText(f.Value)
					}
				},
			},
		}
		if f.Type == vault.FieldHidden {
			row.more = []rowMenuAction{
				a.revealMenuAction(c, shown, locales.DetailShowField(f.Name), locales.DetailHideField(f.Name)),
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// attachmentRows renders each cipher attachment as a clickable row whose
// primary hover cue downloads the file and whose menu also allows deletion.
func (a *app) attachmentRows(c vault.Cipher) []detailRow {
	if len(c.Attachments) == 0 {
		return nil
	}
	rows := make([]detailRow, 0, len(c.Attachments))
	for i, att := range c.Attachments {
		lbl := ""
		if i == 0 {
			lbl = locales.FieldAttachments()
		}
		sizeTxt := attachmentSizeLabel(att)
		row := detailRow{
			label:       lbl,
			moreSubject: att.FileName,
			value: func(a *app) {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7)).Children(func() {
					ui.Icon(paperclipSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextMuted), s.NoShrink(true))
					ui.Text(att.FileName).Style(fieldValueSm)
				})
			},
			primary: &rowAction{
				cue:   locales.DetailDownloadCue(),
				label: locales.DetailDownloadAttachment(att.FileName),
				do:    func() { a.downloadAttachment(c, att) },
			},
			more: func() []rowMenuAction {
				actions := []rowMenuAction{
					staticMenuAction(locales.DetailDownloadAttachment(att.FileName), func() {
						a.downloadAttachment(c, att)
					}),
				}
				if c.CanEdit() {
					actions = append(actions, rowMenuAction{
						label:  locales.DetailDeleteAttachment,
						do:     func() { a.confirmDeleteAttachment(c, att) },
						danger: true,
					})
				}
				return actions
			}(),
		}
		if sizeTxt != "" {
			row.adorn = func(a *app) {
				ui.Text(sizeTxt).Style(s.FontSize(11.5), s.Font("SF Mono"), s.TextColor(cTextMuted), s.NoShrink(true))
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
