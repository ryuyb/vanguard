package app

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

func seededOrgVault() vault.Vault {
	v := vault.SeededVault()
	v.Organizations = []vault.Organization{
		{
			ID:                "org-acme",
			Name:              "Acme Corp",
			Type:              vault.OrgRoleManager,
			Status:            vault.OrgStatusConfirmed,
			Enabled:           true,
			LimitItemDeletion: true,
		},
		{
			ID:      "org-fam",
			Name:    "Family",
			Type:    vault.OrgRoleOwner,
			Status:  vault.OrgStatusConfirmed,
			Enabled: true,
		},
	}
	v.Collections = []vault.Collection{
		{ID: "col-eng", OrganizationID: "org-acme", Name: "Engineering", Manage: true},
		{ID: "col-infra", OrganizationID: "org-acme", Name: "Engineering/Infra", ReadOnly: false},
		{ID: "col-fin", OrganizationID: "org-acme", Name: "Finance", ReadOnly: true},
		{ID: "col-prod", OrganizationID: "org-acme", Name: "Prod Secrets", ReadOnly: true, HidePasswords: true},
		{ID: "col-home", OrganizationID: "org-fam", Name: "Home", Manage: true},
	}
	v.Ciphers = append(v.Ciphers,
		vault.Cipher{
			ID: "org-c1", Type: vault.TypeLogin, Name: "AWS Prod",
			OrganizationID: "org-acme", CollectionIDs: []string{"col-eng", "col-infra"},
			Edit: true, ViewPassword: true,
			Login: &vault.Login{Username: "ops@acme.io", Password: "aws-secret-password"},
		},
		vault.Cipher{
			ID: "org-c2", Type: vault.TypeLogin, Name: "Staging CI",
			OrganizationID: "org-acme", CollectionIDs: []string{"col-infra"},
			Edit: true, ViewPassword: true,
			Login: &vault.Login{Username: "ci@acme.io", Password: "ci-password"},
		},
		vault.Cipher{
			ID: "org-ro", Type: vault.TypeLogin, Name: "Stripe Billing",
			OrganizationID: "org-acme", CollectionIDs: []string{"col-fin"},
			Edit: false, ViewPassword: true,
			Login: &vault.Login{Username: "billing@acme.io", Password: "stripe-ro-password"},
		},
		vault.Cipher{
			ID: "org-hide", Type: vault.TypeLogin, Name: "Prod Postgres",
			OrganizationID: "org-acme", CollectionIDs: []string{"col-prod"},
			Edit: false, ViewPassword: false,
			Login:           &vault.Login{Username: "pg_root", Password: "must-never-appear", TOTP: "JBSWY3DPEHPK3PXP"},
			Fields:          []vault.Field{{Name: "Token", Value: "secret-hidden-val", Type: vault.FieldHidden}},
			PasswordHistory: []vault.PasswordHistoryEntry{{Password: "old-hidden-pw"}},
		},
	)
	return v
}

func TestOrganizationsUIAndPermissions(t *testing.T) {
	a := newApp()
	a.vault.Set(seededOrgVault())
	a.screen.Set(screenVault)
	var toasts []string
	a.toastFn = func(title, desc, _ string) {
		toasts = append(toasts, title+": "+desc)
	}

	tt := ui.NewTester(a.view, 1120, 760)
	tt.Frame()

	// Vault switcher is present when organizations exist.
	if !tt.HasText(locales.RailAllVaults()) {
		t.Fatalf("expected Vault Switcher in sidebar: %q", tt.Texts())
	}

	// Switch to Acme Corp via vaultFilter and verify only Acme items show.
	a.vaultFilter.Set("org-acme")
	tt.Frame()
	shown := a.shown.Peek()
	if len(shown) != 4 {
		t.Fatalf("Acme Corp items = %d, want 4", len(shown))
	}

	// Select Hidden Passwords org cipher: secrets must not leak & Edit/Clone/Delete refused.
	a.selected.Set("org-hide")
	tt.Frame()
	if !tt.HasText(locales.DetailHiddenByOrg()) {
		t.Fatalf("expected Hidden by organization pill in detail view: %q", tt.Texts())
	}
	if !tt.HasText(locales.DetailViewOnlyHiddenBadge()) {
		t.Fatalf("expected View only · Hidden badge in detail hero: %q", tt.Texts())
	}
	if tt.HasText("must-never-appear") || tt.HasText("secret-hidden-val") {
		t.Fatal("hidden organization secret leaked into detail view")
	}
	// Starring and moving to personal folder MUST still work on view-only/hidden org items!
	a.toggleFavorite(a.vault.Peek().ByID("org-hide"))
	if !a.vault.Peek().ByID("org-hide").Favorite {
		t.Fatal("expected personal favorite to work on hidden/read-only org item")
	}
	a.moveCiphersToFolder([]string{"org-hide"}, "work")
	if a.vault.Peek().ByID("org-hide").FolderID != "work" {
		t.Fatal("expected personal folder move to work on hidden/read-only org item")
	}
	// Edit, clone, and delete must be refused on org-hide.
	a.editCipher(a.vault.Peek().ByID("org-hide"))
	if a.editing.Peek() != nil {
		t.Fatal("view-only org item should not open editor")
	}
	a.cloneCipher(a.vault.Peek().ByID("org-hide"))
	if a.newOpen.Peek() {
		t.Fatal("hidden-password org item should not be clonable")
	}
	a.TrashCipher(a.vault.Peek().ByID("org-hide"), true)
	if a.vault.Peek().ByID("org-hide").Deleted() {
		t.Fatal("view-only org item should not be trashable")
	}

	// org-c2 is editable, but LimitItemDeletion=true and col-infra has Manage=false -> delete refused.
	a.TrashCipher(a.vault.Peek().ByID("org-c2"), true)
	if a.vault.Peek().ByID("org-c2").Deleted() {
		t.Fatal("non-managed editable item should not be trashable under LimitItemDeletion")
	}
	// org-c1 is in col-eng (Manage=true) -> delete allowed!
	a.TrashCipher(a.vault.Peek().ByID("org-c1"), true)
	if !a.vault.Peek().ByID("org-c1").Deleted() {
		t.Fatal("managed org item should be trashable")
	}
	a.TrashCipher(a.vault.Peek().ByID("org-c1"), false)

	// Assign collections updates the cipher locally.
	a.commitAssignCollections(a.vault.Peek().ByID("org-c1"), []string{"col-eng"})
	if got := a.vault.Peek().ByID("org-c1").CollectionIDs; !slices.Equal(got, []string{"col-eng"}) {
		t.Fatalf("CollectionIDs after assign = %v, want [col-eng]", got)
	}

	// Share a personal cipher into Acme Corp.
	a.commitShare([]string{"1"}, "org-acme", []string{"col-eng"})
	shared := a.vault.Peek().ByID("1")
	if shared.OrganizationID != "org-acme" || !slices.Equal(shared.CollectionIDs, []string{"col-eng"}) {
		t.Fatalf("shared cipher = org:%q cols:%v", shared.OrganizationID, shared.CollectionIDs)
	}

	// Collection CRUD locally.
	a.commitCollection(&collectionRequest{OrgID: "org-acme"}, "Engineering/Security")
	col, ok := a.vault.Peek().CollectionByPath("org-acme", "Engineering/Security")
	if !ok {
		t.Fatal("expected created collection Engineering/Security")
	}
	a.commitCollection(&collectionRequest{OrgID: "org-acme", ID: col.ID}, "Engineering/SecOps")
	if renamed, ok := a.vault.Peek().CollectionByID(col.ID); !ok || renamed.Name != "Engineering/SecOps" {
		t.Fatalf("renamed collection = %+v", renamed)
	}

	// A nested collection makes its missing ancestors, as folders do.
	a.commitCollection(&collectionRequest{OrgID: "org-acme"}, "Platform/Infra/Prod")
	for _, p := range []string{"Platform", "Platform/Infra", "Platform/Infra/Prod"} {
		if _, ok := a.vault.Peek().CollectionByPath("org-acme", p); !ok {
			t.Fatalf("expected collection %q to exist: %+v", p, a.vault.Peek().CollectionsForOrg("org-acme"))
		}
	}

	// Verify MyGo UI signal hygiene.
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
	_ = toasts
}

func TestApplySyncedVaultClearsRemovedOrgCollectionAndDialogs(t *testing.T) {
	a := newApp()
	initial := seededOrgVault()
	a.vault.Set(initial)
	a.screen.Set(screenVault)

	a.vaultFilter.Set("org-acme")
	a.collection.Set("col-eng")
	c1 := initial.ByID("org-c1")
	a.assignDialog.Set(&c1)
	a.collectionDialog.Set(&collectionRequest{OrgID: "org-acme", ID: "col-eng", Name: "Engineering"})
	a.shareDialog.Set(&shareRequest{CipherIDs: []string{"1"}})

	// Simulate a push sync where Acme Corp is revoked/removed and no writable
	// organizations remain.
	after := vault.SeededVault()
	a.applySyncedVault(after)

	if got := a.vaultFilter.Peek(); got != "" {
		t.Errorf("vaultFilter = %q after org removal, want empty", got)
	}
	if got := a.collection.Peek(); got != "" {
		t.Errorf("collection = %q after collection removal, want empty", got)
	}
	if a.assignDialog.Peek() != nil {
		t.Error("assignDialog should close when cipher is removed")
	}
	if a.collectionDialog.Peek() != nil {
		t.Error("collectionDialog should close when org/collection is removed")
	}
	if a.shareDialog.Peek() != nil {
		t.Error("shareDialog should close when no writable organizations remain")
	}
}

type appRoundTripFunc func(*http.Request) (*http.Response, error)

func (f appRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestConcurrentPushQueuesFollowUpSync(t *testing.T) {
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
	encOrgKey, err := crypto.EncryptRSA(orgKey, &priv.PublicKey, crypto.EncTypeRSA2048OAEP256)
	if err != nil {
		t.Fatal(err)
	}
	encCol, err := crypto.EncryptString("Platform", orgKey[:32], orgKey[32:])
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

	var calls atomic.Int32
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	secondDone := make(chan struct{})

	api := bitwarden.NewClient("https://vault.test")
	api.HTTPClient().Transport = appRoundTripFunc(func(r *http.Request) (*http.Response, error) {
		n := calls.Add(1)
		if n == 1 {
			close(firstStarted)
			<-releaseFirst
			body, _ := json.Marshal(map[string]any{
				"profile":     map[string]any{"id": "user-1", "email": "u@example.com", "privateKey": encPriv, "organizations": []any{}},
				"folders":     []any{},
				"collections": []any{},
				"ciphers":     []any{},
			})
			return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(body)))}, nil
		}
		defer close(secondDone)
		body, _ := json.Marshal(map[string]any{
			"profile": map[string]any{
				"id": "user-1", "email": "u@example.com", "privateKey": encPriv,
				"organizations": []map[string]any{{
					"id": "org-new", "name": "New Org", "key": encOrgKey,
					"status": vault.OrgStatusConfirmed, "type": vault.OrgRoleOwner, "enabled": true,
				}},
			},
			"folders": []any{},
			"collections": []map[string]any{{
				"id": "col-new", "organizationId": "org-new", "name": encCol, "manage": true,
			}},
			"ciphers": []any{},
		})
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})

	sess := bitwarden.NewSession(api, "u@example.com", kdf, wrappedUserKey, "tok", "ref", "user-1")
	sess.EncryptedPrivateKey = encPriv
	if err := sess.UnlockWith("master-pass"); err != nil {
		t.Fatal(err)
	}

	a := newApp()
	a.session = sess
	a.screen.Set(screenVault)

	// Start first sync; once in flight, simulate a WebSocket org push triggering
	// another sync before the first completes.
	a.beginSyncQuiet()
	<-firstStarted
	a.beginSyncQuiet()
	close(releaseFirst)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted()
		if len(a.vault.Peek().ActiveOrganizations()) == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case <-secondDone:
	case <-time.After(time.Second):
		t.Fatal("follow-up sync did not run after concurrent push")
	}
	drainPosted()

	v := a.vault.Peek()
	if len(v.ActiveOrganizations()) != 1 || v.ActiveOrganizations()[0].ID != "org-new" {
		t.Fatalf("expected org-new after follow-up sync, got %+v", v.Organizations)
	}
	if len(v.Collections) != 1 || v.Collections[0].Name != "Platform" {
		t.Fatalf("expected Platform collection after follow-up sync, got %+v", v.Collections)
	}
}
