package app

import (
	"fmt"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"vanguard/internal/crypto"
	"vanguard/internal/kbd"
	"vanguard/internal/launcher"
	"vanguard/internal/security"
	"vanguard/internal/sshagent"
	"vanguard/locales"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type prefsThemePillMatch struct{}

type prefsTab int

const (
	prefsGeneral prefsTab = iota
	prefsSecurity
	prefsQuickAccess
	prefsAccount
	prefsAbout
)

var (
	prefsUserSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="8" r="4"/><path d="M4 20c0-4 3.6-6.5 8-6.5s8 2.5 8 6.5"/></svg>`))
	prefsBoltSVG = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><path d="M13 2 3 14h8l-1 8 10-12h-8l1-8z"/></svg>`))
)

var (
	prefsRoot = s.Of(s.Direction(s.Horizontal), s.Width(s.Fill), s.Height(s.Fill), s.Background(cDetailBg))

	prefsSidebar = s.Of(
		s.Width(196), s.Height(s.Fill), s.NoShrink(true),
		s.Background(cRailBg), s.BorderWidth(0, 1, 0, 0), s.BorderColor(cDivider),
	)
	prefsDragBar = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Height(46), s.NoShrink(true),
	)
	prefsNavList = s.Of(s.Grow(1), s.Basis(0), s.Padding(8, 10), s.Gap(2))
	prefsNavItem = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Padding(8, 10), s.Radius(8), s.Width(s.Fill),
		s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(cTextSecondary),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	prefsNavItemOn = s.Of(
		prefsNavItem,
		s.Background(cRailActiveBg), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary),
		s.Hover(s.Background(cRailActiveBg), s.TextColor(cTextPrimary)),
	)
	prefsVersion = s.Of(s.Padding(12, 16), s.FontSize(11), s.TextColor(cTextMuted))

	prefsMain = s.Of(s.Grow(1), s.Basis(0), s.Height(s.Fill), s.Background(cDetailBg))
	prefsHead = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Height(46), s.NoShrink(true),
		s.Padding(0, 24), s.BorderWidth(0, 0, 1, 0), s.BorderColor(cDivider),
	)
	prefsHeadTitle = s.Of(s.FontSize(14.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
	prefsScroll    = s.Of(s.Grow(1), s.Basis(0), s.Width(s.Fill))
	prefsBody      = s.Of(s.Width(s.Fill), s.Padding(20, 24, 28, 24), s.Gap(18))

	prefsGroup      = s.Of(s.Width(s.Fill), s.Gap(7))
	prefsGroupLabel = s.Of(
		s.Padding(0, 4), s.FontSize(10.5), s.FontWeight(s.Semibold),
		s.LetterSpacing(0.6), s.TextColor(cTextMuted),
	)
	prefsCard = s.Of(
		s.Width(s.Fill), s.Radius(12), s.Overflow(s.Clip),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	prefsRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Gap(16), s.Padding(13, 16), s.Width(s.Fill),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider),
	)
	prefsRowFirst = s.Of(prefsRow, s.BorderWidth(0))
	prefsRowText  = s.Of(s.Grow(1), s.Basis(0), s.Gap(2))
	prefsRowTitle = s.Of(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(cTextPrimary))
	prefsRowDesc  = s.Of(s.FontSize(11.5), s.LineHeight(1.4), s.TextColor(cTextMuted), s.Wrap(true))

	prefsSelect = s.Of(
		s.Width(148), s.Height(30), s.Radius(7), s.FontSize(12.5), s.NoShrink(true),
		s.Background(cDetailBg), s.BorderWidth(1), s.BorderColor(cInputBorder),
	)
	prefsTabEnter = s.Of(
		s.Width(s.Fill), s.Gap(18),
		s.Enter(s.Opacity(0), s.Y(5)),
		ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 140 * time.Millisecond}, Opacity: true, Pose: true}),
	)
	prefsBtn = s.Of(
		s.Height(30), s.Padding(0, 12), s.Radius(7), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
		s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextPrimary),
		s.Background(cDetailBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Hover(s.Background(cHoverBg)),
		uiColorFast,
	)
	prefsDangerBtn = s.Of(
		prefsBtn,
		s.TextColor(cDanger), s.BorderColor(cDanger.Alpha(0.28)),
		s.Hover(s.Background(cDanger.Alpha(0.08))),
	)

	// Segmented appearance picker (System / Light / Dark).
	prefsSegTrack = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(2), s.NoShrink(true),
		s.Padding(2), s.Radius(8), s.Background(cInputBg),
		s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	prefsSegOpt = s.Of(
		s.Height(25), s.Padding(0, 10), s.Radius(6), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
		s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextSecondary),
		s.Hover(s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	prefsSegOptOn = s.Of(
		prefsSegOpt,
		s.TextColor(cTextPrimary), s.FontWeight(s.Semibold),
	)
	prefsSegPill = s.Of(
		s.Position(s.Absolute), s.Top(0), s.Right(0), s.Bottom(0), s.Left(0),
		s.Radius(6), s.Background(cCardBg),
		s.BorderWidth(0.5), s.BorderColor(cCardBorder),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: s.RGBA(15, 23, 42, 0.08)}),
		ui.Animate(&ui.Transition{Animation: ui.Snappy, Match: prefsThemePillMatch{}}),
	)

	// Interactive shortcut key recorder pill.
	prefsRecorder = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(4),
		s.MinWidth(148), s.Height(32), s.Padding(0, 12), s.Radius(8), s.NoShrink(true),
		s.Background(cDetailBg), s.BorderWidth(1), s.BorderColor(cInputBorder),
		s.Hover(s.BorderColor(cInputBorderFocus.Alpha(0.55))),
		uiColorFast,
	)
	prefsRecorderOn = s.Of(
		prefsRecorder,
		s.Background(cAccentSoft), s.BorderColor(cAccent),
		s.Hover(s.BorderColor(cAccent)),
	)
	prefsRecordHint = s.Of(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(cAccent))
	prefsInlineErr  = s.Of(s.Padding(0, 16, 12, 16), s.FontSize(11.5), s.TextColor(cDanger), s.LineHeight(1.4), s.Wrap(true))
	prefsInlineNote = s.Of(s.Padding(0, 16, 12, 16), s.FontSize(11.5), s.TextColor(cTextMuted), s.LineHeight(1.45), s.Wrap(true))
	prefsInlineWarn = s.Of(s.Padding(0, 16, 12, 16), s.FontSize(11.5), s.TextColor(cAccent), s.LineHeight(1.45), s.Wrap(true))
	prefsInlineOk   = s.Of(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(cSuccess))
)

// prefsView builds the standalone Preferences window: sidebar tabs on the
// left, grouped settings cards on the right.
func (a *app) prefsView() {
	tab := a.prefsTab
	recording := a.prefsRecording
	shortcutErr := ui.NewSignal("")
	shortcutSaved := ui.NewSignal(false)
	recentCleared := ui.NewSignal(false)
	cacheCleared := ui.NewSignal(false)
	aboutCopied := ui.NewSignal(false)

	stopRecording := func() {
		if recording.Peek() {
			recording.Set(false)
			if a.quick != nil {
				a.quick.ResumeShortcut()
			}
		}
	}

	ui.Shortcut(ui.Cmd, ui.KeyW, func() {
		stopRecording()
		a.closePreferences()
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.hibpDialogPrefs.Peek() != hibpDialogClosed {
			a.hibpDialogPrefs.Set(hibpDialogClosed)
			return
		}
		if a.accountDialogOpen.Peek() {
			a.closeAccountDialog()
			return
		}
		if a.pinDialogOpen.Peek() {
			a.closePINDialog()
			return
		}
		if recording.Peek() {
			stopRecording()
			shortcutErr.Set("")
			return
		}
		a.closePreferences()
	})

	bar := ui.Current().TitleBar()
	ui.Row().Style(prefsRoot).Children(func() {
		// Sidebar navigation
		ui.Column().Style(prefsSidebar).Children(func() {
			ui.Row().DragWindow().Style(prefsDragBar).Children(func() {
				ui.Box().Style(s.Dynamic(func() s.Attr {
					return s.Of(s.Width(bar.Get().Left+12), s.NoShrink(true))
				}))
			})
			ui.Column().Style(prefsNavList).Children(func() {
				a.prefsNavButton(tab, prefsGeneral, locales.PrefsNavGeneral(), settingsSVG, stopRecording)
				a.prefsNavButton(tab, prefsSecurity, locales.PrefsNavSecurity(), shieldSVG, stopRecording)
				a.prefsNavButton(tab, prefsQuickAccess, locales.PrefsNavQuickAccess(), prefsBoltSVG, stopRecording)
				a.prefsNavButton(tab, prefsAccount, locales.PrefsNavAccount(), prefsUserSVG, stopRecording)
				a.prefsNavButton(tab, prefsAbout, locales.PrefsNavAbout(), infoSVG, stopRecording)
			})
			ui.Text(locales.PrefsVersion(locales.AppName(), appVersion)).Style(prefsVersion)
		})

		// Content pane
		ui.Column().Style(prefsMain).Children(func() {
			ui.Row().DragWindow().Style(prefsHead).Children(func() {
				ui.Text(func() string {
					switch tab.Get() {
					case prefsSecurity:
						return locales.PrefsNavSecurity()
					case prefsQuickAccess:
						return locales.PrefsNavQuickAccess()
					case prefsAccount:
						if a.accountDetailID != nil && a.accountDetailID.Get() != "" {
							return locales.AccountDetailHead()
						}
						return locales.PrefsHeadAccount()
					case prefsAbout:
						return locales.PrefsNavAbout()
					default:
						return locales.PrefsNavGeneral()
					}
				}).Style(prefsHeadTitle)
			})
			ui.ScrollView().Style(prefsScroll).Children(func() {
				ui.Column().Style(prefsBody).Children(func() {
					ui.DynamicOn(tab.Get, func(cur prefsTab) {
						ui.Column().Style(prefsTabEnter).Children(func() {
							switch cur {
							case prefsSecurity:
								a.prefsSecurityTab()
							case prefsQuickAccess:
								a.prefsQuickAccessTab(recording, shortcutErr, shortcutSaved, recentCleared, stopRecording)
							case prefsAccount:
								a.prefsAccountTab(cacheCleared)
							case prefsAbout:
								a.prefsAboutTab(aboutCopied)
							default:
								a.prefsGeneralTab()
							}
						})
					})
				})
			})
		})
	})
	a.pinDialog()
	a.hibpDialog(a.hibpDialogPrefs)
	a.transportDialog()
	a.accountManageDialog()
}

func (a *app) prefsNavButton(tab *ui.Signal[prefsTab], id prefsTab, label string, icon *ui.SVG, onLeave func()) {
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if tab.Get() == id {
			return prefsNavItemOn
		}
		return prefsNavItem
	})).Role(ui.RoleButton).Label(label).Focusable().OnClick(func() {
		if onLeave != nil {
			onLeave()
		}
		tab.Set(id)
	}).Children(func() {
		ui.Icon(icon).Style(s.Width(15), s.Height(15), s.NoShrink(true), s.TextColor(func() s.Color {
			if tab.Get() == id {
				return cAccent
			}
			return cTextMuted
		}))
		ui.Text(label)
	})
}

func prefsSection(label string, rows func()) {
	ui.Column().Style(prefsGroup).Children(func() {
		ui.Text(strings.ToUpper(label)).Style(prefsGroupLabel)
		ui.Column().Style(prefsCard).Children(rows)
	})
}

func prefsSettingRow(first bool, title, desc string, control func()) {
	st := prefsRow
	if first {
		st = prefsRowFirst
	}
	ui.Row().Style(st).Children(func() {
		ui.Column().Style(prefsRowText).Children(func() {
			ui.Text(title).Style(prefsRowTitle)
			if desc != "" {
				ui.Text(desc).Style(prefsRowDesc)
			}
		})
		if control != nil {
			control()
		}
	})
}

func (a *app) prefsGeneralTab() {
	prefsSection(locales.PrefsSectionAppearance(), func() {
		prefsSettingRow(true, locales.PrefsTheme(), locales.PrefsThemeDesc(locales.AppNameTitle()), func() {
			ui.Row().Style(prefsSegTrack).Children(func() {
				for _, opt := range []struct {
					val, label string
				}{
					{"system", locales.PrefsThemeSystem()},
					{"light", locales.PrefsThemeLight()},
					{"dark", locales.PrefsThemeDark()},
				} {
					ui.Row().Style(s.Dynamic(func() s.Attr {
						if a.prefTheme.Get() == opt.val {
							return prefsSegOptOn
						}
						return prefsSegOpt
					})).Role(ui.RoleButton).Label(opt.label).Focusable().
						OnClick(func() { a.setThemePreference(opt.val) }).
						Children(func() {
							ui.Show(func() bool { return a.prefTheme.Get() == opt.val }, func() {
								ui.Box().Style(prefsSegPill)
							})
							ui.Text(opt.label)
						})
				}
			})
		})
	})

	// The language row offers the system's language and each language the
	// app's catalogs are written in, named in itself, as a language menu does.
	prefsSettingRow(false, locales.PrefsLanguage(), locales.PrefsLanguageDesc(locales.AppNameTitle()), func() {
		ui.Row().Style(prefsSegTrack).Children(func() {
			for _, opt := range languageOptions() {
				ui.Row().Style(s.Dynamic(func() s.Attr {
					if a.prefLocale.Get() == opt.tag {
						return prefsSegOptOn
					}
					return prefsSegOpt
				})).Role(ui.RoleButton).Label(opt.label).Focusable().
					OnClick(func() { a.setLocalePreference(opt.tag) }).
					Children(func() {
						ui.Show(func() bool { return a.prefLocale.Get() == opt.tag }, func() {
							ui.Box().Style(prefsSegPill)
						})
						ui.Text(opt.label)
					})
			}
		})
	})

	prefsSection(locales.PrefsSectionStartup(), func() {
		prefsSettingRow(true, locales.PrefsLaunchAtLogin(), locales.PrefsLaunchAtLoginDesc(locales.AppNameTitle()), func() {
			sw := ui.NewSignal(a.prefLaunchAtLogin.Peek())
			ui.Watch(a.prefLaunchAtLogin.Get, func(v, _ bool) {
				if sw.Peek() != v {
					sw.Set(v)
				}
			})
			ui.Watch(sw.Get, func(v, prev bool) {
				if v != prev {
					a.setLaunchAtLoginPreference(v)
				}
			})
			ui.Switch(sw, "").Label(locales.PrefsLaunchAtLogin())
		})
		prefsSettingRow(false, locales.PrefsStartHidden(), locales.PrefsStartHiddenDesc(), func() {
			sw := ui.NewSignal(a.prefStartMinimized.Peek())
			ui.Watch(a.prefStartMinimized.Get, func(v, _ bool) {
				if sw.Peek() != v {
					sw.Set(v)
				}
			})
			ui.Watch(sw.Get, func(v, prev bool) {
				if v != prev {
					a.setStartMinimizedPreference(v)
				}
			})
			ui.Switch(sw, "").Label(locales.PrefsStartHidden())
		})
	})
}

func (a *app) prefsSecurityTab() {
	prefsSection(locales.PrefsSectionPasswordHealth(), func() {
		prefsSettingRow(true, locales.PrefsWeakThreshold(), locales.PrefsWeakThresholdDesc(), func() {
			ui.Row().Style(prefsSegTrack).Children(func() {
				for _, opt := range []struct {
					val   int
					label string
				}{
					{1, locales.PrefsWeakThresholdLoose()},
					{security.DefaultWeakThreshold, locales.PrefsWeakThresholdStandard()},
					{3, locales.PrefsWeakThresholdStrict()},
				} {
					val, label := opt.val, opt.label
					ui.Row().Style(s.Dynamic(func() s.Attr {
						if a.prefWeakThreshold.Get() == val {
							return prefsSegOptOn
						}
						return prefsSegOpt
					})).Role(ui.RoleButton).Label(label).Focusable().
						OnClick(func() { a.setWeakThresholdPreference(val) }).
						Children(func() {
							ui.Show(func() bool { return a.prefWeakThreshold.Get() == val }, func() {
								ui.Box().Style(prefsSegPill)
							})
							ui.Text(label)
						})
				}
			})
		})
		ui.Text(func() string {
			return locales.PrefsWeakThresholdNote(a.prefWeakThreshold.Get())
		}).Style(prefsInlineNote)
	})

	prefsSection(locales.PrefsSectionBreach(), func() {
		prefsSettingRow(true, locales.PrefsHIBP(), locales.PrefsHIBPDesc(), func() {
			sw := ui.NewSignal(a.prefHIBPEnabled.Peek())
			ui.Watch(a.prefHIBPEnabled.Get, func(v, _ bool) {
				if sw.Peek() != v {
					sw.Set(v)
				}
			})
			ui.Watch(a.hibpDialogPrefs.Get, func(mode, _ hibpDialogMode) {
				if mode == hibpDialogClosed && sw.Peek() != a.prefHIBPEnabled.Peek() {
					sw.Set(a.prefHIBPEnabled.Peek())
				}
			})
			ui.Watch(sw.Get, func(v, prev bool) {
				if v == prev || v == a.prefHIBPEnabled.Peek() {
					return
				}
				if v {
					a.requestHIBPEnablePrefs()
					return
				}
				a.setHIBPEnabled(false)
			})
			ui.Switch(sw, "").Label(locales.PrefsHIBP())
		})
		ui.Show(a.prefHIBPEnabled.Get, func() {
			ui.Text(locales.PrefsHIBPEnabledNote()).Style(prefsInlineNote)
		})
		ui.Show(func() bool { return !a.prefHIBPEnabled.Get() }, func() {
			ui.Text(locales.PrefsHIBPDisabledNote()).Style(prefsInlineNote)
		})
		prefsSettingRow(false, locales.PrefsHIBPPrivacy(), locales.PrefsHIBPPrivacyDesc(), func() {
			ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsHIBPPrivacy()).Focusable().
				OnClick(a.openHIBPPrivacyPrefs).Children(func() {
				ui.Text(locales.PrefsHIBPPrivacyButton())
			})
		})
	})

	prefsSection(locales.PrefsSectionSSHAgent(), func() {
		prefsSettingRow(true, locales.PrefsSSHAgent(), locales.PrefsSSHAgentDesc(), func() {
			sw := ui.NewSignal(a.prefSSHAgentEnabled.Peek())
			ui.Watch(a.prefSSHAgentEnabled.Get, func(v, _ bool) {
				if sw.Peek() != v {
					sw.Set(v)
				}
			})
			ui.Watch(sw.Get, func(v, prev bool) {
				if v == prev || v == a.prefSSHAgentEnabled.Peek() {
					return
				}
				if err := a.setSSHAgentEnabledPreference(v); err != nil {
					sw.Set(a.prefSSHAgentEnabled.Peek())
				}
			})
			ui.Switch(sw, "").Label(locales.PrefsSSHAgent())
		})
		ui.Show(a.prefSSHAgentEnabled.Get, func() {
			prefsSettingRow(false, locales.PrefsSSHAgentMode(), locales.PrefsSSHAgentModeDesc(), func() {
				ui.Row().Style(prefsSegTrack).Children(func() {
					for _, opt := range []struct {
						val, label string
					}{
						{string(sshagent.ModeAsk), locales.PrefsSSHAgentModeAsk()},
						{string(sshagent.ModeVaultLock), locales.PrefsSSHAgentModeVault()},
					} {
						ui.Row().Style(s.Dynamic(func() s.Attr {
							if a.prefSSHAgentMode.Get() == opt.val {
								return prefsSegOptOn
							}
							return prefsSegOpt
						})).Role(ui.RoleButton).Label(opt.label).Focusable().
							OnClick(func() { a.setSSHAgentModePreference(opt.val) }).
							Children(func() {
								ui.Show(func() bool { return a.prefSSHAgentMode.Get() == opt.val }, func() {
									ui.Box().Style(prefsSegPill)
								})
								ui.Text(opt.label)
							})
					}
				})
			})
			ui.Show(func() bool { return a.prefSSHAgentMode.Get() == string(sshagent.ModeAsk) }, func() {
				ui.Text(locales.PrefsSSHAgentAskNote()).Style(prefsInlineNote, s.Wrap(true))
			})
			ui.Show(func() bool { return a.prefSSHAgentMode.Get() == string(sshagent.ModeVaultLock) }, func() {
				ui.Text(locales.PrefsSSHAgentVaultNote()).Style(prefsInlineWarn, s.Wrap(true))
			})
			prefsSettingRow(false, locales.PrefsSSHAgentEndpoint(), locales.PrefsSSHAgentEndpointDesc(), func() {
				ui.Column().Style(s.Align(s.End), s.Gap(6), s.MaxWidth(280), s.NoShrink(true)).Children(func() {
					ui.Text(func() string { return a.prefSSHAgentEndpoint.Get() }).
						Style(s.FontSize(11), s.Font("SF Mono"), s.TextColor(cTextMuted), s.Wrap(true))
					ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsSSHAgentCopyEndpoint()).Focusable().
						OnClick(func() {
							if ep := a.prefSSHAgentEndpoint.Peek(); ep != "" {
								a.copyText(ep)
							}
						}).Children(func() { ui.Text(locales.PrefsSSHAgentCopyEndpoint()) })
				})
			})
			ui.Text(locales.PrefsSSHAgentNote()).Style(prefsInlineNote, s.Wrap(true))
		})
		ui.Show(func() bool { return a.prefSSHAgentErr.Get() != "" }, func() {
			ui.Text(func() string { return a.prefSSHAgentErr.Get() }).Style(prefsInlineErr, s.Wrap(true))
		})
	})

	prefsSection(locales.PrefsSectionBiometrics(), func() {
		ui.Show(a.bioAvailable.Get, func() {
			prefsSettingRow(true, locales.PrefsTouchID(), locales.PrefsTouchIDDesc(), func() {
				sw := ui.NewSignal(a.prefTouchID.Peek())
				ui.Watch(a.prefTouchID.Get, func(v, _ bool) {
					if sw.Peek() != v {
						sw.Set(v)
					}
				})
				ui.Watch(sw.Get, func(v, prev bool) {
					if v != prev && v != a.prefTouchID.Peek() {
						a.setTouchIDPreference(v)
					}
				})
				ui.Switch(sw, "").Label(locales.PrefsTouchID())
			})
			ui.Show(func() bool { return a.prefTouchID.Get() && a.bioModeSig.Get() == bioModeHardware }, func() {
				ui.Text(locales.PrefsTouchIDHardwareNote()).Style(prefsInlineNote)
			})
			ui.Show(func() bool { return a.prefTouchID.Get() && a.bioModeSig.Get() == bioModeSession }, func() {
				ui.Text(locales.PrefsTouchIDSessionNote()).Style(prefsInlineWarn)
			})
			ui.Show(func() bool { return a.bioPrefsNotice.Get() != "" && a.bioModeSig.Get() != bioModeSession }, func() {
				ui.Text(func() string { return a.bioPrefsNotice.Get() }).Style(prefsInlineWarn)
			})
			ui.Show(func() bool { return a.bioPrefsErr.Get() != "" }, func() {
				ui.Text(func() string { return a.bioPrefsErr.Get() }).Style(prefsInlineErr)
			})
		})

		ui.Row().Style(s.Dynamic(func() s.Attr {
			if a.bioAvailable.Get() {
				return prefsRow
			}
			return prefsRowFirst
		})).Children(func() {
			ui.Column().Style(prefsRowText).Children(func() {
				ui.Text(locales.PrefsPINUnlock()).Style(prefsRowTitle)
				ui.Text(locales.PrefsPINUnlockDesc()).Style(prefsRowDesc)
			})
			sw := ui.NewSignal(a.prefPINUnlock.Peek())
			ui.Watch(a.prefPINUnlock.Get, func(v, _ bool) {
				if sw.Peek() != v {
					sw.Set(v)
				}
			})
			ui.Watch(a.pinDialogOpen.Get, func(open, _ bool) {
				if !open && sw.Peek() != a.prefPINUnlock.Peek() {
					sw.Set(a.prefPINUnlock.Peek())
				}
			})
			ui.Watch(sw.Get, func(v, prev bool) {
				if v == prev || v == a.prefPINUnlock.Peek() {
					return
				}
				if v {
					if !a.openPINDialog(false) {
						sw.Set(false)
					}
					return
				}
				a.disablePIN()
			})
			ui.Switch(sw, "").Label(locales.PrefsPINUnlock())
		})

		ui.Show(a.prefPINUnlock.Get, func() {
			prefsSettingRow(false, locales.PrefsPINRequireMaster(), locales.PrefsPINRequireMasterDesc(), func() {
				sw := ui.NewSignal(a.prefPINRequireMaster.Peek())
				ui.Watch(a.prefPINRequireMaster.Get, func(v, _ bool) {
					if sw.Peek() != v {
						sw.Set(v)
					}
				})
				ui.Watch(sw.Get, func(v, prev bool) {
					if v != prev && v != a.prefPINRequireMaster.Peek() {
						a.setPINRequireMasterPreference(v)
					}
				})
				ui.Switch(sw, "").Label(locales.PrefsPINRequireMaster())
			})
			prefsSettingRow(false, locales.PrefsPINChange(), locales.PrefsPINChangeDesc(), func() {
				ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.PrefsPINChange()).Focusable().
					OnClick(func() { a.openPINDialog(true) }).
					Children(func() { ui.Text(locales.PrefsPINChangeButton()) })
			})
			ui.Show(func() bool { return a.prefPINRequireMaster.Get() }, func() {
				ui.Text(locales.PrefsPINSessionNote()).Style(prefsInlineNote)
			})
			ui.Show(func() bool { return !a.prefPINRequireMaster.Get() }, func() {
				ui.Text(locales.PrefsPINPersistentNote()).Style(prefsInlineWarn)
			})
		})
		ui.Show(func() bool { return a.pinPrefsErr.Get() != "" }, func() {
			ui.Text(func() string { return a.pinPrefsErr.Get() }).Style(prefsInlineErr)
		})
	})

	prefsSection(locales.PrefsSectionAutoLock(), func() {
		prefsSettingRow(true, locales.PrefsLockAfter(), locales.PrefsLockAfterDesc(), func() {
			sel := ui.NewSignal(a.prefAutoLock.Peek())
			ui.Watch(a.prefAutoLock.Get, func(v, _ string) {
				if sel.Peek() != v {
					sel.Set(v)
				}
			})
			ui.Watch(sel.Get, func(v, prev string) {
				if v != prev {
					if mins, ok := intForLabel(autoLockOptions, v); ok {
						a.setAutoLockPreference(mins)
					}
				}
			})
			ui.Select(sel, optionLabels(autoLockOptions)).Label(locales.PrefsLockAfter()).Style(prefsSelect)
		})
		prefsSettingRow(false, locales.PrefsLockOnScreenLock(), locales.PrefsLockOnScreenLockDesc(), func() {
			sw := ui.NewSignal(a.prefLockScreen.Peek())
			ui.Watch(a.prefLockScreen.Get, func(v, _ bool) {
				if sw.Peek() != v {
					sw.Set(v)
				}
			})
			ui.Watch(sw.Get, func(v, prev bool) {
				if v != prev {
					a.setLockOnScreenLockPreference(v)
				}
			})
			ui.Switch(sw, "").Label(locales.PrefsLockOnScreenLock())
		})
		prefsSettingRow(false, locales.PrefsLockOnSleep(), locales.PrefsLockOnSleepDesc(), func() {
			sw := ui.NewSignal(a.prefLockSleep.Peek())
			ui.Watch(a.prefLockSleep.Get, func(v, _ bool) {
				if sw.Peek() != v {
					sw.Set(v)
				}
			})
			ui.Watch(sw.Get, func(v, prev bool) {
				if v != prev {
					a.setLockOnSleepPreference(v)
				}
			})
			ui.Switch(sw, "").Label(locales.PrefsLockOnSleep())
		})
	})

	prefsSection(locales.PrefsSectionClipboard(), func() {
		prefsSettingRow(true, locales.PrefsClearClipboard(), locales.PrefsClearClipboardDesc(), func() {
			sel := ui.NewSignal(a.prefClipClear.Peek())
			ui.Watch(a.prefClipClear.Get, func(v, _ string) {
				if sel.Peek() != v {
					sel.Set(v)
				}
			})
			ui.Watch(sel.Get, func(v, prev string) {
				if v != prev {
					if secs, ok := intForLabel(clipboardClearOptions, v); ok {
						a.setClipboardClearPreference(secs)
					}
				}
			})
			ui.Select(sel, optionLabels(clipboardClearOptions)).Label(locales.PrefsClearClipboard()).Style(prefsSelect)
		})
	})
}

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
