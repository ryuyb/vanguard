package app

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/bitwarden/ssotest"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

// TestRemoteAppSSOLoginUnlockSyncAndRestart drives Vanguard's full desktop UI,
// state machine, loopback callback, local master-password unlock, real vault
// sync, disk persistence, app restart, lock, and sign-out against a real
// Vaultwarden 1.38.0+ server with OIDC SSO enabled.
//
// Skipped during normal `go test ./...`; enabled when VANGUARD_E2E_SERVER,
// VANGUARD_E2E_SSO_ENABLED=true, and VANGUARD_E2E_SSO_OIDC_LISTEN are set.
func TestRemoteAppSSOLoginUnlockSyncAndRestart(t *testing.T) {
	server := strings.TrimSpace(os.Getenv("VANGUARD_E2E_SERVER"))
	if server == "" {
		t.Skip("set VANGUARD_E2E_SERVER to run against a real Vaultwarden server")
	}
	if !strings.EqualFold(strings.TrimSpace(os.Getenv("VANGUARD_E2E_SSO_ENABLED")), "true") {
		t.Skip("set VANGUARD_E2E_SSO_ENABLED=true against an SSO-enabled Vaultwarden 1.38.0+ server")
	}
	listenAddr, issuer, ok := ssotest.EnvConfig()
	if !ok {
		t.Skip("set VANGUARD_E2E_SSO_OIDC_LISTEN (e.g. :18082) to run full live OIDC E2E")
	}

	ctx := context.Background()
	oidc := ssotest.StartMockOIDC(t, listenAddr, issuer)

	// Register a real account and seed an encrypted vault item on Vaultwarden.
	email := "vanguard-app-sso-e2e-" + crypto.RandomID() + "@example.com"
	const password = "vanguard-app-sso-e2e-master-password-99"
	seedSess, err := bitwarden.RegisterAccount(ctx, server, "Vanguard App SSO E2E", email, password, "app sso e2e")
	if err != nil {
		t.Fatalf("RegisterAccount: %v", err)
	}
	seeded, err := seedSess.CreateCipher(ctx, vault.Cipher{
		Type:  vault.TypeLogin,
		Name:  "App SSO E2E Vault Item",
		Notes: "decrypted-in-desktop-ui",
		Login: &vault.Login{Username: "app-sso-user", Password: "app-sso-secret-value"},
	})
	if err != nil {
		t.Fatalf("seed CreateCipher: %v", err)
	}
	defer func() { _ = seedSess.DeleteCipher(context.Background(), seeded.ID) }()

	oidc.SetUser(email, "Vanguard App SSO E2E")

	// Mount a real desktop app instance pointing at the live Vaultwarden server.
	dir := t.TempDir()
	a := newApp()
	a.online = true
	a.store = newPersistStore(dir)
	a.server = server
	a.savedEmail = email

	browserDone := make(chan error, 1)
	a.openURLErrFn = func(raw string) error {
		go func() {
			out, derr := oidc.DriveBrowserLogin(ctx, raw)
			if derr != nil {
				browserDone <- derr
				return
			}
			if out.StatusCode != http.StatusOK {
				browserDone <- errors.New("loopback callback returned non-200 status")
				return
			}
			browserDone <- nil
		}()
		return nil
	}

	tt := ui.NewTester(a.view, 1080, 720)
	if !tt.HasText(locales.SsoLoginButton()) {
		t.Fatalf("missing SSO login button on login screen: %q", tt.Texts())
	}
	if err := tt.Click(locales.SsoLoginButton()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// 1. Live DiscoverSSO transitions UI into configuration phase.
	waitUntilUI(t, tt, 10*time.Second, func() bool {
		p := a.sso.Peek()
		return p != nil && p.Phase == ssoPhaseConfigure
	})
	tt.Frame()

	// 2. Clicking "Continue in browser" runs StartSSOFlow -> real Vaultwarden
	//    authorize -> Mock OIDC -> Vaultwarden oidc-signin -> loopback callback
	//    -> real ExchangeCode (/identity/connect/token) -> ssoPhaseUnlock.
	if err := tt.Click(locales.SsoContinueBrowser()); err != nil {
		t.Fatal(err)
	}
	waitUntilUI(t, tt, 20*time.Second, func() bool {
		p := a.sso.Peek()
		return p != nil && p.Phase == ssoPhaseUnlock
	})
	tt.Frame()

	select {
	case berr := <-browserDone:
		if berr != nil {
			t.Fatalf("browser redirect flow failed: %v", berr)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for browser redirect goroutine")
	}

	// Security invariant: nothing persisted on disk before local master-password unlock.
	if _, err := os.Stat(a.store.statePath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("state.json must not exist before vault unlock, err=%v", err)
	}

	// 3. Wrong master password stays locked and creates no session.
	var unlockErrMsg string
	a.submitSSOUnlock("wrong-master-password", func(msg string) { unlockErrMsg = msg })
	waitUntilUI(t, tt, 5*time.Second, func() bool { return unlockErrMsg != "" })
	if len(a.slots) != 0 {
		t.Fatal("wrong password created a session")
	}

	// 4. Correct master password unlocks locally, syncs real Vaultwarden vault, and opens vault UI.
	a.submitSSOUnlock(password, func(msg string) { t.Errorf("unexpected unlock error: %s", msg) })
	waitUntilUI(t, tt, 15*time.Second, func() bool {
		return a.screen.Peek() == screenVault && !a.locked.Peek() && len(a.slots) == 1 &&
			a.vault.Peek().ByID(seeded.ID).ID == seeded.ID
	})
	tt.Frame()

	got := a.vault.Peek().ByID(seeded.ID)
	if got.Name != seeded.Name || got.Notes != seeded.Notes ||
		got.Login == nil || got.Login.Username != "app-sso-user" || got.Login.Password != "app-sso-secret-value" {
		t.Fatalf("synced vault item in app UI mismatch: %+v login=%+v", got, got.Login)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked UI reads during live SSO flow: %v", u)
	}

	// Verify state.json never stores the master password or plaintext tokens.
	rawState, err := os.ReadFile(a.store.statePath())
	if err != nil {
		t.Fatalf("read state.json: %v", err)
	}
	for _, secret := range []string{password, a.session.Token(), a.session.RefreshToken} {
		if secret != "" && strings.Contains(string(rawState), secret) {
			t.Fatalf("plaintext secret leaked into state.json")
		}
	}

	// 5. App restart: restores locked, unlocks locally with master password,
	//    unseals tokens, and syncs live from real Vaultwarden.
	a2 := newApp()
	a2.online = true
	a2.store = newPersistStore(dir)
	if !a2.restorePersisted() {
		t.Fatal("restorePersisted returned false after live SSO login")
	}
	if !a2.locked.Peek() || a2.session == nil || !a2.session.Locked() {
		t.Fatal("restored SSO session must start locked after restart")
	}
	if a2.session.AuthMethod != "sso" {
		t.Fatalf("restored AuthMethod = %q, want sso", a2.session.AuthMethod)
	}
	if a2.unlock("wrong-password-after-restart") {
		t.Fatal("wrong password unlocked restored SSO session")
	}
	if !a2.unlock(password) {
		t.Fatal("correct password failed to unlock restored SSO session")
	}
	if cached := a2.vault.Peek().ByID(seeded.ID); cached.Name != seeded.Name {
		t.Fatalf("restored offline cache missing seeded item: %+v", cached)
	}
	liveVault, err := a2.session.Sync(ctx)
	if err != nil {
		t.Fatalf("live Sync after restart with unsealed SSO tokens: %v", err)
	}
	if synced := liveVault.ByID(seeded.ID); synced.Name != seeded.Name {
		t.Fatalf("live Sync after restart missing seeded item: %+v", synced)
	}

	// 6. Lock & sign-out clean up keys, tokens, and persisted cache.
	a2.lock()
	if !a2.locked.Peek() || !a2.session.Locked() || a2.session.Token() != "" {
		t.Fatal("lock did not scrub keys and tokens")
	}
	a2.signOut()
	if len(a2.slots) != 0 || a2.session != nil || a2.screen.Peek() != screenLogin {
		t.Fatal("signOut did not clean up SSO session")
	}
	if _, err := os.Stat(a2.store.vaultCachePath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("vault-cache.json remained after signOut: %v", err)
	}
}
