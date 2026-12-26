package vault

import (
	"strings"
	"testing"
)

func TestNewCipherTypesSupportedAndLabeled(t *testing.T) {
	for _, typ := range []CipherType{
		TypeLogin, TypeNote, TypeCard, TypeIdentity, TypeSSHKey,
		TypeBankAccount, TypeDriversLicense, TypePassport,
	} {
		if !typ.Supported() {
			t.Errorf("type %d should be supported", typ)
		}
		if typ.Label() == "" || typ.Noun() == "" {
			t.Errorf("type %d missing labels: %q / %q", typ, typ.Label(), typ.Noun())
		}
		c := Cipher{Type: typ, Name: "Item"}
		if c.ReadOnly() || !c.CanEdit() || !c.CanClone() || !c.CanModifyPersonalMeta() || !c.CanDeleteIn(Vault{}) {
			t.Errorf("type %d permissions = readOnly:%v edit:%v clone:%v meta:%v delete:%v",
				typ, c.ReadOnly(), c.CanEdit(), c.CanClone(), c.CanModifyPersonalMeta(), c.CanDeleteIn(Vault{}))
		}
	}
	if CipherType(9).Supported() || !(Cipher{Type: CipherType(9), Name: "Future"}).ReadOnly() {
		t.Fatal("an unknown future cipher type should stay read-only")
	}
}

func TestNewCipherPayloadCloneIsDeep(t *testing.T) {
	b := &BankAccount{BankName: "Bank", AccountNumber: "123", PIN: "9999"}
	d := &DriversLicense{FirstName: "Avery", LicenseNumber: "D123"}
	p := &Passport{Surname: "Chen", PassportNumber: "P123", NationalIdentificationNumber: "ID1"}
	c := Cipher{ID: "1", Type: TypePassport, Name: "ID", BankAccount: b, DriversLicense: d, Passport: p}
	cl := c.Clone(" - Clone")
	if cl.ID != "" || cl.Name != "ID - Clone" {
		t.Fatalf("clone header = %+v", cl)
	}
	if cl.BankAccount == b || cl.DriversLicense == d || cl.Passport == p {
		t.Fatal("clone aliases payload pointers")
	}
	if *cl.BankAccount != *b || *cl.DriversLicense != *d || *cl.Passport != *p {
		t.Fatal("clone changed payload values")
	}
	cl.Passport.NationalIdentificationNumber = "ID2"
	if p.NationalIdentificationNumber != "ID1" {
		t.Fatal("mutating clone changed original payload")
	}
}

func TestNewCipherSearchAndSubtitles(t *testing.T) {
	v := Vault{Ciphers: []Cipher{
		{ID: "bank", Type: TypeBankAccount, Name: "Alma Bank", BankAccount: &BankAccount{
			BankName: "Alma Credit Union", NameOnAccount: "Avery Chen", AccountType: "checking",
			AccountNumber: "987654321", RoutingNumber: "111000999", BranchNumber: "0042",
			PIN: "4821", SwiftCode: "ALMACUS33", IBAN: "DE998877",
		}},
		{ID: "license", Type: TypeDriversLicense, Name: "My License", DriversLicense: &DriversLicense{
			FirstName: "Avery", LastName: "Chen", IssuingState: "Beijing", LicenseNumber: "D777777",
		}},
		{ID: "passport", Type: TypePassport, Name: "My Passport", Passport: &Passport{
			GivenName: "Avery", Surname: "Chen", IssuingCountry: "China",
			PassportNumber: "P777777", NationalIdentificationNumber: "NID777777",
		}},
	}}

	// Non-secret identifying fields are searchable.
	for _, q := range []string{"alma credit", "avery", "checking", "111000999", "0042", "Beijing", "passport", "China"} {
		if got := v.SearchAll(q); len(got) == 0 {
			t.Errorf("search %q found nothing", q)
		}
	}
	// Secrets never leak into free-text search.
	for _, secret := range []string{"987654321", "4821", "ALMACUS33", "DE998877", "D777777", "P777777", "NID777777"} {
		if got := v.SearchAll(secret); len(got) != 0 {
			t.Errorf("secret %q leaked into search: %+v", secret, got)
		}
	}
	// Type filters understand the new types and numeric ids.
	for _, tc := range []struct {
		q    string
		id   string
		typ  CipherType
		want int
	}{
		{"type:bank", "bank", TypeBankAccount, 1},
		{"type:bankaccount", "bank", TypeBankAccount, 1},
		{"type:6", "bank", TypeBankAccount, 1},
		{"type:license", "license", TypeDriversLicense, 1},
		{"type:driverslicense", "license", TypeDriversLicense, 1},
		{"type:7", "license", TypeDriversLicense, 1},
		{"type:passport", "passport", TypePassport, 1},
		{"type:8", "passport", TypePassport, 1},
	} {
		got := v.SearchAll(tc.q)
		if len(got) != tc.want || len(got) > 0 && (got[0].ID != tc.id || got[0].Type != tc.typ) {
			t.Errorf("SearchAll(%q) = %+v", tc.q, got)
		}
		if got := v.Matching(Filter{Type: tc.typ}); len(got) != tc.want {
			t.Errorf("filter type %d = %+v", tc.typ, got)
		}
	}

	// Subtitles mirror the official clients.
	if got := v.ByID("bank").Subtitle(); got != "Alma Credit Union" {
		t.Errorf("bank subtitle = %q", got)
	}
	if got := v.ByID("license").Subtitle(); got != "Avery Chen, Beijing" {
		t.Errorf("license subtitle = %q", got)
	}
	if got := v.ByID("passport").Subtitle(); got != "Avery Chen, China" {
		t.Errorf("passport subtitle = %q", got)
	}
	if !strings.Contains(Describe(v.ByID("passport"), v), "Passport") {
		t.Errorf("Describe passport = %q", Describe(v.ByID("passport"), v))
	}
}

func TestBlobEncryptedCipherReadOnly(t *testing.T) {
	v := Vault{
		Organizations: []Organization{{ID: "org-1", Name: "Acme", Enabled: true, Status: 2, Type: OrgRoleOwner}},
		Collections:   []Collection{{ID: "col-1", OrganizationID: "org-1", Name: "Eng", Manage: true}},
	}
	decrypted := Cipher{
		ID:             "blob-ok",
		Type:           TypeLogin,
		Name:           "GitHub V2",
		BlobEncrypted:  true,
		OrganizationID: "org-1",
		CollectionIDs:  []string{"col-1"},
		Edit:           true,
		ViewPassword:   true,
	}
	if decrypted.ReadOnly() {
		t.Fatal("decrypted BlobEncrypted cipher must be editable")
	}
	if !decrypted.CanEdit() || !decrypted.CanClone() || !decrypted.CanModifyPersonalMeta() || !decrypted.CanArchive() {
		t.Fatal("decrypted BlobEncrypted cipher should permit personal/edit/clone/archive mutations")
	}
	if !decrypted.CanDeleteIn(v) || !decrypted.CanRestoreIn(v) || !decrypted.CanAssignCollectionsIn(v) {
		t.Fatal("decrypted BlobEncrypted cipher should permit delete/restore/assign mutations")
	}

	unreadable := Cipher{
		ID:             "blob-1",
		Type:           TypeLogin,
		BlobEncrypted:  true,
		BlobUnreadable: true,
		OrganizationID: "org-1",
		CollectionIDs:  []string{"col-1"},
		Edit:           true,
		ViewPassword:   true,
	}
	if !unreadable.ReadOnly() {
		t.Fatal("BlobUnreadable cipher must be ReadOnly")
	}
	if unreadable.CanEdit() || unreadable.CanClone() || unreadable.CanModifyPersonalMeta() || unreadable.CanArchive() {
		t.Fatal("BlobUnreadable cipher unexpectedly permits personal/edit/clone/archive mutations")
	}
	if unreadable.CanDeleteIn(v) || unreadable.CanRestoreIn(v) || unreadable.CanAssignCollectionsIn(v) {
		t.Fatal("BlobUnreadable cipher unexpectedly permits delete/restore/assign mutations")
	}
}
