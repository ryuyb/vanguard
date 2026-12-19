package app

import (
	"testing"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

// A new login made from the New item dialog lands in the vault, chosen,
// and shows its fields in the detail pane.
func TestNewItem(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	if err := tt.Click("New item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("New item") || !tt.HasText("Username") {
		t.Fatalf("no new-item form: %q", tt.Texts())
	}
	// Name is focused on open: type it, then the username.
	tt.Type("Example")
	clickLabel(t, tt, "Username")
	tt.Type("me")
	clickLabel(t, tt, "Password")
	tt.Type("secret")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	v := a.vault.Peek()
	if len(v.Ciphers) != 9 {
		t.Fatalf("ciphers = %d, want 9", len(v.Ciphers))
	}
	c := v.ByID(a.selected.Peek())
	if c.Name != "Example" || c.Type != vault.TypeLogin || c.Login == nil {
		t.Fatalf("new cipher = %+v", c)
	}
	if c.Login.Username != "me" || c.Login.Password != "secret" {
		t.Errorf("login = %+v", *c.Login)
	}
	if !tt.HasText("Example") {
		t.Errorf("the new item does not show: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
}

// Edit changes the chosen item and keeps its ID and CreatedAt.
func TestEditItem(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	a.selected.Set("1")
	tt.Frame()
	before := a.vault.Peek().ByID("1")
	if err := tt.Click("Edit item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Edit Login") {
		t.Fatalf("no edit form: %q", tt.Texts())
	}
	// Replace the name field's text.
	clickLabel(t, tt, "Name")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("GitHub Work")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	after := a.vault.Peek().ByID("1")
	if after.Name != "GitHub Work" {
		t.Errorf("name = %q, want GitHub Work", after.Name)
	}
	if !after.CreatedAt.Equal(before.CreatedAt) {
		t.Errorf("CreatedAt changed: %v -> %v", before.CreatedAt, after.CreatedAt)
	}
	if after.Login == nil || after.Login.Username != before.Login.Username {
		t.Errorf("username lost: %+v", after.Login)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// Trash from the list's menu, restore from the trash's, and delete for good
// with the confirmation.
func TestTrashAndDelete(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	if err := tt.RightClick("GitHub"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Move to trash"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := len(a.vault.Peek().Matching(vault.Filter{Scope: vault.ScopeAll})); got != 7 {
		t.Errorf("items after trash = %d, want 7", got)
	}
	a.scope.Set(vault.ScopeTrash)
	tt.Frame()
	if err := tt.RightClick("GitHub"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Restore"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.vault.Peek().ByID("1").DeletedAt != nil {
		t.Error("restore left the item in the trash")
	}
	// Trash again, then delete for good through the confirm.
	a.vault.Update(func(v vault.Vault) vault.Vault { return v.Trash("1", true) })
	tt.Frame()
	if err := tt.RightClick("GitHub"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Delete permanently"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Delete “GitHub”?") {
		t.Fatalf("no confirmation: %q", tt.Texts())
	}
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.vault.Peek().ByID("1").ID != "" {
		t.Error("the item was not deleted")
	}
}

// New folder, rename folder, delete folder: its items stay.
func TestFolderDialogs(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	if err := tt.Click("New folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	clickLabel(t, tt, "Name")
	tt.Type("Finance")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.vault.Peek().FolderName("finance") != "Finance" {
		t.Errorf("folders = %+v", a.vault.Peek().Folders)
	}
	if !tt.HasText("Finance") {
		t.Errorf("the new folder does not show: %q", tt.Texts())
	}

	if err := tt.RightClick("Finance"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Rename folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	clickLabel(t, tt, "Name")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("Bills")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.vault.Peek().FolderName("finance") != "Bills" {
		t.Errorf("folder name = %q", a.vault.Peek().FolderName("finance"))
	}

	if err := tt.RightClick("Bills"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Delete folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.vault.Peek().FolderName("finance") != "" {
		t.Error("the folder was not deleted")
	}
}

// clickLabel clicks a field's label, which focuses its input.
func clickLabel(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("clicking %q: %v", label, err)
	}
	tt.Frame()
}

// A click on the hero's star adds the item to favorites or takes it out,
// without opening a menu, and the list's order and the rail's count follow.
func TestFavoriteToggle(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	a.selected.Set("5") // Alma: not a favorite
	tt.Frame()

	info, ok := tt.AccessNamed("Add to favorites")
	if !ok {
		t.Fatalf("no star button in the hero: %q", tt.Texts())
	}
	tt.ClickAt(info.Bounds.Center())
	tt.Frame()
	if !a.vault.Peek().ByID("5").Favorite {
		t.Fatal("the star did not add the item to favorites")
	}
	// The menu no longer holds the star: the list's context menu offers
	// Edit and trash only.
	if err := tt.RightClick("Alma"); err != nil {
		t.Fatal(err)
	}
	for _, item := range tt.Menu() {
		if item == "Add to favorites" || item == "Remove from favorites" {
			t.Errorf("the context menu still holds %q: %q", item, tt.Menu())
		}
	}
	tt.CloseMenu()

	// A click again takes it out.
	a.selected.Set("5")
	tt.Frame()
	info, ok = tt.AccessNamed("Remove from favorites")
	if !ok {
		t.Fatalf("no star button after favoriting: %q", tt.Texts())
	}
	tt.ClickAt(info.Bounds.Center())
	tt.Frame()
	if a.vault.Peek().ByID("5").Favorite {
		t.Error("the star did not remove the item from favorites")
	}

	// The list's star toggles it too: the Alma row's star in the list
	// column, whose label is "Add to favorites".
	found := false
	for _, n := range tt.AccessAll() {
		if n.Name == "Add to favorites" && n.Bounds.X < 450 {
			tt.ClickAt(n.Bounds.Center())
			tt.Frame()
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no row star for Alma: %q", tt.Texts())
	}
	if !a.vault.Peek().ByID("5").Favorite {
		t.Error("the row's star did not toggle the favorite")
	}
}

// A folder name may hold levels, split by / or \: "Work/Dev" makes Dev under
// Work, shows nested in the rail once Work is open, and choosing Work shows
// what its subfolder holds too.
func TestFolderHierarchy(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	// Create "Work/Dev" through the New folder dialog.
	if err := tt.Click("New folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	clickLabel(t, tt, "Name")
	tt.Type("Work/Dev")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	v := a.vault.Peek()
	dev, ok := v.FolderByPath("Work/Dev")
	if !ok {
		t.Fatalf("Work/Dev was not added: %+v", v.Folders)
	}
	if _, ok := v.FolderByPath("Work"); !ok {
		t.Fatalf("the parent Work did not survive: %+v", v.Folders)
	}
	// The tree nests Dev under Work: the root holds Work only, and Work
	// holds Dev.
	roots := v.FolderTree()
	if len(roots) != 2 {
		t.Fatalf("roots = %d, want Work and Personal: %+v", len(roots), roots)
	}
	var work vault.FolderNode
	for _, n := range roots {
		if n.Folder.Name == "Work" {
			work = n
		}
	}
	if len(work.Children) != 1 || work.Children[0].Folder.Name != "Work/Dev" {
		t.Fatalf("Work children = %+v, want Work/Dev", work.Children)
	}
	// Work is open (made open by the save), so Dev shows, indented.
	if !tt.HasText("Dev") {
		t.Errorf("the subfolder does not show: %q", tt.Texts())
	}
	// Collapsing Work hides Dev; expanding shows it again.
	if err := tt.Click("Collapse Work"); err != nil {
		t.Fatalf("no collapse control: %v", err)
	}
	tt.Frame()
	if tt.HasText("Dev") {
		t.Errorf("Dev still shows with Work closed: %q", tt.Texts())
	}
	if err := tt.Click("Expand Work"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Dev") {
		t.Errorf("Dev does not show with Work open: %q", tt.Texts())
	}

	// Put an item in Work/Dev: choosing Work then shows it, as Work covers
	// its subfolders.
	a.vault.Update(func(v vault.Vault) vault.Vault {
		c := v.ByID("1")
		c.FolderID = dev.ID
		return v.Put(c)
	})
	a.folder.Set("work")
	tt.Frame()
	if len(a.shown.Peek()) != 5 {
		t.Errorf("Work shows %d items, want 5 (with Dev's)", len(a.shown.Peek()))
	}
	// Choosing Dev shows just its own item.
	if err := tt.Click("Dev"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(a.shown.Peek()) != 1 {
		t.Errorf("Dev shows %d items, want 1", len(a.shown.Peek()))
	}

	// Renaming Work to Job renames the subfolder too.
	a.vault.Update(func(v vault.Vault) vault.Vault { return v.RenameFolder("work", "Job") })
	tt.Frame()
	v = a.vault.Peek()
	if _, ok := v.FolderByPath("Job"); !ok {
		t.Errorf("Work was not renamed: %+v", v.Folders)
	}
	if _, ok := v.FolderByPath("Job/Dev"); !ok {
		t.Errorf("the subfolder did not follow the rename: %+v", v.Folders)
	}

	// Deleting Job deletes Job/Dev; its items stay, unfiled.
	f, _ := v.FolderByID("work")
	a.removeFolder(f)
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	v = a.vault.Peek()
	if len(v.Folders) != 1 || v.Folders[0].Name != "Personal" {
		t.Errorf("folders after delete = %+v, want Personal only", v.Folders)
	}
	if c := v.ByID("1"); c.FolderID != "" {
		t.Errorf("the item kept folder %q", c.FolderID)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// A subfolder made from a folder's context menu goes under it, with a \ or
// / name normalized, and the folder opens to show it.
func TestNewSubfolder(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	if err := tt.RightClick("Work"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("New subfolder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("New subfolder") {
		t.Fatalf("no subfolder dialog: %q", tt.Texts())
	}
	clickLabel(t, tt, "Name")
	tt.Type(`Client\Web`)
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	v := a.vault.Peek()
	if _, ok := v.FolderByPath("Work/Client"); !ok {
		t.Fatalf("Work/Client missing: %+v", v.Folders)
	}
	if _, ok := v.FolderByPath("Work/Client/Web"); !ok {
		t.Fatalf("the \\ level was not made a level: %+v", v.Folders)
	}
	if !tt.HasText("Web") {
		t.Errorf("the new subfolder does not show: %q", tt.Texts())
	}
}

// The edit form edits an item's custom fields and its re-prompt switch,
// and saves them with the rest of the item.
func TestEditCustomFields(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	a.selected.Set("5") // Alma: no custom fields yet
	tt.Frame()
	if err := tt.Click("Edit item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	scrollFormToFields(tt)
	tt.Frame()

	// Add a field: name it, set its value.
	if err := tt.Click("Add field"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Focus("Field name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Account number")
	if err := tt.Focus("Field value"); err != nil {
		t.Fatal(err)
	}
	tt.Type("A-1234")
	scrollFormToFields(tt)
	// Turn on the re-prompt switch.
	if err := tt.Click("Ask for the master password again"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	c := a.vault.Peek().ByID("5")
	if len(c.Fields) != 1 || c.Fields[0].Name != "Account number" || c.Fields[0].Value != "A-1234" {
		t.Fatalf("fields = %+v", c.Fields)
	}
	if c.Fields[0].Type != vault.FieldText {
		t.Errorf("field type = %v, want text", c.Fields[0].Type)
	}
	if c.Reprompt != 1 {
		t.Errorf("Reprompt = %d, want 1", c.Reprompt)
	}
	if !tt.HasText("Account number") {
		t.Errorf("the new field does not show in the detail: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}

	// Edit it again: since Reprompt is enabled, confirm the master password
	// first, then remove the field and turn the re-prompt off.
	a.selected.Set("5")
	tt.Frame()
	if err := tt.Click("Edit item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Master password required") {
		t.Fatalf("expected reprompt dialog before editing protected item: %q", tt.Texts())
	}
	tt.Type("master-password")
	if err := tt.Click("Verify"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	scrollFormToFields(tt)
	tt.Frame()
	if err := tt.Click("Remove field"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Ask for the master password again"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	c = a.vault.Peek().ByID("5")
	if len(c.Fields) != 0 {
		t.Errorf("fields after removing = %+v", c.Fields)
	}
	if c.Reprompt != 0 {
		t.Errorf("Reprompt = %d, want 0", c.Reprompt)
	}
}

// A hidden custom field is made from the kind picker, its value typed into
// a password field, and it reads as text in the saved item.
func TestHiddenCustomField(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	a.selected.Set("5")
	tt.Frame()
	if err := tt.Click("Edit item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	scrollFormToFields(tt)
	tt.Frame()
	if err := tt.Click("Add field"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Focus("Field name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("PIN")
	if err := tt.Focus("Field value"); err != nil {
		t.Fatal(err)
	}
	tt.Type("4321")
	// Change the kind to Hidden.
	setKind(t, tt, "Text", "Hidden")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	c := a.vault.Peek().ByID("5")
	if len(c.Fields) != 1 || c.Fields[0].Type != vault.FieldHidden || c.Fields[0].Value != "4321" {
		t.Fatalf("fields = %+v", c.Fields)
	}
}

// setKind opens the field-kind select that shows from and chooses to.
func setKind(t *testing.T, tt *ui.Tester, from, to string) {
	t.Helper()
	// The select is the one labelled "Field kind" showing from.
	var target *ui.AccessInfo
	for _, n := range tt.AccessAll() {
		if n.Name == "Field kind" && n.Value == from {
			cp := n
			target = &cp
			break
		}
	}
	if target == nil {
		t.Fatalf("no field-kind select showing %q", from)
	}
	tt.ClickAt(target.Bounds.Center())
	tt.Frame()
	if err := tt.Click(to); err != nil {
		t.Fatalf("choosing %q: %v", to, err)
	}
	tt.Frame()
}

// scrollFormToFields scrolls the item dialog's body down to the custom
// fields at its end.
func scrollFormToFields(tt *ui.Tester) {
	// Scroll the middle of the dialog's scroll area down a lot.
	for i := 0; i < 12; i++ {
		tt.Scroll(ui.Point{X: 540, Y: 420}, 0, 300)
	}
}

// The global search shows its results in a panel under the field: ↓ and ↑
// move the choice, Enter opens the chosen one and closes the panel, a
// click on a row does the same, and Escape closes it and clears the query.
func TestGlobalSearchPanel(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	a.globalOpen.Set(true)
	tt.Frame()
	if !tt.HasText("Type to search") {
		t.Errorf("no prompt before typing: %q", tt.Texts())
	}
	a.globalQuery.Set("rec")
	tt.Frame()
	if !tt.HasText("Recovery codes") {
		t.Fatalf("no result for rec: %q", tt.Texts())
	}

	// A query with two matches: ↓ chooses the second, ↑ goes back to the
	// first.
	a.globalQuery.Set("avery")
	tt.Frame()
	res := a.globalResults.Peek()
	if len(res) < 2 {
		t.Fatalf("results for avery = %+v, want several", res)
	}
	first := res[0].ID
	second := res[1].ID
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if got := a.globalChosen().ID; got != second {
		t.Errorf("after ↓ chosen = %q, want %q", got, second)
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if got := a.globalChosen().ID; got != first {
		t.Errorf("after ↑ chosen = %q, want %q", got, first)
	}

	// Enter opens the chosen one and closes the search.
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.selected.Peek() != first {
		t.Errorf("selected = %q, want %q", a.selected.Peek(), first)
	}
	if a.globalOpen.Peek() || a.globalQuery.Peek() != "" {
		t.Errorf("after Enter: open %v, query %q", a.globalOpen.Peek(), a.globalQuery.Peek())
	}

	// A click on a row chooses it too.
	a.globalOpen.Set(true)
	a.globalQuery.Set("recovery")
	tt.Frame()
	if err := tt.Click("Recovery codes"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.globalOpen.Peek() || a.globalQuery.Peek() != "" {
		t.Errorf("after a click: open %v, query %q", a.globalOpen.Peek(), a.globalQuery.Peek())
	}

	// Escape closes and clears even with text in the field.
	a.globalOpen.Set(true)
	a.globalQuery.Set("rec")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.globalOpen.Peek() || a.globalQuery.Peek() != "" {
		t.Errorf("after Escape: open %v, query %q", a.globalOpen.Peek(), a.globalQuery.Peek())
	}

	// A query with no match says so.
	a.globalOpen.Set(true)
	a.globalQuery.Set("zzzz-nothing")
	tt.Frame()
	if !tt.HasText("No items match") {
		t.Errorf("no empty-result note: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
	if se := tt.StaticEffects(); len(se) > 0 {
		t.Errorf("static effects: %v", se)
	}
}
