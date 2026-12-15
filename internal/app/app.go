package app

import (
	"context"
	"log"
	"reflect"
	"sync"
	"sync/atomic"
	"vanguard/internal/bitwarden"
	"vanguard/internal/vault"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"vanguard/internal/launcher"
)

// user is the person the vault is open for, as the window shows them.
type user struct {
	Name  string
	Email string
}

// app is the vault the window shows, in signals: the elements that show
// them change as they do. Its view is in app_view.go, its field rows in
// detail_rows.go, and its dialogs in editor.go.
type app struct {
	vault *ui.Signal[vault.Vault]
	user  user

	// screen is which screen the window shows: the log-in form, the
	// sign-up form, or the vault. account is the session's account: the
	// master password the unlock form asks for, which signing out
	// forgets. savedEmail is what the log-in form's "remember my email"
	// keeps, and rememberEmail whether it is kept.
	screen        *ui.Signal[authScreen]
	account       account
	savedEmail    string
	rememberEmail bool
	// server is the server address the log-in and sign-up forms start
	// with, kept from the last one used; empty means defaultServer.
	server string

	// scope, folder and kind are the filter: what the rail chose, the
	// folder under it, and the type it narrows to. They are independent,
	// so a folder's logins is a folder and a type at once.
	scope  *ui.Signal[vault.Scope]
	folder *ui.Signal[string]
	kind   *ui.Signal[vault.CipherType]

	// query filters within the list; globalQuery looks through the whole
	// vault, whatever the filter is.
	query       *ui.Signal[string]
	globalQuery *ui.Signal[string]
	// globalOpen shows the global search as the field in place of the
	// button that opens it; globalResults are the ciphers it found, shown
	// in a panel under the field, globalCursor the one ↑ and ↓ chose.
	globalOpen    *ui.Signal[bool]
	globalResults *ui.Memo[[]vault.Cipher]
	globalCursor  *ui.Signal[int]
	// userMenuOpen shows the user's menu under their chip.
	userMenuOpen *ui.Signal[bool]

	// selected is the chosen cipher's ID.
	selected     *ui.Signal[string]
	shown        *ui.Memo[[]vault.Cipher]
	chosenCipher *ui.Memo[vault.Cipher]

	// expanded holds the folders whose subfolders show in the rail's tree.
	expanded *ui.Set[string]

	// locked says whether the vault asks for the master password. The menu
	// says so, and Lock and Sign out change it.
	locked *ui.Signal[bool]

	// revealed keeps whether a secret shows, by what it is and whose: a
	// password hidden again as the choice moves away.
	revealed map[string]*ui.Signal[bool]

	// The split dividers' widths, in DIPs.
	railWidth *ui.Signal[float32]
	listWidth *ui.Signal[float32]

	// The dialogs: newOpen shows the new-item dialog; editing holds the
	// cipher being edited, nil when none; folderDialog holds the folder
	// being added or renamed, its ID empty while it is new.
	newOpen      *ui.Signal[bool]
	editing      *ui.Signal[*vault.Cipher]
	folderDialog *ui.Signal[*folderRequest]
	// confirmOpen asks about an irreversible action, whose title and
	// message are confirmTitle and confirmMessage and whose action is
	// confirmDo.
	confirmOpen    *ui.Signal[bool]
	confirmTitle   *ui.Signal[string]
	confirmMessage *ui.Signal[string]
	confirmDo      func()

	// session is the connection to the Vaultwarden server: its keys and
	// client. nil while the app runs on the seeded local vault (the
	// tests) or after signing out.
	session *bitwarden.Session
	// ctx is the window's context, taken when the view is made, so a
	// goroutine can post its results back; nil in tests without a window.
	ctx *ui.Context
	// syncing guards one sync at a time; syncing, syncStatus and
	// pushConnected are what the top bar shows.
	syncing       atomic.Bool
	syncingSig    *ui.Signal[bool]
	syncStatus    *ui.Signal[string]
	pushConnected *ui.Signal[bool]
	// pushCancel and notifier are the live WebSocket notice listener.
	pushCancel context.CancelFunc
	notifier   *bitwarden.Notifier
	syncTimer  func()
	// remoteMu serialises remote writes from the editor.
	remoteMu sync.Mutex

	// loggingIn is true while the log-in or sign-up form waits on the
	// server; authErr is the message under the form when it failed.
	loggingIn *ui.Signal[bool]
	authErr   *ui.Signal[string]
	// online makes the auth forms log in on a server. It is set by main
	// when the real app runs; the tests leave it off, on the seeded
	// in-memory vault, so the views work without a network.
	online bool

	tray     *mygo.Tray
	win      *mygo.Window
	quick    *launcher.Launcher
	quitting bool
}

func newApp() *app {
	a := &app{
		vault:    ui.NewSignalFunc(vault.SeededVault(), sameVault),
		user:     user{Name: "Ryuyb", Email: "ryuyb@example.com"},
		screen:   ui.NewSignal(screenLogin),
		scope:    ui.NewSignal(vault.ScopeAll),
		folder:   ui.NewSignal(""),
		kind:     ui.NewSignal[vault.CipherType](0),
		query:    ui.NewSignal(""),
		selected: ui.NewSignal(""),

		globalQuery:  ui.NewSignal(""),
		globalOpen:   ui.NewSignal(false),
		globalCursor: ui.NewSignal(0),
		userMenuOpen: ui.NewSignal(false),
		locked:       ui.NewSignal(false),

		newOpen:        ui.NewSignal(false),
		editing:        ui.NewSignal[*vault.Cipher](nil),
		folderDialog:   ui.NewSignal[*folderRequest](nil),
		confirmOpen:    ui.NewSignal(false),
		confirmTitle:   ui.NewSignal(""),
		confirmMessage: ui.NewSignal(""),

		revealed:  map[string]*ui.Signal[bool]{},
		expanded:  ui.NewSet[string](),
		railWidth: ui.NewSignal[float32](186),
		listWidth: ui.NewSignal[float32](262),

		syncingSig:    ui.NewSignal(false),
		syncStatus:    ui.NewSignal(""),
		pushConnected: ui.NewSignal(false),
		loggingIn:     ui.NewSignal(false),
		authErr:       ui.NewSignal(""),
	}
	a.shown = ui.NewMemoFunc(func() []vault.Cipher {
		v := a.vault.Get()
		// The global search narrows the list too, so typing in the bar
		// shows what it found without the filter changing.
		if q := a.globalQuery.Get(); q != "" {
			return v.SearchAll(q)
		}
		return v.Matching(vault.Filter{
			Scope:  a.scope.Get(),
			Folder: a.folder.Get(),
			Type:   a.kind.Get(),
			Query:  a.query.Get(),
		})
	}, sameCiphers)

	a.chosenCipher = ui.NewMemoFunc(func() vault.Cipher {
		return a.vault.Get().ByID(a.selected.Get())
	}, sameCipherValue)

	a.globalResults = ui.NewMemoFunc(func() []vault.Cipher {
		q := a.globalQuery.Get()
		if q == "" {
			return nil
		}
		return a.vault.Get().SearchAll(q)
	}, sameCiphers)

	return a
}

// sameVault reports whether two vaults hold the same folders and ciphers.
// The vault signal notifies on every write, and the memos reading it
// decide what actually changed.
func sameVault(x, y vault.Vault) bool {
	if len(x.Folders) != len(y.Folders) || len(x.Ciphers) != len(y.Ciphers) {
		return false
	}
	for i := range x.Folders {
		if x.Folders[i] != y.Folders[i] {
			return false
		}
	}
	for i := range x.Ciphers {
		if !reflect.DeepEqual(x.Ciphers[i], y.Ciphers[i]) {
			return false
		}
	}
	return true
}

// sameCiphers reports whether two lists of ciphers are the same items with
// the same contents: a cipher holds slices and pointers, so == does not
// compare it.
func sameCiphers(x, y []vault.Cipher) bool {
	if len(x) != len(y) {
		return false
	}
	for i := range x {
		if !reflect.DeepEqual(x[i], y[i]) {
			return false
		}
	}
	return true
}

// sameCipherValue reports whether two ciphers are the same item with the
// same contents, as sameCiphers compares one.
func sameCipherValue(x, y vault.Cipher) bool {
	return reflect.DeepEqual(x, y)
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

/* the user's menu's actions */

func (a *app) sync()        { a.syncNow() }
func (a *app) preferences() { log.Print("preferences: not built yet") }
func (a *app) about()       { log.Print("vanguard 0.1.0") }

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
	a.quick = launcher.New()
	a.quick.Ready()
	a.setUpMenu(tray)
	a.setUpQuit(tray)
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
