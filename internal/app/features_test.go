package app

import (
	"testing"
	"time"
	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

func TestRepromptGuardsCopyAndReveal(t *testing.T) {
	a := openVault()
	a.vault.Update(func(v vault.Vault) vault.Vault {
		c := v.ByID("1")
		c.Reprompt = 1
		return v.Put(c)
	})
	tt := ui.NewTester(a.view, 1080, 680)
	a.selected.Set("1")
	tt.Frame()

	// Attempting to copy password on a Reprompt item opens the dialog instead of copying.
	if err := tt.Click("Copy password"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Master password required") {
		t.Fatalf("expected reprompt dialog: %q", tt.Texts())
	}
	if got := tt.Clipboard(); got != "" {
		t.Fatalf("clipboard populated before verification: %q", got)
	}

	// Wrong password fails.
	tt.Type("wrong-pw")
	if err := tt.Click("Verify"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.repromptReq.Peek() == nil {
		t.Fatal("dialog closed on wrong password")
	}

	// Replace with correct password and verify.
	clickLabel(t, tt, "Master password")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("master-password")
	if err := tt.Click("Verify"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.repromptReq.Peek() != nil {
		t.Fatal("dialog still open after correct password")
	}
	if got := tt.Clipboard(); got != "gh-token-3f9a2c7e1b5d8406" {
		t.Fatalf("clipboard = %q, want password", got)
	}
}

func TestPasswordHistoryRecordAndRestore(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)
	a.selected.Set("1")
	tt.Frame()

	origPw := a.vault.Peek().ByID("1").Login.Password
	// Edit GitHub and change its password.
	if err := tt.Click("Edit item"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	clickLabel(t, tt, "Password")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("new-strong-password-2026")
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	updated := a.vault.Peek().ByID("1")
	if len(updated.PasswordHistory) != 1 || updated.PasswordHistory[0].Password != origPw {
		t.Fatalf("PasswordHistory = %+v, want [%q]", updated.PasswordHistory, origPw)
	}
	if !tt.HasText("Password history (1)") {
		t.Fatalf("detail pane missing password history button: %q", tt.Texts())
	}

	// Open Password history dialog and restore the previous password.
	if err := tt.Click("Password history (1)"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Password history") {
		t.Fatalf("history dialog did not open: %q", tt.Texts())
	}
	if err := tt.Click("Restore"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// Confirm restore alert.
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	restored := a.vault.Peek().ByID("1")
	if restored.Login.Password != origPw {
		t.Fatalf("restored password = %q, want %q", restored.Login.Password, origPw)
	}
	if len(restored.PasswordHistory) != 2 || restored.PasswordHistory[0].Password != "new-strong-password-2026" {
		t.Fatalf("history after restore = %+v", restored.PasswordHistory)
	}
}

func TestCardBrandIdentityAddress3AndLinkedField(t *testing.T) {
	a := openVault()
	lid := vault.LinkedLoginUsername
	a.vault.Update(func(v vault.Vault) vault.Vault {
		c := v.ByID("1")
		c.Fields = append(c.Fields, vault.Field{Name: "Login ID", Type: vault.FieldLinked, LinkedID: &lid})
		return v.Put(c)
	})
	tt := ui.NewTester(a.view, 1080, 680)

	// Linked field shows in detail pane.
	a.selected.Set("1")
	tt.Frame()
	if !tt.HasText("Linked to Username") {
		t.Fatalf("linked field missing in detail: %q", tt.Texts())
	}

	// Card Brand shows in detail pane.
	a.selected.Set("2")
	tt.Frame()
	if !tt.HasText("Brand") || !tt.HasText("Visa") {
		t.Fatalf("card brand missing in detail: %q", tt.Texts())
	}

	// Identity Address3 is editable via draft and persists.
	id3 := a.vault.Peek().ByID("3")
	d := newDraft(id3)
	d.address3.Set("Suite 9B")
	saved := d.cipher(id3.Name)
	if saved.Identity == nil || saved.Identity.Address3 != "Suite 9B" {
		t.Fatalf("Address3 not saved: %+v", saved.Identity)
	}
}

func TestCloneMoveSortNoFolderBulkAndEmptyTrash(t *testing.T) {
	a := openVault()
	tt := ui.NewTester(a.view, 1080, 680)

	// Move Alma ("5") to No folder, then verify No folder rail filter finds it.
	a.moveCiphersToFolder([]string{"5"}, "")
	tt.Frame()
	if err := tt.Click("No folder"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.shown.Peek(); len(got) != 1 || got[0].ID != "5" {
		t.Fatalf("No folder filter = %+v, want only Alma", got)
	}

	// Back to All items, test SortNameDesc.
	a.folder.Set("")
	a.setSortPreference(vault.SortNameDesc)
	tt.Frame()
	if got := a.shown.Peek(); len(got) == 0 || got[0].Name != "Work SSH key" {
		t.Fatalf("SortNameDesc first item = %+v, want Work SSH key", got[0].Name)
	}

	// Multi-select bulk trash + Empty trash.
	a.selectedMany.Replace("4", "5")
	tt.Frame()
	if !tt.HasText("2 items selected") {
		t.Fatalf("multi-select panel missing: %q", tt.Texts())
	}
	a.trashMany([]string{"4", "5"}, true)
	tt.Frame()
	if got := a.vault.Peek().Count(vault.Filter{Scope: vault.ScopeTrash}); got != 2 {
		t.Fatalf("trash count = %d, want 2", got)
	}

	// Empty trash removes all trashed items.
	a.scope.Set(vault.ScopeTrash)
	tt.Frame()
	if err := tt.Click("Empty trash"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Delete"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := a.vault.Peek().Count(vault.Filter{Scope: vault.ScopeTrash}); got != 0 {
		t.Fatalf("trash count after empty = %d, want 0", got)
	}
	if a.vault.Peek().ByID("4").ID != "" || a.vault.Peek().ByID("5").ID != "" {
		t.Fatal("trashed ciphers still exist after empty trash")
	}

	// Clone item opens prefilled New Item draft.
	c1 := a.vault.Peek().ByID("1")
	a.cloneCipher(c1)
	tt.Frame()
	if !a.newOpen.Peek() {
		t.Fatal("clone did not open new item dialog")
	}
	if err := tt.Click("Save"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if cloned := a.vault.Peek().ByID(a.selected.Peek()); cloned.Name != "GitHub - Clone" {
		t.Fatalf("cloned cipher = %+v", cloned)
	}

	// Silence unused import warning if needed.
	_ = time.Now()
}
