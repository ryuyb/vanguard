package app

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
)

// setUpAppMenu gives the app bar its menu instead of the default one: the
// default has no "Check for Updates…" item. The app menu keeps the standard
// items of RoleAppMenu with the update item after About, as the updater
// plugin's docs say. It is the same on every platform: macOS shows the
// app's menu bar, and Linux and Windows give it to every window without a
// menu of its own.
func (a *app) setUpAppMenu() {
	a.updateItem = updater.MenuItem()
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu, Submenu: []*mygo.MenuItem{
			{Role: mygo.RoleAbout},
			a.updateItem,
			mygo.Separator(),
			{Role: mygo.RoleServices},
			mygo.Separator(),
			{Role: mygo.RoleHide},
			{Role: mygo.RoleHideOthers},
			{Role: mygo.RoleUnhide},
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		}},
		{Role: mygo.RoleFileMenu},
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu},
		{Role: mygo.RoleWindowMenu},
	}))
}

// relabelUpdateItem gives the "Check for Updates…" item the label of the
// language the app changed to. The updater's other windows read the language
// when they open.
func (a *app) relabelUpdateItem() {
	if a.updateItem != nil {
		a.updateItem.SetLabel(updater.MenuItem().Label)
	}
}

// syncAppVersion makes the version the About tab shows the one the app was
// built with, which `mygo build` sets from mygo.json. Development builds and
// tests keep the fallback.
func syncAppVersion() {
	if v := mygo.App.Version(); v != "" {
		appVersion = v
	}
}
