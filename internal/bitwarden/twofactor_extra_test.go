package bitwarden

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"vanguard/internal/crypto"
)

// providerTwoFactorServer is a minimal identity server whose token
// endpoint asks for two-step verification with the configured providers and
// accepts the token verify approves.
type providerTwoFactorServer struct {
	t            *testing.T
	srv          *httptest.Server
	passwordHash string
	tokenBody    string
	providers    []string
	providerData map[string]any
	verify       func(provider, token string) bool
	mu           sync.Mutex
	forms        []url.Values
}

func newProviderTwoFactorServer(t *testing.T, providers []string, providerData map[string]any, verify func(provider, token string) bool) *providerTwoFactorServer {
	f := &providerTwoFactorServer{t: t, providers: providers, providerData: providerData, verify: verify}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"version":"2026.6.0","environment":{"api":"%s/api","identity":"%s/identity","notifications":"%s/notifications"}}`, f.srv.URL, f.srv.URL, f.srv.URL)
	})
	mux.HandleFunc("/identity/accounts/prelogin", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"kdf":0,"kdfIterations":1000,"kdfSettings":{"kdfType":0,"iterations":1000}}`)
	})
	mux.HandleFunc("/identity/connect/token", f.token)
	f.srv = httptest.NewServer(mux)
	return f
}

func (f *providerTwoFactorServer) close() { f.srv.Close() }

func (f *providerTwoFactorServer) challenge(w http.ResponseWriter) {
	providers, _ := json.Marshal(f.providers)
	models := map[string]any{}
	for _, p := range f.providers {
		models[p] = nil
	}
	maps.Copy(models, f.providerData)
	m, _ := json.Marshal(models)
	w.WriteHeader(http.StatusBadRequest)
	fmt.Fprintf(w, `{"error":"invalid_grant","error_description":"Two factor required.","TwoFactorProviders":%s,"TwoFactorProviders2":%s}`, providers, m)
}

func (f *providerTwoFactorServer) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forms = append(f.forms, r.PostForm)
	if r.FormValue("password") != f.passwordHash {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"message":"Username or password is incorrect. Try again"}`)
		return
	}
	token := r.FormValue("twoFactorToken")
	if token == "" {
		f.challenge(w)
		return
	}
	if f.verify == nil || !f.verify(r.FormValue("twoFactorProvider"), token) {
		f.challenge(w)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, f.tokenBody)
}

func seedProviderAccount(t *testing.T, f *providerTwoFactorServer, email, password, twoFactorToken string) {
	t.Helper()
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		t.Fatal(err)
	}
	f.passwordHash = crypto.MasterPasswordHash(mk, password)
	enc, mac := crypto.StretchMasterKey(mk)
	userKey, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := crypto.EncryptBytes(userKey, enc, mac)
	if err != nil {
		t.Fatal(err)
	}
	claims, _ := json.Marshal(map[string]string{"sub": "user-1"})
	access := "h." + base64.RawURLEncoding.EncodeToString(claims) + ".s"
	extra := ""
	if twoFactorToken != "" {
		extra = fmt.Sprintf(`,"TwoFactorToken":%q`, twoFactorToken)
	}
	f.tokenBody = fmt.Sprintf(`{"access_token":%q,"expires_in":3600,"token_type":"Bearer","refresh_token":"r-1","Key":%q,"Kdf":0,"KdfIterations":1000%s}`, access, wrapped, extra)
}

func (f *providerTwoFactorServer) lastForm() url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.forms) == 0 {
		return nil
	}
	return f.forms[len(f.forms)-1]
}

func (f *providerTwoFactorServer) formCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.forms)
}

func TestTwoFactorChallengeParsesProviders(t *testing.T) {
	ae := parseAPIError(400, []byte(`{
		"error":"invalid_grant",
		"TwoFactorProviders":["0",2,"3",7],
		"TwoFactorProviders2":{
			"0":null,
			"2":{"AuthUrl":"https://api-1234.duosecurity.com/oauth/v1/authorize?client_id=x&request=req"},
			"3":{"Nfc":true},
			"7":{"challenge":"Y2hhbGxlbmdl","timeout":45000,"rpId":"vault.example.com","allowCredentials":[{"id":"aWQ","type":"public-key"}]}
		}
	}`))
	ch := parseTwoFactorChallenge(ae)
	if ch == nil {
		t.Fatal("challenge not parsed")
	}
	if got := strings.Join(ch.Providers, ","); got != "0,2,3,7" {
		t.Fatalf("providers = %q", got)
	}
	if ch.Duo.AuthURL == "" || ch.Duo.Legacy() {
		t.Fatalf("duo = %+v, want current AuthUrl", ch.Duo)
	}
	if !ch.YubiKey.NFC {
		t.Fatal("YubiKey NFC hint missing")
	}
	if ch.WebAuthn == nil || ch.WebAuthn.Timeout != 45*time.Second {
		t.Fatalf("webauthn = %+v, want 45s timeout", ch.WebAuthn)
	}
	if err := ValidateWebAuthnOptions(ch.WebAuthn.Options); err != nil {
		t.Fatalf("challenge options rejected: %v", err)
	}

	legacy := parseTwoFactorChallenge(parseAPIError(400, []byte(`{
		"error":"invalid_grant",
		"TwoFactorProviders":[2],
		"TwoFactorProviders2":{"2":{"Host":"api-12345.duosecurity.com","Signature":"TX|abc|def:APP|ghi|jkl"}}
	}`)))
	if legacy == nil || !legacy.Duo.Legacy() || legacy.Duo.Host != "api-12345.duosecurity.com" {
		t.Fatalf("legacy duo = %+v", legacy)
	}

	// Older Vaultwarden sends numeric provider ids and may send only Providers2.
	onlyData := parseTwoFactorChallenge(parseAPIError(400, []byte(`{
		"error":"invalid_grant",
		"TwoFactorProviders2":{"7":{"challenge":"Y2g","timeout":1000,"allowCredentials":[]}}
	}`)))
	if onlyData == nil || len(onlyData.Providers) != 1 || onlyData.Providers[0] != "7" {
		t.Fatalf("providers2-only challenge = %+v", onlyData)
	}
	if onlyData.WebAuthn == nil || onlyData.WebAuthn.Timeout != time.Second {
		t.Fatalf("providers2-only webauthn = %+v", onlyData.WebAuthn)
	}

	empty := parseTwoFactorChallenge(parseAPIError(400, []byte(`{"error":"invalid_grant","TwoFactorProviders":["0"],"TwoFactorProviders2":{"0":null,"7":null}}`)))
	if empty == nil || empty.WebAuthn != nil {
		t.Fatalf("null webauthn data = %+v", empty)
	}
}

func TestOpenSessionWithTwoFactorProviders(t *testing.T) {
	ctx := context.Background()
	const otp = "ccccccbcgujhingjrdejhgfnuetrgigvejhhgbkugded"

	t.Run("yubikey normalizes and submits OTP", func(t *testing.T) {
		f := newProviderTwoFactorServer(t, []string{"3"}, map[string]any{"3": map[string]any{"Nfc": true}}, func(provider, token string) bool {
			return provider == TwoFactorYubiKey && token == otp
		})
		defer f.close()
		seedProviderAccount(t, f, "avery@example.com", "master-pw", "")
		sess, err := OpenSessionWithTwoFactor(ctx, f.srv.URL, "avery@example.com", "master-pw", "dev-1", TransportOptions{}, TwoFactorCredentials{
			Provider: TwoFactorYubiKey,
			Code:     "  " + strings.ToUpper(otp) + "\n",
			Remember: true,
		})
		if err != nil {
			t.Fatalf("YubiKey sign-in: %v", err)
		}
		if sess.Locked() {
			t.Fatal("session is locked")
		}
		if form := f.lastForm(); form.Get("twoFactorProvider") != "3" || form.Get("twoFactorToken") != otp || form.Get("twoFactorRemember") != "1" {
			t.Fatalf("form = %v", form)
		}

		// Invalid shape is refused locally before any request.
		before := f.formCount()
		_, err = OpenSessionWithTwoFactor(ctx, f.srv.URL, "avery@example.com", "master-pw", "dev-1", TransportOptions{}, TwoFactorCredentials{Provider: TwoFactorYubiKey, Code: "123456"})
		if err == nil || !strings.Contains(err.Error(), "YubiKey") {
			t.Fatalf("invalid OTP error = %v", err)
		}
		if f.formCount() != before {
			t.Fatal("invalid OTP reached the server")
		}
	})

	t.Run("duo submits code|state", func(t *testing.T) {
		f := newProviderTwoFactorServer(t, []string{"2"}, map[string]any{"2": map[string]any{"AuthUrl": "https://api-1234.duosecurity.com/oauth/v1/authorize?client_id=x&request=y"}}, func(provider, token string) bool {
			return provider == TwoFactorDuo && token == "duo-code|duo-state"
		})
		defer f.close()
		seedProviderAccount(t, f, "avery@example.com", "master-pw", "")
		if _, err := OpenSessionWithTwoFactor(ctx, f.srv.URL, "avery@example.com", "master-pw", "dev-1", TransportOptions{}, TwoFactorCredentials{
			Provider: TwoFactorDuo, Code: "duo-code|duo-state",
		}); err != nil {
			t.Fatalf("Duo sign-in: %v", err)
		}
		form := f.lastForm()
		if form.Get("twoFactorProvider") != "2" || form.Get("twoFactorToken") != "duo-code|duo-state" || form.Get("twoFactorRemember") != "0" {
			t.Fatalf("duo form = %v", form)
		}
	})

	t.Run("webauthn submits assertion", func(t *testing.T) {
		assertion := `{"id":"cred","rawId":"Y3JlZA","type":"public-key","response":{"authenticatorData":"YXV0aA","clientDataJson":"Y2xpZW50","signature":"c2ln"}}`
		f := newProviderTwoFactorServer(t, []string{"7"}, map[string]any{"7": map[string]any{"challenge": "Y2g", "allowCredentials": []any{}}}, func(provider, token string) bool {
			return provider == TwoFactorWebAuthn && token == assertion
		})
		defer f.close()
		seedProviderAccount(t, f, "avery@example.com", "master-pw", "")
		if _, err := OpenSessionWithTwoFactor(ctx, f.srv.URL, "avery@example.com", "master-pw", "dev-1", TransportOptions{}, TwoFactorCredentials{
			Provider: TwoFactorWebAuthn, Code: assertion,
		}); err != nil {
			t.Fatalf("WebAuthn sign-in: %v", err)
		}
		if got := f.lastForm().Get("twoFactorToken"); got != assertion {
			t.Fatalf("webauthn token = %q", got)
		}
	})
}

func TestDeviceTrustSkipsChallenge(t *testing.T) {
	const rememberedValue = "trusted-device-1"
	ctx := context.Background()
	email, accountInput := "avery@example.com", "master-pw"
	f := newProviderTwoFactorServer(t, []string{"0"}, map[string]any{"0": nil}, func(provider, token string) bool {
		return provider == "5" && token == rememberedValue
	})
	defer f.close()
	seedProviderAccount(t, f, email, accountInput, rememberedValue)

	respBody := f.tokenBody
	// The first attempt has no trust token, so it gets a challenge.
	if _, err := OpenSessionWithTransportAndDeviceTrust(ctx, f.srv.URL, email, accountInput, "dev-1", TransportOptions{}, DeviceTrust{}); err == nil {
		t.Fatal("expected a two-factor challenge without a trusted device")
	}
	// Build the seal without running the token endpoint again; the fake
	// server only accepts the remembered provider below.
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, err := crypto.DeriveMasterKey(accountInput, email, kdf)
	if err != nil {
		t.Fatal(err)
	}
	api := NewClientWith(f.srv.URL, "dev-1", Endpoints{})
	api.initEndpoints(ctx)
	var firstTok tokenResponse
	if err := json.Unmarshal([]byte(respBody), &firstTok); err != nil {
		t.Fatal(err)
	}
	wrappedFrom := firstTok.Key
	sess := &Session{API: api, Email: email, KDF: kdf, EncryptedUserKey: wrappedFrom, TwoFactorToken: rememberedValue}
	enc, mac := crypto.StretchMasterKey(mk)
	userKey, err := crypto.DecryptBytes(wrappedFrom, enc, mac)
	if err != nil {
		t.Fatal(err)
	}
	sess.masterKey, sess.stretchEnc, sess.stretchMac = mk, enc, mac
	sess.userKey, sess.encKey, sess.macKey = userKey, userKey[:32], userKey[32:]
	sealed, err := sess.SealTwoFactorToken()
	if err != nil {
		t.Fatalf("SealTwoFactorToken: %v", err)
	}
	if sealed == "" || strings.Contains(sealed, rememberedValue) {
		t.Fatalf("sealed token leaked or empty: %q", sealed)
	}

	before := f.formCount()
	sess2, err := OpenSessionWithTransportAndDeviceTrust(ctx, f.srv.URL, email, accountInput, "dev-1", TransportOptions{}, DeviceTrust{
		EncryptedToken:   sealed,
		EncryptedUserKey: wrappedFrom,
	})
	if err != nil {
		t.Fatalf("trusted-device sign-in: %v", err)
	}
	if sess2.Locked() || sess2.TwoFactorToken != rememberedValue {
		t.Fatalf("session = locked %v token %q", sess2.Locked(), sess2.TwoFactorToken)
	}
	if f.formCount() != before+1 {
		t.Fatalf("trusted-device sign-in made %d requests, want 1", f.formCount()-before)
	}
	form := f.lastForm()
	if form.Get("twoFactorProvider") != "5" || form.Get("twoFactorToken") != rememberedValue || form.Get("twoFactorRemember") != "0" {
		t.Fatalf("trusted-device form = %v", form)
	}

	// A stale token gets the normal challenge and creates no session.
	stale := &Session{API: api, Email: email, KDF: kdf, EncryptedUserKey: wrappedFrom, TwoFactorToken: "stale-token"}
	stale.masterKey, stale.stretchEnc, stale.stretchMac = mk, enc, mac
	stale.userKey, stale.encKey, stale.macKey = userKey, userKey[:32], userKey[32:]
	staleSealed, err := stale.SealTwoFactorToken()
	if err != nil {
		t.Fatal(err)
	}
	_, err = OpenSessionWithTransportAndDeviceTrust(ctx, f.srv.URL, email, accountInput, "dev-1", TransportOptions{}, DeviceTrust{
		EncryptedToken:   staleSealed,
		EncryptedUserKey: wrappedFrom,
	})
	ch, ok := IsTwoFactorChallenge(err)
	if !ok || ch == nil {
		t.Fatalf("stale trust error = %v, want challenge", err)
	}
	// A token that cannot be unsealed falls back to a normal login and
	// creates no session of its own.
	before = f.formCount()
	_, err = OpenSessionWithTransportAndDeviceTrust(ctx, f.srv.URL, email, accountInput, "dev-1", TransportOptions{}, DeviceTrust{
		EncryptedToken:   sealed,
		EncryptedUserKey: "not-a-wrapped-key",
	})
	if _, ok := IsTwoFactorChallenge(err); !ok {
		t.Fatalf("bad wrapped user key error = %v, want challenge", err)
	}
	if f.formCount() != before+1 {
		t.Fatalf("fallback login made %d requests, want 1", f.formCount()-before)
	}
}

func TestDuoValidationAndCallbacks(t *testing.T) {
	const authURL = "https://api-1234abc.duosecurity.com/oauth/v1/authorize?response_type=code&client_id=di&request=jwt"
	if got, err := ValidateDuoAuthURL(authURL); err != nil || got != authURL {
		t.Fatalf("valid AuthUrl rejected: %q, %v", got, err)
	}
	for _, bad := range []string{
		"http://api-1234.duosecurity.com/oauth/v1/authorize?x=1",
		"https://user:pass@api-1234.duosecurity.com/oauth/v1/authorize?x=1",
		"https://api-1234.duosecurity.com:444/oauth/v1/authorize?x=1",
		"https://evil.example.com/oauth/v1/authorize?x=1",
		"https://api-1234.duosecurity.com.evil.com/oauth/v1/authorize?x=1",
		"https://api-1234.duosecurity.com/frame/web/v1/auth?x=1",
		"https://api-1234.duosecurity.com/oauth/v1/authorize?client_id=x",
		"https://api-1234.duosecurity.com/oauth/v1/authorize?request=y",
		"https://api-1234.duosecurity.com/oauth/v1/authorize",
		"",
	} {
		if _, err := ValidateDuoAuthURL(bad); err == nil {
			t.Errorf("untrusted AuthUrl accepted: %q", bad)
		}
	}

	host, duoSig, appSig, err := ValidateDuoLegacyChallenge("API-1234.duosecurity.com", "TX|abc|def:APP|ghi|jkl")
	if err != nil || host != "api-1234.duosecurity.com" || duoSig != "TX|abc|def" || appSig != "APP|ghi|jkl" {
		t.Fatalf("legacy challenge = %q %q %q %v", host, duoSig, appSig, err)
	}
	for _, bad := range [][2]string{
		{"evil.example.com", "TX|a:B|b"},
		{"api-1.duosecurity.com", ""},
		{"api-1.duosecurity.com", "bad\x01sig"},
	} {
		if _, _, _, err := ValidateDuoLegacyChallenge(bad[0], bad[1]); err == nil {
			t.Errorf("bad legacy challenge accepted: %v", bad)
		}
	}

	u, err := url.Parse("bitwarden://duo-callback?code=duo-code&state=duo-state")
	if err != nil {
		t.Fatal(err)
	}
	code, state, err := ParseDuoCallbackURL(u)
	if err != nil || code != "duo-code" || state != "duo-state" {
		t.Fatalf("callback = %q %q %v", code, state, err)
	}
	connector, _ := url.Parse("https://vault.example.com/duo-redirect-connector.html?client=desktop&code=c1&state=s1")
	if code, state, err := ParseDuoCallbackURL(connector); err != nil || code != "c1" || state != "s1" {
		t.Fatalf("connector callback = %q %q %v", code, state, err)
	}
	for _, bad := range []string{
		"bitwarden://duo-callback?code=only",
		"bitwarden://duo-callback?code=a|b&state=s",
		"bitwarden://duo-callback?code=a&state=s|t",
		"bitwarden://duo-callback?code=%00&state=s",
	} {
		u, _ := url.Parse(bad)
		if _, _, err := ParseDuoCallbackURL(u); err == nil {
			t.Errorf("bad callback accepted: %q", bad)
		}
	}
	for input, want := range map[string]string{
		"bitwarden://duo-callback?code=c&state=s":                              "c|s",
		"https://vault.example.com/duo-redirect-connector.html?code=c&state=s": "c|s",
		"c|s": "c|s",
	} {
		if got, err := ParseDuoCallbackInput(input); err != nil || got != want {
			t.Errorf("ParseDuoCallbackInput(%q) = %q, %v; want %q", input, got, err, want)
		}
	}
	if _, err := ParseDuoCallbackInput("not a callback"); err == nil {
		t.Fatal("garbage callback accepted")
	}
}

func TestWebAuthnHelpers(t *testing.T) {
	options := json.RawMessage(`{"challenge":"Y2hhbGxlbmdl","timeout":30000,"rpId":"vault.example.com","allowCredentials":[{"id":"aWQ","type":"public-key"}],"userVerification":"discouraged"}`)
	if err := ValidateWebAuthnOptions(options); err != nil {
		t.Fatalf("valid options rejected: %v", err)
	}
	for _, bad := range []string{``, `null`, `[]`, `{}`, `{"challenge":"x"}`, `{"allowCredentials":[]}`, `{"challenge":"x","allowCredentials":"no"}`} {
		if err := ValidateWebAuthnOptions(json.RawMessage(bad)); err == nil {
			t.Errorf("bad options accepted: %q", bad)
		}
	}

	ugly, err := BuildWebAuthnConnectorURL("https://vault.example.com/vault", options, WebAuthnConnectorText{Header: "Verify", Button: "Use key", Return: "Back"})
	if err != nil {
		t.Fatalf("connector URL: %v", err)
	}
	u, err := url.Parse(ugly)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "vault.example.com" || u.Path != "/vault/webauthn-connector.html" {
		t.Fatalf("connector url = %s", ugly)
	}
	if u.Query().Get("v") != "2" || u.Query().Get("parent") == "" {
		t.Fatalf("connector query = %v", u.Query())
	}
	raw, err := base64.StdEncoding.DecodeString(u.Query().Get("data"))
	if err != nil {
		t.Fatalf("connector data not base64: %v", err)
	}
	var payload struct {
		Data          json.RawMessage `json:"data"`
		HeaderText    string          `json:"headerText"`
		BtnText       string          `json:"btnText"`
		BtnReturnText string          `json:"btnReturnText"`
		Mobile        bool            `json:"mobile"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("connector payload: %v (%s)", err, raw)
	}
	if !payload.Mobile || payload.BtnText != "Use key" || string(payload.Data) != string(options) {
		t.Fatalf("connector payload = %+v", payload)
	}
	for _, base := range []string{"", "vault.example.com", "ftp://vault.example.com", "https://user:pass@vault.example.com"} {
		if _, err := BuildWebAuthnConnectorURL(base, options, WebAuthnConnectorText{}); err == nil {
			t.Errorf("bad vault base accepted: %q", base)
		}
	}

	good := `{"id":"cred","rawId":"Y3JlZA","type":"public-key","response":{"authenticatorData":"YXV0aA","clientDataJSON":"Y2xpZW50","signature":"c2ln"}}`
	normalized, err := ValidateWebAuthnAssertion(good)
	if err != nil {
		t.Fatalf("valid assertion rejected: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(normalized), &out); err != nil {
		t.Fatal(err)
	}
	if out["type"] != "public-key" || out["extensions"] == nil {
		t.Fatalf("normalized assertion = %s", normalized)
	}
	resp := out["response"].(map[string]any)
	if resp["clientDataJson"] != "Y2xpZW50" {
		t.Fatalf("normalized response = %v", resp)
	}
	for _, bad := range []string{
		``,
		`not json`,
		`{"id":"c","rawId":"r","type":"password","response":{}}`,
		`{"id":"c","rawId":"r","type":"public-key","response":{"authenticatorData":"a","clientDataJson":"c","signature":""}}`,
		`{"id":"c","rawId":"r","type":"public-key","response":{"authenticatorData":"a","signature":"s"}}`,
	} {
		if _, err := ValidateWebAuthnAssertion(bad); err == nil {
			t.Errorf("bad assertion accepted: %q", bad)
		}
	}

	// Pasted callbacks accept the deep link, a query string, or raw JSON.
	for _, input := range []string{
		"bitwarden://webauthn-callback?data=" + url.QueryEscape(good),
		"vanguard://webauthn-callback?data=" + url.QueryEscape(good),
		"?data=" + url.QueryEscape(good),
		good,
	} {
		token, browserErr, err := ParseWebAuthnCallbackInput(input)
		if err != nil || browserErr != "" {
			t.Errorf("ParseWebAuthnCallbackInput(%q) = %q, %q, %v", input, token, browserErr, err)
			continue
		}
		if !strings.Contains(token, `"clientDataJson":"Y2xpZW50"`) {
			t.Errorf("normalized paste = %q", token)
		}
	}
	data, browserErr, err := ParseWebAuthnCallbackInput("bitwarden://webauthn-callback?error=NotAllowedError")
	if err != nil || data != "" || !strings.Contains(browserErr, "NotAllowed") {
		t.Fatalf("error callback = %q, %q, %v", data, browserErr, err)
	}
	for _, bad := range []string{"", "not a callback", "bitwarden://webauthn-callback", "ftp://webauthn-callback?data=x", "bitwarden://webauthn-callback?data=not-json"} {
		if _, _, err := ParseWebAuthnCallbackInput(bad); err == nil {
			t.Errorf("bad WebAuthn callback accepted: %q", bad)
		}
	}
}
