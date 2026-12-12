package main

import (
	"log"
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// launcher is the quick-access panel the shortcut summons: a search field
// over the apps the user opens most. Summoned with nothing typed, it shows
// what was used last, as Spotlight does before a search.
//
// The view is in launcher_view.go, the search in launcher_search.go, the
// apps used last in launcher_store.go, and the icons in launcher_icon.go.
type launcher struct {
	win   *mygo.Window
	input ui.Element

	apps    *ui.Signal[[]mygo.InstalledApp]
	query   *ui.Signal[string]
	loading *ui.Signal[bool]
	results *ui.Memo[[]mygo.InstalledApp]
	chosen  *ui.Signal[string]
	list    *ui.ListElement[mygo.InstalledApp, string]
	icons   map[string]*ui.Bitmap

	// recent are the paths of the apps opened last, newest first, as the
	// disk keeps them.
	recent []string
	// want is the height the rows ask for, and frame the loop that steps
	// the window towards it.
	want         int
	frame        *ui.FrameLoop
	reduceMotion bool
	// quitting is set while the app quits, when the panel closes rather
	// than hides.
	quitting bool

	// launch opens an app, and hide hides the panel: the system's and the
	// window's, but in tests.
	launch func(mygo.InstalledApp) error
	hide   func()
}

const (
	launcherShortcut = "CmdOrCtrl+Shift+Space"
	// recentLimit is how many apps the panel shows before a search.
	recentLimit = 8
	iconSize    = 26 // DIPs

	panelWidth = 680
	// The panel is as tall as its rows, within bounds: one row is never
	// taller than it needs, and a long list stops at maxHeight and scrolls.
	minHeight = 150
	maxHeight = 520

	// The heights of the parts that do not change with the rows, in DIPs,
	// as they measure: the search row and its rule, the footer and its
	// rule, and the list's padding above and below its rows. They are
	// measured from the drawn panel: change a padding or a font size above
	// and they change with it.
	chromeHeight = 79 + 33 + 16
	rowHeight    = 46
	// sectionHeight is the rule and label above the apps used last, which
	// a search does not show.
	sectionHeight = 29
)

func newLauncher() *launcher {
	l := &launcher{
		apps:    ui.NewSignalFunc[[]mygo.InstalledApp](nil, nil),
		query:   ui.NewSignal(""),
		loading: ui.NewSignal(false),
		chosen:  ui.NewSignal(""),
		icons:   map[string]*ui.Bitmap{},
		launch:  mygo.Shell.LaunchApp,
	}
	l.hide = func() { l.win.Hide() }
	return l
}

// height is the panel's height for n rows: as tall as them, and no taller
// than maxHeight, where a longer list scrolls within it.
func height(rows, cols int) int {
	h := chromeHeight + rows*rowHeight
	if cols > 0 {
		h += sectionHeight
	}
	return max(minHeight, min(h, maxHeight))
}

// fit moves the panel towards the height its rows ask for, keeping its top
// where it is so that it grows and shrinks downwards, as Spotlight does.
// The window is resized in the frame loop, not here: a resize the desktop
// animates for itself takes a moment to arrive, and asking for one every
// frame would leave it behind.
func (l *launcher) fit() {
	if l.win == nil {
		return
	}
	rows, cols := l.results.Peek(), 0
	if l.query.Peek() == "" {
		cols = 1 // the recent apps keep their heading
	}
	l.want = height(len(rows), cols)
	// Nothing animates while the panel is out of sight: show sizes it as
	// it opens, so the user never sees it grow from the size before.
	if l.frame != nil && l.win.IsVisible() && !l.frame.Running() {
		l.frame.Start() // it stops when the height is reached
	}
}

// step moves the panel's height towards the one its rows ask for, in the
// frame loop.
func (l *launcher) step(f ui.Frame) bool {
	if l.win == nil {
		return false
	}
	h, going := nextHeight(l.win.Bounds().Height, l.want, f.Delta.Seconds(), l.reduceMotion)
	l.resize(h)
	return going
}

// stepRate is how quickly a height change settles: the exponent of the
// ease out, which covers about 95% of the way in 215ms.
const stepRate = 14.0

// nextHeight returns where the height h moves to this frame, on its way to
// want over d seconds, and whether it is still going. A change of one row
// or less, as each key typed makes, is taken at once, so the panel keeps
// up with the typing; so is every change where motion is reduced.
func nextHeight(h, want int, d float64, reduceMotion bool) (int, bool) {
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

// resize sets the panel's height, keeping its top and left where they are.
func (l *launcher) resize(h int) {
	b := l.win.Bounds()
	if b.Height != h {
		l.win.SetBounds(mygo.Rectangle{X: b.X, Y: b.Y, Width: b.Width, Height: h})
	}
}

// show puts the panel on the display the pointer is on, a third of the way
// down as Spotlight does, with an empty query and the keyboard.
func (l *launcher) show() {
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	// Stop the step before anything changes the height, so the panel opens
	// at its size rather than growing to it from the last one.
	if l.frame != nil {
		l.frame.Stop()
	}
	l.query.Set("")
	l.load()
	h := height(len(l.recent), 1)
	l.want = h
	l.win.SetBounds(mygo.Rectangle{
		X:      d.WorkArea.X + (d.WorkArea.Width-panelWidth)/2,
		Y:      d.WorkArea.Y + (d.WorkArea.Height-h)/3,
		Width:  panelWidth,
		Height: h,
	})
	l.input.Focus()
	l.win.Show()
	l.win.Focus()
}

// toggle shows the panel, or hides it when it shows.
func (l *launcher) toggle() {
	if l.win.IsVisible() {
		l.win.Hide()
		return
	}
	l.show()
}

// register binds the shortcut that summons the panel: another app may hold
// it, which the log then says.
func (l *launcher) register() {
	if err := mygo.GlobalShortcut.Register(launcherShortcut, l.toggle); err != nil {
		log.Printf("shortcut %s: %v", launcherShortcut, err)
	}
}

// ready makes the panel, hidden, and binds its shortcut.
func (l *launcher) ready() {
	l.win = mygo.NewWindow(mygo.WindowOptions{
		Title:         "Quick Access",
		Width:         panelWidth,
		Height:        minHeight, // sized to its rows as it shows
		Hidden:        true,
		Panel:         true,
		Frameless:     true,
		Transparent:   true,
		Vibrancy:      mygo.VibrancyGlass,
		CornerRadius:  16,
		DisableResize: true,
		Content:       ui.View(l.view),
	})
	l.win.OnClose(func(e *mygo.CloseEvent) {
		if l.quitting {
			return
		}
		e.PreventDefault()
		l.win.Hide()
	})
	l.win.OnBlur(l.win.Hide)
	l.register()
}
