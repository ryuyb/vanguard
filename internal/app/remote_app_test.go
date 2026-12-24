package app

import (
	"context"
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
	"vanguard/internal/bitwarden"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"

	"vanguard/internal/crypto"
)

// fakeServer is a minimal Vaultwarden: enough of the API and the hub to
// drive the app through a log-in, a sync and every write. It holds
// encrypted wire objects, so it stands where a real server would.
type fakeServer struct {
	t   *testing.T
	srv *httptest.Server

	mu      sync.Mutex
	userID  string
	email   string
	hash    string
	key     string // wrapped user key
	privKey string
	access  string
	refresh string
	kdfIter int
	folders []bitwarden.WireFolder
	ciphers []bitwarden.WireCipher

	// twoFactorCode, when set, makes the token endpoint ask for two-step
	// verification: the password grant answers the challenge, and a retry
	// with twoFactorToken equal to it succeeds. emailSent counts the
	// requests to the send-email-login endpoint.
	twoFactorCode string
	emailSent     int
	// twoFactorProviders, when set, challenges with these providers and
	// data and approves through twoFactorVerify. A "5" request matching
	// trustedDeviceToken is accepted before the challenge; a successful
	// remember=1 request returns twoFactorRememberToken as TwoFactorToken.
	twoFactorProviders     []string
	twoFactorData          map[string]any
	twoFactorVerify        func(provider, token, remember string) bool
	twoFactorRememberToken string
	trustedDeviceToken     string
	lastTokenForm          url.Values
	tokenForms             []url.Values

	// enforceRevision, when set, makes cipher updates refuse a body whose
	// lastKnownRevisionDate is older than the stored cipher, as Vaultwarden
	// does for a stale edit.
	enforceRevision bool

	// requests logged the auth header of each /api call.
	requests []string
}

const (
	fakeEmail    = "fake@example.com"
	fakePassword = "Vanguard-e2e-pass-2026!"
)

func newFakeServer(t *testing.T) *fakeServer {
	f := &fakeServer{t: t, userID: "user-1", email: fakeEmail, kdfIter: bitwarden.MinimumPBKDF2, access: "access-1", refresh: "refresh-1"}
	// The key the client's master password derives is computed when it
	// registers; the fake server is seeded by the test through setKeys.
	mux := http.NewServeMux()
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"environment":{"api":"%s/api","identity":"%s/identity","notifications":"%s/notifications"}}`, f.url(), f.url(), f.url())
	})
	mux.HandleFunc("/identity/accounts/prelogin", f.prelogin)
	mux.HandleFunc("/identity/connect/token", f.token)
	mux.HandleFunc("/identity/accounts/register/send-verification-email", f.registerToken)
	mux.HandleFunc("/identity/accounts/register/finish", f.registerFinish)
	mux.HandleFunc("/api/two-factor/send-email-login", f.sendEmailLogin)
	mux.HandleFunc("/api/sync", f.handle(f.sync))
	mux.HandleFunc("/api/ciphers", f.handle(f.ciphersHandler))
	mux.HandleFunc("/api/ciphers/", f.handle(f.cipherByID))
	mux.HandleFunc("/api/folders", f.handle(f.foldersHandler))
	mux.HandleFunc("/api/folders/", f.handle(f.folderByID))
	mux.HandleFunc("/api/accounts/profile", f.handle(f.profile))
	f.srv = httptest.NewServer(mux)
	return f
}

func (f *fakeServer) url() string { return f.srv.URL }
func (f *fakeServer) close()      { f.srv.Close() }

func (f *fakeServer) lastForm() url.Values {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastTokenForm
}

func (f *fakeServer) formCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.tokenForms)
}

// auth checks the bearer token and records it.
func (f *fakeServer) auth(w http.ResponseWriter, r *http.Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Header.Get("Authorization"))
	if r.Header.Get("Authorization") != "Bearer "+f.access {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"message":"Invalid token"}`))
		return false
	}
	return true
}

// handle wraps a handler with auth.
func (f *fakeServer) handle(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !f.auth(w, r) {
			return
		}
		next(w, r)
	}
}

func (f *fakeServer) prelogin(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	iter := f.kdfIter
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"kdf":0,"kdfIterations":%d,"kdfMemory":null,"kdfParallelism":null,"kdfSettings":{"kdfType":0,"iterations":%d},"salt":null}`, iter, iter)
}

func (f *fakeServer) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastTokenForm = r.PostForm
	f.tokenForms = append(f.tokenForms, r.PostForm)
	if r.FormValue("grant_type") == "refresh_token" {
		if r.FormValue("refresh_token") != f.refresh {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		f.access = "access-2"
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"access_token":%q,"expires_in":3600,"token_type":"Bearer","refresh_token":%q}`, f.access, f.refresh)
		return
	}
	if r.FormValue("password") != f.hash {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"message":"Username or password is incorrect. Try again","errorModel":{"object":"error"}}`))
		return
	}
	// With two-step verification on: the password grant answers the
	// challenge, and the retry must carry the code for provider "0".
	if len(f.twoFactorProviders) > 0 {
		provider := r.FormValue("twoFactorProvider")
		token := r.FormValue("twoFactorToken")
		remember := r.FormValue("twoFactorRemember")
		switch {
		case provider == "5" && f.trustedDeviceToken != "" && token == f.trustedDeviceToken:
			// Trusted device accepted without a challenge.
		case token == "":
			f.writeChallengeLocked(w)
			return
		case f.twoFactorVerify != nil && f.twoFactorVerify(provider, token, remember):
			// accepted
		default:
			f.writeChallengeLocked(w)
			return
		}
	} else if f.twoFactorCode != "" {
		if r.FormValue("twoFactorToken") == "" {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant","error_description":"Two factor required.","TwoFactorProviders":["0"],"TwoFactorProviders2":{"0":null}}`))
			return
		}
		if r.FormValue("twoFactorProvider") != "0" || r.FormValue("twoFactorToken") != f.twoFactorCode {
			w.WriteHeader(http.StatusBadRequest)
			w.Write([]byte(`{"error":"invalid_grant","error_description":"Two factor required.","TwoFactorProviders":["0"]}`))
			return
		}
	}
	rememberSuffix := ""
	if f.twoFactorRememberToken != "" && r.FormValue("twoFactorRemember") == "1" {
		rememberSuffix = fmt.Sprintf(`,"TwoFactorToken":%q`, f.twoFactorRememberToken)
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprintf(w, `{"access_token":%q,"expires_in":3600,"token_type":"Bearer","refresh_token":%q,"Key":%q,"PrivateKey":%q,"Kdf":0,"KdfIterations":%d%s,"UserDecryptionOptions":{"hasMasterPassword":true,"masterPasswordUnlock":{"kdf":{"kdfType":0,"iterations":%d},"masterKeyEncryptedUserKey":%q,"masterKeyWrappedUserKey":%q,"salt":%q}}}`,
		f.access, f.refresh, f.key, f.privKey, f.kdfIter, rememberSuffix, f.kdfIter, f.key, f.key, f.email)
}

// writeChallengeLocked writes the two-step challenge the fake server was
// configured for; the caller holds f.mu.
func (f *fakeServer) writeChallengeLocked(w http.ResponseWriter) {
	providers, _ := json.Marshal(f.twoFactorProviders)
	models := map[string]any{}
	for _, p := range f.twoFactorProviders {
		models[p] = nil
	}
	maps.Copy(models, f.twoFactorData)
	m, _ := json.Marshal(models)
	w.WriteHeader(http.StatusBadRequest)
	fmt.Fprintf(w, `{"error":"invalid_grant","error_description":"Two factor required.","TwoFactorProviders":%s,"TwoFactorProviders2":%s}`, providers, m)
}

func (f *fakeServer) sendEmailLogin(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.emailSent++
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{}`))
}

func (f *fakeServer) registerToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`"reg-token"`))
}

func (f *fakeServer) registerFinish(w http.ResponseWriter, r *http.Request) {
	var body bitwarden.RegisterRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	f.mu.Lock()
	f.key, f.hash, f.privKey = body.Key, body.MasterPasswordHash, body.Keys.EncryptedPrivateKey
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"object":"registerFinish"}`))
}

func (f *fakeServer) sync(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	payload := map[string]any{
		"profile": map[string]any{"id": f.userID, "email": f.email, "name": "Fake User", "key": f.key, "privateKey": f.privKey},
		"folders": f.folders,
		"ciphers": f.ciphers,
		"object":  "sync",
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(payload)
}

func (f *fakeServer) ciphersHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		f.sync(w, r)
		return
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	// Vaultwarden 2026.6 needs encryptedFor.
	if body["encryptedFor"] != f.userID {
		w.WriteHeader(http.StatusUnprocessableEntity)
		return
	}
	wc := wireFromBody(body)
	wc.ID = crypto.RandomID()
	f.mu.Lock()
	f.ciphers = append(f.ciphers, wc)
	f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(wc)
}

func (f *fakeServer) cipherByID(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/api/ciphers/")
	parts := strings.Split(rest, "/")
	id := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	idx := -1
	for i, c := range f.ciphers {
		if c.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	switch {
	case r.Method == http.MethodPut && action == "":
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if f.enforceRevision {
			known, _ := body["lastKnownRevisionDate"].(string)
			if known == "" || known != f.ciphers[idx].RevisionDate {
				w.WriteHeader(http.StatusBadRequest)
				w.Write([]byte(`{"message":"The client copy of this cipher is out of date. Resync the client and try again."}`))
				return
			}
		}
		wc := wireFromBody(body)
		wc.ID = id
		wc.CreationDate = f.ciphers[idx].CreationDate
		wc.RevisionDate = bitwarden.FormatWireTime(time.Now())
		f.ciphers[idx] = wc
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(wc)
	case r.Method == http.MethodPut && action == "partial":
		var body struct {
			FolderID *string `json:"folderId"`
			Favorite bool    `json:"favorite"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		c := f.ciphers[idx]
		if body.FolderID != nil && *body.FolderID != "" {
			c.FolderID = body.FolderID
		} else {
			c.FolderID = nil
		}
		c.Favorite = body.Favorite
		f.ciphers[idx] = c
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(c)
	case r.Method == http.MethodPut && action == "delete":
		t := bitwarden.FormatWireTime(time.Now())
		f.ciphers[idx].DeletedDate = &t
		w.WriteHeader(http.StatusOK)
	case r.Method == http.MethodPut && action == "restore":
		c := f.ciphers[idx]
		c.DeletedDate = nil
		f.ciphers[idx] = c
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(c)
	case r.Method == http.MethodDelete:
		f.ciphers = append(f.ciphers[:idx], f.ciphers[idx+1:]...)
		w.WriteHeader(http.StatusOK)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *fakeServer) foldersHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var body struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		wf := bitwarden.WireFolder{ID: crypto.RandomID(), Name: body.Name, RevisionDate: bitwarden.FormatWireTime(time.Now()), Object: "folder"}
		f.mu.Lock()
		f.folders = append(f.folders, wf)
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(wf)
		return
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
}

func (f *fakeServer) folderByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/folders/")
	f.mu.Lock()
	defer f.mu.Unlock()
	idx := -1
	for i, fo := range f.folders {
		if fo.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	switch r.Method {
	case http.MethodPut:
		var body struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		f.folders[idx].Name = body.Name
		f.folders[idx].RevisionDate = bitwarden.FormatWireTime(time.Now())
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(f.folders[idx])
	case http.MethodDelete:
		f.folders = append(f.folders[:idx], f.folders[idx+1:]...)
		for i := range f.ciphers {
			if f.ciphers[i].FolderID != nil && *f.ciphers[i].FolderID == id {
				f.ciphers[i].FolderID = nil
			}
		}
		w.WriteHeader(http.StatusOK)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (f *fakeServer) profile(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"object":"profile"}`))
}

// wireFromBody turns a cipher request body back into the wire shape: the
// fake server stores what it was sent, as Vaultwarden does.
func wireFromBody(body map[string]any) bitwarden.WireCipher {
	raw, _ := json.Marshal(body)
	var wc bitwarden.WireCipher
	// The request has the same keys as the response except for the dates.
	var req struct {
		Type           int                           `json:"type"`
		Name           string                        `json:"name"`
		Notes          *string                       `json:"notes"`
		FolderID       *string                       `json:"folderId"`
		Favorite       bool                          `json:"favorite"`
		Reprompt       int                           `json:"reprompt"`
		Fields         []bitwarden.WireField         `json:"fields"`
		Login          *bitwarden.WireLogin          `json:"login"`
		Card           *bitwarden.WireCard           `json:"card"`
		Identity       *bitwarden.WireIdentity       `json:"identity"`
		SSHKey         *bitwarden.WireSSHKey         `json:"sshKey"`
		BankAccount    *bitwarden.WireBankAccount    `json:"bankAccount"`
		DriversLicense *bitwarden.WireDriversLicense `json:"driversLicense"`
		Passport       *bitwarden.WirePassport       `json:"passport"`
	}
	_ = json.Unmarshal(raw, &req)
	wc.Type, wc.Name, wc.Notes, wc.FolderID = req.Type, req.Name, req.Notes, req.FolderID
	wc.Favorite, wc.Reprompt, wc.Fields = req.Favorite, req.Reprompt, req.Fields
	wc.Login, wc.Card, wc.Identity, wc.SSHKey = req.Login, req.Card, req.Identity, req.SSHKey
	wc.BankAccount, wc.DriversLicense, wc.Passport = req.BankAccount, req.DriversLicense, req.Passport
	now := bitwarden.FormatWireTime(time.Now())
	wc.CreationDate, wc.RevisionDate = now, now
	return wc
}

// A logged-in app on the fake server: the UI form does the log-in, and the
// vault view shows the server's ciphers decrypted.
func TestRemoteAppLoginAndCRUD(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()

	// Seed the account's keys by deriving them from the same password the
	// fake server's token endpoint expects.
	a := newApp()
	a.online = true
	ctx := context.Background()
	// First, register on the fake server so its key/hash are set.
	sess, err := bitwarden.RegisterAccount(ctx, f.url(), "Fake User", fakeEmail, fakePassword, "")
	if err != nil {
		t.Fatalf("registerAccount: %v", err)
	}
	_ = sess
	// Open the app logged in on the same account, with a session that
	// talks to the fake server.
	a.session = bitwarden.NewSession(bitwarden.NewClient(f.url()), fakeEmail,
		crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: bitwarden.MinimumPBKDF2},
		f.key, f.access, f.refresh, f.userID)
	if err := a.session.UnlockWith(fakePassword); err != nil {
		t.Fatalf("unlock: %v", err)
	}
	a.account = account{Name: "Fake User", Email: fakeEmail, Server: f.url()}
	a.user = user{Name: "Fake User", Email: fakeEmail}
	a.screen.Set(screenVault)
	a.setCtx(nil)
	// Sync once: the fake server starts empty, so the seeded vault is
	// replaced by its answer.
	a.applySyncedVault(vault.Vault{})
	tt := ui.NewTester(a.view, 1080, 680)
	// New item goes to the server and lands in the vault.
	if err := tt.Click("New item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("Remote Login")
	clickLabel(t, tt, "Username")
	tt.Type("me@x.com")
	clickLabel(t, tt, "Password")
	tt.Type("secret")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return len(a.vault.Peek().Ciphers) == 1 })
	tt.Frame()
	c := a.vault.Peek().Ciphers[0]
	if c.Name != "Remote Login" || c.Login.Username != "me@x.com" || c.Login.Password != "secret" {
		t.Fatalf("stored cipher = %+v login=%+v", c, c.Login)
	}
	if c.ID == "" || c.ID == "1" {
		t.Errorf("cipher id = %q, want the server's UUID", c.ID)
	}
	if !tt.HasText("Remote Login") {
		t.Errorf("the item does not show: %q", tt.Texts())
	}

	// Favorite goes through the partial endpoint.
	a.toggleFavorite(c)
	waitFor(t, tt, func() bool { return a.vault.Peek().ByID(c.ID).Favorite })
	tt.Frame()
	if !a.vault.Peek().ByID(c.ID).Favorite {
		t.Error("the favorite did not stick")
	}

	// A folder goes to the server; the item can move into it by editing.
	a.folderDialog.Set(&folderRequest{})
	tt.Frame()
	clickLabel(t, tt, "Name")
	tt.Type("Remote/Dev")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return len(a.vault.Peek().Folders) == 2 })
	tt.Frame()
	if _, ok := a.vault.Peek().FolderByPath("Remote"); !ok {
		t.Errorf("the parent folder was not made: %+v", a.vault.Peek().Folders)
	}
	if _, ok := a.vault.Peek().FolderByPath("Remote/Dev"); !ok {
		t.Errorf("the nested folder was not made: %+v", a.vault.Peek().Folders)
	}

	// Edit: rename the item, saved to the server.
	a.editCipher(a.vault.Peek().ByID(c.ID))
	tt.Frame()
	clickLabel(t, tt, "Name")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Remote Renamed")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return a.vault.Peek().ByID(c.ID).Name == "Remote Renamed" })
	tt.Frame()
	if got := a.vault.Peek().ByID(c.ID).Name; got != "Remote Renamed" {
		t.Fatalf("name = %q after edit", got)
	}

	// Trash, then restore, then delete for good.
	a.TrashCipher(a.vault.Peek().ByID(c.ID), true)
	waitFor(t, tt, func() bool { return a.vault.Peek().ByID(c.ID).DeletedAt != nil })
	a.TrashCipher(a.vault.Peek().ByID(c.ID), false)
	waitFor(t, tt, func() bool { return a.vault.Peek().ByID(c.ID).DeletedAt == nil })
	if a.vault.Peek().ByID(c.ID).ID == "" {
		t.Fatal("the item vanished on restore")
	}

	// Delete permanently.
	a.deleteForever(a.vault.Peek().ByID(c.ID))
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool { return a.vault.Peek().ByID(c.ID).ID == "" })
	if a.vault.Peek().ByID(c.ID).ID != "" {
		t.Fatal("the item was not deleted")
	}
}

// waitFor runs frames until cond holds or a deadline passes: a posted
// result runs on the next frame, so the tester drives them.
func waitFor(t *testing.T, tt *ui.Tester, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatal("condition never held")
}

// The log-in form logs in on the server: the form's submit derives the
// keys, trades the hash for tokens, syncs, and shows the vault.
func TestRemoteLoginForm(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()

	// Make the account exist on the fake server: its wrapped key and hash
	// for the password.
	ctx := context.Background()
	if _, err := bitwarden.RegisterAccount(ctx, f.url(), "Fake User", fakeEmail, fakePassword, ""); err != nil {
		t.Fatalf("seed account: %v", err)
	}

	a := newApp()
	a.online = true
	// No window in the tester: the form's remote call posts through the
	// app, which in this test with ctx nil runs the goroutine's result in
	// waitFor's frames; give it a context via the tester's First frame.
	tt := ui.NewTester(a.view, 1080, 680)
	clickLabel(t, tt, "Server address")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(f.url())
	clickLabel(t, tt, "Email address")
	tt.Type(fakeEmail)
	clickLabel(t, tt, "Master password")
	tt.Type(fakePassword)
	if err := tt.Click("Log in"); err != nil {
		t.Fatal(err)
	}
	// The remote log-in runs in a goroutine; its result is posted to the
	// window's context, which the tester's frames run.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && a.screen.Peek() != screenVault {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if a.screen.Peek() != screenVault {
		t.Fatalf("screen = %v after the remote log-in; texts %q", a.screen.Peek(), tt.Texts())
	}
	if a.session == nil || a.session.Locked() {
		t.Fatalf("no open session after log-in")
	}
	if a.user.Email != fakeEmail {
		t.Errorf("user = %+v", a.user)
	}
	tt.Frame()
	if !tt.HasText("All items") {
		t.Errorf("no vault after log-in: %q", tt.Texts())
	}

	// A wrong password shows an error under the form and stays on it.
	a.signOut()
	tt.Frame()
	clickLabel(t, tt, "Email address")
	tt.Type(fakeEmail)
	clickLabel(t, tt, "Master password")
	tt.Type("wrong password")
	if err := tt.Click("Log in"); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && a.authErr.Peek() == "" {
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
	if a.screen.Peek() != screenLogin {
		t.Fatalf("screen = %v after a wrong password", a.screen.Peek())
	}
	if got := a.authErr.Peek(); got != "Incorrect email or master password." {
		t.Errorf("auth error = %q", got)
	}
}

// A push notice asks the app to sync: scheduleSync runs a sync that pulls
// the server's newer copy, and the vault view shows it.
func TestPushTriggersSync(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()

	ctx := context.Background()
	if _, err := bitwarden.RegisterAccount(ctx, f.url(), "Fake User", fakeEmail, fakePassword, ""); err != nil {
		t.Fatal(err)
	}
	a := newApp()
	key, _ := crypto.NewUserKey()
	enc, err := crypto.EncryptString("Pushed Login", key[:32], key[32:])
	if err != nil {
		t.Fatal(err)
	}
	_ = enc
	a.session = bitwarden.NewSession(bitwarden.NewClient(f.url()), fakeEmail,
		crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: bitwarden.MinimumPBKDF2},
		f.key, f.access, f.refresh, f.userID)
	if err := a.session.UnlockWith(fakePassword); err != nil {
		t.Fatal(err)
	}
	a.setCtx(nil)
	a.screen.Set(screenVault)
	a.applySyncedVault(vault.Vault{})
	tt := ui.NewTester(a.view, 1080, 680)

	// Another device creates a cipher: the server's vault changes, and a
	// push notice arrives.
	encName, _ := a.session.Enc("Pushed Login")
	f.mu.Lock()
	f.ciphers = append(f.ciphers, bitwarden.WireCipher{ID: "pushed-1", Type: 2, Name: encName,
		CreationDate: bitwarden.FormatWireTime(time.Now()), RevisionDate: bitwarden.FormatWireTime(time.Now())})
	f.mu.Unlock()
	ev := bitwarden.PushEvent{Type: bitwarden.UpdateSyncCipherCreate, Payload: map[string]any{"Id": "pushed-1"}}
	if !ev.NeedsSync() || !ev.IsCipher() {
		t.Fatal("the event should ask for a sync")
	}
	// The event's handler calls scheduleSync, which with ctx nil runs the
	// sync at once.
	a.scheduleSync()
	waitFor(t, tt, func() bool { return a.vault.Peek().ByID("pushed-1").ID != "" })
	tt.Frame()
	if got := a.vault.Peek().ByID("pushed-1").Name; got != "Pushed Login" {
		t.Fatalf("pushed cipher name = %q", got)
	}
	if !tt.HasText("Pushed Login") {
		t.Errorf("the pushed item does not show: %q", tt.Texts())
	}
}

func TestRemoteFolderCascadeRenameAndDelete(t *testing.T) {
	f := newFakeServer(t)
	defer f.close()

	ctx := context.Background()
	sess, err := bitwarden.RegisterAccount(ctx, f.url(), "Fake User", fakeEmail, fakePassword, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	// Create parent Work, child Work/Dev, and a cipher inside Work/Dev.
	work, err := sess.CreateFolder(ctx, "Work")
	if err != nil {
		t.Fatal(err)
	}
	dev, err := sess.CreateFolder(ctx, "Work/Dev")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.CreateCipher(ctx, vault.Cipher{
		Type: vault.TypeNote, Name: "Dev Note", FolderID: dev.ID, Notes: "hi",
	}); err != nil {
		t.Fatal(err)
	}
	v, err := sess.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}

	a := newApp()
	a.session = sess
	a.screen.Set(screenVault)
	a.applySyncedVault(v)
	tt := ui.NewTester(a.view, 1080, 680)

	// Rename Work -> Job: server must rename BOTH Work and Work/Dev!
	if ok := a.commitFolder(&folderRequest{ID: work.ID, Name: work.Name}, "Job"); !ok {
		t.Fatal("commitFolder rename failed")
	}
	waitFor(t, tt, func() bool {
		if g, ok := a.vault.Peek().FolderByID(dev.ID); ok {
			return g.Name == "Job/Dev"
		}
		return false
	})

	// Fresh sync from server must confirm Job and Job/Dev (no orphan Work/Dev).
	synced, err := sess.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if g, ok := synced.FolderByID(dev.ID); !ok || g.Name != "Job/Dev" {
		t.Fatalf("after server sync, dev folder = %+v (ok=%v), want Job/Dev", g, ok)
	}

	// Delete parent Job: server must delete Job/Dev AND Job, and unassign the note.
	a.applySyncedVault(synced)
	job, _ := synced.FolderByID(work.ID)
	a.removeFolder(job)
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, tt, func() bool {
		return len(a.vault.Peek().Folders) == 0
	})

	synced2, err := sess.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(synced2.Folders) != 0 {
		t.Fatalf("after server sync following delete, folders = %+v, want none", synced2.Folders)
	}
	if len(synced2.Ciphers) != 1 || synced2.Ciphers[0].FolderID != "" {
		t.Fatalf("after server sync following delete, ciphers = %+v", synced2.Ciphers)
	}
}
