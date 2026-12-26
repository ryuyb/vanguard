package portability

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

func sampleVault() vault.Vault {
	matchExact := vault.MatchExact
	return vault.Vault{
		Folders: []vault.Folder{
			{ID: "f-work", Name: "Work"},
			{ID: "f-aws", Name: "Work/AWS"},
		},
		Ciphers: []vault.Cipher{
			{
				ID:       "c-1",
				Type:     vault.TypeLogin,
				Name:     "GitHub",
				Notes:    "Main repo account",
				FolderID: "f-work",
				Favorite: true,
				Reprompt: 1,
				Login: &vault.Login{
					Username: "dev@example.com",
					Password: "s3cret-password!",
					TOTP:     "JBSWY3DPEHPK3PXP",
					URIs: []vault.LoginURI{
						{URI: "https://github.com", Match: &matchExact},
						{URI: "https://gist.github.com"},
					},
				},
				Fields: []vault.Field{
					{Name: "Recovery", Value: "code-123", Type: vault.FieldHidden},
					{Name: "Org", Value: "acme", Type: vault.FieldText},
				},
			},
			{
				ID:       "c-2",
				Type:     vault.TypeNote,
				Name:     "Server Runbook",
				Notes:    "Restart command:\nsystemctl restart app",
				FolderID: "f-aws",
			},
			{
				ID:   "c-3",
				Type: vault.TypeCard,
				Name: "Corp Visa",
				Card: &vault.Card{
					CardholderName: "Avery Lin",
					Brand:          "Visa",
					Number:         "4111111111111111",
					ExpMonth:       "12",
					ExpYear:        "2028",
					Code:           "123",
				},
			},
			{
				ID:   "c-4",
				Type: vault.TypeIdentity,
				Name: "Personal ID",
				Identity: &vault.Identity{
					FirstName: "Avery",
					LastName:  "Lin",
					Email:     "avery@example.com",
					City:      "Shanghai",
				},
			},
			{
				ID:       "c-5",
				Type:     vault.TypeSSHKey,
				Name:     "Prod Deploy Key",
				FolderID: "f-aws",
				SSHKey: &vault.SSHKey{
					PrivateKey:     "-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----",
					PublicKey:      "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA test@host",
					KeyFingerprint: "SHA256:abcdef",
				},
			},
		},
	}
}

func TestBitwardenPlainJSONRoundTrip(t *testing.T) {
	v := sampleVault()
	data, stats, err := Export(v, ExportOptions{Format: FormatBitwardenJSON})
	if err != nil {
		t.Fatalf("export json: %v", err)
	}
	if stats.ExportedCiphers != 5 || stats.Folders != 2 {
		t.Fatalf("stats = %+v", stats)
	}

	gotFmt, err := Detect("backup.json", data)
	if err != nil || gotFmt != FormatBitwardenJSON {
		t.Fatalf("detect = %q, %v", gotFmt, err)
	}

	bundle, err := Parse(data, ParseOptions{Filename: "backup.json"})
	if err != nil {
		t.Fatalf("parse json: %v", err)
	}
	if len(bundle.Items) != 5 || len(bundle.Folders) != 2 {
		t.Fatalf("parsed %d items, %d folders", len(bundle.Items), len(bundle.Folders))
	}
	if bundle.Items[0].FolderPath != "Work" || bundle.Items[0].Cipher.Login.TOTP != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("login mismatch: %+v", bundle.Items[0])
	}
	if bundle.Items[4].Cipher.SSHKey == nil || bundle.Items[4].Cipher.SSHKey.KeyFingerprint != "SHA256:abcdef" {
		t.Fatalf("ssh key mismatch: %+v", bundle.Items[4])
	}
}

func TestBitwardenEncryptedJSONArgon2AndPBKDF2(t *testing.T) {
	v := sampleVault()

	// Fast Argon2id parameters for unit tests.
	fastArgon := crypto.KDFParams{Type: crypto.KDFArgon2id, Iterations: 1, Memory: 8, Parallelism: 1}
	data, _, err := Export(v, ExportOptions{
		Format:   FormatBitwardenEncryptedJSON,
		Password: "backup-passphrase",
		KDF:      fastArgon,
	})
	if err != nil {
		t.Fatalf("export encrypted argon2: %v", err)
	}

	// Verify JSON structure uses kdfType=1 and includes memory/parallelism.
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("unmarshal encrypted json: %v", err)
	}
	if raw["encrypted"] != true || raw["passwordProtected"] != true || raw["kdfType"] != float64(crypto.KDFArgon2id) {
		t.Fatalf("unexpected header: %+v", raw)
	}

	// Parsing without password returns ErrPasswordRequired.
	if _, err := Parse(data, ParseOptions{Filename: "enc.json"}); !errors.Is(err, ErrPasswordRequired) {
		t.Fatalf("missing password err = %v, want ErrPasswordRequired", err)
	}
	// Wrong password returns ErrWrongPassword.
	if _, err := Parse(data, ParseOptions{Filename: "enc.json", Password: "wrong"}); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password err = %v, want ErrWrongPassword", err)
	}
	// Correct password round-trips all 5 items.
	bundle, err := Parse(data, ParseOptions{Filename: "enc.json", Password: "backup-passphrase"})
	if err != nil {
		t.Fatalf("decrypt argon2: %v", err)
	}
	if len(bundle.Items) != 5 || !bundle.Encrypted || !bundle.PasswordProtected {
		t.Fatalf("unexpected bundle: %+v", bundle)
	}

	// Also verify PBKDF2-SHA256 compatibility for importing older Bitwarden exports.
	pbkdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 2000}
	pbData, _, err := Export(v, ExportOptions{
		Format:   FormatBitwardenEncryptedJSON,
		Password: "legacy-password",
		KDF:      pbkdf,
	})
	if err != nil {
		t.Fatalf("export pbkdf2: %v", err)
	}
	pbBundle, err := Parse(pbData, ParseOptions{Password: "legacy-password"})
	if err != nil || len(pbBundle.Items) != 5 {
		t.Fatalf("decrypt pbkdf2: %v (items=%d)", err, len(pbBundle.Items))
	}
}

func TestBitwardenAccountRestrictedEncryptedJSON(t *testing.T) {
	encKey := make([]byte, 32)
	macKey := make([]byte, 32)
	for i := range encKey {
		encKey[i] = byte(i + 1)
		macKey[i] = byte(i + 33)
	}
	enc := func(s string) string {
		e, err := crypto.EncryptString(s, encKey, macKey)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	user := enc("alice")
	pass := enc("hunter2")
	doc := bwEncryptedDoc{
		Encrypted:         true,
		PasswordProtected: false,
		EncKeyValidation:  enc(crypto.RandomID()),
		Folders:           []bwExportFolder{{ID: "f1", Name: enc("Personal")}},
		Items: []bwExportItem{{
			ID:       "i1",
			FolderID: strPtrOrNil("f1"),
			Type:     int(vault.TypeLogin),
			Name:     enc("Example"),
			Login:    &bwExportLogin{Username: &user, Password: &pass},
		}},
	}
	raw, _ := json.Marshal(doc)

	// Without matching decrypt function -> ErrAccountKeyMismatch.
	if _, err := Parse(raw, ParseOptions{}); !errors.Is(err, ErrAccountKeyMismatch) {
		t.Fatalf("err = %v, want ErrAccountKeyMismatch", err)
	}

	bundle, err := Parse(raw, ParseOptions{
		DecryptWithAccount: func(s string) (string, error) {
			return crypto.DecryptString(s, encKey, macKey)
		},
	})
	if err != nil {
		t.Fatalf("decrypt account restricted: %v", err)
	}
	if len(bundle.Items) != 1 || bundle.Items[0].Cipher.Name != "Example" || bundle.Items[0].FolderPath != "Personal" {
		t.Fatalf("unexpected item: %+v", bundle.Items)
	}
}

func TestBitwardenCSVRoundTrip(t *testing.T) {
	v := sampleVault()
	data, stats, err := Export(v, ExportOptions{Format: FormatBitwardenCSV})
	if err != nil {
		t.Fatalf("export csv: %v", err)
	}
	if stats.ExportedCiphers != 2 || stats.SkippedCiphers != 3 {
		t.Fatalf("csv stats = %+v, want 2 exported / 3 skipped", stats)
	}

	// Add UTF-8 BOM to test BOM tolerance on import.
	withBOM := append([]byte{0xEF, 0xBB, 0xBF}, data...)
	bundle, err := Parse(withBOM, ParseOptions{Filename: "bw.csv"})
	if err != nil {
		t.Fatalf("parse bw csv: %v", err)
	}
	if bundle.Format != FormatBitwardenCSV || len(bundle.Items) != 2 {
		t.Fatalf("bundle = %+v", bundle)
	}
	if len(bundle.Items[0].Cipher.Login.URIs) != 2 || len(bundle.Items[0].Cipher.Fields) != 2 {
		t.Fatalf("login details lost: %+v", bundle.Items[0].Cipher)
	}
}

func TestBrowserAndAppleCSVs(t *testing.T) {
	chromeCSV := "name,url,username,password,note\nExample,https://example.com/login,alice,pw123,my note\n,https://noname.io,bob,pw456,\n"
	b, err := Parse([]byte(chromeCSV), ParseOptions{Filename: "chrome.csv"})
	if err != nil || b.Format != FormatChromeCSV || len(b.Items) != 2 {
		t.Fatalf("chrome parse = %+v, %v", b, err)
	}
	if b.Items[1].Cipher.Name != "noname.io" {
		t.Fatalf("fallback name = %q, want noname.io", b.Items[1].Cipher.Name)
	}

	ffCSV := "\"url\",\"username\",\"password\",\"httpRealm\",\"formActionOrigin\",\"guid\",\"timeCreated\",\"timeLastUsed\",\"timePasswordChanged\"\n\"https://mozilla.org\",\"fx\",\"pass\",\"\",\"https://mozilla.org\",\"g1\",\"1\",\"2\",\"3\"\n\"chrome://FirefoxAccounts\",\"sync\",\"tok\",\"\",\"\",\"g2\",\"1\",\"2\",\"3\"\n"
	fb, err := Parse([]byte(ffCSV), ParseOptions{Filename: "logins.csv"})
	if err != nil || fb.Format != FormatFirefoxCSV || len(fb.Items) != 1 || len(fb.Warnings) != 1 {
		t.Fatalf("firefox parse = %+v, %v", fb, err)
	}

	appleCSV := "Title,URL,Username,Password,Notes,OTPAuth\nApple ID,https://appleid.apple.com,me@icloud.com,secret,recovery,otpauth://totp/Apple?secret=JBSWY3DPEHPK3PXP\n"
	ab, err := Parse([]byte(appleCSV), ParseOptions{Filename: "Passwords.csv"})
	if err != nil || ab.Format != FormatAppleCSV || len(ab.Items) != 1 {
		t.Fatalf("apple parse = %+v, %v", ab, err)
	}
	if !strings.HasPrefix(ab.Items[0].Cipher.Login.TOTP, "otpauth://") {
		t.Fatalf("apple totp = %q", ab.Items[0].Cipher.Login.TOTP)
	}
}

func Test1PasswordCSVAnd1PUX(t *testing.T) {
	opCSV := "Title,Url,Username,Password,OTPAuth,Favorite,Archived,Tags,Notes\n" +
		"Linear,https://linear.app,u@x.com,p1,otpauth://totp/Linear?secret=AAA,true,false,\"Work,SaaS\",note\n" +
		"Old,https://old.com,u,p,,false,true,Old,\n"
	b, err := Parse([]byte(opCSV), ParseOptions{Filename: "1p.csv"})
	if err != nil || b.Format != Format1PasswordCSV || len(b.Items) != 1 || len(b.Warnings) != 1 {
		t.Fatalf("1p csv = %+v, %v", b, err)
	}
	if b.Items[0].FolderPath != "Work" || !b.Items[0].Cipher.Favorite {
		t.Fatalf("1p csv item = %+v", b.Items[0])
	}

	// Build a minimal .1pux archive containing Login, Card, Identity, SSH Key, and Note.
	exportData := `{
		"accounts": [{
			"vaults": [{
				"attrs": {"name": "Personal", "type": "P"},
				"items": [
					{
						"uuid": "u1", "favIndex": 1, "state": "active", "categoryUuid": "001",
						"overview": {"title": "Cloudflare", "url": "https://dash.cloudflare.com", "tags": ["Infra"]},
						"details": {
							"notesPlain": "DNS panel",
							"loginFields": [
								{"id": "u", "designation": "username", "value": "ops@acme.io"},
								{"id": "p", "designation": "password", "value": "cf-pass"}
							],
							"sections": [{"title": "2FA", "fields": [
								{"id": "t1", "title": "One-Time Password", "value": {"totp": "otpauth://totp/CF?secret=JBSWY3DP"}},
								{"id": "api", "title": "API Token", "value": {"concealed": "tok-999"}}
							]}]
						}
					},
					{
						"uuid": "u2", "state": "active", "categoryUuid": "002",
						"overview": {"title": "Amex"},
						"details": {
							"sections": [{"title": "Card", "fields": [
								{"id": "cardholder", "title": "cardholder", "value": {"string": "Avery"}},
								{"id": "ccnum", "title": "number", "value": {"creditCardNumber": "378282246310005"}},
								{"id": "expiry", "title": "expiry", "value": {"monthYear": 202905}},
								{"id": "cvv", "title": "cvv", "value": {"concealed": "1234"}}
							]}]
						}
					},
					{
						"uuid": "u3", "state": "active", "categoryUuid": "114",
						"overview": {"title": "Prod SSH"},
						"details": {
							"sections": [{"title": "SSH", "fields": [
								{"id": "private_key", "title": "private key", "value": {"sshKey": {"privateKey": "PEM-KEY", "metadata": {"publicKey": "ssh-ed25519 AAAA", "fingerprint": "SHA256:xyz"}}}}
							]}]
						}
					},
					{
						"uuid": "u4", "state": "active", "categoryUuid": "004",
						"overview": {"title": "Home Address"},
						"details": {
							"sections": [{"title": "ID", "fields": [
								{"id": "firstname", "title": "First", "value": {"string": "Avery"}},
								{"id": "addr", "title": "Address", "value": {"address": {"street": "1 Main St", "city": "SF", "zip": "94105", "country": "US"}}}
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

	puxBundle, err := Parse(zbuf.Bytes(), ParseOptions{Filename: "export.1pux"})
	if err != nil {
		t.Fatalf("parse 1pux: %v", err)
	}
	if puxBundle.Format != Format1Password1PUX || len(puxBundle.Items) != 4 {
		t.Fatalf("1pux bundle = %+v", puxBundle)
	}
	if puxBundle.Items[0].Cipher.Login.TOTP == "" || len(puxBundle.Items[0].Cipher.Fields) != 1 || puxBundle.Items[0].FolderPath != "Infra" {
		t.Fatalf("1pux login = %+v", puxBundle.Items[0])
	}
	if puxBundle.Items[1].Cipher.Card.ExpMonth != "5" || puxBundle.Items[1].Cipher.Card.ExpYear != "2029" {
		t.Fatalf("1pux card = %+v", puxBundle.Items[1].Cipher.Card)
	}
	if puxBundle.Items[2].Cipher.SSHKey.PrivateKey != "PEM-KEY" || puxBundle.Items[2].Cipher.SSHKey.KeyFingerprint != "SHA256:xyz" {
		t.Fatalf("1pux ssh = %+v", puxBundle.Items[2].Cipher.SSHKey)
	}
	if puxBundle.Items[3].Cipher.Identity.City != "SF" || puxBundle.Items[3].Cipher.Identity.Address1 != "1 Main St" {
		t.Fatalf("1pux identity = %+v", puxBundle.Items[3].Cipher.Identity)
	}
}

func TestPlanImportDedupAndFolders(t *testing.T) {
	existing := sampleVault()
	data, _, err := Export(existing, ExportOptions{Format: FormatBitwardenJSON})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := Parse(data, ParseOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Add one brand-new login in a nested folder.
	bundle.Items = append(bundle.Items, ImportItem{
		FolderPath: "Work/NewSub",
		Cipher: vault.Cipher{
			Type:  vault.TypeLogin,
			Name:  "Brand New",
			Login: &vault.Login{Username: "new@acme.io", Password: "pw"},
		},
	})

	plan := PlanImport(existing, bundle, "", true)
	if plan.DuplicateCount != 5 || plan.ToImportCount != 1 {
		t.Fatalf("plan = %+v, want 5 duplicates and 1 to import", plan)
	}
	if len(plan.NewFolders) != 1 || plan.NewFolders[0] != "Work/NewSub" {
		t.Fatalf("new folders = %v, want [Work/NewSub]", plan.NewFolders)
	}
	if len(plan.ReusedFolders) != 2 {
		t.Fatalf("reused folders = %v, want 2", plan.ReusedFolders)
	}

	merged, imported, skipped := ApplyImportLocal(existing, plan)
	if imported != 1 || skipped != 5 || len(merged.Ciphers) != 6 || len(merged.Folders) != 3 {
		t.Fatalf("apply local: imported=%d skipped=%d ciphers=%d folders=%d", imported, skipped, len(merged.Ciphers), len(merged.Folders))
	}
}

func TestBitwardenZIPRoundTripWithAttachments(t *testing.T) {
	v := sampleVault()
	v.Ciphers[0].Attachments = []vault.Attachment{
		{ID: "att-1", FileName: "recovery.txt", Size: 12, SizeName: "12 B"},
		{ID: "att-2", FileName: "recovery.txt", Size: 15, SizeName: "15 B"},
	}
	v.Ciphers[1].Attachments = []vault.Attachment{
		{ID: "att-3", FileName: "runbook.pdf", Size: 8, SizeName: "8 B"},
	}
	blobs := map[string][]byte{
		"c-1/att-1": []byte("backup-code1"),
		"c-1/att-2": []byte("backup-code-two"),
		"c-2/att-3": []byte("%PDF-1.7"),
	}

	zipData, stats, err := Export(v, ExportOptions{
		Format: FormatBitwardenZIP,
		FetchAttachment: func(cipherID string, att vault.Attachment) ([]byte, error) {
			return append([]byte(nil), blobs[cipherID+"/"+att.ID]...), nil
		},
	})
	if err != nil {
		t.Fatalf("export zip: %v", err)
	}
	if stats.ExportedCiphers != 5 || stats.ExportedAttachments != 3 {
		t.Fatalf("zip stats = %+v, want 5 ciphers / 3 attachments", stats)
	}

	gotFmt, err := Detect("backup.zip", zipData)
	if err != nil || gotFmt != FormatBitwardenZIP {
		t.Fatalf("detect zip = %q, %v", gotFmt, err)
	}

	bundle, err := Parse(zipData, ParseOptions{Filename: "backup.zip"})
	if err != nil {
		t.Fatalf("parse zip: %v", err)
	}
	if bundle.Format != FormatBitwardenZIP || len(bundle.Items) != 5 {
		t.Fatalf("parsed zip bundle = %+v", bundle)
	}
	if len(bundle.Items[0].Attachments) != 2 {
		t.Fatalf("cipher 0 attachments = %+v, want 2", bundle.Items[0].Attachments)
	}
	if string(bundle.Items[0].Attachments[0].Data) != "backup-code1" || string(bundle.Items[0].Attachments[1].Data) != "backup-code-two" {
		t.Fatalf("cipher 0 attachment contents mismatch: %q, %q", bundle.Items[0].Attachments[0].Data, bundle.Items[0].Attachments[1].Data)
	}
	if len(bundle.Items[1].Attachments) != 1 || string(bundle.Items[1].Attachments[0].Data) != "%PDF-1.7" {
		t.Fatalf("cipher 1 attachment mismatch: %+v", bundle.Items[1].Attachments)
	}

	plan := PlanImport(vault.Vault{}, bundle, "", true)
	if plan.AttachmentCount != 3 {
		t.Fatalf("plan.AttachmentCount = %d, want 3", plan.AttachmentCount)
	}
}

func Test1PUXWithDocumentAndFieldAttachments(t *testing.T) {
	exportData := `{
		"accounts": [{
			"vaults": [{
				"attrs": {"name": "Personal", "type": "P"},
				"items": [
					{
						"uuid": "u1", "state": "active", "categoryUuid": "001",
						"overview": {"title": "GitHub", "url": "https://github.com"},
						"details": {
							"loginFields": [{"id": "u", "designation": "username", "value": "dev"}],
							"sections": [{"title": "Files", "fields": [
								{"id": "f1", "title": "Recovery", "value": {"file": {"documentId": "docA", "fileName": "codes.txt"}}}
							]}]
						}
					},
					{
						"uuid": "u2", "state": "active", "categoryUuid": "006",
						"overview": {"title": "Passport Scan"},
						"details": {
							"documentAttributes": {"documentId": "docB", "fileName": "passport.pdf"}
						}
					}
				]
			}]
		}]
	}`
	var zbuf bytes.Buffer
	zw := zip.NewWriter(&zbuf)
	fw, _ := zw.Create("export.data")
	_, _ = fw.Write([]byte(exportData))
	fA, _ := zw.Create("files/docA__codes.txt")
	_, _ = fA.Write([]byte("1111-2222"))
	fB, _ := zw.Create("files/docB__passport.pdf")
	_, _ = fB.Write([]byte("%PDF-passport"))
	_ = zw.Close()

	bundle, err := Parse(zbuf.Bytes(), ParseOptions{Filename: "vault.1pux"})
	if err != nil {
		t.Fatalf("parse 1pux with files: %v", err)
	}
	if len(bundle.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(bundle.Items))
	}
	if len(bundle.Items[0].Attachments) != 1 || string(bundle.Items[0].Attachments[0].Data) != "1111-2222" {
		t.Fatalf("item 0 attachments = %+v", bundle.Items[0].Attachments)
	}
	if len(bundle.Items[1].Attachments) != 1 || bundle.Items[1].Attachments[0].FileName != "passport.pdf" || string(bundle.Items[1].Attachments[0].Data) != "%PDF-passport" {
		t.Fatalf("item 1 attachments = %+v", bundle.Items[1].Attachments)
	}
}

func TestExportSkipsHiddenPasswordOrgCiphers(t *testing.T) {
	v := vault.Vault{
		Ciphers: []vault.Cipher{
			{ID: "p1", Type: vault.TypeLogin, Name: "Personal", Login: &vault.Login{Username: "me", Password: "pw1"}},
			{ID: "o1", Type: vault.TypeLogin, Name: "OrgVisible", OrganizationID: "org-1", ViewPassword: true, Login: &vault.Login{Username: "u", Password: "pw2"}},
			{ID: "o2", Type: vault.TypeLogin, Name: "OrgHidden", OrganizationID: "org-1", ViewPassword: false, Login: &vault.Login{Username: "u", Password: "must-not-export"}},
		},
	}
	for _, format := range []Format{FormatBitwardenJSON, FormatBitwardenCSV} {
		data, stats, err := Export(v, ExportOptions{Format: format})
		if err != nil {
			t.Fatalf("Export(%v): %v", format, err)
		}
		if stats.ExportedCiphers != 2 || stats.SkippedCiphers != 1 {
			t.Fatalf("Export(%v) stats = %+v, want 2 exported / 1 skipped", format, stats)
		}
		if strings.Contains(string(data), "must-not-export") {
			t.Fatalf("Export(%v) leaked hidden org password", format)
		}
	}
}

func TestBitwardenJSONPreservesArchivedDate(t *testing.T) {
	archivedAt := time.Date(2026, 12, 20, 10, 30, 0, 0, time.UTC)
	v := vault.Vault{
		Ciphers: []vault.Cipher{
			{ID: "a1", Type: vault.TypeNote, Name: "Archived Note", Notes: "keep", ArchivedAt: &archivedAt},
		},
	}
	data, stats, err := Export(v, ExportOptions{Format: FormatBitwardenJSON})
	if err != nil {
		t.Fatalf("export json: %v", err)
	}
	if stats.ExportedCiphers != 1 {
		t.Fatalf("stats = %+v, want 1 exported", stats)
	}
	bundle, err := Parse(data, ParseOptions{Filename: "backup.json"})
	if err != nil {
		t.Fatalf("parse json: %v", err)
	}
	if len(bundle.Items) != 1 || !bundle.Items[0].Cipher.Archived() {
		t.Fatalf("parsed archived item = %+v", bundle.Items)
	}
}

func TestExportSkipsBlobEncryptedCiphers(t *testing.T) {
	v := vault.Vault{
		Ciphers: []vault.Cipher{
			{ID: "plain-1", Type: vault.TypeLogin, Name: "GitHub", Login: &vault.Login{Username: "avery", Password: "pw"}},
			{ID: "blob-ok", Type: vault.TypeLogin, Name: "GitHub V2", BlobEncrypted: true, Login: &vault.Login{Username: "v2", Password: "pw2"}},
			{ID: "blob-1", Type: vault.TypeLogin, Name: "", BlobEncrypted: true, BlobUnreadable: true},
		},
	}
	for _, format := range []Format{FormatBitwardenJSON, FormatBitwardenZIP, FormatBitwardenCSV} {
		data, stats, err := Export(v, ExportOptions{Format: format})
		if err != nil {
			t.Fatalf("Export(%v): %v", format, err)
		}
		if stats.ExportedCiphers != 2 || stats.SkippedCiphers != 1 {
			t.Fatalf("Export(%v) stats = %+v, want 2 exported / 1 skipped", format, stats)
		}
		if strings.Contains(string(data), "blob-1") {
			t.Fatalf("Export(%v) included unreadable blob-encrypted cipher", format)
		}
	}
}
