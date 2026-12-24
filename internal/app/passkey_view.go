package app

import (
	"strings"

	"vanguard/internal/passkey"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// passkeyEditor is the create/rename passkey dialog. For a new passkey the
// form takes the relying party, origin, account and site labels; for an
// existing one it edits only the labels, since the relying party and key are
// bound to the credential.
func (a *app) passkeyEditor(panel ui.Element, req *passkeyDialogRequest) {
	c, _ := a.passkeyInVault(req.CipherID)
	isNew := req.CredentialID == ""
	found := isNew
	var cur passkeyValue
	if isNew {
		rpID, origin := passkeyDefaultSite(c)
		cur.RpID, cur.Origin = rpID, origin
		if c.Login != nil {
			cur.UserName = c.Login.Username
		}
		cur.RpName = c.Name
		cur.DisplayName = c.Name
	} else {
		if p, _, ok := passkey.Find(c, req.CredentialID); ok {
			found = true
			cur = passkeyValue{
				RpID: p.RpID, RpName: p.RpName, UserName: p.UserName, DisplayName: p.UserDisplayName,
			}
		}
	}

	rpID := ui.NewSignal(cur.RpID)
	origin := ui.NewSignal(cur.Origin)
	userName := ui.NewSignal(cur.UserName)
	displayName := ui.NewSignal(cur.DisplayName)
	rpName := ui.NewSignal(cur.RpName)
	errMsg := ui.NewSignal("")

	prepared := c.ID != "" && found

	closeDlg := func() { a.passkeyDialog.Set(nil) }
	save := func() {
		errMsg.Set("")
		if isNew {
			if err := a.addPasskey(req.CipherID, rpID.Peek(), origin.Peek(), userName.Peek(), displayName.Peek(), rpName.Peek()); err != nil {
				errMsg.Set(passkeyErrorMessage(err, rpID.Peek()))
				return
			}
		} else {
			if err := a.renamePasskey(req.CipherID, req.CredentialID, userName.Peek(), displayName.Peek(), rpName.Peek()); err != nil {
				errMsg.Set(passkeyErrorMessage(err, rpID.Peek()))
				return
			}
		}
		closeDlg()
	}

	title := locales.PasskeyEditTitle()
	subtitle := locales.PasskeyEditSubtitle()
	if isNew {
		title = locales.PasskeyAddTitle()
		subtitle = locales.PasskeyAddSubtitle()
	}

	panel.Style(dlgBody, s.Width(500))
	ui.Row().Style(dlgHead).Children(func() {
		ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
			ui.Icon(passkeySVG).Style(s.Width(17), s.Height(17), s.TextColor(cAccent))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(dlgTitle)
			ui.Text(subtitle).Style(dlgSub, s.Wrap(true))
		})
		ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
			OnClick(closeDlg).Children(func() {
			ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
		})
	})

	ui.Column().Style(dlgSection).Children(func() {
		if isNew {
			a.textField(locales.PasskeyFieldRPID(), rpID, locales.PasskeyFieldRPIDPlaceholder(), true)
			a.textField(locales.PasskeyFieldOrigin(), origin, locales.PasskeyFieldOriginPlaceholder(), false)
		} else {
			ui.Field(locales.PasskeyFieldRPID(), func() {
				ui.Box().Style(
					dlgInput, s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(7),
				).Children(func() {
					ui.Icon(passkeySVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextMuted), s.NoShrink(true))
					ui.Text(strings.TrimSpace(cur.RpID)).Style(s.FontSize(13), s.TextColor(cTextPrimary), s.SingleLine(true))
				})
			})
		}
		a.textField(locales.PasskeyFieldUserName(), userName, locales.FieldUsername(), false)
		a.textField(locales.PasskeyFieldDisplayName(), displayName, c.Name, false)
		a.textField(locales.PasskeyFieldSite(), rpName, c.Name, false)
		ui.Show(func() bool { return !prepared }, func() {
			ui.Text(locales.PasskeyErrNotFound()).Style(dlgError, s.Wrap(true))
		})
		ui.Show(func() bool { return errMsg.Get() != "" }, func() {
			ui.Text(errMsg).Style(dlgError, s.Wrap(true))
		})
	})

	ui.Row().Style(dlgFoot).Children(func() {
		ui.Box()
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
			ui.Show(func() bool { return prepared }, func() {
				ui.PrimaryButton(locales.CommonSave()).Style(dlgSave).OnClick(save)
			})
		})
	})
}

// passkeyValue is the dialog's starting values.
type passkeyValue struct {
	RpID, Origin, RpName, UserName, DisplayName string
}
