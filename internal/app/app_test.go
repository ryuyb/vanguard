package app

import (
	"strings"
	"testing"
	"time"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

// openVault is the app with the vault open, as a log-in leaves it: the
// tests of the vault's view start there.
func openVault() *app {
	a := newApp()
	a.signIn("Avery", "avery@example.com", "master-password", "", "")
	return a
}

// The window shows a vault's sections, the items of the chosen one, and the
// chosen item's fields, and follows the choice.
func TestVaultView(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	if !tt.HasText("All items") {
		t.Errorf("the rail shows no sections: %q", tt.Texts())
	}
	if !tt.HasText("Work") {
		t.Errorf("the rail shows no folders: %q", tt.Texts())
	}
	// The detail pane asks for a choice before there is one.
	if !tt.HasText("Choose an item to see its fields") {
		t.Errorf("no empty detail pane: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// Choosing a folder and a type narrows the items, and choosing an item shows
// its fields: the two filters are independent, so Work's logins is both.
func TestFolderAndTypeFilter(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	if err := tt.Click("Work"); err != nil {
		t.Fatal(err)
	}
	if got := a.folder.Peek(); got != "work" {
		t.Fatalf("folder = %q, want work", got)
	}

	// Work holds five ciphers before a type narrows them.
	if got := len(a.shown.Peek()); got != 5 {
		t.Errorf("work holds %d ciphers, want 5", got)
	}

	// A type narrows the folder, not replaces it.
	a.kind.Set(vault.TypeLogin)
	tt.Frame()
	shown := a.shown.Peek()
	if len(shown) != 3 {
		t.Fatalf("work's logins = %+v, want 3", shown)
	}
	for _, c := range shown {
		if c.Type != vault.TypeLogin || c.FolderID != "work" {
			t.Errorf("%q is not a work login", c.Name)
		}
	}

	// The counts agree with what the list shows.
	if got := a.vault.Peek().Count(vault.Filter{Scope: vault.ScopeAll, Folder: "work", Type: vault.TypeLogin}); got != 3 {
		t.Errorf("count = %d, want 3", got)
	}

	if err := tt.Click("GitHub"); err != nil {
		t.Fatal(err)
	}
	if got := a.selected.Peek(); got != "1" {
		t.Fatalf("selected = %q, want 1", got)
	}
	if !tt.HasText("avery") {
		t.Errorf("the login's username does not show: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// The scoped search narrows the items of the filter, and shows a note when
// nothing matches.
func TestScopedSearch(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	a.query.Set("cloud")
	tt.Frame()
	shown := a.shown.Peek()
	if len(shown) != 1 || shown[0].Name != "Cloudflare" {
		t.Errorf("shown = %+v, want just Cloudflare", shown)
	}

	a.query.Set("nothing matches this at all")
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

// The global search looks through the whole vault, whatever the filter is,
// so a cipher outside the chosen folder still shows.
func TestGlobalSearch(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	// The window is on Work, where GitHub is.
	a.folder.Set("work")
	tt.Frame()

	// Recovery codes is a note in Personal: the scoped search does not
	// find it from Work.
	a.query.Set("recovery codes")
	tt.Frame()
	if len(a.shown.Peek()) != 0 {
		t.Fatalf("the scoped search found %+v in work", a.shown.Peek())
	}

	// The global search does, without the filter changing.
	a.query.Set("")
	a.globalQuery.Set("recovery codes")
	tt.Frame()
	shown := a.shown.Peek()
	if len(shown) != 1 || shown[0].Name != "Recovery codes" {
		t.Errorf("the global search found %+v, want Recovery codes", shown)
	}
	if got := a.folder.Peek(); got != "work" {
		t.Errorf("folder = %q after a global search, want work", got)
	}
}

// A secret shows as dots until it is revealed, and dots again when it is
// hidden again: each cipher's password is its own.
func TestRevealPassword(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	a.selected.Set("2") // the card, whose code is three characters
	tt.Frame()

	if tt.HasText("812") {
		t.Error("the security code shows before it is revealed")
	}
	if !tt.HasText("•••") {
		t.Errorf("the code does not show as dots: %q", tt.Texts())
	}

	// Reveal lives in the row's right-hand dropdown menu ("More options for
	// Verification Number"): opening it and choosing "Show security code"
	// reveals the value, while clicking the row itself copies it.
	if info, ok := tt.AccessNamed("More options for Verification Number"); ok {
		tt.ClickAt(info.Bounds.Center())
		tt.Frame()
		if err := tt.Click("Show security code"); err != nil {
			t.Fatalf("click Show security code: %v", err)
		}
		tt.Frame()
	} else {
		t.Fatalf("no dropdown trigger for Verification Number")
	}
	if !tt.HasText("812") {
		t.Errorf("the code does not show once revealed: %q", tt.Texts())
	}

	// Clicking the primary row span executes Copy and flashes the highlight.
	if info, ok := tt.AccessNamed("Copy security code"); ok {
		tt.ClickAt(info.Bounds.Center())
		tt.Frame()
		if got := tt.Clipboard(); got != "812" {
			t.Errorf("clipboard = %q, want 812", got)
		}
		tt.Advance(250 * time.Millisecond)
		tt.Frame()
	} else {
		t.Fatalf("no primary Copy button on Verification Number row")
	}

	// The login's password is a different signal: revealing the card's
	// code did not reveal it.
	a.selected.Set("1")
	tt.Frame()
	if !tt.HasText("••••") {
		t.Errorf("the login's password does not show as dots: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// Each type's detail shows its own fields, in the order the vault's clients
// use: a login's websites come after its credentials, an SSH key's private
// key first.
func TestDetailByType(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	for _, c := range []struct {
		id    string
		wants []string
	}{
		{"1", []string{"Username", "Password", "One-Time Code", "Websites", "Notes"}},
		{"2", []string{"Cardholder", "Card Number", "Expiry Date", "Verification Number"}},
		{"3", []string{"Name", "SSN", "Email", "Address"}},
		{"6", []string{"Private Key", "Public Key", "Fingerprint"}},
	} {
		a.selected.Set(c.id)
		tt.Frame()
		for _, want := range c.wants {
			if !tt.HasText(want) {
				t.Errorf("cipher %s does not show %q: %q", c.id, want, tt.Texts())
			}
		}
	}
}

// A note's text is its own field in the card, and is not said again among
// the loose ones: the pane shows it once.
func TestNoteShowsOnce(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	a.selected.Set("7") // Recovery codes, a secure note
	tt.Frame()

	text := "2f9a-11bc-7d3e"
	n := 0
	for _, s := range tt.Texts() {
		if strings.Contains(s, text) {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the note's text shows %d times, want once", n)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// A filter's counts agree with the list it leaves: a badge and its items
// tell the same number.
func TestCount(t *testing.T) {
	v := vault.SeededVault()
	for _, f := range []vault.Filter{
		{Scope: vault.ScopeAll},
		{Scope: vault.ScopeAll, Type: vault.TypeLogin},
		{Scope: vault.ScopeAll, Folder: "work"},
		{Scope: vault.ScopeAll, Folder: "work", Type: vault.TypeLogin},
		{Scope: vault.ScopeFavorites},
		{Scope: vault.ScopeTrash},
	} {
		if got, want := v.Count(f), len(v.Matching(f)); got != want {
			t.Errorf("count(%+v) = %d, matching = %d", f, got, want)
		}
	}
}

// The trash holds what is deleted, and the sections leave it out.
func TestTrash(t *testing.T) {
	v := vault.SeededVault()
	gone := v.Ciphers[0]
	when := vault.Day(2026, time.December, 1)
	gone.DeletedAt = &when
	v.Ciphers[0] = gone

	if got := len(v.Matching(vault.Filter{Scope: vault.ScopeAll})); got != len(v.Ciphers)-1 {
		t.Errorf("the vault shows %d ciphers, want %d", got, len(v.Ciphers)-1)
	}
	if got := len(v.Matching(vault.Filter{Scope: vault.ScopeTrash})); got != 1 {
		t.Errorf("the trash holds %d ciphers, want 1", got)
	}
	if got := v.SearchAll("github"); got != nil {
		t.Errorf("the global search found a deleted cipher: %+v", got)
	}
}

// A password as dots keeps the length of the password, counted in runes: a
// password of characters outside ASCII still gets one dot each.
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

// The top bar keeps clear of the window controls: the user chip stays left
// of the minimize, maximize and close buttons Windows draws in the top-right
// corner, and the rail's entries keep clear of the macOS traffic lights on
// the left.
func TestTopBarClearOfWindowControls(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	chip := func() ui.Rect {
		t.Helper()
		for _, n := range tt.AccessAll() {
			if n.Name == "Avery" && n.Bounds.Y < 44 && n.Bounds.W > 30 {
				return n.Bounds
			}
		}
		t.Fatalf("no user chip in the top bar")
		return ui.Rect{}
	}
	if b := chip(); b.X+b.W > 1080 {
		t.Errorf("the user chip runs off the window: %+v", b)
	}

	// Windows: the controls take the top-right corner (138 DIPs wide).
	tt.SetTitleBar(ui.TitleBar{Height: 32, Right: 138, Bottom: 32})
	tt.Frame()
	if b := chip(); b.X+b.W > 1080-138 {
		t.Errorf("the user chip is under the window controls: right edge %v, limit %v", b.X+b.W, 1080-138)
	}

	// macOS: the traffic lights take the top-left corner; the first rail
	// row keeps below them.
	tt.SetTitleBar(ui.TitleBar{Height: 28, Left: 78, Bottom: 28, ControlsLeft: 12})
	tt.Frame()
	for _, n := range tt.AccessAll() {
		if n.Name == "All items" {
			if n.Bounds.Y < 28 {
				t.Errorf("the rail runs under the traffic lights: %+v", n.Bounds)
			}
			break
		}
	}
}

// Categories live in the middle column's dropdown beside the collapsible search
// icon (not in the sidebar), and clicking the search icon expands the filter
// input while Escape collapses it again.
func TestMiddleToolbarSearchAndCategoryDropdown(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	tt.Frame()

	if tt.HasText("CATEGORIES") {
		t.Fatalf("CATEGORIES section still appears in the sidebar: %q", tt.Texts())
	}
	if a.listSearchOpen.Peek() {
		t.Fatal("list search started expanded")
	}

	// Clicking the search icon expands the scoped filter input.
	if err := tt.Click("Filter items"); err != nil {
		t.Fatalf("click Filter items: %v", err)
	}
	tt.Frame()
	if !a.listSearchOpen.Peek() {
		t.Fatal("list search did not expand after clicking icon")
	}
	tt.Type("cloud")
	tt.Frame()
	if got := len(a.shown.Peek()); got != 1 || a.shown.Peek()[0].Name != "Cloudflare" {
		t.Fatalf("filtered items = %+v, want Cloudflare", a.shown.Peek())
	}

	// Pressing Escape clears the query and collapses back to the icon button.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.query.Peek() != "" || a.listSearchOpen.Peek() {
		t.Fatalf("after Escape: query=%q open=%v, want empty+closed", a.query.Peek(), a.listSearchOpen.Peek())
	}

	// Category dropdown sits beside the search control and filters by type.
	if err := tt.Click("Filter by category"); err != nil {
		t.Fatalf("click Filter by category: %v", err)
	}
	tt.Frame()
	if err := tt.Click("Logins"); err != nil {
		t.Fatalf("click Logins in category dropdown: %v", err)
	}
	tt.Frame()
	if a.kind.Peek() != vault.TypeLogin {
		t.Fatalf("kind = %v, want TypeLogin", a.kind.Peek())
	}
	if a.categoryMenuOpen.Peek() {
		t.Fatal("category dropdown stayed open after selection")
	}
	for _, c := range a.shown.Peek() {
		if c.Type != vault.TypeLogin {
			t.Errorf("non-login item %q shown under Logins filter", c.Name)
		}
	}

	if err := tt.Click("Filter by category"); err != nil {
		t.Fatalf("reopen Filter by category: %v", err)
	}
	tt.Frame()
	if err := tt.Click("All categories"); err != nil {
		t.Fatalf("click All categories: %v", err)
	}
	tt.Frame()
	if a.kind.Peek() != 0 {
		t.Fatalf("kind = %v after All categories, want 0", a.kind.Peek())
	}
}
