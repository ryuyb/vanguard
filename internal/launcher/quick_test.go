package launcher

import (
	"runtime"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// The list page's copy shortcuts take the chosen item's fields, whether
// the search field has the focus or not, and the footer says what was
// copied for a moment.
func TestListCopyShortcuts(t *testing.T) {
	_, tt := newDetailTester(t) // login chosen: username avery, password, otp

	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != "avery" {
		t.Fatalf("Cmd+C copied %q, want the username", got)
	}
	if !tt.HasText("✓ Copied username") {
		t.Errorf("the footer does not say the username was copied: %q", tt.Texts())
	}
	tt.Advance(copyFlash)
	if tt.HasText("✓ Copied username") {
		t.Errorf("the copy note stayed after the flash: %q", tt.Texts())
	}

	tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	if got := tt.Clipboard(); got != "s3cret-pass" {
		t.Fatalf("Cmd+Shift+C copied %q, want the password", got)
	}
	if !tt.HasText("✓ Copied password") {
		t.Errorf("the footer does not say the password was copied: %q", tt.Texts())
	}

	tt.Key(ui.Cmd, ui.KeyT)
	if got := tt.Clipboard(); len(got) != 6 || strings.Contains(got, " ") {
		t.Fatalf("Cmd+T copied %q, want a six-digit one-time code without spaces", got)
	}
	if !tt.HasText("✓ Copied one-time code") {
		t.Errorf("the footer does not name the one-time code: %q", tt.Texts())
	}
}

// Cmd+C with text selected in the search field copies the selection, as a
// text field does, and not the chosen item's username.
func TestListCmdCKeepsFieldSelection(t *testing.T) {
	l, tt := newDetailTester(t)
	tt.Type("github")
	tt.Frame()

	l.input.SetTextSelection(0, 3) // "git"
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != "git" {
		t.Fatalf("Cmd+C with a selection copied %q, want the selected text", got)
	}

	// With no selection, Cmd+C copies the chosen item's username again.
	l.input.SetTextSelection(2, 2)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != "avery" {
		t.Fatalf("Cmd+C without a selection copied %q, want the username", got)
	}
}

// The detail page takes the same shortcuts on the item it shows: each
// field's key copies that field and marks its own row, as its button does.
func TestDetailCopyShortcuts(t *testing.T) {
	l, tt := newDetailTester(t)
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if l.detailID.Peek() != "login" {
		t.Fatalf("detailID = %q, want login", l.detailID.Peek())
	}

	tt.Key(ui.Cmd, ui.KeyC)
	if got := tt.Clipboard(); got != "avery" {
		t.Fatalf("Cmd+C on the detail page copied %q, want the username", got)
	}
	if got, want := l.copied.Peek(), detailKey("login", 0); got != want {
		t.Errorf("copied mark = %q, want the username row's %q", got, want)
	}
	tt.Advance(copyFlash)

	tt.Key(ui.Cmd|ui.Shift, ui.KeyC)
	if got := tt.Clipboard(); got != "s3cret-pass" {
		t.Fatalf("Cmd+Shift+C on the detail page copied %q", got)
	}
	if got, want := l.copied.Peek(), detailKey("login", 1); got != want {
		t.Errorf("copied mark = %q, want the password row's %q", got, want)
	}
	tt.Advance(copyFlash)

	tt.Key(ui.Cmd, ui.KeyT)
	if got := tt.Clipboard(); got == "JBSWY3DPEHPK3PXP" || len(got) != 6 || strings.Contains(got, " ") {
		t.Fatalf("Cmd+T on the detail page copied %q, want a six-digit one-time code without spaces", got)
	}

	// Each field with a shortcut shows its keys at the row's end, one cap
	// each: ⇧ ⌘ C for the password on macOS, Shift Ctrl C elsewhere.
	texts := tt.Texts()
	var wants [][]string
	if runtime.GOOS == "darwin" {
		wants = [][]string{{"⌘", "C"}, {"⇧", "⌘", "C"}, {"⌘", "T"}}
	} else {
		wants = [][]string{{"Ctrl", "C"}, {"Ctrl", "Shift", "C"}, {"Ctrl", "T"}}
	}
	for _, want := range wants {
		if !hasRun(texts, want) {
			t.Errorf("the detail page does not show the %v keycaps: %q", want, texts)
		}
	}
}

// A card has no field a shortcut takes: the keys copy nothing there, and
// the list footer names none of them.
func TestQuickCopySkipsMissingField(t *testing.T) {
	l, tt := newDetailTester(t)
	l.chosen.Set("card")
	tt.Frame()
	tt.SetClipboard("before")
	for _, k := range []struct {
		mods ui.Modifiers
		key  ui.Key
	}{
		{ui.Cmd, ui.KeyC},
		{ui.Cmd | ui.Shift, ui.KeyC},
		{ui.Cmd, ui.KeyT},
	} {
		tt.Key(k.mods, k.key)
		if got := tt.Clipboard(); got != "before" {
			t.Fatalf("mods %v key %v on the card copied %q, want nothing", k.mods, k.key, got)
		}
	}
	if tt.HasText("Username") || tt.HasText("Password") || tt.HasText("TOTP") {
		t.Errorf("the footer names a copy the card does not have: %q", tt.Texts())
	}
	if !tt.HasText("Details") {
		t.Errorf("the footer does not name Details: %q", tt.Texts())
	}
}

// hasRun reports whether texts holds want as neighbouring entries.
func hasRun(texts, want []string) bool {
	for i := 0; i+len(want) <= len(texts); i++ {
		ok := true
		for j := range want {
			if texts[i+j] != want[j] {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}
