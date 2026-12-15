package launcher

import "testing"

// The sizer's heights step towards the one the content asks for, a frame at
// a time, and land on it.
func TestNextHeight(t *testing.T) {
	t.Run("one row is taken at once", func(t *testing.T) {
		// Each key typed changes the height by a row: animating that would
		// leave the window behind the typing.
		h, going := NextHeight(220, 220+rowHeight, 1.0/60, false)
		if h != 220+rowHeight || going {
			t.Errorf("nextHeight = %d, %v; want %d, false", h, going, 220+rowHeight)
		}
	})
	t.Run("a jump animates", func(t *testing.T) {
		// One frame of 60Hz covers part of the way, not all of it.
		h, going := NextHeight(220, 520, 1.0/60, false)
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
			h, going = NextHeight(h, 520, 1.0/60, false)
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
			h, going = NextHeight(h, 174, 1.0/60, false)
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
		h, going := NextHeight(220, 520, 1.0/60, true)
		if h != 520 || going {
			t.Errorf("nextHeight = %d, %v; want 520, false", h, going)
		}
	})
	t.Run("settled", func(t *testing.T) {
		h, going := NextHeight(312, 312, 1.0/60, false)
		if h != 312 || going {
			t.Errorf("nextHeight = %d, %v; want 312, false", h, going)
		}
	})
}

// A panel's height is as tall as its rows, within the bounds, and the rule
// and label above the recent items take room of their own.
func TestHeight(t *testing.T) {
	for _, c := range []struct {
		rows, cols, want int
		why              string
	}{
		// No rows still keeps the heading's room: 157, just over the 150
		// minHeight, which is the floor a shorter chrome would need.
		{0, 1, chromeHeight + sectionHeight, "no rows, heading and note"},
		{1, 0, chromeHeight + rowHeight, "one result, no heading"},
		{1, 1, chromeHeight + rowHeight + sectionHeight, "one recent app, with its heading"},
		{3, 0, chromeHeight + 3*rowHeight, "three results"},
		{100, 0, maxHeight, "a long list stops at maxHeight and scrolls"},
	} {
		if got := HeightFor(c.rows, c.cols); got != c.want {
			t.Errorf("height(%d, %d) = %d, want %d: %s", c.rows, c.cols, got, c.want, c.why)
		}
	}
}
