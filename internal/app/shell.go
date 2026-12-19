package app

import (
	"time"

	"vanguard/internal/keys"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// userChip is the person the vault is open for, and the menu they act
// through: lock, sync, preferences, and the way out.
func (a *app) userChip() {
	open := a.userMenuOpen
	chip := ui.Row().Style(userChip).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		ui.Avatar(a.user.Name, nil).Style(s.Width(22), s.Height(22))
		ui.Text(a.user.Name).Style(userName)
		ui.Icon(chevronSVG).Style(
			s.Width(10), s.Height(10), s.TextColor(cTextMuted),
			s.Rotate(func() float32 {
				if open.Get() {
					return 180
				}
				return 0
			}),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 150 * time.Millisecond}, Pose: true}),
		)
	})
	ui.Popover(chip, open, a.userMenu, ui.Placement{Side: ui.SideBottom, Align: s.End, Offset: 6})
}

// userMenu is the panel under the chip: an identity and vault-status header
// card over generously spaced action groups.
func (a *app) userMenu(panel ui.Element) {
	panel.Style(menuPanel)
	ui.Column().Style(menuBody).Children(func() {
		ui.Column().Style(menuHeadCard).Children(func() {
			ui.Row().Style(menuHead).Children(func() {
				ui.Avatar(a.user.Name, nil).Style(s.Width(36), s.Height(36), s.NoShrink(true))
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(3)).Children(func() {
					ui.Text(a.user.Name).Style(menuName)
					ui.Text(a.user.Email).Style(menuEmail)
				})
			})
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if a.locked.Get() {
					return menuStatusOff
				}
				return menuStatus
			})).Children(func() {
				ui.Box().Style(s.Dynamic(func() s.Attr {
					if a.locked.Get() {
						return statusDotOff
					}
					return statusDot
				}))
				ui.Text(func() string {
					if a.locked.Get() {
						return locales.MenuLocked()
					}
					if a.session != nil && a.syncStatus.Get() != "" {
						return locales.MenuUnlockedWith(a.syncStatus.Get())
					}
					return locales.MenuUnlocked()
				}).Style(s.SingleLine(true))
			})
		})
		a.menuEntry(locales.MenuLockNow(), keys.Keys("CmdOrCtrl+L"), lockSVG, a.lock, false)
		a.menuEntry(locales.SyncNow(), keys.Keys("CmdOrCtrl+R"), syncSVG, a.sync, false)
		ui.Box().Style(menuDivider).Role(ui.RoleSeparator)
		a.menuEntry(locales.MenuImportDataEllipsis(), "", importSVG, a.openImportDialog, false)
		a.menuEntry(locales.MenuExportVaultEllipsis(), "", exportSVG, a.openExportDialog, false)
		ui.Box().Style(menuDivider).Role(ui.RoleSeparator)
		a.menuEntry(locales.WindowPreferencesEllipsis(), keys.Keys("CmdOrCtrl+,"), settingsSVG, a.preferences, false)
		a.menuEntry(locales.MenuAboutApp(locales.AppName()), "", infoSVG, a.about, false)
		ui.Box().Style(menuDivider).Role(ui.RoleSeparator)
		a.menuEntry(locales.MenuSignOut(), keys.Keys("CmdOrCtrl+Shift+Q"), signOutSVG, a.signOut, true)
	})
}

// menuEntry is one line of the user's menu: its icon, its name, and the key
// that does the same, if one does.
func (a *app) menuEntry(label, key string, icon *ui.SVG, do func(), danger bool) {
	style := menuItem
	iconStyle := menuIcon
	if danger {
		style = menuDanger
		iconStyle = menuDangerIcon
	}
	ui.Row().Style(style).Role(ui.RoleMenuItem).Focusable().OnClick(func() {
		a.userMenuOpen.Set(false)
		do()
	}).Children(func() {
		ui.Icon(icon).Style(iconStyle)
		ui.Text(label).Style(s.Grow(1), s.Basis(0), s.SingleLine(true))
		if key != "" {
			ui.Text(key).Style(menuKey)
		}
	})
}
