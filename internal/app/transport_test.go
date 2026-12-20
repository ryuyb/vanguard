package app

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"strings"
	"testing"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"

	"github.com/egoist/mygo/ui"
)

// testCACertPEM makes a self-signed certificate as PEM text for the
// transport options' private CA field.
func testCACertPEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "vanguard test CA"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IsCA:         true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

// The server connection options are saved to state.json, survive sign-out,
// and are restored for the next launch, where the session's client gets
// them back.
func TestTransportOptionsPersistAcrossRestartAndSignOut(t *testing.T) {
	dir := t.TempDir()
	a := newApp()
	a.store = newPersistStore(dir)
	a.server = "https://vault.example.com"

	opts := bitwarden.TransportOptions{
		Headers:   map[string]string{"CF-Access-Client-Id": "id-1", "CF-Access-Client-Secret": "token-secret-2"},
		CACertPEM: testCACertPEM(t),
	}
	if err := a.saveTransport(opts); err != nil {
		t.Fatalf("saveTransport: %v", err)
	}

	// Signing out keeps what belongs to the server address.
	a.signOut()

	st, err := a.store.loadState()
	if err != nil {
		t.Fatalf("loadState: %v", err)
	}
	if st.Transport == nil || st.Transport.Headers["CF-Access-Client-Id"] != "id-1" ||
		strings.TrimSpace(st.Transport.CACertPEM) == "" {
		t.Fatalf("saved transport = %+v", st.Transport)
	}

	// A fresh app restores them.
	a2 := newApp()
	a2.store = newPersistStore(dir)
	a2.restorePersisted()
	got := a2.transportOptions()
	if got.Headers["CF-Access-Client-Id"] != "id-1" || got.Headers["CF-Access-Client-Secret"] != "token-secret-2" {
		t.Fatalf("restored headers = %#v", got.Headers)
	}
	if strings.TrimSpace(got.CACertPEM) == "" {
		t.Fatal("restored CA is empty")
	}

	// Clearing removes them from memory and disk.
	if err := a2.clearTransport(); err != nil {
		t.Fatalf("clearTransport: %v", err)
	}
	if !a2.transportOptions().IsZero() {
		t.Fatalf("transport after clear = %+v", a2.transportOptions())
	}
	st2, _ := a2.store.loadState()
	if st2.Transport != nil {
		t.Fatalf("state.json still has transport: %+v", st2.Transport)
	}
}

// The transport options apply to the live session's client: after saving,
// the client sends the headers on the next request.
func TestTransportAppliesToLiveSession(t *testing.T) {
	a := newApp()
	api := bitwarden.NewClient("https://vault.example.com")
	sess := bitwarden.NewSession(api, "u@example.com", crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}, "", "", "", "user-1")
	a.session = sess
	if err := a.saveTransport(bitwarden.TransportOptions{Headers: map[string]string{"X-Gateway": "ok"}}); err != nil {
		t.Fatalf("saveTransport: %v", err)
	}
	if got := sess.API.Transport().Headers["X-Gateway"]; got != "ok" {
		t.Fatalf("session client headers = %#v", sess.API.Transport().Headers)
	}
	if err := a.clearTransport(); err != nil {
		t.Fatalf("clearTransport: %v", err)
	}
	if !sess.API.Transport().IsZero() {
		t.Fatalf("session client kept transport: %+v", sess.API.Transport())
	}
}

// The Account tab offers the server connection editor (even while signed
// out, since the server must be reachable before signing in), and the
// dialog refuses a malformed header line with an inline error.
func TestTransportDialogUI(t *testing.T) {
	dir := t.TempDir()
	a := newApp()
	a.store = newPersistStore(dir)
	a.server = "https://vault.example.com"

	tt := ui.NewTester(a.prefsView, 720, 560)
	tt.Frame()
	if err := tt.Click("Account"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Server connection") || !tt.HasText("Default") {
		t.Fatalf("account tab missing server connection row: %q", tt.Texts())
	}
	if err := tt.Click("Edit…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Request headers") || !tt.HasText("Private CA certificate") {
		t.Fatalf("connection dialog did not open: %q", tt.Texts())
	}

	// A malformed header line is refused with an inline message.
	clickLabel(t, tt, "Request headers")
	tt.Type("not a header")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Could not save:") {
		t.Fatalf("missing inline error for a malformed header: %q", tt.Texts())
	}
	if !a.transportOptions().IsZero() {
		t.Fatalf("transport saved despite the error: %+v", a.transportOptions())
	}

	// A valid header saves and shows as the row's summary.
	clickLabel(t, tt, "Request headers")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("CF-Access-Client-Id: abc")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.transportOptions().Headers["CF-Access-Client-Id"]; got != "abc" {
		t.Fatalf("saved header = %q", got)
	}
	if !tt.HasText("1 header") {
		t.Fatalf("summary not updated: %q", tt.Texts())
	}
}
