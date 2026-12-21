package bitwarden

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

func newOrgTestSession(t *testing.T, handler http.HandlerFunc) (*Session, []byte, string) {
	t.Helper()
	userKey, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	encPriv, _, err := crypto.NewAccountKeys(userKey)
	if err != nil {
		t.Fatal(err)
	}
	privDER, err := crypto.DecryptBytes(encPriv, userKey[:32], userKey[32:])
	if err != nil {
		t.Fatal(err)
	}
	priv, err := crypto.ParsePrivateKey(privDER)
	if err != nil {
		t.Fatal(err)
	}
	orgKey, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	encOrgKey, err := crypto.EncryptRSA(orgKey, &priv.PublicKey, crypto.EncTypeRSA2048OAEP1)
	if err != nil {
		t.Fatal(err)
	}

	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, err := crypto.DeriveMasterKey("master-pass", "u@example.com", kdf)
	if err != nil {
		t.Fatal(err)
	}
	stEnc, stMac := crypto.StretchMasterKey(mk)
	wrappedUserKey, err := crypto.EncryptBytes(userKey, stEnc, stMac)
	if err != nil {
		t.Fatal(err)
	}

	api := NewClient("https://vault.test")
	if handler != nil {
		api.http = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			rec := newTestResponseRecorder()
			handler(rec, req)
			return rec.Result(), nil
		})}
	}
	s := NewSession(api, "u@example.com", kdf, wrappedUserKey, "tok", "ref", "user-1")
	s.EncryptedPrivateKey = encPriv
	if err := s.UnlockWith("master-pass"); err != nil {
		t.Fatal(err)
	}
	return s, orgKey, encOrgKey
}

// testResponseRecorder avoids net/http/httptest socket binding inside sandboxes.
type testResponseRecorder struct {
	code   int
	header http.Header
	body   strings.Builder
}

func newTestResponseRecorder() *testResponseRecorder {
	return &testResponseRecorder{code: http.StatusOK, header: make(http.Header)}
}

func (r *testResponseRecorder) Header() http.Header         { return r.header }
func (r *testResponseRecorder) WriteHeader(code int)        { r.code = code }
func (r *testResponseRecorder) Write(p []byte) (int, error) { return r.body.Write(p) }
func (r *testResponseRecorder) Result() *http.Response {
	return &http.Response{
		StatusCode: r.code,
		Header:     r.header,
		Body:       newStringReadCloser(r.body.String()),
	}
}

type stringReadCloser struct{ *strings.Reader }

func newStringReadCloser(s string) stringReadCloser { return stringReadCloser{strings.NewReader(s)} }
func (stringReadCloser) Close() error               { return nil }

func TestSyncOrganizationsCollectionsPerCipherKeyAndOfflineSnapshot(t *testing.T) {
	var encOrgKey string
	var orgKey []byte
	var s *Session
	s, orgKey, encOrgKey = newOrgTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/sync" {
			http.NotFound(w, r)
			return
		}
		encCol, _ := crypto.EncryptString("Engineering/Infra", orgKey[:32], orgKey[32:])
		// Cipher 1 encrypted directly under orgKey.
		encName1, _ := crypto.EncryptString("AWS Prod", orgKey[:32], orgKey[32:])
		encUser1, _ := crypto.EncryptString("ops@acme.io", orgKey[:32], orgKey[32:])
		encPass1, _ := crypto.EncryptString("super-secret", orgKey[:32], orgKey[32:])
		// Cipher 2 encrypted under a per-cipher key wrapped by orgKey.
		cipherKey, _ := crypto.NewUserKey()
		wrappedCK, _ := crypto.EncryptBytes(cipherKey, orgKey[:32], orgKey[32:])
		encName2, _ := crypto.EncryptString("Hidden DB", cipherKey[:32], cipherKey[32:])
		encPass2, _ := crypto.EncryptString("hidden-pw", cipherKey[:32], cipherKey[32:])

		resp := map[string]any{
			"profile": map[string]any{
				"id":         "user-1",
				"name":       "Avery",
				"email":      "u@example.com",
				"privateKey": s.EncryptedPrivateKey,
				"organizations": []map[string]any{
					{
						"id": "org-1", "name": "Acme Corp", "key": encOrgKey,
						"status": vault.OrgStatusConfirmed, "type": vault.OrgRoleManager,
						"enabled": true, "limitItemDeletion": true,
					},
					{
						"id": "org-disabled", "name": "Old Org", "key": "",
						"status": vault.OrgStatusConfirmed, "type": vault.OrgRoleUser,
						"enabled": false,
					},
				},
			},
			"folders": []any{},
			"collections": []map[string]any{
				{
					"id": "col-1", "organizationId": "org-1", "name": encCol,
					"readOnly": false, "hidePasswords": false, "manage": true,
				},
			},
			"ciphers": []map[string]any{
				{
					"id": "c-org-1", "type": 1, "name": encName1,
					"organizationId": "org-1", "collectionIds": []string{"col-1"},
					"edit": true, "viewPassword": true,
					"permissions": map[string]any{"delete": true, "restore": true},
					"login":       map[string]any{"username": encUser1, "password": encPass1},
				},
				{
					"id": "c-org-2", "type": 1, "name": encName2, "key": wrappedCK,
					"organizationId": "org-1", "collectionIds": []string{"col-1"},
					"edit": false, "viewPassword": false,
					"permissions": map[string]any{"delete": false, "restore": false},
					"login":       map[string]any{"username": "", "password": encPass2},
				},
				{
					"id": "c-skip", "type": 1, "name": "2.unreadable|x|y",
					"organizationId": "org-disabled", "collectionIds": []string{},
				},
			},
		}
		_ = json.NewEncoder(w).Encode(resp)
	})

	v, err := s.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if len(v.Organizations) != 2 || len(v.ActiveOrganizations()) != 1 {
		t.Fatalf("orgs = %+v", v.Organizations)
	}
	if len(v.Collections) != 1 || v.Collections[0].Name != "Engineering/Infra" || !v.Collections[0].Manage {
		t.Fatalf("collections = %+v", v.Collections)
	}
	if len(v.Ciphers) != 2 {
		t.Fatalf("ciphers len = %d, want 2 (disabled org skipped)", len(v.Ciphers))
	}
	c1 := v.ByID("c-org-1")
	if c1.Name != "AWS Prod" || c1.Login.Password != "super-secret" || !c1.CanEdit() || !c1.CanViewPassword() || !c1.CanDeleteIn(v) {
		t.Fatalf("c1 = %+v", c1)
	}
	c2 := v.ByID("c-org-2")
	if c2.Name != "Hidden DB" || c2.Login.Password != "hidden-pw" || c2.CanEdit() || c2.CanViewPassword() || c2.CanDeleteIn(v) {
		t.Fatalf("c2 = %+v", c2)
	}

	// Offline restore + DecodeSnapshot round-trip.
	snap := s.Snapshot()
	if snap.Version != 2 || snap.EncryptedPrivateKey == "" || len(snap.Organizations) != 2 {
		t.Fatalf("snapshot metadata incomplete: v=%d orgs=%d", snap.Version, len(snap.Organizations))
	}
	s.DropKeys()
	if s.HasOrgKey("org-1") {
		t.Fatal("DropKeys did not clear org keys")
	}

	restored := RestoreSession(RestoreParams{
		Server:              "https://vault.test",
		Email:               s.Email,
		UserID:              s.UserID,
		KDF:                 s.KDF,
		EncryptedUserKey:    s.EncryptedUserKey,
		EncryptedPrivateKey: s.EncryptedPrivateKey,
	})
	if err := restored.UnlockWith("master-pass"); err != nil {
		t.Fatalf("restored UnlockWith: %v", err)
	}
	v2, err := restored.DecodeSnapshot(snap)
	if err != nil {
		t.Fatalf("DecodeSnapshot: %v", err)
	}
	if len(v2.Ciphers) != 2 || v2.ByID("c-org-1").Name != "AWS Prod" || v2.ByID("c-org-2").Name != "Hidden DB" {
		t.Fatalf("restored vault ciphers = %+v", v2.Ciphers)
	}
}

func TestOrgCipherCreateShareCollectionsAndCollectionCRUD(t *testing.T) {
	var orgKey []byte
	var encOrgKey string
	var gotCreateOrg, gotShare, gotAssignCols, gotDetailsFetched, gotColDeleted bool
	var putColUsersPreserved bool

	var s *Session
	s, orgKey, encOrgKey = newOrgTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/ciphers/create":
			gotCreateOrg = true
			var req struct {
				Cipher        map[string]any `json:"cipher"`
				CollectionIDs []string       `json:"collectionIds"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			nameEnc, _ := req.Cipher["name"].(string)
			plain, err := crypto.DecryptString(nameEnc, orgKey[:32], orgKey[32:])
			if err != nil || plain != "Shared API" {
				t.Errorf("org create cipher name decrypt = %q, err=%v", plain, err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "c-new", "type": 1, "name": nameEnc,
				"organizationId": "org-1", "collectionIds": req.CollectionIDs,
				"edit": true, "viewPassword": true,
				"login": req.Cipher["login"],
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/ciphers/p-1/share":
			gotShare = true
			var req struct {
				Cipher        map[string]any `json:"cipher"`
				CollectionIDs []string       `json:"collectionIds"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			nameEnc, _ := req.Cipher["name"].(string)
			if plain, err := crypto.DecryptString(nameEnc, orgKey[:32], orgKey[32:]); err != nil || plain != "Personal Item" {
				t.Errorf("share cipher did not re-encrypt under orgKey: %q, %v", plain, err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "p-1", "type": 1, "name": nameEnc,
				"organizationId": "org-1", "collectionIds": req.CollectionIDs,
				"edit": true, "viewPassword": true,
				"login": req.Cipher["login"],
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/ciphers/c-new/collections":
			gotAssignCols = true
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodPost && r.URL.Path == "/api/organizations/org-1/collections":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "col-new", "organizationId": "org-1", "name": req["name"], "manage": true,
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/organizations/org-1/collections/col-new/details":
			gotDetailsFetched = true
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "col-new", "organizationId": "org-1",
				"users":  []map[string]any{{"id": "ou-1", "manage": true}},
				"groups": []any{},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/organizations/org-1/collections/col-new":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if users, ok := req["users"].([]any); ok && len(users) == 1 {
				putColUsersPreserved = true
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "col-new", "organizationId": "org-1", "name": req["name"],
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/organizations/org-1/collections/col-new":
			gotColDeleted = true
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	})
	_ = s.decryptOrganizations([]WireOrganization{{
		ID: "org-1", Name: "Acme", Key: encOrgKey, Status: vault.OrgStatusConfirmed, Enabled: true,
	}})

	ctx := context.Background()
	created, err := s.CreateCipher(ctx, vault.Cipher{
		Type: vault.TypeLogin, Name: "Shared API", OrganizationID: "org-1", CollectionIDs: []string{"col-1"},
		Login: &vault.Login{Username: "bot", Password: "pw"},
	})
	if err != nil || !gotCreateOrg || created.ID != "c-new" {
		t.Fatalf("CreateCipher(org) = %+v, err=%v, hit=%v", created, err, gotCreateOrg)
	}

	updatedCols, err := s.UpdateCipherCollections(ctx, "c-new", []string{"col-1", "col-2"})
	if err != nil || !gotAssignCols || len(updatedCols.CollectionIDs) != 2 {
		t.Fatalf("UpdateCipherCollections = %+v, err=%v", updatedCols, err)
	}

	// Sharing cipher with attachments must be refused.
	if _, err := s.ShareCipher(ctx, vault.Cipher{ID: "p-att", Name: "WithAtt", Attachments: []vault.Attachment{{ID: "a1"}}}, "org-1", []string{"col-1"}); !errors.Is(err, ErrShareWithAttachments) {
		t.Fatalf("expected ErrShareWithAttachments, got %v", err)
	}
	shared, err := s.ShareCipher(ctx, vault.Cipher{
		ID: "p-1", Type: vault.TypeLogin, Name: "Personal Item", Login: &vault.Login{Username: "me", Password: "pw"},
	}, "org-1", []string{"col-1"})
	if err != nil || !gotShare || shared.OrganizationID != "org-1" {
		t.Fatalf("ShareCipher = %+v, err=%v", shared, err)
	}

	col, err := s.CreateCollection(ctx, "org-1", "Team/Ops")
	if err != nil || col.ID != "col-new" || col.Name != "Team/Ops" {
		t.Fatalf("CreateCollection = %+v, err=%v", col, err)
	}
	renamed, err := s.UpdateCollection(ctx, "org-1", "col-new", "Team/Platform")
	if err != nil || !gotDetailsFetched || !putColUsersPreserved || renamed.Name != "Team/Platform" || !renamed.Manage {
		t.Fatalf("UpdateCollection = %+v, err=%v, details=%v, users=%v", renamed, err, gotDetailsFetched, putColUsersPreserved)
	}
	if err := s.DeleteCollection(ctx, "org-1", "col-new"); err != nil || !gotColDeleted {
		t.Fatalf("DeleteCollection err=%v, deleted=%v", err, gotColDeleted)
	}
}

func TestOrgPushEventsTriggerSync(t *testing.T) {
	for _, typ := range []int{
		updateSyncOrgKeys,
		updateSyncOrgCollectionCreate,
		updateSyncOrgStatusChanged,
		updateSyncOrgCollectionSettingChanged,
	} {
		if !(PushEvent{Type: typ}).NeedsSync() {
			t.Errorf("PushEvent(type=%d).NeedsSync() = false, want true", typ)
		}
	}
	if (PushEvent{Type: UpdateLogOut}).NeedsSync() {
		t.Error("UpdateLogOut should not request sync")
	}
}

// TestUpdateCollectionPascalCaseDetails: Vaultwarden 1.30.5 answers the
// collection-details endpoint with PascalCase keys (`Groups`, `Users`,
// `ExternalId`) and rejects an update that omits groups/users, so the
// client reads those keys either way and always sends both arrays.
func TestUpdateCollectionPascalCaseDetails(t *testing.T) {
	var putUsers, putGroups []any
	var putErr error
	s, orgKey, encOrgKey := newOrgTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/organizations/org-1/collections/col-1/details":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id": "col-1", "OrganizationId": "org-1", "Name": "enc",
				"ExternalId": nil,
				"Users":      []map[string]any{{"Id": "ou-1", "Manage": true}},
				"Groups":     []map[string]any{{"Id": "grp-1", "ReadOnly": true}},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/organizations/org-1/collections/col-1":
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			putUsers, _ = req["users"].([]any)
			putGroups, _ = req["groups"].([]any)
			nameEnc, _ := req["name"].(string)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "col-1", "organizationId": "org-1", "name": nameEnc, "manage": true,
			})
		default:
			http.NotFound(w, r)
			putErr = errors.New("unexpected request " + r.Method + " " + r.URL.Path)
		}
	})
	_ = s.decryptOrganizations([]WireOrganization{{
		ID: "org-1", Name: "Acme", Key: encOrgKey, Status: vault.OrgStatusConfirmed, Enabled: true,
	}})
	col, err := s.UpdateCollection(context.Background(), "org-1", "col-1", "Renamed")
	if err != nil || putErr != nil {
		t.Fatalf("UpdateCollection err=%v putErr=%v", err, putErr)
	}
	if len(putUsers) != 1 || len(putGroups) != 1 {
		t.Fatalf("update did not carry details grants back: users=%v groups=%v", putUsers, putGroups)
	}
	if col.Name != "Renamed" {
		t.Fatalf("renamed = %+v", col)
	}
	_ = orgKey
}
