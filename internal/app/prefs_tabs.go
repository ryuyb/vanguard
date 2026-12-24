package app

import (
	"fmt"
	"runtime"
	"strings"
	"unicode/utf8"

	"vanguard/internal/crypto"
	"vanguard/internal/kbd"
	"vanguard/internal/launcher"
	"vanguard/locales"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *app) prefsQuickAccessTab(
	recording *ui.Signal[bool],
	shortcutErr *ui.Signal[string],
	shortcutSaved *ui.Signal[bool],
	recentCleared *ui.Signal[bool],
	stopRecording func(),
) {
	prefsSection(locales.PrefsSectionGlobalShortcut(), func() {
		prefsSettingRow(true, locales.PrefsEnableQuickAccess(), locales.PrefsEnableQuickAccessDesc(), func() {
			sw := ui.NewSignal(a.prefQuickEnabled.Peek())
			ui.Watch(a.prefQuickEnabled.Get, func(v, _ bool) {
				if sw.Peek() != v {
					sw.Set(v)
				}
			})
			ui.Watch(sw.Get, func(v, prev bool) {
				if v == prev {
					return
				}
				stopRecording()
				if err := a.setQuickAccessShortcut(v, a.prefs.QuickAccessShortcut); err != nil {
					shortcutErr.Set(err.Error())
					sw.Set(!v)
					return
				}
				shortcutErr.Set("")
			})
			ui.Switch(sw, "").Label(locales.PrefsEnableQuickAccess())
		})

		prefsSettingRow(false, locales.PrefsShortcut(), locales.PrefsShortcutDesc(), func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				var recEl ui.Element
				startRecording := func() {
					shortcutErr.Set("")
					shortcutSaved.Set(false)
					if !recording.Peek() {
						if a.quick != nil {
							a.quick.SuspendShortcut()
						}
						recording.Set(true)
					}
					if recEl.Valid() {
						recEl.Focus()
					}
				}

				recEl = ui.Row().Style(s.Dynamic(func() s.Attr {
					if recording.Get() {
						return prefsRecorderOn
					}
					return prefsRecorder
				})).Role(ui.RoleButton).Label(locales.PrefsRecordShortcut()).
					Tooltip(locales.PrefsRecordTooltip()).
					Focusable().
					OnClick(startRecording).
					OnFocus(func(focused bool) {
						if !focused && recording.Peek() {
							stopRecording()
						}
					}).
					OnKey(func(e ui.KeyEvent) bool {
						if !recording.Peek() {
							if e.Key == ui.KeyEnter || e.Key == ui.KeySpace {
								startRecording()
								return true
							}
							return false
						}
						if e.Repeat {
							return true
						}
						if e.Key == ui.KeyEscape && e.Mods == 0 {
							stopRecording()
							shortcutErr.Set("")
							return true
						}
						acc, hint, ok := recordKeyEvent(e)
						if !ok {
							if hint != "" {
								shortcutErr.Set(hint)
							}
							return true
						}
						recording.Set(false)
						if err := a.setQuickAccessShortcut(a.prefs.QuickAccessEnabled, acc); err != nil {
							if a.quick != nil {
								a.quick.ResumeShortcut()
							}
							shortcutErr.Set(err.Error())
							return true
						}
						shortcutErr.Set("")
						shortcutSaved.Set(true)
						return true
					}).
					Children(func() {
						ui.Show(recording.Get, func() {
							ui.Text(locales.PrefsPressKeys()).Style(prefsRecordHint)
						})
						ui.Show(func() bool { return !recording.Get() }, func() {
							ui.DynamicOn(a.prefQuickShortcut.Get, func(acc string) {
								for _, cap := range acceleratorKeycaps(acc) {
									kbd.Key(cap)
								}
							})
						})
					})

				ui.Show(func() bool {
					return a.prefQuickShortcut.Get() != launcher.Shortcut && !recording.Get()
				}, func() {
					ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsResetShortcut()).Focusable().
						OnClick(func() {
							shortcutErr.Set("")
							if err := a.setQuickAccessShortcut(a.prefs.QuickAccessEnabled, launcher.Shortcut); err != nil {
								shortcutErr.Set(err.Error())
								return
							}
							shortcutSaved.Set(true)
						}).Children(func() { ui.Text(locales.PrefsReset()) })
				})
			})
		})

		ui.Show(func() bool { return shortcutErr.Get() != "" }, func() {
			ui.Text(func() string { return shortcutErr.Get() }).Style(prefsInlineErr)
		})
		ui.Show(func() bool { return shortcutSaved.Get() && shortcutErr.Get() == "" }, func() {
			ui.Row().Style(s.Padding(0, 16, 10, 16)).Children(func() {
				ui.Text(locales.PrefsShortcutUpdated()).Style(prefsInlineOk)
			})
		})
	})

	ui.Show(a.pasteNeedsPerm.Get, func() {
		prefsSection(locales.PrefsSectionAutoPaste(), func() {
			prefsSettingRow(true, locales.PrefsAccessibility(), locales.PrefsAccessibilityDesc(), func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
					ui.Show(a.pasteHasPerm.Get, func() {
						ui.Text(locales.PrefsAccessibilityGranted()).Style(prefsInlineOk)
					})
					ui.Show(func() bool { return !a.pasteHasPerm.Get() }, func() {
						ui.Text(locales.PrefsAccessibilityNotGranted()).Style(s.FontSize(11.5), s.TextColor(cTextMuted))
						ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsAccessibilityOpenSettings()).Focusable().
							OnClick(func() {
								if a.paster != nil {
									a.paster.RequestPermission()
									_ = a.paster.OpenPermissionSettings()
									a.refreshAutoPasteStatus()
								}
							}).Children(func() { ui.Text(locales.PrefsAccessibilityOpenSettings()) })
						ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsAccessibilityRefresh()).Focusable().
							OnClick(func() { a.refreshAutoPasteStatus() }).
							Children(func() { ui.Text(locales.PrefsAccessibilityRefresh()) })
					})
				})
			})
			ui.Show(func() bool { return !a.pasteHasPerm.Get() }, func() {
				ui.Text(locales.PrefsAccessibilityNote()).Style(prefsInlineNote)
			})
		})
	})

	prefsSection(locales.PrefsSectionHistory(), func() {
		prefsSettingRow(true, locales.PrefsRecentItems(), locales.PrefsRecentItemsDesc(), func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				ui.Show(recentCleared.Get, func() {
					ui.Text(locales.CommonCleared()).Style(prefsInlineOk)
				})
				ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsClearRecent()).Focusable().
					OnClick(func() {
						if a.quick != nil {
							a.quick.ClearRecent()
						}
						recentCleared.Set(true)
					}).Children(func() { ui.Text(locales.PrefsClear()) })
			})
		})
	})
}

func (a *app) prefsAccountTab(cacheCleared *ui.Signal[bool]) {
	ui.DynamicOn(func() string {
		if a.accountsRev != nil {
			a.accountsRev.Get()
		}
		id := ""
		if a.accountDetailID != nil {
			id = a.accountDetailID.Get()
		}
		if id == "" {
			return ""
		}
		sl := a.slotByID(id)
		if sl == nil {
			return ""
		}
		key := sl.ID
		if sl.Locked.Get() {
			key += "|locked"
		} else {
			key += "|unlocked"
		}
		if sl.Session != nil {
			key += fmt.Sprintf("|%s|%d|%d|%d|%d", sl.Session.Email, sl.Session.KDF.Type, sl.Session.KDF.Iterations, sl.Session.KDF.Memory, sl.Session.KDF.Parallelism)
		}
		return key
	}, func(key string) {
		id, _, _ := strings.Cut(key, "|")
		ui.Column().Style(s.Width(s.Fill), s.Gap(18)).Children(func() {
			if id != "" {
				if sl := a.slotByID(id); sl != nil {
					a.prefsAccountDetail(sl)
					return
				}
			}
			a.prefsAccountList(cacheCleared)
		})
	})
}

func (a *app) prefsAccountList(cacheCleared *ui.Signal[bool]) {
	// The server connection options belong to the server address, so they
	// are offered on the log-in screen too: a server behind a reverse proxy
	// or a private CA has to be reachable before signing in. They come last
	// on the page so the everyday sections keep their place.
	connectionSection := func() {
		prefsSection(locales.PrefsSectionConnection(), func() {
			prefsSettingRow(true, locales.PrefsTransportTitle(), locales.PrefsTransportDesc(), func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
					ui.Text(func() string {
						a.transportRev.Get()
						return transportPreview(a.transportOptions())
					}).Style(s.FontSize(11.5), s.TextColor(cTextMuted))
					ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsTransportEdit()).Focusable().
						OnClick(func() { a.transportOpen.Set(true) }).
						Children(func() { ui.Text(locales.PrefsTransportEdit()) })
				})
			})
		})
	}

	if a.screen.Peek() != screenVault {
		prefsSection(locales.PrefsSectionAccount(), func() {
			prefsSettingRow(true, locales.PrefsNotSignedIn(), locales.PrefsNotSignedInDesc(), nil)
		})
		connectionSection()
		return
	}

	name := a.account.Name
	if name == "" {
		name = a.user.Name
	}
	email := a.account.Email
	if email == "" {
		email = a.user.Email
	}
	initial := "?"
	if r, _ := utf8.DecodeRuneInString(name); r != utf8.RuneError {
		initial = strings.ToUpper(string(r))
	}
	host := serverHost(a.serverAddr())
	devID := a.deviceID
	if len(devID) > 12 {
		devID = devID[:12] + "…"
	}

	prefsSection(locales.PrefsSectionSignedIn(), func() {
		if a.hasMultipleAccounts() {
			ui.For(func() []*accountSlot {
				a.accountsRev.Get()
				return a.slots
			}, func(sl *accountSlot) string { return sl.ID }, func(sl *accountSlot) {
				slotID := sl.ID
				first := len(a.slots) > 0 && a.slots[0].ID == slotID
				rowStyle := prefsRow
				if first {
					rowStyle = prefsRowFirst
				}
				slInit := "?"
				if r, _ := utf8.DecodeRuneInString(sl.displayLabel()); r != utf8.RuneError {
					slInit = strings.ToUpper(string(r))
				}
				ui.Row().Style(rowStyle).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Grow(1), s.Basis(0)).Children(func() {
						ui.Box().Style(
							s.Width(32), s.Height(32), s.Radius(16), s.NoShrink(true),
							s.Align(s.Center), s.Justify(s.Center),
							s.Background(sl.color().Alpha(0.16)),
						).Children(func() {
							ui.Text(slInit).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(sl.color()))
						})
						ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
							ui.Text(sl.displayLabel()).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
							ui.Text(sl.Account.Email+" · "+sl.host()).Style(s.FontSize(11.5), s.TextColor(cTextMuted), s.SingleLine(true))
						})
					})
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.NoShrink(true)).Children(func() {
						ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.AccountManageEllipsis()).Focusable().
							OnClick(func() { a.openAccountDetail(slotID) }).Children(func() { ui.Text(locales.AccountManageEllipsis()) })
						ui.Show(sl.Locked.Get, func() {
							ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.AuthUnlockButton()).Focusable().
								OnClick(func() {
									a.closePreferences()
									a.post(func() { a.switchAccount(slotID) })
								}).Children(func() { ui.Text(locales.AuthUnlockButton()) })
						})
						ui.Show(func() bool { return !sl.Locked.Get() }, func() {
							ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.MenuLockNow()).Focusable().
								OnClick(func() {
									a.post(func() { a.lockSlot(sl) })
								}).Children(func() { ui.Text(locales.MenuLockNow()) })
						})
						ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.MenuSignOut()).Focusable().
							OnClick(func() {
								a.post(func() { a.signOutSlot(sl) })
							}).Children(func() { ui.Text(locales.MenuSignOut()) })
					})
				})
			})
			prefsSettingRow(false, locales.AccountAddTitle(), locales.AccountAddDesc(), func() {
				ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.AccountAddEllipsis()).Focusable().
					OnClick(func() {
						a.closePreferences()
						a.post(a.openAddAccountDialog)
					}).Children(func() { ui.Text(locales.AccountAddEllipsis()) })
			})
			return
		}
		ui.Row().Style(prefsRowFirst).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Grow(1), s.Basis(0)).Children(func() {
				ui.Box().Style(
					s.Width(40), s.Height(40), s.Radius(20), s.NoShrink(true),
					s.Align(s.Center), s.Justify(s.Center),
					s.Background(cAccentSoft),
				).Children(func() {
					ui.Text(initial).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(cAccent))
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
					ui.Text(name).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
					ui.Text(email).Style(s.FontSize(12), s.TextColor(cTextMuted), s.SingleLine(true))
				})
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				ui.Text(host).Style(authServerPill)
				if sl := a.activeSlot(); sl != nil {
					slotID := sl.ID
					ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.AccountManageEllipsis()).Focusable().
						OnClick(func() { a.openAccountDetail(slotID) }).Children(func() { ui.Text(locales.AccountManageEllipsis()) })
				}
				ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.AccountAddEllipsis()).Focusable().
					OnClick(func() {
						a.closePreferences()
						a.post(a.openAddAccountDialog)
					}).Children(func() { ui.Text(locales.AccountAddEllipsis()) })
			})
		})

		prefsSettingRow(false, locales.PrefsSyncStatus(), locales.PrefsSyncStatusDesc(), func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.NoShrink(true)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5)).Children(func() {
					ui.Box().Style(s.Dynamic(func() s.Attr {
						base := s.Of(s.Width(7), s.Height(7), s.Radius(4))
						if a.pushConnected.Get() {
							return s.Of(base, s.Background(cSuccess))
						}
						return s.Of(base, s.Background(cTextMuted.Alpha(0.5)))
					}))
					ui.Text(func() string {
						if st := a.syncStatus.Get(); st != "" {
							return st
						}
						if a.session == nil {
							return locales.SyncLocalVault()
						}
						return locales.SyncReady()
					}).Style(s.FontSize(12), s.TextColor(cTextSecondary))
				})
				if a.session != nil {
					ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.SyncNow()).Focusable().
						OnClick(func() {
							a.post(a.syncNow)
						}).Children(func() {
						ui.Text(func() string {
							if a.syncingSig.Get() {
								return locales.SyncSyncing()
							}
							return locales.SyncNow()
						})
					})
				}
			})
		})

		if devID != "" {
			prefsSettingRow(false, locales.PrefsDeviceID(), locales.PrefsDeviceIDDesc(), func() {
				ui.Text(devID).Style(s.FontSize(12), s.Font("SF Mono"), s.TextColor(cTextMuted))
			})
		}
	})

	prefsSection(locales.PrefsSectionVaultData(), func() {
		prefsSettingRow(true, locales.PrefsImportData(), locales.PrefsImportDataDesc(), func() {
			ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsImportData()).Focusable().
				OnClick(func() {
					a.closePreferences()
					a.post(a.openImportDialog)
				}).Children(func() { ui.Text(locales.PrefsImportButton()) })
		})
		prefsSettingRow(false, locales.PrefsExportVault(), locales.PrefsExportVaultDesc(), func() {
			ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsExportVault()).Focusable().
				OnClick(func() {
					a.closePreferences()
					a.post(a.openExportDialog)
				}).Children(func() { ui.Text(locales.PrefsExportButton()) })
		})
	})

	prefsSection(locales.PrefsSectionOffline(), func() {
		v := a.vault.Peek()
		cacheDesc := locales.PrefsOfflineCacheDesc(len(v.Ciphers), len(v.Folders))
		prefsSettingRow(true, locales.PrefsOfflineCache(), cacheDesc, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
				ui.Show(cacheCleared.Get, func() {
					ui.Text(locales.CommonCleared()).Style(prefsInlineOk)
				})
				ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsClearCache()).Focusable().
					OnClick(func() {
						_ = a.clearVaultCache()
						cacheCleared.Set(true)
					}).Children(func() { ui.Text(locales.PrefsClearCacheButton()) })
			})
		})

		prefsSettingRow(false, locales.MenuSignOut(), locales.PrefsSignOutDesc(), func() {
			ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.MenuSignOut()).Focusable().
				OnClick(func() {
					a.closePreferences()
					a.post(a.signOut)
				}).Children(func() { ui.Text(locales.MenuSignOut()) })
		})
	})

	connectionSection()
}

func (a *app) prefsAboutTab(aboutCopied *ui.Signal[bool]) {
	versionSummary := locales.PrefsVersionInfo(locales.AppName(), appVersion, runtime.GOOS, runtime.GOARCH, runtime.Version())
	dataDir := ""
	if a.store != nil {
		dataDir = a.store.dir
	}

	size := ui.Current().Size()
	headerInfo := func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14), s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			ui.Box().Style(
				s.Width(44), s.Height(44), s.Radius(12), s.NoShrink(true),
				s.Align(s.Center), s.Justify(s.Center), s.Background(cAccent),
				s.Shadow(s.BoxShadow{Y: 2, Blur: 8, Color: cAccent.Alpha(0.24)}),
			).Children(func() {
				ui.Icon(shieldSVG).Style(s.Width(22), s.Height(22), s.TextColor(cAccentText))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(3)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(locales.AppName()).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
					ui.Text("v" + appVersion).Style(authServerPill)
				})
				ui.Text(locales.PrefsTagline()).Style(prefsRowDesc)
			})
		})
	}
	headerActions := func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true)).Children(func() {
			ui.Show(aboutCopied.Get, func() {
				ui.Text(locales.CommonCopied()).Style(prefsInlineOk)
			})
			ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsCheckUpdates()).Focusable().
				OnClick(a.checkForUpdates).Children(func() { ui.Text(locales.PrefsCheckUpdates()) })
			ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsCopyInfo()).Focusable().
				OnClick(func() {
					ui.Current().WriteClipboard(versionSummary)
					aboutCopied.Set(true)
				}).Children(func() { ui.Text(locales.PrefsCopyInfoButton()) })
		})
	}

	ui.Column().Style(prefsCard).Children(func() {
		// Below the default width the header and its two buttons do not fit
		// side by side; the buttons move to their own row under it.
		ui.Show(func() bool { return size.Get().Width < 720 }, func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				ui.Row().Style(prefsRowFirst).Children(headerInfo)
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.End), s.Padding(0, 16, 14, 16), s.Width(s.Fill)).Children(headerActions)
			})
		}, func() {
			ui.Row().Style(prefsRowFirst).Children(func() {
				headerInfo()
				headerActions()
			})
		})
	})

	prefsSection(locales.PrefsSectionSystemStorage(), func() {
		prefsSettingRow(true, locales.PrefsRuntime(), locales.PrefsRuntimeDesc(), func() {
			ui.Text(locales.PrefsRuntimeValue(runtime.GOOS, runtime.GOARCH, runtime.Version())).
				Style(s.FontSize(12), s.Font("SF Mono"), s.TextColor(cTextMuted), s.NoShrink(true))
		})
		prefsSettingRow(false, locales.PrefsEncryption(), locales.PrefsEncryptionDesc(), func() {
			ui.Text("AES-256-CBC · HMAC-SHA256").
				Style(s.FontSize(12), s.Font("SF Mono"), s.TextColor(cTextMuted), s.NoShrink(true))
		})
		if dataDir != "" {
			prefsSettingRow(false, locales.PrefsDataDirectory(), dataDir, func() {
				ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsOpenDataFolder()).Focusable().
					OnClick(func() {
						_ = mygo.Shell.OpenPath(dataDir)
					}).Children(func() { ui.Text(locales.PrefsOpenFolder()) })
			})
		}
	})

	prefsSection(locales.PrefsSectionShortcuts(), func() {
		prefsSettingRow(true, locales.PrefsShortcutSearch(), locales.PrefsShortcutSearchDesc(), func() {
			kbd.Combo(ui.Cmd, ui.KeyK)
		})
		prefsSettingRow(false, locales.PrefsShortcutNewItem(), locales.PrefsShortcutNewItemDesc(), func() {
			kbd.Combo(ui.Cmd, ui.KeyN)
		})
		prefsSettingRow(false, locales.PrefsShortcutLock(), locales.PrefsShortcutLockDesc(), func() {
			kbd.Combo(ui.Cmd, ui.KeyL)
		})
		prefsSettingRow(false, locales.PrefsShortcutPrefs(), locales.PrefsShortcutPrefsDesc(), func() {
			kbd.Combo(ui.Cmd, ui.KeyComma)
		})
		prefsSettingRow(false, locales.PrefsShortcutQuickAccess(), locales.PrefsShortcutQuickAccessDesc(), func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(3), s.NoShrink(true)).Children(func() {
				ui.Show(func() bool { return !a.prefQuickEnabled.Get() }, func() {
					ui.Text(locales.PrefsShortcutDisabled()).Style(s.FontSize(12), s.TextColor(cTextMuted))
				})
				ui.Show(a.prefQuickEnabled.Get, func() {
					ui.DynamicOn(a.prefQuickShortcut.Get, func(acc string) {
						for _, cap := range acceleratorKeycaps(acc) {
							kbd.Key(cap)
						}
					})
				})
			})
		})
	})
}

func (a *app) pinDialog() {
	ui.Dialog(a.pinDialogOpen, func(panel ui.Element) {
		changing := a.pinDialogChanging.Peek()
		title := locales.PrefsPINDialogTitleSet()
		if changing {
			title = locales.PrefsPINDialogTitleChange()
		}
		panel.Label(title).Style(dialogAnim)

		pin := ui.NewSignal("")
		confirm := ui.NewSignal("")
		showPIN := ui.NewSignal(false)
		showConfirm := ui.NewSignal(false)
		pinErr := ui.NewSignal("")
		confirmErr := ui.NewSignal("")
		saveErr := ui.NewSignal("")
		initRequireMaster := true
		if changing {
			initRequireMaster = a.prefs.PINRequireMasterOnRestart
		}
		requireMaster := ui.NewSignal(initRequireMaster)

		var confirmEl ui.Element
		submit := func() {
			if a.pinBusy.Peek() {
				return
			}
			p := pin.Peek()
			c := confirm.Peek()
			ok := true
			switch {
			case p == "":
				pinErr.Set(locales.PrefsPINErrRequired())
				ok = false
			case !crypto.ValidatePIN(p):
				pinErr.Set(locales.PrefsPINErrTooShort())
				ok = false
			default:
				pinErr.Set("")
			}
			switch {
			case c == "":
				confirmErr.Set(locales.PrefsPINErrConfirmRequired())
				ok = false
			case c != p:
				confirmErr.Set(locales.PrefsPINErrMismatch())
				ok = false
			default:
				confirmErr.Set("")
			}
			if !ok {
				return
			}
			saveErr.Set("")
			a.enablePIN(p, requireMaster.Peek(), func(errMsg string) {
				if errMsg != "" {
					saveErr.Set(errMsg)
					return
				}
				pin.Set("")
				confirm.Set("")
				a.closePINDialog()
			})
		}

		ui.Column().Style(s.Width(392), s.MaxWidth(s.Fill), s.Gap(14)).Children(func() {
			ui.Row().Style(dlgHead).Children(func() {
				ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
					ui.Icon(shieldSVG).Style(s.Width(18), s.Height(18), s.TextColor(cAccent))
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
					ui.Text(title).Style(dlgTitle)
					ui.Text(locales.PrefsPINDialogSubtitle()).Style(dlgSub)
				})
				ui.Box().Style(dlgClose).
					Role(ui.RoleButton).
					Label(locales.CommonClose()).
					Focusable().
					OnClick(a.closePINDialog).
					Children(func() {
						ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
					})
			})

			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
				a.secretField(
					locales.PrefsPINDialogPINLabel(),
					pin,
					locales.PrefsPINDialogPINPlaceholder(),
					pinErr,
					showPIN,
					pinEyeLabel,
					true,
					func() {
						if confirmEl.Valid() {
							confirmEl.Focus()
						}
					},
				)
				confirmEl = a.secretField(
					locales.PrefsPINDialogConfirmLabel(),
					confirm,
					locales.PrefsPINDialogConfirmPlaceholder(),
					confirmErr,
					showConfirm,
					pinEyeLabel,
					false,
					submit,
				)
				ui.Checkbox(requireMaster, locales.PrefsPINDialogRequireMaster()).Style(s.FontSize(12.5))
				ui.Show(func() bool { return !requireMaster.Get() }, func() {
					ui.Text(locales.PrefsPINDialogPersistentWarn()).Style(
						s.FontSize(11.5), s.TextColor(cAccent), s.LineHeight(1.45), s.Wrap(true),
					)
				})
				ui.Show(func() bool { return saveErr.Get() != "" }, func() {
					ui.Text(func() string { return saveErr.Get() }).Style(dlgError, s.Wrap(true))
				})
			})

			ui.Row().Style(dlgFoot, s.Justify(s.End)).Children(func() {
				ui.Row().Style(dlgCancel).
					Role(ui.RoleButton).
					Label(locales.CommonCancel()).
					Focusable().
					OnClick(a.closePINDialog).
					Children(func() { ui.Text(locales.CommonCancel()) })
				ui.Row().Style(dlgSave).
					Role(ui.RoleButton).
					Label(locales.PrefsPINDialogSave()).
					Focusable().
					OnClick(submit).
					Children(func() {
						ui.Text(func() string {
							if a.pinBusy.Get() {
								return locales.PrefsPINDialogSaving()
							}
							return locales.PrefsPINDialogSave()
						})
					})
			})
		})
	})
}
