package bitwarden

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// registerServer is a fake identity server recording which registration
// endpoints were called. When legacy is true the two-step endpoint answers
// 404, like Vaultwarden 1.30.5, and only /accounts/register exists.
type registerServer struct {
	mu     sync.Mutex
	calls  []string
	bodies []map[string]any
}

func newRegisterServer(t *testing.T, legacy bool) (*registerServer, *httptest.Server) {
	t.Helper()
	f := &registerServer{}
	record := func(name string, r *http.Request) map[string]any {
		var body map[string]any
		if r.Body != nil {
			_ = json.NewDecoder(r.Body).Decode(&body)
		}
		f.mu.Lock()
		f.calls = append(f.calls, name)
		f.bodies = append(f.bodies, body)
		f.mu.Unlock()
		return body
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/identity/accounts/register/send-verification-email", func(w http.ResponseWriter, r *http.Request) {
		record("send-verification-email", r)
		if legacy {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(`"tok-two-step"`))
	})
	mux.HandleFunc("/identity/accounts/register/finish", func(w http.ResponseWriter, r *http.Request) {
		record("register/finish", r)
		w.Write([]byte(`{}`))
	})
	mux.HandleFunc("/identity/accounts/register", func(w http.ResponseWriter, r *http.Request) {
		record("register", r)
		w.Write([]byte(`{}`))
	})
	var srv *httptest.Server
	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"environment":{"api":"%s/api","identity":"%s/identity","notifications":"%s/notifications"}}`, srv.URL, srv.URL, srv.URL)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *registerServer) gotCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *registerServer) lastBody() map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.bodies) == 0 {
		return nil
	}
	return f.bodies[len(f.bodies)-1]
}

func registerTestRequest() RegisterRequest {
	return RegisterRequest{
		Email: "u@example.com", KDF: 0, KDFIterations: 600000,
		Key: "key", MasterPasswordHash: "hash",
	}
}

// TestRegisterAccountTwoStep: a current server (Vaultwarden 1.37+) gets the
// token from send-verification-email and finishes on register/finish.
func TestRegisterAccountTwoStep(t *testing.T) {
	f, srv := newRegisterServer(t, false)
	c := NewClient(srv.URL)
	c.http = srv.Client()
	c.initEndpoints(context.Background())

	if err := c.registerAccount(context.Background(), registerTestRequest(), "U"); err != nil {
		t.Fatalf("registerAccount: %v", err)
	}
	if got, want := f.gotCalls(), []string{"send-verification-email", "register/finish"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
	if tok := f.lastBody()["emailVerificationToken"]; tok != "tok-two-step" {
		t.Fatalf("finish token = %v, want tok-two-step", tok)
	}
}

// TestRegisterAccountFallsBackToSingleStep: an older server (Vaultwarden
// 1.30.5, no two-step endpoints) gets the single-step call instead, with
// the token in the body's token field.
func TestRegisterAccountFallsBackToSingleStep(t *testing.T) {
	f, srv := newRegisterServer(t, true)
	c := NewClient(srv.URL)
	c.http = srv.Client()
	c.initEndpoints(context.Background())

	req := registerTestRequest()
	req.EmailVerificationToken = "tok-shared"
	if err := c.registerAccount(context.Background(), req, "U"); err != nil {
		t.Fatalf("registerAccount: %v", err)
	}
	if got, want := f.gotCalls(), []string{"send-verification-email", "register"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
	body := f.lastBody()
	if body["token"] != "tok-shared" {
		t.Fatalf("register token = %v, want tok-shared", body["token"])
	}
	if _, ok := body["emailVerificationToken"]; ok {
		t.Fatalf("emailVerificationToken should be omitted on the single-step endpoint")
	}
	// Older servers only read the display name from the body, never from the
	// token, so the single-step request carries it.
	if body["name"] != "U" {
		t.Fatalf("name = %v, want U", body["name"])
	}
}
