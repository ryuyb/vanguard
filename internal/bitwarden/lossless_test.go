package bitwarden

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"vanguard/internal/vault"
)

// An edit patches the server's own JSON: a field this version does not
// model (a per-item key, a newer server's property on the login object)
// survives the save, and the revision the copy came from goes back as
// lastKnownRevisionDate.
func TestCipherEditPreservesUnknownFields(t *testing.T) {
	s := encSession(t, "user-1")
	enc := func(v string) string {
		t.Helper()
		e, err := s.Enc(v)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	// The server's cipher, with a per-item key, a newer property on the
	// login object and a top-level property this version does not know.
	raw := map[string]any{
		"id":             "c-1",
		"type":           1,
		"name":           enc("GitHub"),
		"revisionDate":   "2026-12-01T10:00:00.000000Z",
		"creationDate":   "2026-01-01T00:00:00.000000Z",
		"key":            "2.key-material",
		"favorite":       false,
		"reprompt":       0,
		"futureProperty": map[string]any{"kept": true},
		"login": map[string]any{
			"username":        enc("avery"),
			"password":        enc("old-pw"),
			"totp":            nil,
			"uris":            []any{},
			"passkeyProperty": "kept",
		},
	}
	rawBytes, _ := json.Marshal(raw)
	var w WireCipher
	if err := json.Unmarshal(rawBytes, &w); err != nil {
		t.Fatal(err)
	}
	c, err := s.decryptCipher(w)
	if err != nil {
		t.Fatalf("decryptCipher: %v", err)
	}
	if c.RevisionDate != "2026-12-01T10:00:00.000000Z" || len(c.Raw) == 0 {
		t.Fatalf("cipher did not keep its raw/revision: %q raw=%d", c.RevisionDate, len(c.Raw))
	}
	if c.Login.Password != "old-pw" {
		t.Fatalf("password = %q", c.Login.Password)
	}

	// The user changes the password and saves.
	c.Login.Password = "new-pw"
	body, err := s.encryptCipher(c)
	if err != nil {
		t.Fatalf("encryptCipher: %v", err)
	}
	if body["key"] != "2.key-material" {
		t.Fatalf("per-item key lost: %v", body["key"])
	}
	if fp, ok := body["futureProperty"].(map[string]any); !ok || fp["kept"] != true {
		t.Fatalf("futureProperty lost: %v", body["futureProperty"])
	}
	login, ok := body["login"].(map[string]any)
	if !ok || login["passkeyProperty"] != "kept" {
		t.Fatalf("login's unknown property lost: %v", body["login"])
	}
	if body["lastKnownRevisionDate"] != "2026-12-01T10:00:00.000000Z" {
		t.Fatalf("lastKnownRevisionDate = %v", body["lastKnownRevisionDate"])
	}
	rawBody, _ := json.Marshal(body)
	var check struct {
		Login struct {
			Password string `json:"password"`
		} `json:"login"`
	}
	_ = json.Unmarshal(rawBody, &check)
	if pw, err := s.Dec(check.Login.Password); err != nil || pw != "new-pw" {
		t.Fatalf("password not re-encrypted to new-pw: %q %v", pw, err)
	}

	// A new item (no raw) has no lastKnownRevisionDate to send.
	fresh, err := s.encryptCipher(vault.Cipher{Type: vault.TypeNote, Name: "New", Notes: "n"})
	if err != nil {
		t.Fatal(err)
	}
	if fresh["lastKnownRevisionDate"] != nil {
		t.Fatalf("new item sent lastKnownRevisionDate = %v", fresh["lastKnownRevisionDate"])
	}
}

// The v2 `data` blob is dropped from the body: sent back unchanged it
// would win over the fields just edited.
func TestCipherEditDropsStaleDataBlob(t *testing.T) {
	s := encSession(t, "user-1")
	raw := map[string]any{
		"id": "c-1", "type": 1, "name": s.mustEnc(t, "Site"), "revisionDate": "2026-12-01T10:00:00.000000Z",
		"data":  "old-sealed-blob",
		"login": map[string]any{"username": s.mustEnc(t, "u"), "password": s.mustEnc(t, "p")},
	}
	b, _ := json.Marshal(raw)
	var w WireCipher
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	c, err := s.decryptCipher(w)
	if err != nil {
		t.Fatal(err)
	}
	body, err := s.encryptCipher(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, present := body["data"]; present {
		t.Fatalf("body still carries the stale data blob")
	}
}

// A type newer than this version is read-only: decrypt keeps its common
// fields and raw JSON, and encryptCipher refuses with ErrUnsupportedType.
func TestUnsupportedCipherTypeReadOnly(t *testing.T) {
	s := encSession(t, "user-1")
	raw := map[string]any{
		"id": "c-future", "type": 9, "name": s.mustEnc(t, "Future item"),
		"revisionDate": "2026-12-01T10:00:00.000000Z",
		"futureData":   map[string]any{"secret": s.mustEnc(t, "kept")},
	}
	b, _ := json.Marshal(raw)
	var w WireCipher
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	c, err := s.decryptCipher(w)
	if err != nil {
		t.Fatalf("decryptCipher unsupported type: %v", err)
	}
	if c.Type != vault.CipherType(9) || c.Name != "Future item" {
		t.Fatalf("cipher = %+v", c)
	}
	if !c.ReadOnly() {
		t.Fatal("type 9 cipher is not ReadOnly")
	}
	if len(c.Raw) == 0 {
		t.Fatal("unsupported cipher lost its raw JSON")
	}
	if _, err := s.encryptCipher(c); err == nil {
		t.Fatal("encryptCipher accepted an unsupported type")
	} else if !isUnsupportedType(err) {
		t.Fatalf("encryptCipher error = %v, want ErrUnsupportedType", err)
	}
}

func isUnsupportedType(err error) bool {
	for e := err; e != nil; {
		if errors.Is(e, ErrUnsupportedType) {
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := e.(unwrapper)
		if !ok {
			return false
		}
		e = u.Unwrap()
	}
	return false
}

func (s *Session) mustEnc(t *testing.T, v string) string {
	t.Helper()
	e, err := s.Enc(v)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// The cached snapshot keeps the raw JSON exactly: decoding it after
// marshal gives back every field, including one this version does not
// model, so an offline unlock followed by an edit is still lossless.
func TestSnapshotRoundTripKeepsRaw(t *testing.T) {
	s := encSession(t, "user-1")
	raw := map[string]any{
		"id": "c-1", "type": 1, "name": s.mustEnc(t, "Site"),
		"revisionDate": "2026-12-01T10:00:00.000000Z",
		"extra":        "kept",
		"login":        map[string]any{"username": s.mustEnc(t, "u"), "password": s.mustEnc(t, "p")},
	}
	b, _ := json.Marshal(raw)
	snap := VaultSnapshot{Version: 1, UserID: "user-1", Ciphers: []WireCipher{}}
	var w WireCipher
	if err := json.Unmarshal(b, &w); err != nil {
		t.Fatal(err)
	}
	snap.Ciphers = append(snap.Ciphers, w)

	data, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	var back VaultSnapshot
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if len(back.Ciphers) != 1 || len(back.Ciphers[0].Raw) == 0 {
		t.Fatalf("raw lost through snapshot round trip")
	}
	c, err := s.decryptCipher(back.Ciphers[0])
	if err != nil {
		t.Fatal(err)
	}
	body, err := s.encryptCipher(c)
	if err != nil {
		t.Fatal(err)
	}
	if body["extra"] != "kept" {
		t.Fatalf("unknown field lost after cache round trip: %v", body["extra"])
	}
}

// IsStaleEdit recognises the server refusing an edit made from an
// out-of-date copy, in both the message and the 412 shapes.
func TestIsStaleEdit(t *testing.T) {
	stale := &APIError{Status: 400, Message: "The client copy of this cipher is out of date. Resync the client and try again."}
	if !IsStaleEdit(stale) {
		t.Fatal("400 out-of-date message not recognised")
	}
	if !IsStaleEdit(&APIError{Status: 412}) {
		t.Fatal("412 not recognised")
	}
	if IsStaleEdit(&APIError{Status: 400, Message: "Something else"}) {
		t.Fatal("unrelated 400 treated as stale")
	}
	if IsStaleEdit(context.DeadlineExceeded) {
		t.Fatal("non-API error treated as stale")
	}
}

// The dedicated payload objects survive an edit with unknown properties kept:
// a newer server's extra field inside bankAccount, driversLicense or passport
// is not dropped when this app re-encrypts the item.
func TestCipherNewTypesPreserveUnknownFields(t *testing.T) {
	s := encSession(t, "user-1")
	enc := func(v string) string {
		t.Helper()
		e, err := s.Enc(v)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	cases := []struct {
		name    string
		typ     int
		payload string
		fields  map[string]string
		unknown string
	}{
		{
			name: "bank", typ: int(vault.TypeBankAccount), payload: "bankAccount", unknown: "futureBankProp",
			fields: map[string]string{
				"bankName": enc("Bank"), "nameOnAccount": enc("Avery"), "accountType": enc("checking"),
				"accountNumber": enc("123456"), "routingNumber": enc("111000999"), "branchNumber": enc("42"),
				"pin": enc("9999"), "swiftCode": enc("SWIFT"), "iban": enc("DE00"), "bankContactPhone": enc("555"),
			},
		},
		{
			name: "license", typ: int(vault.TypeDriversLicense), payload: "driversLicense", unknown: "futureLicenseProp",
			fields: map[string]string{
				"firstName": enc("Avery"), "middleName": enc("M"), "lastName": enc("Chen"),
				"dateOfBirth": enc("1990-01-02"), "licenseNumber": enc("D123"), "issuingCountry": enc("China"),
				"issuingState": enc("Beijing"), "issueDate": enc("2024-01-01"), "expirationDate": enc("2034-01-01"),
				"issuingAuthority": enc("Bureau"), "licenseClass": enc("C1"),
			},
		},
		{
			name: "passport", typ: int(vault.TypePassport), payload: "passport", unknown: "futurePassportProp",
			fields: map[string]string{
				"surname": enc("Chen"), "givenName": enc("Avery"), "dateOfBirth": enc("1990-01-02"),
				"sex": enc("F"), "birthPlace": enc("Beijing"), "nationality": enc("China"),
				"issuingCountry": enc("China"), "passportNumber": enc("P123"), "passportType": enc("Regular"),
				"nationalIdentificationNumber": enc("ID123"), "issuingAuthority": enc("Authority"),
				"issueDate": enc("2020-01-01"), "expirationDate": enc("2030-01-01"),
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := map[string]any{tc.unknown: "kept"}
			for k, v := range tc.fields {
				payload[k] = v
			}
			raw := map[string]any{
				"id": "c-1", "type": tc.typ, "name": enc("Item " + tc.name),
				"revisionDate": "2026-12-01T10:00:00.000000Z",
				tc.payload:     payload,
			}
			b, _ := json.Marshal(raw)
			var w WireCipher
			if err := json.Unmarshal(b, &w); err != nil {
				t.Fatal(err)
			}
			c, err := s.decryptCipher(w)
			if err != nil {
				t.Fatalf("decryptCipher: %v", err)
			}
			if c.ReadOnly() {
				t.Fatalf("type %d is still read-only", tc.typ)
			}
			body, err := s.encryptCipher(c)
			if err != nil {
				t.Fatalf("encryptCipher: %v", err)
			}
			gotPayload, ok := body[tc.payload].(map[string]any)
			if !ok {
				t.Fatalf("payload %q missing from body: %+v", tc.payload, body)
			}
			if gotPayload[tc.unknown] != "kept" {
				t.Fatalf("unknown payload field lost: %+v", gotPayload)
			}
			// The encrypted payload still decrypts to the fields.
			rebuilt, _ := json.Marshal(body)
			var w2 WireCipher
			if err := json.Unmarshal(rebuilt, &w2); err != nil {
				t.Fatal(err)
			}
			c2, err := s.decryptCipher(w2)
			if err != nil {
				t.Fatalf("decrypt back: %v", err)
			}
			switch tc.typ {
			case int(vault.TypeBankAccount):
				if c2.BankAccount == nil || c2.BankAccount.AccountNumber != "123456" || c2.BankAccount.PIN != "9999" {
					t.Fatalf("bank decrypted = %+v", c2.BankAccount)
				}
			case int(vault.TypeDriversLicense):
				if c2.DriversLicense == nil || c2.DriversLicense.LicenseNumber != "D123" {
					t.Fatalf("license decrypted = %+v", c2.DriversLicense)
				}
			case int(vault.TypePassport):
				if c2.Passport == nil || c2.Passport.PassportNumber != "P123" || c2.Passport.NationalIdentificationNumber != "ID123" {
					t.Fatalf("passport decrypted = %+v", c2.Passport)
				}
			}
		})
	}
}

// The server version gates the dedicated cipher types: Vaultwarden 1.37.5
// (API 2026.6.0) accepts them, while 1.30.5 (API 2023.9.1) refuses them;
// the client turns that into a clear error before sending a write.
func TestNewCipherTypesServerVersionGate(t *testing.T) {
	s := encSession(t, "user-1")
	c := vault.Cipher{Type: vault.TypeBankAccount, Name: "Bank", BankAccount: &vault.BankAccount{BankName: "B"}}

	s.API = NewClient("https://vault.example.com")
	s.API.serverVersion = "2023.9.1"
	if _, err := s.encryptCipher(c); !errors.Is(err, ErrServerUnsupportedType) {
		t.Fatalf("old server encryptCipher error = %v, want ErrServerUnsupportedType", err)
	}

	s.API.serverVersion = "2026.6.0"
	if _, err := s.encryptCipher(c); err != nil {
		t.Fatalf("current server encryptCipher: %v", err)
	}

	// An older server still accepts the original five types.
	s.API.serverVersion = "2023.9.1"
	if _, err := s.encryptCipher(vault.Cipher{Type: vault.TypeLogin, Name: "Login"}); err != nil {
		t.Fatalf("old server rejected login: %v", err)
	}
}
