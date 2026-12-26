package app

import (
	"testing"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

func TestBlobEncryptedItemIsReadOnlyInUI(t *testing.T) {
	a := openVault()
	placeholderItem := vault.Cipher{
		ID:             "blob-1",
		Type:           vault.TypeLogin,
		Name:           "",
		BlobEncrypted:  true,
		BlobUnreadable: true,
		Edit:           true,
		ViewPassword:   true,
		Raw:            []byte(`{"id":"blob-1","type":1,"data":"{\"format_version\":99,\"envelope\":\"7.abc\"}"}`),
	}
	decryptedItem := vault.Cipher{
		ID:            "blob-2",
		Type:          vault.TypeLogin,
		Name:          "GitHub V2",
		BlobEncrypted: true,
		Edit:          true,
		ViewPassword:  true,
		Login:         &vault.Login{Username: "avery@example.com", Password: "pw"},
		Raw:           []byte(`{"id":"blob-2","type":1,"data":"{\"format_version\":1,\"envelope\":\"abc\"}"}`),
	}
	a.vault.Update(func(v vault.Vault) vault.Vault {
		return v.Upsert(placeholderItem).Upsert(decryptedItem)
	})
	a.selected.Set("blob-1")
	var toasts []string
	a.toastFn = func(title, description, kind string) { toasts = append(toasts, description) }

	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if !tt.HasText(locales.CipherV2EncryptedName()) {
		t.Fatalf("V2 placeholder name missing: %q", tt.Texts())
	}
	if !tt.HasText(locales.DetailReadOnlyBadge()) || !tt.HasText(locales.DetailV2ReadOnlyHint()) {
		t.Fatalf("V2 read-only badge/hint missing: %q", tt.Texts())
	}
	if tt.HasText(locales.TypeUnsupportedItem()) {
		t.Fatalf("supported-type V2 blob cipher mislabeled as unsupported item: %q", tt.Texts())
	}
	if err := tt.Click(locales.DetailEditItem()); err == nil {
		t.Fatal("Edit item control is clickable on an unreadable V2 blob cipher")
	}

	cUnreadable := a.vault.Peek().ByID("blob-1")
	a.editCipher(cUnreadable)
	if a.editing.Peek() != nil {
		t.Fatal("edit dialog opened for an unreadable V2 blob cipher")
	}
	a.TrashCipher(cUnreadable, true)
	if a.vault.Peek().ByID("blob-1").Deleted() {
		t.Fatal("unreadable V2 blob cipher was trashed")
	}
	a.deleteForever(cUnreadable)
	if a.confirmOpen.Peek() {
		t.Fatal("delete confirmation opened for an unreadable V2 blob cipher")
	}
	a.ArchiveCipher(cUnreadable, true)
	if a.vault.Peek().ByID("blob-1").Archived() {
		t.Fatal("unreadable V2 blob cipher was archived")
	}
	a.toggleFavorite(cUnreadable)
	if a.vault.Peek().ByID("blob-1").Favorite {
		t.Fatal("unreadable V2 blob cipher favorite flag was mutated")
	}
	if len(toasts) == 0 {
		t.Fatal("refusing unreadable V2 blob cipher actions produced no toast")
	}
	for _, msg := range toasts {
		if msg != locales.ToastV2ReadOnlyBody() {
			t.Fatalf("toast description = %q, want %q", msg, locales.ToastV2ReadOnlyBody())
		}
	}

	// Selecting the decrypted V2 blob item displays its real name and username
	// and allows normal editing without the read-only badge or banner.
	a.selected.Set("blob-2")
	tt.Frame()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads on decrypted blob item: %v", u)
	}
	if !tt.HasText("GitHub V2") || !tt.HasText("avery@example.com") {
		t.Fatalf("decrypted V2 blob item fields missing: %q", tt.Texts())
	}
	if tt.HasText(locales.DetailReadOnlyBadge()) || tt.HasText(locales.DetailV2ReadOnlyHint()) {
		t.Fatalf("decrypted V2 blob item should not show read-only badge/hint: %q", tt.Texts())
	}

	cDecrypted := a.vault.Peek().ByID("blob-2")
	a.toggleFavorite(cDecrypted)
	if !a.vault.Peek().ByID("blob-2").Favorite {
		t.Fatal("decrypted V2 blob cipher favorite toggle did not apply")
	}
	a.editCipher(a.vault.Peek().ByID("blob-2"))
	if a.editing.Peek() == nil {
		t.Fatal("edit dialog did not open for decrypted V2 blob cipher")
	}
}

func TestV2EncryptionErrorMessagesAndGuards(t *testing.T) {
	want := locales.AuthErrUnsupportedV2()
	err := bitwarden.ErrUnsupportedV2Encryption

	if got := friendlyAuthError(err); got != want {
		t.Fatalf("friendlyAuthError = %q, want %q", got, want)
	}
	if got := twoFactorLoginError(err); got != want {
		t.Fatalf("twoFactorLoginError = %q, want %q", got, want)
	}
	if got, reset := twoFactorErrorMessage(bitwarden.TwoFactorAuthenticator, err); got != want || reset {
		t.Fatalf("twoFactorErrorMessage = (%q, %v), want (%q, false)", got, reset, want)
	}
	if got := ssoErrorMessage(err); got != want {
		t.Fatalf("ssoErrorMessage = %q, want %q", got, want)
	}
	if got := deviceLoginErrorMessage(err); got != want {
		t.Fatalf("deviceLoginErrorMessage = %q, want %q", got, want)
	}
	if got := newDeviceErrorMessage(err); got != want {
		t.Fatalf("newDeviceErrorMessage = %q, want %q", got, want)
	}

	a := openVault()
	if got := a.accountErrText(err); got != want {
		t.Fatalf("accountErrText = %q, want %q", got, want)
	}

	var toastTitle, toastBody string
	a.toastFn = func(title, description, kind string) {
		toastTitle, toastBody = title, description
	}
	a.reportWriteErrorForSlot(nil, bitwarden.ErrUnsupportedBlobCipher)
	if toastTitle != locales.ToastReadOnlyTitle() || toastBody != locales.ToastV2ReadOnlyBody() {
		t.Fatalf("reportWriteErrorForSlot(blob) = (%q, %q)", toastTitle, toastBody)
	}

	toastTitle, toastBody = "", ""
	a.handleSlotSyncError(nil, err, false)
	if toastTitle != locales.ToastCouldNotSync() || toastBody != want {
		t.Fatalf("handleSlotSyncError(v2) = (%q, %q), want (%q, %q)", toastTitle, toastBody, locales.ToastCouldNotSync(), want)
	}
	if got := a.syncStatus.Peek(); got != locales.SyncNotSynced() {
		t.Fatalf("syncStatus = %q, want %q", got, locales.SyncNotSynced())
	}

	// remoteUnlockSlot reports the V2 unsupported message when encountering an
	// unsupported Type 7 MasterKey-wrapped user key.
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	a.session = &bitwarden.Session{
		Email:            "v2@example.com",
		KDF:              kdf,
		EncryptedUserKey: "7.dGVzdA==",
	}
	if sl := a.slotOrFallback(nil); sl != nil {
		sl.Session = a.session
	}
	done := make(chan string, 1)
	a.remoteUnlockSlot(nil, "secret-pw", func(msg string) { done <- msg })
	deadline := time.Now().Add(5 * time.Second)
	var unlockErr string
	for unlockErr == "" && time.Now().Before(deadline) {
		drainPosted()
		select {
		case unlockErr = <-done:
		default:
			time.Sleep(5 * time.Millisecond)
		}
	}
	if unlockErr != want {
		t.Fatalf("remoteUnlockSlot(7.) = %q, want %q", unlockErr, want)
	}

	// Touch ID sessionKeyVault accepts V2 padded COSE user keys.
	v2Key, kerr := crypto.NewXAes256GCMKey()
	if kerr != nil {
		t.Fatal(kerr)
	}
	v2Encoded, eerr := v2Key.ToEncoded()
	if eerr != nil {
		t.Fatal(eerr)
	}
	var kv sessionKeyVault
	if err := kv.seal("u1", "https://vault.example", "hash1", v2Encoded); err != nil {
		t.Fatalf("sessionKeyVault.seal(V2): %v", err)
	}
	gotUK, oerr := kv.open("u1", "https://vault.example", "hash1")
	if oerr != nil || !crypto.ConstTimeEqual(gotUK, v2Encoded) {
		t.Fatalf("sessionKeyVault.open(V2) failed: %v", oerr)
	}
}
