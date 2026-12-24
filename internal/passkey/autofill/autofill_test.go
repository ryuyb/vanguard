package autofill

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"vanguard/internal/passkey"
	"vanguard/internal/vault"
	"vanguard/internal/webauthn"
)

type fakeEnv struct {
	mu            sync.Mutex
	locked        bool
	authorizeErr  error
	logins        []Login
	events        []string
	loginsLocked  bool
	saveErr       error
	counterErr    error
	savedCipherID string
	saved         []vault.Passkey
	counters      []uint32
}

func (f *fakeEnv) Locked() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.locked
}

func (f *fakeEnv) Authorize(context.Context, string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, "authorize")
	if f.authorizeErr != nil {
		return f.authorizeErr
	}
	if f.locked {
		f.locked = false
	}
	return nil
}

func (f *fakeEnv) Logins(context.Context) ([]Login, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, "logins")
	if f.locked {
		f.loginsLocked = true
	}
	out := make([]Login, len(f.logins))
	for i := range f.logins {
		out[i] = f.logins[i]
		out[i].Passkeys = make([]vault.Passkey, len(f.logins[i].Passkeys))
		for j := range f.logins[i].Passkeys {
			out[i].Passkeys[j] = f.logins[i].Passkeys[j].Clone()
		}
	}
	return out, nil
}

func (f *fakeEnv) SavePasskey(_ context.Context, cipherID string, p vault.Passkey) (vault.Passkey, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return vault.Passkey{}, f.saveErr
	}
	f.savedCipherID = cipherID
	f.saved = append(f.saved, p)
	return p, nil
}

func (f *fakeEnv) UpdatePasskeyCounter(_ context.Context, _ string, p vault.Passkey, counter uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.counterErr != nil {
		return f.counterErr
	}
	f.counters = append(f.counters, counter)
	for i := range f.logins {
		for j := range f.logins[i].Passkeys {
			if f.logins[i].Passkeys[j].CredentialID == p.CredentialID {
				f.logins[i].Passkeys[j].Counter = counter
			}
		}
	}
	return nil
}

func makePasskey(t *testing.T, rpID, username string, discoverable bool) (vault.Passkey, []byte) {
	t.Helper()
	reg, err := passkey.Create(passkey.CreateOptions{
		RPID: rpID, Origin: "https://" + rpID, Challenge: bytes.Repeat([]byte{1}, 32),
		UserName: username, UserDisplayName: username, RPName: "Site",
		UserVerified: true, Discoverable: discoverable,
		Now: time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("create passkey: %v", err)
	}
	return reg.Passkey, reg.PublicKeySPKI
}

func clientDataHashFor(t *testing.T, origin string) (hash []byte, cd []byte) {
	t.Helper()
	cd, err := webauthn.ClientDataJSON("webauthn.get", bytes.Repeat([]byte{9}, 32), origin)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(cd)
	return sum[:], cd
}

func TestLockedAssertionAuthorizesBeforeDecrypt(t *testing.T) {
	p, spki := makePasskey(t, "example.com", "avery", true)
	env := &fakeEnv{
		locked: true,
		logins: []Login{{CipherID: "c-1", Name: "Example", UserName: "avery", Passkeys: []vault.Passkey{p}}},
	}
	svc := NewService(env)
	hash, cd := clientDataHashFor(t, "https://example.com")
	resp, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, AllowCredentials: [][]byte{mustParseID(t, p.CredentialID)},
	})
	if err != nil {
		t.Fatalf("Assert: %v", err)
	}
	if env.loginsLocked {
		t.Fatal("Logins called while locked before authorization")
	}
	if len(env.events) < 2 || env.events[0] != "authorize" || env.events[1] != "logins" {
		t.Fatalf("events = %v, want authorize before logins", env.events)
	}
	// The assertion verifies as a normal WebAuthn assertion with UV set by
	// the local authorization.
	if _, err := webauthn.VerifyAssertion(webauthn.Assertion{
		CredentialID: resp.CredentialID, UserHandle: resp.UserHandle,
		AuthenticatorData: resp.AuthenticatorData, Signature: resp.Signature, ClientDataJSON: cd,
	}, webauthn.VerifyAssertionOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: bytes.Repeat([]byte{9}, 32),
		AllowCredentials: [][]byte{mustParseID(t, p.CredentialID)}, StoredSignCount: 0, PublicKeySPKI: spki,
	}); err != nil {
		t.Fatalf("VerifyAssertion: %v", err)
	}
	if !bytes.Equal(resp.CredentialID, mustParseID(t, p.CredentialID)) {
		t.Fatal("credential ID mismatch")
	}
	if resp.RPID != "example.com" {
		t.Fatalf("rpID = %q", resp.RPID)
	}
}

func TestLockedAssertionCanceledDoesNotDecrypt(t *testing.T) {
	p, _ := makePasskey(t, "example.com", "avery", true)
	for _, tc := range []struct {
		name string
		err  error
		want error
	}{
		{"canceled", ErrUserCanceled, ErrUserCanceled},
		{"unavailable", ErrAuthUnavailable, ErrAuthUnavailable},
		{"failed", ErrAuthFailed, ErrAuthFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := &fakeEnv{
				locked: true, authorizeErr: tc.err,
				logins: []Login{{CipherID: "c-1", Passkeys: []vault.Passkey{p}}},
			}
			svc := NewService(env)
			hash, _ := clientDataHashFor(t, "https://example.com")
			_, err := svc.Assert(context.Background(), AssertionRequest{
				RPID: "example.com", ClientDataHash: hash, AllowCredentials: [][]byte{mustParseID(t, p.CredentialID)},
			})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if env.loginsLocked || len(env.events) != 1 {
				t.Fatalf("decrypted despite auth failure: events=%v loginsLocked=%v", env.events, env.loginsLocked)
			}
		})
	}
}

func TestAssertionWithoutUI(t *testing.T) {
	p, _ := makePasskey(t, "example.com", "avery", true)
	hash, _ := clientDataHashFor(t, "https://example.com")

	// Locked: no silent assertion, no decryption.
	env := &fakeEnv{locked: true, logins: []Login{{CipherID: "c-1", Passkeys: []vault.Passkey{p}}}}
	svc := NewService(env)
	if _, err := svc.AssertionWithoutUI(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, AllowCredentials: [][]byte{mustParseID(t, p.CredentialID)},
	}); !errors.Is(err, ErrUserInteractionRequired) {
		t.Fatalf("locked without UI err = %v", err)
	}
	if env.loginsLocked || len(env.events) != 0 {
		t.Fatalf("withoutUI touched authorizer/logins: %v", env.events)
	}
	if code := SystemErrorCode(ErrUserInteractionRequired); code != "userInteractionRequired" {
		t.Fatalf("code = %q", code)
	}

	// Unlocked with UV required: interaction required before decrypt.
	env = &fakeEnv{logins: []Login{{CipherID: "c-1", Passkeys: []vault.Passkey{p}}}}
	svc = NewService(env)
	if _, err := svc.AssertionWithoutUI(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationRequired,
		AllowCredentials: [][]byte{mustParseID(t, p.CredentialID)},
	}); !errors.Is(err, ErrUserInteractionRequired) {
		t.Fatalf("required UV without UI err = %v", err)
	}
	if len(env.events) != 0 {
		t.Fatalf("decrypted before interaction: %v", env.events)
	}

	// Reprompt login requires UI.
	env = &fakeEnv{logins: []Login{{CipherID: "c-1", RequireUserVerification: true, Passkeys: []vault.Passkey{p}}}}
	svc = NewService(env)
	if _, err := svc.AssertionWithoutUI(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, AllowCredentials: [][]byte{mustParseID(t, p.CredentialID)},
	}); !errors.Is(err, ErrUserInteractionRequired) {
		t.Fatalf("reprompt err = %v", err)
	}

	// Unlocked, no special verification: works silently.
	env = &fakeEnv{logins: []Login{{CipherID: "c-1", Passkeys: []vault.Passkey{p}}}}
	svc = NewService(env)
	resp, err := svc.AssertionWithoutUI(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, AllowCredentials: [][]byte{mustParseID(t, p.CredentialID)},
	})
	if err != nil {
		t.Fatalf("unlocked without UI: %v", err)
	}
	if len(env.events) < 1 {
		t.Fatalf("events = %v, want logins", env.events)
	}
	for _, e := range env.events {
		if e != "logins" {
			t.Fatalf("unlocked silent assertion called %q: %v", e, env.events)
		}
	}
	if len(resp.Signature) == 0 {
		t.Fatal("missing signature")
	}
}

func TestAssertionMatchingAndSelection(t *testing.T) {
	p1, _ := makePasskey(t, "example.com", "one", true)
	p2, _ := makePasskey(t, "example.com", "two", true)
	nonDiscoverable, _ := makePasskey(t, "example.com", "hidden", false)
	otherRP, _ := makePasskey(t, "other.example.org", "other", true)
	env := &fakeEnv{logins: []Login{
		{CipherID: "c-1", Name: "Example", Passkeys: []vault.Passkey{p1, nonDiscoverable}},
		{CipherID: "c-2", Name: "Example Two", Passkeys: []vault.Passkey{p2}},
		{CipherID: "c-3", Name: "Other", Passkeys: []vault.Passkey{otherRP}},
	}}
	svc := NewService(env)
	hash, _ := clientDataHashFor(t, "https://example.com")

	// Discovery offers discoverable credentials of this RP only.
	cands, err := svc.ListCandidates(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationDiscouraged,
	})
	if err != nil {
		t.Fatalf("ListCandidates: %v", err)
	}
	if len(cands) != 2 || cands[0].Passkey.CredentialID == nonDiscoverable.CredentialID || cands[1].Passkey.CredentialID == nonDiscoverable.CredentialID {
		t.Fatalf("candidates = %+v", cands)
	}

	// Ambiguous selection asks the user to choose.
	if _, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationDiscouraged,
	}); !errors.Is(err, ErrUserSelectionRequired) {
		t.Fatalf("ambiguous err = %v", err)
	}
	if _, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationDiscouraged, CipherID: "c-2",
	}); err != nil {
		t.Fatalf("selected cipher: %v", err)
	}

	// The non-discoverable credential is still usable when explicitly allowed.
	if _, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationDiscouraged,
		AllowCredentials: [][]byte{mustParseID(t, nonDiscoverable.CredentialID)},
	}); err != nil {
		t.Fatalf("allowed non-discoverable: %v", err)
	}

	// Wrong RP, wrong allow list, and a credential outside the allow list.
	if _, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "nope.example.com", ClientDataHash: hash, UserVerification: UserVerificationDiscouraged,
	}); !errors.Is(err, webauthn.ErrCredentialNotFound) {
		t.Fatalf("wrong RP err = %v", err)
	}
	if _, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationDiscouraged,
		AllowCredentials: [][]byte{mustParseID(t, p1.CredentialID)},
	}); err != nil {
		// Exactly one allowed credential is fine.
		t.Fatalf("single allow list: %v", err)
	}
	if _, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationDiscouraged,
		AllowCredentials: [][]byte{mustParseID(t, otherRP.CredentialID)},
	}); !errors.Is(err, webauthn.ErrCredentialNotFound) {
		t.Fatalf("subject mismatch err = %v", err)
	}

	// User handle mismatch for an explicit credential.
	badHandle := AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationDiscouraged,
		CredentialID: mustParseID(t, p1.CredentialID), UserHandle: []byte("not-the-handle"),
	}
	if _, err := svc.Assert(context.Background(), badHandle); !errors.Is(err, webauthn.ErrUserHandleMismatch) {
		t.Fatalf("handle mismatch err = %v", err)
	}
}

func TestRepromptRequiresFreshAuthorization(t *testing.T) {
	p, _ := makePasskey(t, "example.com", "avery", true)
	env := &fakeEnv{
		logins: []Login{{CipherID: "c-1", RequireUserVerification: true, Passkeys: []vault.Passkey{p}}},
	}
	svc := NewService(env)
	now := time.Date(2026, 12, 24, 1, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return now }
	hash, _ := clientDataHashFor(t, "https://example.com")
	// Warm the authorization cache with an earlier request.
	svc.mu.Lock()
	svc.lastAuth = now
	svc.mu.Unlock()
	env.events = nil
	if _, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationDiscouraged,
		AllowCredentials: [][]byte{mustParseID(t, p.CredentialID)},
	}); err != nil {
		t.Fatalf("Assert with reprompt: %v", err)
	}
	authorized := 0
	for _, e := range env.events {
		if e == "authorize" {
			authorized++
		}
	}
	if authorized != 1 || env.events[0] != "logins" {
		t.Fatalf("reprompt did not force fresh authorization: %v", env.events)
	}
}

func TestRegistrationFlow(t *testing.T) {
	existing, _ := makePasskey(t, "example.com", "avery", true)
	env := &fakeEnv{
		locked: true,
		logins: []Login{{CipherID: "c-1", Name: "Example", UserName: "avery", Passkeys: []vault.Passkey{existing}}},
	}
	svc := NewService(env)
	hash, _ := clientDataHashFor(t, "https://example.com")
	// The hash is only used as a length/identity check by the none
	// attestation; the registration response reflects it back.
	resp, err := svc.Register(context.Background(), RegistrationRequest{
		RPID: "example.com", ClientDataHash: hash, CipherID: "c-1",
		RPName: "Example", UserName: "new-user", UserDisplayName: "New User",
		UserHandle: []byte("user-handle"), SupportedAlgorithms: []int64{webauthn.AlgES384, webauthn.AlgES256},
		UserVerification: UserVerificationRequired,
	})
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if env.loginsLocked || len(env.events) < 2 || env.events[0] != "authorize" {
		t.Fatalf("register order: %v locked=%v", env.events, env.loginsLocked)
	}
	if env.savedCipherID != "c-1" || len(env.saved) != 1 {
		t.Fatalf("saved = %q %d", env.savedCipherID, len(env.saved))
	}
	p := env.saved[0]
	if p.RpID != "example.com" || p.UserName != "new-user" || p.UserDisplayName != "New User" ||
		!p.Discoverable || p.Counter != 0 || p.KeyCurve != "P-256" || p.KeyType != "public-key" {
		t.Fatalf("stored passkey = %+v", p)
	}
	if p.RpName != "Example" || p.UserHandle != webauthn.EncodeBase64URL([]byte("user-handle")) {
		t.Fatalf("stored labels = %+v", p)
	}
	if !bytes.Equal(resp.CredentialID, mustParseID(t, p.CredentialID)) {
		t.Fatal("response credential ID does not match stored passkey")
	}
	if !bytes.Equal(resp.ClientDataHash, hash) || resp.RPID != "example.com" {
		t.Fatalf("response meta = %+v", resp)
	}
	// The attestation is present and the credential ID matches the stored
	// passkey; the system supplies clientDataJSON separately from the hash.
	if len(resp.AttestationObject) == 0 {
		t.Fatal("missing attestation")
	}
}

func TestRegistrationRejectsExcludedAndUnsupported(t *testing.T) {
	existing, _ := makePasskey(t, "example.com", "avery", true)
	hash, _ := clientDataHashFor(t, "https://example.com")
	env := &fakeEnv{logins: []Login{{CipherID: "c-1", Name: "Example", UserName: "avery", Passkeys: []vault.Passkey{existing}}}}
	svc := NewService(env)
	_, err := svc.Register(context.Background(), RegistrationRequest{
		RPID: "example.com", ClientDataHash: hash, CipherID: "c-1",
		UserHandle: []byte("u"), SupportedAlgorithms: []int64{webauthn.AlgES256},
		ExcludedCredentials: [][]byte{mustParseID(t, existing.CredentialID)},
	})
	if !errors.Is(err, webauthn.ErrCredentialExcluded) {
		t.Fatalf("excluded err = %v", err)
	}
	if code := SystemErrorCode(err); code != "matchedExcludedCredential" {
		t.Fatalf("code = %q", code)
	}
	if len(env.saved) != 0 {
		t.Fatal("saved an excluded credential")
	}

	_, err = svc.Register(context.Background(), RegistrationRequest{
		RPID: "example.com", ClientDataHash: hash, CipherID: "c-1", UserHandle: []byte("u"),
		SupportedAlgorithms: []int64{-999},
	})
	if !errors.Is(err, webauthn.ErrUnsupportedAlgorithm) {
		t.Fatalf("unsupported alg err = %v", err)
	}
	if code := SystemErrorCode(err); code != "notSupported" {
		t.Fatalf("code = %q", code)
	}

	_, err = svc.Register(context.Background(), RegistrationRequest{
		RPID: "example.com", ClientDataHash: hash, CipherID: "missing", UserHandle: []byte("u"),
	})
	if !errors.Is(err, webauthn.ErrCredentialNotFound) {
		t.Fatalf("missing login err = %v", err)
	}

	// The selected login must not be trashed.
	env.logins[0].Deleted = true
	_, err = svc.Register(context.Background(), RegistrationRequest{
		RPID: "example.com", ClientDataHash: hash, CipherID: "c-1", UserHandle: []byte("u"),
	})
	if !errors.Is(err, webauthn.ErrCredentialNotFound) {
		t.Fatalf("deleted login err = %v", err)
	}
}

func TestRegistrationSelectsLoginWithoutRecordID(t *testing.T) {
	hash, _ := clientDataHashFor(t, "https://example.com")
	env := &fakeEnv{logins: []Login{
		{CipherID: "c-1", Name: "Example", UserName: "avery@example.com"},
		{CipherID: "c-2", Name: "Other", UserName: "other@example.com"},
	}}
	svc := NewService(env)
	// Exactly one login has the requested account name: no UI selection.
	resp, err := svc.Register(context.Background(), RegistrationRequest{
		RPID: "example.com", ClientDataHash: hash, UserName: "avery@example.com",
		UserHandle: []byte("u"), UserVerification: UserVerificationDiscouraged,
	})
	if err != nil {
		t.Fatalf("Register by username: %v", err)
	}
	if env.savedCipherID != "c-1" || len(resp.CredentialID) != 16 {
		t.Fatalf("saved cipher = %q, credential = %x", env.savedCipherID, resp.CredentialID)
	}
	// Two logins share the name: the user must choose one.
	env2 := &fakeEnv{logins: []Login{
		{CipherID: "c-1", UserName: "avery@example.com"},
		{CipherID: "c-2", UserName: "avery@example.com"},
	}}
	svc2 := NewService(env2)
	if _, err := svc2.Register(context.Background(), RegistrationRequest{
		RPID: "example.com", ClientDataHash: hash, UserName: "avery@example.com",
		UserHandle: []byte("u"), UserVerification: UserVerificationDiscouraged,
	}); !errors.Is(err, ErrUserSelectionRequired) {
		t.Fatalf("ambiguous registration err = %v", err)
	}
	if len(env2.saved) != 0 {
		t.Fatal("saved without a unique login")
	}
	if code := SystemErrorCode(ErrUserSelectionRequired); code != "userInteractionRequired" {
		t.Fatalf("code = %q", code)
	}
}

func TestRegistrationPreferredUVUnavailableContinues(t *testing.T) {
	env := &fakeEnv{authorizeErr: ErrAuthUnavailable, logins: []Login{{CipherID: "c-1", Name: "Example"}}}
	svc := NewService(env)
	hash, _ := clientDataHashFor(t, "https://example.com")
	if _, err := svc.Register(context.Background(), RegistrationRequest{
		RPID: "example.com", ClientDataHash: hash, CipherID: "c-1", UserHandle: []byte("u"),
		UserVerification: UserVerificationPreferred,
	}); err != nil {
		t.Fatalf("preferred UV unavailable should continue: %v", err)
	}
	if len(env.saved) != 1 {
		t.Fatal("passkey not saved")
	}
	// Required UV unavailable fails.
	env2 := &fakeEnv{authorizeErr: ErrAuthUnavailable, logins: []Login{{CipherID: "c-1", Name: "Example"}}}
	svc2 := NewService(env2)
	_, err := svc2.Register(context.Background(), RegistrationRequest{
		RPID: "example.com", ClientDataHash: hash, CipherID: "c-1", UserHandle: []byte("u"),
		UserVerification: UserVerificationRequired,
	})
	if !errors.Is(err, webauthn.ErrUserVerificationRequired) {
		t.Fatalf("required UV unavailable err = %v", err)
	}
	if len(env2.saved) != 0 {
		t.Fatal("saved despite required UV failure")
	}
}

func TestCounterPersistedBeforeReturningAssertion(t *testing.T) {
	p, _ := makePasskey(t, "example.com", "avery", true)
	p.Counter = 4
	env := &fakeEnv{logins: []Login{{CipherID: "c-1", Passkeys: []vault.Passkey{p}}}}
	svc := NewService(env)
	hash, _ := clientDataHashFor(t, "https://example.com")
	resp, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationDiscouraged,
		AllowCredentials: [][]byte{mustParseID(t, p.CredentialID)},
	})
	if err != nil {
		t.Fatalf("Assert: %v", err)
	}
	if len(env.counters) != 1 || env.counters[0] != 5 {
		t.Fatalf("counters = %v, want [5]", env.counters)
	}
	if got := resp.AuthenticatorData[36]; got != 5 {
		t.Fatalf("authData counter = %d, want 5", got)
	}
	// A failed counter write withholds the assertion.
	env2 := &fakeEnv{counterErr: errors.New("offline"), logins: []Login{{CipherID: "c-1", Passkeys: []vault.Passkey{p}}}}
	svc2 := NewService(env2)
	if _, err := svc2.Assert(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationDiscouraged,
		AllowCredentials: [][]byte{mustParseID(t, p.CredentialID)},
	}); err == nil {
		t.Fatal("assertion returned although counter update failed")
	}
}

func TestAuthorizationGraceIsScopedToRelyingParty(t *testing.T) {
	p1, _ := makePasskey(t, "example.com", "one", true)
	p2, _ := makePasskey(t, "other.example.org", "two", true)
	env := &fakeEnv{logins: []Login{
		{CipherID: "c-1", Name: "One", Passkeys: []vault.Passkey{p1}},
		{CipherID: "c-2", Name: "Two", Passkeys: []vault.Passkey{p2}},
	}}
	svc := NewService(env)
	h1, _ := clientDataHashFor(t, "https://example.com")
	if _, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: h1, UserVerification: UserVerificationRequired,
		AllowCredentials: [][]byte{mustParseID(t, p1.CredentialID)},
	}); err != nil {
		t.Fatalf("first rp Assert: %v", err)
	}
	env.mu.Lock()
	eventsAfterFirst := append([]string(nil), env.events...)
	env.mu.Unlock()
	if countEvents(eventsAfterFirst, "authorize") != 1 {
		t.Fatalf("first authorization events = %v", eventsAfterFirst)
	}
	h2, _ := clientDataHashFor(t, "https://other.example.org")
	// A second assertion for the first rp reuses that rp's own recent
	// authorization rather than prompting again.
	if _, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: h1, UserVerification: UserVerificationRequired,
		AllowCredentials: [][]byte{mustParseID(t, p1.CredentialID)},
	}); err != nil {
		t.Fatalf("repeat first rp Assert: %v", err)
	}
	env.mu.Lock()
	eventsAfterRepeat := append([]string(nil), env.events...)
	env.mu.Unlock()
	if countEvents(eventsAfterRepeat, "authorize") != 1 {
		t.Fatalf("same-rp flow prompted again: %v", eventsAfterRepeat)
	}
	if _, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "other.example.org", ClientDataHash: h2, UserVerification: UserVerificationRequired,
		AllowCredentials: [][]byte{mustParseID(t, p2.CredentialID)},
	}); err != nil {
		t.Fatalf("second rp Assert: %v", err)
	}
	env.mu.Lock()
	eventsAfterSecond := append([]string(nil), env.events...)
	env.mu.Unlock()
	if countEvents(eventsAfterSecond, "authorize") != 2 {
		t.Fatalf("authorization for one rp satisfied another: %v", eventsAfterSecond)
	}
}

func countEvents(events []string, want string) int {
	n := 0
	for _, e := range events {
		if e == want {
			n++
		}
	}
	return n
}

func TestConcurrentAssertionsAdvanceCounterSerially(t *testing.T) {
	p, _ := makePasskey(t, "example.com", "avery", true)
	p.Counter = 4
	env := &fakeEnv{logins: []Login{{CipherID: "c-1", Passkeys: []vault.Passkey{p}}}}
	svc := NewService(env)
	hash, _ := clientDataHashFor(t, "https://example.com")
	req := AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationDiscouraged,
		AllowCredentials: [][]byte{mustParseID(t, p.CredentialID)},
	}
	var wg sync.WaitGroup
	results := make([]AssertionResponse, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = svc.Assert(context.Background(), req)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("Assert %d: %v", i, err)
		}
	}
	counters := []int{int(results[0].AuthenticatorData[36]), int(results[1].AuthenticatorData[36])}
	slices.Sort(counters)
	if counters[0] != 5 || counters[1] != 6 {
		t.Fatalf("concurrent assertion counters = %v, want [5 6]", counters)
	}
	env.mu.Lock()
	saved := append([]uint32(nil), env.counters...)
	env.mu.Unlock()
	slices.Sort(saved)
	if len(saved) != 2 || saved[0] != 5 || saved[1] != 6 {
		t.Fatalf("persisted counters = %v, want [5 6]", saved)
	}
}

func TestInvalidRequestsAndErrorCodes(t *testing.T) {
	svc := NewService(&fakeEnv{})
	hash, _ := clientDataHashFor(t, "https://example.com")
	if _, err := svc.Assert(context.Background(), AssertionRequest{RPID: "not a domain", ClientDataHash: hash}); !errors.Is(err, webauthn.ErrRPIDNotAllowed) {
		t.Fatalf("bad rp err = %v", err)
	}
	if _, err := svc.Assert(context.Background(), AssertionRequest{RPID: "example.com", ClientDataHash: hash[:4]}); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("short hash err = %v", err)
	}
	cases := []struct {
		err  error
		code string
	}{
		{nil, ""},
		{ErrUserCanceled, "userCanceled"},
		{webauthn.ErrCredentialNotFound, "credentialIdentityNotFound"},
		{webauthn.ErrCredentialExcluded, "matchedExcludedCredential"},
		{webauthn.ErrUserVerificationRequired, "userInteractionRequired"},
		{webauthn.ErrUnsupportedAlgorithm, "notSupported"},
		{webauthn.ErrRPIDNotAllowed, "failed"},
		{errors.New("boom"), "failed"},
	}
	for _, tc := range cases {
		if got := SystemErrorCode(tc.err); got != tc.code {
			t.Errorf("SystemErrorCode(%v) = %q, want %q", tc.err, got, tc.code)
		}
	}
}

func TestListCandidatesAuthorizesLockedVault(t *testing.T) {
	p, _ := makePasskey(t, "example.com", "avery", true)
	env := &fakeEnv{locked: true, logins: []Login{{CipherID: "c-1", Name: "Example", Passkeys: []vault.Passkey{p}}}}
	svc := NewService(env)
	hash, _ := clientDataHashFor(t, "https://example.com")
	cands, err := svc.ListCandidates(context.Background(), AssertionRequest{RPID: "example.com", ClientDataHash: hash})
	if err != nil {
		t.Fatalf("ListCandidates: %v", err)
	}
	if len(cands) != 1 || cands[0].CipherID != "c-1" || cands[0].UserName != "avery" {
		t.Fatalf("cands = %+v", cands)
	}
	if env.loginsLocked || env.events[0] != "authorize" {
		t.Fatalf("order = %v locked=%v", env.events, env.loginsLocked)
	}
	// After that unlock, an assertion with required UV in the same service
	// reuses the fresh authorization instead of prompting twice.
	env.events = nil
	if _, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationRequired,
		AllowCredentials: [][]byte{mustParseID(t, p.CredentialID)},
	}); err != nil {
		t.Fatalf("Assert after list: %v", err)
	}
	for _, e := range env.events {
		if e == "authorize" {
			t.Fatalf("prompted twice for one flow: %v", env.events)
		}
	}
}

func TestAssertionRejectsTamperedOrWrongSignature(t *testing.T) {
	p, _ := makePasskey(t, "example.com", "avery", true)
	env := &fakeEnv{logins: []Login{{CipherID: "c-1", Passkeys: []vault.Passkey{p}}}}
	svc := NewService(env)
	hash, _ := clientDataHashFor(t, "https://example.com")
	resp, err := svc.Assert(context.Background(), AssertionRequest{
		RPID: "example.com", ClientDataHash: hash, UserVerification: UserVerificationDiscouraged,
		AllowCredentials: [][]byte{mustParseID(t, p.CredentialID)},
	})
	if err != nil {
		t.Fatal(err)
	}
	other, otherSPKI := makePasskey(t, "example.com", "other", true)
	_ = other
	if len(resp.Signature) == 0 || strings.Contains(string(resp.Signature), "PRIVATE") {
		t.Fatal("bad signature")
	}
	cd, _ := webauthn.ClientDataJSON("webauthn.get", bytes.Repeat([]byte{9}, 32), "https://example.com")
	if _, err := webauthn.VerifyAssertion(webauthn.Assertion{
		CredentialID: resp.CredentialID, UserHandle: resp.UserHandle,
		AuthenticatorData: resp.AuthenticatorData, Signature: resp.Signature, ClientDataJSON: cd,
	}, webauthn.VerifyAssertionOptions{
		RPID: "example.com", Origin: "https://example.com", Challenge: bytes.Repeat([]byte{9}, 32),
		PublicKeySPKI: otherSPKI,
	}); !errors.Is(err, webauthn.ErrInvalidSignature) {
		t.Fatalf("wrong key verify err = %v", err)
	}
}

func mustParseID(t *testing.T, stored string) []byte {
	t.Helper()
	id, err := webauthn.ParseCredentialID(stored)
	if err != nil {
		t.Fatalf("ParseCredentialID(%q): %v", stored, err)
	}
	return id
}
