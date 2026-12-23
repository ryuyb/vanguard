package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func TestOrgAdminEntryVisibility(t *testing.T) {
	a := newApp()
	a.vault.Set(seededOrgVault())
	a.screen.Set(screenVault)

	// The seeded vault has org-fam (owner) and org-acme (manager).
	if got := a.orgAdminLinkOrg(); got != "org-fam" {
		t.Fatalf("orgAdminLinkOrg = %q, want org-fam", got)
	}
	if !a.orgAdminAvailable() {
		t.Fatal("admin org should expose the management entry")
	}
	a.vaultFilter.Set("org-acme")
	if got := a.orgAdminLinkOrg(); got != "" {
		t.Fatalf("manager org must not expose management entry, got %q", got)
	}
}

func TestOrgAdminLocalPagesAndFlows(t *testing.T) {
	a := newApp()
	a.vault.Set(seededOrgVault())
	a.screen.Set(screenVault)
	a.user = user{Name: "Avery", Email: "avery@example.com"}
	var toasts []string
	a.toastFn = func(title, desc, _ string) { toasts = append(toasts, title+": "+desc) }
	tt := ui.NewTester(a.view, 1280, 860)
	tt.Frame()

	// A non-administrator reaches the forbidden page, with no member data.
	a.openOrgAdmin("org-acme")
	tt.Frame()
	if !tt.HasText(locales.OrgAdminForbiddenTitle()) {
		t.Fatalf("expected forbidden page, got %q", tt.Texts())
	}
	if tt.HasText("avery@example.com") {
		t.Fatal("forbidden page leaked member data")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads on forbidden page: %v", u)
	}
	a.closeOrgAdmin()
	tt.Frame()

	// The owner (org-fam) sees the overview with the local self member.
	a.openOrgAdmin("org-fam")
	tt.Frame()
	for _, want := range []string{
		locales.OrgAdminTitle(),
		locales.OrgAdminNavOverview(),
		locales.OrgAdminNavMembers(),
		locales.OrgAdminNavGroups(),
		locales.OrgAdminNavRoles(),
		locales.OrgAdminNavCollections(),
		locales.OrgAdminNavSettings(),
		locales.OrgAdminAllCaughtUp(),
	} {
		if !tt.HasText(want) {
			t.Fatalf("overview missing %q: %q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads on overview: %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects on overview: %v", se)
	}

	// The sole owner can't be demoted or removed, even via direct action.
	self := a.orgAdminData.Peek().Members[0]
	a.commitOrgMemberUpdate("org-fam", self.ID, vault.OrgMemberDraft{Type: vault.OrgRoleUser})
	if got := a.orgAdminData.Peek().Members[0].Type; got != vault.OrgRoleOwner {
		t.Fatalf("sole owner role = %d, want owner", got)
	}
	a.commitOrgMemberRemove("org-fam", self.ID)
	if got := len(a.orgAdminData.Peek().Members); got != 1 {
		t.Fatalf("sole owner removed: members = %d", got)
	}

	// Members page shows self and invites a new teammate with collection access.
	a.orgAdminPage.Set(orgAdminMembers)
	tt.Frame()
	if !tt.HasText("Avery") || !tt.HasText("avery@example.com") {
		t.Fatalf("members page missing self: %q", tt.Texts())
	}
	a.commitOrgInvite("org-fam", vault.OrgInvite{
		Emails:      []string{"mia@example.com"},
		Type:        vault.OrgRoleUser,
		Collections: []vault.CollectionAccess{{CollectionID: "col-home", ReadOnly: true}},
	})
	tt.Frame()
	if !tt.HasText("mia@example.com") {
		t.Fatalf("invited member missing: %q", tt.Texts())
	}
	d := a.orgAdminData.Peek()
	var invited vault.OrgMember
	for _, m := range d.Members {
		if m.Email == "mia@example.com" {
			invited = m
		}
	}
	if invited.ID == "" || invited.Status != vault.OrgStatusInvited {
		t.Fatalf("invited member = %+v", invited)
	}

	// Confirming and changing the role updates local state.
	a.commitOrgMemberAction("org-fam", invited.ID, orgActionConfirm)
	a.commitOrgMemberUpdate("org-fam", invited.ID, vault.OrgMemberDraft{
		Type:        vault.OrgRoleManager,
		Collections: []vault.CollectionAccess{{CollectionID: "col-home", ReadOnly: false}},
	})
	tt.Frame()
	updated, _ := orgMemberByID(a.orgAdminData.Peek(), invited.ID)
	if updated.Status != vault.OrgStatusConfirmed || updated.Type != vault.OrgRoleManager {
		t.Fatalf("updated member = %+v", updated)
	}

	// Member detail dialog renders the role, groups, and access sections.
	a.orgAdminMemberReq.Set(&orgMemberRequest{OrgID: "org-fam", MemberID: invited.ID})
	tt.Frame()
	if !tt.HasText(locales.OrgAdminMemberDetail()) || !tt.HasText(locales.OrgAdminCollectionAccessLabel()) {
		t.Fatalf("member dialog missing sections: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads in member dialog: %v", u)
	}
	a.closeOrgAdminDialogs()
	tt.Frame()

	// group create, edit, and delete.
	a.commitOrgGroupSave("org-fam", vault.OrgGroup{
		Name:        "Platform",
		MemberIDs:   []string{invited.ID},
		Collections: []vault.CollectionAccess{{CollectionID: "col-home", ReadOnly: false}},
	})
	a.orgAdminPage.Set(orgAdminGroups)
	tt.Frame()
	if !tt.HasText("Platform") {
		t.Fatalf("groups page missing new group: %q", tt.Texts())
	}
	gid := a.orgAdminData.Peek().Groups[0].ID
	a.orgAdminGroupReq.Set(&orgGroupRequest{OrgID: "org-fam", GroupID: gid})
	tt.Frame()
	if !tt.HasText(locales.OrgAdminGroupTitleEdit()) {
		t.Fatalf("group dialog did not open: %q", tt.Texts())
	}
	a.closeOrgAdminDialogs()
	a.commitOrgGroupDelete("org-fam", gid)
	tt.Frame()
	if !tt.HasText(locales.OrgAdminNoGroups()) {
		t.Fatalf("groups page should show empty state after delete: %q", tt.Texts())
	}

	// Collection access assignment and the access dialog.
	a.commitOrgCollectionAccess("org-fam", "col-home", []vault.CollectionGrant{{ID: invited.ID, Manage: true}}, nil)
	a.orgAdminPage.Set(orgAdminCollections)
	tt.Frame()
	if !tt.HasText("Home") || !tt.HasText(locales.OrgAdminAccessTitle()) {
		t.Fatalf("collections page missing collection/action: %q", tt.Texts())
	}
	a.openOrgAccessDialog("col-home")
	tt.Frame()
	if !tt.HasText(locales.OrgAdminAccessTitle()) || !tt.HasText(locales.OrgAdminHidePasswords()) {
		t.Fatalf("access dialog missing controls: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads in access dialog: %v", u)
	}
	a.closeOrgAdminDialogs()
	tt.Frame()

	// Roles page renders built-in roles and the permission matrix.
	a.orgAdminPage.Set(orgAdminRoles)
	tt.Frame()
	if !tt.HasText(locales.OrgAdminRolesMatrixTitle()) || !tt.HasText(locales.OrgAdminRoleOwner()) {
		t.Fatalf("roles page missing content: %q", tt.Texts())
	}

	// Settings: rename and limits update the vault, then delete needs the name.
	a.orgAdminPage.Set(orgAdminSettings)
	tt.Frame()
	if !tt.HasText(locales.OrgAdminDangerZone()) || !tt.HasText("org-fam") {
		t.Fatalf("settings page missing content: %q", tt.Texts())
	}
	a.commitOrgSettings("org-fam", "Family Team", vault.OrgLimits{LimitItemDeletion: true})
	tt.Frame()
	org, ok := a.vault.Peek().OrganizationByID("org-fam")
	if !ok || org.Name != "Family Team" || !org.LimitItemDeletion {
		t.Fatalf("org after settings save = %+v (ok=%v)", org, ok)
	}

	errMsg := ""
	a.requestOrgDelete("org-fam", "wrong", "master-pass", func(msg string) { errMsg = msg }, func() {
		t.Fatal("delete ran with a mismatched name")
	})
	if errMsg != locales.OrgAdminDeleteNameMismatch() {
		t.Fatalf("mismatch error = %q", errMsg)
	}
	deleted := false
	a.requestOrgDelete("org-fam", "Family Team", "master-pass", func(msg string) { t.Fatalf("delete error: %s", msg) }, func() {
		deleted = true
	})
	if !deleted {
		t.Fatal("delete callback did not run")
	}
	if _, ok := a.vault.Peek().OrganizationByID("org-fam"); ok {
		t.Fatal("organization not removed from local vault")
	}
	if a.orgAdminOpen.Peek() {
		t.Fatal("admin view stayed open after org delete")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads after flows: %v", u)
	}
	_ = toasts
}

func TestOrgAdminClearsOnLockAndSignOut(t *testing.T) {
	a := newApp()
	a.vault.Set(seededOrgVault())
	a.screen.Set(screenVault)
	a.openOrgAdmin("org-fam")
	tt := ui.NewTester(a.view, 1280, 860)
	tt.Frame()
	if !a.orgAdminOpen.Peek() || a.orgAdminData.Peek() == nil {
		t.Fatal("admin view did not open")
	}
	a.lock()
	if a.orgAdminOpen.Peek() || a.orgAdminData.Peek() != nil {
		t.Fatal("locking did not clear the organization management view and data")
	}
	if a.orgAdminMemberReq.Peek() != nil || a.orgAdminInviteReq.Peek() != nil || a.orgAdminDeleteReq.Peek() != nil {
		t.Fatal("locking left an organization management dialog open")
	}
}

func unlockedOrgAdminTestSession(t *testing.T, handler http.Handler) *bitwarden.Session {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	userKey, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	encPriv, _, err := crypto.NewAccountKeys(userKey)
	if err != nil {
		t.Fatal(err)
	}
	kdf := crypto.KDFParams{Type: crypto.KDFPBKDF2, Iterations: 1000}
	mk, err := crypto.DeriveMasterKey("master-pass", "owner@example.com", kdf)
	if err != nil {
		t.Fatal(err)
	}
	stEnc, stMac := crypto.StretchMasterKey(mk)
	wrapped, err := crypto.EncryptBytes(userKey, stEnc, stMac)
	if err != nil {
		t.Fatal(err)
	}
	api := bitwarden.NewClient(srv.URL)
	sess := bitwarden.NewSession(api, "owner@example.com", kdf, wrapped, "tok", "ref", "user-1")
	sess.EncryptedPrivateKey = encPriv
	if err := sess.UnlockWith("master-pass"); err != nil {
		t.Fatal(err)
	}
	return sess
}

func orgAdminMemberList(id, email string) map[string]any {
	return map[string]any{
		"data": []map[string]any{{
			"id": id, "email": email, "name": id, "status": vault.OrgStatusConfirmed, "type": vault.OrgRoleOwner,
		}},
	}
}

func remoteOrgAdminTestVault() vault.Vault {
	v := seededOrgVault()
	v.Organizations = append(v.Organizations, vault.Organization{
		ID: "org-b", Name: "Bravo", Type: vault.OrgRoleOwner, Status: vault.OrgStatusConfirmed, Enabled: true,
	})
	return v
}

func waitOrgAdminPosted(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		drainPosted()
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("organization management condition did not settle")
}

func TestOrgAdminStaleLoadDoesNotOverwriteCurrentOrganization(t *testing.T) {
	startedA := make(chan struct{})
	releaseA := make(chan struct{})
	doneA := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/organizations/org-fam/users":
			select {
			case <-startedA:
			default:
				close(startedA)
			}
			<-releaseA
			defer close(doneA)
			_ = json.NewEncoder(w).Encode(orgAdminMemberList("ou-a", "a@example.com"))
		case "/api/organizations/org-b/users":
			_ = json.NewEncoder(w).Encode(orgAdminMemberList("ou-b", "b@example.com"))
		case "/api/organizations/org-fam/collections/col-home/details",
			"/api/organizations/org-fam/collections/col-fin/details",
			"/api/organizations/org-fam/collections/col-eng/details",
			"/api/organizations/org-fam/collections/col-prod/details",
			"/api/organizations/org-b/collections/col-home/details":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "x", "users": []any{}, "groups": []any{}})
		default:
			http.NotFound(w, r)
		}
	})
	sess := unlockedOrgAdminTestSession(t, handler)
	a := newApp()
	a.vault.Set(remoteOrgAdminTestVault())
	a.session = sess
	a.screen.Set(screenVault)
	a.toastFn = func(string, string, string) {}

	a.openOrgAdmin("org-fam")
	<-startedA
	// Switching to Bravo starts a new generation while Alpha's list is in flight.
	a.openOrgAdmin("org-b")
	waitOrgAdminPosted(t, func() bool {
		d := a.orgAdminData.Peek()
		return d != nil && len(d.Members) == 1 && d.Members[0].ID == "ou-b"
	})
	if a.orgAdminOrgID.Peek() != "org-b" {
		t.Fatalf("orgAdminOrgID = %q, want org-b", a.orgAdminOrgID.Peek())
	}

	close(releaseA)
	<-doneA
	a.post(func() {}) // keep the posted queue drained after Alpha finishes
	drainPosted()
	d := a.orgAdminData.Peek()
	if d == nil || len(d.Members) != 1 || d.Members[0].ID != "ou-b" {
		t.Fatalf("stale org-fam response overwrote org-b data: %+v", d)
	}
}

func TestOrgAdminLockDiscardsInFlightLoad(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/organizations/org-fam/users" {
			close(started)
			<-release
			defer close(done)
			_ = json.NewEncoder(w).Encode(orgAdminMemberList("ou-a", "secret@example.com"))
			return
		}
		http.NotFound(w, r)
	})
	sess := unlockedOrgAdminTestSession(t, handler)
	a := newApp()
	a.vault.Set(remoteOrgAdminTestVault())
	a.session = sess
	a.screen.Set(screenVault)
	a.toastFn = func(string, string, string) {}

	a.openOrgAdmin("org-fam")
	<-started
	a.lock()
	if a.orgAdminOpen.Peek() || a.orgAdminData.Peek() != nil {
		t.Fatal("lock did not clear the organization management state")
	}
	close(release)
	<-done
	drainPosted()
	if a.orgAdminData.Peek() != nil {
		t.Fatal("in-flight member data revived after lock")
	}
	if a.orgAdminOpen.Peek() {
		t.Fatal("in-flight response reopened organization management after lock")
	}
}

func TestOrgAdminCollectionDetailsUnavailableDisablesAccessEditing(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/organizations/org-fam/users":
			_ = json.NewEncoder(w).Encode(orgAdminMemberList("ou-1", "owner@example.com"))
		case "/api/organizations/org-fam/collections/col-home/details":
			http.Error(w, `{"message":"Forbidden"}`, http.StatusForbidden)
		default:
			http.NotFound(w, r)
		}
	})
	sess := unlockedOrgAdminTestSession(t, handler)
	a := newApp()
	a.vault.Set(remoteOrgAdminTestVault())
	a.session = sess
	a.screen.Set(screenVault)
	a.toastFn = func(string, string, string) {}

	a.openOrgAdmin("org-fam")
	waitOrgAdminPosted(t, func() bool {
		d := a.orgAdminData.Peek()
		return d != nil && len(d.Collections) == 1
	})
	d := a.orgAdminData.Peek()
	if d.Collections[0].Loaded {
		t.Fatalf("403 collection details marked loaded: %+v", d.Collections[0])
	}

	tt := ui.NewTester(a.view, 1280, 860)
	a.orgAdminPage.Set(orgAdminCollections)
	tt.Frame()
	if !tt.HasText(locales.OrgAdminAccessUnavailableShort()) {
		t.Fatalf("collections page missing unavailable notice: %q", tt.Texts())
	}
	if tt.HasText(locales.OrgAdminAccessTitle()) {
		t.Fatalf("unloadable collection still offers access editing: %q", tt.Texts())
	}
	a.openOrgAccessDialog("col-home")
	tt.Frame()
	if !tt.HasText(locales.OrgAdminAccessUnavailable()) {
		t.Fatalf("access dialog missing unavailable message: %q", tt.Texts())
	}
	if tt.HasText(locales.CommonSave()) {
		t.Fatalf("access dialog offered Save despite unloaded details: %q", tt.Texts())
	}
	a.closeOrgAdminDialogs()
}

func TestOrgAdminSettingsSaveSerializesAndReloadsOnFailure(t *testing.T) {
	putStarted := make(chan struct{})
	releasePut := make(chan struct{})
	var putCount, listCount atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/organizations/org-fam/users":
			listCount.Add(1)
			_ = json.NewEncoder(w).Encode(orgAdminMemberList("ou-1", "owner@example.com"))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/details"):
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "x", "users": []any{}, "groups": []any{}})
		case r.Method == http.MethodGet && r.URL.Path == "/api/organizations/org-fam":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "org-fam", "name": "Family", "billingEmail": "billing@example.com",
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/organizations/org-fam":
			n := putCount.Add(1)
			if n == 1 {
				close(putStarted)
				<-releasePut
			}
			http.Error(w, `{"message":"server exploded"}`, http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	})
	sess := unlockedOrgAdminTestSession(t, handler)
	a := newApp()
	a.vault.Set(remoteOrgAdminTestVault())
	a.session = sess
	a.screen.Set(screenVault)
	var toasts []string
	a.toastFn = func(title, desc, _ string) { toasts = append(toasts, title+": "+desc) }

	a.openOrgAdmin("org-fam")
	waitOrgAdminPosted(t, func() bool { return a.orgAdminData.Peek() != nil && !a.orgAdminLoading.Peek() })

	a.commitOrgSettings("org-fam", "Renamed", vault.OrgLimits{LimitItemDeletion: true})
	if !a.orgAdminSettingsBusy.Peek() {
		t.Fatal("settings save not marked busy")
	}
	// A rapid second save while the first is in flight must be ignored.
	a.commitOrgSettings("org-fam", "Second", vault.OrgLimits{LimitCollectionDeletion: true})
	<-putStarted
	close(releasePut)
	waitOrgAdminPosted(t, func() bool {
		return !a.orgAdminSettingsBusy.Peek() && listCount.Load() >= 2 && a.orgAdminData.Peek() != nil && !a.orgAdminLoading.Peek()
	})
	if got := putCount.Load(); got != 1 {
		t.Fatalf("settings PUT count = %d, want 1 while busy", got)
	}
	if org, _ := a.orgAdminVaultPeek().OrganizationByID("org-fam"); org.Name != "Family" || org.LimitItemDeletion {
		t.Fatalf("failed settings save changed local vault org: %+v", org)
	}
	if len(toasts) == 0 {
		t.Fatal("failed settings save showed no error toast")
	}
}
