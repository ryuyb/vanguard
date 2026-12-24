package launcher

import (
	"testing"

	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

func newTypesDetailVault() vault.Vault {
	return vault.Vault{
		Ciphers: []vault.Cipher{
			{
				ID: "bank", Type: vault.TypeBankAccount, Name: "Alma Bank",
				BankAccount: &vault.BankAccount{
					BankName: "Alma Credit Union", NameOnAccount: "Avery Chen", AccountType: "checking",
					AccountNumber: "192837465", RoutingNumber: "111000999", PIN: "4821",
					SwiftCode: "ALMACUS33", IBAN: "DE12 123456", BankContactPhone: "555-0100",
				},
			},
			{
				ID: "license", Type: vault.TypeDriversLicense, Name: "Avery License",
				DriversLicense: &vault.DriversLicense{
					FirstName: "Avery", MiddleName: "M", LastName: "Chen", LicenseNumber: "D12345678",
					DateOfBirth: "1990-01-02", IssuingCountry: "China", IssuingState: "Beijing",
					IssuingAuthority: "Beijing Traffic Bureau", IssueDate: "2024-01-01",
					ExpirationDate: "2034-01-01", LicenseClass: "C1",
				},
			},
			{
				ID: "passport", Type: vault.TypePassport, Name: "Avery Passport",
				Passport: &vault.Passport{
					Surname: "Chen", GivenName: "Avery", DateOfBirth: "1990-01-02", Sex: "F",
					BirthPlace: "Beijing", Nationality: "China", IssuingCountry: "China",
					PassportNumber: "P12345678", PassportType: "Regular",
					NationalIdentificationNumber: "11010119900102000X",
					IssuingAuthority:             "Beijing Exit-Entry", IssueDate: "2020-01-01", ExpirationDate: "2030-01-01",
				},
			},
		},
	}
}

func TestQuickAccessFindsNewItemTypes(t *testing.T) {
	v := ui.NewSignalFunc(newTypesDetailVault(), func(a, b vault.Vault) bool { return false })
	l := New(v, func() bool { return true }, func(vault.Cipher) {})
	tt := ui.NewTester(l.view, 680, 420)
	tt.Frame()

	// The list shows the new types' subtitles.
	for _, want := range []string{"Alma Bank", "Alma Credit Union", "Avery License", "Avery Chen, Beijing", "Avery Passport", "Avery Chen, China"} {
		if !tt.HasText(want) {
			t.Errorf("quick access list missing %q: %q", want, tt.Texts())
		}
	}
	// Searching by non-secret identifying text finds each item.
	for _, tc := range []struct{ q, id string }{
		{"type:bank", "bank"},
		{"type:license", "license"},
		{"type:passport", "passport"},
		{"alma credit", "bank"},
		{"Beijing Traffic", "license"},
	} {
		l.query.Set(tc.q)
		tt.Frame()
		res := l.results.Peek()
		if len(res) != 1 || res[0].ID != tc.id {
			t.Errorf("query %q results = %+v, want %s", tc.q, res, tc.id)
		}
	}
	// Secret values are excluded from search.
	for _, q := range []string{"192837465", "D12345678", "P12345678", "11010119900102000X"} {
		l.query.Set(q)
		tt.Frame()
		if res := l.results.Peek(); len(res) != 0 {
			t.Errorf("secret query %q found %+v", q, res)
		}
	}
}

func TestDetailNewItemTypesMaskAndCopy(t *testing.T) {
	type write struct {
		text      string
		concealed bool
	}
	var writes []write
	old := clipboardWrite
	clipboardWrite = func(_ *ui.Context, text string, concealed bool) {
		writes = append(writes, write{text, concealed})
	}
	t.Cleanup(func() { clipboardWrite = old })
	last := func() write {
		if len(writes) == 0 {
			t.Fatal("nothing copied")
		}
		return writes[len(writes)-1]
	}

	v := ui.NewSignalFunc(newTypesDetailVault(), func(a, b vault.Vault) bool { return false })
	l := New(v, func() bool { return true }, func(vault.Cipher) {})
	tt := ui.NewTester(l.view, 680, 420)
	tt.Frame()

	open := func(id string) {
		t.Helper()
		l.chosen.Set(id)
		tt.Frame()
		tt.Key(0, ui.KeyRight)
		tt.Frame()
		if l.detailID.Peek() != id {
			t.Fatalf("detailID = %q, want %s", l.detailID.Peek(), id)
		}
	}

	// Bank account: first field copies plainly; masked account number copies
	// through the concealed path.
	open("bank")
	if !tt.HasText("Alma Credit Union") || !tt.HasText("bank name") {
		t.Fatalf("bank detail text missing: %q", tt.Texts())
	}
	if tt.HasText("192837465") {
		t.Fatalf("bank account number shown in the clear: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := last(); got.text != "Alma Credit Union" || got.concealed {
		t.Fatalf("bank name copy = %+v, want plain", got)
	}
	l.fieldSel.Set(3) // Account number
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := last(); got.text != "192837465" || !got.concealed {
		t.Fatalf("account number copy = %+v, want concealed", got)
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()

	// Driver's license: license number is secret; names copy plainly.
	open("license")
	if !tt.HasText("Avery") || !tt.HasText("Beijing Traffic Bureau") {
		t.Fatalf("license detail text missing: %q", tt.Texts())
	}
	if tt.HasText("D12345678") {
		t.Fatalf("license number shown in the clear: %q", tt.Texts())
	}
	l.fieldSel.Set(3) // License number
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := last(); got.text != "D12345678" || !got.concealed {
		t.Fatalf("license number copy = %+v, want concealed", got)
	}
	tt.Key(0, ui.KeyLeft)
	tt.Frame()

	// Passport: passport number and national ID are secret.
	open("passport")
	if !tt.HasText("Avery") || !tt.HasText("China") {
		t.Fatalf("passport detail text missing: %q", tt.Texts())
	}
	if tt.HasText("P12345678") || tt.HasText("11010119900102000X") {
		t.Fatalf("passport secrets shown in the clear: %q", tt.Texts())
	}
	l.fieldSel.Set(6) // Passport number
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := last(); got.text != "P12345678" || !got.concealed {
		t.Fatalf("passport number copy = %+v, want concealed", got)
	}
	l.fieldSel.Set(8) // National ID number
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if got := last(); got.text != "11010119900102000X" || !got.concealed {
		t.Fatalf("national ID copy = %+v, want concealed", got)
	}
	// Hidden by organization policy: secrets are not copyable at all.
	orgVault := newTypesDetailVault()
	orgVault.Ciphers[2].OrganizationID = "org-1"
	orgVault.Ciphers[2].ViewPassword = false
	v2 := ui.NewSignalFunc(orgVault, func(a, b vault.Vault) bool { return false })
	l2 := New(v2, func() bool { return true }, func(vault.Cipher) {})
	tt2 := ui.NewTester(l2.view, 680, 420)
	tt2.Frame()
	l2.chosen.Set("passport")
	tt2.Frame()
	tt2.Key(0, ui.KeyRight)
	tt2.Frame()
	before := len(writes)
	l2.fieldSel.Set(6)
	tt2.Key(0, ui.KeyEnter)
	tt2.Frame()
	if len(writes) != before {
		t.Fatalf("hidden-by-org passport number was copied: %+v", writes[before:])
	}
}
