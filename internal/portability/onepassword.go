package portability

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strconv"
	"strings"
	"time"

	"vanguard/internal/vault"
)

/* 1Password CSV */

func parse1PasswordCSV(data []byte) (*ImportBundle, error) {
	clean := stripUTF8BOM(data)
	r := csv.NewReader(bytes.NewReader(clean))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	header, err := r.Read()
	if err != nil {
		return nil, ErrUnsupportedFormat
	}
	idx := headerIndexMap(header)
	if _, ok := idx["title"]; !ok {
		return nil, ErrUnsupportedFormat
	}

	bundle := &ImportBundle{Format: Format1PasswordCSV}
	seenFolders := map[string]bool{}

	for rowNum := 2; ; rowNum++ {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			bundle.Warnings = append(bundle.Warnings, ImportWarning{
				Row:     rowNum,
				Message: fmt.Sprintf("Skipped malformed CSV row: %v", err),
			})
			continue
		}
		if isEmptyCSVRecord(rec) {
			continue
		}

		title := strings.TrimSpace(csvCell(rec, idx, "title"))
		rawURL := strings.TrimSpace(csvCell(rec, idx, "url", "website"))
		username := csvCell(rec, idx, "username")
		password := csvCell(rec, idx, "password")
		totp := strings.TrimSpace(csvCell(rec, idx, "otpauth", "totp"))
		notes := csvCell(rec, idx, "notes")
		favRaw := strings.ToLower(strings.TrimSpace(csvCell(rec, idx, "favorite")))
		fav := favRaw == "1" || favRaw == "true" || favRaw == "yes"
		archivedRaw := strings.ToLower(strings.TrimSpace(csvCell(rec, idx, "archived")))
		if archivedRaw == "1" || archivedRaw == "true" || archivedRaw == "yes" {
			bundle.Warnings = append(bundle.Warnings, ImportWarning{
				Row:      rowNum,
				ItemName: title,
				Message:  "Skipped archived 1Password item",
			})
			continue
		}

		// Use first tag as folder path when present.
		folderPath := ""
		tagsRaw := strings.TrimSpace(csvCell(rec, idx, "tags"))
		if tagsRaw != "" {
			parts := strings.Split(tagsRaw, ",")
			if len(parts) > 0 {
				folderPath = normalizeFolderPath(parts[0])
				if folderPath != "" && !seenFolders[folderPath] {
					seenFolders[folderPath] = true
					bundle.Folders = append(bundle.Folders, folderPath)
				}
			}
		}

		rawType := strings.ToLower(strings.TrimSpace(csvCell(rec, idx, "type")))
		if rawType == "secure note" || rawType == "note" || (rawType == "" && username == "" && password == "" && rawURL == "" && totp == "" && notes != "") {
			c := vault.Cipher{
				Type:     vault.TypeNote,
				Name:     fallbackItemName(title, "", ""),
				Notes:    notes,
				Favorite: fav,
			}
			bundle.Items = append(bundle.Items, ImportItem{Cipher: c, FolderPath: folderPath})
			continue
		}

		l := &vault.Login{
			Username: username,
			Password: password,
			TOTP:     totp,
		}
		var firstURI string
		for _, u := range splitCSVURIs(rawURL) {
			if firstURI == "" {
				firstURI = u
			}
			l.URIs = append(l.URIs, vault.LoginURI{URI: u})
		}

		c := vault.Cipher{
			Type:     vault.TypeLogin,
			Name:     fallbackItemName(title, firstURI, username),
			Notes:    notes,
			Favorite: fav,
			Login:    l,
		}
		bundle.Items = append(bundle.Items, ImportItem{Cipher: c, FolderPath: folderPath})
	}

	if len(bundle.Items) == 0 {
		return nil, ErrEmptyImport
	}
	return bundle, nil
}

/* 1Password .1pux (ZIP containing export.data JSON) */

type onepuxRoot struct {
	Accounts []onepuxAccount `json:"accounts"`
}

type onepuxAccount struct {
	Vaults []onepuxVault `json:"vaults"`
}

type onepuxVault struct {
	Attrs struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"attrs"`
	Items []onepuxItem `json:"items"`
}

type onepuxItem struct {
	UUID         string `json:"uuid"`
	FavIndex     int    `json:"favIndex"`
	State        string `json:"state"`
	CategoryUUID string `json:"categoryUuid"`
	Overview     struct {
		Title string `json:"title"`
		URL   string `json:"url"`
		URLs  []struct {
			Label string `json:"label"`
			URL   string `json:"url"`
		} `json:"urls"`
		Tags []string `json:"tags"`
	} `json:"overview"`
	Details struct {
		NotesPlain  string             `json:"notesPlain"`
		Password    string             `json:"password"`
		LoginFields []onepuxLoginField `json:"loginFields"`
		Sections    []onepuxSection    `json:"sections"`
		Document    *json.RawMessage   `json:"documentAttributes"`
	} `json:"details"`
}

type onepuxLoginField struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Value       string `json:"value"`
	FieldType   string `json:"fieldType"`
	Designation string `json:"designation"`
}

type onepuxSection struct {
	Title  string               `json:"title"`
	Name   string               `json:"name"`
	Fields []onepuxSectionField `json:"fields"`
}

type onepuxSectionField struct {
	ID    string          `json:"id"`
	Title string          `json:"title"`
	Value json.RawMessage `json:"value"`
}

// 1Password category UUID constants.
const (
	opCatLogin      = "001"
	opCatCreditCard = "002"
	opCatSecureNote = "003"
	opCatIdentity   = "004"
	opCatPassword   = "005"
	opCatDocument   = "006"
	opCatSSHKey     = "114"

	opCatBankAccount    = "101"
	opCatDriversLicense = "103"
	opCatPassport       = "106"
)

func parse1PUX(data []byte) (*ImportBundle, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: invalid .1pux archive", ErrUnsupportedFormat)
	}

	var exportFile *zip.File
	filesByDocID := map[string]*zip.File{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := strings.TrimPrefix(path.Clean(strings.ReplaceAll(f.Name, "\\", "/")), "./")
		if path.Base(clean) == "export.data" {
			exportFile = f
			continue
		}
		if strings.HasPrefix(clean, "files/") {
			base := path.Base(clean)
			docID := base
			if idx := strings.Index(base, "__"); idx > 0 {
				docID = base[:idx]
			}
			filesByDocID[docID] = f
		}
	}
	if exportFile == nil {
		return nil, fmt.Errorf("%w: missing export.data in .1pux archive", ErrUnsupportedFormat)
	}

	rc, err := exportFile.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	rawJSON, err := io.ReadAll(io.LimitReader(rc, MaxImportFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(rawJSON) > MaxImportFileBytes {
		return nil, ErrFileTooLarge
	}

	var root onepuxRoot
	if err := json.Unmarshal(rawJSON, &root); err != nil {
		return nil, fmt.Errorf("%w: invalid export.data JSON", ErrUnsupportedFormat)
	}

	bundle := &ImportBundle{Format: Format1Password1PUX}
	seenFolders := map[string]bool{}
	itemIdx := 0

	for _, acc := range root.Accounts {
		multiVault := len(acc.Vaults) > 1
		for _, vlt := range acc.Vaults {
			vaultFolder := ""
			if multiVault {
				vaultFolder = normalizeFolderPath(vlt.Attrs.Name)
			}
			for _, it := range vlt.Items {
				itemIdx++
				if strings.EqualFold(it.State, "archived") {
					bundle.Warnings = append(bundle.Warnings, ImportWarning{
						Row:      itemIdx,
						ItemName: it.Overview.Title,
						Message:  "Skipped archived 1Password item",
					})
					continue
				}

				folderPath := vaultFolder
				if len(it.Overview.Tags) > 0 {
					tagPath := normalizeFolderPath(it.Overview.Tags[0])
					if tagPath != "" {
						if folderPath != "" {
							folderPath = folderPath + "/" + tagPath
						} else {
							folderPath = tagPath
						}
					}
				}
				if folderPath != "" && !seenFolders[folderPath] {
					seenFolders[folderPath] = true
					bundle.Folders = append(bundle.Folders, folderPath)
				}

				c, atts, warnings := convert1PUXItem(itemIdx, it, filesByDocID)
				bundle.Warnings = append(bundle.Warnings, warnings...)
				bundle.Items = append(bundle.Items, ImportItem{
					Cipher:      c,
					FolderPath:  folderPath,
					Attachments: atts,
				})
			}
		}
	}

	if len(bundle.Items) == 0 {
		return nil, ErrEmptyImport
	}
	return bundle, nil
}

type onepuxConverter struct {
	row          int
	it           onepuxItem
	filesByDocID map[string]*zip.File
	base         vault.Cipher
	atts         []ImportAttachment
	warnings     []ImportWarning
}

func (c *onepuxConverter) extractDoc(docID, fileName string) bool {
	if docID == "" || c.filesByDocID == nil {
		return false
	}
	zf, ok := c.filesByDocID[docID]
	if !ok {
		return false
	}
	b, err := readZipEntryBounded(zf, MaxImportFileBytes)
	if err != nil {
		return false
	}
	if strings.TrimSpace(fileName) == "" {
		fileName = path.Base(zf.Name)
		if idx := strings.Index(fileName, "__"); idx > 0 && idx+2 < len(fileName) {
			fileName = fileName[idx+2:]
		}
	}
	c.atts = append(c.atts, ImportAttachment{FileName: fileName, Data: b})
	return true
}

func (c *onepuxConverter) warnMissingAttachment(title string) {
	c.warnings = append(c.warnings, ImportWarning{
		Row:      c.row,
		ItemName: c.base.Name,
		Message:  fmt.Sprintf("Attachment %q was not found in .1pux archive", title),
	})
}

func (c *onepuxConverter) tryExtractFieldFile(f onepuxSectionField, warnMissing bool) {
	if docID, fn, isFile := decode1PUXFileRef(f.Value); isFile {
		if !c.extractDoc(docID, fn) && warnMissing {
			c.warnMissingAttachment(f.Title)
		}
	}
}

func (c *onepuxConverter) convertLogin() {
	c.base.Type = vault.TypeLogin
	l := &vault.Login{}
	if c.it.Details.Password != "" {
		l.Password = c.it.Details.Password
	}
	for _, lf := range c.it.Details.LoginFields {
		switch strings.ToLower(lf.Designation) {
		case "username":
			if l.Username == "" {
				l.Username = lf.Value
			}
		case "password":
			if l.Password == "" {
				l.Password = lf.Value
			}
		default:
			if lf.Value != "" && (lf.Name != "" || lf.ID != "") {
				ft := vault.FieldText
				if strings.EqualFold(lf.FieldType, "P") {
					ft = vault.FieldHidden
				}
				name := lf.Name
				if name == "" {
					name = lf.ID
				}
				c.base.Fields = append(c.base.Fields, vault.Field{Name: name, Value: lf.Value, Type: ft})
			}
		}
	}
	seenURI := map[string]bool{}
	addURI := func(u string) {
		u = strings.TrimSpace(u)
		if u == "" || seenURI[u] {
			return
		}
		seenURI[u] = true
		l.URIs = append(l.URIs, vault.LoginURI{URI: u})
	}
	addURI(c.it.Overview.URL)
	for _, u := range c.it.Overview.URLs {
		addURI(u.URL)
	}

	for _, sec := range c.it.Details.Sections {
		for _, f := range sec.Fields {
			val, kind, ok := decode1PUXFieldValue(f.Value)
			if !ok {
				c.tryExtractFieldFile(f, true)
				continue
			}
			if kind == "totp" && l.TOTP == "" {
				l.TOTP = val
				continue
			}
			c.base.Fields = append(c.base.Fields, make1PUXCustomField(f.Title, f.ID, val, kind))
		}
	}
	var firstURI string
	if len(l.URIs) > 0 {
		firstURI = l.URIs[0].URI
	}
	c.base.Name = fallbackItemName(c.base.Name, firstURI, l.Username)
	c.base.Login = l
}

func (c *onepuxConverter) convertCard() {
	c.base.Type = vault.TypeCard
	card := &vault.Card{}
	for _, sec := range c.it.Details.Sections {
		for _, f := range sec.Fields {
			val, kind, ok := decode1PUXFieldValue(f.Value)
			if !ok {
				continue
			}
			switch strings.ToLower(f.ID) {
			case "cardholder":
				card.CardholderName = val
			case "type":
				card.Brand = val
			case "ccnum":
				card.Number = val
			case "cvv":
				card.Code = val
			case "expiry":
				m, y := split1PUXMonthYear(val)
				card.ExpMonth, card.ExpYear = m, y
			default:
				switch kind {
				case "creditCardNumber":
					if card.Number == "" {
						card.Number = val
					}
				case "creditCardType":
					if card.Brand == "" {
						card.Brand = val
					}
				case "monthYear":
					if card.ExpYear == "" {
						card.ExpMonth, card.ExpYear = split1PUXMonthYear(val)
					}
				default:
					c.base.Fields = append(c.base.Fields, make1PUXCustomField(f.Title, f.ID, val, kind))
				}
			}
		}
	}
	c.base.Name = fallbackItemName(c.base.Name, "", card.CardholderName)
	c.base.Card = card
}

func (c *onepuxConverter) convertIdentity() {
	c.base.Type = vault.TypeIdentity
	id := &vault.Identity{}
	for _, sec := range c.it.Details.Sections {
		for _, f := range sec.Fields {
			if addr, ok := decode1PUXAddress(f.Value); ok {
				if id.Address1 == "" {
					id.Address1 = addr.Street
				}
				if id.City == "" {
					id.City = addr.City
				}
				if id.State == "" {
					id.State = addr.State
				}
				if id.PostalCode == "" {
					id.PostalCode = addr.Zip
				}
				if id.Country == "" {
					id.Country = addr.Country
				}
				continue
			}
			val, kind, ok := decode1PUXFieldValue(f.Value)
			if !ok {
				continue
			}
			switch strings.ToLower(f.ID) {
			case "firstname":
				id.FirstName = val
			case "initial", "middlename":
				id.MiddleName = val
			case "lastname":
				id.LastName = val
			case "company":
				id.Company = val
			case "email":
				id.Email = val
			case "defphone", "cellphone", "homephone", "busphone":
				if id.Phone == "" {
					id.Phone = val
				}
			case "username":
				id.Username = val
			case "number":
				switch title := strings.ToLower(f.Title); {
				case strings.Contains(title, "passport"):
					id.PassportNumber = val
				case strings.Contains(title, "license"):
					id.LicenseNumber = val
				default:
					c.base.Fields = append(c.base.Fields, make1PUXCustomField(f.Title, f.ID, val, kind))
				}
			case "ssn", "socialsecuritynumber":
				id.SSN = val
			default:
				c.base.Fields = append(c.base.Fields, make1PUXCustomField(f.Title, f.ID, val, kind))
			}
		}
	}
	c.base.Name = fallbackItemName(c.base.Name, "", strings.TrimSpace(id.FirstName+" "+id.LastName))
	c.base.Identity = id
}

func (c *onepuxConverter) convertSSHKey() {
	c.base.Type = vault.TypeSSHKey
	sk := &vault.SSHKey{}
	for _, sec := range c.it.Details.Sections {
		for _, f := range sec.Fields {
			if keyObj, ok := decode1PUXSSHKey(f.Value); ok {
				if sk.PrivateKey == "" {
					sk.PrivateKey = keyObj.PrivateKey
				}
				if sk.PublicKey == "" {
					sk.PublicKey = keyObj.PublicKey
				}
				if sk.KeyFingerprint == "" {
					sk.KeyFingerprint = keyObj.Fingerprint
				}
				continue
			}
			val, kind, ok := decode1PUXFieldValue(f.Value)
			if !ok {
				continue
			}
			switch strings.ToLower(f.ID) {
			case "private_key":
				sk.PrivateKey = val
			case "public_key":
				sk.PublicKey = val
			case "fingerprint":
				sk.KeyFingerprint = val
			default:
				c.base.Fields = append(c.base.Fields, make1PUXCustomField(f.Title, f.ID, val, kind))
			}
		}
	}
	c.base.Name = fallbackItemName(c.base.Name, "", "")
	c.base.SSHKey = sk
}

func (c *onepuxConverter) convertBankAccount() {
	c.base.Type = vault.TypeBankAccount
	b := &vault.BankAccount{}
	for _, sec := range c.it.Details.Sections {
		for _, f := range sec.Fields {
			val, kind, ok := decode1PUXFieldValue(f.Value)
			if !ok {
				c.tryExtractFieldFile(f, true)
				continue
			}
			switch strings.ToLower(strings.TrimSpace(f.ID)) {
			case "bankname":
				b.BankName = val
			case "owner":
				b.NameOnAccount = val
			case "accounttype":
				b.AccountType = normalize1PUXBankAccountType(val)
			case "accountno":
				b.AccountNumber = val
			case "routingno":
				b.RoutingNumber = val
			case "swift":
				b.SwiftCode = val
			case "iban":
				b.IBAN = val
			case "telephonepin":
				b.PIN = val
			case "branchphone":
				b.BankContactPhone = val
			default:
				c.base.Fields = append(c.base.Fields, make1PUXCustomField(f.Title, f.ID, val, kind))
				c.warnings = append(c.warnings, ImportWarning{
					Row: c.row, ItemName: c.base.Name,
					Message: fmt.Sprintf("Unsupported 1Password bank account field %q was kept as a custom field", f.Title),
				})
			}
		}
	}
	c.base.Name = fallbackItemName(c.base.Name, "", b.NameOnAccount)
	c.base.BankAccount = b
}

func (c *onepuxConverter) convertDriversLicense() {
	c.base.Type = vault.TypeDriversLicense
	d := &vault.DriversLicense{}
	for _, sec := range c.it.Details.Sections {
		for _, f := range sec.Fields {
			val, kind, ok := decode1PUXFieldValue(f.Value)
			if !ok {
				c.tryExtractFieldFile(f, true)
				continue
			}
			switch strings.ToLower(strings.TrimSpace(f.ID)) {
			case "fullname":
				d.FirstName, d.MiddleName, d.LastName = split1PUXPersonName(val)
			case "number":
				d.LicenseNumber = val
			case "birthdate":
				d.DateOfBirth = format1PUXDate(val, kind)
			case "class":
				d.LicenseClass = val
			case "country":
				d.IssuingCountry = val
			case "state":
				d.IssuingState = val
			case "issue_date":
				d.IssueDate = format1PUXDate(val, kind)
			case "expiry_date":
				d.ExpirationDate = format1PUXDate(val, kind)
			case "issuing_authority":
				d.IssuingAuthority = val
			default:
				c.base.Fields = append(c.base.Fields, make1PUXCustomField(f.Title, f.ID, val, kind))
				c.warnings = append(c.warnings, ImportWarning{
					Row: c.row, ItemName: c.base.Name,
					Message: fmt.Sprintf("Unsupported 1Password driver's license field %q was kept as a custom field", f.Title),
				})
			}
		}
	}
	c.base.Name = fallbackItemName(c.base.Name, "", strings.TrimSpace(d.FirstName+" "+d.LastName))
	c.base.DriversLicense = d
}

func (c *onepuxConverter) convertPassport() {
	c.base.Type = vault.TypePassport
	p := &vault.Passport{}
	for _, sec := range c.it.Details.Sections {
		for _, f := range sec.Fields {
			val, kind, ok := decode1PUXFieldValue(f.Value)
			if !ok {
				c.tryExtractFieldFile(f, true)
				continue
			}
			switch strings.ToLower(strings.TrimSpace(f.ID)) {
			case "type":
				p.PassportType = val
			case "issuing_country":
				p.IssuingCountry = val
			case "number":
				p.PassportNumber = val
			case "fullname":
				first, middle, last := split1PUXPersonName(val)
				p.GivenName = strings.TrimSpace(first + " " + middle)
				p.Surname = last
			case "sex":
				p.Sex = val
			case "nationality":
				p.Nationality = val
			case "issuing_authority":
				p.IssuingAuthority = val
			case "birthdate":
				p.DateOfBirth = format1PUXDate(val, kind)
			case "birthplace":
				p.BirthPlace = val
			case "issue_date":
				p.IssueDate = format1PUXDate(val, kind)
			case "expiry_date":
				p.ExpirationDate = format1PUXDate(val, kind)
			default:
				c.base.Fields = append(c.base.Fields, make1PUXCustomField(f.Title, f.ID, val, kind))
				c.warnings = append(c.warnings, ImportWarning{
					Row: c.row, ItemName: c.base.Name,
					Message: fmt.Sprintf("Unsupported 1Password passport field %q was kept as a custom field", f.Title),
				})
			}
		}
	}
	c.base.Name = fallbackItemName(c.base.Name, "", strings.TrimSpace(p.GivenName+" "+p.Surname))
	c.base.Passport = p
}

func (c *onepuxConverter) convertFallbackNote() {
	c.base.Type = vault.TypeNote
	if c.it.CategoryUUID != opCatSecureNote && c.it.CategoryUUID != "" {
		if c.it.CategoryUUID == opCatDocument || c.it.Details.Document != nil {
			if len(c.atts) == 0 {
				c.warnings = append(c.warnings, ImportWarning{
					Row:      c.row,
					ItemName: c.base.Name,
					Message:  "Document item imported as secure note (no attached file found)",
				})
			}
		} else {
			c.warnings = append(c.warnings, ImportWarning{
				Row:      c.row,
				ItemName: c.base.Name,
				Message:  fmt.Sprintf("1Password category %s converted to secure note", c.it.CategoryUUID),
			})
		}
	}
	for _, sec := range c.it.Details.Sections {
		for _, f := range sec.Fields {
			val, kind, ok := decode1PUXFieldValue(f.Value)
			if !ok {
				c.tryExtractFieldFile(f, false)
				continue
			}
			c.base.Fields = append(c.base.Fields, make1PUXCustomField(f.Title, f.ID, val, kind))
		}
	}
	c.base.Name = fallbackItemName(c.base.Name, "", "")
}

func convert1PUXItem(row int, it onepuxItem, filesByDocID map[string]*zip.File) (vault.Cipher, []ImportAttachment, []ImportWarning) {
	c := &onepuxConverter{
		row:          row,
		it:           it,
		filesByDocID: filesByDocID,
		base: vault.Cipher{
			Name:     strings.TrimSpace(it.Overview.Title),
			Notes:    it.Details.NotesPlain,
			Favorite: it.FavIndex > 0,
		},
	}
	if it.Details.Document != nil && len(*it.Details.Document) > 0 {
		var docMeta struct {
			DocumentID string `json:"documentId"`
			FileName   string `json:"fileName"`
		}
		if json.Unmarshal(*it.Details.Document, &docMeta) == nil && docMeta.DocumentID != "" {
			c.extractDoc(docMeta.DocumentID, docMeta.FileName)
		}
	}

	switch it.CategoryUUID {
	case opCatLogin, opCatPassword:
		c.convertLogin()
	case opCatCreditCard:
		c.convertCard()
	case opCatIdentity:
		c.convertIdentity()
	case opCatSSHKey:
		c.convertSSHKey()
	case opCatBankAccount:
		c.convertBankAccount()
	case opCatDriversLicense:
		c.convertDriversLicense()
	case opCatPassport:
		c.convertPassport()
	default:
		c.convertFallbackNote()
	}

	return c.base, c.atts, c.warnings
}

func make1PUXCustomField(title, id, val, kind string) vault.Field {
	name := strings.TrimSpace(title)
	if name == "" {
		name = strings.TrimSpace(id)
	}
	ft := vault.FieldText
	if kind == "concealed" {
		ft = vault.FieldHidden
	}
	return vault.Field{Name: name, Value: val, Type: ft}
}

type onepuxAddr struct {
	Street  string `json:"street"`
	City    string `json:"city"`
	State   string `json:"state"`
	Zip     string `json:"zip"`
	Country string `json:"country"`
}

func decode1PUXAddress(raw json.RawMessage) (onepuxAddr, bool) {
	if len(raw) == 0 {
		return onepuxAddr{}, false
	}
	var wrap struct {
		Address *onepuxAddr `json:"address"`
	}
	if json.Unmarshal(raw, &wrap) != nil || wrap.Address == nil {
		return onepuxAddr{}, false
	}
	return *wrap.Address, true
}

type onepuxSSHKeyVal struct {
	PrivateKey  string
	PublicKey   string
	Fingerprint string
}

func decode1PUXSSHKey(raw json.RawMessage) (onepuxSSHKeyVal, bool) {
	if len(raw) == 0 {
		return onepuxSSHKeyVal{}, false
	}
	var wrap struct {
		SSHKey json.RawMessage `json:"sshKey"`
	}
	if json.Unmarshal(raw, &wrap) != nil || len(wrap.SSHKey) == 0 {
		return onepuxSSHKeyVal{}, false
	}
	// Can be either a plain PEM string or an object {privateKey, metadata: {publicKey, fingerprint}}.
	var plain string
	if json.Unmarshal(wrap.SSHKey, &plain) == nil && plain != "" {
		return onepuxSSHKeyVal{PrivateKey: plain}, true
	}
	var obj struct {
		PrivateKey string `json:"privateKey"`
		Metadata   struct {
			PrivateKey  string `json:"privateKey"`
			PublicKey   string `json:"publicKey"`
			Fingerprint string `json:"fingerprint"`
		} `json:"metadata"`
	}
	if json.Unmarshal(wrap.SSHKey, &obj) == nil {
		pk := obj.PrivateKey
		if pk == "" {
			pk = obj.Metadata.PrivateKey
		}
		if pk != "" || obj.Metadata.PublicKey != "" {
			return onepuxSSHKeyVal{
				PrivateKey:  pk,
				PublicKey:   obj.Metadata.PublicKey,
				Fingerprint: obj.Metadata.Fingerprint,
			}, true
		}
	}
	return onepuxSSHKeyVal{}, false
}

func decode1PUXFileRef(raw json.RawMessage) (docID, fileName string, ok bool) {
	if len(raw) == 0 {
		return "", "", false
	}
	var wrap struct {
		File *struct {
			DocumentID string `json:"documentId"`
			FileName   string `json:"fileName"`
		} `json:"file"`
	}
	if json.Unmarshal(raw, &wrap) != nil || wrap.File == nil {
		return "", "", false
	}
	return wrap.File.DocumentID, wrap.File.FileName, true
}

func decode1PUXFieldValue(raw json.RawMessage) (val string, kind string, ok bool) {
	if len(raw) == 0 {
		return "", "", false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || len(m) == 0 {
		return "", "", false
	}
	for k, v := range m {
		if k == "file" || k == "address" || k == "reference" {
			return "", k, false
		}
		var s string
		if json.Unmarshal(v, &s) == nil {
			if strings.TrimSpace(s) == "" {
				return "", k, false
			}
			return s, k, true
		}
		var n int64
		if json.Unmarshal(v, &n) == nil && n != 0 {
			return strconv.FormatInt(n, 10), k, true
		}
	}
	return "", "", false
}

// split1PUXMonthYear converts YYYYMM (e.g. "202812") or "MM/YYYY" into (month, year).
func split1PUXMonthYear(raw string) (month, year string) {
	s := strings.TrimSpace(raw)
	if len(s) == 6 {
		if _, err := strconv.Atoi(s); err == nil {
			m, _ := strconv.Atoi(s[4:6])
			if m >= 1 && m <= 12 {
				return strconv.Itoa(m), s[:4]
			}
		}
	}
	if parts := strings.Split(s, "/"); len(parts) == 2 {
		return strings.TrimLeft(strings.TrimSpace(parts[0]), "0"), strings.TrimSpace(parts[1])
	}
	return "", s
}

// split1PUXPersonName splits a single full-name field as 1Password
// stores it: first word as the given name, a middle word when there are
// three or more, and the remaining words as the family name.
func split1PUXPersonName(full string) (first, middle, last string) {
	parts := strings.Fields(strings.TrimSpace(full))
	switch len(parts) {
	case 0:
		return "", "", ""
	case 1:
		return parts[0], "", ""
	case 2:
		return parts[0], "", parts[1]
	default:
		return parts[0], parts[1], strings.Join(parts[2:], " ")
	}
}

// normalize1PUXBankAccountType maps 1Password's account type labels
// to the camelCase values Bitwarden stores for a bank account.
func normalize1PUXBankAccountType(v string) string {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "checking":
		return "checking"
	case "savings":
		return "savings"
	case "certificateofdeposit", "certificate of deposit":
		return "certificateOfDeposit"
	case "lineofcredit", "line of credit":
		return "lineOfCredit"
	case "investmentbrokerage", "investment brokerage":
		return "investmentBrokerage"
	case "moneymarket", "money market":
		return "moneyMarket"
	}
	return "other"
}

// format1PUXDate turns an 1Password date field into the YYYY-MM-DD
// string Bitwarden stores in dedicated item types: an epoch-seconds date is
// read in UTC, and a month/year pair becomes the last day of that month.
func format1PUXDate(val, kind string) string {
	switch kind {
	case "date":
		secs, err := strconv.ParseInt(strings.TrimSpace(val), 10, 64)
		if err != nil {
			return strings.TrimSpace(val)
		}
		return time.Unix(secs, 0).UTC().Format("2006-01-02")
	case "monthYear":
		s := strings.TrimSpace(val)
		if len(s) == 6 {
			year, errY := strconv.Atoi(s[:4])
			month, errM := strconv.Atoi(s[4:6])
			if errY == nil && errM == nil && month >= 1 && month <= 12 {
				last := time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.UTC)
				return last.Format("2006-01-02")
			}
		}
		monthStr, yearStr := split1PUXMonthYear(val)
		if monthStr == "" || yearStr == "" {
			return s
		}
		m, errM := strconv.Atoi(monthStr)
		y, errY := strconv.Atoi(yearStr)
		if errM != nil || errY != nil {
			return s
		}
		last := time.Date(y, time.Month(m)+1, 0, 0, 0, 0, 0, time.UTC)
		return last.Format("2006-01-02")
	}
	return strings.TrimSpace(val)
}
