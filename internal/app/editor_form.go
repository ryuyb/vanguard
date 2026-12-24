package app

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"
	"vanguard/locales"

	"vanguard/internal/theme"

	s "github.com/egoist/mygo/style"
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

// editorForm is the item form shared by New item and Edit: dynamic type header,
// optional type switcher, grouped Apple Atelier sections, and encrypted footer.
func (a *app) editorForm(panel ui.Element, title string, d *draft, isNew bool, save func(d *draft, name string)) {
	nameErr := ui.NewSignal("")
	colErr := ui.NewSignal("")
	gen := newGeneratorState(20)
	pwShow := ui.NewSignal(false)
	if isNew {
		ui.Watch(d.owner.Get, func(next, prev string) {
			if next == prev {
				return
			}
			colErr.Set("")
			d.collections.Clear()
			if next != "" {
				if cols := a.vault.Peek().WritableCollections(next); len(cols) > 0 {
					d.collections.Add(cols[0].ID)
				}
			}
		})
	}
	closeDlg := func() {
		a.closeGeneratorHistoryModal()
		a.editing.Set(nil)
		a.newOpen.Set(false)
	}
	saveIt := func() {
		n := strings.TrimSpace(d.name.Peek())
		if n == "" {
			nameErr.Set(locales.EditorNameRequired())
			return
		}
		if isNew && d.owner.Peek() != "" && d.collections.PeekLen() == 0 {
			colErr.Set(locales.EditorCollectionsRequired())
			return
		}
		save(d, n)
	}

	panel.Style(dlgBody)
	ui.Row().Style(dlgHead).Children(func() {
		ui.Box().Style(dlgBadge, s.Dynamic(func() s.Attr {
			return s.Background(theme.TypeColor(d.kind.Get()).Alpha(0.13))
		})).Children(func() {
			ui.Icon(func() *ui.SVG { return theme.TypeIcon(d.kind.Get()) }).Style(
				s.Width(18), s.Height(18),
				s.Dynamic(func() s.Attr { return s.TextColor(theme.TypeColor(d.kind.Get())) }),
			)
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(dlgTitle)
			ui.Text(func() string {
				if isNew {
					return locales.EditorAddNewType(lowerNounLabel(d.kind.Get()))
				}
				return locales.EditorUpdateNote()
			}).Style(dlgSub)
		})
		ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
			OnClick(closeDlg).Children(func() {
			ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
		})
	})

	if isNew {
		a.typePicker(d.kind)
	}

	ui.ScrollView().Style(dlgScroll).Children(func() {
		ui.Column().Style(dlgFields).Children(func() {
			// Basics: compact 2-column Name + Folder card, optional Target
			// Account picker when creating with multiple unlocked accounts,
			// plus Ownership / Collections when organizations are present.
			ui.Column().Style(dlgSection).Children(func() {
				if isNew {
					ui.Show(func() bool { return len(a.unlockedSlots()) > 1 }, func() {
						a.targetAccountField()
					})
				}
				ui.Row().Style(dlgRow).Children(func() {
					ui.Box().Style(s.Grow(3), s.Basis(0)).Children(func() {
						a.nameField(d.name, nameErr)
					})
					ui.Box().Style(s.Grow(2), s.Basis(0)).Children(func() {
						a.folderField(d.folder)
					})
				})
				a.ownershipFields(d, isNew, colErr)
			})
			if d.hideSecrets {
				ui.Row().Style(
					s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
					s.Padding(8, 12), s.Radius(9), s.Background(cInputBg),
					s.BorderWidth(1), s.BorderColor(cCardBorder),
				).Children(func() {
					ui.Icon(lockSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextMuted), s.NoShrink(true))
					ui.Text(locales.EditorHiddenPasswordKeepHint()).Style(
						s.FontSize(11.5), s.TextColor(cTextSecondary), s.Wrap(true), s.Grow(1), s.Basis(0),
					)
				})
			}

			// Type-specific fields card.
			ui.Dynamic(func() {
				switch d.kind.Get() {
				case vault.TypeLogin:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionCredentials()).Style(dlgSectionHead)
						a.loginFields(d, gen, pwShow)
					})
				case vault.TypeCard:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionCardDetails()).Style(dlgSectionHead)
						a.cardFields(d)
					})
				case vault.TypeIdentity:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionIdentityDetails()).Style(dlgSectionHead)
						a.identityFields(d)
					})
				case vault.TypeSSHKey:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionSSHKeyPair()).Style(dlgSectionHead)
						a.sshFields(d)
					})
				case vault.TypeBankAccount:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionBankAccount()).Style(dlgSectionHead)
						a.bankAccountFields(d)
					})
				case vault.TypeDriversLicense:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionDriversLicense()).Style(dlgSectionHead)
						a.driversLicenseFields(d)
					})
				case vault.TypePassport:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionPassport()).Style(dlgSectionHead)
						a.passportFields(d)
					})
				case vault.TypeNote:
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.EditorSectionSecureNote()).Style(dlgSectionHead)
						a.notesArea(d, locales.FieldNotes(), locales.EditorNotesPlaceholder())
					})
				}
			})

			// Password generator options and recent history for login items.
			ui.Show(func() bool { return d.kind.Get() == vault.TypeLogin && !d.hideSecrets }, func() {
				a.generatorEditorExtras(gen)
			})

			// Notes & Custom fields card.
			ui.Column().Style(dlgSection).Children(func() {
				ui.Text(locales.EditorSectionAdditional()).Style(dlgSectionHead)
				ui.Show(func() bool { return d.kind.Get() != vault.TypeNote }, func() {
					a.notesArea(d, locales.FieldNotes(), locales.EditorOptionalNotes())
				})
				a.customFields(d.fields, d.kind)
				a.attachmentsSection(d.attachments)
			})

			a.repromptField(d.reprompt)
		})
	})

	ui.Row().Style(dlgFoot).Children(func() {
		ui.Row().Style(dlgFootNote).Children(func() {
			ui.Icon(shieldSVG).Style(s.Width(13), s.Height(13), s.TextColor(cSuccess), s.NoShrink(true))
			ui.Text(func() string {
				if oid := d.owner.Get(); oid != "" {
					if name := a.vault.Get().OrganizationName(oid); name != "" {
						return locales.EditorEncryptedOrg(name)
					}
				}
				return locales.EditorEncrypted()
			})
		})
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
			ui.PrimaryButton(locales.CommonSave()).Style(dlgSave).OnClick(saveIt)
		})
	})
}

// nameField is the name input of the item form, with its error under it.
func (a *app) nameField(name, err *ui.Signal[string]) {
	ui.Field(locales.FieldName(), func() {
		ui.TextInput(name).Placeholder(locales.EditorNamePlaceholder()).Style(dlgInput).AutoFocus()
	}).Error(func() string {
		if err.Get() == "" {
			return ""
		}
		return locales.EditorNameRequired()
	})
}

// ownershipFields renders the Owner picker (editable on New Item when the
// user belongs to writable organizations, read-only badge on Edit Item for org
// ciphers) and the writable Collections checklist when creating an org item.
func (a *app) ownershipFields(d *draft, isNew bool, colErr *ui.Signal[string]) {
	if isNew {
		ui.Show(func() bool { return len(a.vault.Get().WritableOrganizations()) > 0 }, func() {
			ui.Column().Style(s.Gap(10), s.PaddingTop(8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider)).Children(func() {
				ui.Field(locales.EditorOwnerLabel(), func() {
					options := func() []string {
						orgs := a.vault.Get().WritableOrganizations()
						ids := make([]string, 0, len(orgs)+1)
						ids = append(ids, "")
						for _, o := range orgs {
							ids = append(ids, o.ID)
						}
						return ids
					}
					ui.SelectNamed(d.owner, options, func(id string) string {
						if id == "" {
							return locales.EditorOwnerPersonal()
						}
						return a.vault.Get().OrganizationName(id)
					}).Label(locales.EditorOwnerLabel()).Style(dlgSelect)
				})
				ui.Show(func() bool { return d.owner.Get() != "" }, func() {
					ui.Column().Style(s.Gap(5)).Children(func() {
						ui.Text(locales.EditorCollectionsLabel()).Style(dlgLabel)
						a.collectionChecklist(d.owner, d.collections, true)
						ui.Show(func() bool { return colErr.Get() != "" }, func() {
							ui.Text(colErr).Style(dlgError)
						})
					})
				})
			})
		})
		return
	}
	if d.orig.IsOrg() {
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8),
			s.PaddingTop(8), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider),
		).Children(func() {
			ui.Text(locales.EditorOwnerLabel()).Style(dlgLabel)
			ui.Row().Style(
				s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5),
				s.Padding(3, 8), s.Radius(6), s.Background(cOrgSoft),
			).Children(func() {
				ui.Icon(orgSVG).Style(s.Width(12), s.Height(12), s.TextColor(cOrg), s.NoShrink(true))
				ui.Text(func() string {
					return a.vault.Get().OrganizationName(d.orig.OrganizationID)
				}).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(cOrg))
			})
		})
	}
}

// folderField is the folder picker of the item form: None, or one of the
// vault's folders.
func (a *app) targetAccountField() {
	ui.Field(locales.AccountTargetLabel(), func() {
		options := func() []string {
			unlocked := a.unlockedSlots()
			ids := make([]string, len(unlocked))
			for i, sl := range unlocked {
				ids[i] = sl.ID
			}
			return ids
		}
		ui.SelectNamed(a.targetAccountID, options, func(id string) string {
			if sl := a.slotByID(id); sl != nil {
				return sl.displayLabel() + " (" + sl.host() + ")"
			}
			return id
		}).Style(dlgSelect)
	})
}

func (a *app) folderField(selected *ui.Signal[string]) {
	ui.Field(locales.EditorFolderLabel(), func() {
		options := func() []string {
			v := a.vault.Get()
			ids := make([]string, 0, len(v.Folders)+1)
			ids = append(ids, "")
			folders := slices.Clone(v.Folders)
			slices.SortFunc(folders, func(a, b vault.Folder) int {
				return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
			})
			for _, f := range folders {
				ids = append(ids, f.ID)
			}
			return ids
		}
		ui.SelectNamed(selected, options, func(id string) string {
			if id == "" {
				return locales.EditorNoFolder()
			}
			if name := a.vault.Get().FolderName(id); name != "" {
				return name
			}
			return locales.EditorNoFolder()
		}).Label(locales.EditorFolderLabel()).Style(dlgSelect)
	})
}

// typePicker is the row of type buttons of the new-item form.
func (a *app) typePicker(kind *ui.Signal[vault.CipherType]) {
	ui.Row().Style(typeTrack).Children(func() {
		for _, t := range []vault.CipherType{
			vault.TypeLogin, vault.TypeNote, vault.TypeCard, vault.TypeIdentity, vault.TypeSSHKey,
			vault.TypeBankAccount, vault.TypeDriversLicense, vault.TypePassport,
		} {
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if kind.Get() == t {
					return typePickOn
				}
				return typePick
			})).Role(ui.RoleButton).Label(typeNounLabel(t)).Focusable().
				OnClick(func() { kind.Set(t) }).Children(func() {
				ui.Show(func() bool { return kind.Get() == t }, func() {
					ui.Box().Style(typePickPill)
				})
				ui.Icon(theme.TypeIcon(t)).Style(s.Width(14), s.Height(14), s.TextColor(theme.TypeColor(t)))
				ui.Text(typeGroupLabel(t)).Style(s.SingleLine(true))
			})
		}
	})
}

// textField is a labelled single-line input of a dialog.
func (a *app) textField(label string, value *ui.Signal[string], placeholder string, focus bool) {
	ui.Field(label, func() {
		in := ui.TextInput(value).Placeholder(placeholder).Style(dlgInput)
		if focus {
			in.AutoFocus()
		}
	})
}

// notesArea is the notes field of the item form.
func (a *app) notesArea(d *draft, label, placeholder string) {
	ui.Field(label, func() {
		ui.TextArea(d.notes).Placeholder(placeholder).Style(dlgArea)
	})
}

// customFields is the item form's custom fields: a row per field with its
// name, its value (check box for boolean, linked target picker for linked) and
// its kind, each row able to go, and a button adding an empty one.
func (a *app) customFields(fields *ui.Signal[[]*editField], kind *ui.Signal[vault.CipherType]) {
	ui.Column().Style(dlgField).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(locales.EditorCustomFields()).Style(dlgLabel)
			ui.Text(locales.EditorAddField()).Style(dlgLink).Role(ui.RoleButton).Label(locales.EditorAddField()).Focusable().
				OnClick(func() {
					ct := kind.Peek()
					fields.Update(func(rows []*editField) []*editField {
						return append(slices.Clone(rows), newEditField(vault.Field{}, ct))
					})
				})
		})
		ui.Show(func() bool { return len(fields.Get()) == 0 }, func() {
			ui.Text(locales.EditorNoCustomFields()).Style(dlgHint)
		})
		ui.Column().Style(dlgFieldRows).Children(func() {
			ui.For(fields, func(ef *editField) *editField { return ef }, func(ef *editField) {
				a.customFieldRow(fields, ef, kind)
			})
		})
	})
}

// attachmentsSection lets the user view existing attachments, stage new files,
// or mark attachments for removal before saving the cipher.
func (a *app) attachmentsSection(attachments *ui.Signal[[]*editAttachment]) {
	errSig := ui.NewSignal("")
	ui.Column().Style(dlgField, s.PaddingTop(6), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(locales.EditorAttachments()).Style(dlgLabel)
			ui.Text(locales.EditorAttachFile()).Style(dlgLink).Role(ui.RoleButton).Label(locales.EditorAttachFile()).Focusable().
				OnClick(func() {
					errSig.Set("")
					a.pickAttachmentFile(func(fileName string, data []byte, errMsg string) {
						if errMsg != "" {
							errSig.Set(errMsg)
							return
						}
						attachments.Update(func(rows []*editAttachment) []*editAttachment {
							return append(slices.Clone(rows), &editAttachment{
								fileName: fileName,
								sizeName: formatByteSize(len(data)),
								data:     data,
							})
						})
					})
				})
		})
		ui.Show(func() bool { return len(attachments.Get()) == 0 }, func() {
			ui.Text(locales.EditorNoAttachments()).Style(dlgHint)
		})
		ui.Column().Style(dlgFieldRows).Children(func() {
			ui.For(attachments, func(ea *editAttachment) *editAttachment { return ea }, func(ea *editAttachment) {
				ui.Row().Style(
					s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
					s.Padding(6, 10), s.Radius(8), s.Background(cCardBg),
					s.BorderWidth(1), s.BorderColor(cCardBorder),
				).Children(func() {
					ui.Icon(paperclipSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextMuted), s.NoShrink(true))
					ui.Text(ea.fileName).Style(s.Grow(1), s.Basis(0), s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cTextPrimary), s.SingleLine(true))
					if ea.id == "" {
						ui.Box().Style(portBadge, s.Background(cAccentSoft), s.TextColor(cAccent)).Children(func() {
							ui.Text(locales.EditorAttachmentPending())
						})
					}
					if ea.sizeName != "" {
						ui.Text(ea.sizeName).Style(s.FontSize(11), s.Font("SF Mono"), s.TextColor(cTextMuted), s.NoShrink(true))
					}
					ui.Box().Style(dlgRowRemove).Role(ui.RoleButton).Label(locales.EditorRemoveAttachment()).Focusable().
						OnClick(func() {
							attachments.Update(func(rows []*editAttachment) []*editAttachment {
								out := make([]*editAttachment, 0, len(rows))
								for _, r := range rows {
									if r != ea {
										out = append(out, r)
									}
								}
								return out
							})
						}).Children(func() {
						ui.Icon(minusSVG).Style(s.Width(12), s.Height(12))
					})
				})
			})
		})
		ui.Show(func() bool { return errSig.Get() != "" }, func() {
			ui.Text(func() string { return errSig.Get() }).Style(dlgError, s.Wrap(true))
		})
	})
}

// customFieldRow is one custom field being edited: a name, its value (a
// check box for boolean, a target picker for linked), its kind, and the button
// that takes it out of the form.
func (a *app) customFieldRow(fields *ui.Signal[[]*editField], ef *editField, cipherKind *ui.Signal[vault.CipherType]) {
	linkedOptions := func() []string {
		ct := cipherKind.Get()
		opts := vault.LinkedOptionsFor(ct)
		ids := make([]string, 0, len(opts)+1)
		cur := ef.linkedID.Get()
		foundCur := false
		for _, o := range opts {
			s := strconv.Itoa(o.ID)
			if s == cur {
				foundCur = true
			}
			ids = append(ids, s)
		}
		if cur != "" && !foundCur {
			ids = append(ids, cur)
		}
		return ids
	}
	linkedOptionName := func(raw string) string {
		if n, err := strconv.Atoi(raw); err == nil {
			return linkedFieldTargetLabel(&n)
		}
		return raw
	}
	kindOpts := func() []string {
		return fieldKindsFor(cipherKind.Get(), ef.kind.Get())
	}

	ui.Row().Style(dlgFieldRow).Children(func() {
		ui.TextInput(ef.name).Placeholder(locales.EditorFieldName()).Label(locales.EditorFieldName()).Style(dlgInput, s.Grow(1), s.Basis(0))
		ui.Show(func() bool { return ef.kind.Get() == "boolean" }, func() {
			ui.Box().Style(s.Width(44), s.Height(30), s.NoShrink(true), s.Align(s.Center)).
				Children(func() { ui.Switch(ef.flag, "") })
		})
		ui.Show(func() bool { return ef.kind.Get() == "linked" }, func() {
			ui.SelectNamed(ef.linkedID, linkedOptions, linkedOptionName).Label(locales.EditorFieldLinkedTarget()).
				Style(dlgSelect, s.Grow(1), s.Basis(0), s.Height(34), s.FontSize(12.5))
		})
		ui.Show(func() bool { return ef.kind.Get() != "boolean" && ef.kind.Get() != "linked" }, func() {
			ui.TextInput(ef.value).
				Password(func() bool { return ef.kind.Get() == "hidden" }).
				Placeholder(locales.EditorFieldValuePlaceholder()).Label(locales.EditorFieldValue()).
				Style(dlgInput, s.Grow(1), s.Basis(0))
		})
		ui.SelectNamed(ef.kind, kindOpts, fieldKindLabel).Label(locales.EditorFieldKind()).
			Style(s.Width(98), s.NoShrink(true), s.Height(30), s.FontSize(12))
		ui.Box().Style(dlgRowRemove).Role(ui.RoleButton).Label(locales.EditorRemoveField()).Focusable().
			OnClick(func() {
				fields.Update(func(rows []*editField) []*editField {
					out := make([]*editField, 0, len(rows))
					for _, r := range rows {
						if r != ef {
							out = append(out, r)
						}
					}
					return out
				})
			}).Children(func() {
			ui.Icon(minusSVG).Style(s.Width(12), s.Height(12))
		})
	})
}

// repromptField is the item form's re-prompt switch: the item asks for the
// master password again before it shows its secrets. The whole row toggles
// it, so a click on the words works too.
func (a *app) repromptField(on *ui.Signal[bool]) {
	ui.Row().Style(dlgReprompt).
		Role(ui.RoleSwitch).Label(locales.EditorReprompt()).Focusable().
		OnClick(func() { on.Set(!on.Peek()) }).
		Children(func() {
			ui.Switch(on, "")
			ui.Column().Style(s.Gap(1)).Children(func() {
				ui.Text(locales.EditorReprompt()).Style(dlgLabel, s.TextColor(cTextPrimary))
				ui.Text(locales.EditorRepromptHint()).Style(dlgHint)
			})
		})
}

// minusSVG is the minus mark: the button that takes a custom field out of
// a form.
var minusSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><path d="M5 12h14"/></svg>`))

// smallField is a labelled input in one cell of a row of fields.
func (a *app) smallField(label string, value *ui.Signal[string], placeholder string) {
	ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
		a.textField(label, value, placeholder, false)
	})
}

// monoTextField is a labelled monospaced single-line input for secrets/codes.
func (a *app) monoTextField(label string, value *ui.Signal[string], placeholder string) {
	ui.Field(label, func() {
		ui.TextInput(value).Placeholder(placeholder).Style(dlgInputMono)
	})
}

// editorPasswordField renders a password input with an inline Generate strong
// password button, a Show/Hide toggle, and a live strength meter underneath.
func (a *app) editorPasswordField(pw *ui.Signal[string], gen *generatorState, show *ui.Signal[bool]) {
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Field(locales.FieldPassword(), func() {
			ui.Box().Style(s.Width(s.Fill)).Children(func() {
				ui.TextInput(pw).
					Placeholder(locales.EditorPasswordPlaceholder()).
					Password(func() bool { return !show.Get() }).
					Style(dlgInputMono, s.PaddingRight(104))
				ui.Row().Style(
					s.Position(s.Absolute), s.Right(5), s.Top(0), s.Bottom(0),
					s.Align(s.Center), s.Gap(4),
				).Children(func() {
					ui.Row().Style(dlgGenBtn).
						Role(ui.RoleButton).
						Label(locales.EditorGeneratePassword()).
						Tooltip(locales.EditorGenerateTooltip()).
						Focusable().
						OnClick(func() {
							a.generateIntoEditor(gen, pw, show)
						}).Children(func() {
						ui.Text(locales.EditorGenerate())
					})
					ui.Box().Style(
						s.Width(26), s.Height(26), s.Align(s.Center), s.Justify(s.Center), s.Radius(6),
						s.TextColor(cTextMuted),
						s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
					).Role(ui.RoleButton).
						Tooltip(func() string { return eyeLabel(show) }).
						Label(func() string { return eyeLabel(show) }).
						Focusable().
						OnClick(func() { show.Set(!show.Peek()) }).
						Children(func() {
							ui.Icon(func() *ui.SVG {
								if show.Get() {
									return eyeOffSVG
								}
								return eyeSVG
							}).Style(s.Width(14), s.Height(14))
						})
				})
			})
		})
		a.strengthMeter(pw)
		a.generatorEditorFooterRow(gen)
		a.generatorHistoryLauncher(func() {
			a.openGeneratorHistoryModal(func(e generatorHistoryEntry) {
				pw.Set(e.Value)
				show.Set(true)
				gen.current.Set(crypto.GeneratedPassword{Value: e.Value, Algorithm: e.Algorithm, Bits: e.Bits, Config: e.Config})
				gen.currentID.Set(e.ID)
				gen.draftID.Set("")
				gen.revealed.Set(true)
			})
		}, true)
	})
}

// loginFields are a login's editable fields: username, password (with generator
// and strength meter), one-time code secret, and structured website URI rows
// with per-URI match detection selectors.
func (a *app) loginFields(d *draft, gen *generatorState, show *ui.Signal[bool]) {
	a.textField(locales.FieldUsername(), d.username, locales.EditorEmailPlaceholder(), false)
	a.editorPasswordField(d.password, gen, show)
	a.monoTextField(locales.EditorOneTimeCodeLabel(), d.totp, locales.EditorOneTimeCodePlaceholder())
	a.uriFields(d.uris)
}

func (a *app) uriFields(uris *ui.Signal[[]*editURI]) {
	ui.Column().Style(dlgField).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text(locales.FieldWebsites()).Style(dlgLabel)
			ui.Text(locales.EditorAddURI()).Style(dlgLink).Role(ui.RoleButton).Label(locales.EditorAddURI()).Focusable().
				OnClick(func() {
					uris.Update(func(rows []*editURI) []*editURI {
						return append(slices.Clone(rows), newEditURI(vault.LoginURI{}))
					})
				})
		})
		ui.Show(func() bool { return len(uris.Get()) == 0 }, func() {
			ui.Text(locales.EditorNoURIs()).Style(dlgHint)
		})
		ui.Column().Style(dlgFieldRows).Children(func() {
			ui.For(uris, func(eu *editURI) *editURI { return eu }, func(eu *editURI) {
				ui.Row().Style(dlgFieldRow).Children(func() {
					ui.TextInput(eu.uri).
						Placeholder(locales.EditorURIPlaceholder()).
						Label(locales.FieldWebsites()).
						Style(dlgInputMono, s.Grow(1), s.Basis(0))
					ui.SelectNamed(eu.match, uriMatchOptions, uriMatchOptionLabel).
						Label(locales.EditorURIMatchLabel()).
						Style(s.Width(116), s.NoShrink(true), s.Height(34), s.FontSize(12))
					ui.Box().Style(dlgRowRemove).Role(ui.RoleButton).Label(locales.EditorRemoveURI()).Focusable().
						OnClick(func() {
							uris.Update(func(rows []*editURI) []*editURI {
								out := make([]*editURI, 0, len(rows))
								for _, r := range rows {
									if r != eu {
										out = append(out, r)
									}
								}
								return out
							})
						}).Children(func() {
						ui.Icon(minusSVG).Style(s.Width(12), s.Height(12))
					})
				})
			})
		})
	})
}

// cardFields are a card's editable fields, with official brand picker and
// automatic brand detection as the card number changes.
func (a *app) cardFields(d *draft) {
	lastAutoBrand := ""
	if d.orig.Card == nil || d.orig.Card.Brand == "" {
		lastAutoBrand = d.brand.Peek()
	}
	ui.Watch(d.number.Get, func(num, _ string) {
		detected := vault.DetectCardBrand(num)
		cur := d.brand.Peek()
		if cur == "" || cur == lastAutoBrand {
			d.brand.Set(detected)
			lastAutoBrand = detected
		}
	})
	brandOptions := func() []string {
		opts := make([]string, 0, len(vault.CardBrands)+2)
		opts = append(opts, "")
		opts = append(opts, vault.CardBrands...)
		cur := d.brand.Get()
		if cur != "" && !slices.Contains(opts, cur) {
			opts = append(opts, cur)
		}
		return opts
	}
	brandLabel := func(v string) string {
		if v == "" {
			return locales.EditorCardBrandAuto()
		}
		return v
	}

	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.EditorCardholderName(), d.cardholder, locales.EditorCardholderPlaceholder())
		ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.Field(locales.EditorBrand(), func() {
				ui.SelectNamed(d.brand, brandOptions, brandLabel).Label(locales.EditorBrand()).Style(dlgSelect)
			})
		})
	})
	a.monoTextField(locales.EditorCardNumber(), d.number, "•••• •••• •••• ••••")
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.EditorExpMonth(), d.expMonth, "09")
		a.smallField(locales.EditorExpYear(), d.expYear, "2028")
		a.smallField(locales.EditorSecurityCode(), d.code, "123")
	})
}

// identityFields are an identity's editable fields: the person, the
// contact details, and the papers.
func (a *app) identityFields(d *draft) {
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.EditorTitle(), d.title, locales.EditorIdentityTitlePlaceholder())
		a.smallField(locales.EditorFirstName(), d.first, locales.EditorFirstNamePlaceholder())
		a.smallField(locales.EditorMiddleName(), d.middle, "")
		a.smallField(locales.EditorLastName(), d.last, locales.EditorLastNamePlaceholder())
	})
	a.textField(locales.FieldCompany(), d.company, locales.EditorCompanyPlaceholder(), false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldEmail(), d.email, locales.EditorEmailPlaceholder())
		a.smallField(locales.FieldPhone(), d.phone, locales.EditorPhonePlaceholder())
	})
	a.textField(locales.FieldUsername(), d.userName, locales.EditorUsernamePlaceholder(), false)
	a.textField(locales.EditorAddress(), d.address1, locales.EditorStreetPlaceholder(), false)
	a.textField(locales.EditorAddress2(), d.address2, locales.EditorAddress2Placeholder(), false)
	a.textField(locales.EditorAddress3(), d.address3, locales.EditorAddress3Placeholder(), false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.EditorCity(), d.city, locales.EditorCityPlaceholder())
		a.smallField(locales.EditorState(), d.state, locales.EditorStatePlaceholder())
	})
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.EditorPostalCode(), d.postal, locales.EditorPostalCodePlaceholder())
		a.smallField(locales.EditorCountry(), d.country, locales.EditorCountryPlaceholder())
	})
	a.textField(locales.FieldSSN(), d.ssn, "000-00-0000", false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldPassportNumber(), d.passport, locales.EditorPassportPlaceholder())
		a.smallField(locales.FieldLicenseNumber(), d.lic, locales.EditorLicensePlaceholder())
	})
}

// sshFields are an SSH key's editable fields: the private key, the public
// key, and the fingerprint.
func (a *app) sshFields(d *draft) {
	ui.Column().Style(dlgField).Children(func() {
		ui.Text(locales.EditorPrivateKey()).Style(dlgLabel)
		ui.TextArea(d.priv).Placeholder("-----BEGIN OPENSSH PRIVATE KEY-----").Label(locales.EditorPrivateKey()).Style(dlgAreaMono)
	})
	ui.Column().Style(dlgField).Children(func() {
		ui.Text(locales.EditorPublicKey()).Style(dlgLabel)
		ui.TextArea(d.pub).Placeholder("ssh-ed25519 AAAA…").Label(locales.EditorPublicKey()).Style(dlgAreaMono)
	})
	a.monoTextField(locales.FieldFingerprint(), d.fp, "SHA256:…")
}

// bankAccountFields are a bank account's editable fields.
func (a *app) bankAccountFields(d *draft) {
	a.textField(locales.FieldBankName(), d.bankName, locales.EditorBankNamePlaceholder(), false)
	a.textField(locales.FieldNameOnAccount(), d.nameOnAccount, locales.EditorNameOnAccountPlaceholder(), false)
	a.textField(locales.FieldBankAccountType(), d.accountType, locales.EditorAccountTypePlaceholder(), false)
	a.monoTextField(locales.FieldAccountNumber(), d.accountNumber, locales.EditorAccountNumberPlaceholder())
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldRoutingNumber(), d.routingNumber, locales.EditorRoutingNumberPlaceholder())
		a.smallField(locales.FieldBranchNumber(), d.branchNumber, locales.EditorBranchNumberPlaceholder())
	})
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldPIN(), d.bankPIN, locales.EditorBankPINPlaceholder())
		a.smallField(locales.FieldSwiftCode(), d.swiftCode, locales.EditorSwiftCodePlaceholder())
	})
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldIBAN(), d.iban, locales.EditorIBANPlaceholder())
		a.smallField(locales.FieldBankContactPhone(), d.bankContactPhone, locales.EditorBankContactPhonePlaceholder())
	})
}

// driversLicenseFields are a driver's license's editable fields.
func (a *app) driversLicenseFields(d *draft) {
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldFirstName(), d.dlFirst, locales.EditorFirstNamePlaceholder())
		a.smallField(locales.FieldMiddleName(), d.dlMiddle, "")
		a.smallField(locales.FieldLastName(), d.dlLast, locales.EditorLastNamePlaceholder())
	})
	a.monoTextField(locales.FieldLicenseNumber(), d.dlNumber, locales.EditorLicensePlaceholder())
	a.textField(locales.FieldDateOfBirth(), d.dlDOB, locales.EditorDatePlaceholder(), false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldIssuingCountry(), d.dlIssuingCountry, locales.EditorIssuingCountryPlaceholder())
		a.smallField(locales.FieldIssuingState(), d.dlIssuingState, locales.EditorIssuingStatePlaceholder())
	})
	a.textField(locales.FieldIssuingAuthority(), d.dlIssuingAuthority, locales.EditorIssuingAuthorityPlaceholder(), false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldIssueDate(), d.dlIssueDate, locales.EditorDatePlaceholder())
		a.smallField(locales.FieldExpirationDate(), d.dlExpirationDate, locales.EditorDatePlaceholder())
	})
	a.textField(locales.FieldLicenseClass(), d.dlLicenseClass, locales.EditorLicenseClassPlaceholder(), false)
}

// passportFields are a passport's editable fields.
func (a *app) passportFields(d *draft) {
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldGivenName(), d.ppGivenName, locales.EditorFirstNamePlaceholder())
		a.smallField(locales.FieldSurname(), d.ppSurname, locales.EditorLastNamePlaceholder())
	})
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldDateOfBirth(), d.ppDOB, locales.EditorDatePlaceholder())
		a.smallField(locales.FieldSex(), d.ppSex, locales.EditorSexPlaceholder())
	})
	a.textField(locales.FieldBirthPlace(), d.ppBirthPlace, locales.EditorBirthPlacePlaceholder(), false)
	a.textField(locales.FieldNationality(), d.ppNationality, locales.EditorNationalityPlaceholder(), false)
	a.monoTextField(locales.FieldPassportNumber(), d.ppNumber, locales.EditorPassportPlaceholder())
	a.textField(locales.FieldPassportType(), d.ppType, locales.EditorPassportTypePlaceholder(), false)
	a.monoTextField(locales.FieldNationalIDNumber(), d.ppNationalID, locales.EditorNationalIDPlaceholder())
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldIssuingCountry(), d.ppIssuingCountry, locales.EditorIssuingCountryPlaceholder())
		a.smallField(locales.FieldIssuingAuthority(), d.ppIssuingAuthority, locales.EditorIssuingAuthorityPlaceholder())
	})
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField(locales.FieldIssueDate(), d.ppIssueDate, locales.EditorDatePlaceholder())
		a.smallField(locales.FieldExpirationDate(), d.ppExpirationDate, locales.EditorDatePlaceholder())
	})
}
