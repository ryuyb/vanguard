package bitwarden

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"testing"

	"vanguard/internal/vault"
)

func e2eNewTypeCiphers() []vault.Cipher {
	return []vault.Cipher{
		{
			Type: vault.TypeBankAccount, Name: "E2E Bank Account",
			BankAccount: &vault.BankAccount{
				BankName: "E2E Credit Union", NameOnAccount: "Avery Chen", AccountType: "checking",
				AccountNumber: "192837465", RoutingNumber: "111000999", BranchNumber: "0042",
				PIN: "4821", SwiftCode: "ALMACUS33", IBAN: "DE12 123456", BankContactPhone: "+86 10 5555 0100",
			},
		},
		{
			Type: vault.TypeDriversLicense, Name: "E2E Driver's License",
			DriversLicense: &vault.DriversLicense{
				FirstName: "Avery", MiddleName: "M", LastName: "Chen", DateOfBirth: "1990-01-02",
				LicenseNumber: "D12345678", IssuingCountry: "China", IssuingState: "Beijing",
				IssueDate: "2024-01-01", ExpirationDate: "2034-01-01",
				IssuingAuthority: "Beijing Traffic Bureau", LicenseClass: "C1",
			},
		},
		{
			Type: vault.TypePassport, Name: "E2E Passport",
			Passport: &vault.Passport{
				Surname: "Chen", GivenName: "Avery", DateOfBirth: "1990-01-02", Sex: "F",
				BirthPlace: "Beijing", Nationality: "China", IssuingCountry: "China",
				PassportNumber: "P12345678", PassportType: "Regular",
				NationalIdentificationNumber: "11010119900102000X",
				IssuingAuthority:             "Beijing Exit-Entry", IssueDate: "2020-01-01", ExpirationDate: "2030-01-01",
			},
		},
	}
}

func e2ePayloadEqual(t *testing.T, got, want vault.Cipher) {
	t.Helper()
	switch want.Type {
	case vault.TypeBankAccount:
		if got.BankAccount == nil || *got.BankAccount != *want.BankAccount {
			t.Fatalf("bank account = %+v, want %+v", got.BankAccount, want.BankAccount)
		}
	case vault.TypeDriversLicense:
		if got.DriversLicense == nil || *got.DriversLicense != *want.DriversLicense {
			t.Fatalf("driver's license = %+v, want %+v", got.DriversLicense, want.DriversLicense)
		}
	case vault.TypePassport:
		if got.Passport == nil || *got.Passport != *want.Passport {
			t.Fatalf("passport = %+v, want %+v", got.Passport, want.Passport)
		}
	default:
		t.Fatalf("unexpected type %d", want.Type)
	}
}

func e2ePayloadKey(t vault.CipherType) string {
	switch t {
	case vault.TypeBankAccount:
		return "bankAccount"
	case vault.TypeDriversLicense:
		return "driversLicense"
	default:
		return "passport"
	}
}

// TestRemoteNewCipherTypes covers the dedicated bank account, driver's
// license and passport types against both matrix servers: Vaultwarden
// 1.38.0 accepts the full create/update/trash/restore/delete lifecycle and
// keeps unknown payload fields; 1.30.5 refuses them clearly instead of
// corrupting or silently dropping data.
func TestRemoteNewCipherTypes(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()
	sess, _ := e2eAccount(t, server)
	sess.API.ensureAPIVersion(ctx)

	// Decide the expected branch from the server's reported API version,
	// independently of supportsNewCipherTypes, so a bug in that gate cannot
	// silently route the 1.38.0 job through the old-server branch.
	parts, ok := parseAPIVersion(sess.API.serverVersion)
	if !ok {
		t.Fatalf("server reported no usable API version: %q", sess.API.serverVersion)
	}
	serverSupportsNewTypes := parts[0] > 2026 || (parts[0] == 2026 && parts[1] >= 6)
	if raw := os.Getenv("VANGUARD_E2E_EXPECT_NEW_TYPES"); raw != "" {
		want, err := strconv.ParseBool(raw)
		if err != nil {
			t.Fatalf("VANGUARD_E2E_EXPECT_NEW_TYPES = %q: %v", raw, err)
		}
		if serverSupportsNewTypes != want {
			t.Fatalf("server %s reports API %s (supports new types = %v), matrix expects %v",
				server, sess.API.serverVersion, serverSupportsNewTypes, want)
		}
	}
	if got := sess.API.supportsNewCipherTypes(); got != serverSupportsNewTypes {
		t.Fatalf("supportsNewCipherTypes() = %v for server API %s, want %v",
			got, sess.API.serverVersion, serverSupportsNewTypes)
	}
	t.Logf("server API %s, new types supported = %v", sess.API.serverVersion, serverSupportsNewTypes)

	if !serverSupportsNewTypes {
		// Old server (1.30.5): the client refuses every new type before any
		// request, and the vault stays free of corrupt items.
		for _, c := range e2eNewTypeCiphers() {
			if _, err := sess.CreateCipher(ctx, c); !errors.Is(err, ErrServerUnsupportedType) {
				t.Fatalf("create %s on old server: err = %v, want ErrServerUnsupportedType", c.Name, err)
			}
		}
		v, err := sess.Sync(ctx)
		if err != nil {
			t.Fatalf("sync after refused creates: %v", err)
		}
		for _, c := range v.Ciphers {
			if c.Type >= vault.TypeBankAccount && c.Type <= vault.TypePassport {
				t.Fatalf("old server holds unsupported type %d after refused create", c.Type)
			}
		}
		t.Logf("old server %s refused new cipher types cleanly", sess.API.serverVersion)
		return
	}

	// New server (1.38.0): full lifecycle for all three types.
	for _, want := range e2eNewTypeCiphers() {
		created, err := sess.CreateCipher(ctx, want)
		if err != nil {
			t.Fatalf("create %s: %v", want.Name, err)
		}
		if created.ID == "" || len(created.Raw) == 0 {
			t.Fatalf("create %s: server answer missing id/raw: %+v", want.Name, created)
		}
		e2ePayloadEqual(t, created, want)
		defer func() { _ = sess.DeleteCipher(context.Background(), created.ID) }()

		// Inject an unknown field inside the encrypted payload object, then
		// update one real field: the save must keep the unknown property.
		var rawObj map[string]any
		if err := json.Unmarshal(created.Raw, &rawObj); err != nil {
			t.Fatalf("unmarshal raw %s: %v", want.Name, err)
		}
		payload, ok := rawObj[e2ePayloadKey(want.Type)].(map[string]any)
		if !ok {
			t.Fatalf("%s raw has no payload object: %s", want.Name, created.Raw)
		}
		payload["futureProperty"] = "kept"
		newRaw, _ := json.Marshal(rawObj)
		created.Raw = newRaw

		// Change one field per type.
		edited := created
		switch edited.Type {
		case vault.TypeBankAccount:
			b := *edited.BankAccount
			b.AccountNumber = "999888777"
			edited.BankAccount = &b
		case vault.TypeDriversLicense:
			d := *edited.DriversLicense
			d.LicenseNumber = "D98765432"
			edited.DriversLicense = &d
		case vault.TypePassport:
			p := *edited.Passport
			p.PassportNumber = "P87654321"
			edited.Passport = &p
		}
		edited.Name += " Updated"
		updated, err := sess.UpdateCipher(ctx, edited)
		if err != nil {
			t.Fatalf("update %s: %v", want.Name, err)
		}
		if updated.Name != edited.Name {
			t.Fatalf("updated name = %q, want %q", updated.Name, edited.Name)
		}
		switch updated.Type {
		case vault.TypeBankAccount:
			if updated.BankAccount == nil || updated.BankAccount.AccountNumber != "999888777" ||
				updated.BankAccount.PIN != "4821" || updated.BankAccount.IBAN != "DE12 123456" {
				t.Fatalf("updated bank account = %+v", updated.BankAccount)
			}
		case vault.TypeDriversLicense:
			if updated.DriversLicense == nil || updated.DriversLicense.LicenseNumber != "D98765432" ||
				updated.DriversLicense.IssuingAuthority != "Beijing Traffic Bureau" {
				t.Fatalf("updated license = %+v", updated.DriversLicense)
			}
		case vault.TypePassport:
			if updated.Passport == nil || updated.Passport.PassportNumber != "P87654321" ||
				updated.Passport.NationalIdentificationNumber != "11010119900102000X" {
				t.Fatalf("updated passport = %+v", updated.Passport)
			}
		}
		var updatedRaw map[string]any
		if err := json.Unmarshal(updated.Raw, &updatedRaw); err != nil {
			t.Fatalf("unmarshal updated raw %s: %v", want.Name, err)
		}
		updatedPayload, _ := updatedRaw[e2ePayloadKey(want.Type)].(map[string]any)
		if updatedPayload["futureProperty"] != "kept" {
			t.Fatalf("%s unknown payload field lost on update: %s", want.Name, updated.Raw)
		}

		// Sync returns the edited item with the unknown field intact.
		synced, err := sess.Sync(ctx)
		if err != nil {
			t.Fatalf("sync after update %s: %v", want.Name, err)
		}
		got := synced.ByID(created.ID)
		if got.ID == "" || got.Name != edited.Name {
			t.Fatalf("synced %s = %+v", want.Name, got)
		}
		var syncedRaw map[string]any
		if err := json.Unmarshal(got.Raw, &syncedRaw); err != nil {
			t.Fatalf("unmarshal synced raw %s: %v", want.Name, err)
		}
		syncedPayload, _ := syncedRaw[e2ePayloadKey(want.Type)].(map[string]any)
		if syncedPayload["futureProperty"] != "kept" {
			t.Fatalf("%s unknown payload field lost in sync: %s", want.Name, got.Raw)
		}

		// Trash and restore.
		if err := sess.TrashCipher(ctx, created.ID, true); err != nil {
			t.Fatalf("trash %s: %v", want.Name, err)
		}
		synced, err = sess.Sync(ctx)
		if err != nil {
			t.Fatalf("sync after trash %s: %v", want.Name, err)
		}
		if synced.ByID(created.ID).DeletedAt == nil {
			t.Fatalf("%s not trashed", want.Name)
		}
		if err := sess.TrashCipher(ctx, created.ID, false); err != nil {
			t.Fatalf("restore %s: %v", want.Name, err)
		}
		synced, err = sess.Sync(ctx)
		if err != nil {
			t.Fatalf("sync after restore %s: %v", want.Name, err)
		}
		if synced.ByID(created.ID).DeletedAt != nil {
			t.Fatalf("%s still trashed after restore", want.Name)
		}

		// Delete forever.
		if err := sess.DeleteCipher(ctx, created.ID); err != nil {
			t.Fatalf("delete %s: %v", want.Name, err)
		}
		synced, err = sess.Sync(ctx)
		if err != nil {
			t.Fatalf("sync after delete %s: %v", want.Name, err)
		}
		if synced.ByID(created.ID).ID != "" {
			t.Fatalf("%s still present after delete", want.Name)
		}
	}
}
