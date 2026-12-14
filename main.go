package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// user is the person the vault is open for, as the window shows them.
type user struct {
	Name  string
	Email string
}

// app is the vault the window shows, in signals: the elements that show
// them change as they do. Its view is in app_view.go, its field rows in
// detail_rows.go.
type app struct {
	vault vault
	user  user

	// scope, folder and kind are the filter: what the rail chose, the
	// folder under it, and the type it narrows to. They are independent,
	// so a folder's logins is a folder and a type at once.
	scope  *ui.Signal[scope]
	folder *ui.Signal[string]
	kind   *ui.Signal[cipherType]

	// query filters within the list; globalQuery looks through the whole
	// vault, whatever the filter is.
	query       *ui.Signal[string]
	globalQuery *ui.Signal[string]
	// searchOpen shows the scoped field in place of its icon; globalOpen
	// does the same for the global one.
	searchOpen *ui.Signal[bool]
	globalOpen *ui.Signal[bool]
	// typeMenuOpen and userMenuOpen show the two drop-downs.
	typeMenuOpen *ui.Signal[bool]
	userMenuOpen *ui.Signal[bool]

	// selected is the chosen cipher's ID.
	selected     *ui.Signal[string]
	shown        *ui.Memo[[]cipher]
	chosenCipher *ui.Memo[cipher]

	// locked says whether the vault asks for the master password. The menu
	// says so, and Lock and Sign out change it.
	locked *ui.Signal[bool]

	// revealed keeps whether a secret shows, by what it is and whose: a
	// password hidden again as the choice moves away.
	revealed map[string]*ui.Signal[bool]

	// The split dividers' widths, in DIPs.
	railWidth *ui.Signal[float32]
	listWidth *ui.Signal[float32]

	tray     *mygo.Tray
	win      *mygo.Window
	quick    *launcher
	quitting bool
}

func newApp() *app {
	a := &app{
		vault:    seededVault(),
		user:     user{Name: "Ryuyb", Email: "ryuyb@example.com"},
		scope:    ui.NewSignal(scopeAll),
		folder:   ui.NewSignal(""),
		kind:     ui.NewSignal[cipherType](0),
		query:    ui.NewSignal(""),
		selected: ui.NewSignal(""),

		globalQuery:  ui.NewSignal(""),
		searchOpen:   ui.NewSignal(false),
		globalOpen:   ui.NewSignal(false),
		typeMenuOpen: ui.NewSignal(false),
		userMenuOpen: ui.NewSignal(false),
		locked:       ui.NewSignal(false),

		revealed:  map[string]*ui.Signal[bool]{},
		railWidth: ui.NewSignal[float32](186),
		listWidth: ui.NewSignal[float32](262),
	}
	a.shown = ui.NewMemoFunc(func() []cipher {
		// The global search narrows the list too, so typing in the bar
		// shows what it found without the filter changing.
		if q := a.globalQuery.Get(); q != "" {
			return a.vault.searchAll(q)
		}
		return a.vault.matching(filter{
			Scope:  a.scope.Get(),
			Folder: a.folder.Get(),
			Type:   a.kind.Get(),
			Query:  a.query.Get(),
		})
	}, sameCiphers)

	a.chosenCipher = ui.NewMemoFunc(func() cipher {
		return a.vault.byID(a.selected.Get())
	}, func(x, y cipher) bool { return x.ID == y.ID && x.UpdatedAt.Equal(y.UpdatedAt) })

	return a
}

// sameCiphers reports whether two lists of ciphers are the same items, by
// ID: a cipher holds slices, so == does not compare it.
func sameCiphers(x, y []cipher) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if x[i].ID != y[i].ID {
			return false
		}
	}
	return true
}

// reveal returns the signal that says whether a secret shows, making it the
// first time the secret is opened. The key is what the secret is and whose,
// so two ciphers' passwords are two signals.
func (a *app) reveal(key string) *ui.Signal[bool] {
	sig, ok := a.revealed[key]
	if !ok {
		sig = ui.NewSignal(false)
		a.revealed[key] = sig
	}
	return sig
}

// copyText puts text on the clipboard.
func copyText(text string) {
	ui.Current().WriteClipboard(text)
}

// openURL opens a page in the default browser.
func openURL(url string) {
	if err := mygo.Shell.OpenExternal(url); err != nil {
		log.Printf("opening %s: %v", url, err)
	}
}

/* the user's menu's actions: the vault is a skeleton, so each says what it
would do rather than doing it */

func (a *app) lock()        { a.locked.Set(true) }
func (a *app) sync()        { log.Print("sync: the vault is not connected yet") }
func (a *app) preferences() { log.Print("preferences: not built yet") }
func (a *app) about()       { log.Print("vanguard 0.1.0") }
func (a *app) signOut()     { a.locked.Set(true) }
func (a *app) edit()        { log.Print("edit: not built yet") }

// hide hides the window and leaves the Dock: the app goes on in the menu bar.
func (a *app) hide() {
	a.win.Hide()
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
}

// show shows the window and returns to the Dock.
func (a *app) show() {
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	a.win.Show()
	a.win.Focus()
}

// toggle shows the window, or hides it when it shows and has the focus.
func (a *app) toggle() {
	if a.win.IsVisible() && mygo.App.IsActive() {
		a.hide()
		return
	}
	a.show()
}

func (a *app) ready() {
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
		TitleBarHeight:  44,
		BackgroundColor: "light-dark(#f5f5f7, #1c1c1e)",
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

	// Quick access, summoned from anywhere by the shortcut.
	a.quick = newLauncher()
	a.quick.ready()
	a.setUpMenu(tray)
	a.setUpQuit(tray)
}

// setUpMenu gives the tray icon its menu: the window, quick access, and quit.
func (a *app) setUpMenu(tray *mygo.Tray) {
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "Open vanguard", Click: func(*mygo.MenuItem, *mygo.Window) { a.show() }},
		{Label: "Quick Access…", Accelerator: launcherShortcut, Click: func(*mygo.MenuItem, *mygo.Window) { a.quick.show() }},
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
		a.quick.quitting = true
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { tray.Destroy() })
	mygo.App.OnWindowAllClosed(func() {})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			a.show()
		}
	})
}

func main() {
	a := newApp()
	mygo.App.SetName("vanguard")
	mygo.App.WhenReady(a.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
