package launcher

import (
	"vanguard/internal/theme"
	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const repromptHeight = 200

// needsReprompt reports whether accessing sensitive data of c requires master
// password verification right now.
func (l *Launcher) needsReprompt(c vault.Cipher) bool {
	return c.Reprompt != 0 && l.repromptUnlockedID != c.ID
}

// requireReprompt gates action behind master password verification when c has
// Reprompt enabled and has not been verified in the current panel session.
func (l *Launcher) requireReprompt(c vault.Cipher, action func()) {
	if !l.needsReprompt(c) {
		action()
		return
	}
	cp := c
	l.repromptAction = func() {
		l.repromptUnlockedID = cp.ID
		action()
	}
	l.repromptInput.Set("")
	l.repromptErr.Set("")
	l.repromptBusy.Set(false)
	l.repromptItem.Set(&cp)
	if l.size != nil {
		l.size.Want(repromptHeight)
	}
}

// cancelReprompt dismisses the inline Quick Access reprompt screen and returns
// to the previous page.
func (l *Launcher) cancelReprompt() {
	l.repromptItem.Set(nil)
	l.repromptAction = nil
	l.repromptInput.Set("")
	l.repromptErr.Set("")
	l.repromptBusy.Set(false)
	l.Fit()
}

func (l *Launcher) submitReprompt() {
	if l.repromptBusy.Peek() {
		return
	}
	pw := l.repromptInput.Peek()
	if pw == "" {
		l.repromptErr.Set(locales.QaRepromptWrong())
		return
	}
	if l.VerifyPassword == nil {
		l.repromptErr.Set(locales.QaRepromptWrong())
		return
	}
	l.repromptBusy.Set(true)
	l.repromptErr.Set("")
	target := l.repromptItem.Peek()
	l.VerifyPassword(pw, func(ok bool) {
		finish := func() {
			if l.repromptItem.Peek() != target {
				return
			}
			l.repromptBusy.Set(false)
			if !ok {
				l.repromptErr.Set(locales.QaRepromptWrong())
				return
			}
			act := l.repromptAction
			l.repromptItem.Set(nil)
			l.repromptAction = nil
			l.repromptInput.Set("")
			l.repromptErr.Set("")
			if act != nil {
				act()
			}
		}
		if l.viewCtx != nil {
			l.viewCtx.Post(finish)
			return
		}
		finish()
	})
}

func (l *Launcher) repromptPage(c vault.Cipher) {
	ui.Shortcut(0, ui.KeyEscape, l.cancelReprompt)

	ui.Column().Style(detailPageEnter).Children(func() {
		ui.Row().Style(detailBar).Children(func() {
			ui.Row().Style(backBtn).Tooltip(locales.QaBack()).Label(locales.QaBack()).Role(ui.RoleButton).
				OnClick(l.cancelReprompt).Children(func() {
				ui.Icon(chevronLeftIcon).Style(s.Width(15), s.Height(15))
			})
			l.cipherTile(c, 34, 9, 17, 14)
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
				ui.Text(locales.RepromptTitle()).Style(detailTitle)
				ui.Text(locales.QaRepromptHint(cipherDisplayName(c))).Style(detailSub)
			})
		})
		ui.Divider().Style(s.Background(glassDivider))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Padding(16, 20), s.Gap(10), s.Justify(s.Center)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
				ui.TextInput(l.repromptInput).
					Password(true).
					Placeholder(locales.AuthMasterPasswordLabel()).
					OnSubmit(l.submitReprompt).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyEscape && k.Mods == 0 {
							l.cancelReprompt()
							return true
						}
						return false
					}).
					AutoFocus().
					Label(locales.AuthMasterPasswordLabel()).
					Style(
						s.Grow(1), s.Height(36), s.FontSize(14), s.Padding(6, 12), s.Radius(8),
						s.Background(glassBtnBg), s.BorderWidth(1), s.BorderColor(glassBtnBorder),
						s.TextColor(theme.TextPrimary),
					)
				ui.Row().Style(
					s.Height(36), s.Padding(0, 16), s.Radius(8), s.Align(s.Center), s.Justify(s.Center),
					s.Background(theme.Accent), s.TextColor(theme.AccentText),
					s.FontSize(13), s.FontWeight(s.Semibold), s.NoShrink(true),
				).Role(ui.RoleButton).Label(locales.RepromptVerifyButton()).Focusable().
					OnClick(l.submitReprompt).Children(func() {
					ui.Text(func() string {
						if l.repromptBusy.Get() {
							return locales.RepromptVerifying()
						}
						return locales.RepromptVerifyButton()
					})
				})
			})
			ui.Show(func() bool { return l.repromptErr.Get() != "" }, func() {
				ui.Text(l.repromptErr).Style(s.FontSize(12), s.TextColor(theme.Danger))
			})
		})
	})
}
