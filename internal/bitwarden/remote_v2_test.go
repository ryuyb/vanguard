package bitwarden

import (
	"context"
	"testing"
	"time"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// TestRemoteV2RegistrationAndBlobCRUD exercises the full Bitwarden /
// Vaultwarden 1.38.0 V2 account lifecycle (V2 registration, ML-DSA-44
// verification, blob-encrypted cipher CRUD across all 8 types, attachment
// persistence across blob edits, archive/trash, master-password & KDF change
// with containedKeyId, offline snapshot restore, and account deletion) when
// the target server advertises pm-27278-v2-password-registration=true.
func TestRemoteV2RegistrationAndBlobCRUD(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()

	probe := NewClientWith(server, "", Endpoints{})
	probe.initEndpoints(ctx)
	if !probe.supportsV2PasswordRegistration() {
		t.Skipf("server %s does not advertise pm-27278-v2-password-registration=true", server)
	}

	const (
		oldPassword = "vanguard-v2-e2e-old-password"
		newPassword = "vanguard-v2-e2e-new-password"
	)
	email := "vanguard-e2e-v2-" + crypto.RandomID() + "@example.com"

	sess, err := RegisterAccount(ctx, server, "Vanguard V2 E2E", email, oldPassword, "v2 e2e")
	if err != nil {
		t.Fatalf("RegisterAccount(V2): %v", err)
	}
	defer func() {
		// Best-effort cleanup if the test fails before explicit DeleteAccount.
		if !sess.Locked() {
			_ = sess.DeleteAccount(ctx, newPassword)
			_ = sess.DeleteAccount(ctx, oldPassword)
		}
	}()

	if sess.SecurityVersion != crypto.SecurityVersionV2 {
		t.Fatalf("SecurityVersion = %d, want %d", sess.SecurityVersion, crypto.SecurityVersionV2)
	}
	if sess.UserKeyID == "" {
		t.Fatal("V2 session missing UserKeyID")
	}

	// Create all 8 cipher types as V2 sealed blobs and verify round-trip.
	matchHost := vault.MatchHost
	linkedUser := vault.LinkedLoginUsername
	createdAt := time.Now().UTC().Truncate(time.Second)
	inputs := []vault.Cipher{
		{
			Type: vault.TypeLogin, Name: "V2 Login", Notes: "v2 notes",
			Login: &vault.Login{
				Username: "v2user", Password: "v2password", TOTP: "JBSWY3DPEHPK3PXP",
				URIs: []vault.LoginURI{{URI: "https://v2.example.com", Match: &matchHost}},
			},
			Fields: []vault.Field{
				{Name: "Secret", Value: "42", Type: vault.FieldHidden},
				{Name: "Link", Type: vault.FieldLinked, LinkedID: &linkedUser},
			},
			PasswordHistory: []vault.PasswordHistoryEntry{{Password: "prev-pw", LastUsedDate: createdAt}},
		},
		{Type: vault.TypeNote, Name: "V2 Note", Notes: "secure note text"},
		{Type: vault.TypeCard, Name: "V2 Card", Card: &vault.Card{CardholderName: "V2 Holder", Brand: "Visa", Number: "4111111111111111", ExpMonth: "12", ExpYear: "2030", Code: "123"}},
		{Type: vault.TypeIdentity, Name: "V2 Identity", Identity: &vault.Identity{FirstName: "Avery", LastName: "Chen", Email: email}},
		{Type: vault.TypeSSHKey, Name: "V2 SSH", SSHKey: &vault.SSHKey{PrivateKey: "priv", PublicKey: "pub", KeyFingerprint: "SHA256:test"}},
		{Type: vault.TypeBankAccount, Name: "V2 Bank", BankAccount: &vault.BankAccount{BankName: "V2 Bank", AccountNumber: "123456"}},
		{Type: vault.TypeDriversLicense, Name: "V2 DL", DriversLicense: &vault.DriversLicense{FirstName: "Avery", LastName: "Chen", LicenseNumber: "DL-123"}},
		{Type: vault.TypePassport, Name: "V2 Passport", Passport: &vault.Passport{Surname: "Chen", GivenName: "Avery", PassportNumber: "P123"}},
	}

	created := make([]vault.Cipher, 0, len(inputs))
	for _, in := range inputs {
		out, err := sess.CreateCipher(ctx, in)
		if err != nil {
			t.Fatalf("CreateCipher(%s): %v", in.Name, err)
		}
		if !out.BlobEncrypted || out.BlobUnreadable || out.ReadOnly() {
			t.Fatalf("created V2 item %q should be editable blob cipher: %+v", in.Name, out)
		}
		if out.Name != in.Name {
			t.Fatalf("created name = %q, want %q", out.Name, in.Name)
		}
		created = append(created, out)
	}

	// Upload an attachment to the first blob cipher, update the cipher, and
	// verify the attachment remains readable (cipher key preserved).
	loginItem, err := sess.UploadAttachment(ctx, created[0].ID, "v2.txt", []byte("v2 attachment body"))
	if err != nil {
		t.Fatalf("UploadAttachment: %v", err)
	}
	origKey := loginItem.Key
	loginItem.Login.Password = "v2password-updated"
	loginItem, err = sess.UpdateCipher(ctx, loginItem)
	if err != nil {
		t.Fatalf("UpdateCipher(blob): %v", err)
	}
	if loginItem.Key != origKey {
		t.Fatalf("UpdateCipher changed per-cipher key: %q -> %q", origKey, loginItem.Key)
	}
	attBytes, err := sess.DownloadAttachment(ctx, loginItem.ID, loginItem.Attachments[0])
	if err != nil || string(attBytes) != "v2 attachment body" {
		t.Fatalf("DownloadAttachment after blob edit = (%q, %v)", string(attBytes), err)
	}

	// Archive, unarchive, trash, and restore a blob cipher.
	if sess.SupportsArchive() {
		archived, err := sess.ArchiveCipher(ctx, created[1].ID, true)
		if err != nil || !archived.Archived() {
			t.Fatalf("ArchiveCipher(true): archived=%v err=%v", archived.Archived(), err)
		}
		unarchived, err := sess.ArchiveCipher(ctx, created[1].ID, false)
		if err != nil || unarchived.Archived() {
			t.Fatalf("ArchiveCipher(false): archived=%v err=%v", unarchived.Archived(), err)
		}
	}
	if err := sess.TrashCipher(ctx, created[1].ID, true); err != nil {
		t.Fatalf("TrashCipher(true): %v", err)
	}
	if err := sess.TrashCipher(ctx, created[1].ID, false); err != nil {
		t.Fatalf("TrashCipher(false): %v", err)
	}

	// Change master password and KDF with containedKeyId, then verify sync & offline restore.
	if err := sess.ChangeMasterPassword(ctx, oldPassword, newPassword); err != nil {
		t.Fatalf("ChangeMasterPassword(V2): %v", err)
	}
	nextKDF := crypto.KDFParams{Type: crypto.KDFArgon2id, Iterations: 3, Memory: 32, Parallelism: 2}
	if sess.KDF.Type == crypto.KDFArgon2id {
		nextKDF = crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: crypto.MinimumAccountPBKDF2Iterations}
	}
	if err := sess.ChangeKDF(ctx, newPassword, nextKDF); err != nil {
		t.Fatalf("ChangeKDF(V2): %v", err)
	}
	synced, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("Sync after password/KDF change: %v", err)
	}
	if got := synced.ByID(loginItem.ID); got.Login == nil || got.Login.Password != "v2password-updated" {
		t.Fatalf("synced V2 login item = %+v", got)
	}

	// Offline snapshot restore must unlock & verify V2 AccountKeys cleanly.
	snap := sess.Snapshot()
	restored := RestoreSession(RestoreParams{
		Server:              server,
		DeviceID:            sess.DeviceID(),
		Endpoints:           sess.Endpoints(),
		Email:               email,
		UserID:              sess.UserID,
		KDF:                 sess.KDF,
		EncryptedUserKey:    sess.EncryptedUserKey,
		EncryptedPrivateKey: sess.EncryptedPrivateKey,
		AccountKeys:         sess.AccountKeys,
		UserKeyID:           sess.UserKeyID,
		KeyBindingHash:      sess.KeyBindingHash,
	})
	if err := restored.UnlockWith(newPassword); err != nil {
		t.Fatalf("restored.UnlockWith(V2): %v", err)
	}
	cachedVault, err := restored.DecodeSnapshot(snap)
	if err != nil {
		t.Fatalf("restored.DecodeSnapshot(V2): %v", err)
	}
	if got := cachedVault.ByID(loginItem.ID); got.Name != "V2 Login" || got.Login == nil || got.Login.Password != "v2password-updated" {
		t.Fatalf("offline restored V2 item = %+v", got)
	}

	// Clean up the test account.
	if err := sess.DeleteAccount(ctx, newPassword); err != nil {
		t.Fatalf("DeleteAccount(V2): %v", err)
	}
}
