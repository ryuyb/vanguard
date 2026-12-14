package main

import (
	"os"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The window shows a vault's categories, the items of the chosen one, and
// the chosen item's fields, and follows the choice.
func TestVaultView(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1080, 680)

	if !tt.HasText("All Items") {
		t.Errorf("the sidebar shows no categories: %q", tt.Texts())
	}
	// The detail pane asks for a choice before there is one.
	if !tt.HasText("Choose an item to see its fields") {
		t.Errorf("no empty detail pane: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// Choosing a category narrows the items, and choosing an item shows its
// fields.
func TestChooseCategoryAndItem(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1080, 680)

	// Cards: one item, and the list says how many.
	if err := tt.Click("Cards"); err != nil {
		t.Fatal(err)
	}
	if got := a.category.Peek(); got != "card" {
		t.Fatalf("category = %q, want card", got)
	}
	shown := a.shown.Peek()
	if len(shown) != 1 || shown[0].Name != "Visa •••• 4021" {
		t.Errorf("shown = %+v, want just the card", shown)
	}

	// The chosen item's fields show, its password hidden as dots.
	if err := tt.Click("Visa •••• 4021"); err != nil {
		t.Fatal(err)
	}
	if got := a.selected.Peek(); got != "4" {
		t.Fatalf("selected = %q, want 4", got)
	}
	if !tt.HasText("RYUYB") {
		t.Errorf("the card's username does not show: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// The search field narrows the items of the chosen category, and shows a
// note when nothing matches.
func TestSearch(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1080, 680)

	a.query.Set("cloud")
	tt.Frame()
	shown := a.shown.Peek()
	if len(shown) != 1 || shown[0].Name != "Cloudflare" {
		t.Errorf("shown = %+v, want just Cloudflare", shown)
	}

	a.query.Set("nothing matches this")
	tt.Frame()
	if len(a.shown.Peek()) != 0 {
		t.Errorf("shown = %+v, want none", a.shown.Peek())
	}
	if !tt.HasText("No items match") {
		t.Errorf("no note for an empty search: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// A password shows as dots until it is revealed, and dots again when it is
// hidden.
func TestRevealPassword(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1080, 680)

	a.category.Set("card")
	a.selected.Set("4")
	tt.Frame()

	// The card's password is its expiry, four characters, so four dots.
	if !tt.HasText("••••") {
		t.Errorf("the password does not show as dots: %q", tt.Texts())
	}
	if tt.HasText("09/28") {
		t.Error("the password shows before it is revealed")
	}

	if err := tt.Click("Show"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("09/28") {
		t.Errorf("the password does not show once revealed: %q", tt.Texts())
	}
	if err := tt.Click("Hide"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("09/28") {
		t.Error("the password still shows after Hide")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// The bar the view draws where the title bar was drags the window, and it
// follows the room the window controls take.
func TestTitleBarDrags(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 1080, 680)
	// No controls yet: the bar is a strip of its own.
	if !tt.DragRegionAt(ui.Point{X: 540, Y: 20}) {
		t.Error("the title bar does not drag the window")
	}
	tt.ClickAt(ui.Point{X: 540, Y: 20})
	if n := tt.WindowDrags(); n != 1 {
		t.Errorf("%d drags after a press on the title bar, want 1", n)
	}
	// The content below stays the content's.
	if tt.DragRegionAt(ui.Point{X: 540, Y: 300}) {
		t.Error("the content drags the window")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// The vault keeps what a category holds, favorites first.
func TestMatching(t *testing.T) {
	v := seededVault()
	logins := v.matching("login", "")
	if len(logins) != 4 {
		t.Errorf("%d logins, want 4", len(logins))
	}
	// GitHub and Alma are favorites, and come before the rest.
	if logins[0].Name != "Alma" && logins[0].Name != "GitHub" {
		t.Errorf("first login = %q, want a favorite", logins[0].Name)
	}
	if got := v.matching("favorite", ""); len(got) != 2 {
		t.Errorf("%d favorites, want 2", len(got))
	}
	// The query looks at the name, the username and the URL alike.
	for _, q := range []string{"github", "ryuyb", "dash.cloudflare"} {
		if got := v.matching("all", q); len(got) == 0 {
			t.Errorf("query %q found nothing", q)
		}
	}
}

// A password as dots keeps the length of the password, counted in runes:
// a password of characters outside ASCII still gets one dot each.
func TestMasked(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""},
		{"ab", "••"},
		{"09/28", "•••••"},
		{"密码", "••"},
	} {
		if got := masked(c.in); got != c.want {
			t.Errorf("masked(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// count says how many items a category holds, and it agrees with matching
// on an empty query: the badge and the list tell the same number.
func TestCount(t *testing.T) {
	v := seededVault()
	for _, cat := range []string{"all", "login", "card", "note", "favorite"} {
		if got, want := v.count(cat), len(v.matching(cat, "")); got != want {
			t.Errorf("count(%q) = %d, matching = %d", cat, got, want)
		}
	}
}

// where shortens a path, and a folder that merely starts with the home
// directory is not under it.
func TestWhere(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory:", err)
	}
	for _, c := range []struct{ path, want string }{
		{home + "/Applications/Safari.app", "~/Applications"},
		{home + "2/Applications/X.app", strings.TrimPrefix(home+"2/Applications", "/")},
		{"/System/Applications/Mail.app", "System"},
		{"/System/Applications/Utilities/Terminal.app", "System/Utilities"},
		{"/Applications/Zed.app", "Applications"},
		{"/System/ApplicationsExtra/X.app", "System/ApplicationsExtra"},
	} {
		if got := where(mygo.InstalledApp{Path: c.path}); got != c.want {
			t.Errorf("where(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}
