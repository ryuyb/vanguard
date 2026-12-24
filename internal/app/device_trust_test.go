package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"vanguard/internal/biounlock"
	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

// appDeviceTrustServer is a minimal multi-account Vaultwarden fake server
// supporting new-device OTP challenges, resend, knowndevice, auth-requests,
// clear-token, token exchange, and sync for UI integration tests.
type appDeviceTrustServer struct {
	t   *testing.T
	srv *httptest.Server

	mu sync.Mutex

	apiVersion    string
	featureStates map[string]bool

	accounts map[string]*appFakeAccount // email -> account
	byToken  map[string]*appFakeAccount // accessToken -> account

	requireNewDeviceOTP bool
	expectedNewDevice   string
	expiredNewDevice    string
	resendCalls         int
	clearTokenCalls     []string

	authRequests map[string]*appFakeAuthReq
	putCalls     int
	tokenARCalls map[string]int
}

type appFakeAccount struct {
	userID     string
	name       string
	email      string
	password   string
	kdf        crypto.KDFParams
	masterKey  []byte
	userKey    []byte
	wrappedKey string
	encPrivKey string
	pwHash     string
	access     string
	refresh    string
	knownDevs  map[string]bool
}

type appFakeAuthReq struct {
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

func newAppDeviceTrustServer(t *testing.T) *appDeviceTrustServer {
	t.Helper()
	s := &appDeviceTrustServer{
		t:            t,
		apiVersion:   "2026.6.0",
		accounts:     map[string]*appFakeAccount{},
		byToken:      map[string]*appFakeAccount{},
		authRequests: map[string]*appFakeAuthReq{},
		tokenARCalls: map[string]int{},
	}
	s.srv = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *appDeviceTrustServer) seedAccount(userID, name, email, password string) *appFakeAccount {
	s.t.Helper()
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, err := crypto.DeriveMasterKey(password, email, kdf)
	if err != nil {
		s.t.Fatal(err)
	}
	uk, err := crypto.NewUserKey()
	if err != nil {
		s.t.Fatal(err)
	}
	enc, mac := crypto.StretchMasterKey(mk)
	wrapped, err := crypto.EncryptBytes(uk, enc, mac)
	if err != nil {
		s.t.Fatal(err)
	}
	encPriv, _, err := crypto.NewAccountKeys(uk)
	if err != nil {
		s.t.Fatal(err)
	}
	acc := &appFakeAccount{
		userID:     userID,
		name:       name,
		email:      strings.ToLower(email),
		password:   password,
		kdf:        kdf,
		masterKey:  mk,
		userKey:    uk,
		wrappedKey: wrapped,
		encPrivKey: encPriv,
		pwHash:     crypto.MasterPasswordHash(mk, password),
		access:     "tok-" + userID,
		refresh:    "ref-" + userID,
		knownDevs:  map[string]bool{},
	}
	s.mu.Lock()
	s.accounts[acc.email] = acc
	s.byToken[acc.access] = acc
	s.mu.Unlock()
	return acc
}

func (s *appDeviceTrustServer) accountFromAuth(r *http.Request) *appFakeAccount {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byToken[tok]
}

func (s *appDeviceTrustServer) handle(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/config":
		s.mu.Lock()
		cfg := map[string]any{
			"version":       s.apiVersion,
			"featureStates": s.featureStates,
			"server":        map[string]any{"name": "Vaultwarden"},
			"environment": map[string]any{
				"api":           s.srv.URL + "/api",
				"identity":      s.srv.URL + "/identity",
				"notifications": s.srv.URL + "/notifications",
				"vault":         s.srv.URL,
			},
		}
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(cfg)

	case r.Method == http.MethodPost && r.URL.Path == "/identity/accounts/prelogin":
		var body struct {
			Email string `json:"email"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		acc := s.accounts[strings.ToLower(strings.TrimSpace(body.Email))]
		s.mu.Unlock()
		iters := 1000
		if acc != nil {
			iters = acc.kdf.Iterations
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"kdf": 0, "kdfIterations": iters})

	case r.Method == http.MethodPost && r.URL.Path == "/api/accounts/resend-new-device-otp":
		s.mu.Lock()
		s.resendCalls++
		s.mu.Unlock()
		w.WriteHeader(http.StatusOK)

	case r.Method == http.MethodGet && r.URL.Path == "/api/devices/knowndevice":
		devID := r.Header.Get("X-Device-Identifier")
		s.mu.Lock()
		known := false
		for _, acc := range s.accounts {
			if acc.knownDevs[devID] {
				known = true
				break
			}
		}
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(known)

	case (r.Method == http.MethodPut || r.Method == http.MethodPost) && strings.HasPrefix(r.URL.Path, "/api/devices/identifier/") && strings.HasSuffix(r.URL.Path, "/clear-token"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/devices/identifier/"), "/clear-token")
		s.mu.Lock()
		s.clearTokenCalls = append(s.clearTokenCalls, id)
		s.mu.Unlock()
		w.WriteHeader(http.StatusOK)

	case r.Method == http.MethodPost && r.URL.Path == "/api/auth-requests":
		var body struct {
			Email            string `json:"email"`
			PublicKey        string `json:"publicKey"`
			DeviceIdentifier string `json:"deviceIdentifier"`
			AccessCode       string `json:"accessCode"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		id := crypto.RandomID()
		rec := &appFakeAuthReq{
			ID:           id,
			Email:        strings.ToLower(body.Email),
			PublicKey:    body.PublicKey,
			DeviceID:     body.DeviceIdentifier,
			AccessCode:   body.AccessCode,
			CreationDate: time.Now().UTC(),
		}
		s.authRequests[id] = rec
		payload := s.wireAR(rec)
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(payload)

	case r.Method == http.MethodGet && (r.URL.Path == "/api/auth-requests/pending" || r.URL.Path == "/api/auth-requests"):
		acc := s.accountFromAuth(r)
		if acc == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		s.mu.Lock()
		items := make([]map[string]any, 0)
		for _, rec := range s.authRequests {
			if rec.Email != acc.email || !rec.ResponseDate.IsZero() {
				continue
			}
			items = append(items, s.wireAR(rec))
		}
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"data": items})

	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/auth-requests/") && strings.HasSuffix(r.URL.Path, "/response"):
		id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/auth-requests/"), "/response")
		code := r.URL.Query().Get("code")
		s.mu.Lock()
		rec, ok := s.authRequests[id]
		if !ok || rec.AccessCode != code {
			s.mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"AuthRequest doesn't exist"}`))
			return
		}
		payload := s.wireAR(rec)
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(payload)

	case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/auth-requests/"):
		acc := s.accountFromAuth(r)
		if acc == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, "/api/auth-requests/")
		var body struct {
			DeviceIdentifier   string  `json:"deviceIdentifier"`
			Key                string  `json:"key"`
			MasterPasswordHash *string `json:"masterPasswordHash"`
			RequestApproved    bool    `json:"requestApproved"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		s.mu.Lock()
		s.putCalls++
		rec, ok := s.authRequests[id]
		if !ok || rec.Email != acc.email || !rec.ResponseDate.IsZero() {
			s.mu.Unlock()
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"AuthRequest doesn't exist"}`))
			return
		}
		approved := body.RequestApproved
		rec.RequestApproved = &approved
		rec.ResponseDate = time.Now().UTC()
		if approved {
			rec.Key = body.Key
		} else {
			delete(s.authRequests, id)
		}
		payload := s.wireAR(rec)
		s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(payload)

	case r.Method == http.MethodPost && r.URL.Path == "/identity/connect/token":
		_ = r.ParseForm()
		email := strings.ToLower(strings.TrimSpace(r.FormValue("username")))
		devID := r.FormValue("deviceIdentifier")
		s.mu.Lock()
		acc := s.accounts[email]
		s.mu.Unlock()
		if acc == nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"invalid_username_or_password"}`))
			return
		}
		if arID := r.FormValue("authRequest"); arID != "" {
			s.mu.Lock()
			s.tokenARCalls[arID]++
			rec, ok := s.authRequests[arID]
			if !ok || rec.Email != acc.email || rec.AccessCode != r.FormValue("password") || rec.RequestApproved == nil || !*rec.RequestApproved || rec.Consumed {
				s.mu.Unlock()
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"message":"Auth request not found. Try again."}`))
				return
			}
			rec.Consumed = true
			acc.knownDevs[devID] = true
			s.mu.Unlock()
			s.writeToken(w, acc)
			return
		}
		if r.FormValue("password") != acc.pwHash {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"invalid_username_or_password"}`))
			return
		}
		s.mu.Lock()
		needND := s.requireNewDeviceOTP && !acc.knownDevs[devID]
		wantOTP := s.expectedNewDevice
		expOTP := s.expiredNewDevice
		s.mu.Unlock()
		if needND {
			otp := r.FormValue("newDeviceOtp")
			switch {
			case otp == "":
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"device_error","error_description":"new device verification required"}`))
				return
			case expOTP != "" && otp == expOTP:
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"device_error","error_description":"New device OTP expired"}`))
				return
			case otp != wantOTP:
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"device_error","error_description":"Invalid New Device OTP"}`))
				return
			default:
				s.mu.Lock()
				acc.knownDevs[devID] = true
				s.mu.Unlock()
			}
		}
		s.mu.Lock()
		acc.knownDevs[devID] = true
		s.mu.Unlock()
		s.writeToken(w, acc)

	case r.Method == http.MethodGet && r.URL.Path == "/api/sync":
		acc := s.accountFromAuth(r)
		if acc == nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"profile": map[string]any{
				"id":         acc.userID,
				"name":       acc.name,
				"email":      acc.email,
				"privateKey": acc.encPrivKey,
			},
			"folders": []any{},
			"ciphers": []any{},
		})

	default:
		http.NotFound(w, r)
	}
}

func (s *appDeviceTrustServer) wireAR(rec *appFakeAuthReq) map[string]any {
	var respDate any
	if !rec.ResponseDate.IsZero() {
		respDate = bitwarden.FormatWireTime(rec.ResponseDate)
	}
	var approved any
	if rec.RequestApproved != nil {
		approved = *rec.RequestApproved
	}
	return map[string]any{
		"id":                rec.ID,
		"publicKey":         rec.PublicKey,
		"requestDeviceType": "macOS Desktop",
		"requestIpAddress":  "10.0.0.42",
		"origin":            s.srv.URL,
		"key":               rec.Key,
		"creationDate":      bitwarden.FormatWireTime(rec.CreationDate),
		"responseDate":      respDate,
		"requestApproved":   approved,
	}
}

func (s *appDeviceTrustServer) writeToken(w http.ResponseWriter, acc *appFakeAccount) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"access_token":  acc.access,
		"refresh_token": acc.refresh,
		"expires_in":    3600,
		"token_type":    "Bearer",
		"Key":           acc.wrappedKey,
		"PrivateKey":    acc.encPrivKey,
		"Kdf":           acc.kdf.Type,
		"KdfIterations": acc.kdf.Iterations,
	})
}

func assertCleanUI(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u := tt.Untracked(); len(u) > 0 {
		t.Fatalf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Fatalf("static effects: %v", se)
	}
}

func TestAppNewDeviceEmailVerificationFlow(t *testing.T) {
	srv := newAppDeviceTrustServer(t)
	acc := srv.seedAccount("u-nd-1", "Alice", "alice@example.com", "CorrectHorse1!")
	srv.requireNewDeviceOTP = true
	srv.expectedNewDevice = "654321"
	srv.expiredNewDevice = "000000"

	store := newPersistStore(t.TempDir())
	a := newApp()
	a.online = true
	a.store = store
	a.deviceID = "dev-new-1"

	tt := ui.NewTester(a.view, 1080, 680)
	a.remoteSignIn(acc.email, acc.password, srv.srv.URL)
	waitScreen(t, tt, func() bool { return a.newDevice.Peek() != nil })
	tt.Frame()

	// Unknown device cannot enter the vault before verification completes.
	if a.screen.Peek() == screenVault || a.session != nil {
		t.Fatal("unknown device entered vault before email verification")
	}
	if !tt.HasText(locales.NewDeviceTitle()) {
		t.Fatalf("new device screen missing title: %q", tt.Texts())
	}

	// Resend verification code works without creating a session.
	if err := tt.Click(locales.NewDeviceResend()); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool {
		p := a.newDevice.Peek()
		return p != nil && p.Resent && !a.newDeviceSending.Peek()
	})
	srv.mu.Lock()
	resends := srv.resendCalls
	srv.mu.Unlock()
	if resends != 1 {
		t.Fatalf("resendCalls = %d, want 1", resends)
	}

	// Expired code is refused and leaves zero trusted-device files on disk.
	a.submitNewDeviceCode("000000")
	waitScreen(t, tt, func() bool { return !a.loggingIn.Peek() && a.authErr.Peek() != "" })
	if a.screen.Peek() == screenVault || a.session != nil {
		t.Fatal("expired OTP created a session")
	}
	if _, err := os.Stat(store.deviceTrustPath()); !os.IsNotExist(err) {
		t.Fatalf("expired OTP left device-trust.json behind: %v", err)
	}

	// Cancelling clears pending password and leaves zero trusted-device files.
	if err := tt.Click(locales.NewDeviceBack()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.newDevice.Peek() != nil || a.screen.Peek() != screenLogin {
		t.Fatal("cancel did not return cleanly to login screen")
	}
	if _, err := os.Stat(store.deviceTrustPath()); !os.IsNotExist(err) {
		t.Fatalf("cancelled new-device flow left device-trust.json behind: %v", err)
	}

	// Restart sign-in and submit valid OTP -> enters vault and persists 0600 device-trust.json.
	a.remoteSignIn(acc.email, acc.password, srv.srv.URL)
	waitScreen(t, tt, func() bool { return a.newDevice.Peek() != nil })
	a.submitNewDeviceCode("654321")
	waitScreen(t, tt, func() bool { return a.screen.Peek() == screenVault })
	tt.Frame()

	info, err := os.Stat(store.deviceTrustPath())
	if err != nil {
		t.Fatalf("expected device-trust.json after verified login: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("device-trust.json mode = %o, want 0600", info.Mode().Perm())
	}
	raw, _ := os.ReadFile(store.deviceTrustPath())
	if strings.Contains(string(raw), acc.password) || strings.Contains(string(raw), "email_otp") {
		t.Fatal("device-trust.json leaked plaintext secrets or unencrypted payload")
	}
	assertCleanUI(t, tt)
}

func TestAppDeviceLoginRequesterApproveDenyCancelTimeout(t *testing.T) {
	srv := newAppDeviceTrustServer(t)
	acc := srv.seedAccount("u-dl-1", "Bob", "bob@example.com", "BobMasterPass1!")
	acc.knownDevs["dev-approver"] = true
	approverSess, err := bitwarden.OpenSessionWithDevice(context.Background(), srv.srv.URL, acc.email, acc.password, "dev-approver")
	if err != nil {
		t.Fatal(err)
	}

	// 1) Approve flow.
	store := newPersistStore(t.TempDir())
	a := newApp()
	a.online = true
	a.store = store
	a.deviceID = "dev-req-1"
	a.deviceLoginPollInterval = 20 * time.Millisecond
	a.deviceLoginTimeout = 5 * time.Second
	tt := ui.NewTester(a.view, 1080, 680)

	a.startDeviceLogin(acc.email, srv.srv.URL)
	waitScreen(t, tt, func() bool {
		p := a.deviceLogin.Peek()
		return p != nil && p.Status == deviceLoginWaiting && p.FingerprintPhrase != ""
	})
	tt.Frame()
	phrase := a.deviceLogin.Peek().FingerprintPhrase
	if !tt.HasText(phrase) || !tt.HasText(acc.email) {
		t.Fatalf("requester view missing phrase or email: %q", tt.Texts())
	}

	reqs, err := approverSess.PendingAuthRequests(context.Background())
	if err != nil || len(reqs) != 1 || reqs[0].FingerprintPhrase != phrase {
		t.Fatalf("approver PendingAuthRequests = (%+v, %v), want phrase %q", reqs, err, phrase)
	}
	if err := approverSess.ApproveAuthRequest(context.Background(), reqs[0]); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, tt, func() bool { return a.screen.Peek() == screenVault && a.deviceLogin.Peek() == nil })
	tt.Frame()
	if a.session == nil || a.session.Locked() {
		t.Fatal("approved device login did not open unlocked session")
	}
	assertCleanUI(t, tt)

	// 2) Deny flow: explicit rejection, no session created.
	aDeny := newApp()
	aDeny.online = true
	aDeny.deviceID = "dev-req-2"
	aDeny.deviceLoginPollInterval = 20 * time.Millisecond
	aDeny.deviceLoginTimeout = 5 * time.Second
	ttDeny := ui.NewTester(aDeny.view, 1080, 680)

	aDeny.startDeviceLogin(acc.email, srv.srv.URL)
	waitScreen(t, ttDeny, func() bool {
		p := aDeny.deviceLogin.Peek()
		return p != nil && p.Status == deviceLoginWaiting
	})
	reqID := aDeny.deviceLogin.Peek().RequestID
	if err := approverSess.DenyAuthRequest(context.Background(), reqID); err != nil {
		t.Fatal(err)
	}
	waitScreen(t, ttDeny, func() bool {
		p := aDeny.deviceLogin.Peek()
		return p != nil && p.Status == deviceLoginDenied
	})
	ttDeny.Frame()
	if aDeny.session != nil || aDeny.screen.Peek() == screenVault {
		t.Fatal("denied device login unexpectedly created a session")
	}
	if !ttDeny.HasText(locales.DeviceLoginDenied()) {
		t.Fatalf("missing denial message: %q", ttDeny.Texts())
	}
	assertCleanUI(t, ttDeny)

	// 3) Cancel flow: cancels immediately, no session created.
	aCancel := newApp()
	aCancel.online = true
	aCancel.deviceID = "dev-req-3"
	aCancel.deviceLoginPollInterval = 50 * time.Millisecond
	aCancel.deviceLoginTimeout = 5 * time.Second
	ttCancel := ui.NewTester(aCancel.view, 1080, 680)
	aCancel.startDeviceLogin(acc.email, srv.srv.URL)
	waitScreen(t, ttCancel, func() bool {
		p := aCancel.deviceLogin.Peek()
		return p != nil && p.Status == deviceLoginWaiting
	})
	if err := ttCancel.Click(locales.DeviceLoginCancel()); err != nil {
		t.Fatal(err)
	}
	ttCancel.Frame()
	if aCancel.deviceLogin.Peek() != nil || aCancel.session != nil {
		t.Fatal("cancel did not clear pending device login")
	}

	// 4) Timeout flow: expires cleanly, no session created.
	aExp := newApp()
	aExp.online = true
	aExp.deviceID = "dev-req-4"
	aExp.deviceLoginPollInterval = 20 * time.Millisecond
	aExp.deviceLoginTimeout = 60 * time.Millisecond
	ttExp := ui.NewTester(aExp.view, 1080, 680)
	aExp.startDeviceLogin(acc.email, srv.srv.URL)
	waitScreen(t, ttExp, func() bool {
		p := aExp.deviceLogin.Peek()
		return p != nil && p.Status == deviceLoginExpired
	})
	ttExp.Frame()
	if aExp.session != nil || aExp.screen.Peek() == screenVault {
		t.Fatal("timed-out device login created a session")
	}
	if !ttExp.HasText(locales.DeviceLoginExpired()) {
		t.Fatalf("missing timeout message: %q", ttExp.Texts())
	}
	assertCleanUI(t, ttExp)
}

type fakeApprovalBio struct {
	authErr error
	called  int
}

func (b *fakeApprovalBio) Status() (biounlock.Status, error) {
	return biounlock.Status{Available: true}, nil
}
func (b *fakeApprovalBio) Enroll(context.Context, []byte, []byte, []byte, string) (biounlock.Blob, error) {
	return biounlock.Blob{}, nil
}
func (b *fakeApprovalBio) Unlock(context.Context, biounlock.Blob, []byte, []byte, string) ([]byte, error) {
	return nil, nil
}
func (b *fakeApprovalBio) Authenticate(context.Context, string) error {
	b.called++
	return b.authErr
}

func TestAppAuthApprovalReverifyLockRaceAndMultiAccountCleanup(t *testing.T) {
	srv := newAppDeviceTrustServer(t)
	accA := srv.seedAccount("u-a", "Account A", "a@example.com", "PasswordAlpha1!")
	accB := srv.seedAccount("u-b", "Account B", "b@example.com", "PasswordBeta2!")

	store := newPersistStore(t.TempDir())
	a := newApp()
	a.online = true
	a.store = store
	a.deviceID = "dev-multi-approver"
	bio := &fakeApprovalBio{}
	a.bio = bio

	sessA, err := bitwarden.OpenSessionWithDevice(context.Background(), srv.srv.URL, accA.email, accA.password, a.deviceID)
	if err != nil {
		t.Fatal(err)
	}
	vA, err := sessA.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sessB, err := bitwarden.OpenSessionWithDevice(context.Background(), srv.srv.URL, accB.email, accB.password, a.deviceID)
	if err != nil {
		t.Fatal(err)
	}
	vB, err := sessB.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	tt := ui.NewTester(a.view, 1080, 680)
	a.openRemoteSession(sessA, vA)
	a.saveAccountDeviceTrust(a.slotForSession(sessA), sessA, "email_otp")
	a.addAccountOpen.Set(true)
	a.openRemoteSession(sessB, vB)
	a.saveAccountDeviceTrust(a.slotForSession(sessB), sessB, "email_otp")
	a.addAccountOpen.Set(false)
	tt.Frame()

	slA := a.slotForSession(sessA)
	slB := a.slotForSession(sessB)
	if slA == nil || slB == nil {
		t.Fatal("missing multi-account slots")
	}

	// Create 2 concurrent requests: one for Account A, one for Account B.
	reqA, err := bitwarden.StartDeviceLogin(context.Background(), srv.srv.URL, accA.email, "dev-other-a", bitwarden.TransportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer reqA.Cancel()
	reqB, err := bitwarden.StartDeviceLogin(context.Background(), srv.srv.URL, accB.email, "dev-other-b", bitwarden.TransportOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer reqB.Cancel()

	// Route push to Account A and Account B independently. Each push fetches
	// asynchronously, so wait for Account A's dialog before pushing Account B:
	// the first request to arrive is the one the dialog opens with.
	a.handleSlotAuthRequestPush(slA)
	waitScreen(t, tt, func() bool {
		cur := a.authApprovalActive.Peek()
		return cur != nil && cur.SlotID == slA.ID
	})
	a.handleSlotAuthRequestPush(slB)
	waitScreen(t, tt, func() bool {
		return a.authApprovalTotal.Peek() == 2 && a.authApprovalActive.Peek() != nil
	})
	tt.Frame()

	// Approval dialog shows Account A's details & exact matching code.
	active := a.authApprovalActive.Peek()
	if active.SlotID != slA.ID || active.Request.FingerprintPhrase != reqA.FingerprintPhrase {
		t.Fatalf("active approval = (%q, %q), want (%q, %q)", active.SlotID, active.Request.FingerprintPhrase, slA.ID, reqA.FingerprintPhrase)
	}
	if !tt.HasText(reqA.FingerprintPhrase) || !tt.HasText(accA.email) || !tt.HasText("macOS Desktop") {
		t.Fatalf("approval dialog missing required fields: %q", tt.Texts())
	}

	// Wrong master password for Account A (e.g. Account B's password!) is rejected locally with ZERO PUT calls.
	a.authApprovalPassword.Set(accB.password)
	a.approveActiveAuthRequestWithPassword()
	waitScreen(t, tt, func() bool { return !a.authApprovalBusy.Peek() && a.authApprovalErr.Peek() != "" })
	srv.mu.Lock()
	putsAfterWrong := srv.putCalls
	srv.mu.Unlock()
	if putsAfterWrong != 0 {
		t.Fatalf("wrong re-verification password still sent %d PUT calls", putsAfterWrong)
	}

	// Correct master password approves Account A's request and advances queue to Account B!
	a.authApprovalPassword.Set(accA.password)
	a.approveActiveAuthRequestWithPassword()
	waitScreen(t, tt, func() bool {
		cur := a.authApprovalActive.Peek()
		return cur != nil && cur.SlotID == slB.ID && !a.authApprovalBusy.Peek()
	})
	stA, _, err := reqA.Poll(context.Background())
	if err != nil || stA != bitwarden.AuthRequestApproved {
		t.Fatalf("reqA status after approval = (%v, %v), want Approved", stA, err)
	}

	// Lock Account B while its approval dialog is open -> dialog closes, cannot approve while locked!
	a.lockSlot(slB)
	tt.Frame()
	if a.authApprovalActive.Peek() != nil || a.authApprovalTotal.Peek() != 0 {
		t.Fatalf("locking Account B left approval dialog open: active=%v total=%d", a.authApprovalActive.Peek(), a.authApprovalTotal.Peek())
	}
	// Push event to locked Account B is ignored completely.
	a.handleSlotAuthRequestPush(slB)
	drainPosted()
	if a.authApprovalActive.Peek() != nil {
		t.Fatal("locked Account B opened approval dialog on push")
	}

	// Unlock Account B, refresh pending requests, and approve via Touch ID re-verification.
	if !a.unlockSlot(slB, accB.password) {
		t.Fatal("failed to unlock Account B")
	}
	slB.BioCanUnlock.Set(true)
	a.handleSlotAuthRequestPush(slB)
	waitScreen(t, tt, func() bool {
		cur := a.authApprovalActive.Peek()
		return cur != nil && cur.SlotID == slB.ID
	})
	a.approveActiveAuthRequestWithTouchID()
	waitScreen(t, tt, func() bool { return a.authApprovalActive.Peek() == nil && !a.authApprovalBusy.Peek() })
	if bio.called != 1 {
		t.Fatalf("Touch ID re-verification called %d times, want 1", bio.called)
	}
	stB, _, err := reqB.Poll(context.Background())
	if err != nil || stB != bitwarden.AuthRequestApproved {
		t.Fatalf("reqB status after Touch ID approval = (%v, %v), want Approved", stB, err)
	}

	// Multi-account sign-out isolation: signing out Account A deletes ONLY Account A's
	// device-trust.json and calls ClearDeviceToken, leaving Account B's trust intact.
	pathA := store.deviceTrustPathFor(slA.ID, slA.LegacyRoot)
	pathB := store.deviceTrustPathFor(slB.ID, slB.LegacyRoot)
	if _, err := os.Stat(pathA); err != nil {
		t.Fatalf("missing Account A device-trust.json before sign-out: %v", err)
	}
	if _, err := os.Stat(pathB); err != nil {
		t.Fatalf("missing Account B device-trust.json before sign-out: %v", err)
	}

	a.signOutSlot(slA)
	tt.Frame()
	if _, err := os.Stat(pathA); !os.IsNotExist(err) {
		t.Fatalf("Account A device-trust.json survived sign-out: %v", err)
	}
	if _, err := os.Stat(pathB); err != nil {
		t.Fatalf("signing out Account A disturbed Account B device-trust.json: %v", err)
	}
	if !slB.DeviceTrusted.Peek() {
		t.Fatal("signing out Account A cleared Account B DeviceTrusted state")
	}
	// Wait briefly for async ClearDeviceToken call.
	deadline := time.Now().Add(2 * time.Second)
	for {
		srv.mu.Lock()
		n := len(srv.clearTokenCalls)
		srv.mu.Unlock()
		if n > 0 || time.Now().After(deadline) {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	srv.mu.Lock()
	clearCalls := len(srv.clearTokenCalls)
	srv.mu.Unlock()
	if clearCalls == 0 {
		t.Fatal("sign-out did not call ClearDeviceToken on server")
	}

	// Explicit trust revocation on Account B clears Account B's device-trust.json
	// AND its 2FA TrustedDevices entry.
	a.saveTrustedDevice(srv.srv.URL, accB.email, "sealed-2fa-token-b", accB.wrappedKey)
	a.revokeSlotDeviceTrust(slB)
	tt.Frame()
	if _, err := os.Stat(pathB); !os.IsNotExist(err) {
		t.Fatalf("revoking trust did not delete Account B device-trust.json: %v", err)
	}
	if slB.DeviceTrusted.Peek() {
		t.Fatal("revoking trust left DeviceTrusted true")
	}
	if _, ok := a.loadTrustedDevice(srv.srv.URL, accB.email); ok {
		t.Fatal("revoking trust left 2FA TrustedDevices entry behind")
	}
	assertCleanUI(t, tt)
}
