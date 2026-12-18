package kbd

import (
	"reflect"
	"runtime"
	"testing"

	"github.com/egoist/mygo/ui"
)

// parts splits a shortcut into one label per key: on macOS the modifier
// symbols lead and the key stays whole; elsewhere the "+"-separated parts.
func TestParts(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("the macOS spelling")
	}
	for _, c := range []struct {
		mods ui.Modifiers
		key  ui.Key
		want []string
	}{
		{ui.Cmd, ui.KeyC, []string{"⌘", "C"}},
		{ui.Cmd | ui.Shift, ui.KeyC, []string{"⇧", "⌘", "C"}},
		{ui.Cmd, ui.KeyT, []string{"⌘", "T"}},
		{0, ui.KeyRight, []string{"→"}},
		{0, ui.KeyEscape, []string{"⎋"}},
		{ui.Cmd, ui.KeyF1, []string{"⌘", "F1"}},
	} {
		if got := parts(c.mods, c.key); !reflect.DeepEqual(got, c.want) {
			t.Errorf("parts(%v, %v) = %q, want %q", c.mods, c.key, got, c.want)
		}
	}
}

// The keycaps draw: a Combo is one row of caps, a Hint adds its words, and
// an empty label leaves the keys alone.
func TestRender(t *testing.T) {
	tt := ui.NewTester(func() {
		ui.Column().Children(func() {
			Combo(ui.Cmd, ui.KeyC)
			Hint(ui.Cmd|ui.Shift, ui.KeyC, "Password")
			Hint(0, ui.KeyEscape, "")
		})
	}, 300, 100)
	tt.Frame()
	texts := tt.Texts()
	var want []string
	if runtime.GOOS == "darwin" {
		want = []string{"⌘", "C", "⇧", "⌘", "C", "Password", "⎋"}
	} else {
		want = []string{"Ctrl", "C", "Ctrl", "Shift", "C", "Password", "Escape"}
	}
	if !reflect.DeepEqual(texts, want) {
		t.Errorf("texts = %q, want %q", texts, want)
	}
}
