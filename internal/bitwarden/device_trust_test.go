package bitwarden

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"vanguard/internal/crypto"
)

type deviceTrustFakeServer struct {
	t   *testing.T
	srv *httptest.Server

	mu sync.Mutex

	apiVersion    string
	featureStates map[string]bool

	email      string
	password   string
	kdf        crypto.KDFParams
	masterKey  []byte
	userKey    []byte
	wrappedKey string
	encPrivKey string
	pwHash     string

	knownDevices map[string]bool

	// New-device email verification state.
	requireNewDeviceOTP bool
	expectedNewDevice   string
	expiredNewDevice    string
	require2FAAfterOTP  bool
	resendRoute         string // "/api", "/identity", or "none"
	resendCalls         int
	clearTokenCalls     []string
	devicesListEnabled  bool

	// Auth-request state.
	authRequestsEnabled    bool
	pendingEndpointEnabled bool
	legacyDeleteOnDeny     bool // false = 1.37.5 (deletes on deny); true = 1.30.5 (returns 200 requestApproved:false)
	requireKnownForAR      bool
	authRequests           map[string]*fakeAuthReqRecord
	tokenCallsForAR        map[string]int

	// Raw request audit log to prove zero-secret transmission invariants.
	recordedBodies []recordedHTTPReq
}

type recordedHTTPReq struct {
	Method string
	Path   string
	Body   string
}

type fakeAuthReqRecord struct {
	ID              string
	Email           string
	PublicKey       string
	DeviceID        string
	AccessCode      string
	Key             string
	CreationDate    time.Time
	ResponseDate    time.Time
	RequestApproved *bool
	Consumed        bool
}

func newDeviceTrustFakeServer(t *testing.T) *deviceTrustFakeServer {
	t.Helper()
	email := "alice@example.com"
	password := "CorrectHorseBatteryStaple1!"
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		t.Fatal(err)
	}
	uk, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	enc, mac := crypto.StretchMasterKey(mk)
	wrapped, err := crypto.EncryptBytes(uk, enc, mac)
	if err != nil {
		t.Fatal(err)
	}
	encPriv, _, err := crypto.NewAccountKeys(uk)
	if err != nil {
		t.Fatal(err)
	}

	f := &deviceTrustFakeServer{
		t:                      t,
		apiVersion:             "2026.6.0",
		email:                  email,
		password:               password,
		kdf:                    kdf,
		masterKey:              mk,
		userKey:                uk,
		wrappedKey:             wrapped,
		encPrivKey:             encPriv,
		pwHash:                 crypto.MasterPasswordHash(mk, password),
		knownDevices:           map[string]bool{},
		resendRoute:            "/api",
		devicesListEnabled:     true,
		authRequestsEnabled:    true,
		pendingEndpointEnabled: true,
		authRequests:           map[string]*fakeAuthReqRecord{},
		tokenCallsForAR:        map[string]int{},
	}
	f.srv = httptest.NewServer(http.HandlerFunc(f.handle))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *deviceTrustFakeServer) handle(w http.ResponseWriter, r *http.Request) {
	rawBody, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(rawBody))

	f.mu.Lock()
	f.recordedBodies = append(f.recordedBodies, recordedHTTPReq{
		Method: r.Method,
		Path:   r.URL.Path,
		Body:   string(rawBody),
	})
	f.mu.Unlock()

	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/config":
		f.mu.Lock()
		cfg := map[string]any{
			"version":       f.apiVersion,
			"featureStates": f.featureStates,
			"server":        map[string]any{"name": "Vaultwarden"},
			"environment": map[string]any{
				"api":           f.srv.URL + "/api",
				"identity":      f.srv.URL + "/identity",
				"notifications": f.srv.URL + "/notifications",
				"vault":         f.srv.URL,
			},
		}
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(cfg)

	case r.Method == http.MethodPost && r.URL.Path == "/identity/accounts/prelogin":
		_ = json.NewEncoder(w).Encode(map[string]any{
			"kdf":           f.kdf.Type,
			"kdfIterations": f.kdf.Iterations,
		})

	case r.Method == http.MethodPost && (r.URL.Path == "/api/accounts/resend-new-device-otp" || r.URL.Path == "/identity/accounts/resend-new-device-otp"):
		f.mu.Lock()
		route := f.resendRoute
		wantHash := f.pwHash
		f.mu.Unlock()
		if (route == "/api" && r.URL.Path != "/api/accounts/resend-new-device-otp") ||
			(route == "/identity" && r.URL.Path != "/identity/accounts/resend-new-device-otp") ||
			route == "none" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Email              string `json:"email"`
			MasterPasswordHash string `json:"masterPasswordHash"`
			DeviceIdentifier   string `json:"deviceIdentifier"`
		}
		if err := json.Unmarshal(rawBody, &body); err != nil || body.MasterPasswordHash != wantHash || body.DeviceIdentifier == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"invalid resend request"}`))
			return
		}
		f.mu.Lock()
		f.resendCalls++
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)

	case r.Method == http.MethodGet && r.URL.Path == "/api/devices/knowndevice":
		devID := r.Header.Get("X-Device-Identifier")
		f.mu.Lock()
		known := f.knownDevices[devID]
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(known)

	case (r.Method == http.MethodPut || r.Method == http.MethodPost) && strings.HasPrefix(r.URL.Path, "/api/devices/identifier/") && strings.HasSuffix(r.URL.Path, "/clear-token"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/devices/identifier/"), "/clear-token")
		f.mu.Lock()
		f.clearTokenCalls = append(f.clearTokenCalls, id)
		f.mu.Unlock()
		w.WriteHeader(http.StatusOK)

	case r.Method == http.MethodGet && r.URL.Path == "/api/devices":
		f.mu.Lock()
		enabled := f.devicesListEnabled
		known := make([]string, 0, len(f.knownDevices))
		for id, ok := range f.knownDevices {
			if ok {
				known = append(known, id)
			}
		}
		f.mu.Unlock()
		if !enabled {
			http.NotFound(w, r)
			return
		}
		data := make([]map[string]any, 0, len(known))
		for _, id := range known {
			data = append(data, map[string]any{
				"id":           "dev-" + id,
				"name":         "vanguard",
				"identifier":   id,
				"type":         7,
				"creationDate": FormatWireTime(time.Now().UTC()),
			})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})

	case r.Method == http.MethodPost && r.URL.Path == "/api/auth-requests":
		f.handleCreateAuthRequest(w, rawBody)

	case r.Method == http.MethodGet && r.URL.Path == "/api/auth-requests/pending":
		f.mu.Lock()
		enabled := f.authRequestsEnabled
		pendingEnabled := f.pendingEndpointEnabled
		f.mu.Unlock()
		if !enabled {
			http.NotFound(w, r)
			return
		}
		if !pendingEnabled {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"Message":"AuthRequest doesn't exist"}`))
			return
		}
		f.writeAuthRequestList(w, true)

	case r.Method == http.MethodGet && r.URL.Path == "/api/auth-requests":
		f.mu.Lock()
		enabled := f.authRequestsEnabled
		f.mu.Unlock()
		if !enabled {
			http.NotFound(w, r)
			return
		}
		f.writeAuthRequestList(w, false)

	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/auth-requests/") && strings.HasSuffix(r.URL.Path, "/response"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/auth-requests/"), "/response")
		code := r.URL.Query().Get("code")
		f.mu.Lock()
		rec, ok := f.authRequests[id]
		if !ok || rec.AccessCode != code {
			f.mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"AuthRequest doesn't exist"}`))
			return
		}
		payload := f.wireAuthReq(rec)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(payload)

	case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/auth-requests/"):
		id := strings.TrimPrefix(r.URL.Path, "/api/auth-requests/")
		var body struct {
			DeviceIdentifier   string  `json:"deviceIdentifier"`
			Key                string  `json:"key"`
			MasterPasswordHash *string `json:"masterPasswordHash"`
			RequestApproved    bool    `json:"requestApproved"`
		}
		if err := json.Unmarshal(rawBody, &body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		f.mu.Lock()
		rec, ok := f.authRequests[id]
		if !ok || !rec.ResponseDate.IsZero() {
			f.mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"AuthRequest doesn't exist"}`))
			return
		}
		approved := body.RequestApproved
		rec.RequestApproved = &approved
		rec.ResponseDate = time.Now().UTC()
		if approved {
			rec.Key = body.Key
		} else if !f.legacyDeleteOnDeny {
			// Vaultwarden 1.37.5 deletes denied auth requests so subsequent response polls return 400.
			delete(f.authRequests, id)
		}
		payload := f.wireAuthReq(rec)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(payload)

	case r.Method == http.MethodPost && r.URL.Path == "/identity/connect/token":
		f.handleToken(w, r)

	default:
		http.NotFound(w, r)
	}
}

func (f *deviceTrustFakeServer) handleCreateAuthRequest(w http.ResponseWriter, rawBody []byte) {
	f.mu.Lock()
	enabled := f.authRequestsEnabled
	requireKnown := f.requireKnownForAR
	f.mu.Unlock()
	if !enabled {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	var body struct {
		Email            string `json:"email"`
		PublicKey        string `json:"publicKey"`
		DeviceIdentifier string `json:"deviceIdentifier"`
		AccessCode       string `json:"accessCode"`
		Type             int    `json:"type"`
	}
	if err := json.Unmarshal(rawBody, &body); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	if requireKnown && !f.knownDevices[body.DeviceIdentifier] {
		f.mu.Unlock()
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"message":"AuthRequest doesn't exist"}`))
		return
	}
	id := crypto.RandomID()
	rec := &fakeAuthReqRecord{
		ID:           id,
		Email:        body.Email,
		PublicKey:    body.PublicKey,
		DeviceID:     body.DeviceIdentifier,
		AccessCode:   body.AccessCode,
		CreationDate: time.Now().UTC(),
	}
	f.authRequests[id] = rec
	payload := f.wireAuthReq(rec)
	f.mu.Unlock()
	_ = json.NewEncoder(w).Encode(payload)
}

func (f *deviceTrustFakeServer) writeAuthRequestList(w http.ResponseWriter, pendingOnly bool) {
	f.mu.Lock()
	items := make([]map[string]any, 0, len(f.authRequests))
	for _, rec := range f.authRequests {
		if pendingOnly && !rec.ResponseDate.IsZero() {
			continue
		}
		items = append(items, f.wireAuthReq(rec))
	}
	f.mu.Unlock()
	_ = json.NewEncoder(w).Encode(map[string]any{"data": items})
}

func (f *deviceTrustFakeServer) wireAuthReq(rec *fakeAuthReqRecord) map[string]any {
	var respDate any
	if !rec.ResponseDate.IsZero() {
		respDate = FormatWireTime(rec.ResponseDate)
	}
	var approved any
	if rec.RequestApproved != nil {
		approved = *rec.RequestApproved
	}
	return map[string]any{
		"id":                rec.ID,
		"publicKey":         rec.PublicKey,
		"requestDeviceType": "macOS Desktop",
		"requestIpAddress":  "127.0.0.1",
		"origin":            f.srv.URL,
		"key":               rec.Key,
		"creationDate":      FormatWireTime(rec.CreationDate),
		"responseDate":      respDate,
		"requestApproved":   approved,
	}
}

func (f *deviceTrustFakeServer) handleToken(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	devID := r.FormValue("deviceIdentifier")
	arID := r.FormValue("authRequest")
	if arID != "" {
		f.mu.Lock()
		f.tokenCallsForAR[arID]++
		rec, ok := f.authRequests[arID]
		if !ok || rec.AccessCode != r.FormValue("password") || rec.RequestApproved == nil || !*rec.RequestApproved || rec.Consumed {
			f.mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"Auth request not found. Try again."}`))
			return
		}
		rec.Consumed = true
		f.knownDevices[devID] = true
		f.mu.Unlock()
		f.writeTokenOK(w)
		return
	}

	if r.FormValue("password") != f.pwHash {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"invalid_username_or_password"}`))
		return
	}

	f.mu.Lock()
	needND := f.requireNewDeviceOTP && !f.knownDevices[devID]
	wantOTP := f.expectedNewDevice
	expiredOTP := f.expiredNewDevice
	need2FA := f.require2FAAfterOTP
	f.mu.Unlock()

	if needND {
		otp := r.FormValue("newDeviceOtp")
		switch {
		case otp == "":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"device_error","error_description":"new device verification required"}`))
			return
		case expiredOTP != "" && otp == expiredOTP:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"device_error","error_description":"New device OTP expired"}`))
			return
		case otp != wantOTP:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"device_error","error_description":"Invalid New Device OTP"}`))
			return
		default:
			f.mu.Lock()
			f.knownDevices[devID] = true
			f.mu.Unlock()
		}
	}

	if need2FA && r.FormValue("twoFactorToken") == "" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant","TwoFactorProviders":["0"],"TwoFactorProviders2":{"0":null}}`))
		return
	}
	f.mu.Lock()
	f.knownDevices[devID] = true
	f.mu.Unlock()
	f.writeTokenOK(w)
}

func (f *deviceTrustFakeServer) writeTokenOK(w http.ResponseWriter) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token":  "tok-access",
		"refresh_token": "tok-refresh",
		"expires_in":    3600,
		"token_type":    "Bearer",
		"Key":           f.wrappedKey,
		"PrivateKey":    f.encPrivKey,
		"Kdf":           f.kdf.Type,
		"KdfIterations": f.kdf.Iterations,
	})
}

func (f *deviceTrustFakeServer) openApproverSession(t *testing.T, devID string) *Session {
	t.Helper()
	f.mu.Lock()
	f.knownDevices[devID] = true
	f.mu.Unlock()
	sess, err := OpenSessionWithDevice(context.Background(), f.srv.URL, f.email, f.password, devID)
	if err != nil {
		t.Fatalf("openApproverSession: %v", err)
	}
	return sess
}

func TestNewDeviceEmailVerificationChallengeAndResend(t *testing.T) {
	f := newDeviceTrustFakeServer(t)
	f.requireNewDeviceOTP = true
	f.expectedNewDevice = "839201"
	f.expiredNewDevice = "000000"

	ctx := context.Background()
	const unknownDev = "dev-unknown-1"

	// Initial password sign-in from unknown device yields *NewDeviceChallenge.
	sess, err := OpenSessionWithDevice(ctx, f.srv.URL, f.email, f.password, unknownDev)
	if sess != nil {
		t.Fatal("unknown device unexpectedly opened a session before verification")
	}
	ch, ok := IsNewDeviceChallenge(err)
	if !ok {
		t.Fatalf("err = %v, want *NewDeviceChallenge", err)
	}
	if _, is2FA := IsTwoFactorChallenge(err); is2FA {
		t.Fatal("new device challenge was misclassified as 2FA")
	}
	if ch.Server != f.srv.URL {
		t.Fatalf("challenge server = %q, want %q", ch.Server, f.srv.URL)
	}

	// Resend OTP works via /api/accounts/resend-new-device-otp and never sends plaintext password.
	if err := ResendNewDeviceOTP(ctx, f.srv.URL, f.email, f.password, unknownDev, TransportOptions{}); err != nil {
		t.Fatalf("ResendNewDeviceOTP (/api): %v", err)
	}
	f.mu.Lock()
	calls := f.resendCalls
	for _, rec := range f.recordedBodies {
		if strings.Contains(rec.Path, "resend-new-device-otp") && strings.Contains(rec.Body, f.password) {
			f.mu.Unlock()
			t.Fatal("plaintext master password leaked into resend-new-device-otp body")
		}
	}
	f.mu.Unlock()
	if calls != 1 {
		t.Fatalf("resend calls = %d, want 1", calls)
	}

	// Fallback to /identity/accounts/resend-new-device-otp and unsupported 404.
	f.mu.Lock()
	f.resendRoute = "/identity"
	f.mu.Unlock()
	if err := ResendNewDeviceOTP(ctx, f.srv.URL, f.email, f.password, unknownDev, TransportOptions{}); err != nil {
		t.Fatalf("ResendNewDeviceOTP (/identity fallback): %v", err)
	}
	f.mu.Lock()
	f.resendRoute = "none"
	f.mu.Unlock()
	if err := ResendNewDeviceOTP(ctx, f.srv.URL, f.email, f.password, unknownDev, TransportOptions{}); !errors.Is(err, ErrNewDeviceResendUnsupported) {
		t.Fatalf("ResendNewDeviceOTP (404) err = %v, want ErrNewDeviceResendUnsupported", err)
	}

	// Wrong and expired codes are refused without creating a session or marking device known.
	if s, err := OpenSessionWithNewDeviceOTP(ctx, f.srv.URL, f.email, f.password, unknownDev, TransportOptions{}, "111111"); s != nil || !errors.Is(err, ErrNewDeviceCodeInvalid) {
		t.Fatalf("wrong OTP = (%v, %v), want ErrNewDeviceCodeInvalid", s, err)
	}
	if s, err := OpenSessionWithNewDeviceOTP(ctx, f.srv.URL, f.email, f.password, unknownDev, TransportOptions{}, "000000"); s != nil || !errors.Is(err, ErrNewDeviceCodeExpired) {
		t.Fatalf("expired OTP = (%v, %v), want ErrNewDeviceCodeExpired", s, err)
	}
	if known, err := CheckKnownDevice(ctx, f.srv.URL, f.email, unknownDev, TransportOptions{}); err != nil || known {
		t.Fatalf("device became known after failed OTP: known=%v err=%v", known, err)
	}

	// Valid OTP succeeds and server now remembers the device.
	sess, err = OpenSessionWithNewDeviceOTP(ctx, f.srv.URL, f.email, f.password, unknownDev, TransportOptions{}, "839201")
	if err != nil || sess == nil || sess.Locked() {
		t.Fatalf("OpenSessionWithNewDeviceOTP valid = (%v, %v)", sess, err)
	}
	if known, err := CheckKnownDevice(ctx, f.srv.URL, f.email, unknownDev, TransportOptions{}); err != nil || !known {
		t.Fatalf("device not remembered after verified OTP: known=%v err=%v", known, err)
	}

	// Server requiring 2FA after new-device OTP must NOT be bypassed.
	f.mu.Lock()
	f.require2FAAfterOTP = true
	f.mu.Unlock()
	if s, err := OpenSessionWithNewDeviceOTP(ctx, f.srv.URL, f.email, f.password, "dev-unknown-2", TransportOptions{}, "839201"); s != nil {
		t.Fatal("2FA requirement after new-device OTP was bypassed")
	} else if _, is2FA := IsTwoFactorChallenge(err); !is2FA {
		t.Fatalf("err = %v, want *TwoFactorChallenge", err)
	}
}

func TestDeviceLoginFullFlowAndWireZeroSecrets(t *testing.T) {
	f := newDeviceTrustFakeServer(t)
	ctx := context.Background()
	approver := f.openApproverSession(t, "dev-approver")

	// Clear recorded bodies so we strictly audit the Login-with-Device exchange.
	f.mu.Lock()
	f.recordedBodies = nil
	f.mu.Unlock()

	pending, err := StartDeviceLogin(ctx, f.srv.URL, f.email, "dev-requester", TransportOptions{})
	if err != nil {
		t.Fatalf("StartDeviceLogin: %v", err)
	}
	if len(strings.Split(pending.FingerprintPhrase, "-")) != 5 {
		t.Fatalf("fingerprint phrase = %q, want 5 hyphenated words", pending.FingerprintPhrase)
	}

	list, err := approver.PendingAuthRequests(ctx)
	if err != nil {
		t.Fatalf("PendingAuthRequests: %v", err)
	}
	if len(list) != 1 || list[0].ID != pending.ID {
		t.Fatalf("pending list = %+v, want ID %q", list, pending.ID)
	}
	if list[0].FingerprintPhrase != pending.FingerprintPhrase {
		t.Fatalf("matching code mismatch: approver=%q requester=%q", list[0].FingerprintPhrase, pending.FingerprintPhrase)
	}

	// Matching code alone cannot complete login without approval + RSA key.
	if s, err := pending.Complete(ctx, &AuthRequest{ID: pending.ID, PublicKey: pending.pubKeyB64, FingerprintPhrase: pending.FingerprintPhrase}); s != nil || !errors.Is(err, ErrAuthRequestDenied) {
		t.Fatalf("Complete without approval = (%v, %v), want ErrAuthRequestDenied", s, err)
	}

	// Approver approves.
	if err := approver.ApproveAuthRequest(ctx, list[0]); err != nil {
		t.Fatalf("ApproveAuthRequest: %v", err)
	}

	status, resp, err := pending.Poll(ctx)
	if err != nil || status != AuthRequestApproved || resp == nil {
		t.Fatalf("Poll = (%v, %v, %v), want Approved", status, resp, err)
	}

	// Complete login on requesting device and verify vault decryption works.
	newSess, err := pending.Complete(ctx, resp)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	ct, err := approver.Enc("secret-vault-value")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := newSess.Dec(ct)
	if err != nil || plain != "secret-vault-value" {
		t.Fatalf("Dec = (%q, %v), want secret-vault-value", plain, err)
	}

	// Audit EVERY wire body recorded during StartDeviceLogin -> Approve -> Poll -> Complete.
	rawUserKeyB64 := base64.StdEncoding.EncodeToString(f.userKey)
	f.mu.Lock()
	recorded := append([]recordedHTTPReq(nil), f.recordedBodies...)
	f.mu.Unlock()
	for _, rec := range recorded {
		if strings.Contains(rec.Body, f.password) {
			t.Fatalf("master password leaked in %s %s", rec.Method, rec.Path)
		}
		if strings.Contains(rec.Body, f.pwHash) {
			t.Fatalf("masterPasswordHash leaked in %s %s", rec.Method, rec.Path)
		}
		if strings.Contains(rec.Body, string(f.userKey)) || strings.Contains(rec.Body, rawUserKeyB64) {
			t.Fatalf("plaintext userKey leaked in %s %s", rec.Method, rec.Path)
		}
		if strings.Contains(rec.Body, "secret-vault-value") {
			t.Fatalf("decrypted vault content leaked in %s %s", rec.Method, rec.Path)
		}
	}

	// Also verify compatibility when an older Bitwarden client approves with a 32-byte masterKey.
	pending2, err := StartDeviceLogin(ctx, f.srv.URL, f.email, "dev-requester-legacy", TransportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pub2, _, err := crypto.ParsePublicKeySPKI(pending2.pubKeyB64)
	if err != nil {
		t.Fatal(err)
	}
	encMK, err := crypto.EncryptRSA(f.masterKey, pub2, crypto.EncTypeRSA2048OAEP1)
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	approved := true
	f.authRequests[pending2.ID].RequestApproved = &approved
	f.authRequests[pending2.ID].ResponseDate = time.Now().UTC()
	f.authRequests[pending2.ID].Key = encMK
	f.mu.Unlock()
	st2, resp2, err := pending2.Poll(ctx)
	if err != nil || st2 != AuthRequestApproved {
		t.Fatalf("Poll legacy MK = (%v, %v)", st2, err)
	}
	sess2, err := pending2.Complete(ctx, resp2)
	if err != nil {
		t.Fatalf("Complete legacy MK: %v", err)
	}
	if p2, err := sess2.Dec(ct); err != nil || p2 != "secret-vault-value" {
		t.Fatalf("legacy MK session Dec = (%q, %v)", p2, err)
	}
}

func TestDeviceLoginDenyTimeoutAndServerVersionCompatibility(t *testing.T) {
	ctx := context.Background()

	// 1) Vaultwarden 1.37.5 style deny (deletes request on deny -> 400).
	fModern := newDeviceTrustFakeServer(t)
	fModern.apiVersion = "2026.6.0"
	fModern.legacyDeleteOnDeny = false
	approverModern := fModern.openApproverSession(t, "dev-a")

	pModern, err := StartDeviceLogin(ctx, fModern.srv.URL, fModern.email, "dev-b", TransportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := approverModern.DenyAuthRequest(ctx, pModern.ID); err != nil {
		t.Fatalf("DenyAuthRequest 1.37.5: %v", err)
	}
	if st, _, err := pModern.Poll(ctx); st != AuthRequestDenied || !errors.Is(err, ErrAuthRequestDenied) {
		t.Fatalf("Poll after 1.37.5 deny = (%v, %v), want Denied", st, err)
	}

	// 2) Vaultwarden 1.30.5 style deny (200 requestApproved:false) + /pending fallback.
	fLegacy := newDeviceTrustFakeServer(t)
	fLegacy.apiVersion = "2023.9.1"
	fLegacy.pendingEndpointEnabled = false
	fLegacy.devicesListEnabled = false
	fLegacy.legacyDeleteOnDeny = true
	approverLegacy := fLegacy.openApproverSession(t, "dev-a")

	capsLegacy := approverLegacy.ServerCapabilities(ctx)
	if capsLegacy.PendingAuthRequestsEndpoint || capsLegacy.DevicesListSupported || capsLegacy.AuthRequestsRequireKnownDevice {
		t.Fatalf("unexpected 1.30.5 capabilities: %+v", capsLegacy)
	}
	pLegacy, err := StartDeviceLogin(ctx, fLegacy.srv.URL, fLegacy.email, "dev-b", TransportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	list, err := approverLegacy.PendingAuthRequests(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("1.30.5 PendingAuthRequests fallback = (%d, %v)", len(list), err)
	}
	if err := approverLegacy.DenyAuthRequest(ctx, pLegacy.ID); err != nil {
		t.Fatalf("DenyAuthRequest 1.30.5: %v", err)
	}
	st, deniedResp, err := pLegacy.Poll(ctx)
	if st != AuthRequestDenied || !errors.Is(err, ErrAuthRequestDenied) {
		t.Fatalf("Poll after 1.30.5 deny = (%v, %v), want Denied", st, err)
	}
	// Even if caller passes the denied response to Complete, it MUST refuse without calling /connect/token.
	if s, err := pLegacy.Complete(ctx, deniedResp); s != nil || !errors.Is(err, ErrAuthRequestDenied) {
		t.Fatalf("Complete on denied response = (%v, %v), want ErrAuthRequestDenied", s, err)
	}
	fLegacy.mu.Lock()
	tokCalls := fLegacy.tokenCallsForAR[pLegacy.ID]
	fLegacy.mu.Unlock()
	if tokCalls != 0 {
		t.Fatalf("denied request still hit /connect/token %d times", tokCalls)
	}

	// 3) Expired request fails cleanly.
	pExp, err := StartDeviceLogin(ctx, fModern.srv.URL, fModern.email, "dev-exp", TransportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	pExp.ExpiresAt = time.Now().UTC().Add(-time.Second)
	if st, _, err := pExp.Poll(ctx); st != AuthRequestExpired || !errors.Is(err, ErrAuthRequestExpired) {
		t.Fatalf("expired Poll = (%v, %v), want Expired", st, err)
	}

	// 4) Feature-disabled /api/config returns ErrAuthRequestUnsupported.
	fDisabled := newDeviceTrustFakeServer(t)
	fDisabled.featureStates = map[string]bool{"auth-requests": false}
	if _, err := StartDeviceLogin(ctx, fDisabled.srv.URL, fDisabled.email, "dev-x", TransportOptions{}); !errors.Is(err, ErrAuthRequestUnsupported) {
		t.Fatalf("disabled config err = %v, want ErrAuthRequestUnsupported", err)
	}

	// 5) Vaultwarden 1.37.5 unknown device rejection maps cleanly to ErrAuthRequestDeviceUnknown.
	fStrict := newDeviceTrustFakeServer(t)
	fStrict.requireKnownForAR = true
	if _, err := StartDeviceLogin(ctx, fStrict.srv.URL, fStrict.email, "dev-unknown", TransportOptions{}); !errors.Is(err, ErrAuthRequestDeviceUnknown) {
		t.Fatalf("unknown device err = %v, want ErrAuthRequestDeviceUnknown", err)
	}
}

func TestDeviceLoginAntiReplayAndConcurrentLockRace(t *testing.T) {
	f := newDeviceTrustFakeServer(t)
	ctx := context.Background()
	approver := f.openApproverSession(t, "dev-approver")

	pending, err := StartDeviceLogin(ctx, f.srv.URL, f.email, "dev-req", TransportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	list, err := approver.PendingAuthRequests(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("PendingAuthRequests = (%d, %v)", len(list), err)
	}
	// Tampered matching code is refused before encrypting or contacting server.
	tampered := list[0]
	tampered.FingerprintPhrase = "wrong-phrase-never-matches-key-here"
	if err := approver.ApproveAuthRequest(ctx, tampered); !errors.Is(err, ErrAuthRequestPhraseMismatch) {
		t.Fatalf("tampered phrase err = %v, want ErrAuthRequestPhraseMismatch", err)
	}

	if err := approver.ApproveAuthRequest(ctx, list[0]); err != nil {
		t.Fatal(err)
	}
	st, resp, err := pending.Poll(ctx)
	if err != nil || st != AuthRequestApproved {
		t.Fatalf("Poll = (%v, %v)", st, err)
	}

	// Fire 10 concurrent Complete calls: exactly 1 succeeds, 9 fail with ErrAuthRequestConsumed,
	// and the server token endpoint is called at most once.
	var okCount, consumedCount atomic.Int32
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			s, cerr := pending.Complete(ctx, resp)
			if cerr == nil && s != nil {
				okCount.Add(1)
				s.ForgetSecrets()
				return
			}
			if errors.Is(cerr, ErrAuthRequestConsumed) {
				consumedCount.Add(1)
			}
		})
	}
	wg.Wait()
	if okCount.Load() != 1 || consumedCount.Load() != 9 {
		t.Fatalf("concurrent Complete: ok=%d consumed=%d, want ok=1 consumed=9", okCount.Load(), consumedCount.Load())
	}
	f.mu.Lock()
	tokCalls := f.tokenCallsForAR[pending.ID]
	f.mu.Unlock()
	if tokCalls != 1 {
		t.Fatalf("token endpoint calls = %d, want 1", tokCalls)
	}

	// Lock-screen race: DropKeys racing with ApproveAuthRequest must never panic or data-race,
	// and once locked ApproveAuthRequest always returns ErrAuthRequestApprovalLocked.
	approver.DropKeys()
	if err := approver.ApproveAuthRequest(ctx, list[0]); !errors.Is(err, ErrAuthRequestApprovalLocked) {
		t.Fatalf("locked ApproveAuthRequest err = %v, want ErrAuthRequestApprovalLocked", err)
	}
	if err := approver.DenyAuthRequest(ctx, list[0].ID); !errors.Is(err, ErrAuthRequestApprovalLocked) {
		t.Fatalf("locked DenyAuthRequest err = %v, want ErrAuthRequestApprovalLocked", err)
	}

	// Exercise concurrent UnlockWith / ApproveAuthRequest / DropKeys under -race.
	pendingRace, err := StartDeviceLogin(ctx, f.srv.URL, f.email, "dev-race", TransportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := approver.UnlockWith(f.password); err != nil {
		t.Fatal(err)
	}
	raceList, err := approver.PendingAuthRequests(ctx)
	if err != nil || len(raceList) == 0 {
		t.Fatalf("race PendingAuthRequests = (%d, %v)", len(raceList), err)
	}
	var raceWG sync.WaitGroup
	raceWG.Go(func() {
		_ = approver.ApproveAuthRequest(ctx, raceList[0])
	})
	raceWG.Go(func() {
		approver.DropKeys()
	})
	raceWG.Wait()
	pendingRace.Cancel()
	if _, _, err := pendingRace.Poll(ctx); !errors.Is(err, ErrAuthRequestConsumed) {
		t.Fatalf("Poll after Cancel err = %v, want ErrAuthRequestConsumed", err)
	}
}

func TestCheckKnownDeviceClearTokenAndListDevices(t *testing.T) {
	f := newDeviceTrustFakeServer(t)
	ctx := context.Background()
	sess := f.openApproverSession(t, "dev-list-1")

	known, err := sess.API.CheckKnownDevice(ctx, f.email)
	if err != nil || !known {
		t.Fatalf("CheckKnownDevice known = (%v, %v)", known, err)
	}
	unknown, err := CheckKnownDevice(ctx, f.srv.URL, f.email, "dev-unknown", TransportOptions{})
	if err != nil || unknown {
		t.Fatalf("CheckKnownDevice unknown = (%v, %v)", unknown, err)
	}
	devs, err := sess.ListDevices(ctx)
	if err != nil || len(devs) == 0 {
		t.Fatalf("ListDevices = (%+v, %v)", devs, err)
	}
	if err := sess.ClearDeviceToken(ctx); err != nil {
		t.Fatalf("ClearDeviceToken: %v", err)
	}
	f.mu.Lock()
	cleared := append([]string(nil), f.clearTokenCalls...)
	f.mu.Unlock()
	if len(cleared) != 1 || cleared[0] != "dev-list-1" {
		t.Fatalf("clearTokenCalls = %v", cleared)
	}

	// Legacy server without /api/devices returns ErrDevicesListUnsupported.
	f.mu.Lock()
	f.devicesListEnabled = false
	f.mu.Unlock()
	if _, err := sess.ListDevices(ctx); !errors.Is(err, ErrDevicesListUnsupported) {
		t.Fatalf("ListDevices 404 err = %v, want ErrDevicesListUnsupported", err)
	}
}
