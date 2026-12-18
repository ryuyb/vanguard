package app

import (
	"log"
	"vanguard/internal/launcher"
	"vanguard/internal/vault"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

/* the user's menu's actions */

func (a *app) sync()        { a.syncNow() }
func (a *app) preferences() { log.Print("preferences: not built yet") }
func (a *app) about()       { log.Print("vanguard 0.1.0") }

// hide hides the window and leaves the Dock: the app goes on in the menu bar.
func (a *app) hide() {
	if a.win == nil {
		return
	}
	a.win.Hide()
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
}

// show shows the window and returns to the Dock.
func (a *app) show() {
	if a.win == nil {
		return
	}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	a.win.Show()
	a.win.Focus()
}

// toggle shows the window, or hides it when it shows and has the focus.
func (a *app) toggle() {
	if a.win == nil {
		return
	}
	if a.win.IsVisible() && mygo.App.IsActive() {
		a.hide()
		return
	}
	a.show()
}

func (a *app) ready() {
	if a.store == nil {
		a.store = newUserDataStore()
	}
	a.restorePersisted()

	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "main",
		Icon:           trayIcon(),
		IconIsTemplate: true,
		ToolTip:        "vanguard",
	})
	if err != nil {
		log.Fatal("tray: ", err)
	}
	a.tray = tray

	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "vanguard",
		Width:     1080,
		Height:    680,
		MinWidth:  820,
		MinHeight: 500,
		StateKey:  "main",
		// The title bar is gone; the view draws the bar where it was, and
		// it drags the window.
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  46,
		BackgroundColor: "light-dark(#f2f3f6, #16181d)",
		Content:         ui.View(a.view),
	})

	// The close button hides the window rather than closing it: the app
	// stays in the menu bar. OnBeforeQuit runs first when the app quits, so
	// the close that quit makes still closes the window.
	a.win.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting {
			return
		}
		e.PreventDefault()
		a.hide()
	})

	tray.OnClick(a.toggle)

	// Quick access, summoned from anywhere by the shortcut: it searches
	// the vault, and choosing an item shows it in the window.
	a.quick = launcher.New(a.vault, a.canSearchVault, a.revealCipher)
	a.quick.Ready()
	a.setUpMenu(tray)
	a.setUpQuit(tray)
}

// canSearchVault reports whether the quick-access panel may search the
// vault: it is only there while the vault screen is open and unlocked.
func (a *app) canSearchVault() bool {
	return a.screen.Get() == screenVault && !a.locked.Get()
}

// revealCipher opens the window on c, chosen, and closes what would hide
// it: the quick-access panel, a filter that leaves it out, or a search.
// Called from that panel's thread, so it posts to the window.
func (a *app) revealCipher(c vault.Cipher) {
	a.post(func() {
		if a.screen.Peek() != screenVault {
			return
		}
		if a.locked.Peek() {
			return
		}
		a.showNew(c)
		a.selected.Set(c.ID)
		a.show()
	})
}

// setUpMenu gives the tray icon its menu: the window, quick access, and quit.
func (a *app) setUpMenu(tray *mygo.Tray) {
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Open vanguard", Click: func(*mygo.MenuItem, *mygo.Window) { a.show() }},
		{Label: "Quick Access…", Accelerator: launcher.Shortcut, Click: func(*mygo.MenuItem, *mygo.Window) { a.quick.Show() }},
		mygo.Separator(),
		{Role: mygo.RoleQuit},
	})
	tray.OnRightClick(func() {
		a.tray.SetMenu(menu)
		defer a.tray.SetMenu(nil)
		a.tray.PopUpMenu()
	})
}

// setUpQuit lets the app quit, and keeps it running when its last window
// hides: closing the only window leaves it in the menu bar, as macOS apps
// do, and clicking the Dock icon brings the window back.
func (a *app) setUpQuit(tray *mygo.Tray) {
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
		a.quick.Quitting = true
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { tray.Destroy() })
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			a.show()
		}
	})
}

// Run starts the app: the window, its tray icon, and the quick-access
// panel, talking to a real Vaultwarden server.
func Run() {
	a := newApp()
	a.online = true
	mygo.App.SetName("vanguard")
	mygo.App.WhenReady(a.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
