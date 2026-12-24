package app

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

// draft is the set of signals a cipher form edits. It starts from the
// cipher being edited (or a blank one of its type), and cipher() reads it
// back as the cipher to store.
type draft struct {
	orig vault.Cipher
	kind *ui.Signal[vault.CipherType] // the type being created, nil while editing

	name, folder, notes *ui.Signal[string]
	owner               *ui.Signal[string] // "" for personal, or OrganizationID
	collections         *ui.Set[string]
	hideSecrets         bool // true when editing an org item with viewPassword == false

	// Custom fields, attachments, and whether the item asks for the master
	// password again before it shows.
	fields      *ui.Signal[[]*editField]
	attachments *ui.Signal[[]*editAttachment]
	reprompt    *ui.Signal[bool]

	// login
	username, password, totp *ui.Signal[string]
	uris                     *ui.Signal[[]*editURI]
	// card
	cardholder, brand, number, expMonth, expYear, code *ui.Signal[string]
	// identity
	title, first, middle, last                *ui.Signal[string]
	company, email, phone, userName           *ui.Signal[string]
	address1, address2, address3, city, state *ui.Signal[string]
	postal, country, ssn, passport, lic       *ui.Signal[string]
	// ssh
	priv, pub, fp *ui.Signal[string]
	// bank account
	bankName, nameOnAccount, accountType, accountNumber *ui.Signal[string]
	routingNumber, branchNumber, bankPIN                *ui.Signal[string]
	swiftCode, iban, bankContactPhone                   *ui.Signal[string]
	// driver's license
	dlFirst, dlMiddle, dlLast, dlDOB, dlNumber           *ui.Signal[string]
	dlIssuingCountry, dlIssuingState, dlIssueDate        *ui.Signal[string]
	dlExpirationDate, dlIssuingAuthority, dlLicenseClass *ui.Signal[string]
	// passport
	ppSurname, ppGivenName, ppDOB, ppSex              *ui.Signal[string]
	ppBirthPlace, ppNationality, ppIssuingCountry     *ui.Signal[string]
	ppNumber, ppType, ppNationalID                    *ui.Signal[string]
	ppIssuingAuthority, ppIssueDate, ppExpirationDate *ui.Signal[string]
}

// editURI is one website row a login form edits: its URI string and its
// optional Bitwarden match detection mode ("" for Default/nil, "0".."5").
type editURI struct {
	uri   *ui.Signal[string]
	match *ui.Signal[string]
}

var uriMatchOptions = []string{"", "0", "1", "2", "3", "4", "5"}

func uriMatchOptionLabel(code string) string {
	if code == "" {
		return locales.UriMatchDefault()
	}
	n, err := strconv.Atoi(code)
	if err != nil {
		return locales.UriMatchDefault()
	}
	m := vault.URIMatch(n)
	return uriMatchLabel(&m)
}

func newEditURI(u vault.LoginURI) *editURI {
	m := ""
	if u.Match != nil {
		m = strconv.Itoa(int(*u.Match))
	}
	return &editURI{
		uri:   ui.NewSignal(u.URI),
		match: ui.NewSignal(m),
	}
}

func (eu *editURI) loginURI() (vault.LoginURI, bool) {
	raw := strings.TrimSpace(eu.uri.Peek())
	if raw == "" {
		return vault.LoginURI{}, false
	}
	out := vault.LoginURI{URI: raw}
	if code := eu.match.Peek(); code != "" {
		if n, err := strconv.Atoi(code); err == nil {
			m := vault.URIMatch(n)
			out.Match = &m
		}
	}
	return out, true
}

func sameEditURIs(a, b []*editURI) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// editField is one custom field a form edits: its name, its value and its
// type, each a signal the row binds to. A boolean's value is its flag; a linked
// field stores its Bitwarden LinkedIdType in linkedID.
type editField struct {
	name     *ui.Signal[string]
	value    *ui.Signal[string]
	kind     *ui.Signal[string] // "text", "hidden", "boolean", or "linked"
	flag     *ui.Signal[bool]
	linkedID *ui.Signal[string]
}

func fieldKindsFor(ct vault.CipherType, currentKind string) []string {
	if len(vault.LinkedOptionsFor(ct)) > 0 || currentKind == "linked" {
		return []string{"text", "hidden", "boolean", "linked"}
	}
	return []string{"text", "hidden", "boolean"}
}

func fieldKindLabel(kind string) string {
	switch kind {
	case "hidden":
		return locales.EditorFieldKindHidden()
	case "boolean":
		return locales.EditorFieldKindBoolean()
	case "linked":
		return locales.EditorFieldKindLinked()
	}
	return locales.EditorFieldKindText()
}

// newEditField makes a form row from a stored field.
func newEditField(f vault.Field, ct vault.CipherType) *editField {
	kind := "text"
	switch f.Type {
	case vault.FieldHidden:
		kind = "hidden"
	case vault.FieldBoolean:
		kind = "boolean"
	case vault.FieldLinked:
		kind = "linked"
	}
	lid := ""
	if f.LinkedID != nil {
		lid = strconv.Itoa(*f.LinkedID)
	} else if opts := vault.LinkedOptionsFor(ct); len(opts) > 0 {
		lid = strconv.Itoa(opts[0].ID)
	}
	return &editField{
		name:     ui.NewSignal(f.Name),
		value:    ui.NewSignal(f.Value),
		kind:     ui.NewSignal(kind),
		flag:     ui.NewSignal(strings.EqualFold(strings.TrimSpace(f.Value), "true")),
		linkedID: ui.NewSignal(lid),
	}
}

// field reads the row back as the field to store; a row with no name is
// no field at all.
func (ef *editField) field(ct vault.CipherType) (vault.Field, bool) {
	name := strings.TrimSpace(ef.name.Peek())
	if name == "" {
		return vault.Field{}, false
	}
	kind := ef.kind.Peek()
	f := vault.Field{Name: name, Value: ef.value.Peek(), Type: vault.FieldText}
	switch kind {
	case "hidden":
		f.Type = vault.FieldHidden
	case "boolean":
		f.Type = vault.FieldBoolean
		if ef.flag.Peek() {
			f.Value = "true"
		} else {
			f.Value = "false"
		}
	case "linked":
		f.Type = vault.FieldLinked
		f.Value = ""
		if n, err := strconv.Atoi(ef.linkedID.Peek()); err == nil {
			f.LinkedID = &n
		} else if opts := vault.LinkedOptionsFor(ct); len(opts) > 0 {
			n := opts[0].ID
			f.LinkedID = &n
		}
	}
	return f, true
}

// editAttachment is either an existing vault.Attachment (id != "") or a
// newly staged file waiting to be uploaded on Save (id == "", data != nil).
type editAttachment struct {
	id       string
	fileName string
	sizeName string
	orig     vault.Attachment
	data     []byte
}

func sameEditAttachments(a, b []*editAttachment) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// sameEditFields reports whether two field row lists are the same rows.
func sameEditFields(a, b []*editField) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// newDraft makes a form's draft from orig: every field holds orig's value,
// and its type is the type being created or the item's.
func newDraft(orig vault.Cipher) *draft {
	if orig.Type == 0 {
		orig.Type = vault.TypeLogin
	}
	hideSecrets := orig.ID != "" && !orig.CanViewPassword()
	d := &draft{
		orig:        orig,
		kind:        ui.NewSignal(orig.Type),
		name:        ui.NewSignal(orig.Name),
		folder:      ui.NewSignal(orig.FolderID),
		notes:       ui.NewSignal(orig.Notes),
		owner:       ui.NewSignal(orig.OrganizationID),
		collections: ui.NewSet(orig.CollectionIDs...),
		hideSecrets: hideSecrets,
		reprompt:    ui.NewSignal(orig.Reprompt != 0),
	}
	rows := make([]*editField, 0, len(orig.Fields))
	for _, f := range orig.Fields {
		if hideSecrets && f.Type == vault.FieldHidden {
			// Keep hidden custom field value redacted in the form.
			redacted := f
			redacted.Value = ""
			rows = append(rows, newEditField(redacted, orig.Type))
			continue
		}
		rows = append(rows, newEditField(f, orig.Type))
	}
	d.fields = ui.NewSignalFunc(rows, sameEditFields)
	attRows := make([]*editAttachment, 0, len(orig.Attachments))
	for _, att := range orig.Attachments {
		attRows = append(attRows, &editAttachment{
			id:       att.ID,
			fileName: att.FileName,
			sizeName: attachmentSizeLabel(att),
			orig:     att,
		})
	}
	d.attachments = ui.NewSignalFunc(attRows, sameEditAttachments)
	var l vault.Login
	if orig.Login != nil {
		l = *orig.Login
	}
	if hideSecrets {
		d.username, d.password, d.totp = ui.NewSignal(l.Username), ui.NewSignal(""), ui.NewSignal("")
	} else {
		d.username, d.password, d.totp = ui.NewSignal(l.Username), ui.NewSignal(l.Password), ui.NewSignal(l.TOTP)
	}
	uriRows := make([]*editURI, 0, len(l.URIs))
	for _, u := range l.URIs {
		uriRows = append(uriRows, newEditURI(u))
	}
	d.uris = ui.NewSignalFunc(uriRows, sameEditURIs)

	var k vault.Card
	if orig.Card != nil {
		k = *orig.Card
	}
	initBrand := k.Brand
	if initBrand == "" {
		initBrand = vault.DetectCardBrand(k.Number)
	}
	if hideSecrets {
		d.cardholder, d.brand, d.number = ui.NewSignal(k.CardholderName), ui.NewSignal(initBrand), ui.NewSignal("")
		d.expMonth, d.expYear, d.code = ui.NewSignal(k.ExpMonth), ui.NewSignal(k.ExpYear), ui.NewSignal("")
	} else {
		d.cardholder, d.brand, d.number = ui.NewSignal(k.CardholderName), ui.NewSignal(initBrand), ui.NewSignal(k.Number)
		d.expMonth, d.expYear, d.code = ui.NewSignal(k.ExpMonth), ui.NewSignal(k.ExpYear), ui.NewSignal(k.Code)
	}

	var i vault.Identity
	if orig.Identity != nil {
		i = *orig.Identity
	}
	d.title, d.first, d.middle, d.last = ui.NewSignal(i.Title), ui.NewSignal(i.FirstName), ui.NewSignal(i.MiddleName), ui.NewSignal(i.LastName)
	d.company, d.email, d.phone, d.userName = ui.NewSignal(i.Company), ui.NewSignal(i.Email), ui.NewSignal(i.Phone), ui.NewSignal(i.Username)
	d.address1, d.address2, d.address3 = ui.NewSignal(i.Address1), ui.NewSignal(i.Address2), ui.NewSignal(i.Address3)
	d.city, d.state = ui.NewSignal(i.City), ui.NewSignal(i.State)
	if hideSecrets {
		d.postal, d.country, d.ssn = ui.NewSignal(i.PostalCode), ui.NewSignal(i.Country), ui.NewSignal("")
		d.passport, d.lic = ui.NewSignal(""), ui.NewSignal("")
	} else {
		d.postal, d.country, d.ssn = ui.NewSignal(i.PostalCode), ui.NewSignal(i.Country), ui.NewSignal(i.SSN)
		d.passport, d.lic = ui.NewSignal(i.PassportNumber), ui.NewSignal(i.LicenseNumber)
	}

	var sk vault.SSHKey
	if orig.SSHKey != nil {
		sk = *orig.SSHKey
	}
	if hideSecrets {
		d.priv, d.pub, d.fp = ui.NewSignal(""), ui.NewSignal(sk.PublicKey), ui.NewSignal(sk.KeyFingerprint)
	} else {
		d.priv, d.pub, d.fp = ui.NewSignal(sk.PrivateKey), ui.NewSignal(sk.PublicKey), ui.NewSignal(sk.KeyFingerprint)
	}

	var b vault.BankAccount
	if orig.BankAccount != nil {
		b = *orig.BankAccount
	}
	d.bankName = ui.NewSignal(b.BankName)
	d.nameOnAccount = ui.NewSignal(b.NameOnAccount)
	d.accountType = ui.NewSignal(b.AccountType)
	d.routingNumber = ui.NewSignal(b.RoutingNumber)
	d.branchNumber = ui.NewSignal(b.BranchNumber)
	d.bankContactPhone = ui.NewSignal(b.BankContactPhone)
	if hideSecrets {
		d.accountNumber = ui.NewSignal("")
		d.bankPIN = ui.NewSignal("")
		d.swiftCode = ui.NewSignal("")
		d.iban = ui.NewSignal("")
	} else {
		d.accountNumber = ui.NewSignal(b.AccountNumber)
		d.bankPIN = ui.NewSignal(b.PIN)
		d.swiftCode = ui.NewSignal(b.SwiftCode)
		d.iban = ui.NewSignal(b.IBAN)
	}

	var dl vault.DriversLicense
	if orig.DriversLicense != nil {
		dl = *orig.DriversLicense
	}
	d.dlFirst = ui.NewSignal(dl.FirstName)
	d.dlMiddle = ui.NewSignal(dl.MiddleName)
	d.dlLast = ui.NewSignal(dl.LastName)
	d.dlDOB = ui.NewSignal(dl.DateOfBirth)
	d.dlIssuingCountry = ui.NewSignal(dl.IssuingCountry)
	d.dlIssuingState = ui.NewSignal(dl.IssuingState)
	d.dlIssueDate = ui.NewSignal(dl.IssueDate)
	d.dlExpirationDate = ui.NewSignal(dl.ExpirationDate)
	d.dlIssuingAuthority = ui.NewSignal(dl.IssuingAuthority)
	d.dlLicenseClass = ui.NewSignal(dl.LicenseClass)
	if hideSecrets {
		d.dlNumber = ui.NewSignal("")
	} else {
		d.dlNumber = ui.NewSignal(dl.LicenseNumber)
	}

	var pp vault.Passport
	if orig.Passport != nil {
		pp = *orig.Passport
	}
	d.ppSurname = ui.NewSignal(pp.Surname)
	d.ppGivenName = ui.NewSignal(pp.GivenName)
	d.ppDOB = ui.NewSignal(pp.DateOfBirth)
	d.ppSex = ui.NewSignal(pp.Sex)
	d.ppBirthPlace = ui.NewSignal(pp.BirthPlace)
	d.ppNationality = ui.NewSignal(pp.Nationality)
	d.ppIssuingCountry = ui.NewSignal(pp.IssuingCountry)
	d.ppType = ui.NewSignal(pp.PassportType)
	d.ppIssuingAuthority = ui.NewSignal(pp.IssuingAuthority)
	d.ppIssueDate = ui.NewSignal(pp.IssueDate)
	d.ppExpirationDate = ui.NewSignal(pp.ExpirationDate)
	if hideSecrets {
		d.ppNumber = ui.NewSignal("")
		d.ppNationalID = ui.NewSignal("")
	} else {
		d.ppNumber = ui.NewSignal(pp.PassportNumber)
		d.ppNationalID = ui.NewSignal(pp.NationalIdentificationNumber)
	}
	return d
}

// cipher reads the form back as the cipher to store: its fields from the
// signals, everything the form does not show (a passkey, a URI's match,
// an unshown field) from orig.
func (d *draft) cipher(name string) vault.Cipher {
	c := d.orig
	c.Name = name
	c.FolderID = d.folder.Peek()
	c.Notes = d.notes.Peek()
	if d.orig.ID == "" {
		c.OrganizationID = d.owner.Peek()
		if c.OrganizationID != "" {
			cids := d.collections.PeekKeys()
			slices.Sort(cids)
			c.CollectionIDs = cids
		} else {
			c.CollectionIDs = nil
		}
	}
	if d.kind != nil {
		c.Type = d.kind.Peek()
	}
	if d.reprompt.Peek() {
		c.Reprompt = 1
	} else {
		c.Reprompt = 0
	}
	origHiddenVals := map[string]string{}
	if d.hideSecrets {
		for _, f := range d.orig.Fields {
			if f.Type == vault.FieldHidden {
				origHiddenVals[f.Name] = f.Value
			}
		}
	}
	c.Fields = nil
	for _, ef := range d.fields.Peek() {
		if f, ok := ef.field(c.Type); ok {
			if d.hideSecrets && f.Type == vault.FieldHidden && f.Value == "" {
				if prev, exists := origHiddenVals[f.Name]; exists {
					f.Value = prev
				}
			}
			c.Fields = append(c.Fields, f)
		}
	}
	now := time.Now().UTC()
	switch c.Type {
	case vault.TypeLogin:
		l := vault.Login{}
		if d.orig.Login != nil {
			l = *d.orig.Login
		}
		l.Username = d.username.Peek()
		pw := d.password.Peek()
		if !d.hideSecrets || pw != "" {
			l.Password = pw
		}
		totp := d.totp.Peek()
		if !d.hideSecrets || totp != "" {
			l.TOTP = totp
		}
		var uris []vault.LoginURI
		for _, eu := range d.uris.Peek() {
			if u, ok := eu.loginURI(); ok {
				uris = append(uris, u)
			}
		}
		l.URIs = uris
		if d.orig.Login != nil && l.Password != d.orig.Login.Password {
			if d.orig.ID != "" && d.orig.Login.Password != "" {
				c.RecordPasswordHistory(d.orig.Login.Password, now)
			}
			l.PasswordRevisionDate = now
		}
		c.Login = &l
		c.Card, c.Identity, c.SSHKey, c.BankAccount, c.DriversLicense, c.Passport = nil, nil, nil, nil, nil, nil
	case vault.TypeCard:
		k := vault.Card{}
		if d.orig.Card != nil {
			k = *d.orig.Card
		}
		k.CardholderName, k.Brand = d.cardholder.Peek(), d.brand.Peek()
		if num := d.number.Peek(); !d.hideSecrets || num != "" {
			k.Number = num
		}
		if k.Brand == "" {
			k.Brand = vault.DetectCardBrand(k.Number)
		}
		k.ExpMonth, k.ExpYear = d.expMonth.Peek(), d.expYear.Peek()
		if code := d.code.Peek(); !d.hideSecrets || code != "" {
			k.Code = code
		}
		c.Card = &k
		c.Login, c.Identity, c.SSHKey, c.BankAccount, c.DriversLicense, c.Passport = nil, nil, nil, nil, nil, nil
	case vault.TypeIdentity:
		i := vault.Identity{}
		if d.orig.Identity != nil {
			i = *d.orig.Identity
		}
		i.Title, i.FirstName, i.MiddleName, i.LastName = d.title.Peek(), d.first.Peek(), d.middle.Peek(), d.last.Peek()
		i.Company, i.Email, i.Phone, i.Username = d.company.Peek(), d.email.Peek(), d.phone.Peek(), d.userName.Peek()
		i.Address1, i.Address2, i.Address3 = d.address1.Peek(), d.address2.Peek(), d.address3.Peek()
		i.City, i.State = d.city.Peek(), d.state.Peek()
		i.PostalCode, i.Country = d.postal.Peek(), d.country.Peek()
		if ssn := d.ssn.Peek(); !d.hideSecrets || ssn != "" {
			i.SSN = ssn
		}
		if pp := d.passport.Peek(); !d.hideSecrets || pp != "" {
			i.PassportNumber = pp
		}
		if lic := d.lic.Peek(); !d.hideSecrets || lic != "" {
			i.LicenseNumber = lic
		}
		c.Identity = &i
		c.Login, c.Card, c.SSHKey, c.BankAccount, c.DriversLicense, c.Passport = nil, nil, nil, nil, nil, nil
	case vault.TypeSSHKey:
		var prevPriv string
		if d.orig.SSHKey != nil {
			prevPriv = d.orig.SSHKey.PrivateKey
		}
		priv := d.priv.Peek()
		if d.hideSecrets && priv == "" {
			priv = prevPriv
		}
		sk := vault.SSHKey{PrivateKey: priv, PublicKey: d.pub.Peek(), KeyFingerprint: d.fp.Peek()}
		c.SSHKey = &sk
		c.Login, c.Card, c.Identity, c.BankAccount, c.DriversLicense, c.Passport = nil, nil, nil, nil, nil, nil
	case vault.TypeBankAccount:
		b := vault.BankAccount{}
		if d.orig.BankAccount != nil {
			b = *d.orig.BankAccount
		}
		b.BankName, b.NameOnAccount, b.AccountType = d.bankName.Peek(), d.nameOnAccount.Peek(), d.accountType.Peek()
		b.RoutingNumber, b.BranchNumber, b.BankContactPhone = d.routingNumber.Peek(), d.branchNumber.Peek(), d.bankContactPhone.Peek()
		if v := d.accountNumber.Peek(); !d.hideSecrets || v != "" {
			b.AccountNumber = v
		}
		if v := d.bankPIN.Peek(); !d.hideSecrets || v != "" {
			b.PIN = v
		}
		if v := d.swiftCode.Peek(); !d.hideSecrets || v != "" {
			b.SwiftCode = v
		}
		if v := d.iban.Peek(); !d.hideSecrets || v != "" {
			b.IBAN = v
		}
		c.BankAccount = &b
		c.Login, c.Card, c.Identity, c.SSHKey, c.DriversLicense, c.Passport = nil, nil, nil, nil, nil, nil
	case vault.TypeDriversLicense:
		dl := vault.DriversLicense{}
		if d.orig.DriversLicense != nil {
			dl = *d.orig.DriversLicense
		}
		dl.FirstName, dl.MiddleName, dl.LastName = d.dlFirst.Peek(), d.dlMiddle.Peek(), d.dlLast.Peek()
		dl.DateOfBirth = d.dlDOB.Peek()
		if v := d.dlNumber.Peek(); !d.hideSecrets || v != "" {
			dl.LicenseNumber = v
		}
		dl.IssuingCountry, dl.IssuingState = d.dlIssuingCountry.Peek(), d.dlIssuingState.Peek()
		dl.IssueDate, dl.ExpirationDate = d.dlIssueDate.Peek(), d.dlExpirationDate.Peek()
		dl.IssuingAuthority, dl.LicenseClass = d.dlIssuingAuthority.Peek(), d.dlLicenseClass.Peek()
		c.DriversLicense = &dl
		c.Login, c.Card, c.Identity, c.SSHKey, c.BankAccount, c.Passport = nil, nil, nil, nil, nil, nil
	case vault.TypePassport:
		pp := vault.Passport{}
		if d.orig.Passport != nil {
			pp = *d.orig.Passport
		}
		pp.Surname, pp.GivenName = d.ppSurname.Peek(), d.ppGivenName.Peek()
		pp.DateOfBirth, pp.Sex, pp.BirthPlace, pp.Nationality = d.ppDOB.Peek(), d.ppSex.Peek(), d.ppBirthPlace.Peek(), d.ppNationality.Peek()
		pp.IssuingCountry, pp.PassportType = d.ppIssuingCountry.Peek(), d.ppType.Peek()
		if v := d.ppNumber.Peek(); !d.hideSecrets || v != "" {
			pp.PassportNumber = v
		}
		if v := d.ppNationalID.Peek(); !d.hideSecrets || v != "" {
			pp.NationalIdentificationNumber = v
		}
		pp.IssuingAuthority, pp.IssueDate, pp.ExpirationDate = d.ppIssuingAuthority.Peek(), d.ppIssueDate.Peek(), d.ppExpirationDate.Peek()
		c.Passport = &pp
		c.Login, c.Card, c.Identity, c.SSHKey, c.BankAccount, c.DriversLicense = nil, nil, nil, nil, nil, nil
	case vault.TypeNote:
		c.Login, c.Card, c.Identity, c.SSHKey, c.BankAccount, c.DriversLicense, c.Passport = nil, nil, nil, nil, nil, nil, nil
	}
	c.Attachments = append([]vault.Attachment(nil), d.orig.Attachments...)
	return c
}

// attachmentChanges returns newly staged files and existing attachment IDs
// removed by the user in the editor.
func (d *draft) attachmentChanges() (additions []pendingAttachment, removedIDs []string) {
	kept := map[string]bool{}
	for _, ea := range d.attachments.Peek() {
		if ea.id == "" {
			additions = append(additions, pendingAttachment{fileName: ea.fileName, data: ea.data})
		} else {
			kept[ea.id] = true
		}
	}
	for _, orig := range d.orig.Attachments {
		if !kept[orig.ID] {
			removedIDs = append(removedIDs, orig.ID)
		}
	}
	return additions, removedIDs
}
