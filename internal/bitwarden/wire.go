package bitwarden

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"vanguard/internal/vault"

	"vanguard/internal/crypto"
)

// The wire shapes are what Vaultwarden's /sync and cipher endpoints answer
// with. Every value that carries content is an EncString: the server never
// sees the plaintext. The JSON keys are lower camel case, as the server
// lower-cases the first letter of each key.

type WireFolder struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	RevisionDate string `json:"revisionDate"`
	Object       string `json:"object"`
}

type WireURI struct {
	URI   string `json:"uri"`
	Match *int   `json:"match"`
}

type WireFido2 struct {
	RpID         string `json:"rpId"`
	UserName     string `json:"userName"`
	CreationDate string `json:"creationDate"`
}

type WireLogin struct {
	Username             string          `json:"username"`
	Password             string          `json:"password"`
	Totp                 *string         `json:"totp"`
	PasswordRevisionDate *string         `json:"passwordRevisionDate"`
	URIs                 []WireURI       `json:"uris"`
	Fido2Credentials     json.RawMessage `json:"fido2Credentials"`
}

type WireCard struct {
	CardholderName string `json:"cardholderName"`
	Brand          string `json:"brand"`
	Number         string `json:"number"`
	ExpMonth       string `json:"expMonth"`
	ExpYear        string `json:"expYear"`
	Code           string `json:"code"`
}

type WireIdentity struct {
	Title          string `json:"title"`
	FirstName      string `json:"firstName"`
	MiddleName     string `json:"middleName"`
	LastName       string `json:"lastName"`
	Address1       string `json:"address1"`
	Address2       string `json:"address2"`
	Address3       string `json:"address3"`
	City           string `json:"city"`
	State          string `json:"state"`
	PostalCode     string `json:"postalCode"`
	Country        string `json:"country"`
	Company        string `json:"company"`
	Email          string `json:"email"`
	Phone          string `json:"phone"`
	SSN            string `json:"ssn"`
	Username       string `json:"username"`
	PassportNumber string `json:"passportNumber"`
	LicenseNumber  string `json:"licenseNumber"`
}

type WireSSHKey struct {
	PrivateKey     string `json:"privateKey"`
	PublicKey      string `json:"publicKey"`
	KeyFingerprint string `json:"keyFingerprint"`
}

type WireField struct {
	Name     string  `json:"name"`
	Value    *string `json:"value"`
	Type     int     `json:"type"`
	LinkedID *int    `json:"linkedId,omitempty"`
}

type WirePasswordHistory struct {
	Password     string `json:"password"`
	LastUsedDate string `json:"lastUsedDate"`
}

// FlexSize unmarshals Bitwarden's attachment size field, which servers emit
// as either a JSON string ("1234") or an integer (1234).
type FlexSize int64

func (fs *FlexSize) UnmarshalJSON(data []byte) error {
	if len(data) == 0 || string(data) == "null" {
		*fs = 0
		return nil
	}
	var n int64
	if err := json.Unmarshal(data, &n); err == nil {
		*fs = FlexSize(n)
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		if s == "" {
			*fs = 0
			return nil
		}
		var parsed int64
		if _, err := fmt.Sscan(s, &parsed); err != nil {
			return err
		}
		*fs = FlexSize(parsed)
		return nil
	}
	return fmt.Errorf("invalid attachment size %s", string(data))
}

func (fs FlexSize) MarshalJSON() ([]byte, error) {
	return json.Marshal(fmt.Sprintf("%d", int64(fs)))
}

type WireAttachment struct {
	ID       string   `json:"id"`
	URL      string   `json:"url"`
	FileName string   `json:"fileName"`
	Size     FlexSize `json:"size"`
	SizeName string   `json:"sizeName"`
	Key      *string  `json:"key"`
}

type WireCipher struct {
	ID              string                `json:"id"`
	Type            int                   `json:"type"`
	Name            string                `json:"name"`
	Notes           *string               `json:"notes"`
	FolderID        *string               `json:"folderId"`
	Favorite        bool                  `json:"favorite"`
	Reprompt        int                   `json:"reprompt"`
	Fields          []WireField           `json:"fields"`
	Attachments     []WireAttachment      `json:"attachments"`
	Login           *WireLogin            `json:"login"`
	Card            *WireCard             `json:"card"`
	Identity        *WireIdentity         `json:"identity"`
	SSHKey          *WireSSHKey           `json:"sshKey"`
	OrganizationID  *string               `json:"organizationId"`
	CreationDate    string                `json:"creationDate"`
	RevisionDate    string                `json:"revisionDate"`
	DeletedDate     *string               `json:"deletedDate"`
	PasswordHistory []WirePasswordHistory `json:"passwordHistory"`
	// Raw is the cipher's JSON exactly as the server sent it, captured by
	// UnmarshalJSON. An edit patches this object instead of rebuilding one
	// from the fields above, so keys this version does not model survive a
	// save. Nil for a WireCipher built in Go (tests) rather than decoded.
	Raw json.RawMessage `json:"-"`
}

// UnmarshalJSON keeps the object's raw bytes as well as its known fields.
func (w *WireCipher) UnmarshalJSON(data []byte) error {
	type plain WireCipher
	var p plain
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*w = WireCipher(p)
	w.Raw = append(json.RawMessage(nil), data...)
	return nil
}

// MarshalJSON writes the cipher as the server sent it when its raw bytes
// are known — so the encrypted offline cache round-trips every field,
// including keys this version does not model — and otherwise writes the
// known fields.
func (w WireCipher) MarshalJSON() ([]byte, error) {
	if len(w.Raw) > 0 {
		return w.Raw, nil
	}
	type plain WireCipher
	p := plain(w)
	p.Raw = nil
	return json.Marshal(p)
}

// patchRaw applies fn to the cipher's raw JSON object, when its raw bytes
// are known, so a local snapshot change (trash, move, attachment removal)
// stays in step with the fields beside it. A cipher decoded from a server
// response always has the raw; one built in Go has none to patch.
func patchRaw(w *WireCipher, fn func(m map[string]any)) {
	if len(w.Raw) == 0 {
		return
	}
	var m map[string]any
	if json.Unmarshal(w.Raw, &m) != nil {
		return
	}
	fn(m)
	if b, err := json.Marshal(m); err == nil {
		w.Raw = b
	}
}

// parseWireTime reads a server timestamp; a timestamp that is not one
// leaves the zero time.
func parseWireTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// FormatWireTime writes a time as the server writes one: RFC 3339 in UTC
// with microseconds.
func FormatWireTime(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000000Z")
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// Dec decrypts a string the session's key encrypts; an empty string stays
// empty without touching the cipher.
func (s *Session) Dec(v string) (string, error) {
	if v == "" {
		return "", nil
	}
	return crypto.DecryptString(v, s.encKey, s.macKey)
}

// decOpt decrypts an optional encrypted string: absent or empty is empty.
func (s *Session) decOpt(v *string) (string, error) {
	if v == nil || *v == "" {
		return "", nil
	}
	return crypto.DecryptString(*v, s.encKey, s.macKey)
}

// Enc encrypts a string; empty stays empty unless keep is true, in which
// case it is encrypted as a value of its own.
func (s *Session) Enc(v string) (string, error) {
	return crypto.EncryptString(v, s.encKey, s.macKey)
}

// encPtr returns an encrypted pointer for a value that may be empty, or
// nil when an empty value is to be sent as null.
func (s *Session) encPtr(v string, keepEmpty bool) (*string, error) {
	if v == "" && !keepEmpty {
		return nil, nil
	}
	e, err := s.Enc(v)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// decryptFolders turns the wire folders into the vault's: names are
// decrypted, and a folder whose name cannot be decrypted is left out.
func (s *Session) decryptFolders(wires []WireFolder) ([]vault.Folder, error) {
	out := make([]vault.Folder, 0, len(wires))
	for _, w := range wires {
		name, err := s.Dec(w.Name)
		if err != nil {
			return nil, fmt.Errorf("folder %s: %w", w.ID, err)
		}
		out = append(out, vault.Folder{ID: w.ID, Name: name})
	}
	return out, nil
}

// decryptCiphers turns the wire ciphers into the vault's. Ciphers that
// belong to an organization cannot be decrypted without the organization's
// key, so they are skipped; a cipher whose content fails to decrypt is
// reported as an error rather than shown as garbage.
func (s *Session) decryptCiphers(wires []WireCipher) ([]vault.Cipher, error) {
	out := make([]vault.Cipher, 0, len(wires))
	for _, w := range wires {
		if w.OrganizationID != nil && *w.OrganizationID != "" {
			continue
		}
		c, err := s.decryptCipher(w)
		if err != nil {
			return nil, fmt.Errorf("cipher %s: %w", w.ID, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Session) decryptCipher(w WireCipher) (vault.Cipher, error) {
	c := vault.Cipher{
		ID:           w.ID,
		Type:         vault.CipherType(w.Type),
		Favorite:     w.Favorite,
		Reprompt:     w.Reprompt,
		CreatedAt:    parseWireTime(w.CreationDate),
		UpdatedAt:    parseWireTime(w.RevisionDate),
		FolderID:     derefString(w.FolderID),
		Raw:          append(json.RawMessage(nil), w.Raw...),
		RevisionDate: w.RevisionDate,
	}
	name, err := s.Dec(w.Name)
	if err != nil {
		return vault.Cipher{}, err
	}
	c.Name = name
	if c.Notes, err = s.decOpt(w.Notes); err != nil {
		return vault.Cipher{}, err
	}
	if w.DeletedDate != nil && *w.DeletedDate != "" {
		t := parseWireTime(*w.DeletedDate)
		c.DeletedAt = &t
	}
	if len(w.PasswordHistory) > 0 {
		c.PasswordHistory = make([]vault.PasswordHistoryEntry, 0, len(w.PasswordHistory))
		for _, ph := range w.PasswordHistory {
			pw, err := s.Dec(ph.Password)
			if err != nil {
				return vault.Cipher{}, err
			}
			c.PasswordHistory = append(c.PasswordHistory, vault.PasswordHistoryEntry{
				Password:     pw,
				LastUsedDate: parseWireTime(ph.LastUsedDate),
			})
		}
	}
	if len(w.Fields) > 0 {
		c.Fields = make([]vault.Field, 0, len(w.Fields))
		for _, f := range w.Fields {
			fn, err := s.Dec(f.Name)
			if err != nil {
				return vault.Cipher{}, err
			}
			fv, err := s.decOpt(f.Value)
			if err != nil {
				return vault.Cipher{}, err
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
			c.Fields = append(c.Fields, vault.Field{Name: fn, Value: fv, Type: ft, LinkedID: linkedID})
		}
	}
	if len(w.Attachments) > 0 {
		c.Attachments = make([]vault.Attachment, 0, len(w.Attachments))
		for _, a := range w.Attachments {
			fn, err := s.Dec(a.FileName)
			if err != nil {
				return vault.Cipher{}, err
			}
			c.Attachments = append(c.Attachments, vault.Attachment{
				ID:       a.ID,
				FileName: fn,
				Size:     int64(a.Size),
				SizeName: a.SizeName,
				Key:      derefString(a.Key),
				URL:      a.URL,
			})
		}
	}
	// A cipher type this version does not model keeps only its common
	// fields: its payload (bankAccount, driversLicense, ...) is left
	// encrypted and unread, and the raw JSON is kept for patching if the
	// server ever accepts an edit from us (it will not: the item is
	// read-only, see vault.Cipher.ReadOnly).
	switch c.Type {
	case vault.TypeLogin:
		if w.Login != nil {
			l := &vault.Login{}
			if l.Username, err = s.Dec(w.Login.Username); err != nil {
				return vault.Cipher{}, err
			}
			if l.Password, err = s.Dec(w.Login.Password); err != nil {
				return vault.Cipher{}, err
			}
			if l.TOTP, err = s.decOpt(w.Login.Totp); err != nil {
				return vault.Cipher{}, err
			}
			if w.Login.PasswordRevisionDate != nil {
				l.PasswordRevisionDate = parseWireTime(*w.Login.PasswordRevisionDate)
			}
			for _, u := range w.Login.URIs {
				uri, err := s.Dec(u.URI)
				if err != nil {
					return vault.Cipher{}, err
				}
				lu := vault.LoginURI{URI: uri}
				if u.Match != nil {
					m := vault.URIMatch(*u.Match)
					lu.Match = &m
				}
				l.URIs = append(l.URIs, lu)
			}
			if len(w.Login.Fido2Credentials) > 0 && string(w.Login.Fido2Credentials) != "null" {
				l.Fido2 = append(json.RawMessage(nil), w.Login.Fido2Credentials...)
				var passkeys []WireFido2
				if json.Unmarshal(w.Login.Fido2Credentials, &passkeys) == nil {
					for _, p := range passkeys {
						l.Passkeys = append(l.Passkeys, vault.Passkey{
							RpID:      p.RpID,
							UserName:  p.UserName,
							CreatedAt: parseWireTime(p.CreationDate),
						})
					}
				}
			}
			c.Login = l
		}
	case vault.TypeCard:
		if w.Card != nil {
			k := &vault.Card{}
			if k.CardholderName, err = s.Dec(w.Card.CardholderName); err != nil {
				return vault.Cipher{}, err
			}
			if k.Brand, err = s.Dec(w.Card.Brand); err != nil {
				return vault.Cipher{}, err
			}
			if k.Number, err = s.Dec(w.Card.Number); err != nil {
				return vault.Cipher{}, err
			}
			if k.ExpMonth, err = s.Dec(w.Card.ExpMonth); err != nil {
				return vault.Cipher{}, err
			}
			if k.ExpYear, err = s.Dec(w.Card.ExpYear); err != nil {
				return vault.Cipher{}, err
			}
			if k.Code, err = s.Dec(w.Card.Code); err != nil {
				return vault.Cipher{}, err
			}
			c.Card = k
		}
	case vault.TypeIdentity:
		if w.Identity != nil {
			i := &vault.Identity{}
			for _, pair := range []struct {
				dst *string
				src string
			}{
				{&i.Title, w.Identity.Title}, {&i.FirstName, w.Identity.FirstName},
				{&i.MiddleName, w.Identity.MiddleName}, {&i.LastName, w.Identity.LastName},
				{&i.Address1, w.Identity.Address1}, {&i.Address2, w.Identity.Address2},
				{&i.Address3, w.Identity.Address3}, {&i.City, w.Identity.City},
				{&i.State, w.Identity.State}, {&i.PostalCode, w.Identity.PostalCode},
				{&i.Country, w.Identity.Country}, {&i.Company, w.Identity.Company},
				{&i.Email, w.Identity.Email}, {&i.Phone, w.Identity.Phone},
				{&i.SSN, w.Identity.SSN}, {&i.Username, w.Identity.Username},
				{&i.PassportNumber, w.Identity.PassportNumber}, {&i.LicenseNumber, w.Identity.LicenseNumber},
			} {
				v, err := s.Dec(pair.src)
				if err != nil {
					return vault.Cipher{}, err
				}
				*pair.dst = v
			}
			c.Identity = i
		}
	case vault.TypeSSHKey:
		if w.SSHKey != nil {
			sk := &vault.SSHKey{}
			if sk.PrivateKey, err = s.Dec(w.SSHKey.PrivateKey); err != nil {
				return vault.Cipher{}, err
			}
			if sk.PublicKey, err = s.Dec(w.SSHKey.PublicKey); err != nil {
				return vault.Cipher{}, err
			}
			if sk.KeyFingerprint, err = s.Dec(w.SSHKey.KeyFingerprint); err != nil {
				return vault.Cipher{}, err
			}
			c.SSHKey = sk
		}
	}
	return c, nil
}

// ErrUnsupportedType is returned when a write names a cipher type this
// version does not model: its payload cannot be encrypted back safely, so
// the item is read-only and the write is refused rather than made lossy.
var ErrUnsupportedType = errors.New("cipher type is not supported by this version")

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

// encryptCipher builds the JSON body the server stores: the common fields
// encrypted, and the type's own object encrypted under its key ("login",
// "card", "identity", "sshKey", "secureNote"). When c carries the server's
// raw object, the body is that object patched with the encrypted fields, so
// keys this version does not model (a per-item key, a newer server's
// property) survive the save. The revision the copy came from is sent as
// lastKnownRevisionDate so the server refuses the edit if the item changed
// meanwhile.
func (s *Session) encryptCipher(c vault.Cipher) (map[string]any, error) {
	if c.Type == 0 {
		c.Type = vault.TypeLogin
	}
	if !c.Type.Supported() {
		return nil, fmt.Errorf("%w (%d)", ErrUnsupportedType, int(c.Type))
	}
	name, err := s.Enc(c.Name)
	if err != nil {
		return nil, err
	}
	if name == "" {
		return nil, errors.New("the cipher has no name")
	}
	body := map[string]any{}
	if len(c.Raw) > 0 {
		var existing map[string]any
		if err := json.Unmarshal(c.Raw, &existing); err == nil {
			body = existing
		}
	}
	// Bitwarden serves the fields a second time sealed in a `data` blob
	// (v2 accounts). Sent back unchanged it would win over the fields just
	// edited, and the server would keep the old password; we edit the
	// fields themselves, so the stale blob never goes back.
	delete(body, "data")
	delete(body, "dataEnc")
	body["type"] = int(c.Type)
	body["name"] = name
	body["favorite"] = c.Favorite
	body["reprompt"] = c.Reprompt
	body["folderId"] = nil
	body["notes"] = nil
	body["fields"] = nil
	if c.RevisionDate != "" {
		body["lastKnownRevisionDate"] = c.RevisionDate
	} else {
		body["lastKnownRevisionDate"] = nil
	}
	// Vaultwarden 2026.6 requires encryptedFor: the account the cipher is
	// encrypted for. Newer servers make it optional; older ones need it.
	if s.UserID != "" {
		body["encryptedFor"] = s.UserID
	}
	if c.FolderID != "" {
		body["folderId"] = c.FolderID
	}
	if c.Notes != "" {
		n, err := s.Enc(c.Notes)
		if err != nil {
			return nil, err
		}
		body["notes"] = n
	}
	if len(c.Fields) > 0 {
		fields := make([]map[string]any, 0, len(c.Fields))
		for _, f := range c.Fields {
			fn, err := s.Enc(f.Name)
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
			fv, err := s.encPtr(f.Value, true)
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
		body["fields"] = fields
	}
	if len(c.PasswordHistory) > 0 {
		hist := make([]map[string]any, 0, len(c.PasswordHistory))
		for _, ph := range c.PasswordHistory {
			enc, err := s.Enc(ph.Password)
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
		body["passwordHistory"] = hist
	}
	switch c.Type {
	case vault.TypeLogin:
		l := c.Login
		if l == nil {
			l = &vault.Login{}
		}
		username, err := s.Enc(l.Username)
		if err != nil {
			return nil, err
		}
		password, err := s.Enc(l.Password)
		if err != nil {
			return nil, err
		}
		totp, err := s.encPtr(l.TOTP, false)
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
			enc, err := s.Enc(u.URI)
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
		if len(l.Fido2) > 0 {
			data["fido2Credentials"] = json.RawMessage(l.Fido2)
		}
		body["login"] = mergeWireObject(body["login"], data)
	case vault.TypeNote:
		body["secureNote"] = map[string]any{"type": 0}
	case vault.TypeCard:
		k := c.Card
		if k == nil {
			k = &vault.Card{}
		}
		data := map[string]any{}
		for _, pair := range []struct {
			key string
			val string
		}{
			{"cardholderName", k.CardholderName}, {"brand", k.Brand}, {"number", k.Number},
			{"expMonth", k.ExpMonth}, {"expYear", k.ExpYear}, {"code", k.Code},
		} {
			enc, err := s.Enc(pair.val)
			if err != nil {
				return nil, err
			}
			data[pair.key] = enc
		}
		body["card"] = mergeWireObject(body["card"], data)
	case vault.TypeIdentity:
		i := c.Identity
		if i == nil {
			i = &vault.Identity{}
		}
		data := map[string]any{}
		for _, pair := range []struct {
			key string
			val string
		}{
			{"title", i.Title}, {"firstName", i.FirstName}, {"middleName", i.MiddleName},
			{"lastName", i.LastName}, {"address1", i.Address1}, {"address2", i.Address2},
			{"address3", i.Address3}, {"city", i.City}, {"state", i.State},
			{"postalCode", i.PostalCode}, {"country", i.Country}, {"company", i.Company},
			{"email", i.Email}, {"phone", i.Phone}, {"ssn", i.SSN}, {"username", i.Username},
			{"passportNumber", i.PassportNumber}, {"licenseNumber", i.LicenseNumber},
		} {
			enc, err := s.Enc(pair.val)
			if err != nil {
				return nil, err
			}
			data[pair.key] = enc
		}
		body["identity"] = mergeWireObject(body["identity"], data)
	case vault.TypeSSHKey:
		sk := c.SSHKey
		if sk == nil {
			sk = &vault.SSHKey{}
		}
		data := map[string]any{}
		for _, pair := range []struct {
			key string
			val string
		}{
			{"privateKey", sk.PrivateKey}, {"publicKey", sk.PublicKey}, {"keyFingerprint", sk.KeyFingerprint},
		} {
			enc, err := s.Enc(pair.val)
			if err != nil {
				return nil, err
			}
			data[pair.key] = enc
		}
		body["sshKey"] = mergeWireObject(body["sshKey"], data)
	}
	return body, nil
}

// mergeWireObject puts data's keys into the type's existing wire object
// when one came with the raw cipher, keeping any keys this version does not
// model; without an existing object (a new item) it is data itself.
func mergeWireObject(existing any, data map[string]any) map[string]any {
	obj, ok := existing.(map[string]any)
	if !ok {
		return data
	}
	out := make(map[string]any, len(obj)+len(data))
	for k, v := range obj {
		out[k] = v
	}
	for k, v := range data {
		out[k] = v
	}
	return out
}

// uriMatchFromWire maps the server's number to the app's match, nil for
// the default.
func uriMatchFromWire(m *int) *vault.URIMatch {
	if m == nil {
		return nil
	}
	v := vault.URIMatch(*m)
	return &v
}
