package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// The view runs without a window in tests, which click and type as a user
// would.
func TestView(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 480, 360)
	if err := tt.Click("+"); err != nil {
		t.Fatal(err)
	}
	if a.count.Peek() != 1 || !tt.HasText("1") {
		t.Errorf("count %d after a click, texts %q", a.count.Peek(), tt.Texts())
	}
	if err := tt.Click("Name"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Ada")
	if !tt.HasText("Hello, Ada!") {
		t.Errorf("texts %q after typing a name", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}

// The bar the view draws where the title bar was drags the window, and it
// follows the room the window controls take.
func TestTitleBarDrags(t *testing.T) {
	a := newApp()
	tt := ui.NewTester(a.view, 480, 360)
	// No controls yet: the bar is a strip of its own.
	if !tt.DragRegionAt(ui.Point{X: 240, Y: 20}) {
		t.Error("the title bar does not drag the window")
	}
	tt.ClickAt(ui.Point{X: 240, Y: 20})
	if n := tt.WindowDrags(); n != 1 {
		t.Errorf("%d drags after a press on the title bar, want 1", n)
	}
	// The content below stays the content's.
	if tt.DragRegionAt(ui.Point{X: 240, Y: 200}) {
		t.Error("the content drags the window")
	}

	// The traffic lights, 14 high, 60 below the top edge: the bar covers
	// them and a little more, so it takes the room they need.
	tt.SetTitleBar(ui.TitleBar{Height: 76, Left: 80, Bottom: 76})
	if !tt.DragRegionAt(ui.Point{X: 240, Y: 60}) {
		t.Error("the title bar stops before the controls end")
	}
	if tt.DragRegionAt(ui.Point{X: 240, Y: 100}) {
		t.Error("the title bar runs past the controls into the content")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read once, outside any binding, at %v", u)
	}
}
