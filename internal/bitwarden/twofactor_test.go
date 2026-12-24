package bitwarden

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"testing"

	"vanguard/internal/crypto"
)

// twoFactorServer is a minimal identity server with two-step verification
// enabled for one account: the password grant answers the 2FA challenge
// until a correct code is sent with the chosen provider.
type twoFactorServer struct {
	t            *testing.T
	srv          *httptest.Server
	providers    []string
	emailHint    string
	codes        map[string]string // provider -> accepted code
	passwordHash string
	tokenBody    string // token answer once the code is accepted
	emailSent    int
	mu           sync.Mutex
	lastForm     url.Values
}

func newTwoFactorServer(t *testing.T) *twoFactorServer {
	f := &twoFactorServer{t: t, providers: []string{"0", "1"}, codes: map[string]string{"0": "123456", "1": "654321"}}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"environment":{"api":"%s/api","identity":"%s/identity","notifications":"%s/notifications"}}`, f.srv.URL, f.srv.URL, f.srv.URL)
	})
	mux.HandleFunc("/identity/accounts/prelogin", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"kdf":0,"kdfIterations":1000,"kdfSettings":{"kdfType":0,"iterations":1000}}`)
	})
	mux.HandleFunc("/identity/connect/token", f.token)
	mux.HandleFunc("/api/two-factor/send-email-login", f.sendEmailLogin)
	f.srv = httptest.NewServer(mux)
	return f
}

func (f *twoFactorServer) close() { f.srv.Close() }

func (f *twoFactorServer) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastForm = r.PostForm

	if r.FormValue("password") != f.passwordHash {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"message":"Username or password is incorrect. Try again"}`)
		return
	}
	// No code yet: answer the two-factor challenge, as Vaultwarden does.
	if r.FormValue("twoFactorToken") == "" {
		providers, _ := json.Marshal(f.providers)
		models := map[string]any{}
		for _, p := range f.providers {
			models[p] = nil
		}
		if f.emailHint != "" {
			models["1"] = map[string]string{"Email": f.emailHint}
		}
		m, _ := json.Marshal(models)
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `{"error":"invalid_grant","error_description":"Two factor required.","TwoFactorProviders":%s,"TwoFactorProviders2":%s}`, providers, m)
		return
	}
	provider := r.FormValue("twoFactorProvider")
	if want, ok := f.codes[provider]; !ok || r.FormValue("twoFactorToken") != want {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"error":"invalid_grant","error_description":"Two factor required.","TwoFactorProviders":["0","1"]}`)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, f.tokenBody)
}

func (f *twoFactorServer) sendEmailLogin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Email              string `json:"email"`
		MasterPasswordHash string `json:"masterPasswordHash"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if body.Email == "" || body.MasterPasswordHash != f.passwordHash {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprint(w, `{"message":"Username or password is incorrect. Try again"}`)
		return
	}
	f.emailSent++
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, `{}`)
}

// seedTwoFactorAccount prepares the account's password hash and the token
// answer the code exchange returns (with a user key wrapped by the master
// password, so the session can unlock).
func seedTwoFactorAccount(t *testing.T, f *twoFactorServer, email, password string) {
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
	// A JWT-shaped access token whose payload names the account (the
	// client reads `sub` from it for encryptedFor).
	claims, _ := json.Marshal(map[string]string{"sub": "user-1"})
	access := "h." + base64.RawURLEncoding.EncodeToString(claims) + ".s"
	f.tokenBody = fmt.Sprintf(`{"access_token":%q,"expires_in":3600,"token_type":"Bearer","refresh_token":"r-1","Key":%q,"Kdf":0,"KdfIterations":1000}`, access, wrapped)
}

// The password grant that answers a two-factor challenge comes back as
// *TwoFactorChallenge (not a plain API error), carrying the provider list
// and the masked email hint.
func TestLoginAnswersTwoFactorChallenge(t *testing.T) {
	f := newTwoFactorServer(t)
	defer f.close()
	f.emailHint = "a***@example.com"
	seedTwoFactorAccount(t, f, "avery@example.com", "master-pw")

	_, err := OpenSession(context.Background(), f.srv.URL, "avery@example.com", "master-pw")
	ch, ok := IsTwoFactorChallenge(err)
	if !ok {
		t.Fatalf("err = %v, want a *TwoFactorChallenge", err)
	}
	if len(ch.Providers) != 2 || ch.Providers[0] != "0" || ch.Providers[1] != "1" {
		t.Fatalf("providers = %v", ch.Providers)
	}
	if ch.EmailHint != "a***@example.com" {
		t.Fatalf("email hint = %q", ch.EmailHint)
	}
	if _, ok := IsTwoFactorChallenge(&APIError{Status: 400, Code: "invalid_grant"}); ok {
		t.Fatal("a plain invalid_grant without providers read as a challenge")
	}
}

// Completing the sign-in sends twoFactorProvider/twoFactorToken/
// twoFactorRemember and, on acceptance, opens the unlocked session.
func TestOpenSessionWithTwoFactor(t *testing.T) {
	f := newTwoFactorServer(t)
	defer f.close()
	email, accountInput := "avery@example.com", "master-pw"
	seedTwoFactorAccount(t, f, email, accountInput)

	ctx := context.Background()
	sess, err := OpenSessionWithTwoFactor(ctx, f.srv.URL, email, accountInput, "dev-1", TransportOptions{}, TwoFactorCredentials{
		Provider: TwoFactorAuthenticator, Code: "123456", Remember: true,
	})
	if err != nil {
		t.Fatalf("OpenSessionWithTwoFactor: %v", err)
	}
	if sess.Locked() {
		t.Fatal("session is locked after two-factor sign-in")
	}
	if sess.UserID != "user-1" {
		t.Fatalf("user id = %q", sess.UserID)
	}
	f.mu.Lock()
	form := f.lastForm
	f.mu.Unlock()
	if form.Get("twoFactorProvider") != "0" || form.Get("twoFactorToken") != "123456" || form.Get("twoFactorRemember") != "1" {
		t.Fatalf("two-factor form fields = %v", form)
	}

	// A wrong code answers the challenge again.
	_, err = OpenSessionWithTwoFactor(ctx, f.srv.URL, email, accountInput, "dev-1", TransportOptions{}, TwoFactorCredentials{
		Provider: TwoFactorAuthenticator, Code: "000000",
	})
	if _, ok := IsTwoFactorChallenge(err); !ok {
		t.Fatalf("err = %v, want a *TwoFactorChallenge", err)
	}

	// An unsupported provider or an empty code is refused before any request.
	if _, err := OpenSessionWithTwoFactor(ctx, f.srv.URL, email, accountInput, "dev-1", TransportOptions{}, TwoFactorCredentials{Provider: "4", Code: "123456"}); err == nil {
		t.Fatal("unsupported provider accepted")
	}
	if _, err := OpenSessionWithTwoFactor(ctx, f.srv.URL, email, accountInput, "dev-1", TransportOptions{}, TwoFactorCredentials{Provider: "0", Code: "  "}); err == nil {
		t.Fatal("empty code accepted")
	}
}

// The email provider's code is requested from the server with the master
// password hash: wrong credentials are refused, right ones count one send.
func TestSendEmailTwoFactorCode(t *testing.T) {
	f := newTwoFactorServer(t)
	defer f.close()
	email, password := "avery@example.com", "master-pw"
	seedTwoFactorAccount(t, f, email, password)

	if err := SendEmailTwoFactorCode(context.Background(), f.srv.URL, email, password, "dev-1", TransportOptions{}); err != nil {
		t.Fatalf("SendEmailTwoFactorCode: %v", err)
	}
	f.mu.Lock()
	sent := f.emailSent
	f.mu.Unlock()
	if sent != 1 {
		t.Fatalf("email sent %d times, want 1", sent)
	}
	if err := SendEmailTwoFactorCode(context.Background(), f.srv.URL, email, "wrong-pw", "dev-1", TransportOptions{}); err == nil {
		t.Fatal("wrong password accepted")
	}
}

// ParseTwoFactorChallenge reads providers and the email hint out of the
// token endpoint's error body; SupportsTwoFactorProvider covers the three
// the app can complete.
func TestParseTwoFactorChallenge(t *testing.T) {
	ae := parseAPIError(400, []byte(`{"error":"invalid_grant","error_description":"Two factor required.","TwoFactorProviders":["0","1"],"TwoFactorProviders2":{"0":null,"1":{"Email":"a***@example.com"}}}`))
	ch := parseTwoFactorChallenge(ae)
	if ch == nil || len(ch.Providers) != 2 || ch.EmailHint != "a***@example.com" {
		t.Fatalf("challenge = %+v", ch)
	}
	if parseTwoFactorChallenge(&APIError{Status: 400, Code: "invalid_grant", Message: "bad password"}) != nil {
		t.Fatal("plain bad-password error read as a challenge")
	}
	for _, p := range []string{"0", "1", "2", "3", "7", "8"} {
		if !SupportsTwoFactorProvider(p) {
			t.Errorf("provider %s not supported", p)
		}
	}
	for _, p := range []string{"4", "5", "6", "unknown"} {
		if SupportsTwoFactorProvider(p) {
			t.Errorf("provider %s wrongly supported", p)
		}
	}
}
