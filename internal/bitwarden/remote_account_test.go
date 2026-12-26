package bitwarden

import (
	"context"
	"errors"
	"testing"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// TestRemoteAccountManagement drives changing the master password, KDF and
// email and deleting the account against a real Vaultwarden server. It uses
// its own freshly registered account so it never disturbs the shared one.
func TestRemoteAccountManagement(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()

	const (
		oldPassword = "vanguard-account-old-password"
		newPassword = "vanguard-account-new-password"
	)
	email := "vanguard-e2e-account-" + crypto.RandomID() + "@example.com"
	newEmail := "vanguard-e2e-account-new-" + crypto.RandomID() + "@example.com"
	sess, err := RegisterAccount(ctx, server, "Vanguard E2E Account", email, oldPassword, "vanguard e2e")
	if err != nil {
		t.Fatalf("registerAccount: %v", err)
	}
	userID := sess.UserID

	// A vault item proves the user key itself never changes across the
	// master-password, KDF and email operations.
	item, err := sess.CreateCipher(ctx, vault.Cipher{
		Type: vault.TypeLogin, Name: "Vanguard E2E Account Item",
		Login: &vault.Login{Username: "account", Password: "password-item"},
	})
	if err != nil {
		t.Fatalf("createCipher: %v", err)
	}

	// 1. Change the master password. The current session stays unlocked and
	// usable: its tokens are renewed with the new master password hash on the
	// same device, the old password no longer unwraps the key and the new one
	// does.
	if err := sess.ChangeMasterPassword(ctx, oldPassword, newPassword); err != nil {
		t.Fatalf("changeMasterPassword: %v", err)
	}
	if sess.Locked() {
		t.Fatal("session locked after changing master password")
	}
	if sess.ReauthNeeded() || !sess.HasTokens() {
		t.Fatalf("session tokens not renewed after master password change: reauth=%v tokens=%v", sess.ReauthNeeded(), sess.HasTokens())
	}
	if v, err := sess.Sync(ctx); err != nil {
		t.Fatalf("same-session sync after master password change: %v", err)
	} else if got := v.ByID(item.ID); got.Name != item.Name || got.Login == nil || got.Login.Password != item.Login.Password {
		t.Fatalf("item after master password change = %+v", got)
	}
	if err := sess.VerifyMasterPassword(oldPassword); err == nil {
		t.Fatal("old master password still unlocks the wrapped key")
	}
	if err := sess.VerifyMasterPassword(newPassword); err != nil {
		t.Fatalf("new master password does not unlock the wrapped key: %v", err)
	}

	// 2. Switch KDF to the other algorithm. The vault needs no re-encryption
	// and the new KDF is used by a fresh login and offline unlock. (Vaultwarden
	// 1.38.0 and 1.37.5 register Argon2id by default, 1.30.5 PBKDF2, so the matrix covers
	// both directions.)
	argon := crypto.KDFParams{Type: crypto.KDFArgon2id, Iterations: 3, Memory: 32, Parallelism: 2}
	pbkdf2 := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: crypto.MinimumAccountPBKDF2Iterations}
	nextKDF := argon
	if sess.KDF.Type == crypto.KDFArgon2id {
		nextKDF = pbkdf2
	}
	if err := sess.ChangeKDF(ctx, newPassword, nextKDF); err != nil {
		t.Fatalf("changeKDF to %+v: %v", nextKDF, err)
	}
	if sess.KDF != nextKDF {
		t.Fatalf("session KDF after change = %+v, want %+v", sess.KDF, nextKDF)
	}
	if sess.Locked() {
		t.Fatal("session locked after changing KDF")
	}
	if sess.ReauthNeeded() || !sess.HasTokens() {
		t.Fatalf("session tokens not renewed after KDF change: reauth=%v tokens=%v", sess.ReauthNeeded(), sess.HasTokens())
	}
	if v, err := sess.Sync(ctx); err != nil {
		t.Fatalf("same-session sync after KDF change: %v", err)
	} else if got := v.ByID(item.ID); got.Name != item.Name {
		t.Fatalf("item after KDF change = %+v", got)
	}
	restored := RestoreSession(RestoreParams{
		Server: server, DeviceID: sess.DeviceID(), Endpoints: sess.Endpoints(),
		Email: email, UserID: userID, KDF: sess.KDF,
		EncryptedUserKey: sess.EncryptedUserKey, EncryptedPrivateKey: sess.EncryptedPrivateKey,
		AccountKeys: sess.AccountKeys, UserKeyID: sess.UserKeyID,
		KeyBindingHash: sess.KeyBindingHash,
	})
	if err := restored.UnlockWith(newPassword); err != nil {
		t.Fatalf("offline unlock with new KDF: %v", err)
	}
	if err := restored.UnlockWith(oldPassword); err == nil {
		t.Fatal("old master password unlocked a session using the new KDF")
	}

	// 3. Change the email: request the code, send it with the re-wrapped key,
	// then the old address cannot log in while the new address logs in with
	// the same master password and decrypts the earlier item.
	sentEmail, err := sess.SendChangeEmailCode(ctx, newPassword, newEmail)
	if err != nil {
		t.Fatalf("sendChangeEmailCode: %v", err)
	}
	if sentEmail != newEmail {
		t.Fatalf("sent email = %q, want %q", sentEmail, newEmail)
	}
	// Containers run without SMTP; Vaultwarden accepts any non-empty code
	// when mail is disabled. The client still never sends an empty code.
	if err := sess.ChangeEmail(ctx, newPassword, newEmail, "123456"); err != nil {
		t.Fatalf("changeEmail: %v", err)
	}
	if !sess.Locked() || sess.HasTokens() {
		t.Fatal("email change left keys or tokens usable in the old session")
	}
	if _, err := OpenSession(ctx, server, email, newPassword); err == nil {
		t.Fatal("old email still signs in after email change")
	}
	sess, err = OpenSession(ctx, server, newEmail, newPassword)
	if err != nil {
		t.Fatalf("login with new email: %v", err)
	}
	if sess.UserID != userID {
		t.Fatalf("new email user ID = %q, want %q", sess.UserID, userID)
	}
	if sess.KDF.Type != nextKDF.Type || sess.KDF.Memory != nextKDF.Memory ||
		sess.KDF.Iterations != nextKDF.Iterations || sess.KDF.Parallelism != nextKDF.Parallelism {
		t.Fatalf("server KDF for new email = %+v, want %+v", sess.KDF, nextKDF)
	}
	v, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after email change: %v", err)
	}
	got := v.ByID(item.ID)
	if got.ID == "" || got.Name != item.Name || got.Login == nil || got.Login.Password != item.Login.Password {
		t.Fatalf("item after email change = %+v, want %+v", got, item)
	}

	// 4. Delete the account. A wrong master password fails without changing
	// local state; the right one deletes the server account and discards keys.
	if err := sess.DeleteAccount(ctx, "wrong-password-123456"); !errors.Is(err, ErrWrongMasterPassword) {
		t.Fatalf("DeleteAccount wrong password = %v, want ErrWrongMasterPassword", err)
	}
	if sess.Locked() {
		t.Fatal("failed delete locked the local session")
	}
	if err := sess.DeleteAccount(ctx, newPassword); err != nil {
		t.Fatalf("deleteAccount: %v", err)
	}
	if !sess.Locked() || sess.HasTokens() {
		t.Fatal("delete left keys or tokens usable in the old session")
	}
	if _, err := OpenSession(ctx, server, newEmail, newPassword); err == nil {
		t.Fatal("deleted account can still sign in")
	}
}
