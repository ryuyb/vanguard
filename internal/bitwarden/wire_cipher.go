package bitwarden

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

type decFieldPair struct {
	dst *string
	src string
}

type encFieldPair struct {
	key string
	val string
}

func (k keyPair) decFields(pairs ...decFieldPair) error {
	for _, p := range pairs {
		v, err := k.dec(p.src)
		if err != nil {
			return err
		}
		*p.dst = v
	}
	return nil
}

func (k keyPair) encFields(pairs ...encFieldPair) (map[string]any, error) {
	data := make(map[string]any, len(pairs))
	for _, p := range pairs {
		enc, err := k.encStr(p.val)
		if err != nil {
			return nil, err
		}
		data[p.key] = enc
	}
	return data, nil
}

func (s *Session) decryptCiphers(ws []WireCipher) ([]vault.Cipher, error) {
	out := make([]vault.Cipher, 0, len(ws))
	for _, w := range ws {
		c, err := s.decryptCipher(w)
		if err != nil {
			// A cipher from an org whose key we couldn't unwrap should not
			// abort decryption of the rest of the vault.
			if derefString(w.OrganizationID) != "" {
				continue
			}
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// isBlobData reports whether data holds a Bitwarden V2 sealed cipher blob
// (a JSON object carrying a top-level "format_version" key), matching
// Vaultwarden 1.38.0's is_data_blob_encrypted and Bitwarden SDK's
// SealedCipherBlob::from_opaque_string.
func isBlobData(data WireCipherData) bool {
	if data == "" {
		return false
	}
	return isBlobDataString(string(data))
}

func isBlobDataString(raw string) bool {
	raw = strings.TrimSpace(raw)
	if len(raw) < 2 || raw[0] != '{' {
		return false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &obj); err != nil {
		return false
	}
	_, ok := obj["format_version"]
	return ok
}

func rawHasBlobData(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return false
	}
	for k, v := range obj {
		if !strings.EqualFold(k, "data") {
			continue
		}
		var s string
		if json.Unmarshal(v, &s) == nil && isBlobDataString(s) {
			return true
		}
	}
	return false
}

// applyCipherBlobV1 populates c's decrypted fields from an unsealed Bitwarden
// V2 CipherBlobV1 payload across all 8 supported cipher types.
func applyCipherBlobV1(c *vault.Cipher, b *crypto.CipherBlobV1) error {
	if c == nil || b == nil {
		return errors.New("missing cipher or blob payload")
	}
	_, td, err := crypto.DecodeBlobTypeData(b.TypeData)
	if err != nil {
		return err
	}
	c.Name = b.Name
	c.Notes = derefString(b.Notes)
	if len(b.Fields) > 0 {
		fields := make([]vault.Field, 0, len(b.Fields))
		for _, f := range b.Fields {
			var lid *int
			if f.LinkedID != nil {
				v := *f.LinkedID
				lid = &v
			}
			fields = append(fields, vault.Field{
				Name:     derefString(f.Name),
				Value:    derefString(f.Value),
				Type:     vault.FieldType(f.Type),
				LinkedID: lid,
			})
		}
		c.Fields = fields
	}
	if len(b.PasswordHistory) > 0 {
		hist := make([]vault.PasswordHistoryEntry, 0, len(b.PasswordHistory))
		for _, h := range b.PasswordHistory {
			hist = append(hist, vault.PasswordHistoryEntry{
				Password:     h.Password,
				LastUsedDate: parseWireTime(h.LastUsedDate),
			})
		}
		c.PasswordHistory = hist
	}
	switch d := td.(type) {
	case *crypto.BlobLoginDataV1:
		l := &vault.Login{
			Username:             derefString(d.Username),
			Password:             derefString(d.Password),
			TOTP:                 derefString(d.TOTP),
			PasswordRevisionDate: parseWireTime(derefString(d.PasswordRevisionDate)),
		}
		for _, u := range d.URIs {
			var m *vault.URIMatch
			if u.Match != nil {
				mv := vault.URIMatch(*u.Match)
				m = &mv
			}
			l.URIs = append(l.URIs, vault.LoginURI{
				URI:   derefString(u.URI),
				Match: m,
			})
		}
		for _, pk := range d.Fido2Credentials {
			counter := uint32(min(pk.Counter, uint64(^uint32(0))))
			l.Passkeys = append(l.Passkeys, vault.Passkey{
				CredentialID:    pk.CredentialID,
				KeyType:         pk.KeyType,
				KeyAlgorithm:    pk.KeyAlgorithm,
				KeyCurve:        pk.KeyCurve,
				KeyValue:        pk.KeyValue,
				RpID:            pk.RPID,
				RpName:          derefString(pk.RPName),
				UserHandle:      derefString(pk.UserHandle),
				UserName:        derefString(pk.UserName),
				UserDisplayName: derefString(pk.UserDisplayName),
				Counter:         counter,
				Discoverable:    pk.Discoverable,
				CreatedAt:       parseWireTime(pk.CreationDate),
			})
		}
		c.Login = l
	case *crypto.BlobCardDataV1:
		c.Card = &vault.Card{
			CardholderName: derefString(d.CardholderName),
			Brand:          derefString(d.Brand),
			Number:         derefString(d.Number),
			ExpMonth:       derefString(d.ExpMonth),
			ExpYear:        derefString(d.ExpYear),
			Code:           derefString(d.Code),
		}
	case *crypto.BlobIdentityDataV1:
		c.Identity = &vault.Identity{
			Title:          derefString(d.Title),
			FirstName:      derefString(d.FirstName),
			MiddleName:     derefString(d.MiddleName),
			LastName:       derefString(d.LastName),
			Address1:       derefString(d.Address1),
			Address2:       derefString(d.Address2),
			Address3:       derefString(d.Address3),
			City:           derefString(d.City),
			State:          derefString(d.State),
			PostalCode:     derefString(d.PostalCode),
			Country:        derefString(d.Country),
			Company:        derefString(d.Company),
			Email:          derefString(d.Email),
			Phone:          derefString(d.Phone),
			SSN:            derefString(d.SSN),
			Username:       derefString(d.Username),
			PassportNumber: derefString(d.PassportNumber),
			LicenseNumber:  derefString(d.LicenseNumber),
		}
	case *crypto.BlobSecureNoteDataV1:
		// SecureNote carries only name/notes/fields; Type is already TypeNote.
	case *crypto.BlobSSHKeyDataV1:
		c.SSHKey = &vault.SSHKey{
			PrivateKey:     d.PrivateKey,
			PublicKey:      d.PublicKey,
			KeyFingerprint: d.Fingerprint,
		}
	case *crypto.BlobBankAccountDataV1:
		c.BankAccount = &vault.BankAccount{
			BankName:         derefString(d.BankName),
			NameOnAccount:    derefString(d.NameOnAccount),
			AccountType:      derefString(d.AccountType),
			AccountNumber:    derefString(d.AccountNumber),
			RoutingNumber:    derefString(d.RoutingNumber),
			BranchNumber:     derefString(d.BranchNumber),
			PIN:              derefString(d.PIN),
			SwiftCode:        derefString(d.SwiftCode),
			IBAN:             derefString(d.IBAN),
			BankContactPhone: derefString(d.BankContactPhone),
		}
	case *crypto.BlobPassportDataV1:
		c.Passport = &vault.Passport{
			Surname:                      derefString(d.Surname),
			GivenName:                    derefString(d.GivenName),
			DateOfBirth:                  derefString(d.DateOfBirth),
			Sex:                          derefString(d.Sex),
			BirthPlace:                   derefString(d.BirthPlace),
			Nationality:                  derefString(d.Nationality),
			IssuingCountry:               derefString(d.IssuingCountry),
			PassportNumber:               derefString(d.PassportNumber),
			PassportType:                 derefString(d.PassportType),
			NationalIdentificationNumber: derefString(d.NationalIdentificationNumber),
			IssuingAuthority:             derefString(d.IssuingAuthority),
			IssueDate:                    derefString(d.IssueDate),
			ExpirationDate:               derefString(d.ExpirationDate),
		}
	case *crypto.BlobDriversLicenseDataV1:
		c.DriversLicense = &vault.DriversLicense{
			FirstName:        derefString(d.FirstName),
			MiddleName:       derefString(d.MiddleName),
			LastName:         derefString(d.LastName),
			DateOfBirth:      derefString(d.DateOfBirth),
			LicenseNumber:    derefString(d.LicenseNumber),
			IssuingCountry:   derefString(d.IssuingCountry),
			IssuingState:     derefString(d.IssuingState),
			IssueDate:        derefString(d.IssueDate),
			ExpirationDate:   derefString(d.ExpirationDate),
			IssuingAuthority: derefString(d.IssuingAuthority),
			LicenseClass:     derefString(d.LicenseClass),
		}
	}
	return nil
}

func optStringPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// buildCipherBlobV1 converts c into a Bitwarden V2 CipherBlobV1 payload ready
// to be sealed into a SealedCipherBlob.
func buildCipherBlobV1(c vault.Cipher) (*crypto.CipherBlobV1, error) {
	var td any
	switch c.Type {
	case vault.TypeLogin:
		l := c.Login
		if l == nil {
			l = &vault.Login{}
		}
		d := &crypto.BlobLoginDataV1{
			Type:     "login",
			Username: optStringPtr(l.Username),
			Password: optStringPtr(l.Password),
			TOTP:     optStringPtr(l.TOTP),
		}
		if !l.PasswordRevisionDate.IsZero() {
			ts := FormatWireTime(l.PasswordRevisionDate)
			d.PasswordRevisionDate = &ts
		}
		if len(l.URIs) > 0 {
			d.URIs = make([]crypto.BlobLoginURIV1, 0, len(l.URIs))
			for _, u := range l.URIs {
				entry := crypto.BlobLoginURIV1{URI: optStringPtr(u.URI)}
				if u.Match != nil {
					mv := int(*u.Match)
					entry.Match = &mv
				}
				d.URIs = append(d.URIs, entry)
			}
		}
		if len(l.Passkeys) > 0 {
			d.Fido2Credentials = make([]crypto.BlobFido2CredV1, 0, len(l.Passkeys))
			for _, pk := range l.Passkeys {
				created := pk.CreatedAt
				if created.IsZero() {
					created = time.Now().UTC()
				}
				d.Fido2Credentials = append(d.Fido2Credentials, crypto.BlobFido2CredV1{
					CredentialID:    pk.CredentialID,
					KeyType:         pk.KeyType,
					KeyAlgorithm:    pk.KeyAlgorithm,
					KeyCurve:        pk.KeyCurve,
					KeyValue:        pk.KeyValue,
					RPID:            pk.RpID,
					UserHandle:      optStringPtr(pk.UserHandle),
					UserName:        optStringPtr(pk.UserName),
					Counter:         uint64(pk.Counter),
					RPName:          optStringPtr(pk.RpName),
					UserDisplayName: optStringPtr(pk.UserDisplayName),
					Discoverable:    pk.Discoverable,
					CreationDate:    FormatWireTime(created),
				})
			}
		}
		td = d
	case vault.TypeNote:
		td = &crypto.BlobSecureNoteDataV1{
			Type:           "secureNote",
			SecureNoteType: 0,
		}
	case vault.TypeCard:
		k := c.Card
		if k == nil {
			k = &vault.Card{}
		}
		td = &crypto.BlobCardDataV1{
			Type:           "card",
			CardholderName: optStringPtr(k.CardholderName),
			ExpMonth:       optStringPtr(k.ExpMonth),
			ExpYear:        optStringPtr(k.ExpYear),
			Code:           optStringPtr(k.Code),
			Brand:          optStringPtr(k.Brand),
			Number:         optStringPtr(k.Number),
		}
	case vault.TypeIdentity:
		i := c.Identity
		if i == nil {
			i = &vault.Identity{}
		}
		td = &crypto.BlobIdentityDataV1{
			Type:           "identity",
			Title:          optStringPtr(i.Title),
			FirstName:      optStringPtr(i.FirstName),
			MiddleName:     optStringPtr(i.MiddleName),
			LastName:       optStringPtr(i.LastName),
			Address1:       optStringPtr(i.Address1),
			Address2:       optStringPtr(i.Address2),
			Address3:       optStringPtr(i.Address3),
			City:           optStringPtr(i.City),
			State:          optStringPtr(i.State),
			PostalCode:     optStringPtr(i.PostalCode),
			Country:        optStringPtr(i.Country),
			Company:        optStringPtr(i.Company),
			Email:          optStringPtr(i.Email),
			Phone:          optStringPtr(i.Phone),
			SSN:            optStringPtr(i.SSN),
			Username:       optStringPtr(i.Username),
			PassportNumber: optStringPtr(i.PassportNumber),
			LicenseNumber:  optStringPtr(i.LicenseNumber),
		}
	case vault.TypeSSHKey:
		sk := c.SSHKey
		if sk == nil {
			sk = &vault.SSHKey{}
		}
		td = &crypto.BlobSSHKeyDataV1{
			Type:        "sshKey",
			PrivateKey:  sk.PrivateKey,
			PublicKey:   sk.PublicKey,
			Fingerprint: sk.KeyFingerprint,
		}
	case vault.TypeBankAccount:
		b := c.BankAccount
		if b == nil {
			b = &vault.BankAccount{}
		}
		td = &crypto.BlobBankAccountDataV1{
			Type:             "bankAccount",
			BankName:         optStringPtr(b.BankName),
			NameOnAccount:    optStringPtr(b.NameOnAccount),
			AccountType:      optStringPtr(b.AccountType),
			AccountNumber:    optStringPtr(b.AccountNumber),
			RoutingNumber:    optStringPtr(b.RoutingNumber),
			BranchNumber:     optStringPtr(b.BranchNumber),
			PIN:              optStringPtr(b.PIN),
			SwiftCode:        optStringPtr(b.SwiftCode),
			IBAN:             optStringPtr(b.IBAN),
			BankContactPhone: optStringPtr(b.BankContactPhone),
		}
	case vault.TypeDriversLicense:
		d := c.DriversLicense
		if d == nil {
			d = &vault.DriversLicense{}
		}
		td = &crypto.BlobDriversLicenseDataV1{
			Type:             "driversLicense",
			FirstName:        optStringPtr(d.FirstName),
			MiddleName:       optStringPtr(d.MiddleName),
			LastName:         optStringPtr(d.LastName),
			DateOfBirth:      optStringPtr(d.DateOfBirth),
			LicenseNumber:    optStringPtr(d.LicenseNumber),
			IssuingCountry:   optStringPtr(d.IssuingCountry),
			IssuingState:     optStringPtr(d.IssuingState),
			IssueDate:        optStringPtr(d.IssueDate),
			ExpirationDate:   optStringPtr(d.ExpirationDate),
			IssuingAuthority: optStringPtr(d.IssuingAuthority),
			LicenseClass:     optStringPtr(d.LicenseClass),
		}
	case vault.TypePassport:
		p := c.Passport
		if p == nil {
			p = &vault.Passport{}
		}
		td = &crypto.BlobPassportDataV1{
			Type:                         "passport",
			Surname:                      optStringPtr(p.Surname),
			GivenName:                    optStringPtr(p.GivenName),
			DateOfBirth:                  optStringPtr(p.DateOfBirth),
			Sex:                          optStringPtr(p.Sex),
			BirthPlace:                   optStringPtr(p.BirthPlace),
			Nationality:                  optStringPtr(p.Nationality),
			IssuingCountry:               optStringPtr(p.IssuingCountry),
			PassportNumber:               optStringPtr(p.PassportNumber),
			PassportType:                 optStringPtr(p.PassportType),
			NationalIdentificationNumber: optStringPtr(p.NationalIdentificationNumber),
			IssuingAuthority:             optStringPtr(p.IssuingAuthority),
			IssueDate:                    optStringPtr(p.IssueDate),
			ExpirationDate:               optStringPtr(p.ExpirationDate),
		}
	default:
		return nil, fmt.Errorf("%w (%d)", ErrUnsupportedType, int(c.Type))
	}

	rawTD, err := crypto.EncodeBlobTypeData(td)
	if err != nil {
		return nil, err
	}
	blob := &crypto.CipherBlobV1{
		Name:     c.Name,
		Notes:    optStringPtr(c.Notes),
		TypeData: rawTD,
	}
	if len(c.Fields) > 0 {
		blob.Fields = make([]crypto.BlobFieldV1, 0, len(c.Fields))
		for _, f := range c.Fields {
			entry := crypto.BlobFieldV1{
				Name: optStringPtr(f.Name),
				Type: int(f.Type),
			}
			if f.Type == vault.FieldLinked {
				if f.LinkedID != nil {
					v := *f.LinkedID
					entry.LinkedID = &v
				}
			} else {
				v := f.Value
				entry.Value = &v
			}
			blob.Fields = append(blob.Fields, entry)
		}
	}
	if len(c.PasswordHistory) > 0 {
		blob.PasswordHistory = make([]crypto.BlobPasswordHistoryV1, 0, len(c.PasswordHistory))
		for _, ph := range c.PasswordHistory {
			ts := ph.LastUsedDate
			if ts.IsZero() {
				ts = time.Now().UTC()
			}
			blob.PasswordHistory = append(blob.PasswordHistory, crypto.BlobPasswordHistoryV1{
				Password:     ph.Password,
				LastUsedDate: FormatWireTime(ts),
			})
		}
	}
	return blob, nil
}

func (s *Session) decryptCipher(w WireCipher) (vault.Cipher, error) {
	orgID := derefString(w.OrganizationID)
	encKey := derefString(w.Key)
	c := vault.Cipher{
		ID:                  w.ID,
		Type:                vault.CipherType(w.Type),
		Favorite:            w.Favorite,
		Reprompt:            w.Reprompt,
		OrganizationID:      orgID,
		CollectionIDs:       append([]string(nil), w.CollectionIDs...),
		Key:                 encKey,
		Edit:                w.Edit,
		ViewPassword:        w.ViewPassword,
		OrganizationUseTotp: w.OrganizationUseTotp,
		CreatedAt:           parseWireTime(w.CreationDate),
		UpdatedAt:           parseWireTime(w.RevisionDate),
		FolderID:            derefString(w.FolderID),
		Raw:                 append(json.RawMessage(nil), w.Raw...),
		RevisionDate:        w.RevisionDate,
	}
	if w.Permissions != nil {
		c.HasPermissions = true
		c.PermDelete = w.Permissions.Delete
		c.PermRestore = w.Permissions.Restore
	}
	if w.DeletedDate != nil && *w.DeletedDate != "" {
		t := parseWireTime(*w.DeletedDate)
		c.DeletedAt = &t
	}
	if w.ArchivedDate != nil && *w.ArchivedDate != "" {
		t := parseWireTime(*w.ArchivedDate)
		c.ArchivedAt = &t
	}
	// A Bitwarden V2 blob-encrypted cipher keeps its sensitive fields sealed
	// inside `data` (carrying `format_version`). Unseal the SealedCipherBlob
	// for full read/write access; if unsealing fails (for example a future
	// format_version), mark BlobUnreadable so syncing succeeds while keeping
	// the item strictly read-only.
	if isBlobData(w.Data) {
		c.BlobEncrypted = true
		unsealed := false
		if kp, kerr := s.cipherKeyPair(orgID, encKey); kerr == nil {
			if kpSym, serr := kp.symmetricKey(); serr == nil {
				if blobV1, berr := crypto.UnsealSealedCipherBlob(string(w.Data), kpSym); berr == nil {
					if aerr := applyCipherBlobV1(&c, blobV1); aerr == nil {
						unsealed = true
					}
				}
			}
			if atts, aerr := decryptAttachments(kp, w.Attachments); aerr == nil {
				c.Attachments = atts
			}
		}
		c.BlobUnreadable = !unsealed
		return c, nil
	}
	kp, err := s.cipherKeyPair(orgID, encKey)
	if err != nil {
		return vault.Cipher{}, err
	}
	if c.Name, err = kp.dec(w.Name); err != nil {
		return vault.Cipher{}, err
	}
	if c.Notes, err = kp.decOpt(w.Notes); err != nil {
		return vault.Cipher{}, err
	}
	if c.PasswordHistory, err = decryptPasswordHistory(kp, w.PasswordHistory); err != nil {
		return vault.Cipher{}, err
	}
	if c.Fields, err = decryptCustomFields(kp, w.Fields); err != nil {
		return vault.Cipher{}, err
	}
	if c.Attachments, err = decryptAttachments(kp, w.Attachments); err != nil {
		return vault.Cipher{}, err
	}
	// A cipher type this version does not model keeps only its common
	// fields: its payload is left encrypted and unread, and the raw JSON is
	// kept for patching if the server ever accepts an edit from us (it will
	// not: the item is read-only, see vault.Cipher.ReadOnly).
	if err := decryptCipherPayload(kp, w, &c); err != nil {
		return vault.Cipher{}, err
	}
	return c, nil
}

func decryptPasswordHistory(kp keyPair, ws []WirePasswordHistory) ([]vault.PasswordHistoryEntry, error) {
	if len(ws) == 0 {
		return nil, nil
	}
	out := make([]vault.PasswordHistoryEntry, 0, len(ws))
	for _, ph := range ws {
		pw, err := kp.dec(ph.Password)
		if err != nil {
			return nil, err
		}
		out = append(out, vault.PasswordHistoryEntry{
			Password:     pw,
			LastUsedDate: parseWireTime(ph.LastUsedDate),
		})
	}
	return out, nil
}

func decryptCustomFields(kp keyPair, ws []WireField) ([]vault.Field, error) {
	if len(ws) == 0 {
		return nil, nil
	}
	out := make([]vault.Field, 0, len(ws))
	for _, f := range ws {
		fn, err := kp.dec(f.Name)
		if err != nil {
			return nil, err
		}
		fv, err := kp.decOpt(f.Value)
		if err != nil {
			return nil, err
		}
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
		out = append(out, vault.Field{Name: fn, Value: fv, Type: ft, LinkedID: linkedID})
	}
	return out, nil
}

func decryptAttachments(kp keyPair, ws []WireAttachment) ([]vault.Attachment, error) {
	if len(ws) == 0 {
		return nil, nil
	}
	out := make([]vault.Attachment, 0, len(ws))
	for _, a := range ws {
		fn, err := kp.dec(a.FileName)
		if err != nil {
			return nil, err
		}
		out = append(out, vault.Attachment{
			ID:       a.ID,
			FileName: fn,
			Size:     int64(a.Size),
			SizeName: a.SizeName,
			Key:      derefString(a.Key),
			URL:      a.URL,
		})
	}
	return out, nil
}

func decryptCipherPayload(kp keyPair, w WireCipher, c *vault.Cipher) error {
	switch c.Type {
	case vault.TypeLogin:
		if w.Login == nil {
			return nil
		}
		l, err := decryptLoginPayload(kp, w.Login)
		if err != nil {
			return err
		}
		c.Login = l
	case vault.TypeCard:
		if w.Card == nil {
			return nil
		}
		k := &vault.Card{}
		if err := kp.decFields(
			decFieldPair{&k.CardholderName, w.Card.CardholderName},
			decFieldPair{&k.Brand, w.Card.Brand},
			decFieldPair{&k.Number, w.Card.Number},
			decFieldPair{&k.ExpMonth, w.Card.ExpMonth},
			decFieldPair{&k.ExpYear, w.Card.ExpYear},
			decFieldPair{&k.Code, w.Card.Code},
		); err != nil {
			return err
		}
		c.Card = k
	case vault.TypeIdentity:
		if w.Identity == nil {
			return nil
		}
		i := &vault.Identity{}
		if err := kp.decFields(
			decFieldPair{&i.Title, w.Identity.Title}, decFieldPair{&i.FirstName, w.Identity.FirstName},
			decFieldPair{&i.MiddleName, w.Identity.MiddleName}, decFieldPair{&i.LastName, w.Identity.LastName},
			decFieldPair{&i.Address1, w.Identity.Address1}, decFieldPair{&i.Address2, w.Identity.Address2},
			decFieldPair{&i.Address3, w.Identity.Address3}, decFieldPair{&i.City, w.Identity.City},
			decFieldPair{&i.State, w.Identity.State}, decFieldPair{&i.PostalCode, w.Identity.PostalCode},
			decFieldPair{&i.Country, w.Identity.Country}, decFieldPair{&i.Company, w.Identity.Company},
			decFieldPair{&i.Email, w.Identity.Email}, decFieldPair{&i.Phone, w.Identity.Phone},
			decFieldPair{&i.SSN, w.Identity.SSN}, decFieldPair{&i.Username, w.Identity.Username},
			decFieldPair{&i.PassportNumber, w.Identity.PassportNumber}, decFieldPair{&i.LicenseNumber, w.Identity.LicenseNumber},
		); err != nil {
			return err
		}
		c.Identity = i
	case vault.TypeSSHKey:
		if w.SSHKey == nil {
			return nil
		}
		sk := &vault.SSHKey{}
		if err := kp.decFields(
			decFieldPair{&sk.PrivateKey, w.SSHKey.PrivateKey},
			decFieldPair{&sk.PublicKey, w.SSHKey.PublicKey},
			decFieldPair{&sk.KeyFingerprint, w.SSHKey.KeyFingerprint},
		); err != nil {
			return err
		}
		c.SSHKey = sk
	case vault.TypeBankAccount:
		if w.BankAccount == nil {
			return nil
		}
		b := &vault.BankAccount{}
		if err := kp.decFields(
			decFieldPair{&b.BankName, w.BankAccount.BankName},
			decFieldPair{&b.NameOnAccount, w.BankAccount.NameOnAccount},
			decFieldPair{&b.AccountType, w.BankAccount.AccountType},
			decFieldPair{&b.AccountNumber, w.BankAccount.AccountNumber},
			decFieldPair{&b.RoutingNumber, w.BankAccount.RoutingNumber},
			decFieldPair{&b.BranchNumber, w.BankAccount.BranchNumber},
			decFieldPair{&b.PIN, w.BankAccount.PIN},
			decFieldPair{&b.SwiftCode, w.BankAccount.SwiftCode},
			decFieldPair{&b.IBAN, w.BankAccount.IBAN},
			decFieldPair{&b.BankContactPhone, w.BankAccount.BankContactPhone},
		); err != nil {
			return err
		}
		c.BankAccount = b
	case vault.TypeDriversLicense:
		if w.DriversLicense == nil {
			return nil
		}
		d := &vault.DriversLicense{}
		if err := kp.decFields(
			decFieldPair{&d.FirstName, w.DriversLicense.FirstName},
			decFieldPair{&d.MiddleName, w.DriversLicense.MiddleName},
			decFieldPair{&d.LastName, w.DriversLicense.LastName},
			decFieldPair{&d.DateOfBirth, w.DriversLicense.DateOfBirth},
			decFieldPair{&d.LicenseNumber, w.DriversLicense.LicenseNumber},
			decFieldPair{&d.IssuingCountry, w.DriversLicense.IssuingCountry},
			decFieldPair{&d.IssuingState, w.DriversLicense.IssuingState},
			decFieldPair{&d.IssueDate, w.DriversLicense.IssueDate},
			decFieldPair{&d.ExpirationDate, w.DriversLicense.ExpirationDate},
			decFieldPair{&d.IssuingAuthority, w.DriversLicense.IssuingAuthority},
			decFieldPair{&d.LicenseClass, w.DriversLicense.LicenseClass},
		); err != nil {
			return err
		}
		c.DriversLicense = d
	case vault.TypePassport:
		if w.Passport == nil {
			return nil
		}
		p := &vault.Passport{}
		if err := kp.decFields(
			decFieldPair{&p.Surname, w.Passport.Surname},
			decFieldPair{&p.GivenName, w.Passport.GivenName},
			decFieldPair{&p.DateOfBirth, w.Passport.DateOfBirth},
			decFieldPair{&p.Sex, w.Passport.Sex},
			decFieldPair{&p.BirthPlace, w.Passport.BirthPlace},
			decFieldPair{&p.Nationality, w.Passport.Nationality},
			decFieldPair{&p.IssuingCountry, w.Passport.IssuingCountry},
			decFieldPair{&p.PassportNumber, w.Passport.PassportNumber},
			decFieldPair{&p.PassportType, w.Passport.PassportType},
			decFieldPair{&p.NationalIdentificationNumber, w.Passport.NationalIdentificationNumber},
			decFieldPair{&p.IssuingAuthority, w.Passport.IssuingAuthority},
			decFieldPair{&p.IssueDate, w.Passport.IssueDate},
			decFieldPair{&p.ExpirationDate, w.Passport.ExpirationDate},
		); err != nil {
			return err
		}
		c.Passport = p
	}
	return nil
}

func decryptLoginPayload(kp keyPair, wl *WireLogin) (*vault.Login, error) {
	l := &vault.Login{}
	var err error
	if err = kp.decFields(
		decFieldPair{&l.Username, wl.Username},
		decFieldPair{&l.Password, wl.Password},
	); err != nil {
		return nil, err
	}
	if l.TOTP, err = kp.decOpt(wl.Totp); err != nil {
		return nil, err
	}
	if wl.PasswordRevisionDate != nil {
		l.PasswordRevisionDate = parseWireTime(*wl.PasswordRevisionDate)
	}
	for _, u := range wl.URIs {
		uri, err := kp.dec(u.URI)
		if err != nil {
			return nil, err
		}
		lu := vault.LoginURI{URI: uri}
		if u.Match != nil {
			m := vault.URIMatch(*u.Match)
			lu.Match = &m
		}
		l.URIs = append(l.URIs, lu)
	}
	if len(wl.Fido2Credentials) > 0 && string(wl.Fido2Credentials) != "null" {
		l.Fido2 = append(json.RawMessage(nil), wl.Fido2Credentials...)
		passkeys, unreadable, err := decryptPasskeys(kp, wl.Fido2Credentials)
		if err != nil {
			return nil, err
		}
		l.Passkeys = passkeys
		l.UnreadablePasskeys = unreadable
	}
	return l, nil
}

// ErrUnsupportedType is returned when a write names a cipher type this
// version does not model: its payload cannot be encrypted back safely, so
// the item is read-only and the write is refused rather than made lossy.
var ErrUnsupportedType = errors.New("cipher type is not supported by this version")

// MaxCipherDataLength is Bitwarden / Vaultwarden's maximum serialized length
// for a sealed cipher blob in CipherRequestModel.Data.
const MaxCipherDataLength = 500_000

// ErrUnsupportedBlobCipher is returned when a write targets an unreadable
// Bitwarden V2 blob-encrypted cipher (for example a future format_version),
// refusing to drop or overwrite the sealed blob.
var ErrUnsupportedBlobCipher = errors.New("blob-encrypted cipher is not supported by this version")

// ErrServerUnsupportedType is returned when the server's API version is too
// old to store the dedicated bank account, driver's license or passport
// cipher types (Vaultwarden 1.30.5 and earlier refuse types 6-8).
var ErrServerUnsupportedType = errors.New("server does not support this item type")

// ErrServerUnsupportedArchive is returned when the server does not support
// archiving or unarchiving ciphers (for example Vaultwarden 1.30.5).
var ErrServerUnsupportedArchive = errors.New("server does not support archiving items")

// IsStaleEdit reports whether err is the server refusing an edit made from
// an out-of-date copy: an item someone else changed since it was synced.
// Vaultwarden answers 400 with "The client copy of this cipher is out of
// date"; some servers answer 412. The caller should resync and let the
// user try again on the fresh copy.
func IsStaleEdit(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	if ae.Status == http.StatusPreconditionFailed {
		return true
	}
	return ae.Status == http.StatusBadRequest && strings.Contains(strings.ToLower(ae.Message), "out of date")
}

// encryptCipher builds the request body for creating or updating c.
//
// For Bitwarden V2 accounts (personal items) and existing blob-encrypted
// ciphers, sensitive fields are sealed into a SealedCipherBlob in `data` using
// a per-cipher key wrapped in `key`, with legacy structured fields cleared.
// For V1 accounts, V1 organization ciphers, and legacy servers, fields are
// encrypted individually under the cipher's effective key.
func (s *Session) encryptCipher(c vault.Cipher) (map[string]any, error) {
	if c.Type == 0 {
		c.Type = vault.TypeLogin
	}
	if !c.Type.Supported() {
		return nil, fmt.Errorf("%w (%d)", ErrUnsupportedType, int(c.Type))
	}
	if c.BlobUnreadable || (rawHasBlobData(c.Raw) && strings.TrimSpace(c.Name) == "") {
		return nil, ErrUnsupportedBlobCipher
	}
	if c.Type >= vault.TypeBankAccount && s.API != nil && !s.API.supportsNewCipherTypes() {
		return nil, fmt.Errorf("%w (%d)", ErrServerUnsupportedType, int(c.Type))
	}
	if c.Name == "" {
		return nil, errors.New("the cipher has no name")
	}

	baseKey, err := s.baseSymmetricKeyForCipher(c.OrganizationID)
	if err != nil {
		return nil, err
	}
	writeAsBlob := c.BlobEncrypted || (c.OrganizationID == "" && s.securityVersion() >= crypto.SecurityVersionV2) || (c.OrganizationID != "" && baseKey.IsV2())

	body := map[string]any{}
	if len(c.Raw) > 0 {
		var existing map[string]any
		if err := json.Unmarshal(c.Raw, &existing); err == nil {
			body = existing
		}
	}
	body["type"] = int(c.Type)
	body["favorite"] = c.Favorite
	body["reprompt"] = c.Reprompt
	body["folderId"] = nil
	body["organizationId"] = nil
	if c.OrganizationID != "" {
		body["organizationId"] = c.OrganizationID
	}
	if c.RevisionDate != "" {
		body["lastKnownRevisionDate"] = c.RevisionDate
	} else {
		body["lastKnownRevisionDate"] = nil
	}
	// Preserve archivedDate consistently without duplicating PascalCase keys
	// or adding the field on older servers when the item is not archived.
	hadArchived := takeRawObject(body, "archivedDate") != nil
	if c.ArchivedAt != nil {
		body["archivedDate"] = FormatWireTime(*c.ArchivedAt)
	} else if hadArchived {
		body["archivedDate"] = nil
	}
	// Vaultwarden 2026.6 requires encryptedFor on every cipher write, the
	// account the cipher is written for. That includes organization items,
	// which Vaultwarden 1.37.5 answers 422 to without it.
	if s.UserID != "" {
		body["encryptedFor"] = s.UserID
	}
	if c.OrganizationID == "" {
		if keyID := s.userKeyID(); keyID != "" {
			body["encryptedByKeyId"] = keyID
		}
	} else {
		takeRawObject(body, "encryptedByKeyId")
	}
	if c.FolderID != "" {
		body["folderId"] = c.FolderID
	}

	if writeAsBlob {
		return s.encryptBlobCipherBody(body, c, baseKey)
	}

	kp, err := s.cipherKeyPair(c.OrganizationID, c.Key)
	if err != nil {
		return nil, err
	}
	name, err := kp.encStr(c.Name)
	if err != nil {
		return nil, err
	}
	// Remove any legacy server `data` mirror so edited structured fields win.
	takeRawObject(body, "data")
	takeRawObject(body, "dataEnc")
	body["name"] = name
	body["notes"] = nil
	body["fields"] = nil
	if c.Key != "" {
		body["key"] = c.Key
	} else {
		delete(body, "key")
	}
	if c.Notes != "" {
		n, err := kp.encStr(c.Notes)
		if err != nil {
			return nil, err
		}
		body["notes"] = n
	}
	if len(c.Fields) > 0 {
		fields, err := encryptCustomFields(kp, c.Fields)
		if err != nil {
			return nil, err
		}
		body["fields"] = fields
	}
	if len(c.PasswordHistory) > 0 {
		hist, err := encryptPasswordHistory(kp, c.PasswordHistory)
		if err != nil {
			return nil, err
		}
		body["passwordHistory"] = hist
	}
	if err := encryptCipherPayload(kp, body, c); err != nil {
		return nil, err
	}
	return body, nil
}

// encryptBlobCipherBody seals c into a V2 SealedCipherBlob stored in body["data"]
// under a per-cipher key in body["key"], clearing legacy structured fields.
// Existing c.Key is reused so attachments encrypted under the per-cipher key
// remain readable across edits.
func (s *Session) encryptBlobCipherBody(body map[string]any, c vault.Cipher, baseKey *crypto.SymmetricKey) (map[string]any, error) {
	var cipherKey *crypto.SymmetricKey
	var wrappedCipherKey string
	var err error
	if c.Key != "" {
		cipherKey, err = baseKey.UnwrapSymmetricKey(c.Key)
		if err != nil {
			return nil, fmt.Errorf("unwrap cipher key: %w", err)
		}
		wrappedCipherKey = c.Key
	} else {
		if baseKey.IsV2() {
			cipherKey, err = crypto.NewXAes256GCMKey()
		} else {
			var raw []byte
			raw, err = crypto.NewUserKey()
			if err == nil {
				cipherKey, err = crypto.ParseSymmetricKey(raw)
				clear(raw)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("generate cipher key: %w", err)
		}
		wrappedCipherKey, err = baseKey.WrapSymmetricKey(cipherKey)
		if err != nil {
			cipherKey.Clear()
			return nil, fmt.Errorf("wrap cipher key: %w", err)
		}
	}
	defer cipherKey.Clear()

	blobV1, err := buildCipherBlobV1(c)
	if err != nil {
		return nil, err
	}
	sealedData, err := crypto.SealSealedCipherBlob(blobV1, cipherKey)
	if err != nil {
		return nil, err
	}
	if len(sealedData) > MaxCipherDataLength {
		return nil, fmt.Errorf("encrypted item exceeds maximum size (%d bytes)", MaxCipherDataLength)
	}

	for _, legacyKey := range []string{
		"name", "notes", "fields", "passwordHistory", "dataEnc",
		"login", "card", "identity", "secureNote", "sshKey",
		"bankAccount", "driversLicense", "passport",
	} {
		takeRawObject(body, legacyKey)
	}
	takeRawObject(body, "data")
	takeRawObject(body, "key")
	body["key"] = wrappedCipherKey
	body["data"] = sealedData
	return body, nil
}

func encryptCustomFields(kp keyPair, in []vault.Field) ([]map[string]any, error) {
	fields := make([]map[string]any, 0, len(in))
	for _, f := range in {
		fn, err := kp.encStr(f.Name)
		if err != nil {
			return nil, err
		}
		if f.Type == vault.FieldLinked {
			entry := map[string]any{"name": fn, "value": nil, "type": 3, "linkedId": nil}
			if f.LinkedID != nil {
				entry["linkedId"] = *f.LinkedID
			}
			fields = append(fields, entry)
			continue
		}
		fv, err := kp.encPtr(f.Value, true)
		if err != nil {
			return nil, err
		}
		ft := 0
		switch f.Type {
		case vault.FieldHidden:
			ft = 1
		case vault.FieldBoolean:
			ft = 2
		}
		fields = append(fields, map[string]any{"name": fn, "value": *fv, "type": ft})
	}
	return fields, nil
}

func encryptPasswordHistory(kp keyPair, in []vault.PasswordHistoryEntry) ([]map[string]any, error) {
	hist := make([]map[string]any, 0, len(in))
	for _, ph := range in {
		enc, err := kp.encStr(ph.Password)
		if err != nil {
			return nil, err
		}
		ts := ph.LastUsedDate
		if ts.IsZero() {
			ts = time.Now().UTC()
		}
		hist = append(hist, map[string]any{
			"password":     enc,
			"lastUsedDate": FormatWireTime(ts),
		})
	}
	return hist, nil
}

func encryptCipherPayload(kp keyPair, body map[string]any, c vault.Cipher) error {
	switch c.Type {
	case vault.TypeLogin:
		data, err := encryptLoginPayload(kp, c.Login)
		if err != nil {
			return err
		}
		body["login"] = mergeWireObject(takeRawObject(body, "login"), data)
	case vault.TypeNote:
		body["secureNote"] = map[string]any{"type": 0}
	case vault.TypeCard:
		k := c.Card
		if k == nil {
			k = &vault.Card{}
		}
		data, err := kp.encFields(
			encFieldPair{"cardholderName", k.CardholderName}, encFieldPair{"brand", k.Brand},
			encFieldPair{"number", k.Number}, encFieldPair{"expMonth", k.ExpMonth},
			encFieldPair{"expYear", k.ExpYear}, encFieldPair{"code", k.Code},
		)
		if err != nil {
			return err
		}
		body["card"] = mergeWireObject(takeRawObject(body, "card"), data)
	case vault.TypeIdentity:
		i := c.Identity
		if i == nil {
			i = &vault.Identity{}
		}
		data, err := kp.encFields(
			encFieldPair{"title", i.Title}, encFieldPair{"firstName", i.FirstName},
			encFieldPair{"middleName", i.MiddleName}, encFieldPair{"lastName", i.LastName},
			encFieldPair{"address1", i.Address1}, encFieldPair{"address2", i.Address2},
			encFieldPair{"address3", i.Address3}, encFieldPair{"city", i.City},
			encFieldPair{"state", i.State}, encFieldPair{"postalCode", i.PostalCode},
			encFieldPair{"country", i.Country}, encFieldPair{"company", i.Company},
			encFieldPair{"email", i.Email}, encFieldPair{"phone", i.Phone},
			encFieldPair{"ssn", i.SSN}, encFieldPair{"username", i.Username},
			encFieldPair{"passportNumber", i.PassportNumber}, encFieldPair{"licenseNumber", i.LicenseNumber},
		)
		if err != nil {
			return err
		}
		body["identity"] = mergeWireObject(takeRawObject(body, "identity"), data)
	case vault.TypeSSHKey:
		sk := c.SSHKey
		if sk == nil {
			sk = &vault.SSHKey{}
		}
		data, err := kp.encFields(
			encFieldPair{"privateKey", sk.PrivateKey},
			encFieldPair{"publicKey", sk.PublicKey},
			encFieldPair{"keyFingerprint", sk.KeyFingerprint},
		)
		if err != nil {
			return err
		}
		body["sshKey"] = mergeWireObject(takeRawObject(body, "sshKey"), data)
	case vault.TypeBankAccount:
		b := c.BankAccount
		if b == nil {
			b = &vault.BankAccount{}
		}
		data, err := kp.encFields(
			encFieldPair{"bankName", b.BankName}, encFieldPair{"nameOnAccount", b.NameOnAccount},
			encFieldPair{"accountType", b.AccountType}, encFieldPair{"accountNumber", b.AccountNumber},
			encFieldPair{"routingNumber", b.RoutingNumber}, encFieldPair{"branchNumber", b.BranchNumber},
			encFieldPair{"pin", b.PIN}, encFieldPair{"swiftCode", b.SwiftCode},
			encFieldPair{"iban", b.IBAN}, encFieldPair{"bankContactPhone", b.BankContactPhone},
		)
		if err != nil {
			return err
		}
		body["bankAccount"] = mergeWireObject(takeRawObject(body, "bankAccount"), data)
	case vault.TypeDriversLicense:
		d := c.DriversLicense
		if d == nil {
			d = &vault.DriversLicense{}
		}
		data, err := kp.encFields(
			encFieldPair{"firstName", d.FirstName}, encFieldPair{"middleName", d.MiddleName},
			encFieldPair{"lastName", d.LastName}, encFieldPair{"dateOfBirth", d.DateOfBirth},
			encFieldPair{"licenseNumber", d.LicenseNumber}, encFieldPair{"issuingCountry", d.IssuingCountry},
			encFieldPair{"issuingState", d.IssuingState}, encFieldPair{"issueDate", d.IssueDate},
			encFieldPair{"expirationDate", d.ExpirationDate}, encFieldPair{"issuingAuthority", d.IssuingAuthority},
			encFieldPair{"licenseClass", d.LicenseClass},
		)
		if err != nil {
			return err
		}
		body["driversLicense"] = mergeWireObject(takeRawObject(body, "driversLicense"), data)
	case vault.TypePassport:
		p := c.Passport
		if p == nil {
			p = &vault.Passport{}
		}
		data, err := kp.encFields(
			encFieldPair{"surname", p.Surname}, encFieldPair{"givenName", p.GivenName},
			encFieldPair{"dateOfBirth", p.DateOfBirth}, encFieldPair{"sex", p.Sex},
			encFieldPair{"birthPlace", p.BirthPlace}, encFieldPair{"nationality", p.Nationality},
			encFieldPair{"issuingCountry", p.IssuingCountry}, encFieldPair{"passportNumber", p.PassportNumber},
			encFieldPair{"passportType", p.PassportType},
			encFieldPair{"nationalIdentificationNumber", p.NationalIdentificationNumber},
			encFieldPair{"issuingAuthority", p.IssuingAuthority}, encFieldPair{"issueDate", p.IssueDate},
			encFieldPair{"expirationDate", p.ExpirationDate},
		)
		if err != nil {
			return err
		}
		body["passport"] = mergeWireObject(takeRawObject(body, "passport"), data)
	}
	return nil
}

func encryptLoginPayload(kp keyPair, l *vault.Login) (map[string]any, error) {
	if l == nil {
		l = &vault.Login{}
	}
	username, err := kp.encStr(l.Username)
	if err != nil {
		return nil, err
	}
	password, err := kp.encStr(l.Password)
	if err != nil {
		return nil, err
	}
	totp, err := kp.encPtr(l.TOTP, false)
	if err != nil {
		return nil, err
	}
	data := map[string]any{
		"username": username,
		"password": password,
		"totp":     nil,
	}
	if totp != nil {
		data["totp"] = *totp
	}
	if !l.PasswordRevisionDate.IsZero() {
		data["passwordRevisionDate"] = FormatWireTime(l.PasswordRevisionDate)
	}
	uris := make([]map[string]any, 0, len(l.URIs))
	for _, u := range l.URIs {
		enc, err := kp.encStr(u.URI)
		if err != nil {
			return nil, err
		}
		m := map[string]any{"uri": enc, "match": nil}
		if u.Match != nil {
			m["match"] = int(*u.Match)
		}
		uris = append(uris, m)
	}
	data["uris"] = uris
	passkeys, err := encryptPasskeys(kp, l.Passkeys, l.UnreadablePasskeys, len(l.Fido2) > 0)
	if err != nil {
		return nil, err
	}
	if passkeys != nil {
		data["fido2Credentials"] = passkeys
	} else {
		delete(data, "fido2Credentials")
	}
	return data, nil
}

// takeRawObject returns and removes a type object from a raw cipher map,
// matching the key case-insensitively: Vaultwarden 1.30.5 upper-cases the
// first letter of every key ("Login" vs "login"), and leaving the old key
// beside the lower-camel one would either lose its unknown fields or write
// duplicates. The lower-camel object is added back by the caller.
func takeRawObject(body map[string]any, key string) any {
	if obj, ok := body[key]; ok {
		delete(body, key)
		return obj
	}
	for k, v := range body {
		if strings.EqualFold(k, key) {
			delete(body, k)
			return v
		}
	}
	return nil
}

// mergeWireObject puts data's keys into the type's existing wire object
// when one came with the raw cipher, keeping any keys this version does not
// model; without an existing object (a new item) it is data itself. Keys
// match case-insensitively so a PascalCase object from Vaultwarden 1.30.5
// cannot leave both "Fido2Credentials" and "fido2Credentials" in one body.
func mergeWireObject(existing any, data map[string]any) map[string]any {
	obj, ok := existing.(map[string]any)
	if !ok {
		return data
	}
	out := make(map[string]any, len(obj)+len(data))
	maps.Copy(out, obj)
	for k, v := range data {
		for existingKey := range out {
			if strings.EqualFold(existingKey, k) {
				delete(out, existingKey)
			}
		}
		out[k] = v
	}
	return out
}
