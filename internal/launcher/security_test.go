package launcher

import (
	"testing"

	"vanguard/internal/vault"

	"github.com/egoist/mygo/ui"
)

func newSecurityLauncher(v vault.Vault) *Launcher {
	vsig := ui.NewSignalFunc(v, func(a, b vault.Vault) bool { return false })
	return New(vsig, func() bool { return true }, func(vault.Cipher) {})
}

func TestQuickAccessSecurityShieldStates(t *testing.T) {
	l := newSecurityLauncher(testVault())
	rev := ui.NewSignal(0)
	count, state := 4, SecurityFinding
	opened, hidden := 0, 0
	l.SecurityRev = rev
	l.SecuritySummary = func() (int, string) { return count, state }
	l.OpenSecurity = func() { opened++ }
	origHide := l.hide
	l.hide = func() {
		hidden++
		origHide()
	}
	tt := ui.NewTester(l.view, panelWidth, 520)
	tt.Frame()

	// Findings: warning shield, pending count and a tooltip; clicking opens
	// the main window's report and hides the panel.
	tip := "Security watchtower · 4 checks need attention"
	if _, ok := tt.Find(tip); !ok {
		t.Fatalf("shield button %q missing: %q", tip, tt.Texts())
	}
	if !tt.HasText("4") {
		t.Errorf("shield badge 4 missing: %q", tt.Texts())
	}
	if err := tt.Click(tip); err != nil {
		t.Fatalf("click shield: %v", err)
	}
	if opened != 1 || hidden != 1 {
		t.Fatalf("shield click opened=%d hidden=%d, want 1/1", opened, hidden)
	}

	// All clear: green check, no numeric badge or warning count.
	count, state = 0, SecurityPassed
	rev.Update(func(n int) int { return n + 1 })
	tt.Frame()
	if _, ok := tt.Find("Security watchtower · All clear"); !ok {
		t.Fatalf("all-clear shield missing: %q", tt.Texts())
	}
	if tt.HasText("0") {
		t.Errorf("all-clear still shows a numeric badge: %q", tt.Texts())
	}
	if _, ok := tt.Find(tip); ok {
		t.Error("old pending tooltip stayed after the summary changed")
	}

	// Empty vault and checking: neutral shield and tooltip.
	count, state = 0, SecurityEmpty
	rev.Update(func(n int) int { return n + 100 })
	tt.Frame()
	if _, ok := tt.Find("Security watchtower"); !ok {
		t.Fatalf("empty shield missing: %q", tt.Texts())
	}
	count, state = 0, SecurityChecking
	rev.Update(func(n int) int { return n + 100 })
	tt.Frame()
	if _, ok := tt.Find("Security watchtower · Checking…"); !ok {
		t.Fatalf("checking shield missing: %q", tt.Texts())
	}

	// Hidden state hides the shield button and disables the ⇧⌘H shortcut.
	count, state = 0, SecurityHidden
	rev.Update(func(n int) int { return n + 100 })
	tt.Frame()
	if _, ok := tt.Find("Security watchtower"); ok {
		t.Errorf("hidden shield still present: %q", tt.Texts())
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	if opened != 1 {
		t.Fatalf("⇧⌘H opened security while hidden: opened=%d, want 1", opened)
	}

	// Singular pluralization for one pending check.
	count, state = 1, SecurityFinding
	rev.Update(func(n int) int { return n + 100 })
	tt.Frame()
	if _, ok := tt.Find("Security watchtower · 1 check needs attention"); !ok {
		t.Fatalf("singular pending tooltip missing: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestQuickAccessSecurityShortcut(t *testing.T) {
	l := newSecurityLauncher(testVault())
	opened := 0
	l.OpenSecurity = func() { opened++ }
	tt := ui.NewTester(l.view, panelWidth, 520)
	tt.Frame()

	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	if opened != 1 {
		t.Fatalf("⇧⌘H opened=%d, want 1", opened)
	}

	// Without the hook the shortcut is a no-op, not a panic.
	l.OpenSecurity = nil
	tt.Key(ui.Cmd|ui.Shift, ui.KeyH)
	if opened != 1 {
		t.Fatalf("shortcut ran without the hook: opened=%d", opened)
	}
}

func TestQuickAccessDetailSecurityStrip(t *testing.T) {
	v := detailVault()
	l := newSecurityLauncher(v)
	rev := ui.NewSignal(0)
	hint := "Weak password · strength 1/4"
	show := true
	opened := ""
	l.SecurityRev = rev
	l.ItemSecurity = func(id string) (string, string) {
		if show && id == "note" {
			return hint, "warning"
		}
		return "", ""
	}
	l.OpenSecurityItem = func(id string) { opened = id }
	tt := ui.NewTester(l.view, panelWidth, 520)
	tt.Frame()

	login := v.ByID("login")
	note := v.ByID("note")
	if got, want := l.detailHeightFor(note), DetailHeightFor(note)+detailSecurityH; got != want {
		t.Fatalf("note detail height with strip = %d, want %d", got, want)
	}
	if got, want := l.detailHeightFor(login), DetailHeightFor(login); got != want {
		t.Fatalf("login detail height = %d, want %d (no strip)", got, want)
	}

	l.chosen.Set("note")
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if l.detailID.Peek() != "note" {
		t.Fatalf("detailID = %q, want note", l.detailID.Peek())
	}
	if !tt.HasText(hint) || !tt.HasText("View security watchtower") {
		t.Fatalf("detail strip missing: %q", tt.Texts())
	}
	if l.size == nil {
		t.Fatal("launcher sizer missing after detail opened")
	}
	if got, want := l.size.want, l.detailHeightFor(note); got != want {
		t.Fatalf("detail height with strip = %d, want %d", got, want)
	}
	if err := tt.Click("View security watchtower"); err != nil {
		t.Fatalf("click security strip: %v", err)
	}
	if opened != "note" {
		t.Fatalf("security strip opened %q, want note", opened)
	}

	// A finding appearing or disappearing while the page is open updates
	// the strip and the height it asks for.
	show = false
	rev.Update(func(n int) int { return n + 1 })
	tt.Frame()
	if tt.HasText(hint) {
		t.Errorf("strip stayed after the finding cleared: %q", tt.Texts())
	}
	if got, want := l.size.want, l.detailHeightFor(note); got != want || got != DetailHeightFor(note) {
		t.Fatalf("height without strip = %d, want %d (%d)", got, want, DetailHeightFor(note))
	}
	show = true
	rev.Update(func(n int) int { return n + 100 })
	tt.Frame()
	if !tt.HasText(hint) {
		t.Errorf("strip did not return with the finding: %q", tt.Texts())
	}
	if got, want := l.size.want, l.detailHeightFor(note); got != want || got != DetailHeightFor(note)+detailSecurityH {
		t.Fatalf("height with strip back = %d, want %d (%d)", got, want, DetailHeightFor(note)+detailSecurityH)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}
