package app

import (
	"vanguard/internal/keys"
	"vanguard/internal/vault"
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
	// A vault change (edit, delete, sync, account switch or unlock) waits
	// for a short debounce before the background Watchtower pass so a burst
	// of changes only scans once and reuses fresh HIBP prefixes.
	ui.Watch(a.watchtowerVaultSignature, func(_ wtVaultSig, _ wtVaultSig) {
		if a.locked.Peek() {
			return
		}
		a.scheduleWatchtowerScan(wtScanDebounce, false)
	})
	// Keep the SSH agent's key snapshot in step with vault edits that go
	// through the local vault signal (bulk actions, import, folder moves).
	ui.WatchFunc(func() vault.Vault { return a.vault.Get() }, func(_, _ vault.Vault) {
		a.refreshSSHAgentState()
	}, sameVault)
	ui.WatchFunc(func() []wtAccountReport { return a.wtReports.Get() }, func(_, _ []wtAccountReport) {
		a.bumpQuickSecurity()
	}, sameWTAccountReports)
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
		case keyNewDevice:
			a.newDeviceView()
		case keyDeviceLogin:
			a.deviceLoginView()
		case keySSO:
			a.ssoView()
		default:
			a.vaultView()
		}
	})
}

// vaultView is the open vault: the top bar over the three columns, and
// the dialogs over them.
func (a *app) vaultView() {
	// ⌘K opens the vault-wide search, from anywhere in the window; ⌘N
	// starts a new item, ⌘L locks the vault, ⇧⌘L locks all accounts, ⇧⌘Q
	// signs out, and ⌘0..⌘9 switch between all accounts and individual ones.
	ui.Shortcut(ui.Cmd, ui.KeyK, func() { a.globalOpen.Set(true) })
	ui.Shortcut(ui.Cmd, ui.KeyN, func() { a.primaryNewAction() })
	ui.Shortcut(ui.Cmd, ui.KeyL, a.lock)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyL, a.lockAll)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyQ, a.signOut)
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyH, a.openWatchtower)
	for i := range 10 {
		n := i
		ui.Shortcut(ui.Cmd, ui.Key0+ui.Key(n), func() { a.switchAccountByIndex(n) })
	}
	// Standalone generator page keyboard controls, active only while that
	// page is showing and no modal dialog is over it.
	generatorOnPage := func() bool {
		if !a.generatorOpen.Peek() || a.locked.Peek() || a.globalOpen.Peek() || a.vaultMenuOpen.Peek() || a.userMenuOpen.Peek() {
			return false
		}
		if a.editing.Peek() != nil || a.newOpen.Peek() || a.sendEditorReq.Peek() != nil || a.generatorHistoryModal.Peek() != nil {
			return false
		}
		return a.folderDialog.Peek() == nil && a.assignDialog.Peek() == nil && a.shareDialog.Peek() == nil &&
			a.collectionDialog.Peek() == nil && a.repromptReq.Peek() == nil && a.authApprovalActive.Peek() == nil &&
			!a.confirmOpen.Peek() && !a.importOpen.Peek() && !a.exportOpen.Peek() && !a.transportOpen.Peek()
	}
	ui.Shortcut(0, ui.KeyR, func() {
		if generatorOnPage() {
			a.regenerateGenerator(a.generatorMain)
		}
	})
	ui.Shortcut(0, ui.KeyH, func() {
		if generatorOnPage() {
			a.toggleMainGeneratorHistory()
		}
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if !generatorOnPage() {
			return
		}
		if a.generatorHistoryOpen.Peek() {
			a.toggleMainGeneratorHistory()
			return
		}
		a.closeGeneratorPage()
	})

	ui.Column().Style(root).Children(func() {
		a.topBar()
		ui.DynamicOn(a.orgAdminOpen.Get, func(open bool) {
			if open {
				a.orgAdminScreen()
				return
			}
			ui.Row().Style(s.Grow(1), s.Basis(0)).Children(func() {
				ui.Split(a.railWidth, a.rail, func() {
					ui.DynamicOn(func() bool { return a.generatorOpen.Get() && !a.locked.Get() }, func(genOpen bool) {
						if genOpen {
							a.generatorPage()
							return
						}
						ui.Split(a.listWidth, a.middlePane, a.rightPane).
							Limits(ui.SplitLimits{FirstMin: 230, SecondMin: 320}).
							Style(s.Width(s.Fill), s.Height(s.Fill))
					})
				}).Limits(ui.SplitLimits{FirstMin: 168, SecondMin: 230 + 1 + 320}).
					Style(s.Width(s.Fill), s.Height(s.Fill))
			})
		})
	})
	a.dialogs()
}

func (a *app) primaryNewAction() {
	if a.scope.Peek() == vault.ScopeSend && a.folder.Peek() == "" && a.collection.Peek() == "" {
		a.openNewSend()
		return
	}
	a.newItem()
}

func (a *app) middlePane() {
	ui.DynamicOn(func() int {
		if a.wtActive.Get() {
			return 1
		}
		if a.inSendScope() {
			return 2
		}
		return 0
	}, func(mode int) {
		switch mode {
		case 1:
			a.watchtowerPane()
		case 2:
			a.sendListPane()
		default:
			a.items()
		}
	})
}

func (a *app) rightPane() {
	ui.DynamicOn(func() int {
		if a.wtActive.Get() {
			return 1
		}
		if a.inSendScope() {
			return 2
		}
		return 0
	}, func(mode int) {
		switch mode {
		case 1:
			a.watchtowerDetailPane()
		case 2:
			a.sendDetailPane()
		default:
			a.detailPane()
		}
	})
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
		a.authApprovalBadge()
		a.syncIndicator()
		ui.Row().Style(topNewButton).
			Tooltip(func() string {
				if a.inSendScope() {
					return locales.TopNewSendTooltip(keys.Keys("CmdOrCtrl+N"))
				}
				return locales.TopNewItemTooltip(keys.Keys("CmdOrCtrl+N"))
			}).
			Label(func() string {
				if a.inSendScope() {
					return locales.TopNewSend()
				}
				return locales.TopNewItem()
			}).
			Role(ui.RoleButton).
			Focusable().
			OnClick(a.primaryNewAction).
			Children(func() {
				ui.Icon(plusSVG).Style(s.Width(13), s.Height(13), s.TextColor(cAccentText), s.NoShrink(true))
				ui.Text(func() string {
					if a.inSendScope() {
						return locales.TopNewSend()
					}
					return locales.TopNewItemButton()
				}).Style(topNewLabel)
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
	ui.Show(func() bool {
		_, _, _, show := a.activeSlotSyncSummary()
		return show
	}, func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.NoShrink(true),
			s.Padding(3, 8), s.Radius(99), s.Background(cInputBg)).Tooltip(func() string {
			_, _, tip, _ := a.activeSlotSyncSummary()
			return tip
		}).Children(func() {
			ui.Box().Style(s.Dynamic(func() s.Attr {
				base := s.Of(s.Width(6), s.Height(6), s.Radius(3))
				up, _, _, _ := a.activeSlotSyncSummary()
				if up {
					return s.Of(base, s.Background(cSuccess))
				}
				return s.Of(base, s.Background(cTextMuted.Alpha(0.5)))
			}))
			ui.Text(func() string {
				_, text, _, _ := a.activeSlotSyncSummary()
				return text
			}).Style(s.FontSize(11), s.TextColor(cTextMuted), s.SingleLine(true))
		})
	})
}
