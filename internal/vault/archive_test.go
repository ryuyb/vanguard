package vault

import (
	"testing"
	"time"
)

func TestArchiveStateMachineAndFilters(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	v := Vault{
		Folders: []Folder{{ID: "f1", Name: "Work"}},
		Ciphers: []Cipher{
			{
				ID:       "c1",
				Type:     TypeLogin,
				Name:     "GitHub Old",
				FolderID: "f1",
				Favorite: true,
				Login:    &Login{Username: "dev", Password: "secret"},
			},
			{
				ID:    "c2",
				Type:  TypeNote,
				Name:  "Active Note",
				Notes: "still used",
			},
			{
				ID:             "org-ro",
				Type:           TypeLogin,
				Name:           "Org ReadOnly",
				OrganizationID: "org1",
				Edit:           false,
				ViewPassword:   true,
				Login:          &Login{Username: "ro", Password: "pw"},
			},
			{
				ID:             "org-rw",
				Type:           TypeLogin,
				Name:           "Org Writable",
				OrganizationID: "org1",
				Edit:           true,
				ViewPassword:   true,
				Login:          &Login{Username: "rw", Password: "pw"},
			},
			{
				ID:   "future",
				Type: CipherType(99),
				Name: "Future Item",
			},
		},
	}

	// Permissions: personal and writable org active items can archive;
	// read-only org and unsupported future types cannot.
	if !v.ByID("c1").CanArchive() || !v.ByID("org-rw").CanArchive() {
		t.Fatal("personal and writable org active ciphers should be archivable")
	}
	if v.ByID("org-ro").CanArchive() {
		t.Fatal("read-only org cipher must not be archivable")
	}
	if v.ByID("future").CanArchive() {
		t.Fatal("unsupported future cipher type must not be archivable")
	}

	// Active -> Archived
	v = v.Archive("c1", true)
	if !v.ByID("c1").Archived() || v.ByID("c1").Deleted() {
		t.Fatalf("c1 after Archive = archived:%v deleted:%v", v.ByID("c1").Archived(), v.ByID("c1").Deleted())
	}

	// Archived item disappears from All, Favorites, and folder views, and
	// appears in ScopeArchive.
	if got := v.Matching(Filter{Scope: ScopeAll}); len(got) != 4 {
		t.Fatalf("ScopeAll count = %d, want 4", len(got))
	}
	for _, c := range v.Matching(Filter{Scope: ScopeAll}) {
		if c.ID == "c1" {
			t.Fatal("archived cipher leaked into ScopeAll")
		}
	}
	if got := v.Count(Filter{Scope: ScopeFavorites}); got != 0 {
		t.Fatalf("ScopeFavorites count = %d, want 0 (archived favorite hidden)", got)
	}
	if got := v.Count(Filter{Scope: ScopeAll, Folder: "f1"}); got != 0 {
		t.Fatalf("folder f1 active count = %d, want 0", got)
	}
	if got := v.Matching(Filter{Scope: ScopeArchive}); len(got) != 1 || got[0].ID != "c1" {
		t.Fatalf("ScopeArchive = %+v, want [c1]", got)
	}
	if got := v.Matching(Filter{Scope: ScopeArchive, Query: "github"}); len(got) != 1 || got[0].ID != "c1" {
		t.Fatalf("ScopeArchive search = %+v, want [c1]", got)
	}

	// Global SearchAll hides archived items by default, surfaces them with is:archived.
	if got := v.SearchAll("GitHub"); len(got) != 0 {
		t.Fatalf("SearchAll default returned archived item: %+v", got)
	}
	if got := v.SearchAll("is:archived"); len(got) != 1 || got[0].ID != "c1" {
		t.Fatalf("SearchAll(is:archived) = %+v, want [c1]", got)
	}
	if got := v.SearchAll("is:archived github"); len(got) != 1 || got[0].ID != "c1" {
		t.Fatalf("SearchAll(is:archived github) = %+v, want [c1]", got)
	}

	// Editing an archived cipher preserves ArchivedAt; cloning clears ArchivedAt.
	edited := v.ByID("c1")
	edited.Name = "GitHub Old Renamed"
	v = v.Put(edited)
	if !v.ByID("c1").Archived() || v.ByID("c1").Name != "GitHub Old Renamed" {
		t.Fatalf("Put dropped archive state: %+v", v.ByID("c1"))
	}
	cloned := v.ByID("c1").Clone(" - Clone")
	if cloned.Archived() || cloned.Deleted() {
		t.Fatalf("Clone kept archive/delete state: archived=%v deleted=%v", cloned.Archived(), cloned.Deleted())
	}

	// Archived -> Trashed -> Restored keeps Archived state (matching Vaultwarden 1.37.5).
	v = v.Trash("c1", true)
	if !v.ByID("c1").Deleted() || !v.ByID("c1").Archived() {
		t.Fatalf("trashed archived item state = deleted:%v archived:%v", v.ByID("c1").Deleted(), v.ByID("c1").Archived())
	}
	if v.ByID("c1").CanArchive() {
		t.Fatal("trashed item must not be archivable")
	}
	if got := v.Count(Filter{Scope: ScopeArchive}); got != 0 {
		t.Fatalf("trashed item leaked into ScopeArchive: %d", got)
	}
	if got := v.Count(Filter{Scope: ScopeTrash}); got != 1 {
		t.Fatalf("ScopeTrash count = %d, want 1", got)
	}
	v = v.Trash("c1", false)
	if v.ByID("c1").Deleted() || !v.ByID("c1").Archived() {
		t.Fatalf("restored item should return to archive: deleted=%v archived=%v", v.ByID("c1").Deleted(), v.ByID("c1").Archived())
	}
	if got := v.Count(Filter{Scope: ScopeArchive}); got != 1 {
		t.Fatalf("ScopeArchive count after trash restore = %d, want 1", got)
	}

	// Trashed items are ignored by Archive / ArchiveMany.
	v = v.Trash("c2", true)
	v = v.Archive("c2", true)
	if v.ByID("c2").Archived() {
		t.Fatal("Archive mutated a trashed cipher")
	}
	v = v.Trash("c2", false)

	// Unarchive -> Active again, then bulk ArchiveMany / unarchive.
	v = v.Archive("c1", false)
	if v.ByID("c1").Archived() {
		t.Fatal("Unarchive did not clear ArchivedAt")
	}
	if got := v.Count(Filter{Scope: ScopeFavorites}); got != 1 {
		t.Fatalf("ScopeFavorites after unarchive = %d, want 1", got)
	}

	v = v.ArchiveMany([]string{"c1", "c2"}, true)
	if !v.ByID("c1").Archived() || !v.ByID("c2").Archived() {
		t.Fatal("ArchiveMany(true) did not archive both items")
	}
	v = v.ArchiveMany([]string{"c1", "c2"}, false)
	if v.ByID("c1").Archived() || v.ByID("c2").Archived() {
		t.Fatal("ArchiveMany(false) did not unarchive both items")
	}
	_ = now
}
