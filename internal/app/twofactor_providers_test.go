package app

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

func signInToTwoFactor(t *testing.T, f *fakeServer, configure func(*app)) (*app, *ui.Tester) {
	t.Helper()
	f.mu.Lock()
	providers, data, verify := f.twoFactorProviders, f.twoFactorData, f.twoFactorVerify
	rememberToken, trustedToken := f.twoFactorRememberToken, f.trustedDeviceToken
	f.twoFactorProviders, f.twoFactorData, f.twoFactorVerify = nil, nil, nil
	f.twoFactorRememberToken, f.trustedDeviceToken = "", ""
	f.mu.Unlock()
	if _, err := bitwarden.RegisterAccount(t.Context(), f.url(), "Fake User", fakeEmail, fakePassword, ""); err != nil {
		t.Fatalf("seed account: %v", err)
	}
	f.mu.Lock()
	f.twoFactorProviders, f.twoFactorData, f.twoFactorVerify = providers, data, verify
	f.twoFactorRememberToken, f.trustedDeviceToken = rememberToken, trustedToken
	f.mu.Unlock()
	a := newApp()
	a.online = true
	if configure != nil {
		configure(a)
	}
	tt := ui.NewTester(a.view, 1080, 680)
	clickLabel(t, tt, "Server address")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(f.url())
	clickLabel(t, tt, "Email address")
	tt.Type(fakeEmail)
	clickLabel(t, tt, locales.AuthMasterPasswordLabel())
	tt.Type(fakePassword)
	if err := tt.Click("Log in"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool { return a.twoFactor.Peek() != nil })
	tt.Frame()
	return a, tt
}

func fakePending(providers ...string) *twoFactorPending {
	p := &twoFactorPending{
		Server:    "https://vault.example.com",
		Email:     "avery@example.com",
		Password:  "pw",
		Providers: providers,
	}
	for _, provider := range providers {
		switch provider {
		case bitwarden.TwoFactorDuo:
			p.DuoAuthURL = "https://api-1234.duosecurity.com/oauth/v1/authorize?client_id=x&request=y"
		case bitwarden.TwoFactorWebAuthn:
			p.WebAuthnOptions = json.RawMessage(`{"challenge":"Y2hhbGxlbmdl","timeout":30000,"allowCredentials":[]}`)
			p.WebAuthnTimeout = 30 * time.Second
			p.WebVaultURL = "https://vault.example.com"
		}
	}
	return p
}

func TestTwoFactorShowsDeclaredProviders(t *testing.T) {
	a := newApp()
	a.twoFactor.Set(fakePending("0", "1", "2", "3", "7", "8"))
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()
	for _, want := range []string{"Authenticator", "Email", "Recovery code", "Duo", "YubiKey", "WebAuthn"} {
		if !tt.HasText(want) {
			t.Errorf("missing provider %q in %q", want, tt.Texts())
		}
	}
	// Providers the server did not list are absent.
	for _, absent := range []string{"U2F", "Organization Duo"} {
		if tt.HasText(absent) {
			t.Errorf("undeclared provider %q shown", absent)
		}
	}

	// Only declared and supported providers are offered.
	a.twoFactor.Set(fakePending("4", "6"))
	tt.Frame()
	if !tt.HasText("does not support") {
		t.Fatalf("no unsupported-provider message: %q", tt.Texts())
	}

	// A server listing Duo without data says it is unavailable rather than
	// opening anything.
	a.twoFactor.Set(&twoFactorPending{Server: "https://vault.example.com", Email: "a@example.com", Password: "pw", Providers: []string{"2"}, Provider: "2"})
	tt.Frame()
	if !tt.HasText("Duo sign-in isn't available") {
		t.Fatalf("missing unavailable message: %q", tt.Texts())
	}
}

func TestTwoFactorYubiKeySignIn(t *testing.T) {
	const otp = "ccccccbcgujhingjrdejhgfnuetrgigvejhhgbkugded"
	f := newFakeServer(t)
	defer f.close()
	f.twoFactorProviders = []string{"3"}
	f.twoFactorData = map[string]any{"3": map[string]any{"Nfc": true}}
	f.twoFactorVerify = func(provider, token, remember string) bool {
		return provider == "3" && token == otp
	}
	a, tt := signInToTwoFactor(t, f, nil)
	if !tt.HasText("YubiKey") || !tt.HasText("insert your YubiKey and touch it") {
		t.Fatalf("YubiKey screen missing: %q", tt.Texts())
	}

	// A malformed code is refused locally.
	before := f.formCount()
	clickLabel(t, tt, "Verification code")
	tt.Type("123456")
	if err := tt.Click("Verify"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("That isn't a YubiKey code") {
		t.Fatalf("missing invalid YubiKey message: %q", tt.Texts())
	}
	if f.formCount() != before {
		t.Fatalf("malformed OTP reached the server: %d new forms", f.formCount()-before)
	}

	// The full 44-character modhex OTP signs in, in the same shape the
	// server expects.
	clickLabel(t, tt, "Verification code")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(otp)
	if err := tt.Click("Verify"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool { return a.screen.Peek() == screenVault })
	if a.session == nil || a.session.Locked() {
		t.Fatal("no open session after YubiKey sign-in")
	}
	form := f.lastForm()
	if form.Get("twoFactorProvider") != "3" || form.Get("twoFactorToken") != otp || form.Get("twoFactorRemember") != "0" {
		t.Fatalf("submitted form = %v", form)
	}
}

func TestTwoFactorDuoAuthURLSignIn(t *testing.T) {
	const authURL = "https://api-1234.duosecurity.com/oauth/v1/authorize?client_id=x&request=y"
	f := newFakeServer(t)
	defer f.close()
	f.twoFactorProviders = []string{"2"}
	f.twoFactorData = map[string]any{"2": map[string]any{"AuthUrl": authURL}}
	f.twoFactorVerify = func(provider, token, remember string) bool {
		return provider == "2" && token == "duo-code|duo-state"
	}
	var opened []string
	a, tt := signInToTwoFactor(t, f, func(a *app) {
		a.openURLFn = func(raw string) { opened = append(opened, raw) }
	})
	if !tt.HasText("Duo") || !tt.HasText("Open Duo") {
		t.Fatalf("Duo screen missing: %q", tt.Texts())
	}
	// A callback before the prompt is opened is ignored.
	a.handleDeepLink("bitwarden://duo-callback?code=duo-code&state=duo-state")
	tt.Frame()
	if a.loggingIn.Peek() || a.session != nil {
		t.Fatal("unopened Duo callback started a sign-in")
	}
	if err := tt.Click("Open Duo"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(opened) != 1 || opened[0] != authURL {
		t.Fatalf("opened URLs = %v", opened)
	}
	if !tt.HasText("Open Duo again") {
		t.Fatalf("Duo opened state missing: %q", tt.Texts())
	}
	a.handleDeepLink("bitwarden://duo-callback?code=duo-code&state=duo-state")
	waitScreen(t, tt, func() bool { return a.screen.Peek() == screenVault })
	if a.session == nil || a.session.Locked() {
		t.Fatal("no session after Duo sign-in")
	}
	if form := f.lastForm(); form.Get("twoFactorProvider") != "2" || form.Get("twoFactorToken") != "duo-code|duo-state" || form.Get("twoFactorRemember") != "0" {
		t.Fatalf("Duo form = %v", form)
	}
}

func TestTwoFactorDuoRejectsUntrustedURLAndBadCallback(t *testing.T) {
	var opened []string
	a := newApp()
	a.openURLFn = func(raw string) { opened = append(opened, raw) }
	p := fakePending("2")
	p.DuoAuthURL = "https://evil.example.com/oauth/v1/authorize?client_id=x&request=y"
	a.twoFactor.Set(p)
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()
	if !tt.HasText("untrusted Duo address") {
		t.Fatalf("untrusted message missing: %q", tt.Texts())
	}
	if err := tt.Click("Open Duo"); err == nil {
		tt.Frame()
	}
	if len(opened) != 0 {
		t.Fatalf("untrusted URL opened: %v", opened)
	}

	// A deep link that arrives before any browser prompt was opened is
	// ignored: a local app or page cannot interrupt the pending sign-in.
	p.DuoAuthURL = "https://api-1234.duosecurity.com/oauth/v1/authorize?client_id=x&request=y"
	a.twoFactor.Set(p)
	a.authErr.Set("")
	tt.Frame()
	a.handleDeepLink("bitwarden://duo-callback?code=code&state=state")
	tt.Frame()
	if a.loggingIn.Peek() || a.authErr.Peek() != "" || a.twoFactor.Peek() == nil {
		t.Fatalf("unopened deep link changed the flow: err=%q", a.authErr.Peek())
	}

	// A malformed pasted callback is refused before any server request.
	a.submitDuoCallbackInput("bitwarden://duo-callback?code=only")
	tt.Frame()
	if !tt.HasText("isn't a valid Duo callback") {
		t.Fatalf("bad callback message missing: %q", tt.Texts())
	}
	if a.loggingIn.Peek() || a.twoFactor.Peek() == nil {
		t.Fatal("bad callback changed the flow")
	}

	// A stale deep link after Back is ignored and creates no session.
	a.clearTwoFactor()
	tt.Frame()
	if a.twoFactor.Peek() != nil || a.session != nil {
		t.Fatal("cancel left pending state or a session")
	}
	a.handleDeepLink("bitwarden://duo-callback?code=c&state=s")
	tt.Frame()
	if a.loggingIn.Peek() || a.session != nil {
		t.Fatal("stale callback started a sign-in")
	}
}

func TestTwoFactorDuoLegacyBrowserSession(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()
	host, signature := "api-12345.duosecurity.com", "TX|abc|def:APP|ghi|jkl"
	f.twoFactorProviders = []string{"2"}
	f.twoFactorData = map[string]any{"2": map[string]any{"Host": host, "Signature": signature}}
	wantToken := "AUTH|YXV0aA|c2ln:APP|ghi|jkl"
	f.twoFactorVerify = func(provider, token, remember string) bool {
		return provider == "2" && token == wantToken
	}
	var opened []string
	a, tt := signInToTwoFactor(t, f, func(a *app) {
		a.openURLFn = func(raw string) { opened = append(opened, raw) }
	})
	if !tt.HasText("older Duo sign-in flow") {
		t.Fatalf("legacy degradation message missing: %q", tt.Texts())
	}
	if err := tt.Click("Open Duo"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(opened) != 1 {
		t.Fatalf("opened URLs = %v", opened)
	}
	pageURL := opened[0]
	u, err := url.Parse(pageURL)
	if err != nil || u.Hostname() != "127.0.0.1" || !strings.HasPrefix(u.Path, "/") {
		t.Fatalf("legacy page URL = %q (%v)", pageURL, err)
	}
	resp, err := http.Get(pageURL)
	if err != nil {
		t.Fatalf("GET legacy Duo page: %v", err)
	}
	page, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("legacy page status = %d", resp.StatusCode)
	}
	html := string(page)
	for _, want := range []string{
		"https://" + host,
		"frame/web/v1/auth",
		"Content-Security-Policy",
		"/frame/web/v1/auth?tx=",
	} {
		if !strings.Contains(html, want) {
			t.Errorf("legacy page missing %q", want)
		}
	}
	if strings.Contains(html, fakePassword) {
		t.Fatal("legacy page contains the master password")
	}

	postURL := pageURL + "result"
	beforeForms := f.formCount()
	// Forged cross-origin or non-loopback Host replies are refused.
	req, err := http.NewRequest(http.MethodPost, postURL, strings.NewReader(`{"token":"`+wantToken+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Origin", "https://evil.example")
	if resp, err := http.DefaultClient.Do(req); err != nil {
		t.Fatalf("POST with forged Origin: %v", err)
	} else {
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("forged Origin status = %d, want 403", resp.StatusCode)
		}
	}
	req, err = http.NewRequest(http.MethodPost, postURL, strings.NewReader(`{"token":"`+wantToken+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "evil.example"
	if resp, err := http.DefaultClient.Do(req); err != nil {
		t.Fatalf("POST with forged Host: %v", err)
	} else {
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("forged Host status = %d, want 404", resp.StatusCode)
		}
	}
	if f.formCount() != beforeForms {
		t.Fatal("forged loopback reply submitted to the server")
	}

	resp, err = http.Post(postURL, "application/json", strings.NewReader(`{"token":"`+wantToken+`"}`))
	if err != nil {
		t.Fatalf("POST Duo result: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("POST Duo result status = %d", resp.StatusCode)
	}
	waitScreen(t, tt, func() bool { return a.screen.Peek() == screenVault })
	if a.session == nil || a.session.Locked() {
		t.Fatal("no session after legacy Duo sign-in")
	}
	if form := f.lastForm(); form.Get("twoFactorToken") != wantToken {
		t.Fatalf("submitted legacy Duo token = %q", form.Get("twoFactorToken"))
	}

	// The one-shot loopback server is closed after the response.
	if resp, err := http.Get(pageURL); err == nil {
		resp.Body.Close()
		t.Fatal("legacy Duo page still served after completion")
	}
}

func TestTwoFactorWebAuthnSignIn(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()
	options := map[string]any{"challenge": "Y2hhbGxlbmdl", "timeout": 30000, "rpId": "vault.example.com", "allowCredentials": []any{}}
	f.twoFactorProviders = []string{"7"}
	f.twoFactorData = map[string]any{"7": options}
	f.twoFactorVerify = func(provider, token, remember string) bool {
		var obj map[string]any
		if json.Unmarshal([]byte(token), &obj) != nil {
			return false
		}
		resp, _ := obj["response"].(map[string]any)
		return provider == "7" && obj["type"] == "public-key" && obj["id"] == "cred" && resp["signature"] == "c2ln"
	}
	var opened []string
	a, tt := signInToTwoFactor(t, f, func(a *app) {
		a.openURLFn = func(raw string) { opened = append(opened, raw) }
	})
	if !tt.HasText("WebAuthn") || !tt.HasText("Use security key") {
		t.Fatalf("WebAuthn screen missing: %q", tt.Texts())
	}
	if err := tt.Click("Use security key"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(opened) != 1 {
		t.Fatalf("opened URLs = %v", opened)
	}
	connector, err := url.Parse(opened[0])
	if err != nil {
		t.Fatal(err)
	}
	if connector.Path != "/webauthn-connector.html" || connector.Query().Get("v") != "2" {
		t.Fatalf("connector URL = %s", opened[0])
	}
	raw, err := base64.StdEncoding.DecodeString(connector.Query().Get("data"))
	if err != nil {
		t.Fatalf("connector data: %v", err)
	}
	var payload struct {
		Data   map[string]any `json:"data"`
		Mobile bool           `json:"mobile"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil || !payload.Mobile || payload.Data["challenge"] != "Y2hhbGxlbmdl" {
		t.Fatalf("connector payload = %s (%v)", raw, err)
	}

	// A browser cancellation callback shows an actionable message and
	// submits nothing.
	before := f.formCount()
	a.handleDeepLink("bitwarden://webauthn-callback?error=NotAllowedError")
	tt.Frame()
	if !tt.HasText("cancelled or timed out") {
		t.Fatalf("cancelled message missing: %q", tt.Texts())
	}
	if f.formCount() != before {
		t.Fatal("cancelled WebAuthn callback submitted to the server")
	}

	assertion := `{"id":"cred","rawId":"Y3JlZA","type":"public-key","response":{"authenticatorData":"YXV0aA","clientDataJson":"Y2xpZW50","signature":"c2ln"}}`
	a.handleDeepLink("bitwarden://webauthn-callback?data=" + url.QueryEscape(assertion))
	waitScreen(t, tt, func() bool { return a.screen.Peek() == screenVault })
	if a.session == nil || a.session.Locked() {
		t.Fatal("no session after WebAuthn sign-in")
	}
	submitted := f.lastForm().Get("twoFactorToken")
	if !strings.Contains(submitted, `"clientDataJson":"Y2xpZW50"`) || !strings.Contains(submitted, `"extensions":{}`) {
		t.Fatalf("submitted assertion = %s", submitted)
	}
}

func TestTwoFactorWebAuthnTimeoutAndInvalidCallback(t *testing.T) {
	opened := 0
	a := newApp()
	a.openURLFn = func(string) { opened++ }
	p := fakePending("7")
	p.WebAuthnTimeout = 25 * time.Millisecond
	a.twoFactor.Set(p)
	a.screen.Set(screenLogin)
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()
	assertion := `{"id":"cred","rawId":"Y3JlZA","type":"public-key","response":{"authenticatorData":"YXV0aA","clientDataJson":"Y2xpZW50","signature":"c2ln"}}`
	// A deep link before the browser was opened is ignored.
	a.handleDeepLink("bitwarden://webauthn-callback?data=" + url.QueryEscape(assertion))
	tt.Frame()
	if a.loggingIn.Peek() || a.authErr.Peek() != "" || a.session != nil {
		t.Fatalf("unopened WebAuthn deep link changed the flow: err=%q", a.authErr.Peek())
	}
	if err := tt.Click("Use security key"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool { return strings.Contains(a.authErr.Peek(), "timed out") })
	if opened != 1 || a.session != nil {
		t.Fatalf("opened=%d session=%v", opened, a.session)
	}
	// A callback that arrives after the timeout is ignored.
	a.handleDeepLink("bitwarden://webauthn-callback?data=" + url.QueryEscape(assertion))
	tt.Frame()
	if !strings.Contains(a.authErr.Peek(), "timed out") {
		t.Fatalf("late WebAuthn callback changed the error to %q", a.authErr.Peek())
	}
	if a.loggingIn.Peek() || a.session != nil {
		t.Fatal("late WebAuthn callback started a sign-in")
	}

	// The manual fallback still reports malformed pasted callbacks.
	if a.submitWebAuthnCallbackInput("bitwarden://webauthn-callback?data=not-json") {
		t.Fatal("malformed pasted WebAuthn callback accepted")
	}
	tt.Frame()
	if !strings.Contains(a.authErr.Peek(), "isn't a valid WebAuthn callback") {
		t.Fatalf("invalid pasted callback message = %q", a.authErr.Peek())
	}
	if a.loggingIn.Peek() || a.session != nil {
		t.Fatal("invalid WebAuthn callback started a sign-in")
	}

	// An untrusted/challenge-less provider never opens the browser.
	p2 := fakePending("7")
	p2.WebAuthnOptions = json.RawMessage(`{}`)
	a.twoFactor.Set(p2)
	tt.Frame()
	if err := tt.Click("Use security key"); err == nil {
		tt.Frame()
	}
	if opened != 1 {
		t.Fatal("provider without challenge options opened the browser")
	}
}

func TestTwoFactorWebAuthnManualCallbackPaste(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()
	options := map[string]any{"challenge": "Y2hhbGxlbmdl", "timeout": 30000, "rpId": "vault.example.com", "allowCredentials": []any{}}
	f.twoFactorProviders = []string{"7"}
	f.twoFactorData = map[string]any{"7": options}
	f.twoFactorVerify = func(provider, token, remember string) bool {
		var obj map[string]any
		if json.Unmarshal([]byte(token), &obj) != nil {
			return false
		}
		resp, _ := obj["response"].(map[string]any)
		return provider == "7" && obj["type"] == "public-key" && obj["id"] == "cred" && resp["signature"] == "c2ln"
	}
	var opened []string
	a, tt := signInToTwoFactor(t, f, func(a *app) {
		a.openURLFn = func(raw string) { opened = append(opened, raw) }
	})
	assertion := `{"id":"cred","rawId":"Y3JlZA","type":"public-key","response":{"authenticatorData":"YXV0aA","clientDataJson":"Y2xpZW50","signature":"c2ln"}}`
	callback := "bitwarden://webauthn-callback?data=" + url.QueryEscape(assertion)
	if err := tt.Click("Having trouble? Paste the callback URL"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, tt, "WebAuthn callback URL or assertion")
	tt.Type("not a callback")
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("isn't a valid WebAuthn callback") {
		t.Fatalf("invalid paste message missing: %q", tt.Texts())
	}
	if a.loggingIn.Peek() || len(opened) != 0 {
		t.Fatal("invalid paste opened the browser or started a sign-in")
	}
	clickLabel(t, tt, "WebAuthn callback URL or assertion")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(callback)
	if err := tt.Click("Continue"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool { return a.screen.Peek() == screenVault })
	if a.session == nil || a.session.Locked() {
		t.Fatal("no session after manual WebAuthn callback")
	}
	if form := f.lastForm(); form.Get("twoFactorProvider") != "7" {
		t.Fatalf("manual WebAuthn form = %v", form)
	}
}

func TestTwoFactorDuoDeepLinkAfterTimeoutIgnored(t *testing.T) {
	oldTimeout := duoChallengeTimeout
	duoChallengeTimeout = 25 * time.Millisecond
	defer func() { duoChallengeTimeout = oldTimeout }()
	a := newApp()
	a.openURLFn = func(string) {}
	a.twoFactor.Set(fakePending("2"))
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()
	if err := tt.Click("Open Duo"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool { return strings.Contains(a.authErr.Peek(), "timed out") })
	a.handleDeepLink("bitwarden://duo-callback?code=c&state=s")
	tt.Frame()
	if !strings.Contains(a.authErr.Peek(), "timed out") {
		t.Fatalf("late Duo callback changed the error to %q", a.authErr.Peek())
	}
	if a.loggingIn.Peek() || a.session != nil {
		t.Fatal("late Duo callback started a sign-in")
	}
}

func TestTwoFactorRememberedDevicePersistence(t *testing.T) {
	const deviceToken = "trusted-device-token-1"
	const otp = "123456"
	f := newFakeServer(t)
	defer f.close()
	f.twoFactorProviders = []string{"0"}
	f.twoFactorData = map[string]any{"0": nil}
	f.twoFactorVerify = func(provider, token, remember string) bool {
		return provider == "0" && token == otp && remember == "1"
	}
	f.twoFactorRememberToken = deviceToken
	store := newPersistStore(t.TempDir())
	a, tt := signInToTwoFactor(t, f, func(a *app) { a.store = store })
	if err := tt.Click("Remember this device"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, tt, "Verification code")
	tt.Type(otp)
	if err := tt.Click("Verify"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool { return a.screen.Peek() == screenVault })
	sl := a.activeSlot()
	if sl == nil || sl.EncryptedTwoFactorToken == "" {
		t.Fatal("remembered device token was not sealed into the slot")
	}
	if strings.Contains(sl.EncryptedTwoFactorToken, deviceToken) {
		t.Fatal("sealed token contains the plaintext")
	}
	statePath := store.statePath()
	raw, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatalf("read state.json: %v", err)
	}
	if strings.Contains(string(raw), deviceToken) {
		t.Fatal("state.json contains the trusted-device token in plaintext")
	}
	if !strings.Contains(string(raw), "encryptedTwoFactorToken") {
		t.Fatalf("state.json has no encrypted token field: %s", raw)
	}

	// A restart unlocks with the same store and signs in using the trusted
	// device without asking for a second step.
	f.mu.Lock()
	f.trustedDeviceToken = deviceToken
	f.twoFactorVerify = func(provider, token, remember string) bool {
		return false // any real two-step submission would fail
	}
	f.mu.Unlock()

	a2 := newApp()
	a2.store = store
	if !a2.restorePersisted() {
		t.Fatal("restorePersisted found no account")
	}
	if trust, ok := a2.deviceTrustForSignIn(f.url(), fakeEmail); !ok || trust.EncryptedToken == "" {
		t.Fatal("restored slot lost its trusted-device token")
	}
	a2.online = true
	tt2 := ui.NewTester(a2.view, 1080, 680)
	a2.remoteSignIn(fakeEmail, fakePassword, f.url())
	waitScreen(t, tt2, func() bool {
		sl := a2.activeSlot()
		return sl != nil && !sl.Locked.Peek() && a2.screen.Peek() == screenVault
	})
	f.mu.Lock()
	last := f.lastTokenForm
	f.mu.Unlock()
	if last.Get("twoFactorProvider") != "5" || last.Get("twoFactorToken") != deviceToken {
		t.Fatalf("trusted-device form = %v", last)
	}
	if sl := a2.activeSlot(); sl.EncryptedTwoFactorToken == "" {
		t.Fatal("trusted-device token was dropped after the remembered sign-in")
	}

	// Signing out clears the session but keeps the sealed trusted-device
	// record, so the next sign-in on this device still skips the challenge.
	a2.signOut()
	tt2.Frame()
	a3 := newApp()
	a3.store = store
	a3.online = true
	tt3 := ui.NewTester(a3.view, 1080, 680)
	a3.remoteSignIn(fakeEmail, fakePassword, f.url())
	waitScreen(t, tt3, func() bool {
		sl := a3.activeSlot()
		return sl != nil && !sl.Locked.Peek() && a3.screen.Peek() == screenVault
	})
	if form := f.lastForm(); form.Get("twoFactorProvider") != "5" || form.Get("twoFactorToken") != deviceToken {
		t.Fatalf("trusted-device form after sign-out = %v", form)
	}
	if sl := a3.activeSlot(); sl == nil || sl.EncryptedTwoFactorToken == "" {
		t.Fatal("trusted-device token was not kept across sign-out")
	}
}

func TestTwoFactorRememberNotPersistedWhenUncheckedOrUnsupported(t *testing.T) {
	const otp = "123456"
	for _, tc := range []struct {
		name          string
		remember      bool
		serverReturns string
	}{
		{name: "unchecked", remember: false, serverReturns: "should-not-store"},
		{name: "server cannot remember", remember: true, serverReturns: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeServer(t)
			defer f.close()
			f.twoFactorProviders = []string{"0"}
			f.twoFactorData = map[string]any{"0": nil}
			f.twoFactorVerify = func(provider, token, remember string) bool {
				return provider == "0" && token == otp
			}
			f.twoFactorRememberToken = tc.serverReturns
			store := newPersistStore(t.TempDir())
			a, tt := signInToTwoFactor(t, f, func(a *app) { a.store = store })
			if tc.remember {
				if err := tt.Click("Remember this device"); err != nil {
					t.Fatal(err)
				}
			}
			clickLabel(t, tt, "Verification code")
			tt.Type(otp)
			if err := tt.Click("Verify"); err != nil {
				t.Fatal(err)
			}
			waitScreen(t, tt, func() bool { return a.screen.Peek() == screenVault })
			if sl := a.activeSlot(); sl != nil && sl.EncryptedTwoFactorToken != "" {
				t.Fatalf("unexpected persisted token for %s", tc.name)
			}
			raw, err := os.ReadFile(store.statePath())
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(raw), "encryptedTwoFactorToken") {
				t.Fatalf("state.json stored a token for %s: %s", tc.name, raw)
			}
		})
	}
}

func TestTwoFactorErrorMessageClassification(t *testing.T) {
	apiErr := func(msg string) error { return &bitwarden.APIError{Status: 400, Message: msg} }
	for _, tc := range []struct {
		name     string
		provider string
		err      error
		want     string
	}{
		{"network", "0", errors.New("dial tcp: connection refused"), "Could not reach the server"},
		{"server unsupported yubikey", "3", apiErr("Yubikey support is disabled"), "does not support"},
		{"server unsupported webauthn", "7", apiErr("Configured DOMAIN is not compatible with Webauthn"), "does not support"},
		{"not configured yubikey", "3", apiErr("No YubiKey devices registered"), "not set up"},
		{"not configured webauthn", "7", apiErr("No Webauthn devices registered"), "not set up"},
		{"duo service", "2", apiErr("Error requesting Duo health check"), "Duo verification is unavailable"},
		{"yubikey rejected", "3", apiErr("Failed to verify Yubikey against OTP server"), "did not accept that YubiKey code"},
		{"duo rejected", "2", apiErr("Error validating duo authentication"), "Duo verification was not accepted"},
		{"webauthn rejected", "7", apiErr("Credential not present"), "security key response was not accepted"},
		{"authenticator wrong code", "0", &bitwarden.TwoFactorChallenge{Providers: []string{"0"}}, "That code was not accepted"},
	} {
		got, _ := twoFactorErrorMessage(tc.provider, tc.err)
		if !strings.Contains(got, tc.want) {
			t.Errorf("%s: message = %q, want containing %q", tc.name, got, tc.want)
		}
	}
}

func TestOpenSessionWithTwoFactorRejectsUndeclaredProvider(t *testing.T) {
	a := newApp()
	a.twoFactor.Set(&twoFactorPending{
		Server: "https://vault.example.com", Email: "a@example.com", Password: "pw",
		Providers: []string{"0"}, Provider: "0",
	})
	a.submitTwoFactor("3", "ccccccbcgujhingjrdejhgfnuetrgigvejhhgbkugded", false)
	if !strings.Contains(a.authErr.Peek(), "does not support") {
		t.Fatalf("undeclared provider error = %q", a.authErr.Peek())
	}
}

// Keep crypto imported for the session construction tests' helpers.
var _ = crypto.RandomID

func TestTwoFactorDuoRejectionRefreshesChallenge(t *testing.T) {
	const authURL = "https://api-1234.duosecurity.com/oauth/v1/authorize?client_id=x&request=y"
	f := newFakeServer(t)
	defer f.close()
	f.twoFactorProviders = []string{"2"}
	f.twoFactorData = map[string]any{"2": map[string]any{"AuthUrl": authURL}}
	f.twoFactorVerify = func(provider, token, remember string) bool { return false }
	var opened []string
	a, tt := signInToTwoFactor(t, f, func(a *app) {
		a.openURLFn = func(raw string) { opened = append(opened, raw) }
	})
	if err := tt.Click("Open Duo"); err != nil {
		t.Fatal(err)
	}
	before := f.formCount()
	a.handleDeepLink("bitwarden://duo-callback?code=bad&state=bad")
	waitScreen(t, tt, func() bool {
		return a.authErr.Peek() != "" && !a.loggingIn.Peek() && a.twoFactor.Peek() != nil
	})
	if !strings.Contains(a.authErr.Peek(), "Duo verification was not accepted") {
		t.Fatalf("Duo rejection message = %q", a.authErr.Peek())
	}
	if a.session != nil {
		t.Fatal("rejected Duo sign-in opened a session")
	}
	if f.formCount() < before+2 {
		t.Fatalf("Duo rejection did not refresh the challenge (%d forms)", f.formCount()-before)
	}
	if p := a.twoFactor.Peek(); p.DuoAuthURL != authURL || p.DuoOpened {
		t.Fatalf("refreshed Duo pending = %+v", p)
	}
	if len(opened) != 1 {
		t.Fatalf("refresh opened the browser unexpectedly: %v", opened)
	}
}

func TestTwoFactorYubiKeyRejectedKeepsChallengeForRetry(t *testing.T) {
	const otp = "ccccccbcgujhingjrdejhgfnuetrgigvejhhgbkugded"
	badOTP := otp[:len(otp)-1] + "c"
	f := newFakeServer(t)
	defer f.close()
	f.twoFactorProviders = []string{"3"}
	f.twoFactorData = map[string]any{"3": map[string]any{"Nfc": false}}
	f.twoFactorVerify = func(provider, token, remember string) bool {
		return provider == "3" && token == otp
	}
	a, tt := signInToTwoFactor(t, f, nil)
	before := f.formCount()
	clickLabel(t, tt, "Verification code")
	tt.Type(badOTP)
	if err := tt.Click("Verify"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool {
		return a.authErr.Peek() != "" && !a.loggingIn.Peek() && a.twoFactor.Peek() != nil
	})
	if !strings.Contains(a.authErr.Peek(), "did not accept that YubiKey code") {
		t.Fatalf("YubiKey rejection message = %q", a.authErr.Peek())
	}
	if f.formCount() != before+1 {
		t.Fatalf("YubiKey rejection should not refresh the challenge (%d new forms)", f.formCount()-before)
	}
	if a.session != nil {
		t.Fatal("rejected YubiKey sign-in opened a session")
	}
	// The same challenge accepts a corrected OTP.
	clickLabel(t, tt, "Verification code")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(otp)
	if err := tt.Click("Verify"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool { return a.screen.Peek() == screenVault })
	if a.session == nil || a.session.Locked() {
		t.Fatal("no session after the corrected YubiKey OTP")
	}
}

func TestTwoFactorStaleTrustedDeviceClearsAndChallenges(t *testing.T) {
	const deviceToken = "server-device-token"
	const otp = "123456"
	f := newFakeServer(t)
	defer f.close()
	f.twoFactorProviders = []string{"0"}
	f.twoFactorData = map[string]any{"0": nil}
	f.twoFactorVerify = func(provider, token, remember string) bool {
		return provider == "0" && token == otp
	}
	f.twoFactorRememberToken = deviceToken
	store := newPersistStore(t.TempDir())
	a, tt := signInToTwoFactor(t, f, func(a *app) { a.store = store })
	if err := tt.Click("Remember this device"); err != nil {
		t.Fatal(err)
	}
	clickLabel(t, tt, "Verification code")
	tt.Type(otp)
	if err := tt.Click("Verify"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool { return a.screen.Peek() == screenVault })
	a.signOut()
	tt.Frame()

	// The server no longer recognises the saved device token: the next
	// sign-in clears it and shows the challenge instead of failing or
	// silently continuing.
	f.mu.Lock()
	f.trustedDeviceToken = "different-device-token"
	f.mu.Unlock()
	a2 := newApp()
	a2.store = store
	a2.online = true
	tt2 := ui.NewTester(a2.view, 1080, 680)
	a2.remoteSignIn(fakeEmail, fakePassword, f.url())
	waitScreen(t, tt2, func() bool { return a2.twoFactor.Peek() != nil })
	if st, err := store.loadState(); err != nil {
		t.Fatal(err)
	} else if len(st.TrustedDevices) != 0 {
		t.Fatalf("stale trusted device not cleared: %+v", st.TrustedDevices)
	}
	if form := f.lastForm(); form.Get("twoFactorProvider") != "5" || form.Get("twoFactorToken") != deviceToken {
		t.Fatalf("stale trusted-device form = %v", form)
	}
	clickLabel(t, tt2, "Verification code")
	tt2.Type(otp)
	if err := tt2.Click("Verify"); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt2, func() bool { return a2.screen.Peek() == screenVault })
	if st, err := store.loadState(); err != nil {
		t.Fatal(err)
	} else if len(st.TrustedDevices) != 0 {
		t.Fatalf("unchecked sign-in persisted a trusted device: %+v", st.TrustedDevices)
	}
}
