package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"vanguard/internal/passkey"
	"vanguard/internal/passkey/autofill"
	"vanguard/internal/vault"
	"vanguard/internal/webauthn"
)

func updateTestVault(a *app, fn func(vault.Vault) vault.Vault) {
	a.updateSlotVault(a.activeSlot(), fn)
}

func addTestPasskey(t *testing.T, a *app, cipherID, rpID, origin, username string, discoverable bool) vault.Passkey {
	t.Helper()
	reg, err := passkey.Create(passkey.CreateOptions{
		RPID: rpID, Origin: origin, Challenge: bytes.Repeat([]byte{5}, 32),
		UserName: username, UserDisplayName: username, RPName: "Test",
		UserVerified: true, Discoverable: discoverable,
	})
	if err != nil {
		t.Fatalf("passkey.Create: %v", err)
	}
	updateTestVault(a, func(v vault.Vault) vault.Vault {
		c := v.ByID(cipherID)
		updated, ok := passkey.WithPasskey(c, reg.Passkey)
		if !ok {
			t.Fatalf("WithPasskey failed")
		}
		return v.Put(updated)
	})
	return reg.Passkey
}

func assertionHash(t *testing.T, origin string) ([]byte, []byte) {
	t.Helper()
	cd, err := webauthn.ClientDataJSON("webauthn.get", bytes.Repeat([]byte{6}, 32), origin)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(cd)
	return sum[:], cd
}

func TestAutoFillEnvironmentUnlockedAssertAndRegister(t *testing.T) {
	a := openVault()
	p := addTestPasskey(t, a, "1", "github.com", "https://github.com", "avery", true)
	env := a.passkeyAutoFillEnv()
	authCalls := 0
	env.authorizeFn = func(ctx context.Context, reason string) error {
		authCalls++
		if a.locked.Peek() {
			a.locked.Set(false)
		}
		return nil
	}
	svc := autofill.NewService(env)
	hash, cd := assertionHash(t, "https://github.com")
	id, err := webauthn.ParseCredentialID(p.CredentialID)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := svc.Assert(context.Background(), autofill.AssertionRequest{
		RPID: "github.com", ClientDataHash: hash, UserVerification: autofill.UserVerificationDiscouraged,
		AllowCredentials: [][]byte{id},
	})
	if err != nil {
		t.Fatalf("Assert: %v", err)
	}
	spki, err := passkey.PublicKeySPKI(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := webauthn.VerifyAssertion(webauthn.Assertion{
		CredentialID: resp.CredentialID, UserHandle: resp.UserHandle,
		AuthenticatorData: resp.AuthenticatorData, Signature: resp.Signature, ClientDataJSON: cd,
	}, webauthn.VerifyAssertionOptions{
		RPID: "github.com", Origin: "https://github.com", Challenge: bytes.Repeat([]byte{6}, 32),
		AllowCredentials: [][]byte{id}, PublicKeySPKI: spki,
	}); err != nil {
		t.Fatalf("VerifyAssertion: %v", err)
	}
	if authCalls != 0 {
		t.Fatalf("unlocked discouraged assertion prompted %d times", authCalls)
	}

	// Registration through the service creates a passkey on the chosen login
	// and stores it in the local vault, preserving the existing passkeys.
	regHash := sha256.Sum256([]byte("registration-client-data"))
	regResp, err := svc.Register(context.Background(), autofill.RegistrationRequest{
		RPID: "alma.app", ClientDataHash: regHash[:], RPName: "Alma",
		CipherID: "5", UserName: "avery@example.com", UserDisplayName: "Avery",
		UserHandle: []byte("user-handle"), SupportedAlgorithms: []int64{webauthn.AlgES256},
		UserVerification: autofill.UserVerificationRequired,
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if authCalls != 1 {
		t.Fatalf("required-UV registration prompted %d times, want 1", authCalls)
	}
	alma := a.vault.Peek().ByID("5")
	if len(alma.Login.Passkeys) != 1 || alma.Login.Passkeys[0].RpID != "alma.app" {
		t.Fatalf("alma passkeys = %+v", alma.Login.Passkeys)
	}
	created := alma.Login.Passkeys[0]
	if created.UserName != "avery@example.com" || created.RpName != "Alma" || !created.Discoverable {
		t.Fatalf("registered passkey = %+v", created)
	}
	if got, err := webauthn.ParseCredentialID(created.CredentialID); err != nil || !bytes.Equal(got, regResp.CredentialID) {
		t.Fatalf("registration credential ID mismatch: %x, %v", got, err)
	}
	// The login's existing item is untouched.
	if len(a.vault.Peek().ByID("1").Login.Passkeys) != 2 {
		t.Fatal("registration disturbed another login's passkeys")
	}

	// The new passkey is discoverable and can assert.
	list, err := svc.ListCandidates(context.Background(), autofill.AssertionRequest{
		RPID: "alma.app", UserVerification: autofill.UserVerificationDiscouraged,
	})
	if err != nil {
		t.Fatalf("ListCandidates: %v", err)
	}
	if len(list) != 1 || list[0].CipherID != "5" || list[0].UserName != "avery@example.com" {
		t.Fatalf("candidates = %+v", list)
	}
}

func TestAutoFillEnvironmentLockedAuthorizesBeforeDecrypt(t *testing.T) {
	a := openVault()
	p := addTestPasskey(t, a, "1", "github.com", "https://github.com", "avery", true)
	env := a.passkeyAutoFillEnv()
	var events []string
	env.authorizeFn = func(ctx context.Context, reason string) error {
		events = append(events, "authorize")
		if !a.locked.Peek() {
			t.Errorf("authorize called while already unlocked (%q)", reason)
		}
		a.locked.Set(false)
		return nil
	}
	svc := autofill.NewService(env)
	hash, _ := assertionHash(t, "https://github.com")
	id, _ := webauthn.ParseCredentialID(p.CredentialID)

	a.locked.Set(true)
	if _, err := svc.Assert(context.Background(), autofill.AssertionRequest{
		RPID: "github.com", ClientDataHash: hash, UserVerification: autofill.UserVerificationDiscouraged,
		AllowCredentials: [][]byte{id},
	}); err != nil {
		t.Fatalf("locked Assert after authorization: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("authorize events = %v, want exactly one", events)
	}
	if a.locked.Peek() {
		t.Fatal("vault still locked after authorization")
	}

	// While locked, the silent path must require interaction and must not
	// call Authorize.
	events = nil
	a.locked.Set(true)
	if _, err := svc.AssertionWithoutUI(context.Background(), autofill.AssertionRequest{
		RPID: "github.com", ClientDataHash: hash, AllowCredentials: [][]byte{id},
	}); !errors.Is(err, autofill.ErrUserInteractionRequired) {
		t.Fatalf("locked silent assertion err = %v", err)
	}
	if len(events) != 0 {
		t.Fatalf("silent path authorized: %v", events)
	}
	if !a.locked.Peek() {
		t.Fatal("silent path unlocked the vault")
	}

	// A canceled local authorization leaves the vault locked and fails.
	env.authorizeFn = func(context.Context, string) error {
		events = append(events, "canceled")
		return autofill.ErrUserCanceled
	}
	svc = autofill.NewService(env)
	if _, err := svc.Assert(context.Background(), autofill.AssertionRequest{
		RPID: "github.com", ClientDataHash: hash, AllowCredentials: [][]byte{id},
	}); !errors.Is(err, autofill.ErrUserCanceled) {
		t.Fatalf("canceled authorization err = %v", err)
	}
	if !a.locked.Peek() {
		t.Fatal("canceled authorization unlocked the vault")
	}
}

func TestAutoFillEnvironmentRepromptNeedsFreshAuthorization(t *testing.T) {
	a := openVault()
	p := addTestPasskey(t, a, "1", "github.com", "https://github.com", "avery", true)
	updateTestVault(a, func(v vault.Vault) vault.Vault {
		c := v.ByID("1")
		c.Reprompt = 1
		return v.Put(c)
	})
	env := a.passkeyAutoFillEnv()
	calls := 0
	env.authorizeFn = func(context.Context, string) error {
		calls++
		return nil
	}
	svc := autofill.NewService(env)
	hash, _ := assertionHash(t, "https://github.com")
	id, _ := webauthn.ParseCredentialID(p.CredentialID)
	if _, err := svc.Assert(context.Background(), autofill.AssertionRequest{
		RPID: "github.com", ClientDataHash: hash, UserVerification: autofill.UserVerificationDiscouraged,
		AllowCredentials: [][]byte{id},
	}); err != nil {
		t.Fatalf("Assert: %v", err)
	}
	if calls != 1 {
		t.Fatalf("reprompt assertion authorized %d times, want 1", calls)
	}
	// A second assertion in the same service must still prompt afresh.
	if _, err := svc.Assert(context.Background(), autofill.AssertionRequest{
		RPID: "github.com", ClientDataHash: hash, UserVerification: autofill.UserVerificationDiscouraged,
		AllowCredentials: [][]byte{id},
	}); err != nil {
		t.Fatalf("second Assert: %v", err)
	}
	if calls != 2 {
		t.Fatalf("second reprompt assertion did not authorize afresh: %d calls", calls)
	}
}

func TestAutoFillEnvironmentSkipsHiddenSecrets(t *testing.T) {
	a := openVault()
	addTestPasskey(t, a, "1", "github.com", "https://github.com", "avery", true)
	updateTestVault(a, func(v vault.Vault) vault.Vault {
		c := v.ByID("1")
		c.OrganizationID = "org-1"
		c.Edit = true
		c.ViewPassword = false
		return v.Put(c)
	})
	env := a.passkeyAutoFillEnv()
	logins, err := env.Logins(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range logins {
		if l.CipherID == "1" {
			t.Fatalf("hidePasswords login exposed to AutoFill: %+v", l)
		}
	}
}

func TestAutoFillEnvironmentRemoteSaveAndCounter(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()
	a, _ := newRemoteApp(t, f)
	ctx := context.Background()
	stored, err := a.session.CreateCipher(ctx, vault.Cipher{
		Type: vault.TypeLogin, Name: "Remote",
		Login: &vault.Login{Username: "avery", URIs: []vault.LoginURI{{URI: "https://example.com"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	a.vault.Update(func(v vault.Vault) vault.Vault { return v.Upsert(stored) })
	env := a.passkeyAutoFillEnv()
	if env.Locked() {
		t.Fatal("unlocked remote app reported locked")
	}
	reg, err := passkey.Create(passkey.CreateOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: bytes.Repeat([]byte{2}, 32),
		UserName: "avery", UserVerified: true, Discoverable: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := env.SavePasskey(ctx, stored.ID, reg.Passkey)
	if err != nil {
		t.Fatalf("SavePasskey: %v", err)
	}
	if saved.CredentialID != reg.Passkey.CredentialID || saved.Counter != 0 {
		t.Fatalf("saved = %+v", saved)
	}
	// The passkey is on the server and in the app's vault.
	synced, err := a.session.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := synced.ByID(stored.ID)
	if len(got.Login.Passkeys) != 1 || got.Login.Passkeys[0].CredentialID != reg.Passkey.CredentialID {
		t.Fatalf("synced passkeys = %+v", got.Login.Passkeys)
	}
	if len(a.vault.Peek().ByID(stored.ID).Login.Passkeys) != 1 {
		t.Fatal("vault not updated after SavePasskey")
	}
	// Advancing the counter persists to the server too.
	saved.Counter = 4
	if err := env.UpdatePasskeyCounter(ctx, stored.ID, saved, 5); err != nil {
		t.Fatalf("UpdatePasskeyCounter: %v", err)
	}
	synced, err = a.session.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := synced.ByID(stored.ID).Login.Passkeys; len(got) != 1 || got[0].Counter != 5 {
		t.Fatalf("counter after update = %+v", got)
	}
}
