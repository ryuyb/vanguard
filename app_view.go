package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
		a.titleBar(bar)
		ui.Column().Style(page).Children(func() {
			ui.Text("vanguard").Style(title)
			ui.TextInput(a.name).Placeholder("Your name").Label("Name").Style(s.Width(240))
			a.greeting()
			a.counter()
		})
	})
}

// titleBar draws where the system's title bar was: a strip the view fills,
// under the window controls, which drags the window. It takes the room the
// controls need, which is zero in full screen.
func (a *app) titleBar(bar ui.Reader[ui.TitleBar]) {
	ui.Row().DragWindow().Style(s.Dynamic(func() s.Attr {
		b := bar.Get()
		return s.Of(s.Width(s.Fill), s.Height(max(b.Bottom+10, 40)))
	}))
}

// greeting says hello to the name typed, or just hello.
func (a *app) greeting() {
	ui.Text(func() string {
		if n := a.name.Get(); n != "" {
			return "Hello, " + n + "!"
		}
		return "Hello!"
	}).Style(muted)
}

// counter is the − and + buttons around the count.
func (a *app) counter() {
	ui.Row().Style(s.Gap(10)).Children(func() {
		ui.Button("−").Style(s.Width(44)).OnClick(func() {
			a.count.Update(func(n int) int { return n - 1 })
		})
		ui.Textf("%d", a.count).Style(s.FontSize(20), s.Width(48), s.TextAlign(s.Center))
		ui.PrimaryButton("+").Style(s.Width(44)).OnClick(func() {
			a.count.Update(func(n int) int { return n + 1 })
		})
	})
}
