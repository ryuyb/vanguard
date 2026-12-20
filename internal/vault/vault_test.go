package vault

import (
	"testing"
	"time"
)

func TestCardBrandDetection(t *testing.T) {
	cases := []struct {
		num  string
		want string
	}{
		{"4111 1111 1111 1111", "Visa"},
		{"5500-0000-0000-0004", "Mastercard"},
		{"2221 0000 0000 0009", "Mastercard"},
		{"378282246310005", "Amex"},
		{"6221260000000000", "UnionPay"},
		{"3530111333300000", "JCB"},
		{"6011111111111117", "Discover"},
		{"30569309025904", "Diners Club"},
		{"6521000000000000", "RuPay"},
		{"5018000000000000", "Maestro"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := DetectCardBrand(tc.num); got != tc.want {
			t.Errorf("DetectCardBrand(%q) = %q, want %q", tc.num, got, tc.want)
		}
	}
}

func TestPasswordHistoryCappedAndNewestFirst(t *testing.T) {
	var c Cipher
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 1; i <= 7; i++ {
		c.RecordPasswordHistory("pw-"+string(rune('0'+i)), base.Add(time.Duration(i)*time.Hour))
	}
	if len(c.PasswordHistory) != MaxPasswordHistory {
		t.Fatalf("len = %d, want %d", len(c.PasswordHistory), MaxPasswordHistory)
	}
	if c.PasswordHistory[0].Password != "pw-7" || c.PasswordHistory[4].Password != "pw-3" {
		t.Errorf("history order = %+v", c.PasswordHistory)
	}
}

func TestCipherCloneClearsTransientFields(t *testing.T) {
	lid := LinkedLoginUsername
	dom := MatchDomain
	orig := Cipher{
		ID:       "1",
		Type:     TypeLogin,
		Name:     "GitHub",
		FolderID: "work",
		Favorite: true,
		Reprompt: 1,
		Notes:    "notes",
		Login: &Login{
			Username: "u",
			Password: "p",
			TOTP:     "JBSWY3DPEHPK3PXP",
			URIs:     []LoginURI{{URI: "https://github.com", Match: &dom}},
			Passkeys: []Passkey{{RpID: "github.com"}},
		},
		Fields:          []Field{{Name: "Link", Type: FieldLinked, LinkedID: &lid}},
		Attachments:     []Attachment{{ID: "att1", FileName: "a.txt"}},
		PasswordHistory: []PasswordHistoryEntry{{Password: "old"}},
	}
	cl := orig.Clone(" - Clone")
	if cl.ID != "" || cl.Name != "GitHub - Clone" {
		t.Fatalf("cloned header = %+v", cl)
	}
	if len(cl.Attachments) != 0 || len(cl.PasswordHistory) != 0 || len(cl.Login.Passkeys) != 0 {
		t.Fatalf("transient fields not cleared: %+v", cl)
	}
	if cl.Login.URIs[0].Match == nil || *cl.Login.URIs[0].Match != MatchDomain {
		t.Fatalf("URI match lost: %+v", cl.Login.URIs)
	}
	if len(cl.Fields) != 1 || cl.Fields[0].LinkedID == nil || *cl.Fields[0].LinkedID != LinkedLoginUsername {
		t.Fatalf("linked field lost: %+v", cl.Fields)
	}
	// Mutating clone must not mutate orig.
	*cl.Fields[0].LinkedID = LinkedLoginPassword
	if *orig.Fields[0].LinkedID != LinkedLoginUsername {
		t.Fatal("clone aliased orig.Fields LinkedID pointer")
	}
}

func TestAdvancedSearchAndNoSecretLeakage(t *testing.T) {
	v := SeededVault()
	v.Ciphers = append(v.Ciphers, Cipher{
		ID: "99", Type: TypeLogin, Name: "Unassigned Secret", FolderID: "", Reprompt: 1,
		Login: &Login{Username: "alice", Password: "ultra-secret-password-xyz"},
		Fields: []Field{
			{Name: "Env", Value: "staging-cluster", Type: FieldText},
			{Name: "API Token", Value: "hidden-secret-999", Type: FieldHidden},
		},
	})

	// Custom text field value is searchable.
	if got := v.SearchAll("staging-cluster"); len(got) != 1 || got[0].ID != "99" {
		t.Fatalf("custom text search = %+v", got)
	}
	// Hidden field name is searchable, hidden field value & password are NOT.
	if got := v.SearchAll("API Token"); len(got) != 1 || got[0].ID != "99" {
		t.Fatalf("hidden field name search = %+v", got)
	}
	if got := v.SearchAll("hidden-secret-999"); len(got) != 0 {
		t.Fatalf("hidden field value leaked into search: %+v", got)
	}
	if got := v.SearchAll("ultra-secret-password-xyz"); len(got) != 0 {
		t.Fatalf("password leaked into search: %+v", got)
	}
	// Advanced operators.
	if got := v.SearchAll("folder:none"); len(got) != 1 || got[0].ID != "99" {
		t.Fatalf("folder:none = %+v", got)
	}
	if got := v.SearchAll("type:card visa"); len(got) != 1 || got[0].ID != "2" {
		t.Fatalf("type:card visa = %+v", got)
	}
	if got := v.SearchAll("is:favorite type:login"); len(got) != 1 || got[0].ID != "1" {
		t.Fatalf("is:favorite type:login = %+v", got)
	}
	if got := v.SearchAll("is:reprompt"); len(got) != 1 || got[0].ID != "99" {
		t.Fatalf("is:reprompt = %+v", got)
	}
	if got := v.SearchAll("has:totp"); len(got) != 1 || got[0].ID != "1" {
		t.Fatalf("has:totp = %+v", got)
	}
	if got := v.SearchAll("folder:work -type:login"); len(got) != 2 {
		t.Fatalf("folder:work -type:login = %d, want 2 (Identity + SSH)", len(got))
	}
}

func TestSortAndFolderNoneFilter(t *testing.T) {
	v := SeededVault()
	v.Ciphers = append(v.Ciphers, Cipher{
		ID: "99", Type: TypeNote, Name: "Zebra", FolderID: "",
		CreatedAt: Day(2026, time.December, 20), UpdatedAt: Day(2026, time.December, 20),
	})

	unassigned := v.Matching(Filter{Scope: ScopeAll, Folder: FolderNone})
	if len(unassigned) != 1 || unassigned[0].ID != "99" {
		t.Fatalf("FolderNone = %+v", unassigned)
	}

	byNameDesc := v.Matching(Filter{Scope: ScopeAll, Sort: SortNameDesc})
	if byNameDesc[0].Name != "Zebra" {
		t.Errorf("SortNameDesc[0] = %q, want Zebra", byNameDesc[0].Name)
	}
	byUpdated := v.Matching(Filter{Scope: ScopeAll, Sort: SortUpdatedDesc})
	if byUpdated[0].ID != "99" {
		t.Errorf("SortUpdatedDesc[0] = %q, want 99", byUpdated[0].ID)
	}
}

func TestFolderRenameAndDeletePlans(t *testing.T) {
	v := Vault{
		Folders: []Folder{
			{ID: "f1", Name: "Work"},
			{ID: "f2", Name: "Work/Dev"},
			{ID: "f3", Name: "Work/Dev/Ops"},
			{ID: "f4", Name: "Personal"},
		},
	}

	// Self-nesting rejected.
	if _, ok := v.FolderRenamePlan("f1", "Work/Sub"); ok {
		t.Fatal("expected self-nesting rename to fail")
	}
	// Collision rejected.
	if _, ok := v.FolderRenamePlan("f1", "Personal"); ok {
		t.Fatal("expected colliding rename to fail")
	}
	// Valid cascade rename ordered shallowest-first.
	plan, ok := v.FolderRenamePlan("f1", "Job")
	if !ok || len(plan) != 3 {
		t.Fatalf("rename plan = %+v, ok=%v", plan, ok)
	}
	if plan[0].NewName != "Job" || plan[1].NewName != "Job/Dev" || plan[2].NewName != "Job/Dev/Ops" {
		t.Errorf("unexpected plan order/names: %+v", plan)
	}

	// Delete plan ordered deepest-first.
	del := v.FolderDeletePlan("f1")
	if len(del) != 3 || del[0].ID != "f3" || del[1].ID != "f2" || del[2].ID != "f1" {
		t.Errorf("delete plan = %+v", del)
	}
}

func TestOrganizationsCollectionsPermissionsAndSearch(t *testing.T) {
	v := Vault{
		Organizations: []Organization{
			{ID: "org1", Name: "Acme Corp", Type: OrgRoleUser, Status: OrgStatusConfirmed, Enabled: true, LimitItemDeletion: true},
			{ID: "org2", Name: "Disabled Org", Type: OrgRoleOwner, Status: OrgStatusConfirmed, Enabled: false},
		},
		Collections: []Collection{
			{ID: "c-eng", OrganizationID: "org1", Name: "Engineering", Manage: true},
			{ID: "c-infra", OrganizationID: "org1", Name: "Engineering/Infra", ReadOnly: false},
			{ID: "c-ro", OrganizationID: "org1", Name: "Finance", ReadOnly: true},
			{ID: "c-hide", OrganizationID: "org1", Name: "Prod", ReadOnly: true, HidePasswords: true},
		},
		Ciphers: []Cipher{
			{ID: "p1", Type: TypeLogin, Name: "Personal GH", Login: &Login{Username: "me"}},
			{ID: "o-mgr", Type: TypeLogin, Name: "AWS Root", OrganizationID: "org1", CollectionIDs: []string{"c-eng"}, Edit: true, ViewPassword: true},
			{ID: "o-ed", Type: TypeLogin, Name: "Staging DB", OrganizationID: "org1", CollectionIDs: []string{"c-infra"}, Edit: true, ViewPassword: true},
			{ID: "o-ro", Type: TypeLogin, Name: "Stripe", OrganizationID: "org1", CollectionIDs: []string{"c-ro"}, Edit: false, ViewPassword: true},
			{ID: "o-hide", Type: TypeLogin, Name: "Prod PG", OrganizationID: "org1", CollectionIDs: []string{"c-hide"}, Edit: false, ViewPassword: false},
		},
	}

	if active := v.ActiveOrganizations(); len(active) != 1 || active[0].ID != "org1" {
		t.Fatalf("ActiveOrganizations = %+v", active)
	}
	tree := v.CollectionTree("org1")
	if len(tree) != 3 {
		t.Fatalf("CollectionTree top-level = %d, want 3", len(tree))
	}
	// Engineering includes Engineering/Infra items when filtering.
	if got := v.Matching(Filter{Collection: "c-eng"}); len(got) != 2 {
		t.Fatalf("Collection filter c-eng = %d, want 2", len(got))
	}
	if got := v.Matching(Filter{Vault: VaultPersonal}); len(got) != 1 || got[0].ID != "p1" {
		t.Fatalf("VaultPersonal = %+v", got)
	}
	if got := v.Matching(Filter{Vault: "org1"}); len(got) != 4 {
		t.Fatalf("Vault org1 = %d, want 4", len(got))
	}

	// Permissions.
	if !v.ByID("p1").CanEdit() || !v.ByID("p1").CanViewPassword() || !v.ByID("p1").CanDeleteIn(v) {
		t.Error("personal cipher should have full permissions")
	}
	if !v.ByID("o-mgr").CanDeleteIn(v) {
		t.Error("managed collection item should be deletable under LimitItemDeletion")
	}
	if v.ByID("o-ed").CanDeleteIn(v) {
		t.Error("non-managed editable item should not be deletable under LimitItemDeletion")
	}
	if v.ByID("o-ro").CanEdit() || !v.ByID("o-ro").CanClone() || !v.ByID("o-ro").CanModifyPersonalMeta() {
		t.Error("read-only item permission mismatch")
	}
	if v.ByID("o-hide").CanViewPassword() || v.ByID("o-hide").CanClone() {
		t.Error("hidePasswords item must not allow viewing password or cloning")
	}

	// Search operators.
	if got := v.SearchAll("org:acme"); len(got) != 4 {
		t.Fatalf("org:acme = %d, want 4", len(got))
	}
	if got := v.SearchAll("collection:engineering"); len(got) != 2 {
		t.Fatalf("collection:engineering = %d, want 2", len(got))
	}
	if got := v.SearchAll("is:shared is:hidden"); len(got) != 1 || got[0].ID != "o-hide" {
		t.Fatalf("is:shared is:hidden = %+v", got)
	}
	if got := v.SearchAll("vault:personal"); len(got) != 1 || got[0].ID != "p1" {
		t.Fatalf("vault:personal = %+v", got)
	}
}
