package launcher

import (
	"testing"
	"time"

	"vanguard/internal/vault"
)

func testVault() vault.Vault {
	return vault.Vault{
		Folders: []vault.Folder{{ID: "work", Name: "Work"}},
		Ciphers: []vault.Cipher{
			{ID: "1", Type: vault.TypeLogin, Name: "GitHub", Favorite: true,
				Login: &vault.Login{Username: "avery", URIs: []vault.LoginURI{{URI: "https://github.com"}}}},
			{ID: "2", Type: vault.TypeCard, Name: "Visa",
				Card: &vault.Card{CardholderName: "AVERY CHEN"}},
			{ID: "3", Type: vault.TypeNote, Name: "Recovery codes", Notes: "2f9a-11bc"},
			{ID: "4", Type: vault.TypeLogin, Name: "Cloudflare", FolderID: "work",
				Login: &vault.Login{Username: "avery@example.com", URIs: []vault.LoginURI{{URI: "https://dash.cloudflare.com"}}}},
			{ID: "5", Type: vault.TypeLogin, Name: "Trashed", DeletedAt: new(time.Now())},
		},
	}
}

// filterCiphers ranks name matches first — prefix, word start, contains,
// then in-order letters — and items whose username or website holds the
// query; the trash never shows.
func TestFilterCiphers(t *testing.T) {
	v := testVault()

	got := filterCiphers(v, "git")
	if len(got) != 1 || got[0].ID != "1" {
		t.Fatalf("git found %+v, want GitHub", got)
	}
	// A website holds the query too.
	if got := filterCiphers(v, "dash.cloudflare"); len(got) != 1 || got[0].ID != "4" {
		t.Fatalf("website search found %+v, want Cloudflare", got)
	}
	// The username holds it.
	if got := filterCiphers(v, "avery@example"); len(got) != 1 || got[0].ID != "4" {
		t.Fatalf("username search found %+v, want Cloudflare", got)
	}
	// Letters in order match "rc" to Recovery codes.
	if got := filterCiphers(v, "rc"); len(got) == 0 || got[0].ID != "3" {
		t.Fatalf("rc found %+v, want Recovery codes first", got)
	}
	// The trash is skipped.
	if got := filterCiphers(v, "trashed"); len(got) != 0 {
		t.Fatalf("trash item found: %+v", got)
	}
	// Prefix beats contains: "clo" finds Cloudflare before anything else.
	if got := filterCiphers(v, "clo"); len(got) != 1 || got[0].ID != "4" {
		t.Fatalf("clo = %+v, want Cloudflare", got)
	}
	// Case does not matter.
	if got := filterCiphers(v, "GITHUB"); len(got) != 1 || got[0].ID != "1" {
		t.Fatalf("GITHUB = %+v", got)
	}
}

// recentCiphers lists the items used last, then favorites, then the
// latest changed, without repeats and without the trash.
func TestRecentCiphers(t *testing.T) {
	now := time.Now()
	v := vault.Vault{Ciphers: []vault.Cipher{
		{ID: "a", Name: "A", UpdatedAt: now.Add(-3 * time.Hour)},
		{ID: "b", Name: "B", Favorite: true, UpdatedAt: now.Add(-2 * time.Hour)},
		{ID: "c", Name: "C", UpdatedAt: now},
		{ID: "d", Name: "D", DeletedAt: &now},
		{ID: "e", Name: "E", UpdatedAt: now.Add(-1 * time.Hour)},
	}}
	got := recentCiphers(v, []string{"a", "missing", "a"})
	want := []string{"a", "b", "c", "e"}
	if len(got) != len(want) {
		t.Fatalf("recent = %+v, want %v", got, want)
	}
	for i, id := range want {
		if got[i].ID != id {
			t.Errorf("recent[%d] = %q, want %q", i, got[i].ID, id)
		}
	}
	if len(recentCiphers(v, nil)) > recentLimit {
		t.Errorf("recent list longer than %d", recentLimit)
	}
}

// used puts an ID first and keeps at most recentLimit of them.
func TestUsed(t *testing.T) {
	l := New(nil, nil, nil)
	for i := range recentLimit + 3 {
		l.used(string(rune('a' + i)))
	}
	recent := l.recent.Peek()
	if len(recent) != recentLimit {
		t.Fatalf("recent holds %d, want %d", len(recent), recentLimit)
	}
	if recent[0] != string(rune('a'+recentLimit+2)) {
		t.Errorf("first recent = %q", recent[0])
	}
	l.used("a")
	if recent := l.recent.Peek(); len(recent) != recentLimit || recent[0] != "a" {
		t.Errorf("after reusing a: %q", recent)
	}
}

func TestArchivedExcludedFromQuickAccess(t *testing.T) {
	now := time.Now().UTC()
	v := vault.Vault{Ciphers: []vault.Cipher{
		{ID: "active", Type: vault.TypeLogin, Name: "GitHub Active", Login: &vault.Login{Username: "u1"}},
		{ID: "arch", Type: vault.TypeLogin, Name: "GitHub Archived", Favorite: true, ArchivedAt: &now, Login: &vault.Login{Username: "u2"}},
	}}
	if got := recentCiphers(v, []string{"arch", "active"}); len(got) != 1 || got[0].ID != "active" {
		t.Fatalf("recentCiphers included archived: %+v", got)
	}
	if got := filterCiphers(v, "GitHub"); len(got) != 1 || got[0].ID != "active" {
		t.Fatalf("filterCiphers(GitHub) included archived: %+v", got)
	}
	if got := filterCiphers(v, "is:archived"); len(got) != 0 {
		t.Fatalf("filterCiphers(is:archived) returned archived item: %+v", got)
	}
}
