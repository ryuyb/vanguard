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
	blobItem := vault.Cipher{
		ID:            "blob-1",
		Type:          vault.TypeLogin,
		Name:          "",
		BlobEncrypted: true,
		Edit:          true,
		ViewPassword:  true,
		Raw:           []byte(`{"id":"blob-1","type":1,"data":"{\"format_version\":1,\"envelope\":\"7.abc\"}"}`),
	}
	a.vault.Update(func(v vault.Vault) vault.Vault {
		return v.Upsert(blobItem)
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
		t.Fatal("Edit item control is clickable on a V2 blob cipher")
	}

	c := a.vault.Peek().ByID("blob-1")
	a.editCipher(c)
	if a.editing.Peek() != nil {
		t.Fatal("edit dialog opened for a V2 blob cipher")
	}
	a.TrashCipher(c, true)
	if a.vault.Peek().ByID("blob-1").Deleted() {
		t.Fatal("V2 blob cipher was trashed")
	}
	a.deleteForever(c)
	if a.confirmOpen.Peek() {
		t.Fatal("delete confirmation opened for a V2 blob cipher")
	}
	a.ArchiveCipher(c, true)
	if a.vault.Peek().ByID("blob-1").Archived() {
		t.Fatal("V2 blob cipher was archived")
	}
	a.toggleFavorite(c)
	if a.vault.Peek().ByID("blob-1").Favorite {
		t.Fatal("V2 blob cipher favorite flag was mutated")
	}
	if len(toasts) == 0 {
		t.Fatal("refusing V2 blob cipher actions produced no toast")
	}
	for _, msg := range toasts {
		if msg != locales.ToastV2ReadOnlyBody() {
			t.Fatalf("toast description = %q, want %q", msg, locales.ToastV2ReadOnlyBody())
		}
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

	// remoteUnlockSlot reports the V2 unsupported message instead of wrong password.
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, derr := crypto.DeriveMasterKey("secret-pw", "v2@example.com", kdf)
	if derr != nil {
		t.Fatal(derr)
	}
	stEnc, stMac := crypto.StretchMasterKey(mk)
	wrappedCOSE, eerr := crypto.EncryptBytes(make([]byte, 96), stEnc, stMac)
	if eerr != nil {
		t.Fatal(eerr)
	}
	a.session = &bitwarden.Session{
		Email:            "v2@example.com",
		KDF:              kdf,
		EncryptedUserKey: wrappedCOSE,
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
		t.Fatalf("remoteUnlockSlot(COSE) = %q, want %q", unlockErr, want)
	}
}
