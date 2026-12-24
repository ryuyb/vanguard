package app

import (
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// authApprovalBadge renders a compact pill in the top bar whenever one or more
// unlocked accounts have pending Login-with-Device requests awaiting action.
func (a *app) authApprovalBadge() {
	ui.Show(func() bool { return a.authApprovalTotal.Get() > 0 }, func() {
		ui.Row().Style(
			s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(5), s.NoShrink(true),
			s.Padding(3, 9), s.Radius(99),
			s.Background(cAccentSoft), s.BorderWidth(1), s.BorderColor(cAccent.Alpha(0.32)),
			s.Hover(s.Background(cAccent.Alpha(0.18))),
			uiColorFast,
		).Role(ui.RoleButton).Label(func() string {
			return locales.AuthApprovalBadge(a.authApprovalTotal.Get())
		}).Focusable().OnClick(func() {
			a.openNextAuthApproval("")
		}).Children(func() {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(cAccent))
			ui.Text(func() string {
				return locales.AuthApprovalBadge(a.authApprovalTotal.Get())
			}).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cAccent), s.SingleLine(true))
		})
	})
}

// authApprovalDialog displays a pending Login-with-Device request with the
// target account, server, source device, and 5-word matching code, requiring
// explicit local re-verification before approval.
func (a *app) authApprovalDialog() {
	ui.DialogFor(a.authApprovalActive, func(item *authApprovalItem, panel ui.Element) {
		panel.Label(locales.AuthApprovalTitle()).Style(dialogAnim, dlgBody, s.Width(452))

		ui.Row().Style(dlgHead).Children(func() {
			ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
				ui.Icon(shieldSVG).Style(s.Width(18), s.Height(18), s.TextColor(cAccent))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(locales.AuthApprovalTitle()).Style(dlgTitle)
					ui.Show(func() bool { return a.authApprovalTotal.Get() > 1 }, func() {
						ui.Text(func() string {
							return locales.AuthApprovalQueue(a.authApprovalIndex.Get(), a.authApprovalTotal.Get())
						}).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cAccent),
							s.Padding(2, 7), s.Radius(99), s.Background(cAccentSoft))
					})
				})
				ui.Text(locales.AuthApprovalSubtitle()).Style(dlgSub, s.Wrap(true))
			})
			ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
				OnClick(a.closeAuthApprovalDialog).Children(func() {
				ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
			})
		})

		ui.Column().Style(dlgSection).Children(func() {
			// Matching code card.
			ui.Column().Style(deviceLoginPhraseBox).Children(func() {
				ui.Text(locales.DeviceLoginPhraseLabel()).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cAccent))
				ui.Text(item.Request.FingerprintPhrase).Style(deviceLoginPhraseText)
			})

			// Target account, server, source device, and request time.
			ui.Column().Style(deviceLoginCard).Children(func() {
				ui.Row().Style(deviceLoginMetaRow).Children(func() {
					ui.Text(locales.DeviceLoginAccountLabel()).Style(deviceLoginMetaKey)
					ui.Text(item.AccountEmail).Style(deviceLoginMetaVal)
				})
				ui.Row().Style(deviceLoginMetaRow).Children(func() {
					ui.Text(locales.DeviceLoginServerLabel()).Style(deviceLoginMetaKey)
					ui.Text(item.ServerHost).Style(deviceLoginMetaVal)
				})
				ui.Row().Style(deviceLoginMetaRow).Children(func() {
					ui.Text(locales.AuthApprovalSourceLabel()).Style(deviceLoginMetaKey)
					ui.Text(formatAuthRequestSource(item.Request)).Style(deviceLoginMetaVal)
				})
				if !item.Request.CreationDate.IsZero() {
					ui.Row().Style(deviceLoginMetaRow).Children(func() {
						ui.Text(locales.AuthApprovalRequestedAtLabel()).Style(deviceLoginMetaKey)
						ui.Text(clock(item.Request.CreationDate.Local())).Style(deviceLoginMetaVal)
					})
				}
			})

			// Local re-verification before approval.
			ui.Field(locales.AuthApprovalReverifyLabel(), func() {
				ui.Box().Style(s.Width(s.Fill)).Children(func() {
					ui.TextInput(a.authApprovalPassword).
						Password(func() bool { return !a.authApprovalShowPw.Get() }).
						Placeholder(locales.AuthMasterPasswordLabel()).
						OnSubmit(a.approveActiveAuthRequestWithPassword).
						OnChange(func() { a.authApprovalErr.Set("") }).
						AutoFocus().
						Label(locales.AuthMasterPasswordLabel()).
						Style(dlgInput, s.PaddingRight(36))
					ui.Box().Style(dlgEye).Role(ui.RoleButton).
						Tooltip(func() string { return eyeLabel(a.authApprovalShowPw) }).
						Label(func() string { return eyeLabel(a.authApprovalShowPw) }).
						Focusable().
						OnClick(func() { a.authApprovalShowPw.Set(!a.authApprovalShowPw.Peek()) }).
						Children(func() {
							ui.Icon(func() *ui.SVG {
								if a.authApprovalShowPw.Get() {
									return eyeOffSVG
								}
								return eyeSVG
							}).Style(s.Width(14), s.Height(14))
						})
				})
			})
			ui.Text(locales.AuthApprovalReverifyHint()).Style(dlgHint, s.Wrap(true))

			if item.CanTouchID {
				ui.Row().Style(authTouchIDBtn).
					Role(ui.RoleButton).
					Label(locales.AuthApprovalTouchIDButton()).
					Focusable().
					OnClick(a.approveActiveAuthRequestWithTouchID).
					Children(func() {
						ui.Icon(touchIDSVG).Style(s.Width(16), s.Height(16), s.TextColor(cAccent), s.NoShrink(true))
						ui.Text(locales.AuthApprovalTouchIDButton())
					})
			}

			ui.Show(func() bool { return a.authApprovalErr.Get() != "" }, func() {
				ui.Text(a.authApprovalErr).Style(dlgError, s.Wrap(true))
			})
		})

		ui.Row().Style(dlgFoot).Children(func() {
			ui.Row().Style(accountDlgDanger).Role(ui.RoleButton).
				Label(func() string {
					if a.authApprovalDenying.Get() {
						return locales.AuthApprovalDenying()
					}
					return locales.AuthApprovalDenyButton()
				}).Focusable().
				OnClick(func() {
					if !a.authApprovalBusy.Peek() {
						a.denyActiveAuthRequest()
					}
				}).Children(func() {
				ui.Text(func() string {
					if a.authApprovalDenying.Get() {
						return locales.AuthApprovalDenying()
					}
					return locales.AuthApprovalDenyButton()
				})
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(a.closeAuthApprovalDialog)
				ui.PrimaryButton(func() string {
					if a.authApprovalBusy.Get() && !a.authApprovalDenying.Get() {
						return locales.AuthApprovalApproving()
					}
					return locales.AuthApprovalApproveButton()
				}).Style(dlgSave).OnClick(func() {
					if !a.authApprovalBusy.Peek() {
						a.approveActiveAuthRequestWithPassword()
					}
				})
			})
		})
	})
}
