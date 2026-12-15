package main

import (
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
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

// view makes the panel's interface, once at creation.
func (l *launcher) view() {
	c := ui.Current()
	l.results = ui.NewMemoFunc(func() []mygo.InstalledApp { return l.find() }, slices.Equal)
	// The sizer steps the height as the rows change. Its frame loop belongs
	// to this view, so it is made here, and closes with the window.
	l.size = newSizer(l.win, c)

	l.watchResults()
	l.bindKeys()
	// The material shows through the root when the window is vibrant.
	vibrant := c.Vibrancy()
	c.Root().Style(s.Dynamic(func() s.Attr {
		if vibrant.Get() {
			return s.Background(s.Transparent)
		}
		return s.Attr{}
	}))

	ui.Column().Style(panelPage).Children(func() {
		l.searchRow()
		ui.Divider()
		l.resultsPane()
		l.footer()
	})
}

// watchResults keeps the choice, the scroll and the height with the rows:
// the first row is chosen as they change, so that Enter opens it at once,
// and a new set of rows starts at its top, since the list would otherwise
// scroll along with the row that was at the top.
func (l *launcher) watchResults() {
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
}

// bindKeys binds the panel's keys. Escape clears the query first, then
// hides the panel, as Spotlight does.
func (l *launcher) bindKeys() {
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
}

// searchRow is the field the user types a query into, over the magnifier.
func (l *launcher) searchRow() {
	ui.Row().Style(search).Children(func() {
		ui.Icon(searchIcon).Style(glass)
		l.input = ui.TextInput(l.query).Placeholder("Search apps and commands").OnSubmit(l.open).
			Label("Search apps").Style(input)
	})
}

// resultsPane holds the rows, or the note that says why there are none.
func (l *launcher) resultsPane() {
	ui.Box().Style(results).Children(func() {
		found := func() bool { return len(l.results.Get()) > 0 }
		// The heading says what the rows are only before a search: the
		// apps used last. A search's results speak for themselves.
		ui.Show(func() bool { return l.query.Get() == "" && found() }, func() {
			ui.Text("Recent").Style(section)
		})
		// The list and the note take turns: the list alone grows, so the
		// note stays under the heading.
		ui.Show(found, l.rows)
		ui.Show(func() bool { return !found() }, l.note)
	})
}

// rows is the list of apps, with the chosen row in the accent.
func (l *launcher) rows() {
	l.list = ui.List(l.results, func(a mygo.InstalledApp) string { return a.Path }, l.row).
		Select(l.chosen).RowLabel(func(a mygo.InstalledApp) string { return a.Name }).
		RowStyle(s.Of(s.Padding(0), s.Background(s.Transparent))).
		OnActivate(func(mygo.InstalledApp) { l.open() }).Style(list)
}

// note says why no row shows: the apps are still being found, none was
// used yet, or the query found nothing.
func (l *launcher) note() {
	ui.Text(func() string {
		if l.loading.Get() {
			return "Finding apps…"
		}
		if l.query.Get() == "" {
			return "No apps used yet — search to open one."
		}
		return "No apps found."
	}).Style(empty)
}

// footer says the keys the panel takes.
func (l *launcher) footer() {
	ui.Row().Style(footer).Children(func() {
		ui.Text(keys(launcherShortcut)+" to show or hide").Style(hint, s.Grow(1))
		ui.Text("↑↓ Choose   ↵ Open   esc Clear").Style(hint)
	})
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

// keyGlyphs writes the modifiers the way macOS does.
var keyGlyphs = strings.NewReplacer(
	"CmdOrCtrl+", "⌘", "Cmd+", "⌘", "Ctrl+", "⌃",
	"Alt+", "⌥", "Shift+", "⇧",
)

// windowsKeys writes the modifiers the way Windows does: Ctrl+Shift+Space.
var windowsKeys = strings.NewReplacer(
	"CmdOrCtrl+", "Ctrl+", "Cmd+", "Win+", "Ctrl+", "Ctrl+",
	"Alt+", "Alt+", "Shift+", "Shift+",
)

// keys spells the shortcut the way the platform writes it: ⌘⇧Space on
// macOS, Ctrl+Shift+Space on Windows, and the plain accelerator elsewhere.
func keys(acc string) string {
	switch runtime.GOOS {
	case "darwin":
		return keyGlyphs.Replace(acc)
	case "windows":
		return windowsKeys.Replace(acc)
	}
	return acc
}
