package app

import (
	"vanguard/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
)

// setUpAppMenu gives the app bar its menu instead of the default one: the
// default has no "Check for Updates…" item and no File import/export actions.
// It is the same on every platform: macOS shows the app's menu bar, and Linux
// and Windows give it to every window without a menu of its own.
func (a *app) setUpAppMenu() {
	a.updateItem = updater.MenuItem()
	unlocked := a.canUsePortability()

	a.fileNewItem = &mygo.MenuItem{
		Label:       locales.TopNewItem(),
		Accelerator: "CmdOrCtrl+N",
		Disabled:    !unlocked,
		Click: func(*mygo.MenuItem, *mygo.Window) {
			a.post(func() {
				if a.canUsePortability() {
					a.show()
					a.newItem()
				}
			})
		},
	}
	a.fileImportItem = &mygo.MenuItem{
		Label:    locales.MenuImportDataEllipsis(),
		Disabled: !unlocked,
		Click: func(*mygo.MenuItem, *mygo.Window) {
			a.post(a.openImportDialog)
		},
	}
	a.fileExportItem = &mygo.MenuItem{
		Label:    locales.MenuExportVaultEllipsis(),
		Disabled: !unlocked,
		Click: func(*mygo.MenuItem, *mygo.Window) {
			a.post(a.openExportDialog)
		},
	}
	a.fileCloseItem = &mygo.MenuItem{
		Role: mygo.RoleClose,
	}
	a.fileMenu = &mygo.MenuItem{
		Label: locales.FileMenuLabel(),
		Role:  mygo.RoleFileMenu,
		Submenu: []*mygo.MenuItem{
			a.fileNewItem,
			mygo.Separator(),
			a.fileImportItem,
			a.fileExportItem,
			mygo.Separator(),
			a.fileCloseItem,
		},
	}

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
		a.fileMenu,
		{Role: mygo.RoleEditMenu},
		{Role: mygo.RoleViewMenu},
		{Role: mygo.RoleWindowMenu},
	}))
}

// syncFileMenuState enables File menu vault actions only while signed in and unlocked.
func (a *app) syncFileMenuState() {
	enabled := a.canUsePortability()
	if a.fileNewItem != nil {
		a.fileNewItem.SetEnabled(enabled)
	}
	if a.fileImportItem != nil {
		a.fileImportItem.SetEnabled(enabled)
	}
	if a.fileExportItem != nil {
		a.fileExportItem.SetEnabled(enabled)
	}
}

// relabelUpdateItem gives the "Check for Updates…" item and File menu items
// the labels of the language the app changed to.
func (a *app) relabelUpdateItem() {
	if a.updateItem != nil {
		a.updateItem.SetLabel(updater.MenuItem().Label)
	}
	if a.fileMenu != nil {
		a.fileMenu.SetLabel(locales.FileMenuLabel())
	}
	if a.fileNewItem != nil {
		a.fileNewItem.SetLabel(locales.TopNewItem())
	}
	if a.fileImportItem != nil {
		a.fileImportItem.SetLabel(locales.MenuImportDataEllipsis())
	}
	if a.fileExportItem != nil {
		a.fileExportItem.SetLabel(locales.MenuExportVaultEllipsis())
	}
}

// checkForUpdates checks for updates as the user asked, from the About tab's
// button: the updater's window shows a newer version, says the app is up to
// date, or explains why this build cannot update itself. The plugin's
// "Check for Updates…" menu item does the same.
func (a *app) checkForUpdates() {
	if a.checkUpdatesFn != nil {
		a.checkUpdatesFn()
		return
	}
	updater.CheckForUpdates()
}

// syncAppVersion makes the version the About tab shows the one the app was
// built with, which `mygo build` sets from mygo.json. Development builds and
// tests keep the fallback.
func syncAppVersion() {
	if v := mygo.App.Version(); v != "" {
		appVersion = v
	}
}
