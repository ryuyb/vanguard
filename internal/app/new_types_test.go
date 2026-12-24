package app

import (
	"testing"

	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

func fillEditorField(t *testing.T, tt *ui.Tester, label, value string) {
	t.Helper()
	var err error
	for range 20 {
		if err = tt.Click(label); err == nil {
			break
		}
		tt.Scroll(ui.Point{X: 540, Y: 420}, 0, 120)
		tt.Frame()
	}
	if err != nil {
		t.Fatalf("click %q: %v", label, err)
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(value)
	tt.Frame()
}

func TestNewAndEditBankAccountItem(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	if err := tt.Click("New item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Bank account"); err != nil {
		t.Fatalf("select bank account type: %v", err)
	}
	tt.Frame()
	if !tt.HasText("BANK ACCOUNT DETAILS") {
		t.Fatalf("bank account section missing: %q", tt.Texts())
	}
	fillEditorField(t, tt, "Name", "Alma Bank")
	fillEditorField(t, tt, "Bank name", "Alma Credit Union")
	fillEditorField(t, tt, "Name on account", "Avery Chen")
	fillEditorField(t, tt, "Account type", "checking")
	fillEditorField(t, tt, "Account number", "192837465")
	fillEditorField(t, tt, "Routing number", "111000999")
	fillEditorField(t, tt, "Branch number", "0042")
	fillEditorField(t, tt, "PIN", "4821")
	fillEditorField(t, tt, "SWIFT code", "ALMACUS33")
	fillEditorField(t, tt, "IBAN", "DE12 123456")
	fillEditorField(t, tt, "Bank phone", "+86 10 5555 0100")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	c := a.vault.Peek().ByID(a.selected.Peek())
	want := vault.BankAccount{
		BankName: "Alma Credit Union", NameOnAccount: "Avery Chen", AccountType: "checking",
		AccountNumber: "192837465", RoutingNumber: "111000999", BranchNumber: "0042",
		PIN: "4821", SwiftCode: "ALMACUS33", IBAN: "DE12 123456", BankContactPhone: "+86 10 5555 0100",
	}
	if c.Type != vault.TypeBankAccount || c.Name != "Alma Bank" || c.BankAccount == nil || *c.BankAccount != want {
		t.Fatalf("stored bank account = %+v payload=%+v", c, c.BankAccount)
	}
	// Secrets are masked in the detail pane; non-secret fields show.
	if tt.HasText("192837465") || tt.HasText("4821") || tt.HasText("DE12 123456") {
		t.Fatalf("bank secret shown in the clear: %q", tt.Texts())
	}
	if !tt.HasText("Alma Credit Union") || !tt.HasText("Avery Chen") {
		t.Fatalf("bank detail fields missing: %q", tt.Texts())
	}

	// Reopen and edit; untouched fields stay intact.
	if err := tt.Click("Edit item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Edit Bank account") {
		t.Fatalf("edit form title missing: %q", tt.Texts())
	}
	fillEditorField(t, tt, "Name on account", "Avery L Chen")
	fillEditorField(t, tt, "Account number", "999888777")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	got := a.vault.Peek().ByID(c.ID)
	if got.BankAccount == nil {
		t.Fatal("bank account payload lost on edit")
	}
	want.NameOnAccount = "Avery L Chen"
	want.AccountNumber = "999888777"
	if *got.BankAccount != want {
		t.Fatalf("edited bank account = %+v, want %+v", *got.BankAccount, want)
	}
}

func TestNewAndEditDriversLicenseItem(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	if err := tt.Click("New item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Driver's license"); err != nil {
		t.Fatalf("select driver's license type: %v", err)
	}
	tt.Frame()
	if !tt.HasText("DRIVER'S LICENSE DETAILS") {
		t.Fatalf("driver's license section missing: %q", tt.Texts())
	}
	fillEditorField(t, tt, "Name", "Avery License")
	fillEditorField(t, tt, "First name", "Avery")
	fillEditorField(t, tt, "Middle name", "M")
	fillEditorField(t, tt, "Last name", "Chen")
	fillEditorField(t, tt, "License Number", "D12345678")
	fillEditorField(t, tt, "Date of birth", "1990-01-02")
	fillEditorField(t, tt, "Issuing country", "China")
	fillEditorField(t, tt, "Issuing state", "Beijing")
	fillEditorField(t, tt, "Issuing authority", "Beijing Traffic Bureau")
	fillEditorField(t, tt, "Issue date", "2024-01-01")
	fillEditorField(t, tt, "Expiration date", "2034-01-01")
	fillEditorField(t, tt, "License class", "C1")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	c := a.vault.Peek().ByID(a.selected.Peek())
	want := vault.DriversLicense{
		FirstName: "Avery", MiddleName: "M", LastName: "Chen", DateOfBirth: "1990-01-02",
		LicenseNumber: "D12345678", IssuingCountry: "China", IssuingState: "Beijing",
		IssueDate: "2024-01-01", ExpirationDate: "2034-01-01",
		IssuingAuthority: "Beijing Traffic Bureau", LicenseClass: "C1",
	}
	if c.Type != vault.TypeDriversLicense || c.Name != "Avery License" || c.DriversLicense == nil || *c.DriversLicense != want {
		t.Fatalf("stored license = %+v payload=%+v", c, c.DriversLicense)
	}
	if tt.HasText("D12345678") {
		t.Fatalf("license number shown in the clear: %q", tt.Texts())
	}
	if !tt.HasText("Beijing Traffic Bureau") || !tt.HasText("2034-01-01") {
		t.Fatalf("license detail fields missing: %q", tt.Texts())
	}

	if err := tt.Click("Edit item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Edit Driver's license") {
		t.Fatalf("edit form title missing: %q", tt.Texts())
	}
	fillEditorField(t, tt, "License Number", "D98765432")
	fillEditorField(t, tt, "Issuing state", "Shanghai")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	got := a.vault.Peek().ByID(c.ID)
	if got.DriversLicense == nil {
		t.Fatal("driver's license payload lost on edit")
	}
	want.LicenseNumber = "D98765432"
	want.IssuingState = "Shanghai"
	if *got.DriversLicense != want {
		t.Fatalf("edited license = %+v, want %+v", *got.DriversLicense, want)
	}
}

func TestNewAndEditPassportItem(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	if err := tt.Click("New item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Passport"); err != nil {
		t.Fatalf("select passport type: %v", err)
	}
	tt.Frame()
	if !tt.HasText("PASSPORT DETAILS") {
		t.Fatalf("passport section missing: %q", tt.Texts())
	}
	fillEditorField(t, tt, "Name", "Avery Passport")
	fillEditorField(t, tt, "Given name", "Avery")
	fillEditorField(t, tt, "Surname", "Chen")
	fillEditorField(t, tt, "Date of birth", "1990-01-02")
	fillEditorField(t, tt, "Sex", "F")
	fillEditorField(t, tt, "Place of birth", "Beijing")
	fillEditorField(t, tt, "Nationality", "China")
	fillEditorField(t, tt, "Passport Number", "P12345678")
	fillEditorField(t, tt, "Passport type", "Regular")
	fillEditorField(t, tt, "National ID number", "11010119900102000X")
	fillEditorField(t, tt, "Issuing country", "China")
	fillEditorField(t, tt, "Issuing authority", "Beijing Exit-Entry")
	fillEditorField(t, tt, "Issue date", "2020-01-01")
	fillEditorField(t, tt, "Expiration date", "2030-01-01")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	c := a.vault.Peek().ByID(a.selected.Peek())
	want := vault.Passport{
		Surname: "Chen", GivenName: "Avery", DateOfBirth: "1990-01-02", Sex: "F",
		BirthPlace: "Beijing", Nationality: "China", IssuingCountry: "China",
		PassportNumber: "P12345678", PassportType: "Regular",
		NationalIdentificationNumber: "11010119900102000X",
		IssuingAuthority:             "Beijing Exit-Entry", IssueDate: "2020-01-01", ExpirationDate: "2030-01-01",
	}
	if c.Type != vault.TypePassport || c.Name != "Avery Passport" || c.Passport == nil || *c.Passport != want {
		t.Fatalf("stored passport = %+v payload=%+v", c, c.Passport)
	}
	if tt.HasText("P12345678") || tt.HasText("11010119900102000X") {
		t.Fatalf("passport secret shown in the clear: %q", tt.Texts())
	}
	if !tt.HasText("Beijing Exit-Entry") || !tt.HasText("Regular") {
		t.Fatalf("passport detail fields missing: %q", tt.Texts())
	}

	if err := tt.Click("Edit item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Edit Passport") {
		t.Fatalf("edit form title missing: %q", tt.Texts())
	}
	fillEditorField(t, tt, "Passport Number", "P87654321")
	fillEditorField(t, tt, "Nationality", "Singapore")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	got := a.vault.Peek().ByID(c.ID)
	if got.Passport == nil {
		t.Fatal("passport payload lost on edit")
	}
	want.PassportNumber = "P87654321"
	want.Nationality = "Singapore"
	if *got.Passport != want {
		t.Fatalf("edited passport = %+v, want %+v", *got.Passport, want)
	}
}

// Secret fields of the new types copy only through the concealed clipboard
// path with re-prompt support, while non-secret fields copy normally.
func TestNewTypesDetailCopyProtection(t *testing.T) {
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

	a := openVault()
	a.vault.Update(func(v vault.Vault) vault.Vault {
		return v.Upsert(vault.Cipher{
			ID: "bank", Type: vault.TypeBankAccount, Name: "Bank",
			BankAccount: &vault.BankAccount{
				BankName: "Alma Credit Union", AccountNumber: "192837465", PIN: "4821",
				SwiftCode: "ALMACUS33", IBAN: "DE12 123456",
			},
		})
	})
	a.selected.Set("bank")
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()

	// Non-secret field copies plainly.
	if err := tt.Click("Copy bank name"); err != nil {
		t.Fatalf("copy bank name: %v", err)
	}
	tt.Frame()
	if got := last(); got.text != "Alma Credit Union" || got.concealed {
		t.Fatalf("bank name copy = %+v, want plain", got)
	}
	// Account number copies concealed and never shows in the clear first.
	if err := tt.Click("Copy account number"); err != nil {
		t.Fatalf("copy account number: %v", err)
	}
	tt.Frame()
	if got := last(); got.text != "192837465" || !got.concealed {
		t.Fatalf("account number copy = %+v, want concealed", got)
	}
	if tt.HasText("192837465") {
		t.Fatalf("account number revealed in the detail pane: %q", tt.Texts())
	}

	// Re-prompt item gates secret copies behind the master password.
	a.vault.Update(func(v vault.Vault) vault.Vault {
		c := v.ByID("bank")
		c.Reprompt = 1
		return v.Put(c)
	})
	tt.Frame()
	before := len(writes)
	if err := tt.Click("Copy pin"); err != nil {
		t.Fatalf("copy pin: %v", err)
	}
	tt.Frame()
	if len(writes) != before {
		t.Fatal("PIN copied before re-prompt verification")
	}
	if a.repromptReq.Peek() == nil {
		t.Fatalf("no re-prompt dialog for secret field copy: %q", tt.Texts())
	}
}

// The generic list and bulk operations work for the new types without
// skipping them as read-only: favorite, move, trash, restore, search, type
// filter and permanent delete.
func TestNewTypeItemLifecycleOperations(t *testing.T) {
	a := openVault()
	a.vault.Update(func(v vault.Vault) vault.Vault {
		v = v.Upsert(vault.Cipher{
			ID: "bank", Type: vault.TypeBankAccount, Name: "Alma Bank", FolderID: "work",
			BankAccount: &vault.BankAccount{BankName: "Alma Credit Union", AccountNumber: "192837465"},
		})
		v = v.Upsert(vault.Cipher{
			ID: "license", Type: vault.TypeDriversLicense, Name: "Avery License",
			DriversLicense: &vault.DriversLicense{FirstName: "Avery", LastName: "Chen", LicenseNumber: "D123"},
		})
		v = v.Upsert(vault.Cipher{
			ID: "passport", Type: vault.TypePassport, Name: "Avery Passport",
			Passport: &vault.Passport{GivenName: "Avery", Surname: "Chen", PassportNumber: "P123"},
		})
		return v
	})

	// Type filter and search find them; secrets do not leak.
	if got := a.vault.Peek().SearchAll("type:bank"); len(got) != 1 || got[0].ID != "bank" {
		t.Fatalf("type:bank = %+v", got)
	}
	if got := a.vault.Peek().SearchAll("type:license"); len(got) != 1 || got[0].ID != "license" {
		t.Fatalf("type:license = %+v", got)
	}
	if got := a.vault.Peek().SearchAll("type:passport"); len(got) != 1 || got[0].ID != "passport" {
		t.Fatalf("type:passport = %+v", got)
	}
	if got := a.vault.Peek().SearchAll("P123"); len(got) != 0 {
		t.Fatalf("passport number leaked into search: %+v", got)
	}
	a.kind.Set(vault.TypeBankAccount)
	if got := a.shown.Peek(); len(got) != 1 || got[0].ID != "bank" {
		t.Fatalf("category filter on bank = %+v", got)
	}
	a.kind.Set(0)

	// Favorite, move and bulk trash/restore.
	a.setFavoriteMany([]string{"bank", "license", "passport"}, true)
	for _, id := range []string{"bank", "license", "passport"} {
		if !a.vault.Peek().ByID(id).Favorite {
			t.Errorf("%s not favorited", id)
		}
	}
	a.moveCiphersToFolder([]string{"license", "passport"}, "personal")
	for _, id := range []string{"license", "passport"} {
		if a.vault.Peek().ByID(id).FolderID != "personal" {
			t.Errorf("%s not moved to personal: %q", id, a.vault.Peek().ByID(id).FolderID)
		}
	}
	a.trashMany([]string{"bank", "license", "passport"}, true)
	for _, id := range []string{"bank", "license", "passport"} {
		c := a.vault.Peek().ByID(id)
		if c.DeletedAt == nil {
			t.Errorf("%s was not trashed", id)
			continue
		}
	}
	a.trashMany([]string{"bank", "license", "passport"}, false)
	for _, id := range []string{"bank", "license", "passport"} {
		if got := a.vault.Peek().ByID(id); got.DeletedAt != nil {
			t.Errorf("%s was not restored", id)
		}
	}
	// A clone keeps the payload and clears transient fields.
	orig := a.vault.Peek().ByID("passport")
	cloned := orig.Clone(" - Clone")
	if cloned.Passport == nil || *cloned.Passport != *orig.Passport {
		t.Fatalf("clone payload = %+v", cloned.Passport)
	}
	// Permanent delete works for the new types too.
	a.deleteManyForever([]string{"bank", "license", "passport"})
	if !a.confirmOpen.Peek() {
		t.Fatal("delete-forever confirmation did not open")
	}
	a.confirmDo()
	for _, id := range []string{"bank", "license", "passport"} {
		if a.vault.Peek().ByID(id).ID != "" {
			t.Errorf("%s still in the vault after permanent delete", id)
		}
	}
}

// The fake server path mirrors the real-service mode: create, update, trash,
// restore and delete all work through the server session for the new types,
// with the payload preserved in the server's raw JSON.
func TestRemoteNewTypesCRUD(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()
	a, tt := newRemoteApp(t, f)

	// Create a bank account through the editor.
	if err := tt.Click("New item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Bank account"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	fillEditorField(t, tt, "Name", "Remote Bank")
	fillEditorField(t, tt, "Bank name", "Remote Credit Union")
	fillEditorField(t, tt, "Account number", "192837465")
	fillEditorField(t, tt, "PIN", "4821")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		for _, c := range a.vault.Peek().Ciphers {
			if c.Name == "Remote Bank" {
				return true
			}
		}
		return false
	})
	var bank vault.Cipher
	for _, c := range a.vault.Peek().Ciphers {
		if c.Name == "Remote Bank" {
			bank = c
		}
	}
	if bank.Type != vault.TypeBankAccount || bank.BankAccount == nil ||
		bank.BankAccount.BankName != "Remote Credit Union" || bank.BankAccount.AccountNumber != "192837465" ||
		bank.BankAccount.PIN != "4821" {
		t.Fatalf("remote bank = %+v payload=%+v", bank, bank.BankAccount)
	}
	if bank.RevisionDate == "" || len(bank.Raw) == 0 {
		t.Fatalf("remote bank lost raw/revision: %q raw=%d", bank.RevisionDate, len(bank.Raw))
	}

	// Edit it through the editor.
	a.editCipher(bank)
	tt.Frame()
	fillEditorField(t, tt, "Name on account", "Avery Chen")
	fillEditorField(t, tt, "Account number", "555444333")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		c := a.vault.Peek().ByID(bank.ID)
		return c.BankAccount != nil && c.BankAccount.AccountNumber == "555444333"
	})
	editedBank := a.vault.Peek().ByID(bank.ID)
	if editedBank.BankAccount.NameOnAccount != "Avery Chen" || editedBank.BankAccount.PIN != "4821" ||
		editedBank.BankAccount.BankName != "Remote Credit Union" {
		t.Fatalf("edited remote bank = %+v", editedBank.BankAccount)
	}

	// Create, update, trash, restore and delete the other two new types via
	// the same server path.
	for _, seed := range []vault.Cipher{
		{
			Type: vault.TypeDriversLicense, Name: "Remote License",
			DriversLicense: &vault.DriversLicense{
				FirstName: "Avery", LastName: "Chen", LicenseNumber: "D12345678",
				IssuingState: "Beijing", ExpirationDate: "2034-01-01",
			},
		},
		{
			Type: vault.TypePassport, Name: "Remote Passport",
			Passport: &vault.Passport{
				Surname: "Chen", GivenName: "Avery", PassportNumber: "P12345678",
				NationalIdentificationNumber: "11010119900102000X", IssuingCountry: "China",
			},
		},
	} {
		a.commit(seed, false)
		waitFor(t, tt, func() bool {
			for _, c := range a.vault.Peek().Ciphers {
				if c.Name == seed.Name && c.RevisionDate != "" && len(c.Raw) > 0 {
					return true
				}
			}
			return false
		})
		var stored vault.Cipher
		for _, c := range a.vault.Peek().Ciphers {
			if c.Name == seed.Name {
				stored = c
			}
		}
		switch seed.Type {
		case vault.TypeDriversLicense:
			if stored.DriversLicense == nil || stored.DriversLicense.LicenseNumber != "D12345678" {
				t.Fatalf("remote license = %+v", stored.DriversLicense)
			}
			updated := stored
			dl := *updated.DriversLicense
			dl.LicenseNumber = "D99999999"
			updated.DriversLicense = &dl
			a.commit(updated, true)
			waitFor(t, tt, func() bool {
				c := a.vault.Peek().ByID(stored.ID)
				return c.DriversLicense != nil && c.DriversLicense.LicenseNumber == "D99999999"
			})
		case vault.TypePassport:
			if stored.Passport == nil || stored.Passport.PassportNumber != "P12345678" {
				t.Fatalf("remote passport = %+v", stored.Passport)
			}
			updated := stored
			pp := *updated.Passport
			pp.PassportNumber = "P99999999"
			updated.Passport = &pp
			a.commit(updated, true)
			waitFor(t, tt, func() bool {
				c := a.vault.Peek().ByID(stored.ID)
				return c.Passport != nil && c.Passport.PassportNumber == "P99999999"
			})
		}
		// Trash and restore through the remote session.
		a.TrashCipher(stored, true)
		waitFor(t, tt, func() bool {
			return a.vault.Peek().ByID(stored.ID).DeletedAt != nil
		})
		a.TrashCipher(stored, false)
		waitFor(t, tt, func() bool {
			return a.vault.Peek().ByID(stored.ID).DeletedAt == nil
		})
		// Delete forever (confirm) through the remote session.
		a.deleteForever(a.vault.Peek().ByID(stored.ID))
		if !a.confirmOpen.Peek() {
			t.Fatal("delete confirmation did not open for remote new type")
		}
		a.confirmDo()
		waitFor(t, tt, func() bool {
			return a.vault.Peek().ByID(stored.ID).ID == ""
		})
	}
	// The bank item is cleaned up as well.
	a.deleteForever(a.vault.Peek().ByID(bank.ID))
	if a.confirmOpen.Peek() {
		a.confirmDo()
	}
}
