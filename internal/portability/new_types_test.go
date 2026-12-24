package portability

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

func sampleNewTypesVault() vault.Vault {
	return vault.Vault{
		Folders: []vault.Folder{{ID: "f-fin", Name: "Finance"}},
		Ciphers: []vault.Cipher{
			{
				ID: "c-bank", Type: vault.TypeBankAccount, Name: "Alma Bank", FolderID: "f-fin", Favorite: true,
				Notes: "Primary account",
				BankAccount: &vault.BankAccount{
					BankName: "Alma Credit Union", NameOnAccount: "Avery Chen", AccountType: "checking",
					AccountNumber: "192837465", RoutingNumber: "111000999", BranchNumber: "0042",
					PIN: "4821", SwiftCode: "ALMACUS33", IBAN: "DE12 123456", BankContactPhone: "+86 10 5555 0100",
				},
			},
			{
				ID: "c-license", Type: vault.TypeDriversLicense, Name: "Avery License",
				DriversLicense: &vault.DriversLicense{
					FirstName: "Avery", MiddleName: "M", LastName: "Chen", DateOfBirth: "1990-01-02",
					LicenseNumber: "D12345678", IssuingCountry: "China", IssuingState: "Beijing",
					IssueDate: "2024-01-01", ExpirationDate: "2034-01-01",
					IssuingAuthority: "Beijing Traffic Bureau", LicenseClass: "C1",
				},
			},
			{
				ID: "c-passport", Type: vault.TypePassport, Name: "Avery Passport",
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

func assertNewTypesVault(t *testing.T, got vault.Vault) {
	t.Helper()
	if len(got.Ciphers) != 3 {
		t.Fatalf("ciphers = %d, want 3", len(got.Ciphers))
	}
	want := sampleNewTypesVault()
	byType := map[vault.CipherType]vault.Cipher{}
	for _, c := range got.Ciphers {
		byType[c.Type] = c
	}
	b := byType[vault.TypeBankAccount]
	if b.BankAccount == nil || *b.BankAccount != *want.Ciphers[0].BankAccount {
		t.Errorf("bank account = %+v", b.BankAccount)
	}
	if b.Name != "Alma Bank" || b.Notes != "Primary account" || !b.Favorite || b.FolderID == "" {
		t.Errorf("bank metadata = %+v", b)
	}
	d := byType[vault.TypeDriversLicense]
	if d.DriversLicense == nil || *d.DriversLicense != *want.Ciphers[1].DriversLicense {
		t.Errorf("driver's license = %+v", d.DriversLicense)
	}
	p := byType[vault.TypePassport]
	if p.Passport == nil || *p.Passport != *want.Ciphers[2].Passport {
		t.Errorf("passport = %+v", p.Passport)
	}
}

func TestNewTypesBitwardenJSONRoundTrip(t *testing.T) {
	v := sampleNewTypesVault()
	data, stats, err := Export(v, ExportOptions{Format: FormatBitwardenJSON})
	if err != nil {
		t.Fatalf("export json: %v", err)
	}
	if stats.ExportedCiphers != 3 || stats.SkippedCiphers != 0 {
		t.Fatalf("stats = %+v", stats)
	}
	// The exported JSON uses the official payload keys.
	for _, key := range []string{`"bankAccount"`, `"driversLicense"`, `"passport"`, `"bankName"`, `"issuingAuthority"`, `"nationalIdentificationNumber"`} {
		if !strings.Contains(string(data), key) {
			t.Errorf("exported JSON missing %s", key)
		}
	}
	bundle, err := Parse(data, ParseOptions{Filename: "backup.json"})
	if err != nil {
		t.Fatalf("parse json: %v", err)
	}
	if len(bundle.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %+v", bundle.Warnings)
	}
	merged, imported, _ := ApplyImportLocal(vault.Vault{}, PlanImport(vault.Vault{}, bundle, "", false))
	if imported != 3 {
		t.Fatalf("imported = %d, want 3", imported)
	}
	assertNewTypesVault(t, merged)

	// Encrypted JSON with fast Argon2id also round-trips every field.
	fastArgon := crypto.KDFParams{Type: crypto.KDFArgon2id, Iterations: 1, Memory: 8, Parallelism: 1}
	enc, _, err := Export(v, ExportOptions{Format: FormatBitwardenEncryptedJSON, Password: "backup-passphrase", KDF: fastArgon})
	if err != nil {
		t.Fatalf("export encrypted: %v", err)
	}
	encBundle, err := Parse(enc, ParseOptions{Filename: "enc.json", Password: "backup-passphrase"})
	if err != nil {
		t.Fatalf("parse encrypted: %v", err)
	}
	encMerged, _, _ := ApplyImportLocal(vault.Vault{}, PlanImport(vault.Vault{}, encBundle, "", false))
	assertNewTypesVault(t, encMerged)
}

func TestNewTypesBitwardenZIPRoundTrip(t *testing.T) {
	v := sampleNewTypesVault()
	data, stats, err := Export(v, ExportOptions{Format: FormatBitwardenZIP})
	if err != nil {
		t.Fatalf("export zip: %v", err)
	}
	if stats.ExportedCiphers != 3 {
		t.Fatalf("stats = %+v", stats)
	}
	bundle, err := Parse(data, ParseOptions{Filename: "backup.zip"})
	if err != nil {
		t.Fatalf("parse zip: %v", err)
	}
	merged, _, _ := ApplyImportLocal(vault.Vault{}, PlanImport(vault.Vault{}, bundle, "", false))
	assertNewTypesVault(t, merged)
}

func TestNewTypesBitwardenCSVSkipsWithCount(t *testing.T) {
	v := sampleNewTypesVault()
	_, stats, err := Export(v, ExportOptions{Format: FormatBitwardenCSV})
	if err != nil {
		t.Fatalf("export csv: %v", err)
	}
	if stats.ExportedCiphers != 0 || stats.SkippedCiphers != 3 {
		t.Fatalf("csv stats = %+v, want 0 exported / 3 skipped", stats)
	}
}

func TestBitwardenImportWarnsOnUnsupportedNewTypeFields(t *testing.T) {
	doc := map[string]any{
		"encrypted": false,
		"folders":   []any{},
		"items": []any{
			map[string]any{
				"type": vault.TypeBankAccount, "name": "Bank",
				"bankAccount": map[string]any{
					"bankName": "B", "accountNumber": "12345", "futureField": "kept in source only",
				},
			},
			map[string]any{
				"type": vault.TypeDriversLicense, "name": "License",
				"driversLicense": map[string]any{
					"licenseNumber": "D1", "futureLicenseField": 7,
				},
			},
		},
	}
	raw, _ := json.Marshal(doc)
	bundle, err := Parse(raw, ParseOptions{Filename: "import.json"})
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(bundle.Items))
	}
	b := bundle.Items[0].Cipher
	if b.BankAccount == nil || b.BankAccount.BankName != "B" || b.BankAccount.AccountNumber != "12345" {
		t.Fatalf("bank mapped = %+v", b.BankAccount)
	}
	d := bundle.Items[1].Cipher
	if d.DriversLicense == nil || d.DriversLicense.LicenseNumber != "D1" {
		t.Fatalf("license mapped = %+v", d.DriversLicense)
	}
	joined := ""
	for _, w := range bundle.Warnings {
		joined += w.Message + "\n"
	}
	if !strings.Contains(joined, "futureField") || !strings.Contains(joined, "futureLicenseField") {
		t.Fatalf("warnings did not name unsupported fields: %q", joined)
	}
}

func TestPlanImportCountsAndDedupNewTypes(t *testing.T) {
	v := sampleNewTypesVault()
	data, _, err := Export(v, ExportOptions{Format: FormatBitwardenJSON})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := Parse(data, ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	plan := PlanImport(v, bundle, "", true)
	if plan.DuplicateCount != 3 || plan.ToImportCount != 0 {
		t.Fatalf("plan = %+v, want 3 duplicates", plan)
	}
	if plan.Counts.BankAccount != 1 || plan.Counts.DriversLicense != 1 || plan.Counts.Passport != 1 || plan.Counts.Total() != 3 {
		t.Fatalf("type counts = %+v", plan.Counts)
	}
	// A different value makes each item distinct for dedup.
	bundle.Items[0].Cipher.BankAccount.AccountNumber = "999"
	plan2 := PlanImport(v, bundle, "", true)
	if plan2.DuplicateCount != 2 || plan2.ToImportCount != 1 {
		t.Fatalf("plan2 duplicates = %d, toImport = %d", plan2.DuplicateCount, plan2.ToImportCount)
	}
}

func Test1PUXNewItemTypes(t *testing.T) {
	exportData := `{
		"accounts": [{
			"vaults": [{
				"attrs": {"name": "Personal", "type": "P"},
				"items": [
					{
						"uuid": "b1", "favIndex": 0, "state": "active", "categoryUuid": "101",
						"overview": {"title": "My Bank", "url": "", "tags": []},
						"details": {
							"notesPlain": "Bank note",
							"sections": [{"title": "", "fields": [
								{"id": "bankName", "title": "bank name", "value": {"string": "Super Credit Union"}},
								{"id": "owner", "title": "name on account", "value": {"string": "Cool Guy"}},
								{"id": "accountType", "title": "type", "value": {"menu": "checking"}},
								{"id": "routingNo", "title": "routing number", "value": {"string": "111000999"}},
								{"id": "accountNo", "title": "account number", "value": {"string": "192837465"}},
								{"id": "swift", "title": "SWIFT", "value": {"string": "ALMACUS33"}},
								{"id": "iban", "title": "IBAN", "value": {"string": "DE12 123456"}},
								{"id": "telephonePin", "title": "PIN", "value": {"concealed": "5555"}},
								{"id": "branchPhone", "title": "phone", "value": {"string": "9399399933"}},
								{"id": "branchAddress", "title": "branch address", "value": {"string": "1 Fifth Avenue"}}
							]}]
						}
					},
					{
						"uuid": "d1", "favIndex": 1, "state": "active", "categoryUuid": "103",
						"overview": {"title": "Michael Scarn", "url": "", "tags": ["Work"]},
						"details": {
							"notesPlain": "License note",
							"sections": [{"title": "", "fields": [
								{"id": "fullname", "title": "full name", "value": {"string": "Michael M Scarn"}},
								{"id": "number", "title": "number", "value": {"string": "D123456"}},
								{"id": "birthdate", "title": "date of birth", "value": {"date": 631152000}},
								{"id": "class", "title": "license class", "value": {"string": "C"}},
								{"id": "state", "title": "state", "value": {"string": "Pennsylvania"}},
								{"id": "country", "title": "country", "value": {"string": "United States"}},
								{"id": "expiry_date", "title": "expiry date", "value": {"monthYear": 203012}},
								{"id": "sex", "title": "sex", "value": {"gender": "male"}}
							]}]
						}
					},
					{
						"uuid": "p1", "favIndex": 0, "state": "active", "categoryUuid": "106",
						"overview": {"title": "Mr. Globewide", "url": "", "tags": ["Travel"]},
						"details": {
							"notesPlain": "",
							"sections": [{"title": "", "fields": [
								{"id": "type", "title": "type", "value": {"string": "US Passport"}},
								{"id": "issuing_country", "title": "issuing country", "value": {"string": "United States"}},
								{"id": "number", "title": "number", "value": {"string": "76436847"}},
								{"id": "fullname", "title": "full name", "value": {"string": "David A Global"}},
								{"id": "sex", "title": "sex", "value": {"gender": "female"}},
								{"id": "nationality", "title": "nationality", "value": {"string": "International"}},
								{"id": "issuing_authority", "title": "issuing authority", "value": {"string": "Department of State"}},
								{"id": "birthdate", "title": "date of birth", "value": {"date": 631152000}},
								{"id": "birthplace", "title": "place of birth", "value": {"string": "Maine"}},
								{"id": "issue_date", "title": "issued on", "value": {"date": 1577836800}},
								{"id": "expiry_date", "title": "expiry date", "value": {"date": 1893456000}},
								{"id": "extra_code", "title": "extra code", "value": {"string": "XYZ"}}
							]}]
						}
					}
				]
			}]
		}]
	}`
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	fw, err := zw.Create("export.data")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write([]byte(exportData))
	_ = zw.Close()

	bundle, err := Parse(zbuf.Bytes(), ParseOptions{Filename: "export.1pux"})
	if err != nil {
		t.Fatalf("parse 1pux: %v", err)
	}
	if len(bundle.Items) != 3 {
		t.Fatalf("items = %d, want 3: %+v", len(bundle.Items), bundle.Warnings)
	}
	bank := bundle.Items[0].Cipher
	if bank.Type != vault.TypeBankAccount || bank.BankAccount == nil {
		t.Fatalf("bank = %+v", bank)
	}
	if bank.BankAccount.BankName != "Super Credit Union" || bank.BankAccount.NameOnAccount != "Cool Guy" ||
		bank.BankAccount.AccountType != "checking" || bank.BankAccount.AccountNumber != "192837465" ||
		bank.BankAccount.RoutingNumber != "111000999" || bank.BankAccount.SwiftCode != "ALMACUS33" ||
		bank.BankAccount.IBAN != "DE12 123456" || bank.BankAccount.PIN != "5555" ||
		bank.BankAccount.BankContactPhone != "9399399933" {
		t.Fatalf("bank payload = %+v", bank.BankAccount)
	}
	if len(bank.Fields) != 1 || bank.Fields[0].Name != "branch address" || bank.Fields[0].Value != "1 Fifth Avenue" {
		t.Fatalf("bank unknown field = %+v", bank.Fields)
	}

	dl := bundle.Items[1].Cipher
	if dl.Type != vault.TypeDriversLicense || dl.DriversLicense == nil {
		t.Fatalf("license = %+v", dl)
	}
	if dl.DriversLicense.FirstName != "Michael" || dl.DriversLicense.MiddleName != "M" || dl.DriversLicense.LastName != "Scarn" ||
		dl.DriversLicense.LicenseNumber != "D123456" || dl.DriversLicense.DateOfBirth != "1990-01-01" ||
		dl.DriversLicense.LicenseClass != "C" || dl.DriversLicense.IssuingState != "Pennsylvania" ||
		dl.DriversLicense.IssuingCountry != "United States" || dl.DriversLicense.ExpirationDate != "2030-12-31" {
		t.Fatalf("license payload = %+v", dl.DriversLicense)
	}
	if len(dl.Fields) != 1 || dl.Fields[0].Name != "sex" || dl.Fields[0].Value != "male" {
		t.Fatalf("license unknown field = %+v", dl.Fields)
	}

	pp := bundle.Items[2].Cipher
	if pp.Type != vault.TypePassport || pp.Passport == nil {
		t.Fatalf("passport = %+v", pp)
	}
	if pp.Passport.Surname != "Global" || pp.Passport.GivenName != "David A" ||
		pp.Passport.PassportNumber != "76436847" || pp.Passport.PassportType != "US Passport" ||
		pp.Passport.Sex != "female" || pp.Passport.IssuingCountry != "United States" ||
		pp.Passport.IssuingAuthority != "Department of State" || pp.Passport.BirthPlace != "Maine" ||
		pp.Passport.DateOfBirth != "1990-01-01" || pp.Passport.IssueDate != "2020-01-01" ||
		pp.Passport.ExpirationDate != "2030-01-01" {
		t.Fatalf("passport payload = %+v", pp.Passport)
	}
	if len(pp.Fields) != 1 || pp.Fields[0].Name != "extra code" || pp.Fields[0].Value != "XYZ" {
		t.Fatalf("passport unknown field = %+v", pp.Fields)
	}
	if len(bundle.Warnings) < 3 {
		t.Fatalf("expected warnings for unsupported fields, got %+v", bundle.Warnings)
	}
}

// Account-key-encrypted Bitwarden JSON carries the new types too: unknown
// payload fields still produce warnings instead of being silently dropped.
func TestBitwardenAccountEncryptedNewTypesWarnUnknownFields(t *testing.T) {
	encKey := make([]byte, 32)
	macKey := make([]byte, 32)
	for i := range encKey {
		encKey[i] = byte(i + 1)
		macKey[i] = byte(i + 33)
	}
	enc := func(s string) string {
		t.Helper()
		e, err := crypto.EncryptString(s, encKey, macKey)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	doc := map[string]any{
		"encrypted":                    true,
		"passwordProtected":            false,
		"encKeyValidation_DO_NOT_EDIT": enc(crypto.RandomID()),
		"items": []any{
			map[string]any{
				"type": vault.TypeBankAccount, "name": enc("Account Key Bank"),
				"bankAccount": map[string]any{
					"bankName": enc("Account Key Credit"), "accountNumber": enc("555666777"),
					"futureBankField": enc("kept"),
				},
			},
			map[string]any{
				"type": vault.TypeDriversLicense, "name": enc("Account Key License"),
				"driversLicense": map[string]any{
					"licenseNumber": enc("DKEY123"), "futureLicenseField": enc("kept"),
				},
			},
			map[string]any{
				"type": vault.TypePassport, "name": enc("Account Key Passport"),
				"passport": map[string]any{
					"passportNumber": enc("PKEY123"), "futurePassportField": enc("kept"),
				},
			},
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	decFn := func(s string) (string, error) {
		return crypto.DecryptString(s, encKey, macKey)
	}
	bundle, err := Parse(raw, ParseOptions{DecryptWithAccount: decFn})
	if err != nil {
		t.Fatalf("parse account-encrypted json: %v", err)
	}
	if len(bundle.Items) != 3 {
		t.Fatalf("items = %d, want 3: %+v", len(bundle.Items), bundle.Warnings)
	}
	if b := bundle.Items[0].Cipher.BankAccount; b == nil || b.BankName != "Account Key Credit" || b.AccountNumber != "555666777" {
		t.Fatalf("bank = %+v", b)
	}
	if d := bundle.Items[1].Cipher.DriversLicense; d == nil || d.LicenseNumber != "DKEY123" {
		t.Fatalf("license = %+v", d)
	}
	if p := bundle.Items[2].Cipher.Passport; p == nil || p.PassportNumber != "PKEY123" {
		t.Fatalf("passport = %+v", p)
	}
	joined := ""
	for _, w := range bundle.Warnings {
		joined += w.Message + "\n"
	}
	for _, field := range []string{"futureBankField", "futureLicenseField", "futurePassportField"} {
		if !strings.Contains(joined, field) {
			t.Errorf("warning did not name %q: %q", field, joined)
		}
	}
}
