package main

import (
	"log"

	"github.com/egoist/mygo"
)

// launcher is the window the shortcut summons: a panel of its own showing
// the docs. It floats over every app, hides rather than closes when the
// user leaves it, and loads its page on the first summon, since a window
// hidden as it is made never loads one.
type launcher struct {
	win *mygo.Window
	// loaded says the page was asked for; a panel shown again keeps it.
	loaded bool
	// quitting is set while the app quits, when the panel closes rather
	// than hides.
	quitting bool
}

const (
	launcherShortcut = "CmdOrCtrl+Shift+Space"
	// docsURL is the page the panel shows.
	docsURL = "https://mygo.run/zh/docs/launchers"
)

// newLauncher makes the panel hidden, without a page: showing it is at once
// once the page is there.
func newLauncher() *launcher {
	l := &launcher{}
	l.win = mygo.NewWindow(mygo.WindowOptions{
		Title:           "MyGo Docs",
		Width:           900,
		Height:          640,
		Hidden:          true,
		Panel:           true,
		Frameless:       true,
		CornerRadius:    12,
		DisableMinimize: true,
		DisableMaximize: true,
		// A panel cannot go full screen.
		DisableFullScreen: true,
		BackgroundColor:   "light-dark(#ffffff, #1c1c1e)",
	})
	// Escape, Cmd+W and Alt+F4 close a panel; hide it instead, so that the
	// next summon is as the last.
	l.win.OnClose(func(e *mygo.CloseEvent) {
		if l.quitting {
			return
		}
		e.PreventDefault()
		l.win.Hide()
	})
	// The user went elsewhere.
	l.win.OnBlur(l.win.Hide)
	return l
}

// load asks for the page, once: the panel keeps it while hidden.
func (l *launcher) load() {
	if l.loaded {
		return
	}
	l.loaded = true
	if err := l.win.Page().LoadURL(docsURL); err != nil {
		log.Printf("docs: %v", err)
	}
}

// show puts the panel on the display the pointer is on, a third of the way
// down as Spotlight does, and gives it the keyboard.
func (l *launcher) show() {
	l.load()
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	w, h := l.win.Size()
	l.win.SetPosition(
		d.WorkArea.X+(d.WorkArea.Width-w)/2,
		d.WorkArea.Y+(d.WorkArea.Height-h)/3,
	)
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
