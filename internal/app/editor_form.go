package app

import (
	"slices"
	"strings"
	"time"
	"vanguard/internal/vault"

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

	// Custom fields, the rows the form edits, and whether the item asks
	// for the master password again before it shows.
	fields   *ui.Signal[[]*editField]
	reprompt *ui.Signal[bool]

	// login
	username, password, totp, websites *ui.Signal[string]
	// card
	cardholder, brand, number, expMonth, expYear, code *ui.Signal[string]
	// identity
	title, first, middle, last          *ui.Signal[string]
	company, email, phone, userName     *ui.Signal[string]
	address1, address2, city, state     *ui.Signal[string]
	postal, country, ssn, passport, lic *ui.Signal[string]
	// ssh
	priv, pub, fp *ui.Signal[string]
}

// editField is one custom field a form edits: its name, its value and its
// type, each a signal the row binds to. A boolean's value is its flag.
type editField struct {
	name  *ui.Signal[string]
	value *ui.Signal[string]
	kind  *ui.Signal[string] // "text", "hidden" or "boolean"
	flag  *ui.Signal[bool]
}

// The kinds a custom field's picker offers, in its order.
var fieldKinds = []string{"text", "hidden", "boolean"}

func fieldKindLabel(kind string) string {
	switch kind {
	case "hidden":
		return "Hidden"
	case "boolean":
		return "Boolean"
	}
	return "Text"
}

// newEditField makes a form row from a stored field.
func newEditField(f vault.Field) *editField {
	kind := "text"
	switch f.Type {
	case vault.FieldHidden:
		kind = "hidden"
	case vault.FieldBoolean:
		kind = "boolean"
	}
	return &editField{
		name:  ui.NewSignal(f.Name),
		value: ui.NewSignal(f.Value),
		kind:  ui.NewSignal(kind),
		flag:  ui.NewSignal(strings.EqualFold(strings.TrimSpace(f.Value), "true")),
	}
}

// field reads the row back as the field to store; a row with no name is
// no field at all.
func (ef *editField) field() (vault.Field, bool) {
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
	}
	return f, true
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
	d := &draft{
		orig: orig,
		kind: ui.NewSignal(orig.Type),

		name:     ui.NewSignal(orig.Name),
		folder:   ui.NewSignal(orig.FolderID),
		notes:    ui.NewSignal(orig.Notes),
		reprompt: ui.NewSignal(orig.Reprompt != 0),
	}
	rows := make([]*editField, 0, len(orig.Fields))
	for _, f := range orig.Fields {
		rows = append(rows, newEditField(f))
	}
	d.fields = ui.NewSignalFunc(rows, sameEditFields)
	var l vault.Login
	if orig.Login != nil {
		l = *orig.Login
	}
	d.username, d.password, d.totp = ui.NewSignal(l.Username), ui.NewSignal(l.Password), ui.NewSignal(l.TOTP)
	d.websites = ui.NewSignal(joinURIs(l.URIs))

	var k vault.Card
	if orig.Card != nil {
		k = *orig.Card
	}
	d.cardholder, d.brand, d.number = ui.NewSignal(k.CardholderName), ui.NewSignal(k.Brand), ui.NewSignal(k.Number)
	d.expMonth, d.expYear, d.code = ui.NewSignal(k.ExpMonth), ui.NewSignal(k.ExpYear), ui.NewSignal(k.Code)

	var i vault.Identity
	if orig.Identity != nil {
		i = *orig.Identity
	}
	d.title, d.first, d.middle, d.last = ui.NewSignal(i.Title), ui.NewSignal(i.FirstName), ui.NewSignal(i.MiddleName), ui.NewSignal(i.LastName)
	d.company, d.email, d.phone, d.userName = ui.NewSignal(i.Company), ui.NewSignal(i.Email), ui.NewSignal(i.Phone), ui.NewSignal(i.Username)
	d.address1, d.address2, d.city, d.state = ui.NewSignal(i.Address1), ui.NewSignal(i.Address2), ui.NewSignal(i.City), ui.NewSignal(i.State)
	d.postal, d.country, d.ssn = ui.NewSignal(i.PostalCode), ui.NewSignal(i.Country), ui.NewSignal(i.SSN)
	d.passport, d.lic = ui.NewSignal(i.PassportNumber), ui.NewSignal(i.LicenseNumber)

	var sk vault.SSHKey
	if orig.SSHKey != nil {
		sk = *orig.SSHKey
	}
	d.priv, d.pub, d.fp = ui.NewSignal(sk.PrivateKey), ui.NewSignal(sk.PublicKey), ui.NewSignal(sk.KeyFingerprint)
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
	if d.kind != nil {
		c.Type = d.kind.Peek()
	}
	if d.reprompt.Peek() {
		c.Reprompt = 1
	} else {
		c.Reprompt = 0
	}
	c.Fields = nil
	for _, ef := range d.fields.Peek() {
		if f, ok := ef.field(); ok {
			c.Fields = append(c.Fields, f)
		}
	}
	now := time.Now()
	switch c.Type {
	case vault.TypeLogin:
		l := vault.Login{}
		if d.orig.Login != nil {
			l = *d.orig.Login
		}
		l.Username = d.username.Peek()
		l.Password = d.password.Peek()
		l.TOTP = d.totp.Peek()
		l.URIs = parseURIs(d.websites.Peek(), l.URIs)
		if d.orig.Login != nil && l.Password != d.orig.Login.Password {
			l.PasswordRevisionDate = now
		}
		c.Login = &l
		c.Card, c.Identity, c.SSHKey = nil, nil, nil
	case vault.TypeCard:
		k := vault.Card{}
		if d.orig.Card != nil {
			k = *d.orig.Card
		}
		k.CardholderName, k.Brand, k.Number = d.cardholder.Peek(), d.brand.Peek(), d.number.Peek()
		k.ExpMonth, k.ExpYear, k.Code = d.expMonth.Peek(), d.expYear.Peek(), d.code.Peek()
		c.Card = &k
		c.Login, c.Identity, c.SSHKey = nil, nil, nil
	case vault.TypeIdentity:
		i := vault.Identity{}
		if d.orig.Identity != nil {
			i = *d.orig.Identity
		}
		i.Title, i.FirstName, i.MiddleName, i.LastName = d.title.Peek(), d.first.Peek(), d.middle.Peek(), d.last.Peek()
		i.Company, i.Email, i.Phone, i.Username = d.company.Peek(), d.email.Peek(), d.phone.Peek(), d.userName.Peek()
		i.Address1, i.Address2, i.City, i.State = d.address1.Peek(), d.address2.Peek(), d.city.Peek(), d.state.Peek()
		i.PostalCode, i.Country, i.SSN = d.postal.Peek(), d.country.Peek(), d.ssn.Peek()
		i.PassportNumber, i.LicenseNumber = d.passport.Peek(), d.lic.Peek()
		c.Identity = &i
		c.Login, c.Card, c.SSHKey = nil, nil, nil
	case vault.TypeSSHKey:
		sk := vault.SSHKey{PrivateKey: d.priv.Peek(), PublicKey: d.pub.Peek(), KeyFingerprint: d.fp.Peek()}
		c.SSHKey = &sk
		c.Login, c.Card, c.Identity = nil, nil, nil
	case vault.TypeNote:
		c.Login, c.Card, c.Identity, c.SSHKey = nil, nil, nil, nil
	}
	return c
}

// editorForm is the item form shared by New item and Edit: title, name
// field, folder picker, the fields of the type, and the footer. new says
// whether the type may be chosen (only a new item).
func (a *app) editorForm(panel ui.Element, title string, d *draft, isNew bool, save func(d *draft, name string)) {
	nameErr := ui.NewSignal("")
	saveIt := func() {
		n := strings.TrimSpace(d.name.Peek())
		if n == "" {
			nameErr.Set("Give the item a name.")
			return
		}
		save(d, n)
	}

	panel.Style(dlgBody)
	ui.Text(title).Style(dlgTitle)
	if isNew {
		a.typePicker(d.kind)
	}
	ui.ScrollView().Style(dlgScroll).Children(func() {
		ui.Column().Style(dlgFields).Children(func() {
			a.nameField(d.name, nameErr)
			a.folderField(d.folder)
			ui.Dynamic(func() {
				switch d.kind.Get() {
				case vault.TypeLogin:
					a.loginFields(d)
				case vault.TypeCard:
					a.cardFields(d)
				case vault.TypeIdentity:
					a.identityFields(d)
				case vault.TypeSSHKey:
					a.sshFields(d)
				case vault.TypeNote:
					a.notesArea(d, "Notes", "Write your note…")
				}
			})
			ui.Show(func() bool { return d.kind.Get() != vault.TypeNote }, func() {
				a.notesArea(d, "Notes", "Optional notes")
			})
			a.customFields(d.fields)
			a.repromptField(d.reprompt)
		})
	})

	ui.Row().Style(dlgFoot).Children(func() {
		ui.Button("Cancel").OnClick(func() {
			a.editing.Set(nil)
			a.newOpen.Set(false)
		})
		ui.PrimaryButton("Save").OnClick(saveIt)
	})
}

// nameField is the name input of the item form, with its error under it.
func (a *app) nameField(name, err *ui.Signal[string]) {
	ui.Field("Name", func() {
		ui.TextInput(name).Placeholder("e.g. GitHub").Style(dlgInput).AutoFocus()
	}).Error(func() string {
		if err.Get() == "" {
			return ""
		}
		return "Give the item a name."
	})
}

// folderField is the folder picker of the item form: None, or one of the
// vault's folders.
func (a *app) folderField(selected *ui.Signal[string]) {
	ui.Column().Style(dlgField).Children(func() {
		ui.Text("Folder").Style(dlgLabel)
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
				return "No folder"
			}
			if name := a.vault.Get().FolderName(id); name != "" {
				return name
			}
			return "No folder"
		}).Label("Folder").Style(s.Width(s.Fill))
	})
}

// typePicker is the row of type buttons of the new-item form.
func (a *app) typePicker(kind *ui.Signal[vault.CipherType]) {
	ui.Row().Style(typeTrack).Children(func() {
		for _, t := range []vault.CipherType{vault.TypeLogin, vault.TypeNote, vault.TypeCard, vault.TypeIdentity, vault.TypeSSHKey} {
			t := t
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if kind.Get() == t {
					return typePickOn
				}
				return typePick
			})).Role(ui.RoleButton).Label(t.Noun()).Focusable().
				OnClick(func() { kind.Set(t) }).Children(func() {
				ui.Icon(theme.TypeIcon(t)).Style(s.Width(14), s.Height(14), s.TextColor(theme.TypeColor(t)))
				ui.Text(t.Label()).Style(s.SingleLine(true))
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
// name, its value (or a check box for a boolean) and its kind, each row
// able to go, and a button adding an empty one.
func (a *app) customFields(fields *ui.Signal[[]*editField]) {
	ui.Column().Style(dlgField).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text("Custom fields").Style(dlgLabel)
			ui.Text("Add field").Style(dlgLink).Role(ui.RoleButton).Label("Add field").Focusable().
				OnClick(func() {
					fields.Update(func(rows []*editField) []*editField {
						return append(slices.Clone(rows), newEditField(vault.Field{}))
					})
				})
		})
		ui.Show(func() bool { return len(fields.Get()) == 0 }, func() {
			ui.Text("No custom fields yet.").Style(dlgHint)
		})
		ui.Column().Style(dlgFieldRows).Children(func() {
			ui.For(fields, func(ef *editField) *editField { return ef }, func(ef *editField) {
				a.customFieldRow(fields, ef)
			})
		})
	})
}

// customFieldRow is one custom field being edited: a name, its value (a
// check box for a boolean), its kind, and the button that takes it out of
// the form.
func (a *app) customFieldRow(fields *ui.Signal[[]*editField], ef *editField) {
	ui.Row().Style(dlgFieldRow).Children(func() {
		ui.TextInput(ef.name).Placeholder("Name").Label("Field name").Style(dlgInput, s.Grow(1), s.Basis(0))
		ui.Show(func() bool { return ef.kind.Get() == "boolean" }, func() {
			ui.Box().Style(s.Width(44), s.Height(30), s.NoShrink(true), s.Align(s.Center)).
				Children(func() { ui.Switch(ef.flag, "") })
		})
		ui.Show(func() bool { return ef.kind.Get() != "boolean" }, func() {
			ui.TextInput(ef.value).
				Password(func() bool { return ef.kind.Get() == "hidden" }).
				Placeholder("Value").Label("Field value").
				Style(dlgInput, s.Grow(1), s.Basis(0))
		})
		ui.SelectNamed(ef.kind, fieldKinds, fieldKindLabel).Label("Field kind").
			Style(s.Width(98), s.NoShrink(true), s.Height(30), s.FontSize(12))
		ui.Box().Style(dlgRowRemove).Role(ui.RoleButton).Label("Remove field").Focusable().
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
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Radius(6), s.Padding(2)).
		Role(ui.RoleSwitch).Label("Ask for the master password again").Focusable().
		OnClick(func() { on.Set(!on.Peek()) }).
		Children(func() {
			ui.Switch(on, "")
			ui.Column().Style(s.Gap(1)).Children(func() {
				ui.Text("Ask for the master password again").Style(dlgLabel)
				ui.Text("Before this item’s secrets show.").Style(dlgHint)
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

// loginFields are a login's editable fields: username, password, one-time
// code secret, and websites one per line.
func (a *app) loginFields(d *draft) {
	a.textField("Username", d.username, "you@example.com", false)
	a.textField("Password", d.password, "Password", false)
	a.textField("One-time code secret", d.totp, "Base32 secret, e.g. JBSWY3DPEHPK3PXP", false)
	ui.Column().Style(dlgField).Children(func() {
		ui.Text("Websites").Style(dlgLabel)
		ui.TextArea(d.websites).Placeholder("https://example.com").Label("Websites").Style(dlgArea)
		ui.Text("One URL per line.").Style(dlgHint)
	})
}

// cardFields are a card's editable fields.
func (a *app) cardFields(d *draft) {
	a.textField("Cardholder name", d.cardholder, "Name on card", false)
	a.textField("Brand", d.brand, "Visa", false)
	a.textField("Number", d.number, "•••• •••• •••• ••••", false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField("Exp. month", d.expMonth, "09")
		a.smallField("Exp. year", d.expYear, "2028")
		a.smallField("Security code", d.code, "123")
	})
}

// identityFields are an identity's editable fields: the person, the
// contact details, and the papers.
func (a *app) identityFields(d *draft) {
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField("Title", d.title, "Mr.")
		a.smallField("First name", d.first, "First")
		a.smallField("Middle name", d.middle, "")
		a.smallField("Last name", d.last, "Last")
	})
	a.textField("Company", d.company, "Company", false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField("Email", d.email, "you@example.com")
		a.smallField("Phone", d.phone, "+1 555 0100")
	})
	a.textField("Username", d.userName, "Username", false)
	a.textField("Address", d.address1, "Street address", false)
	a.textField("Address 2", d.address2, "Apt, suite", false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField("City", d.city, "City")
		a.smallField("State", d.state, "State")
	})
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField("Postal code", d.postal, "00000")
		a.smallField("Country", d.country, "Country")
	})
	a.textField("SSN", d.ssn, "000-00-0000", false)
	ui.Row().Style(dlgRow).Children(func() {
		a.smallField("Passport number", d.passport, "Passport number")
		a.smallField("License number", d.lic, "License number")
	})
}

// sshFields are an SSH key's editable fields: the private key, the public
// key, and the fingerprint.
func (a *app) sshFields(d *draft) {
	ui.Column().Style(dlgField).Children(func() {
		ui.Text("Private key").Style(dlgLabel)
		ui.TextArea(d.priv).Placeholder("-----BEGIN OPENSSH PRIVATE KEY-----").Label("Private key").Style(dlgArea)
	})
	ui.Column().Style(dlgField).Children(func() {
		ui.Text("Public key").Style(dlgLabel)
		ui.TextArea(d.pub).Placeholder("ssh-ed25519 AAAA…").Label("Public key").Style(dlgArea)
	})
	a.textField("Fingerprint", d.fp, "SHA256:…", false)
}

// joinURIs writes a login's websites as one per line, as the form edits
// them.
func joinURIs(uris []vault.LoginURI) string {
	lines := make([]string, len(uris))
	for i, u := range uris {
		lines[i] = u.URI
	}
	return strings.Join(lines, "\n")
}

// parseURIs reads the websites the form holds, one URI per line, keeping
// the match of each line that was there before.
func parseURIs(text string, prev []vault.LoginURI) []vault.LoginURI {
	var out []vault.LoginURI
	seen := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		uri := strings.TrimSpace(line)
		if uri == "" || seen[uri] {
			continue
		}
		seen[uri] = true
		u := vault.LoginURI{URI: uri}
		for _, p := range prev {
			if p.URI == uri {
				u.Match = p.Match
				break
			}
		}
		out = append(out, u)
	}
	return out
}
