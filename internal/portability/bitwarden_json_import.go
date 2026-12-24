package portability

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

func parseBitwardenJSON(data []byte, opts ParseOptions) (*ImportBundle, error) {
	clean := bytes.TrimSpace(stripUTF8BOM(data))
	var probe struct {
		Encrypted         bool `json:"encrypted"`
		PasswordProtected bool `json:"passwordProtected"`
	}
	if err := json.Unmarshal(clean, &probe); err != nil {
		return nil, fmt.Errorf("%w: invalid JSON", ErrUnsupportedFormat)
	}

	if probe.Encrypted {
		if probe.PasswordProtected {
			return parseBitwardenPasswordEncryptedJSON(clean, opts.Password)
		}
		return parseBitwardenAccountEncryptedJSON(clean, opts.DecryptWithAccount)
	}

	var doc bwPlainDoc
	if err := json.Unmarshal(clean, &doc); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnsupportedFormat, err)
	}
	return convertPlainBWDoc(doc, FormatBitwardenJSON, false, false)
}

func parseBitwardenPasswordEncryptedJSON(data []byte, password string) (*ImportBundle, error) {
	var doc bwEncryptedDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnsupportedFormat, err)
	}
	if doc.Salt == "" || doc.Data == "" {
		return nil, ErrUnsupportedFormat
	}
	if password == "" {
		return nil, ErrPasswordRequired
	}

	kdf := crypto.KDFParams{
		Type:       doc.KDFType,
		Iterations: doc.KDFIterations,
	}
	if doc.KDFMemory != nil {
		kdf.Memory = *doc.KDFMemory
	}
	if doc.KDFParallelism != nil {
		kdf.Parallelism = *doc.KDFParallelism
	}
	encKey, macKey, err := deriveExportKey(password, doc.Salt, kdf)
	if err != nil {
		return nil, err
	}
	defer clear(encKey)
	defer clear(macKey)

	if doc.EncKeyValidation != "" {
		if _, err := crypto.DecryptString(doc.EncKeyValidation, encKey, macKey); err != nil {
			return nil, ErrWrongPassword
		}
	}
	plainBytes, err := crypto.DecryptBytes(doc.Data, encKey, macKey)
	if err != nil {
		return nil, ErrWrongPassword
	}
	defer clear(plainBytes)

	var plainDoc bwPlainDoc
	if err := json.Unmarshal(plainBytes, &plainDoc); err != nil {
		return nil, fmt.Errorf("decrypted export payload is invalid JSON: %w", err)
	}
	return convertPlainBWDoc(plainDoc, FormatBitwardenEncryptedJSON, true, true)
}

func parseBitwardenAccountEncryptedJSON(data []byte, decFn func(string) (string, error)) (*ImportBundle, error) {
	var doc bwEncryptedDoc
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrUnsupportedFormat, err)
	}
	if decFn == nil {
		return nil, ErrAccountKeyMismatch
	}
	if doc.EncKeyValidation != "" {
		if _, err := decFn(doc.EncKeyValidation); err != nil {
			return nil, ErrAccountKeyMismatch
		}
	}

	decOpt := func(p *string) (*string, error) {
		if p == nil || *p == "" {
			return nil, nil
		}
		v, err := decFn(*p)
		if err != nil {
			return nil, err
		}
		return &v, nil
	}

	plainDoc := bwPlainDoc{
		Encrypted: false,
		Folders:   make([]bwExportFolder, 0, len(doc.Folders)),
		Items:     make([]bwExportItem, 0, len(doc.Items)),
	}
	for _, f := range doc.Folders {
		name, err := decFn(f.Name)
		if err != nil {
			return nil, ErrAccountKeyMismatch
		}
		plainDoc.Folders = append(plainDoc.Folders, bwExportFolder{ID: f.ID, Name: name})
	}
	for _, it := range doc.Items {
		if it.OrganizationID != nil && *it.OrganizationID != "" {
			continue
		}
		out := bwExportItem{
			ID:           it.ID,
			FolderID:     it.FolderID,
			Type:         it.Type,
			Reprompt:     it.Reprompt,
			Favorite:     it.Favorite,
			ArchivedDate: it.ArchivedDate,
		}
		var err error
		if out.Name, err = decFn(it.Name); err != nil {
			return nil, ErrAccountKeyMismatch
		}
		if out.Notes, err = decOpt(it.Notes); err != nil {
			return nil, ErrAccountKeyMismatch
		}
		for _, f := range it.Fields {
			fn, err := decFn(f.Name)
			if err != nil {
				return nil, ErrAccountKeyMismatch
			}
			fv, err := decOpt(f.Value)
			if err != nil {
				return nil, ErrAccountKeyMismatch
			}
			var linkedID *int
			if f.LinkedID != nil {
				v := *f.LinkedID
				linkedID = &v
			}
			out.Fields = append(out.Fields, bwExportField{Name: fn, Value: fv, Type: f.Type, LinkedID: linkedID})
		}
		for _, ph := range it.PasswordHistory {
			pw, err := decFn(ph.Password)
			if err != nil {
				return nil, ErrAccountKeyMismatch
			}
			out.PasswordHistory = append(out.PasswordHistory, bwExportPasswordHistory{
				Password:     pw,
				LastUsedDate: ph.LastUsedDate,
			})
		}
		if it.Login != nil {
			l := &bwExportLogin{}
			if l.Username, err = decOpt(it.Login.Username); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if l.Password, err = decOpt(it.Login.Password); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if l.TOTP, err = decOpt(it.Login.TOTP); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			for _, u := range it.Login.URIs {
				du, err := decFn(u.URI)
				if err != nil {
					return nil, ErrAccountKeyMismatch
				}
				l.URIs = append(l.URIs, bwExportURI{URI: du, Match: u.Match})
			}
			out.Login = l
		}
		if it.SecureNote != nil {
			out.SecureNote = &bwExportSecureNote{Type: it.SecureNote.Type}
		}
		if it.Card != nil {
			k := &bwExportCard{}
			if k.CardholderName, err = decOpt(it.Card.CardholderName); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if k.Brand, err = decOpt(it.Card.Brand); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if k.Number, err = decOpt(it.Card.Number); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if k.ExpMonth, err = decOpt(it.Card.ExpMonth); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if k.ExpYear, err = decOpt(it.Card.ExpYear); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if k.Code, err = decOpt(it.Card.Code); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			out.Card = k
		}
		if it.Identity != nil {
			src := it.Identity
			dst := &bwExportIdentity{}
			pairs := []struct {
				dst **string
				src *string
			}{
				{&dst.Title, src.Title}, {&dst.FirstName, src.FirstName}, {&dst.MiddleName, src.MiddleName},
				{&dst.LastName, src.LastName}, {&dst.Address1, src.Address1}, {&dst.Address2, src.Address2},
				{&dst.Address3, src.Address3}, {&dst.City, src.City}, {&dst.State, src.State},
				{&dst.PostalCode, src.PostalCode}, {&dst.Country, src.Country}, {&dst.Company, src.Company},
				{&dst.Email, src.Email}, {&dst.Phone, src.Phone}, {&dst.SSN, src.SSN},
				{&dst.Username, src.Username}, {&dst.PassportNumber, src.PassportNumber}, {&dst.LicenseNumber, src.LicenseNumber},
			}
			for _, p := range pairs {
				v, err := decOpt(p.src)
				if err != nil {
					return nil, ErrAccountKeyMismatch
				}
				*p.dst = v
			}
			out.Identity = dst
		}
		if it.SSHKey != nil {
			sk := &bwExportSSHKey{}
			if sk.PrivateKey, err = decOpt(it.SSHKey.PrivateKey); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if sk.PublicKey, err = decOpt(it.SSHKey.PublicKey); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			if sk.KeyFingerprint, err = decOpt(it.SSHKey.KeyFingerprint); err != nil {
				return nil, ErrAccountKeyMismatch
			}
			out.SSHKey = sk
		}
		if it.BankAccount != nil {
			src, dst := it.BankAccount, &bwExportBankAccount{}
			for _, pair := range []struct {
				dst **string
				src *string
			}{
				{&dst.BankName, src.BankName}, {&dst.NameOnAccount, src.NameOnAccount},
				{&dst.AccountType, src.AccountType}, {&dst.AccountNumber, src.AccountNumber},
				{&dst.RoutingNumber, src.RoutingNumber}, {&dst.BranchNumber, src.BranchNumber},
				{&dst.PIN, src.PIN}, {&dst.SwiftCode, src.SwiftCode},
				{&dst.IBAN, src.IBAN}, {&dst.BankContactPhone, src.BankContactPhone},
			} {
				if *pair.dst, err = decOpt(pair.src); err != nil {
					return nil, ErrAccountKeyMismatch
				}
			}
			// Carry the source payload's keys so unknown-field warnings still
			// fire for account-key-encrypted exports.
			dst.raw = src.raw
			out.BankAccount = dst
		}
		if it.DriversLicense != nil {
			src, dst := it.DriversLicense, &bwExportDriversLicense{}
			for _, pair := range []struct {
				dst **string
				src *string
			}{
				{&dst.FirstName, src.FirstName}, {&dst.MiddleName, src.MiddleName},
				{&dst.LastName, src.LastName}, {&dst.DateOfBirth, src.DateOfBirth},
				{&dst.LicenseNumber, src.LicenseNumber}, {&dst.IssuingCountry, src.IssuingCountry},
				{&dst.IssuingState, src.IssuingState}, {&dst.IssueDate, src.IssueDate},
				{&dst.ExpirationDate, src.ExpirationDate}, {&dst.IssuingAuthority, src.IssuingAuthority},
				{&dst.LicenseClass, src.LicenseClass},
			} {
				if *pair.dst, err = decOpt(pair.src); err != nil {
					return nil, ErrAccountKeyMismatch
				}
			}
			dst.raw = src.raw
			out.DriversLicense = dst
		}
		if it.Passport != nil {
			src, dst := it.Passport, &bwExportPassport{}
			for _, pair := range []struct {
				dst **string
				src *string
			}{
				{&dst.Surname, src.Surname}, {&dst.GivenName, src.GivenName},
				{&dst.DateOfBirth, src.DateOfBirth}, {&dst.Sex, src.Sex},
				{&dst.BirthPlace, src.BirthPlace}, {&dst.Nationality, src.Nationality},
				{&dst.IssuingCountry, src.IssuingCountry}, {&dst.PassportNumber, src.PassportNumber},
				{&dst.PassportType, src.PassportType},
				{&dst.NationalIdentificationNumber, src.NationalIdentificationNumber},
				{&dst.IssuingAuthority, src.IssuingAuthority}, {&dst.IssueDate, src.IssueDate},
				{&dst.ExpirationDate, src.ExpirationDate},
			} {
				if *pair.dst, err = decOpt(pair.src); err != nil {
					return nil, ErrAccountKeyMismatch
				}
			}
			dst.raw = src.raw
			out.Passport = dst
		}
		plainDoc.Items = append(plainDoc.Items, out)
	}

	return convertPlainBWDoc(plainDoc, FormatBitwardenEncryptedJSON, true, false)
}

func convertPlainBWDoc(doc bwPlainDoc, format Format, encrypted, passwordProtected bool) (*ImportBundle, error) {
	bundle := &ImportBundle{
		Format:            format,
		Encrypted:         encrypted,
		PasswordProtected: passwordProtected,
	}

	folderByID := make(map[string]string, len(doc.Folders))
	seenFolders := make(map[string]bool, len(doc.Folders))
	for _, f := range doc.Folders {
		norm := normalizeFolderPath(f.Name)
		if norm == "" {
			continue
		}
		if f.ID != "" {
			folderByID[f.ID] = norm
		}
		if !seenFolders[norm] {
			seenFolders[norm] = true
			bundle.Folders = append(bundle.Folders, norm)
		}
	}

	for i, it := range doc.Items {
		if it.OrganizationID != nil && *it.OrganizationID != "" {
			bundle.Warnings = append(bundle.Warnings, ImportWarning{
				Row:      i + 1,
				ItemName: it.Name,
				Message:  "Skipped organization item (personal vault import only)",
			})
			continue
		}
		ct := vault.CipherType(it.Type)
		if !ct.Supported() {
			bundle.Warnings = append(bundle.Warnings, ImportWarning{
				Row:      i + 1,
				ItemName: it.Name,
				Message:  fmt.Sprintf("Skipped unsupported cipher type %d", it.Type),
			})
			continue
		}

		c := vault.Cipher{
			Type:     ct,
			Name:     strings.TrimSpace(it.Name),
			Notes:    derefStr(it.Notes),
			Favorite: it.Favorite,
			Reprompt: it.Reprompt,
		}
		if it.ArchivedDate != nil && strings.TrimSpace(*it.ArchivedDate) != "" {
			if ts, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(*it.ArchivedDate)); err == nil {
				c.ArchivedAt = &ts
			}
		}
		for _, f := range it.Fields {
			ft := vault.FieldText
			var linkedID *int
			switch f.Type {
			case 1:
				ft = vault.FieldHidden
			case 2:
				ft = vault.FieldBoolean
			case 3:
				ft = vault.FieldLinked
				if f.LinkedID != nil {
					v := *f.LinkedID
					linkedID = &v
				}
			}
			c.Fields = append(c.Fields, vault.Field{
				Name:     f.Name,
				Value:    derefStr(f.Value),
				Type:     ft,
				LinkedID: linkedID,
			})
		}
		for _, ph := range it.PasswordHistory {
			ts, _ := time.Parse(time.RFC3339Nano, ph.LastUsedDate)
			c.PasswordHistory = append(c.PasswordHistory, vault.PasswordHistoryEntry{
				Password:     ph.Password,
				LastUsedDate: ts,
			})
		}

		var firstURI, firstUser string
		switch ct {
		case vault.TypeLogin:
			l := &vault.Login{}
			if it.Login != nil {
				l.Username = derefStr(it.Login.Username)
				l.Password = derefStr(it.Login.Password)
				l.TOTP = derefStr(it.Login.TOTP)
				firstUser = l.Username
				for _, u := range it.Login.URIs {
					uri := strings.TrimSpace(u.URI)
					if uri == "" {
						continue
					}
					if firstURI == "" {
						firstURI = uri
					}
					lu := vault.LoginURI{URI: uri}
					if u.Match != nil {
						m := vault.URIMatch(*u.Match)
						lu.Match = &m
					}
					l.URIs = append(l.URIs, lu)
				}
			}
			c.Login = l
		case vault.TypeCard:
			k := &vault.Card{}
			if it.Card != nil {
				k.CardholderName = derefStr(it.Card.CardholderName)
				k.Brand = derefStr(it.Card.Brand)
				k.Number = derefStr(it.Card.Number)
				k.ExpMonth = derefStr(it.Card.ExpMonth)
				k.ExpYear = derefStr(it.Card.ExpYear)
				k.Code = derefStr(it.Card.Code)
			}
			c.Card = k
		case vault.TypeIdentity:
			id := &vault.Identity{}
			if it.Identity != nil {
				id.Title = derefStr(it.Identity.Title)
				id.FirstName = derefStr(it.Identity.FirstName)
				id.MiddleName = derefStr(it.Identity.MiddleName)
				id.LastName = derefStr(it.Identity.LastName)
				id.Address1 = derefStr(it.Identity.Address1)
				id.Address2 = derefStr(it.Identity.Address2)
				id.Address3 = derefStr(it.Identity.Address3)
				id.City = derefStr(it.Identity.City)
				id.State = derefStr(it.Identity.State)
				id.PostalCode = derefStr(it.Identity.PostalCode)
				id.Country = derefStr(it.Identity.Country)
				id.Company = derefStr(it.Identity.Company)
				id.Email = derefStr(it.Identity.Email)
				id.Phone = derefStr(it.Identity.Phone)
				id.SSN = derefStr(it.Identity.SSN)
				id.Username = derefStr(it.Identity.Username)
				id.PassportNumber = derefStr(it.Identity.PassportNumber)
				id.LicenseNumber = derefStr(it.Identity.LicenseNumber)
			}
			c.Identity = id
		case vault.TypeSSHKey:
			sk := &vault.SSHKey{}
			if it.SSHKey != nil {
				sk.PrivateKey = derefStr(it.SSHKey.PrivateKey)
				sk.PublicKey = derefStr(it.SSHKey.PublicKey)
				sk.KeyFingerprint = derefStr(it.SSHKey.KeyFingerprint)
			}
			c.SSHKey = sk
		case vault.TypeBankAccount:
			b := &vault.BankAccount{}
			if src := it.BankAccount; src != nil {
				b.BankName = derefStr(src.BankName)
				b.NameOnAccount = derefStr(src.NameOnAccount)
				b.AccountType = derefStr(src.AccountType)
				b.AccountNumber = derefStr(src.AccountNumber)
				b.RoutingNumber = derefStr(src.RoutingNumber)
				b.BranchNumber = derefStr(src.BranchNumber)
				b.PIN = derefStr(src.PIN)
				b.SwiftCode = derefStr(src.SwiftCode)
				b.IBAN = derefStr(src.IBAN)
				b.BankContactPhone = derefStr(src.BankContactPhone)
				warnUnknownPayload(bundle, i+1, c.Name, "bank account", src.raw,
					"bankName", "nameOnAccount", "accountType", "accountNumber",
					"routingNumber", "branchNumber", "pin", "swiftCode", "iban", "bankContactPhone")
			}
			c.BankAccount = b
		case vault.TypeDriversLicense:
			d := &vault.DriversLicense{}
			if src := it.DriversLicense; src != nil {
				d.FirstName = derefStr(src.FirstName)
				d.MiddleName = derefStr(src.MiddleName)
				d.LastName = derefStr(src.LastName)
				d.DateOfBirth = derefStr(src.DateOfBirth)
				d.LicenseNumber = derefStr(src.LicenseNumber)
				d.IssuingCountry = derefStr(src.IssuingCountry)
				d.IssuingState = derefStr(src.IssuingState)
				d.IssueDate = derefStr(src.IssueDate)
				d.ExpirationDate = derefStr(src.ExpirationDate)
				d.IssuingAuthority = derefStr(src.IssuingAuthority)
				d.LicenseClass = derefStr(src.LicenseClass)
				warnUnknownPayload(bundle, i+1, c.Name, "driver's license", src.raw,
					"firstName", "middleName", "lastName", "dateOfBirth", "licenseNumber",
					"issuingCountry", "issuingState", "issueDate", "expirationDate",
					"issuingAuthority", "licenseClass")
			}
			c.DriversLicense = d
		case vault.TypePassport:
			p := &vault.Passport{}
			if src := it.Passport; src != nil {
				p.Surname = derefStr(src.Surname)
				p.GivenName = derefStr(src.GivenName)
				p.DateOfBirth = derefStr(src.DateOfBirth)
				p.Sex = derefStr(src.Sex)
				p.BirthPlace = derefStr(src.BirthPlace)
				p.Nationality = derefStr(src.Nationality)
				p.IssuingCountry = derefStr(src.IssuingCountry)
				p.PassportNumber = derefStr(src.PassportNumber)
				p.PassportType = derefStr(src.PassportType)
				p.NationalIdentificationNumber = derefStr(src.NationalIdentificationNumber)
				p.IssuingAuthority = derefStr(src.IssuingAuthority)
				p.IssueDate = derefStr(src.IssueDate)
				p.ExpirationDate = derefStr(src.ExpirationDate)
				warnUnknownPayload(bundle, i+1, c.Name, "passport", src.raw,
					"surname", "givenName", "dateOfBirth", "sex", "birthPlace", "nationality",
					"issuingCountry", "passportNumber", "passportType",
					"nationalIdentificationNumber", "issuingAuthority", "issueDate", "expirationDate")
			}
			c.Passport = p
		}
		c.Name = fallbackItemName(c.Name, firstURI, firstUser)

		folderPath := ""
		if it.FolderID != nil && *it.FolderID != "" {
			folderPath = folderByID[*it.FolderID]
		}
		bundle.Items = append(bundle.Items, ImportItem{
			Cipher:     c,
			FolderPath: folderPath,
		})
	}

	if len(bundle.Items) == 0 && len(bundle.Folders) == 0 {
		return nil, ErrEmptyImport
	}
	return bundle, nil
}

// warnUnknownPayload records one warning per source field a new-type payload
// carries that this version does not map, so an import never silently drops
// data from a newer client's export.
func warnUnknownPayload(bundle *ImportBundle, row int, itemName, kind string, raw json.RawMessage, known ...string) {
	if len(raw) == 0 || bundle == nil {
		return
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return
	}
	var unknown []string
	for k := range m {
		if !slices.Contains(known, k) {
			unknown = append(unknown, k)
		}
	}
	slices.Sort(unknown)
	for _, k := range unknown {
		bundle.Warnings = append(bundle.Warnings, ImportWarning{
			Row:      row,
			ItemName: itemName,
			Message:  fmt.Sprintf("Unsupported %s field %q was skipped", kind, k),
		})
	}
}
