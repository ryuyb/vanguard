package bitwarden

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"vanguard/internal/vault"

	"github.com/vmihailenco/msgpack/v5"

	"vanguard/internal/crypto"
)

// encSession is a session with a fresh random user key, enough to encrypt
// and decrypt without a server.
func encSession(t *testing.T, userID string) *Session {
	t.Helper()
	key, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	return &Session{UserID: userID, userKey: key, encKey: key[:32], macKey: key[32:]}
}

// A cipher of every type survives encryptCipher -> decryptCipher.
func TestCipherWireRoundTrip(t *testing.T) {
	s := encSession(t, "user-1")
	exact := vault.MatchExact
	rev := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	cases := []vault.Cipher{
		{
			Type: vault.TypeLogin, Name: "Login", FolderID: "folder-1", Favorite: true, Reprompt: 1, Notes: "notes",
			CreatedAt: rev, UpdatedAt: rev,
			Login: &vault.Login{
				Username: "u@x.com", Password: "pw", TOTP: "JBSWY3DPEHPK3PXP",
				PasswordRevisionDate: rev,
				URIs:                 []vault.LoginURI{{URI: "https://x.com", Match: &exact}, {URI: "https://y.com"}},
			},
			Fields: []vault.Field{
				{Name: "Text", Value: "v", Type: vault.FieldText},
				{Name: "Hidden", Value: "h", Type: vault.FieldHidden},
				{Name: "Bool", Value: "true", Type: vault.FieldBoolean},
			},
		},
		{
			Type: vault.TypeCard, Name: "Card",
			Card: &vault.Card{CardholderName: "A B", Brand: "Visa", Number: "4111", ExpMonth: "01", ExpYear: "2030", Code: "123"},
		},
		{
			Type: vault.TypeIdentity, Name: "Identity",
			Identity: &vault.Identity{Title: "Mr.", FirstName: "Ada", LastName: "Lovelace", Address1: "1 St", City: "London", Country: "UK", Email: "ada@x.com"},
		},
		{
			Type: vault.TypeSSHKey, Name: "SSH",
			SSHKey: &vault.SSHKey{PrivateKey: "PRIV", PublicKey: "ssh-ed25519 AAAA", KeyFingerprint: "SHA256:abc"},
		},
		{
			Type: vault.TypeBankAccount, Name: "Bank",
			BankAccount: &vault.BankAccount{
				BankName: "Alma Credit Union", NameOnAccount: "Avery Chen", AccountType: "checking",
				AccountNumber: "192837465", RoutingNumber: "111000999", BranchNumber: "0042",
				PIN: "4821", SwiftCode: "ALMACUS33", IBAN: "DE12 123456", BankContactPhone: "+86 10 5555 0100",
			},
		},
		{
			Type: vault.TypeDriversLicense, Name: "License",
			DriversLicense: &vault.DriversLicense{
				FirstName: "Avery", MiddleName: "M", LastName: "Chen", DateOfBirth: "1990-01-02",
				LicenseNumber: "D12345678", IssuingCountry: "China", IssuingState: "Beijing",
				IssueDate: "2024-01-01", ExpirationDate: "2034-01-01",
				IssuingAuthority: "Beijing Traffic Bureau", LicenseClass: "C1",
			},
		},
		{
			Type: vault.TypePassport, Name: "Passport",
			Passport: &vault.Passport{
				Surname: "Chen", GivenName: "Avery", DateOfBirth: "1990-01-02", Sex: "F",
				BirthPlace: "Beijing", Nationality: "China", IssuingCountry: "China",
				PassportNumber: "P12345678", PassportType: "Regular",
				NationalIdentificationNumber: "11010119900102000X",
				IssuingAuthority:             "Beijing Exit-Entry", IssueDate: "2020-01-01", ExpirationDate: "2030-01-01",
			},
		},
		{Type: vault.TypeNote, Name: "Note", Notes: "the note text"},
	}
	for _, want := range cases {
		body, err := s.encryptCipher(want)
		if err != nil {
			t.Fatalf("%s: encryptCipher: %v", want.Name, err)
		}
		if want.FolderID != "" && body["folderId"] != want.FolderID {
			t.Errorf("%s: folderId not sent", want.Name)
		}
		// The name field is encrypted, never the plaintext.
		raw, _ := json.Marshal(body)
		var check struct {
			Name  string `json:"name"`
			Notes string `json:"notes"`
		}
		_ = json.Unmarshal(raw, &check)
		if check.Name == want.Name || strings.Contains(check.Name, want.Name) {
			t.Errorf("%s: the request leaks the plaintext name", want.Name)
		}
		if want.Notes != "" && strings.Contains(check.Notes, want.Notes) {
			t.Errorf("%s: the request leaks the plaintext notes", want.Name)
		}
		var wire WireCipher
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatalf("%s: unmarshal: %v", want.Name, err)
		}
		wire.ID = "id-1"
		got, err := s.decryptCipher(wire)
		if err != nil {
			t.Fatalf("%s: decrypt: %v", want.Name, err)
		}
		if got.Name != want.Name || got.Type != want.Type || got.Notes != want.Notes {
			t.Errorf("%s: got name %q type %d notes %q", want.Name, got.Name, got.Type, got.Notes)
		}
		switch want.Type {
		case vault.TypeLogin:
			if got.Login.Username != want.Login.Username || got.Login.Password != want.Login.Password ||
				got.Login.TOTP != want.Login.TOTP {
				t.Errorf("login = %+v", got.Login)
			}
			if len(got.Login.URIs) != 2 || got.Login.URIs[0].Match == nil || *got.Login.URIs[0].Match != vault.MatchExact ||
				got.Login.URIs[1].Match != nil {
				t.Errorf("uris = %+v", got.Login.URIs)
			}
			if !got.Login.PasswordRevisionDate.Equal(rev) {
				t.Errorf("password revision = %v", got.Login.PasswordRevisionDate)
			}
			if len(got.Fields) != 3 || got.Fields[1].Type != vault.FieldHidden || got.Fields[2].Type != vault.FieldBoolean {
				t.Errorf("fields = %+v", got.Fields)
			}
		case vault.TypeCard:
			if *got.Card != *want.Card {
				t.Errorf("card = %+v", got.Card)
			}
		case vault.TypeIdentity:
			if *got.Identity != *want.Identity {
				t.Errorf("identity = %+v", got.Identity)
			}
		case vault.TypeSSHKey:
			if *got.SSHKey != *want.SSHKey {
				t.Errorf("ssh = %+v", got.SSHKey)
			}
		case vault.TypeBankAccount:
			if got.BankAccount == nil || *got.BankAccount != *want.BankAccount {
				t.Errorf("bank account = %+v", got.BankAccount)
			}
			for _, secret := range []string{"192837465", "4821", "ALMACUS33", "DE12 123456"} {
				if strings.Contains(string(raw), secret) {
					t.Errorf("bank account secret %q leaked on wire", secret)
				}
			}
		case vault.TypeDriversLicense:
			if got.DriversLicense == nil || *got.DriversLicense != *want.DriversLicense {
				t.Errorf("driver's license = %+v", got.DriversLicense)
			}
			if strings.Contains(string(raw), "D12345678") {
				t.Error("license number leaked on wire")
			}
		case vault.TypePassport:
			if got.Passport == nil || *got.Passport != *want.Passport {
				t.Errorf("passport = %+v", got.Passport)
			}
			for _, secret := range []string{"P12345678", "11010119900102000X"} {
				if strings.Contains(string(raw), secret) {
					t.Errorf("passport secret %q leaked on wire", secret)
				}
			}
		}
	}
}

// encryptedFor is in the cipher body: Vaultwarden 2026.6 refuses one
// without it.
func TestCipherEncryptedFor(t *testing.T) {
	s := encSession(t, "user-abc")
	body, err := s.encryptCipher(vault.Cipher{Type: vault.TypeNote, Name: "N"})
	if err != nil {
		t.Fatal(err)
	}
	if got := body["encryptedFor"]; got != "user-abc" {
		t.Fatalf("encryptedFor = %v, want user-abc", got)
	}
}

// Organization ciphers carry encryptedFor too: Vaultwarden 1.37.5 refuses an
// organization cipher on /api/ciphers/create without it.
func TestOrgCipherEncryptedFor(t *testing.T) {
	s := encSession(t, "user-abc")
	orgKey, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	orgSym, err := crypto.ParseSymmetricKey(orgKey)
	if err != nil {
		t.Fatal(err)
	}
	s.setOrgKeys(map[string]*crypto.SymmetricKey{"org-1": orgSym})
	body, err := s.encryptCipher(vault.Cipher{Type: vault.TypeNote, Name: "N", OrganizationID: "org-1"})
	if err != nil {
		t.Fatal(err)
	}
	if got := body["encryptedFor"]; got != "user-abc" {
		t.Fatalf("encryptedFor = %v, want user-abc", got)
	}
}

// Vaultwarden 1.30.5 answers a cipher write with a PascalCase `Data` object
// mirroring the decrypted details, not a V2 blob string. It must decode
// without error and must not be mistaken for a sealed blob.
func TestCipherLegacyDataObject(t *testing.T) {
	raw := `{
		"id":"c-1","type":1,"name":"2.abc","revisionDate":"2026-12-26T05:16:16Z",
		"data":{"Fields":null,"Name":"2.abc","Username":"2.u","Password":"2.p","Uris":[]}
	}`
	var w WireCipher
	if err := json.Unmarshal([]byte(raw), &w); err != nil {
		t.Fatalf("unmarshal legacy data object: %v", err)
	}
	if w.Data != "" {
		t.Fatalf("Data = %q, want empty for a legacy object", w.Data)
	}
	if isBlobData(w.Data) {
		t.Fatal("legacy Data object treated as a V2 blob")
	}
	if rawHasBlobData(w.Raw) {
		t.Fatal("rawHasBlobData(legacy object) = true, want false")
	}
	// A string data still round-trips as the V2 blob.
	var w2 WireCipher
	if err := json.Unmarshal([]byte(`{"id":"c-2","type":1,"data":"{\"format_version\":1}"}`), &w2); err != nil {
		t.Fatal(err)
	}
	if !isBlobData(w2.Data) {
		t.Fatalf("string data = %q, want blob", w2.Data)
	}
}

// The server's sync answer decodes: folders and ciphers are decrypted and
// organization ciphers are left out.
func TestDecodeSync(t *testing.T) {
	s := encSession(t, "u")
	enc := func(v string) string {
		t.Helper()
		e, err := s.Enc(v)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	name := enc("Work")
	login := enc("me")
	pw := enc("secret")
	org := "org-1"
	resp := &syncResponse{
		Folders: []WireFolder{{ID: "f1", Name: name}},
		Ciphers: []WireCipher{
			{
				ID: "c1", Type: 1, Name: enc("Site"), Favorite: true, FolderID: new("f1"),
				CreationDate: "2026-01-02T03:04:05.000000Z", RevisionDate: "2026-01-02T03:04:05.000000Z",
				Login:  &WireLogin{Username: login, Password: pw, URIs: []WireURI{{URI: enc("https://site.com")}}},
				Fields: []WireField{{Name: enc("PIN"), Value: new(enc("1234")), Type: 1}},
			},
			{
				ID: "c2", Type: 1, Name: enc("Org item"), OrganizationID: &org,
				Login: &WireLogin{Username: login, Password: pw},
			},
			{
				ID: "c3", Type: 2, Name: enc("Trashed"), Notes: new(enc("bye")),
				DeletedDate: new("2026-02-03T04:05:06.000000Z"),
			},
		},
	}
	v, err := decodeSync(resp, s)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Folders) != 1 || v.Folders[0].Name != "Work" {
		t.Fatalf("folders = %+v", v.Folders)
	}
	if len(v.Ciphers) != 2 {
		t.Fatalf("ciphers = %d, want 2 (org item skipped): %+v", len(v.Ciphers), v.Ciphers)
	}
	c := v.ByID("c1")
	if c.Name != "Site" || !c.Favorite || c.FolderID != "f1" || c.Login.Username != "me" || c.Login.Password != "secret" {
		t.Fatalf("c1 = %+v login=%+v", c, c.Login)
	}
	if len(c.Fields) != 1 || c.Fields[0].Name != "PIN" || c.Fields[0].Value != "1234" || c.Fields[0].Type != vault.FieldHidden {
		t.Errorf("fields = %+v", c.Fields)
	}
	if c.DeletedAt != nil {
		t.Error("c1 is not trashed")
	}
	if v.ByID("c3").DeletedAt == nil {
		t.Error("c3 should be in the trash")
	}
}

// parseRecord reads a SignalR invocation from the server: the varint
// length, header, target and arguments.
func TestParseRecord(t *testing.T) {
	payload := map[string]any{"Type": 1, "Payload": map[string]any{"Id": "abc", "UserId": "u"}}
	value := []any{1, map[string]any{}, nil, "ReceiveMessage", []any{
		map[string]any{"ContextId": nil, "Type": 1, "Payload": map[string]any{"Id": "abc", "UserId": "u"}},
	}}
	_ = payload
	msg, err := msgpack.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	record := append([]byte{byte(len(msg))}, msg...)
	events, err := parseRecord(record)
	if err != nil || len(events) != 1 {
		t.Fatalf("parseRecord = %+v, %v", events, err)
	}
	ev := events[0]
	if ev.Type != UpdateSyncCipherCreate || ev.ID() != "abc" || !ev.IsCipher() || ev.isFolder() || !ev.NeedsSync() {
		t.Fatalf("event = %+v", ev)
	}
	// A record that is not a ReceiveMessage invocation is ignored.
	other, _ := msgpack.Marshal([]any{1, map[string]any{}, nil, "SomethingElse", []any{}})
	if events, _ := parseRecord(other); len(events) != 0 {
		t.Fatalf("other target = %+v", events)
	}
	// A folder delete event names a folder and asks for a sync.
	folder, _ := msgpack.Marshal([]any{1, map[string]any{}, nil, "ReceiveMessage", []any{
		map[string]any{"ContextId": "dev", "Type": 3, "Payload": map[string]any{"Id": "f-1"}},
	}})
	events, err = parseRecord(append([]byte{byte(len(folder))}, folder...))
	if err != nil || len(events) != 1 || !events[0].isFolder() || events[0].IsCipher() || events[0].ID() != "f-1" {
		t.Fatalf("folder event = %+v, %v", events, err)
	}
	// A logout event does not ask for a sync.
	logout, _ := msgpack.Marshal([]any{1, map[string]any{}, nil, "ReceiveMessage", []any{
		map[string]any{"Type": 11, "Payload": map[string]any{}},
	}})
	events, _ = parseRecord(append([]byte{byte(len(logout))}, logout...))
	if len(events) != 1 || events[0].NeedsSync() {
		t.Fatalf("logout event = %+v", events)
	}
}

// The hub URL is built from the notifications base and the token.
func TestNotificationsURL(t *testing.T) {
	for _, c := range []struct{ base, token, want string }{
		{"https://vault.example.com/notifications", "tok", "wss://vault.example.com/notifications/hub?access_token=tok"},
		{"http://localhost:8222/notifications/", "a b", "ws://localhost:8222/notifications/hub?access_token=a b"},
	} {
		if got := notificationsURL(c.base, c.token); got != c.want {
			t.Errorf("notificationsURL(%q) = %q, want %q", c.base, got, c.want)
		}
	}
}

// The client's HTTP layer: a config answer sets the endpoints, an error
// body becomes an *apiError with the server's message, and a 401 marks the
// token for refresh.
func TestClientHTTP(t *testing.T) {
	var unauthorized int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/config":
			w.Write([]byte(`{"environment":{"api":"https://a.example/api","identity":"https://a.example/identity","notifications":"https://a.example/notifications"}}`))
		case "/api/sync":
			if r.Header.Get("Authorization") != "Bearer good" {
				unauthorized++
				w.WriteHeader(http.StatusUnauthorized)
				w.Write([]byte(`{"message":"Invalid token"}`))
				return
			}
			w.Write([]byte(`{"folders":[],"ciphers":[]}`))
		case "/identity/connect/token":
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"message":"Username or password is incorrect. Try again"}`))
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	ctx := context.Background()
	c.initEndpoints(ctx)
	if c.ep.API != "https://a.example/api" {
		t.Errorf("api endpoint = %q", c.ep.API)
	}
	// The default endpoints are what a server without config answers.
	if d := defaultEndpoints("https://v"); d.API != "https://v/api" || d.Identity != "https://v/identity" || d.Notifications != "https://v/notifications" {
		t.Errorf("defaults = %+v", d)
	}

	// A 400 answers with the server's message.
	c.SetTokens("bad", "r")
	if err := c.do(ctx, http.MethodGet, srv.URL+"/api/sync", nil, nil, nil); err == nil {
		t.Fatal("no error on 401")
	} else if unauthorized != 1 {
		t.Errorf("unauthorized callback ran %d times", unauthorized)
	}

	// The session's ensureToken would refresh, but here just check that a
	// good token passes.
	c.SetTokens("good", "r")
	var out syncResponse
	if err := c.do(ctx, http.MethodGet, srv.URL+"/api/sync", nil, nil, &out); err != nil {
		t.Fatalf("sync: %v", err)
	}
}

// parseAPIError reads the shapes Vaultwarden answers errors in.
func TestParseAPIError(t *testing.T) {
	cases := []struct {
		body string
		msg  string
		code string
		two  bool
	}{
		{`{"message":"Invalid token"}`, "Invalid token", "", false},
		{`{"validationErrors":{"":["Username or password is incorrect. Try again"]}}`, "Username or password is incorrect. Try again", "", false},
		{`{"error":"invalid_grant","error_description":"Two factor required.","TwoFactorProviders":["0","1"]}`, "Two factor required.", "invalid_grant", true},
		// Vaultwarden 1.30.5 numbers the providers instead of quoting them.
		{`{"error":"invalid_grant","error_description":"Two factor required.","TwoFactorProviders":[0]}`, "Two factor required.", "invalid_grant", true},
		{`not json`, "not json", "", false},
	}
	for _, c := range cases {
		e := parseAPIError(400, []byte(c.body))
		if e.Message != c.msg || e.Code != c.code {
			t.Errorf("parseAPIError(%s) = %q %q", c.body, e.Message, e.Code)
		}
		if _, ok := needTwoFactor(e); ok != c.two {
			t.Errorf("needTwoFactor(%s) = %v, want %v", c.body, ok, c.two)
		}
	}
}

func TestLinkedFieldPasswordHistoryAndMatchDomainRoundTrip(t *testing.T) {
	s := encSession(t, "user-1")
	lid := vault.LinkedLoginUsername
	dom := vault.MatchDomain
	t1 := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)

	want := vault.Cipher{
		Type: vault.TypeLogin, Name: "LinkedTest",
		Login: &vault.Login{
			Username: "bob",
			Password: "current-password",
			URIs:     []vault.LoginURI{{URI: "https://example.com", Match: &dom}},
		},
		Fields: []vault.Field{
			{Name: "Username Alias", Type: vault.FieldLinked, LinkedID: &lid},
		},
		PasswordHistory: []vault.PasswordHistoryEntry{
			{Password: "older-password-1", LastUsedDate: t1},
		},
	}

	body, err := s.encryptCipher(want)
	if err != nil {
		t.Fatalf("encryptCipher: %v", err)
	}
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(raw), "older-password-1") {
		t.Fatal("passwordHistory leaked plaintext password on wire")
	}

	var wire WireCipher
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if len(wire.Fields) != 1 || wire.Fields[0].Type != 3 || wire.Fields[0].LinkedID == nil || *wire.Fields[0].LinkedID != lid || wire.Fields[0].Value != nil {
		t.Fatalf("wire linked field = %+v", wire.Fields)
	}

	wire.ID = "c-linked"
	got, err := s.decryptCipher(wire)
	if err != nil {
		t.Fatalf("decryptCipher: %v", err)
	}
	if len(got.Fields) != 1 || got.Fields[0].Type != vault.FieldLinked || got.Fields[0].LinkedID == nil || *got.Fields[0].LinkedID != lid {
		t.Fatalf("decrypted linked field = %+v", got.Fields)
	}
	if len(got.PasswordHistory) != 1 || got.PasswordHistory[0].Password != "older-password-1" || !got.PasswordHistory[0].LastUsedDate.Equal(t1) {
		t.Fatalf("decrypted passwordHistory = %+v", got.PasswordHistory)
	}
	if len(got.Login.URIs) != 1 || got.Login.URIs[0].Match == nil || *got.Login.URIs[0].Match != vault.MatchDomain {
		t.Fatalf("decrypted URI match = %+v", got.Login.URIs)
	}
}
