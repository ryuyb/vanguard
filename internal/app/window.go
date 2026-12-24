package app

import (
	"log"
	"vanguard/internal/autopaste"
	"vanguard/internal/launcher"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"
)

// appVersion is the version the About tab shows. `mygo build` links the
// version of mygo.json into the app, which syncAppVersion copies here; the
// value below is for development builds and tests.
var appVersion = "0.6.0"

/* the user's menu's actions */

func (a *app) sync()        { a.syncNow() }
func (a *app) about()       { a.openPreferencesTab(prefsAbout) }
func (a *app) preferences() { a.openPreferencesWindow() }

// openPreferencesTab switches the Preferences window to tab and shows it.
// Opening the Account tab from the menu always lands on the account list,
// not a previously opened detail page.
func (a *app) openPreferencesTab(tab prefsTab) {
	if tab == prefsAccount {
		a.closeAccountDialog()
		if a.accountDetailID != nil {
			a.accountDetailID.Set("")
		}
		if a.accountNotice != nil {
			a.accountNotice.Set("")
		}
	}
	a.prefsTab.Set(tab)
	a.openPreferencesWindow()
}

// openPreferencesWindow opens (or focuses) the standalone Preferences window.
func (a *app) openPreferencesWindow() {
	if a.win == nil {
		return
	}
	a.prefLaunchAtLogin.Set(mygo.App.OpenAtLogin())
	a.bioPrefsErr.Set("")
	a.bioPrefsNotice.Set("")
	a.pinPrefsErr.Set("")
	a.refreshBiometricStatus()
	a.refreshPINState()
	if a.prefs.SSHAgentEnabled && a.sshAgent == nil {
		if err := a.startSSHAgent(); err != nil {
			a.reportSSHAgentStartError(err)
		}
	}
	a.refreshAutoPasteStatus()
	if a.prefsWin == nil {
		a.prefsWin = mygo.NewWindow(mygo.WindowOptions{
			Title:           locales.WindowPreferences(),
			Width:           720,
			Height:          520,
			MinWidth:        640,
			MinHeight:       460,
			StateKey:        "preferences",
			TitleBarStyle:   mygo.TitleBarHidden,
			TitleBarHeight:  46,
			BackgroundColor: "light-dark(#f2f3f6, #16181d)",
			Content:         ui.View(a.prefsView),
		})
		a.prefsWin.OnClose(func(e *mygo.CloseEvent) {
			if a.quitting {
				return
			}
			e.PreventDefault()
			a.closePreferences()
		})
	}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	a.prefsWin.Show()
	a.prefsWin.Focus()
}

// closePreferences hides the Preferences window and ends any in-progress
// shortcut recording so the active global shortcut resumes cleanly.
func (a *app) closePreferences() {
	if a.prefsRecording != nil && a.prefsRecording.Peek() {
		a.prefsRecording.Set(false)
		if a.quick != nil {
			a.quick.ResumeShortcut()
		}
	}
	a.closePINDialog()
	if a.accountBusy != nil && a.accountBusy.Peek() {
		return
	}
	a.closeAccountDialog()
	if a.accountDetailID != nil {
		a.accountDetailID.Set("")
	}
	if a.accountNotice != nil {
		a.accountNotice.Set("")
	}
	if a.hibpDialogPrefs != nil {
		a.hibpDialogPrefs.Set(hibpDialogClosed)
	}
	if a.prefsWin != nil {
		a.prefsWin.Hide()
	}
}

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
	a.maybeAutoPromptTouchID()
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
	if a.prefs.SSHAgentEnabled {
		if err := a.startSSHAgent(); err != nil {
			log.Printf("starting ssh agent: %v", err)
			a.reportSSHAgentStartError(err)
		}
	}
	a.initBiometrics()
	a.startPasskeyAutoFillXPC()
	if a.paster == nil {
		a.paster = autopaste.New()
	}
	a.refreshAutoPasteStatus()
	a.prefLaunchAtLogin.Set(mygo.App.OpenAtLogin())
	a.applyThemePreference()

	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "main",
		Icon:           trayIcon(),
		IconIsTemplate: true,
		ToolTip:        locales.AppName(),
	})
	if err != nil {
		log.Fatal("tray: ", err)
	}
	a.tray = tray

	startHidden := a.prefs.StartMinimized && mygo.App.WasOpenedAtLogin()
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     locales.AppName(),
		Width:     1080,
		Height:    680,
		MinWidth:  820,
		MinHeight: 500,
		Hidden:    startHidden,
		StateKey:  "main",
		// The title bar is gone; the view draws the bar where it was, and
		// it drags the window.
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  46,
		BackgroundColor: "light-dark(#f2f3f6, #16181d)",
		Content:         ui.View(a.view),
	})
	if startHidden {
		mygo.App.SetActivationPolicy(mygo.ActivationPolicyAccessory)
	}
	a.applyThemePreference()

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
	// across all unlocked accounts, and choosing an item reveals it in the window.
	a.refreshLauncherVault()
	a.quick = launcher.New(a.launcherVault, a.canSearchVault, a.revealCipher)
	a.quick.Paster = a.paster
	a.quick.OnCopy = a.scheduleClipboardClear
	a.quick.VerifyPassword = a.verifyMasterPasswordAsync
	a.quick.Accounts = func() []launcher.AccountScope {
		unlocked := a.unlockedSlotsPeek()
		if len(unlocked) <= 1 {
			return nil
		}
		out := make([]launcher.AccountScope, len(unlocked))
		for i, sl := range unlocked {
			out[i] = launcher.AccountScope{ID: sl.ID, Label: sl.displayLabel(), Host: sl.host()}
		}
		return out
	}
	a.quick.AccountOf = func(cipherID string) string {
		if sl := a.slotForCipher(cipherID); sl != nil {
			return sl.ID
		}
		return ""
	}
	a.quick.AccountBadge = func(cipherID string) string {
		if len(a.unlockedSlotsPeek()) <= 1 {
			return ""
		}
		if sl := a.slotForCipher(cipherID); sl != nil {
			return sl.displayLabel()
		}
		return ""
	}
	a.quick.SecurityRev = a.quickSecurityRev
	a.quick.SecuritySummary = a.quickSecuritySummary
	a.quick.OpenSecurity = a.openWatchtowerFromQuick
	a.quick.ItemSecurity = a.quickSecurityHint
	a.quick.OpenSecurityItem = a.openWatchtowerCipherFromQuick
	a.quick.WebsiteIconRev = a.websiteIconsRev
	a.quick.WebsiteIcon = a.websiteIconSourceFor
	a.quick.OnShow = a.quickAccessOpened
	a.quick.ReadyWith(a.prefs.QuickAccessEnabled, a.prefs.QuickAccessShortcut)
	a.startSecurityMonitors()
	a.setUpMenu(tray)
	a.setUpAppMenu()
	a.syncFileMenuState()
	// The window's title and the tray's tooltip are set once, so they follow
	// the language as it changes; the tray's menu is made again each time it
	// opens, so it says the language on its own. The "Check for Updates…"
	// item of the app menu is set once too, so it is relabelled here.
	mygo.App.OnLocaleChanged(func(string) {
		a.setWindowTitles()
		a.syncPrefsSignals()
		a.relabelUpdateItem()
	})
	a.setUpQuit(tray)
}

// setWindowTitles puts the titles of the windows and the tray's tooltip in
// the language the app shows: they are set once, so a change of language
// has to set them again.
func (a *app) setWindowTitles() {
	if a.win != nil {
		a.win.SetTitle(locales.AppName())
	}
	if a.prefsWin != nil {
		a.prefsWin.SetTitle(locales.WindowPreferences())
	}
	if a.tray != nil {
		a.tray.SetToolTip(locales.AppName())
	}
}

// refreshAutoPasteStatus probes OS auto-paste capabilities and Accessibility
// permission state for the Quick Access preferences tab.
func (a *app) refreshAutoPasteStatus() {
	if a.paster == nil {
		a.pasteNeedsPerm.Set(false)
		a.pasteHasPerm.Set(false)
		return
	}
	st := a.paster.Status()
	a.pasteNeedsPerm.Set(st.Supported && st.NeedsPermission)
	a.pasteHasPerm.Set(st.Supported && st.HasPermission)
}

// canSearchVault reports whether the quick-access panel may search the
// vault: it is only there while the vault screen is open and at least one
// account is unlocked.
func (a *app) canSearchVault() bool {
	return a.screen.Get() == screenVault && a.hasAnyUnlockedAccount()
}

// revealCipher opens the window on c, chosen, and closes what would hide
// it: the quick-access panel, a filter that leaves it out, or a search.
// Called from that panel's thread, so it posts to the window.
func (a *app) revealCipher(c vault.Cipher) {
	a.post(func() {
		if a.screen.Peek() != screenVault {
			return
		}
		if !a.hasAnyUnlockedAccountPeek() {
			return
		}
		if sl := a.slotForCipher(c.ID); sl != nil {
			if !a.isMergedViewPeek() && a.activeAccountID.Peek() != sl.ID {
				a.switchAccount(sl.ID)
			}
			a.selectedAccount.Set(sl.ID)
		}
		a.showNew(c)
		a.selected.Set(c.ID)
		a.show()
	})
}

// setUpMenu gives the tray icon its menu: the window, quick access,
// preferences, and quit. Built on right-click so shortcut changes show up
// right away.
func (a *app) setUpMenu(tray *mygo.Tray) {
	tray.OnRightClick(func() {
		acc := ""
		if a.prefs.QuickAccessEnabled {
			acc = a.prefs.QuickAccessShortcut
		}
		menu := mygo.NewMenu([]*mygo.MenuItem{
			{Label: locales.TrayOpenApp(locales.AppName()), Click: func(*mygo.MenuItem, *mygo.Window) { a.show() }},
			{Label: locales.MenuQuickAccessEllipsis(), Accelerator: acc, Click: func(*mygo.MenuItem, *mygo.Window) { a.quick.Show() }},
			{Label: locales.WindowPreferencesEllipsis(), Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) { a.preferences() }},
			mygo.Separator(),
			updater.MenuItem(),
			mygo.Separator(),
			{Role: mygo.RoleQuit},
		})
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
		a.stopSecurityMonitors()
		a.closePortabilityDialogs()
		a.cancelClipboardClear()
		a.cancelBiometricPrompt()
		a.bumpPINGen()
		a.clearAllSessionKeys()
		a.closeAccountDialogForLock()
		a.stopSSHAgent()
		a.stopPasskeyAutoFillXPC()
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
	syncAppVersion()
	a := newApp()
	a.online = true
	mygo.App.SetName("vanguard")
	// One instance receives the Duo and WebAuthn browser callbacks from
	// later launches on platforms that start a new process for a URL.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if err := mygo.App.RegisterURLScheme("bitwarden"); err != nil {
		log.Printf("registering browser callback scheme: %v", err)
	}
	mygo.App.OnOpenURL(func(raw string) {
		a.deliverOpenURL(raw)
	})
	// The update window of the updater plugin: it checks for updates in the
	// background, shows the release notes and installs the new version. A
	// development build (mygo dev) never checks; a packaged app does, once
	// it was built with updates in mygo.json.
	mygo.Use(updater.Plugin)
	mygo.App.WhenReady(a.ready)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
