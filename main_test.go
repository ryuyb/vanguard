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

// The panel's height steps towards the one its rows ask for, a frame at a
// time, and lands on it.
func TestNextHeight(t *testing.T) {
	t.Run("one row is taken at once", func(t *testing.T) {
		// Each key typed changes the height by a row: animating that would
		// leave the panel behind the typing.
		h, going := nextHeight(220, 220+rowHeight, 1.0/60, false)
		if h != 220+rowHeight || going {
			t.Errorf("nextHeight = %d, %v; want %d, false", h, going, 220+rowHeight)
		}
	})
	t.Run("a jump animates", func(t *testing.T) {
		// One frame of 60Hz covers part of the way, not all of it.
		h, going := nextHeight(220, 520, 1.0/60, false)
		if !going {
			t.Error("a jump of 300 DIPs landed in one frame")
		}
		if h <= 220 || h >= 520 {
			t.Errorf("height = %d after one frame, want between 220 and 520", h)
		}
	})
	t.Run("it settles", func(t *testing.T) {
		h := 220
		var going bool
		for i := 0; i < 120 && (i == 0 || going); i++ {
			h, going = nextHeight(h, 520, 1.0/60, false)
			if h > 520 {
				t.Fatalf("height overshot to %d", h)
			}
		}
		if h != 520 || going {
			t.Errorf("after 120 frames: height = %d, going = %v; want 520, false", h, going)
		}
	})
	t.Run("shrinking settles", func(t *testing.T) {
		h := 520
		var going bool
		for i := 0; i < 120 && (i == 0 || going); i++ {
			h, going = nextHeight(h, 174, 1.0/60, false)
			if h < 174 {
				t.Fatalf("height undershot to %d", h)
			}
		}
		if h != 174 || going {
			t.Errorf("after 120 frames: height = %d, going = %v; want 174, false", h, going)
		}
	})
	t.Run("motion reduced", func(t *testing.T) {
		// The desktop asked for less motion: the change jumps to its end.
		h, going := nextHeight(220, 520, 1.0/60, true)
		if h != 520 || going {
			t.Errorf("nextHeight = %d, %v; want 520, false", h, going)
		}
	})
	t.Run("settled", func(t *testing.T) {
		h, going := nextHeight(312, 312, 1.0/60, false)
		if h != 312 || going {
			t.Errorf("nextHeight = %d, %v; want 312, false", h, going)
		}
	})
}
