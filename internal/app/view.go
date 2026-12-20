package app

import (
	"vanguard/internal/keys"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// view makes the window's interface: the bar over everything, then the
// sections, the items of the chosen one, and the chosen item's fields.
func (a *app) view() {
	// Remember the window's context, so a goroutine that finishes a
	// request can post its result back to the window.
	a.setCtx(ui.Current())
	ui.Shortcut(ui.Cmd, ui.KeyComma, a.preferences)
	// The screen follows the session: the log-in and sign-up forms, the
	// vault's columns, or the unlock form while the vault is locked. Each
	// branch is made anew as the screen changes, so the vault's shortcuts
	// and dialogs belong to the vault alone.
	ui.DynamicOn(a.authKey, func(key int) {
		switch key {
		case keyLogin:
			a.loginView()
		case keyRegister:
			a.registerView()
		case keyLocked:
			a.lockedView()
		case keyTwoFactor:
			a.twoFactorView()
		default:
			a.vaultView()
		}
	})
}

// vaultView is the open vault: the top bar over the three columns, and
// the dialogs over them.
func (a *app) vaultView() {
	// ⌘K opens the vault-wide search, from anywhere in the window; ⌘N
	// starts a new item, ⌘L locks the vault, and ⇧⌘Q signs out.
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { a.globalOpen.Set(true) })
	ui.Shortcut(ui.Cmd, ui.KeyN, func() { a.newItem() })
	ui.Shortcut(ui.Cmd, ui.KeyL, a.lock)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyQ, a.signOut)

	ui.Column().Style(root).Children(func() {
		a.topBar()
		ui.Row().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.Split(a.railWidth, a.rail, func() {
				ui.Split(a.listWidth, a.items, a.detailPane).
					Limits(ui.SplitLimits{FirstMin: 230, SecondMin: 320}).
					Style(s.Width(s.Fill), s.Height(s.Fill))
			}).Limits(ui.SplitLimits{FirstMin: 168, SecondMin: 230 + 1 + 320}).
				Style(s.Width(s.Fill), s.Height(s.Fill))
		})
	})
	a.dialogs()
}

// topBar draws the window's bar: the traffic lights' room and brand mark,
// the vault-wide global search (⌘K), sync status, the primary New item
// action, and the user menu chip.
func (a *app) topBar() {
	bar := ui.Current().TitleBar()
	ui.Row().DragWindow().Style(topBar).Children(func() {
		// The traffic lights sit over the rail, so the bar keeps their
		// room: it is zero in full screen, where they hide.
		ui.Box().Style(s.Dynamic(func() s.Attr {
			return s.Of(s.Width(bar.Get().Left+12), s.NoShrink(true))
		}))
		ui.Row().Style(topBrand).Children(func() {
			ui.Icon(shieldSVG).Style(s.Width(14), s.Height(14), s.TextColor(cAccent), s.NoShrink(true))
			ui.Text(locales.AppName()).Style(topBrandName)
		})
		ui.Box().Style(
			s.Grow(1), s.Basis(0), s.Direction(s.Horizontal),
			s.Align(s.Center), s.Justify(s.Center),
		).Children(func() {
			a.globalField()
		})
		a.syncIndicator()
		ui.Row().Style(topNewButton).
			Tooltip(locales.TopNewItemTooltip(keys.Keys("CmdOrCtrl+N"))).
			Label(locales.TopNewItem()).
			Role(ui.RoleButton).
			Focusable().
			OnClick(a.newItem).
			Children(func() {
				ui.Icon(plusSVG).Style(s.Width(13), s.Height(13), s.TextColor(cAccentText), s.NoShrink(true))
				ui.Text(locales.TopNewItemButton()).Style(topNewLabel)
			})
		a.userChip()
		// On Windows the minimize, maximize and close buttons sit over the
		// top-right corner, so the bar keeps their room after the user
		// chip: it is zero on macOS and in full screen, where the controls
		// are elsewhere or hidden.
		ui.Box().Style(s.Dynamic(func() s.Attr {
			return s.Of(s.Width(bar.Get().Right+8), s.NoShrink(true))
		}))
	})
}

// syncIndicator is the small status beside the user chip shown for a
// server session: a dot that is green while the push socket is up, the
// sync state, and the server's host. The local vault shows nothing.
func (a *app) syncIndicator() {
	ui.Show(func() bool { return a.session != nil }, func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.NoShrink(true),
			s.Padding(3, 8), s.Radius(99), s.Background(cInputBg)).Tooltip(func() string {
			if a.pushConnected.Get() {
				return locales.SyncConnected(serverHost(a.account.Server))
			}
			return locales.SyncNotLive()
		}).Children(func() {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				base := s.Of(s.Width(6), s.Height(6), s.Radius(3))
				if a.pushConnected.Get() {
					return s.Of(base, s.Background(cSuccess))
				}
				return s.Of(base, s.Background(cTextMuted.Alpha(0.5)))
			}))
			ui.Text(func() string {
				if a.syncingSig.Get() {
					return locales.SyncSyncing()
				}
				if st := a.syncStatus.Get(); st != "" {
					return st
				}
				return serverHost(a.account.Server)
			}).Style(s.FontSize(11), s.TextColor(cTextMuted), s.SingleLine(true))
		})
	})
}
