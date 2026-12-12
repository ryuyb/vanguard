package main

import (
	"log"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// app is the state the window shows, in signals: the elements that show
// them change as they do.
type app struct {
	name  *ui.Signal[string]
	count *ui.Signal[int]

	tray     *mygo.Tray
	win      *mygo.Window
	quick    *launcher
	quitting bool
}

func newApp() *app { return &app{name: ui.NewSignal(""), count: ui.NewSignal(0)} }

var (
	root  = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch))
	page  = s.Of(s.Width(s.Fill), s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(16), s.Padding(24))
	title = s.Of(s.FontSize(26), s.FontWeight(s.Bold))
	muted = s.TextColor(s.Palette.TextMuted)
)

// view makes the window's interface. It runs once, as the window opens.
func (a *app) view() {
	c := ui.Current()
	bar := c.TitleBar()
	ui.Column().Style(root).Children(func() {
		// The title bar the window no longer draws: a strip the view fills,
		// under the window controls, which drags the window.
		ui.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
			b := bar.Get()
			return s.Of(s.Width(s.Fill), s.Height(max(b.Bottom+10, 40)))
		}))
		ui.Column().Style(page).Children(func() {
			ui.Text("vanguard").Style(title)
			ui.TextInput(a.name).Placeholder("Your name").Label("Name").Style(s.Width(240))
			ui.Text(func() string {
				if n := a.name.Get(); n != "" {
					return "Hello, " + n + "!"
				}
				return "Hello!"
			}).Style(muted)
			ui.Row().Style(s.Gap(10)).Children(func() {
				ui.Button("−").Style(s.Width(44)).OnClick(func() { a.count.Update(func(n int) int { return n - 1 }) })
				ui.Textf("%d", a.count).Style(s.FontSize(20), s.Width(48), s.TextAlign(s.Center))
				ui.PrimaryButton("+").Style(s.Width(44)).OnClick(func() { a.count.Update(func(n int) int { return n + 1 }) })
			})
		})
	})
}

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
		Width:     960,
		Height:    640,
		MinWidth:  480,
		MinHeight: 420,
		StateKey:  "main",
		// The title bar is gone; the view draws the bar where it was,
		// and it drags the window.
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

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		a.quitting = true
		a.quick.quitting = true
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { tray.Destroy() })
	// Closing the only window leaves the app in the menu bar, as macOS apps
	// do; it quits from the menu bar's menu.
	mygo.App.OnWindowAllClosed(func() {})
	// Clicking the Dock icon brings the window back.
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
