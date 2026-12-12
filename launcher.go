package main

import (
	"cmp"
	"encoding/json"
	"log"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// launcher is the quick-access panel the shortcut summons: a search field
// over the apps the user opens most. Summoned with nothing typed, it shows
// what was used last, as Spotlight does before a search.
type launcher struct {
	win   *mygo.Window
	input ui.Element
	tray  *mygo.Tray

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
	// rule, and the list's padding above and below its rows.
	chromeHeight = 79 + 33 + 16
	rowHeight    = 46
	// sectionHeight is the rule and label above the apps used last, which
	// a search does not show.
	sectionHeight = 29
)

var searchIcon = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="7"/><path d="m21 21-4.3-4.3"/></svg>`))

var (
	panelPage = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Gap(0))
	search    = s.Of(s.Direction(s.Horizontal), s.Padding(18, 20), s.Gap(14), s.Align(s.Center))
	glass     = s.Of(s.Width(24), s.Height(24), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
	input     = s.Of(s.Grow(1), s.FontSize(24), s.Background(s.Transparent), s.BorderColor(s.Transparent), s.Focused(s.BorderColor(s.Transparent)))
	// results grows into the room the panel gives it, and asks for no more
	// than its rows: the panel is as tall as they are.
	results = s.Of(s.Grow(1), s.Basis(0))
	list    = s.Of(s.Grow(1), s.Padding(8), s.Background(s.Transparent))
	// empty is the note the panel shows in place of results.
	empty  = s.Of(s.Padding(12), s.FontSize(13), s.TextColor(s.Palette.TextMuted))
	row    = s.Of(s.Direction(s.Horizontal), s.Padding(8, 12), s.Gap(12), s.Align(s.Center), s.Radius(10), s.Width(s.Fill))
	rowSel = s.Of(row, s.Background(s.Palette.Accent), s.TextColor(s.Palette.AccentText))
	icon   = s.Of(s.Width(iconSize), s.Height(iconSize), s.NoShrink(true))
	names  = s.Of(s.Grow(1), s.Gap(2))
	name   = s.SingleLine(true)
	place  = s.Of(s.FontSize(11), s.SingleLine(true), s.Opacity(0.7))
	footer = s.Of(s.Direction(s.Horizontal), s.Padding(12, 20), s.Gap(16), s.Align(s.Center))
	hint   = s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	// section labels the list before a search.
	section = s.Of(s.Padding(12, 12, 4), s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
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

// view makes the panel's interface, once at creation.
func (l *launcher) view() {
	c := ui.Current()
	l.results = ui.NewMemoFunc(func() []mygo.InstalledApp { return l.find() }, slices.Equal)
	// The loop steps the height as the results change. It starts stopped,
	// and closes with the window. The preference is read once here, not
	// tracked: a step does not bind to it, and reading it bound would
	// rebuild the view whenever the desktop's settings change.
	l.reduceMotion = ui.Untrack(func() bool { return c.Preferences().ReduceMotion })
	l.frame = ui.OnFrame(l.step)
	l.frame.Stop()
	// The first row is chosen as the results change, so that Enter opens
	// it at once.
	// A new set of rows starts at its top: the list would otherwise scroll
	// along with the row that was at the top, which a search leaves
	// somewhere in the middle of its results.
	ui.WatchFunc(l.results.Get, func(r, _ []mygo.InstalledApp) {
		if len(r) > 0 {
			l.chosen.Set(r[0].Path)
		} else {
			l.chosen.Set("")
		}
		if l.list != nil {
			l.list.ScrollTo(0, s.Start)
		}
		l.fit()
	}, slices.Equal)

	vibrant := c.Vibrancy()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vibrant.Get() {
			return s.Background(s.Transparent) // the material shows through
		}
		return s.Attr{}
	}))

	// An Escape clears the query first, then hides the panel, as Spotlight
	// does.
	ui.Shortcut(0, ui.KeyEscape, func() {
		if l.query.Peek() != "" {
			l.query.Set("")
			return
		}
		l.hide()
	})
	ui.Shortcut(0, ui.KeyDown, func() { l.move(1) })
	ui.Shortcut(0, ui.KeyUp, func() { l.move(-1) })
	ui.Shortcut(0, ui.KeyEnter, l.open)
	ui.Shortcut(ui.Cmd, ui.KeyQ, mygo.App.Quit)

	ui.Column().Style(panelPage).Children(func() {
		ui.Row().Style(search).Children(func() {
			ui.Icon(searchIcon).Style(glass)
			l.input = ui.TextInput(l.query).Placeholder("Search apps and commands").OnSubmit(l.open).
				Label("Search apps").Style(input)
		})
		ui.Divider()
		ui.Box().Style(results).Children(func() {
			// The heading says what the rows are only before a search: the
			// apps used last. A search's results speak for themselves.
			ui.Show(func() bool { return l.query.Get() == "" && len(l.results.Get()) > 0 }, func() {
				ui.Text("Recent").Style(section)
			})
			// The list and the note take turns: the list alone grows, so
			// the note stays under the heading.
			found := func() bool { return len(l.results.Get()) > 0 }
			ui.Show(found, func() {
				l.list = ui.List(l.results, func(a mygo.InstalledApp) string { return a.Path }, l.row).
					Select(l.chosen).RowLabel(func(a mygo.InstalledApp) string { return a.Name }).
					RowStyle(s.Of(s.Padding(0), s.Background(s.Transparent))).
					OnActivate(func(mygo.InstalledApp) { l.open() }).Style(list)
			})
			ui.Show(func() bool { return !found() }, func() {
				ui.Text(func() string {
					if l.loading.Get() {
						return "Finding apps…"
					}
					if l.query.Get() == "" {
						return "No apps used yet — search to open one."
					}
					return "No apps found."
				}).Style(empty)
			})
		})
		ui.Row().Style(footer).Children(func() {
			ui.Text(keys(launcherShortcut)+" to show or hide").Style(hint, s.Grow(1))
			ui.Text("↑↓ Choose   ↵ Open   esc Clear").Style(hint)
		})
	})
}

// keys spells the shortcut the way the platform writes it: ⌘⇧Space on
// macOS, the plain accelerator elsewhere.
func keys(acc string) string {
	if runtime.GOOS != "darwin" {
		return acc
	}
	return strings.NewReplacer(
		"CmdOrCtrl+", "⌘", "Cmd+", "⌘", "Ctrl+", "⌃",
		"Alt+", "⌥", "Shift+", "⇧", "Space", "Space",
	).Replace(acc)
}

// row shows an app with its icon, its name, and where it is.
func (l *launcher) row(app mygo.InstalledApp, r ui.ListRow) {
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if r.Selected() {
			return rowSel
		}
		return row
	})).Children(func() {
		if bitmap := l.icon(app); bitmap != nil {
			ui.Image(bitmap).Style(icon)
		} else {
			ui.Avatar(app.Name, nil).Style(icon) // its initial
		}
		ui.Column().Style(names).Children(func() {
			ui.Text(app.Name).Style(name)
			ui.Text(where(app)).Style(place)
		})
	})
}

// find returns the apps to show: those matching the query, or the ones used
// last when it is empty.
func (l *launcher) find() []mygo.InstalledApp {
	apps := l.apps.Get()
	if q := strings.TrimSpace(l.query.Get()); q != "" {
		return filter(apps, q)
	}
	byPath := make(map[string]mygo.InstalledApp, len(apps))
	for _, app := range apps {
		byPath[app.Path] = app
	}
	var out []mygo.InstalledApp
	for _, path := range l.recent {
		if app, ok := byPath[path]; ok {
			out = append(out, app)
			if len(out) == recentLimit {
				break
			}
		}
	}
	return out
}

// filter ranks the apps matching the query: names starting with it first,
// then those with a word starting with it, those containing it, and those
// with its letters in order, as "vsc" finds Visual Studio Code.
func filter(apps []mygo.InstalledApp, query string) []mygo.InstalledApp {
	q := strings.ToLower(query)
	type ranked struct {
		app  mygo.InstalledApp
		rank int
	}
	var found []ranked
	for _, app := range apps {
		if r := rank(strings.ToLower(app.Name), q); r >= 0 {
			found = append(found, ranked{app, r})
		}
	}
	slices.SortStableFunc(found, func(a, b ranked) int { return cmp.Compare(a.rank, b.rank) })
	out := make([]mygo.InstalledApp, 0, len(found))
	for _, f := range found {
		out = append(out, f.app)
	}
	return out
}

func rank(name, q string) int {
	switch {
	case q == "" || strings.HasPrefix(name, q):
		return 0
	case strings.Contains(name, " "+q) || strings.Contains(name, "-"+q):
		return 1
	case strings.Contains(name, q):
		return 2
	}
	// Its letters in order, as "vsc" finds Visual Studio Code.
	rest := name
	for _, r := range q {
		i := strings.IndexRune(rest, r)
		if i < 0 {
			return -1
		}
		rest = rest[i+len(string(r)):]
	}
	return 3
}

// move chooses the result by from the chosen one.
func (l *launcher) move(by int) {
	results := l.results.Peek()
	n := len(results)
	if n == 0 {
		return
	}
	// The list wraps: Down past the last row is the first, Up past the
	// first is the last.
	i := slices.IndexFunc(results, func(a mygo.InstalledApp) bool { return a.Path == l.chosen.Peek() })
	if i < 0 {
		i = 0
	} else {
		i = ((i+by)%n + n) % n
	}
	l.chosen.Set(results[i].Path)
	if l.list != nil {
		l.list.ScrollTo(i, 0)
	}
}

// open launches the chosen app, notes it as used, and hides the panel: the
// keyboard goes back to the app the user was in before the launched one
// takes it.
func (l *launcher) open() {
	results := l.results.Peek()
	i := slices.IndexFunc(results, func(a mygo.InstalledApp) bool { return a.Path == l.chosen.Peek() })
	if i < 0 {
		return
	}
	app := results[i]
	l.hide()
	l.used(app.Path)
	if err := l.launch(app); err != nil {
		log.Printf("launching %s: %v", app.Name, err)
	}
}

// used puts a path first among those used last, and saves them.
func (l *launcher) used(path string) {
	l.recent = append([]string{path}, slices.DeleteFunc(slices.Clone(l.recent), func(p string) bool { return p == path })...)
	if len(l.recent) > recentLimit {
		l.recent = l.recent[:recentLimit]
	}
	l.saveRecent()
}

// icon returns an app's icon, drawn for the sharpest display the first time
// it shows, and kept.
func (l *launcher) icon(app mygo.InstalledApp) *ui.Bitmap {
	if b, ok := l.icons[app.Path]; ok {
		return b
	}
	scale := 1.0
	for _, d := range mygo.Screen.Displays() {
		scale = max(scale, d.ScaleFactor)
	}
	var bitmap *ui.Bitmap
	// A placeholder while it is drawn, so the row keeps its height.
	if data, err := mygo.Shell.FileIcon(app.Path, int(iconSize*scale)); err == nil {
		bitmap, _ = ui.DecodeBitmap(data)
	}
	l.icons[app.Path] = bitmap
	return bitmap
}

// where says where an app is, shortly.
func where(app mygo.InstalledApp) string {
	dir := filepath.Dir(app.Path)
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(dir, home) {
		return "~" + dir[len(home):]
	}
	for _, system := range []string{"/System/Applications", "/System/Library/CoreServices/Applications", "/System/Library/CoreServices"} {
		if rest, ok := strings.CutPrefix(dir, system); ok {
			return "System" + rest
		}
	}
	return strings.TrimPrefix(dir, "/")
}

// recentFile is where the apps used last are kept, in the user's data
// directory.
func (l *launcher) recentFile() string {
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "recent-apps.json")
}

// loadRecent reads the apps used last, and lists the installed apps on a
// goroutine, as apps may have come or gone since the panel last showed.
func (l *launcher) load() {
	if p := l.recentFile(); p != "" {
		if data, err := os.ReadFile(p); err == nil {
			var paths []string
			if json.Unmarshal(data, &paths) == nil {
				l.recent = paths
			}
		}
	}
	l.loading.Set(true)
	go func() {
		apps, err := mygo.Shell.InstalledApps()
		if err != nil {
			log.Print(err)
		}
		l.win.Update(func() {
			l.apps.Set(apps)
			l.loading.Set(false)
		})
	}()
}

// saveRecent keeps the apps used last for the next launch.
func (l *launcher) saveRecent() {
	p := l.recentFile()
	if p == "" {
		return
	}
	data, err := json.Marshal(l.recent)
	if err != nil {
		return
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		log.Printf("saving recent apps: %v", err)
	}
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

// step moves the panel's height towards the one its rows ask for, and
// reports whether it should step again. A change of one row, as each key
// typed makes, is stepped at once: only a jump of several rows animates,
// so the panel keeps up with the typing.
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
