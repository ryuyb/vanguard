package bitwarden

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// ParseHeaders reads "Name: value" lines, skipping blanks and comments, and
// refuses a line without a colon or a bad name.
func TestParseHeaders(t *testing.T) {
	got, err := ParseHeaders("# proxy access\nCF-Access-Client-Id: abc\n\n  CF-Access-Client-Secret:  def  \n")
	if err != nil {
		t.Fatalf("ParseHeaders: %v", err)
	}
	if got["CF-Access-Client-Id"] != "abc" || got["CF-Access-Client-Secret"] != "def" || len(got) != 2 {
		t.Fatalf("headers = %#v", got)
	}
	if _, err := ParseHeaders("no colon here"); err == nil {
		t.Fatal("expected an error for a line without a colon")
	}
	if _, err := ParseHeaders("bad name: x"); err == nil {
		t.Fatal("expected an error for an invalid header name")
	}
	if _, err := ParseHeaders("X-Empty:"); err == nil {
		t.Fatal("expected an error for a header without a value")
	}
}

// FormatHeaders round-trips through ParseHeaders in a stable order.
func TestFormatHeaders(t *testing.T) {
	in := map[string]string{"X-B": "2", "X-A": "1"}
	text := FormatHeaders(in)
	if text != "X-A: 1\nX-B: 2\n" {
		t.Fatalf("FormatHeaders = %q", text)
	}
	back, err := ParseHeaders(text)
	if err != nil || back["X-A"] != "1" || back["X-B"] != "2" {
		t.Fatalf("round trip = %#v, %v", back, err)
	}
}

// Validate refuses a multi-line header value and a CA that is not a PEM
// certificate.
func TestTransportValidate(t *testing.T) {
	if err := (TransportOptions{}).Validate(); err != nil {
		t.Fatalf("zero options invalid: %v", err)
	}
	if err := (TransportOptions{Headers: map[string]string{"X-A": "a\r\nb"}}).Validate(); err == nil {
		t.Fatal("expected an error for a multi-line header")
	}
	if err := (TransportOptions{Headers: map[string]string{"bad name": "x"}}).Validate(); err == nil {
		t.Fatal("expected an error for a bad header name")
	}
	if err := (TransportOptions{CACertPEM: "not a certificate"}).Validate(); err == nil {
		t.Fatal("expected an error for a non-PEM CA")
	}
}

// A server behind a reverse proxy: the configured headers reach the API
// calls and the config probe, and are not sent to another host (a redirect
// or an attachment's signed URL elsewhere).
func TestTransportHeadersReachServerOnly(t *testing.T) {
	var mu sync.Mutex
	var seen []string

	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if got := r.Header.Get("CF-Access-Client-Id"); got != "" {
			seen = append(seen, "other:"+got)
		}
		mu.Unlock()
		w.Write([]byte(`{}`))
	}))
	defer other.Close()

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.Path+":"+r.Header.Get("CF-Access-Client-Id"))
		mu.Unlock()
		switch r.URL.Path {
		case "/api/config":
			w.Write([]byte(`{"environment":{"api":"` + srv.URL + `/api"}}`))
		case "/api/redirect":
			http.Redirect(w, r, other.URL+"/attachment", http.StatusTemporaryRedirect)
		default:
			w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	c := NewClient(srv.URL)
	if err := c.SetTransport(TransportOptions{Headers: map[string]string{"CF-Access-Client-Id": "token-123"}}); err != nil {
		t.Fatalf("SetTransport: %v", err)
	}
	ctx := context.Background()
	c.initEndpoints(ctx)
	if err := c.do(ctx, http.MethodGet, srv.URL+"/api/redirect", nil, nil, nil); err != nil {
		t.Fatalf("redirected call: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	var sawConfig, sawAPI, sawOther bool
	for _, s := range seen {
		switch {
		case s == "/api/config:token-123":
			sawConfig = true
		case strings.HasPrefix(s, "other:"):
			sawOther = true
		case s == "/api/redirect:token-123":
			sawAPI = true
		}
	}
	if !sawConfig || !sawAPI {
		t.Fatalf("headers did not reach the server: %v", seen)
	}
	if sawOther {
		t.Fatalf("proxy header followed a redirect to another host: %v", seen)
	}
}

// A private CA that signs the server's certificate is trusted when given as
// PEM, and the same server is refused without it.
func TestTransportPrivateCA(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	pemText := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))

	// Without the CA the self-signed certificate is refused.
	c := NewClient(srv.URL)
	if err := c.do(context.Background(), http.MethodGet, srv.URL+"/api/config", nil, nil, nil); err == nil {
		t.Fatal("expected a TLS error without the private CA")
	}
	if err := c.SetTransport(TransportOptions{CACertPEM: pemText}); err != nil {
		t.Fatalf("SetTransport: %v", err)
	}
	if err := c.do(context.Background(), http.MethodGet, srv.URL+"/api/config", nil, nil, nil); err != nil {
		t.Fatalf("call with the private CA: %v", err)
	}
	if c.Transport().CACertPEM == "" {
		t.Fatal("Transport() lost the CA")
	}
	// Clearing goes back to the plain client.
	if err := c.SetTransport(TransportOptions{}); err != nil {
		t.Fatalf("clear transport: %v", err)
	}
	if err := c.do(context.Background(), http.MethodGet, srv.URL+"/api/config", nil, nil, nil); err == nil {
		t.Fatal("expected a TLS error after clearing the private CA")
	}
}

// RestoreSession applies the saved transport options, so a locked vault
// restored after a restart reaches the server the same way it did before.
func TestRestoreSessionTransport(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Gateway") != "ok" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	pemText := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}))

	s := RestoreSession(RestoreParams{
		Server:    srv.URL,
		DeviceID:  "dev-1",
		Transport: TransportOptions{Headers: map[string]string{"X-Gateway": "ok"}, CACertPEM: pemText},
	})
	if err := s.API.do(context.Background(), http.MethodGet, srv.URL+"/api/config", nil, nil, nil); err != nil {
		t.Fatalf("restored session request: %v", err)
	}
	if got := s.API.HTTPClient(); got == nil || got.Transport == nil {
		t.Fatal("restored session lost its transport")
	}
}
