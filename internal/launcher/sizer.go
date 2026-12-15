package launcher

import (
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// stepRate is how quickly a height change settles: the exponent of the
// ease out, which covers about 95% of the way in 215ms.
const stepRate = 14.0

// sizer animates a window's height towards the one its content asks for.
// It keeps the top edge where it is, so the window grows and shrinks
// downwards, and knows nothing of what it sizes: a launcher's rows, a
// settings pane's, anything that counts its lines.
//
// It steps in the window's frame loop, not on each ask: a resize takes a
// moment to reach the desktop, and asking for one every frame would leave
// it behind the loop.
type sizer struct {
	win *mygo.Window
	// want is the height the content asks for, and frame the loop that
	// steps the window towards it.
	want  int
	frame *ui.FrameLoop
	// still is set when the desktop asks for less motion: heights are then
	// taken at once.
	still bool
}

// newSizer makes a sizer of win, which is sized as it asks. The frame loop
// belongs to the window's view, so make it there: the loop closes with the
// window.
func newSizer(win *mygo.Window, c *ui.Context) *sizer {
	s := &sizer{win: win}
	// The preference is read once, untracked: a step does not bind to it,
	// and reading it bound would rebuild the view whenever the desktop's
	// settings change.
	s.still = ui.Untrack(func() bool { return c.Preferences().ReduceMotion })
	s.frame = ui.OnFrame(s.step)
	s.frame.Stop()
	return s
}

// Want tells the sizer the height the content asks for, and starts it
// stepping towards it. Nothing animates while the window is out of sight:
// Show sizes it as it opens, so the user never sees it grow from the size
// before.
func (s *sizer) Want(h int) {
	s.want = h
	if s.frame != nil && s.win != nil && s.win.IsVisible() && !s.frame.Running() {
		s.frame.Start() // it stops when the height is reached
	}
}

// Set puts the window at the height h at once, without stepping there.
func (s *sizer) Set(h int) {
	s.want = h
	if s.frame != nil {
		s.frame.Stop()
	}
	s.resize(h)
}

// Sync tells the sizer the window is already at the height h, as the
// caller put it there: it steps from h afterwards, not from the height it
// last asked for.
func (s *sizer) Sync(h int) {
	s.want = h
}

// Stop stops the step where it is.
func (s *sizer) Stop() {
	if s.frame != nil {
		s.frame.Stop()
	}
}

// Height is the height the window has now.
func (s *sizer) Height() int {
	if s.win == nil {
		return 0
	}
	return s.win.Bounds().Height
}

// step moves the window's height towards the one its content asks for, in
// the frame loop.
func (s *sizer) step(f ui.Frame) bool {
	if s.win == nil {
		return false
	}
	h, going := NextHeight(s.Height(), s.want, f.Delta.Seconds(), s.still)
	s.resize(h)
	return going
}

// resize sets the window's height, keeping its top and left where they are.
func (s *sizer) resize(h int) {
	b := s.win.Bounds()
	if b.Height != h {
		s.win.SetBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: b.Width, Height: h})
	}
}

// NextHeight returns where the height h moves to this frame, on its way to
// want over d seconds, and whether it is still going. A change of one row
// or less, as each key typed makes, is taken at once, so the window keeps
// up with the typing; so is every change where motion is reduced.
func NextHeight(h, want int, d float64, reduceMotion bool) (int, bool) {
	switch {
	case h == want:
		return h, false
	case reduceMotion || max(want, h)-min(want, h) <= rowHeight:
		return want, false
	}
	// Ease out: fast at first, settling as it arrives.
	next := h + int(math.Round(float64(want-h)*(1-math.Exp(-stepRate*d))))
	return next, true
}
