package app

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"vanguard/internal/crypto"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type accountTimeoutPillMatch struct{}

var accountTimeoutSegPill = s.Of(
	prefsSegPillBase,
	ui.Animate(&ui.Transition{Animation: ui.Snappy, Match: accountTimeoutPillMatch{}}),
)

var (
	accountTargetCard = s.Of(
		s.Width(s.Fill), s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Padding(10, 12), s.Radius(10),
		s.Background(cDetailBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	accountTargetNote = s.Of(s.FontSize(11), s.TextColor(cTextMuted), s.Wrap(true), s.LineHeight(1.4))
	accountDlgDanger  = s.Of(
		dlgSave,
		s.Background(cDanger), s.TextColor(cAccentText),
		s.Hover(s.Background(cDanger.Alpha(0.88))),
	)
	accountDangerGroupLabel = s.Of(prefsGroupLabel, s.TextColor(cDanger))
	accountBulletRow        = s.Of(s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(8))
	accountBullet           = s.Of(s.FontSize(12), s.TextColor(cDanger), s.NoShrink(true))
	accountBulletText       = s.Of(s.FontSize(12), s.TextColor(cTextSecondary), s.Wrap(true), s.LineHeight(1.45), s.Grow(1), s.Basis(0))
	accountWarnLine         = s.Of(s.FontSize(11.5), s.TextColor(cAccent), s.LineHeight(1.45), s.Wrap(true))
	accountValueText        = s.Of(s.FontSize(12.5), s.TextColor(cTextSecondary), s.NoShrink(true))
)

// accountActionBlockedTracked is the reactive form of accountActionBlocked
// for the Preferences view, so lock state changes redraw the buttons.
func (a *app) accountActionBlockedTracked(sl *accountSlot) string {
	if sl == nil || sl.Session == nil {
		return locales.AccountUnavailableLocal()
	}
	if sl.Locked.Get() || sl.Session.Locked() {
		return locales.AccountLockedHint()
	}
	return ""
}

// prefsAccountButton renders a Preferences-style action button; disabled
// buttons are dimmed and ignore clicks. Availability is evaluated reactively
// so lock-state changes redraw the button.
func (a *app) prefsAccountButton(label string, enabled func() bool, danger bool, onClick func()) {
	base := prefsBtn
	if danger {
		base = prefsDangerBtn
	}
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if enabled() {
			return base
		}
		return s.Of(base, s.Opacity(0.45))
	})).Role(ui.RoleButton).Label(label).Focusable().OnClick(func() {
		if enabled() {
			onClick()
		}
	}).Children(func() { ui.Text(label) })
}

// prefsAccountDetail is the Account detail page inside Preferences.
func (a *app) prefsAccountDetail(sl *accountSlot) {
	email := sl.Account.Email
	kdf := crypto.KDFParams{}
	if sl.Session != nil {
		if sl.Session.Email != "" {
			email = sl.Session.Email
		}
		kdf = sl.Session.KDF
	}
	name := sl.displayLabel()
	initial := "?"
	if r, _ := utf8.DecodeRuneInString(name); r != utf8.RuneError {
		initial = strings.ToUpper(string(r))
	}
	canManage := func() bool { return a.accountActionBlockedTracked(sl) == "" }

	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(10)).Children(func() {
			ui.Row().Style(prefsBtn).Role(ui.RoleButton).Label(locales.AccountBackToList()).Focusable().
				OnClick(a.closeAccountDetail).
				Children(func() { ui.Text(locales.AccountBackToList()) })
			ui.Show(func() bool { return a.accountNotice.Get() != "" }, func() {
				ui.Text(func() string { return a.accountNotice.Get() }).Style(prefsInlineOk)
			})
		})

		ui.Column().Style(prefsCard).Children(func() {
			ui.Row().Style(prefsRowFirst).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Grow(1), s.Basis(0)).Children(func() {
					ui.Box().Style(
						s.Width(42), s.Height(42), s.Radius(21), s.NoShrink(true),
						s.Align(s.Center), s.Justify(s.Center),
						s.Background(sl.color().Alpha(0.16)),
					).Children(func() {
						ui.Text(initial).Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(sl.color()))
					})
					ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
						ui.Text(name).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
						ui.Text(email).Style(s.FontSize(12), s.TextColor(cTextMuted), s.SingleLine(true))
						ui.Text(sl.host()).Style(s.FontSize(11.5), s.TextColor(cTextMuted), s.SingleLine(true))
					})
				})
			})
			ui.Text(locales.AccountOnlyThisAccount()).Style(s.Padding(0, 16, 13, 16), accountTargetNote)
		})

		ui.Show(func() bool { return a.accountActionBlockedTracked(sl) != "" }, func() {
			ui.Column().Style(
				s.Width(s.Fill), s.Padding(11, 14), s.Radius(10), s.Gap(4),
				s.Background(cDangerSoft), s.BorderWidth(1), s.BorderColor(cDanger.Alpha(0.25)),
			).Children(func() {
				ui.Text(func() string { return a.accountActionBlockedTracked(sl) }).Style(s.FontSize(12), s.TextColor(cDanger), s.Wrap(true), s.LineHeight(1.4))
			})
		})

		prefsSection(locales.AccountSectionAccountInfo(), func() {
			prefsSettingRow(true, locales.AccountRowEmailTitle(), locales.AccountRowEmailReadOnlyDesc(), func() {
				ui.Text(email).Style(accountValueText)
			})
			prefsSettingRow(false, locales.AccountRowServerTitle(), locales.AccountRowServerDesc(), func() {
				ui.Text(sl.host()).Style(accountValueText)
			})
			prefsSettingRow(false, locales.MenuSignOut(), locales.AccountSignOutDesc(), func() {
				a.prefsAccountButton(locales.MenuSignOut(), func() bool { return true }, false, func() {
					a.post(func() { a.signOutSlot(sl) })
				})
			})
		})

		prefsSection(locales.AccountSectionSecurity(), func() {
			prefsSettingRow(true, locales.AccountRowPasswordTitle(), locales.AccountRowPasswordDesc(), func() {
				a.prefsAccountButton(locales.AccountChangePasswordButton(), canManage, false, func() {
					a.openAccountDialog(acctDialogPassword, sl)
				})
			})
			kdfDesc := locales.AccountRowKDFDesc("—")
			if sl.Session != nil {
				kdfDesc = locales.AccountRowKDFDesc(kdfSummary(kdf))
				if kdfIsWeak(kdf) {
					kdfDesc = locales.AccountRowKDFDescWeak(kdfSummary(kdf))
				}
			}
			prefsSettingRow(false, locales.AccountRowKDFTitle(), kdfDesc, func() {
				a.prefsAccountButton(locales.AccountChangeKDFButton(), canManage, false, func() {
					a.openAccountDialog(acctDialogKDF, sl)
				})
			})
			prefsSettingRow(false, locales.AccountRowEmailChangeTitle(), locales.AccountRowEmailChangeDesc(), func() {
				a.prefsAccountButton(locales.AccountChangeEmailButton(), canManage, false, func() {
					a.openAccountDialog(acctDialogEmail, sl)
				})
			})
			prefsSettingRow(false, locales.AccountRowLoginRequestsTitle(), locales.AccountRowLoginRequestsDesc(), func() {
				a.prefsAccountButton(locales.AccountCheckLoginRequestsButton(), canManage, false, func() {
					a.refreshSlotAuthRequests(sl, true, true)
				})
			})
			prefsSettingRow(false, locales.AccountRowDeviceTrustTitle(), func() string {
				if sl.DeviceTrusted != nil && sl.DeviceTrusted.Peek() {
					return locales.AccountRowDeviceTrustTrustedDesc()
				}
				return locales.AccountRowDeviceTrustUntrustedDesc()
			}(), func() {
				canRevoke := func() bool {
					if a.accountsRev != nil {
						a.accountsRev.Get()
					}
					trusted := sl.DeviceTrusted != nil && sl.DeviceTrusted.Get()
					return trusted || sl.EncryptedTwoFactorToken != ""
				}
				a.prefsAccountButton(locales.AccountRevokeDeviceTrustButton(), canRevoke, false, func() {
					a.revokeSlotDeviceTrust(sl)
				})
			})
			prefsSettingRow(false, locales.PrefsTimeoutAction(), locales.AccountTimeoutActionDesc(), func() {
				curAction := func() string {
					if a.accountsRev != nil {
						a.accountsRev.Get()
					}
					if a.prefTimeoutAction != nil {
						a.prefTimeoutAction.Get()
					}
					return a.slotTimeoutAction(sl)
				}
				ui.Row().Style(prefsSegTrack).Children(func() {
					for _, opt := range []struct {
						val, label string
					}{
						{TimeoutActionLock, locales.PrefsTimeoutActionLock()},
						{TimeoutActionLogout, locales.PrefsTimeoutActionLogout()},
					} {
						val, label := opt.val, opt.label
						ui.Row().Style(s.Dynamic(func() s.Attr {
							if curAction() == val {
								return prefsSegOptOn
							}
							return prefsSegOpt
						})).Role(ui.RoleButton).Label(label).Focusable().
							OnClick(func() { a.setSlotTimeoutAction(sl, val) }).
							Children(func() {
								ui.Show(func() bool { return curAction() == val }, func() {
									ui.Box().Style(accountTimeoutSegPill)
								})
								ui.Text(label)
							})
					}
				})
			})
		})

		ui.Column().Style(prefsGroup).Children(func() {
			ui.Text(strings.ToUpper(locales.AccountSectionDanger())).Style(accountDangerGroupLabel)
			ui.Column().Style(prefsCard).Children(func() {
				prefsSettingRow(true, locales.AccountRowDeleteTitle(), locales.AccountRowDeleteDesc(), func() {
					a.prefsAccountButton(locales.AccountDeleteButton(), canManage, true, func() {
						a.openAccountDialog(acctDialogDelete, sl)
					})
				})
			})
		})
	})
}

func (a *app) accountDialogTitle(kind string) string {
	switch kind {
	case acctDialogPassword:
		return locales.AccountDlgPasswordTitle()
	case acctDialogKDF:
		return locales.AccountDlgKDFTitle()
	case acctDialogEmail:
		return locales.AccountDlgEmailTitle()
	case acctDialogDelete:
		return locales.AccountDlgDeleteTitle()
	}
	return ""
}

func (a *app) accountDialogSubtitle(kind string) string {
	switch kind {
	case acctDialogPassword:
		return locales.AccountDlgPasswordSub()
	case acctDialogKDF:
		return locales.AccountDlgKDFSub()
	case acctDialogEmail:
		return locales.AccountDlgEmailSub()
	case acctDialogDelete:
		return locales.AccountDlgDeleteSub()
	}
	return ""
}

func (a *app) accountDialogIcon(kind string) *ui.SVG {
	switch kind {
	case acctDialogPassword:
		return lockSVG
	case acctDialogKDF:
		return shieldSVG
	case acctDialogEmail:
		return editSVG
	case acctDialogDelete:
		return trashSVG
	}
	return shieldSVG
}

// accountManageDialog renders the centered account management dialogs. Every
// dialog pins the target account at the top and states that only that account
// is affected.
func (a *app) accountManageDialog() {
	ui.Dialog(a.accountDialogOpen, func(panel ui.Element) {
		kind := a.accountDialogKind.Peek()
		panel.Label(a.accountDialogTitle(kind)).Style(dialogAnim)
		sl := a.accountDialogSlotFor()
		if sl == nil {
			ui.Column().Style(s.Width(420), s.MaxWidth(s.Fill), s.Gap(10)).Children(func() {
				ui.Text(locales.AccountErrSessionGone()).Style(dlgError, s.Wrap(true))
				ui.Row().Style(dlgFoot, s.Justify(s.End)).Children(func() {
					ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.CommonClose()).Focusable().
						OnClick(a.closeAccountDialog).Children(func() { ui.Text(locales.CommonClose()) })
				})
			})
			return
		}
		ui.Column().Style(s.Width(452), s.MaxWidth(s.Fill), s.Gap(14)).Children(func() {
			ui.Row().Style(dlgHead).Children(func() {
				ui.Box().Style(dlgBadge, s.Background(func() s.Color {
					if kind == acctDialogDelete {
						return cDangerSoft
					}
					return cAccentSoft
				}())).Children(func() {
					ui.Icon(a.accountDialogIcon(kind)).Style(s.Width(18), s.Height(18), s.TextColor(func() s.Color {
						if kind == acctDialogDelete {
							return cDanger
						}
						return cAccent
					}()))
				})
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
					ui.Text(a.accountDialogTitle(kind)).Style(dlgTitle)
					ui.Text(a.accountDialogSubtitle(kind)).Style(dlgSub, s.Wrap(true))
				})
				ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
					OnClick(a.closeAccountDialog).Children(func() {
					ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
				})
			})

			a.accountDialogTarget(sl)

			ui.DynamicOn(a.accountDialogKind.Get, func(k string) {
				ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
					ui.ScrollView().Style(s.Width(s.Fill), s.MaxHeight(360)).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
							switch k {
							case acctDialogPassword:
								a.accountPasswordFields(sl)
							case acctDialogKDF:
								a.accountKDFFields(sl)
							case acctDialogEmail:
								a.accountEmailFields(sl)
							case acctDialogDelete:
								a.accountDeleteFields(sl)
							}
						})
					})
					ui.Show(func() bool { return a.accountErr.Get() != "" }, func() {
						ui.Text(func() string { return a.accountErr.Get() }).Style(dlgError, s.Wrap(true))
					})
					switch k {
					case acctDialogPassword:
						a.accountDialogFooter(a.submitAccountPassword, locales.AccountDlgPasswordSubmit(), locales.AccountDlgPasswordSaving(), false)
					case acctDialogKDF:
						a.accountDialogFooter(a.submitAccountKDF, locales.AccountDlgKDFSubmit(), locales.AccountDlgKDFSaving(), false)
					case acctDialogEmail:
						a.accountEmailFooter()
					case acctDialogDelete:
						a.accountDeleteFooter()
					}
				})
			})
		})
	})
}

// accountDialogTarget pins the target account's identity at the top of every
// management dialog.
func (a *app) accountDialogTarget(sl *accountSlot) {
	name := sl.displayLabel()
	email := sl.Account.Email
	if sl.Session != nil && sl.Session.Email != "" {
		email = sl.Session.Email
	}
	initial := "?"
	if r, _ := utf8.DecodeRuneInString(name); r != utf8.RuneError {
		initial = strings.ToUpper(string(r))
	}
	ui.Column().Style(accountTargetCard).Children(func() {
		ui.Box().Style(
			s.Width(32), s.Height(32), s.Radius(16), s.NoShrink(true),
			s.Align(s.Center), s.Justify(s.Center),
			s.Background(sl.color().Alpha(0.16)),
		).Children(func() {
			ui.Text(initial).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(sl.color()))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
			ui.Text(name).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
			ui.Text(email+" · "+sl.host()).Style(s.FontSize(11.5), s.TextColor(cTextMuted), s.SingleLine(true))
			ui.Text(locales.AccountOnlyThisAccount()).Style(accountTargetNote)
		})
	})
}

func (a *app) accountDialogFooter(onSubmit func(), submitLabel, busyLabel string, danger bool) {
	ui.Row().Style(dlgFoot, s.Justify(s.End)).Children(func() {
		ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.CommonCancel()).Focusable().
			OnClick(a.closeAccountDialog).Children(func() { ui.Text(locales.CommonCancel()) })
		a.accountDialogSubmitButton(onSubmit, submitLabel, busyLabel, danger)
	})
}

func (a *app) accountDialogSubmitButton(onSubmit func(), label, busyLabel string, danger bool) {
	style := dlgSave
	if danger {
		style = accountDlgDanger
	}
	ui.Show(func() bool { return !a.accountBusy.Get() }, func() {
		ui.Row().Style(style).Role(ui.RoleButton).Label(label).Focusable().OnClick(onSubmit).
			Children(func() { ui.Text(label) })
	})
	ui.Show(a.accountBusy.Get, func() {
		ui.Row().Style(s.Of(style, s.Opacity(0.6))).Role(ui.RoleButton).Label(busyLabel).Focusable().
			Children(func() { ui.Text(busyLabel) })
	})
}

func (a *app) accountPasswordFields(sl *accountSlot) {
	ui.Column().Style(dlgFields, s.Padding(0)).Children(func() {
		a.secretField(locales.AccountDlgCurrentPassword(), a.acctCurrentPw, "", a.acctCurrentPwErr, a.acctShowCurrent, eyeLabel, true, nil)
		a.secretField(locales.AccountDlgNewPassword(), a.acctNewPw, "", a.acctNewPwErr, a.acctShowNew, eyeLabel, false, nil)
		a.strengthMeter(a.acctNewPw)
		a.secretField(locales.AccountDlgConfirmPassword(), a.acctConfirmPw, "", a.acctConfirmPwErr, a.acctShowConfirm, eyeLabel, false, a.submitAccountPassword)
		ui.Text(locales.AccountDlgPasswordHint()).Style(dlgHint, s.Wrap(true))
	})
}

func (a *app) accountKDFFields(sl *accountSlot) {
	current := crypto.KDFParams{}
	if sl.Session != nil {
		current = sl.Session.KDF
	}
	ui.Column().Style(dlgFields, s.Padding(0)).Children(func() {
		ui.Column().Style(dlgSection).Children(func() {
			ui.Text(locales.AccountDlgKDFCurrent(kdfSummary(current))).Style(dlgHint, s.Wrap(true))
			ui.Show(func() bool { return kdfIsWeak(current) }, func() {
				ui.Text(locales.AccountKDFWeakWarning(current.Iterations)).Style(accountWarnLine)
			})
			ui.Column().Style(s.Gap(6)).Children(func() {
				ui.Text(locales.AccountDlgKDFTypeLabel()).Style(dlgLabel)
				ui.Row().Style(prefsSegTrack).Children(func() {
					for _, opt := range []struct {
						val   int
						label func() string
					}{
						{crypto.KDFPBKDF2, locales.AccountDlgKDFPBKDF2},
						{crypto.KDFArgon2id, locales.AccountDlgKDFArgon2},
					} {
						ui.Row().Style(s.Dynamic(func() s.Attr {
							if a.acctKDFType.Get() == opt.val {
								return prefsSegOptOn
							}
							return prefsSegOpt
						})).Role(ui.RoleButton).Label(opt.label()).Focusable().
							OnClick(func() {
								if a.accountBusy.Peek() {
									return
								}
								a.acctKDFType.Set(opt.val)
								a.acctKDFErr.Set("")
							}).Children(func() {
							ui.Show(func() bool { return a.acctKDFType.Get() == opt.val }, func() {
								ui.Box().Style(prefsSegPill)
							})
							ui.Text(opt.label())
						})
					}
				})
			})
			ui.DynamicOn(a.acctKDFType.Get, func(kind int) {
				if kind == crypto.KDFPBKDF2 {
					a.accountKDFNumberField(
						locales.AccountDlgKDFIterationsPBKDF2(),
						a.acctKDFIterations,
						locales.AccountDlgKDFPBKDF2Hint(),
						a.acctKDFErr,
					)
					return
				}
				a.accountKDFNumberField(
					locales.AccountDlgKDFMemory(),
					a.acctArgonMemory,
					locales.AccountDlgKDFArgonMemoryHint(),
					a.acctKDFErr,
				)
				ui.Row().Style(dlgRow).Children(func() {
					ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
						a.accountKDFNumberField(
							locales.AccountDlgKDFIterationsArgon(),
							a.acctArgonIters,
							locales.AccountDlgKDFArgonIterationsHint(),
							a.acctKDFErr,
						)
					})
					ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
						a.accountKDFNumberField(
							locales.AccountDlgKDFParallelism(),
							a.acctArgonParallel,
							locales.AccountDlgKDFArgonParallelismHint(),
							a.acctKDFErr,
						)
					})
				})
				ui.Show(func() bool { return a.accountKDFHighMemory() >= 128 }, func() {
					ui.Text(func() string { return locales.AccountDlgKDFHighMemoryHint(a.accountKDFHighMemory()) }).Style(accountWarnLine)
				})
			})
			ui.Show(func() bool { return a.acctKDFErr.Get() != "" }, func() {
				ui.Text(func() string { return a.acctKDFErr.Get() }).Style(dlgError, s.Wrap(true))
			})
		})
		a.secretField(locales.AccountDlgCurrentPassword(), a.acctCurrentPw, "", a.acctCurrentPwErr, a.acctShowCurrent, eyeLabel, true, a.submitAccountKDF)
		ui.Text(locales.AccountDlgKDFBackgroundHint()).Style(dlgHint, s.Wrap(true))
	})
}

func (a *app) accountKDFHighMemory() int {
	if a.acctKDFType.Get() != crypto.KDFArgon2id {
		return 0
	}
	mem, err := strconv.Atoi(strings.TrimSpace(a.acctArgonMemory.Get()))
	if err != nil {
		return 0
	}
	return mem
}

func (a *app) accountKDFNumberField(label string, value *ui.Signal[string], hint string, errMsg *ui.Signal[string]) {
	ui.Column().Style(dlgField).Children(func() {
		ui.Field(label, func() {
			in := ui.TextInput(value)
			in.OnChange(func() {
				errMsg.Set("")
				a.accountErr.Set("")
			})
			in.Style(dlgInputMono)
		})
		ui.Text(hint).Style(dlgHint, s.Wrap(true))
	})
}

func (a *app) accountEmailFields(sl *accountSlot) {
	currentEmail := sl.Account.Email
	if sl.Session != nil && sl.Session.Email != "" {
		currentEmail = sl.Session.Email
	}
	ui.Column().Style(dlgFields, s.Padding(0)).Children(func() {
		ui.Column().Style(dlgSection).Children(func() {
			ui.Column().Style(dlgField).Children(func() {
				ui.Text(locales.AccountDlgEmailCurrent()).Style(dlgLabel)
				ui.Text(currentEmail).Style(s.FontSize(13), s.TextColor(cTextPrimary), s.SingleLine(true))
			})
			ui.DynamicOn(a.accountEmailStep.Get, func(step int) {
				if step == 0 {
					ui.Column().Style(dlgField).Children(func() {
						ui.Field(locales.AccountDlgEmailNew(), func() {
							in := ui.TextInput(a.acctNewEmail).Placeholder("you@example.com")
							in.OnChange(func() {
								a.acctNewEmailErr.Set("")
								a.accountErr.Set("")
							})
							in.Style(dlgInput)
						}).Error(func() string { return a.acctNewEmailErr.Get() })
					})
					ui.Column().Style(dlgField).Children(func() {
						ui.Field(locales.AccountDlgEmailConfirm(), func() {
							in := ui.TextInput(a.acctConfirmEmail).Placeholder("you@example.com")
							in.OnChange(func() {
								a.acctConfirmEmailErr.Set("")
								a.accountErr.Set("")
							})
							in.Style(dlgInput)
						}).Error(func() string { return a.acctConfirmEmailErr.Get() })
					})
					ui.Text(locales.AccountDlgEmailSignOutNote()).Style(dlgHint, s.Wrap(true))
					return
				}
				ui.Column().Style(dlgField).Children(func() {
					ui.Text(func() string { return locales.AccountDlgEmailSentTo(a.accountEmailSent.Get()) }).
						Style(s.FontSize(12.5), s.TextColor(cTextPrimary), s.Wrap(true), s.LineHeight(1.45))
				})
				ui.Column().Style(dlgField).Children(func() {
					ui.Field(locales.AccountDlgEmailCode(), func() {
						in := ui.TextInput(a.acctEmailCode).Placeholder("123456")
						in.OnChange(func() {
							a.acctEmailCodeErr.Set("")
							a.accountErr.Set("")
						})
						in.OnSubmit(a.submitAccountEmailVerify)
						in.Style(dlgInputMono)
					}).Error(func() string { return a.acctEmailCodeErr.Get() })
				})
				ui.Text(locales.AccountDlgEmailSMTPHint()).Style(dlgHint, s.Wrap(true))
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					a.prefsAccountButton(locales.AccountDlgEmailResend(), func() bool { return !a.accountBusy.Peek() }, false, a.submitAccountEmailCode)
					ui.Row().Style(s.Padding(2, 4), s.Radius(6), s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(cAccent), s.Background(cAccentSoft)).
						Role(ui.RoleButton).Label(locales.AccountDlgEmailBack()).Focusable().
						OnClick(func() {
							if a.accountBusy.Peek() {
								return
							}
							a.acctEmailCode.Set("")
							a.acctEmailCodeErr.Set("")
							a.accountErr.Set("")
							a.accountEmailStep.Set(0)
						}).Children(func() { ui.Text(locales.AccountDlgEmailBack()) })
				})
			})
		})
		a.secretField(locales.AccountDlgCurrentPassword(), a.acctCurrentPw, "", a.acctCurrentPwErr, a.acctShowCurrent, eyeLabel, false, nil)
	})
}

func (a *app) accountEmailFooter() {
	ui.DynamicOn(a.accountEmailStep.Get, func(step int) {
		ui.Row().Style(dlgFoot, s.Justify(s.End)).Children(func() {
			ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.CommonCancel()).Focusable().
				OnClick(a.closeAccountDialog).Children(func() { ui.Text(locales.CommonCancel()) })
			if step == 0 {
				a.accountDialogSubmitButton(a.submitAccountEmailCode, locales.AccountDlgEmailSendCode(), locales.AccountDlgEmailSending(), false)
			} else {
				a.accountDialogSubmitButton(a.submitAccountEmailVerify, locales.AccountDlgEmailVerify(), locales.AccountDlgEmailVerifying(), false)
			}
		})
	})
}

func (a *app) accountDeleteFields(sl *accountSlot) {
	ui.DynamicOn(a.accountDeleteStep.Get, func(step int) {
		if step == 0 {
			targetEmail := sl.Account.Email
			if sl.Session != nil && sl.Session.Email != "" {
				targetEmail = sl.Session.Email
			}
			ui.Column().Style(dlgFields, s.Padding(0)).Children(func() {
				ui.Column().Style(
					s.Width(s.Fill), s.Padding(12, 14), s.Radius(10), s.Gap(8),
					s.Background(cDangerSoft), s.BorderWidth(1), s.BorderColor(cDanger.Alpha(0.28)),
				).Children(func() {
					ui.Text(locales.AccountDlgDeleteHeading()).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cDanger))
					for _, line := range []string{
						locales.AccountDlgDeleteBulletVault(),
						locales.AccountDlgDeleteBulletOrg(),
						locales.AccountDlgDeleteBulletDevice(),
					} {
						ui.Row().Style(accountBulletRow).Children(func() {
							ui.Text("•").Style(accountBullet)
							ui.Text(line).Style(accountBulletText)
						})
					}
				})
				ui.Column().Style(dlgField).Children(func() {
					ui.Text(targetEmail).Style(s.FontSize(12.5), s.TextColor(cTextSecondary), s.SingleLine(true))
					ui.Text(locales.AccountDlgDeleteExportHint()).Style(dlgHint, s.Wrap(true))
					a.prefsAccountButton(locales.AccountDlgDeleteExport(), func() bool { return !a.accountBusy.Peek() }, false, a.exportAccountBeforeDelete)
				})
			})
			return
		}
		ui.Column().Style(dlgFields, s.Padding(0)).Children(func() {
			ui.Text(locales.AccountDlgDeleteConfirmSub()).Style(dlgHint, s.Wrap(true))
			a.secretField(locales.AccountDlgCurrentPassword(), a.acctCurrentPw, "", a.acctCurrentPwErr, a.acctShowCurrent, eyeLabel, true, nil)
			ui.Column().Style(dlgField).Children(func() {
				ui.Field(locales.AccountDlgDeleteEmailLabel(), func() {
					in := ui.TextInput(a.acctDeleteEmail)
					in.OnChange(func() {
						a.acctDeleteEmailErr.Set("")
						a.accountErr.Set("")
					})
					in.OnSubmit(a.submitAccountDelete)
					in.Style(dlgInput)
				}).Error(func() string { return a.acctDeleteEmailErr.Get() })
			})
			ui.Text(locales.AccountDlgDeleteNetworkNote()).Style(dlgHint, s.Wrap(true))
		})
	})
}

func (a *app) accountDeleteFooter() {
	ui.DynamicOn(a.accountDeleteStep.Get, func(step int) {
		if step == 0 {
			ui.Row().Style(dlgFoot, s.Justify(s.End)).Children(func() {
				ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.CommonCancel()).Focusable().
					OnClick(a.closeAccountDialog).Children(func() { ui.Text(locales.CommonCancel()) })
				ui.Row().Style(accountDlgDanger).Role(ui.RoleButton).Label(locales.AccountDlgDeleteContinue()).Focusable().
					OnClick(func() {
						if a.accountBusy.Peek() {
							return
						}
						a.accountErr.Set("")
						a.acctCurrentPw.Set("")
						a.acctDeleteEmail.Set("")
						a.acctCurrentPwErr.Set("")
						a.acctDeleteEmailErr.Set("")
						a.accountDeleteStep.Set(1)
					}).Children(func() { ui.Text(locales.AccountDlgDeleteContinue()) })
			})
			return
		}
		ui.Row().Style(dlgFoot, s.Justify(s.End)).Children(func() {
			ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.AccountDlgDeleteBack()).Focusable().
				OnClick(func() {
					if a.accountBusy.Peek() {
						return
					}
					a.acctCurrentPw.Set("")
					a.acctDeleteEmail.Set("")
					a.acctCurrentPwErr.Set("")
					a.acctDeleteEmailErr.Set("")
					a.accountErr.Set("")
					a.accountDeleteStep.Set(0)
				}).Children(func() { ui.Text(locales.AccountDlgDeleteBack()) })
			ui.Row().Style(dlgCancel).Role(ui.RoleButton).Label(locales.CommonCancel()).Focusable().
				OnClick(a.closeAccountDialog).Children(func() { ui.Text(locales.CommonCancel()) })
			a.accountDialogSubmitButton(a.submitAccountDelete, locales.AccountDlgDeleteConfirmButton(), locales.AccountDlgDeleteDeleting(), true)
		})
	})
}
