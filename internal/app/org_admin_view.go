package app

import (
	"fmt"
	"strings"

	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	orgAdminSide = s.Of(
		s.Width(216), s.Height(s.Fill), s.NoShrink(true),
		s.Background(cRailBg), s.BorderWidth(0, 1, 0, 0), s.BorderColor(cDivider),
	)
	orgAdminSideHead = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10),
		s.Padding(16, 14, 12, 14),
	)
	orgAdminNavList  = s.Of(s.Grow(1), s.Basis(0), s.Padding(4, 10), s.Gap(2))
	orgAdminNavBadge = s.Of(
		s.Padding(1, 6), s.Radius(99), s.Background(cHoverBg),
		s.FontSize(10.5), s.TextColor(cTextSecondary),
	)
	orgAdminBackBtn = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
		s.Height(32), s.Padding(0, 10), s.Radius(8), s.Width(s.Fill),
		s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cTextSecondary),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	orgAdminMain = s.Of(s.Grow(1), s.Basis(0), s.Height(s.Fill), s.Background(cDetailBg))
	orgAdminHead = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween),
		s.Height(62), s.NoShrink(true), s.Padding(0, 28),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(cDivider),
	)
	orgAdminPageTitle = s.Of(s.FontSize(17), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
	orgAdminPageSub   = s.Of(s.FontSize(12), s.TextColor(cTextMuted), s.SingleLine(true))
	orgAdminBody      = s.Of(s.Width(s.Fill), s.MaxWidth(940), s.AlignSelf(s.Center), s.Padding(22, 28, 36, 28), s.Gap(16))
	orgAdminCard      = s.Of(
		s.Width(s.Fill), s.Radius(12), s.Overflow(s.Clip),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	orgAdminCardPad  = s.Of(s.Width(s.Fill), s.Padding(16, 16, 16, 16), s.Gap(10))
	orgAdminCardHead = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12),
		s.Padding(12, 16), s.Width(s.Fill), s.BorderWidth(0, 0, 1, 0), s.BorderColor(cDivider),
	)
	orgAdminCardTitle    = s.Of(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
	orgAdminSectionLabel = s.Of(
		s.FontSize(10.5), s.FontWeight(s.Semibold), s.LetterSpacing(0.6),
		s.TextColor(cTextMuted), s.Padding(0, 2),
	)
	orgAdminRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12),
		s.Padding(11, 16), s.Width(s.Fill),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider),
		s.Hover(s.Background(cHoverBg.Alpha(0.45))),
		uiColorFast,
	)
	orgAdminRowFirst = s.Of(orgAdminRow, s.BorderWidth(0))
	orgAdminText     = s.Of(s.FontSize(12.5), s.TextColor(cTextSecondary), s.LineHeight(1.45), s.Wrap(true))
	orgAdminMuted    = s.Of(s.FontSize(12), s.TextColor(cTextMuted), s.LineHeight(1.45), s.Wrap(true))
	orgAdminError    = s.Of(s.FontSize(11.5), s.TextColor(cDanger), s.LineHeight(1.4), s.Wrap(true))
	orgAdminField    = s.Of(s.Width(s.Fill), s.Gap(5))
	orgAdminFieldLbl = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextSecondary))
	orgAdminSearch   = s.Of(dlgInput, s.Height(34))
	orgAdminToolbar  = s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill))
	orgAdminChip     = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center),
		s.Height(30), s.Padding(0, 11), s.Radius(8), s.NoShrink(true),
		s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextSecondary),
		s.Background(cInputBg), s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	orgAdminChipOn = s.Of(
		orgAdminChip, s.Background(cAccentSoft), s.TextColor(cAccent),
		s.Hover(s.Background(cAccentSoft), s.TextColor(cAccent)),
	)
	orgAdminSelect = s.Of(
		s.Width(140), s.Height(34), s.Radius(8), s.FontSize(12.5), s.NoShrink(true),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cInputBorder),
	)
	orgAdminStatCard = s.Of(
		s.Grow(1), s.Basis(0), s.Padding(14, 14, 14, 14), s.Gap(4), s.Radius(12),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Hover(s.BorderColor(cInputBorderFocus.Alpha(0.45))),
		uiColorFast,
	)
	orgAdminStatValue = s.Of(s.FontSize(23), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
	orgAdminStatLabel = s.Of(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(cTextMuted))
	orgAdminPill      = s.Of(
		s.Padding(2, 8), s.Radius(99), s.NoShrink(true),
		s.FontSize(10.5), s.FontWeight(s.Medium),
	)
	orgAdminAvatar    = s.Of(s.Width(32), s.Height(32), s.NoShrink(true))
	orgAdminActionBtn = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.Center), s.Gap(5),
		s.Height(30), s.Padding(0, 10), s.Radius(8), s.NoShrink(true),
		s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(cTextPrimary),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
		s.Hover(s.Background(cHoverBg)),
		uiColorFast,
	)
	orgAdminDangerPrimary = s.Of(
		dlgSave, s.Background(cDanger), s.TextColor(cAccentText),
		s.Hover(s.Background(cDanger.Alpha(0.88))),
	)
	orgAdminDangerBtn = s.Of(
		orgAdminActionBtn, s.TextColor(cDanger), s.BorderColor(cDanger.Alpha(0.3)),
		s.Hover(s.Background(cDanger.Alpha(0.08))),
	)
	orgAdminEmpty = s.Of(
		s.Width(s.Fill), s.Padding(30, 20, 30, 20), s.Gap(8),
		s.Align(s.Center), s.Justify(s.Center),
	)
	orgAdminEmptyTile = s.Of(
		s.Width(46), s.Height(46), s.Radius(13), s.Align(s.Center), s.Justify(s.Center),
		s.Background(cDetailBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	orgAdminEmptyTitle = s.Of(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
	orgAdminAccessRow  = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8),
		s.Padding(6, 10), s.Radius(8), s.Width(s.Fill),
		s.Hover(s.Background(cHoverBg.Alpha(0.45))),
		uiColorFast,
	)
	orgAdminAccessList = s.Of(
		s.Width(s.Fill), s.MaxHeight(190), s.Padding(5), s.Gap(2),
		s.Radius(9), s.Background(cDetailBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	orgAdminRoleCard = s.Of(
		s.Grow(1), s.Basis(0), s.Padding(14, 14, 14, 14), s.Gap(6), s.Radius(12),
		s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cCardBorder),
	)
	orgAdminMatrixRow = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center),
		s.Width(s.Fill), s.Padding(10, 14), s.BorderWidth(1, 0, 0, 0), s.BorderColor(cDivider),
	)
	orgAdminWarnCard = s.Of(
		s.Width(s.Fill), s.Direction(s.Horizontal), s.Align(s.Start), s.Gap(10),
		s.Padding(12, 14), s.Radius(11),
		s.Background(cWarning.Alpha(0.10)), s.BorderWidth(1), s.BorderColor(cWarning.Alpha(0.25)),
	)
	orgAdminDangerCard = s.Of(
		s.Width(s.Fill), s.Padding(14, 16), s.Gap(10), s.Radius(11),
		s.Background(cDanger.Alpha(0.06)), s.BorderWidth(1), s.BorderColor(cDanger.Alpha(0.25)),
	)
	orgAdminTab = s.Of(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(9),
		s.Padding(8, 10), s.Radius(8), s.Width(s.Fill),
		s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(cTextSecondary),
		s.Hover(s.Background(cHoverBg), s.TextColor(cTextPrimary)),
		uiColorFast,
	)
	orgAdminTabOn = s.Of(
		orgAdminTab, s.Background(cRailActiveBg), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary),
		s.Hover(s.Background(cRailActiveBg), s.TextColor(cTextPrimary)),
	)
	orgAdminHint = s.Of(s.FontSize(11.5), s.TextColor(cTextMuted), s.LineHeight(1.45), s.Wrap(true))
)

func orgRoleLabel(role int) string {
	switch role {
	case vault.OrgRoleOwner:
		return locales.OrgAdminRoleOwner()
	case vault.OrgRoleAdmin:
		return locales.OrgAdminRoleAdmin()
	case vault.OrgRoleManager:
		return locales.OrgAdminRoleManager()
	case vault.OrgRoleCustom:
		return locales.OrgAdminRoleCustom()
	default:
		return locales.OrgAdminRoleUser()
	}
}

func orgRoleDesc(role int) string {
	switch role {
	case vault.OrgRoleOwner:
		return locales.OrgAdminRoleOwnerDesc()
	case vault.OrgRoleAdmin:
		return locales.OrgAdminRoleAdminDesc()
	case vault.OrgRoleManager:
		return locales.OrgAdminRoleManagerDesc()
	case vault.OrgRoleCustom:
		return locales.OrgAdminRoleCustomDesc()
	default:
		return locales.OrgAdminRoleUserDesc()
	}
}

func orgRoleColors(role int) (s.Color, s.Color) {
	switch role {
	case vault.OrgRoleOwner:
		return cOrgSoft, cOrg
	case vault.OrgRoleAdmin:
		return cAccentSoft, cAccent
	case vault.OrgRoleManager:
		return cTealSoft, cTeal
	case vault.OrgRoleCustom:
		return cWarningSoft, cWarning
	default:
		return cHoverBg, cTextSecondary
	}
}

func orgStatusKey(status int) string {
	switch status {
	case vault.OrgStatusConfirmed:
		return "confirmed"
	case vault.OrgStatusAccepted:
		return "accepted"
	case vault.OrgStatusInvited:
		return "invited"
	case vault.OrgStatusRevoked:
		return "revoked"
	}
	return ""
}

func orgStatusLabel(status int) string {
	switch status {
	case vault.OrgStatusConfirmed:
		return locales.OrgAdminStatusConfirmed()
	case vault.OrgStatusAccepted:
		return locales.OrgAdminStatusAccepted()
	case vault.OrgStatusInvited:
		return locales.OrgAdminStatusInvited()
	case vault.OrgStatusRevoked:
		return locales.OrgAdminStatusRevoked()
	}
	return ""
}

func orgStatusColors(status int) (s.Color, s.Color) {
	switch status {
	case vault.OrgStatusConfirmed:
		return cSuccessSoft, cSuccess
	case vault.OrgStatusAccepted:
		return cWarningSoft, cWarning
	case vault.OrgStatusInvited:
		return cAccentSoft, cAccent
	default:
		return cHoverBg, cTextMuted
	}
}

func orgAccessPermKey(a vault.CollectionAccess) string {
	switch {
	case a.Manage:
		return "manage"
	case !a.ReadOnly:
		return "edit"
	default:
		return "view"
	}
}

func orgPermLabel(key string) string {
	switch key {
	case "manage":
		return locales.OrgAdminPermManage()
	case "edit":
		return locales.OrgAdminPermEdit()
	default:
		return locales.OrgAdminPermView()
	}
}

func orgPill(label string, bg, fg s.Color) ui.Element {
	return ui.Row().Style(orgAdminPill, s.Background(bg)).Children(func() {
		ui.Text(label).Style(s.TextColor(fg))
	})
}

func orgMemberName(m vault.OrgMember) string {
	if strings.TrimSpace(m.Name) != "" {
		return m.Name
	}
	if strings.TrimSpace(m.Email) != "" {
		return displayName(m.Email)
	}
	return m.ID
}

func (a *app) orgMemberIsSelf(m vault.OrgMember) bool {
	if m.ID == "local-me" {
		return true
	}
	if sess := a.orgAdminSession(); sess != nil {
		if m.UserID != "" && m.UserID == sess.UserID {
			return true
		}
		if sess.Email != "" && strings.EqualFold(m.Email, sess.Email) {
			return true
		}
		return false
	}
	return a.user.Email != "" && strings.EqualFold(m.Email, a.user.Email)
}

func orgMemberByID(d *orgAdminData, id string) (vault.OrgMember, bool) {
	if d == nil {
		return vault.OrgMember{}, false
	}
	for _, m := range d.Members {
		if m.ID == id {
			return m, true
		}
	}
	return vault.OrgMember{}, false
}

func orgGroupByID(d *orgAdminData, id string) (vault.OrgGroup, bool) {
	if d == nil {
		return vault.OrgGroup{}, false
	}
	for _, g := range d.Groups {
		if g.ID == id {
			return g, true
		}
	}
	return vault.OrgGroup{}, false
}

func orgCollectionDetailsByID(d *orgAdminData, colID string) (vault.CollectionDetails, bool) {
	if d != nil {
		for _, det := range d.Collections {
			if det.CollectionID == colID {
				return det, det.Loaded
			}
		}
	}
	return vault.CollectionDetails{CollectionID: colID}, false
}

func (a *app) openOrgInvite() {
	a.orgAdminInviteReq.Set(&orgInviteRequest{OrgID: a.orgAdminOrgID.Peek()})
}

func (a *app) openOrgAccessDialog(colID string) {
	a.orgAdminAccessReq.Set(&orgCollectionAccessRequest{OrgID: a.orgAdminOrgID.Peek(), CollectionID: colID})
}

/* ---------- screen chrome ---------- */

func (a *app) orgAdminScreen() {
	ui.Row().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.Height(s.Fill), s.Background(cDetailBg)).Children(func() {
		ui.DynamicOn(a.orgAdminChromeStamp, func(_ string) { a.orgAdminSidebar() })
		ui.Column().Style(orgAdminMain).Children(func() {
			ui.DynamicOn(a.orgAdminChromeStamp, func(_ string) { a.orgAdminHeader() })
			ui.Show(func() bool { return a.orgAdminForbidden.Get() }, func() {
				a.orgAdminForbiddenPage()
			})
			ui.Show(func() bool { return !a.orgAdminForbidden.Get() && a.orgAdminLoading.Get() }, func() {
				a.orgAdminLoadingPage()
			})
			ui.Show(func() bool {
				return !a.orgAdminForbidden.Get() && !a.orgAdminLoading.Get() && a.orgAdminErr.Get() != ""
			}, func() {
				a.orgAdminErrorPage()
			})
			ui.Show(func() bool {
				return !a.orgAdminForbidden.Get() && !a.orgAdminLoading.Get() && a.orgAdminErr.Get() == "" && a.orgAdminData.Get() != nil
			}, func() {
				a.orgAdminBodyPage()
			})
		})
	})
}

func (a *app) orgAdminSidebar() {
	orgID := a.orgAdminOrgID.Peek()
	orgName := a.orgAdminVaultPeek().OrganizationName(orgID)
	ui.Column().Style(orgAdminSide).Children(func() {
		ui.Row().Style(orgAdminSideHead).Children(func() {
			ui.Box().Style(dlgBadge, s.Width(32), s.Height(32), s.Background(cOrgSoft)).Children(func() {
				ui.Icon(orgSVG).Style(s.Width(16), s.Height(16), s.TextColor(cOrg))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
				ui.Text(orgName).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
				ui.Text(locales.OrgAdminTitle()).Style(s.FontSize(10.5), s.TextColor(cTextMuted), s.SingleLine(true))
			})
		})
		ui.Column().Style(orgAdminNavList).Children(func() {
			a.orgAdminTabEntry(orgAdminOverview, locales.OrgAdminNavOverview(), orgSVG, 0)
			a.orgAdminTabEntry(orgAdminMembers, locales.OrgAdminNavMembers(), prefsUserSVG, 0)
			a.orgAdminTabEntry(orgAdminGroups, locales.OrgAdminNavGroups(), prefsUserSVG, 0)
			a.orgAdminTabEntry(orgAdminRoles, locales.OrgAdminNavRoles(), shieldSVG, 0)
			a.orgAdminTabEntry(orgAdminCollections, locales.OrgAdminNavCollections(), collectionSVG, 0)
			a.orgAdminTabEntry(orgAdminSettings, locales.OrgAdminNavSettings(), settingsSVG, 0)
		})
		ui.Box().Style(s.Padding(10, 10, 14, 10)).Children(func() {
			ui.Row().Style(orgAdminBackBtn).Role(ui.RoleButton).Label(locales.OrgAdminBackToVault()).Focusable().
				OnClick(a.closeOrgAdmin).Children(func() {
				ui.Icon(signOutSVG).Style(s.Width(14), s.Height(14), s.TextColor(cTextMuted), s.NoShrink(true))
				ui.Text(locales.OrgAdminBackToVault()).Style(s.Grow(1), s.Basis(0), s.SingleLine(true))
			})
		})
	})
}

func (a *app) orgAdminTabEntry(page orgAdminPage, label string, icon *ui.SVG, badge int) {
	p := page
	ui.Row().Style(s.Dynamic(func() s.Attr {
		if a.orgAdminPage.Get() == p {
			return orgAdminTabOn
		}
		return orgAdminTab
	})).Role(ui.RoleButton).Label(label).Focusable().OnClick(func() {
		a.orgAdminPage.Set(p)
	}).Children(func() {
		ui.Icon(icon).Style(s.Dynamic(func() s.Attr {
			if a.orgAdminPage.Get() == p {
				return s.Of(s.Width(14), s.Height(14), s.TextColor(cAccent), s.NoShrink(true))
			}
			return s.Of(s.Width(14), s.Height(14), s.TextColor(cTextMuted), s.NoShrink(true))
		}))
		ui.Text(label).Style(s.Grow(1), s.Basis(0), s.SingleLine(true))
		if badge > 0 {
			ui.Text(fmt.Sprint(badge)).Style(orgAdminNavBadge)
		}
	})
}

func (a *app) orgAdminHeader() {
	page := a.orgAdminPage.Peek()
	title := locales.OrgAdminNavOverview()
	switch page {
	case orgAdminMembers:
		title = locales.OrgAdminNavMembers()
	case orgAdminGroups:
		title = locales.OrgAdminNavGroups()
	case orgAdminRoles:
		title = locales.OrgAdminNavRoles()
	case orgAdminCollections:
		title = locales.OrgAdminNavCollections()
	case orgAdminSettings:
		title = locales.OrgAdminNavSettings()
	}
	sub := ""
	if orgID := a.orgAdminOrgID.Peek(); orgID != "" {
		if org, ok := a.orgAdminVaultPeek().OrganizationByID(orgID); ok {
			sub = locales.OrgAdminSubtitle(org.Name, orgRoleLabel(org.Type))
		}
	}
	ui.Row().Style(orgAdminHead).Children(func() {
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(orgAdminPageTitle)
			ui.Show(func() bool { return sub != "" }, func() {
				ui.Text(sub).Style(orgAdminPageSub)
			})
		})
		ui.Row().Style(orgAdminActionBtn).Role(ui.RoleButton).Label(locales.SyncNow()).Tooltip(locales.SyncNow()).Focusable().
			OnClick(func() { a.loadOrgAdmin(a.orgAdminOrgID.Peek()) }).Children(func() {
			ui.Icon(syncSVG).Style(s.Width(13), s.Height(13), s.TextColor(cTextSecondary))
			ui.Text(locales.OrgAdminRetry())
		})
	})
}

func (a *app) orgAdminForbiddenPage() {
	ui.Box().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(32)).Children(func() {
		ui.Column().Style(s.Align(s.Center), s.Gap(12), s.MaxWidth(400)).Children(func() {
			ui.Box().Style(orgAdminEmptyTile).Children(func() {
				ui.Icon(lockSVG).Style(s.Width(22), s.Height(22), s.TextColor(cTextMuted))
			})
			ui.Text(locales.OrgAdminForbiddenTitle()).Style(orgAdminEmptyTitle)
			ui.Text(locales.OrgAdminForbiddenBody()).Style(orgAdminMuted)
			ui.Row().Style(orgAdminActionBtn).Role(ui.RoleButton).Label(locales.OrgAdminBackToVault()).Focusable().
				OnClick(a.closeOrgAdmin).Children(func() {
				ui.Text(locales.OrgAdminBackToVault())
			})
		})
	})
}

func (a *app) orgAdminLoadingPage() {
	ui.Box().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(32)).Children(func() {
		ui.Column().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Icon(syncSVG).Style(s.Width(22), s.Height(22), s.TextColor(cTextMuted))
			ui.Text(locales.OrgAdminLoading()).Style(orgAdminPageSub)
		})
	})
}

func (a *app) orgAdminErrorPage() {
	ui.Box().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Padding(32)).Children(func() {
		ui.Column().Style(s.Align(s.Center), s.Gap(12), s.MaxWidth(440)).Children(func() {
			ui.Box().Style(orgAdminEmptyTile).Children(func() {
				ui.Icon(warnSVG).Style(s.Width(22), s.Height(22), s.TextColor(cDanger))
			})
			ui.Text(locales.OrgAdminLoadErrorTitle()).Style(orgAdminEmptyTitle)
			ui.Text(a.orgAdminErr.Peek()).Style(orgAdminMuted)
			ui.Row().Style(dlgSave).Role(ui.RoleButton).Label(locales.OrgAdminRetry()).Focusable().
				OnClick(func() { a.loadOrgAdmin(a.orgAdminOrgID.Peek()) }).Children(func() {
				ui.Text(locales.OrgAdminRetry())
			})
		})
	})
}

func (a *app) orgAdminBodyPage() {
	ui.DynamicOn(a.orgAdminStamp, func(_ string) {
		ui.ScrollView().Style(s.Grow(1), s.Basis(0), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(orgAdminBody).Children(func() {
				switch a.orgAdminPage.Peek() {
				case orgAdminMembers:
					a.orgAdminMembersPage()
				case orgAdminGroups:
					a.orgAdminGroupsPage()
				case orgAdminRoles:
					a.orgAdminRolesPage()
				case orgAdminCollections:
					a.orgAdminCollectionsPage()
				case orgAdminSettings:
					a.orgAdminSettingsPage()
				default:
					a.orgAdminOverviewPage()
				}
			})
		})
	})
}

/* ---------- overview ---------- */

func (a *app) orgAdminOverviewPage() {
	orgID := a.orgAdminOrgID.Peek()
	d := a.orgAdminData.Peek()
	if d == nil {
		return
	}
	confirmed, accepted, invited, revoked := 0, 0, 0, 0
	for _, m := range d.Members {
		switch m.Status {
		case vault.OrgStatusConfirmed:
			confirmed++
		case vault.OrgStatusAccepted:
			accepted++
		case vault.OrgStatusInvited:
			invited++
		case vault.OrgStatusRevoked:
			revoked++
		}
	}
	colCount := len(a.orgAdminVaultPeek().CollectionsForOrg(orgID))

	ui.Text(locales.OrgAdminOverviewSubtitle()).Style(orgAdminMuted)
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(12), s.Width(s.Fill)).Children(func() {
		orgStatCard(func() { a.orgAdminPage.Set(orgAdminMembers) }, fmt.Sprint(confirmed), locales.OrgAdminStatMembers(), locales.OrgAdminMembersSubtitle())
		orgStatCard(func() {
			a.orgAdminMemberStatus.Set("accepted")
			a.orgAdminPage.Set(orgAdminMembers)
		}, fmt.Sprint(accepted), locales.OrgAdminStatusAccepted(), locales.OrgAdminPendingAccepted(accepted))
		orgStatCard(func() { a.orgAdminPage.Set(orgAdminGroups) }, fmt.Sprint(len(d.Groups)), locales.OrgAdminStatGroups(), locales.OrgAdminGroupsSubtitle())
		orgStatCard(func() { a.orgAdminPage.Set(orgAdminCollections) }, fmt.Sprint(colCount), locales.OrgAdminStatCollections(), locales.OrgAdminCollectionsSubtitle())
	})

	// Pending work list.
	ui.Column().Style(orgAdminCard).Children(func() {
		ui.Row().Style(orgAdminCardHead).Children(func() {
			ui.Text(locales.OrgAdminNavMembers()).Style(orgAdminCardTitle)
		})
		ui.Show(func() bool { return accepted == 0 && invited == 0 }, func() {
			ui.Box().Style(orgAdminEmpty).Children(func() {
				ui.Box().Style(orgAdminEmptyTile).Children(func() {
					ui.Icon(shieldSVG).Style(s.Width(20), s.Height(20), s.TextColor(cSuccess))
				})
				ui.Text(locales.OrgAdminAllCaughtUp()).Style(orgAdminEmptyTitle)
				ui.Text(locales.OrgAdminAllCaughtUpBody()).Style(orgAdminMuted)
			})
		})
		ui.Show(func() bool { return accepted > 0 }, func() {
			ui.Row().Style(orgAdminRowFirst).Role(ui.RoleButton).Label(locales.OrgAdminPendingAccepted(accepted)).Focusable().
				OnClick(func() {
					a.orgAdminMemberStatus.Set("accepted")
					a.orgAdminPage.Set(orgAdminMembers)
				}).Children(func() {
				ui.Box().Style(orgAdminPill, s.Background(cWarningSoft)).Children(func() {
					ui.Text(fmt.Sprint(accepted)).Style(s.TextColor(cWarning))
				})
				ui.Text(locales.OrgAdminPendingAccepted(accepted)).Style(s.Grow(1), s.Basis(0), s.FontSize(12.5), s.TextColor(cTextPrimary))
				ui.Icon(chevronSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted), s.Rotate(-90))
			})
		})
		ui.Show(func() bool { return invited > 0 }, func() {
			ui.Row().Style(orgAdminRow).Role(ui.RoleButton).Label(locales.OrgAdminPendingInvited(invited)).Focusable().
				OnClick(func() {
					a.orgAdminMemberStatus.Set("invited")
					a.orgAdminPage.Set(orgAdminMembers)
				}).Children(func() {
				ui.Box().Style(orgAdminPill, s.Background(cAccentSoft)).Children(func() {
					ui.Text(fmt.Sprint(invited)).Style(s.TextColor(cAccent))
				})
				ui.Text(locales.OrgAdminPendingInvited(invited)).Style(s.Grow(1), s.Basis(0), s.FontSize(12.5), s.TextColor(cTextPrimary))
				ui.Icon(chevronSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted), s.Rotate(-90))
			})
		})
		ui.Show(func() bool { return revoked > 0 }, func() {
			ui.Row().Style(orgAdminRow).Role(ui.RoleButton).Label(locales.OrgAdminStatusRevoked()).Focusable().
				OnClick(func() {
					a.orgAdminMemberStatus.Set("revoked")
					a.orgAdminPage.Set(orgAdminMembers)
				}).Children(func() {
				ui.Box().Style(orgAdminPill, s.Background(cHoverBg)).Children(func() {
					ui.Text(fmt.Sprint(revoked)).Style(s.TextColor(cTextMuted))
				})
				ui.Text(locales.OrgAdminStatusRevoked()).Style(s.Grow(1), s.Basis(0), s.FontSize(12.5), s.TextColor(cTextPrimary))
				ui.Icon(chevronSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted), s.Rotate(-90))
			})
		})
	})

	// Quick actions.
	ui.Column().Style(orgAdminCard).Children(func() {
		ui.Row().Style(orgAdminCardHead).Children(func() {
			ui.Text(locales.OrgAdminQuickActions()).Style(orgAdminCardTitle)
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Padding(12, 16), s.Width(s.Fill)).Children(func() {
			orgQuickAction(locales.OrgAdminInviteButton(), a.openOrgInvite)
			orgQuickAction(locales.OrgAdminNewGroupButton(), func() {
				a.orgAdminGroupReq.Set(&orgGroupRequest{OrgID: orgID})
			})
			orgQuickAction(locales.OrgAdminNewCollectionButton(), func() {
				a.newCollection(orgID, "")
			})
			orgQuickAction(locales.OrgAdminNavSettings(), func() {
				a.orgAdminPage.Set(orgAdminSettings)
			})
		})
	})
}

func orgStatCard(click func(), value, label, hint string) {
	ui.Column().Style(orgAdminStatCard).Role(ui.RoleButton).Label(label).Focusable().OnClick(click).Children(func() {
		ui.Text(value).Style(orgAdminStatValue)
		ui.Text(label).Style(orgAdminStatLabel)
		ui.Text(hint).Style(s.FontSize(11), s.TextColor(cTextMuted), s.SingleLine(true))
	})
}

func orgQuickAction(label string, click func()) {
	ui.Row().Style(orgAdminActionBtn).Role(ui.RoleButton).Label(label).Focusable().OnClick(click).Children(func() {
		ui.Text(label)
	})
}

// orgAdminChromeStamp is the reactive key for the sidebar and header: the
// open organization's identity and the active page.
func (a *app) orgAdminChromeStamp() string {
	orgID := a.orgAdminOrgID.Get()
	page := a.orgAdminPage.Get()
	v := a.orgAdminVault()
	name, typ := "", 0
	for _, o := range v.Organizations {
		if o.ID == orgID {
			name, typ = o.Name, o.Type
			break
		}
	}
	return fmt.Sprintf("%d|%s|%s|%d", page, orgID, name, typ)
}

// orgAdminStamp is the reactive key for the management page body: the page,
// the organization, the fetched management data, and the org's vault state
// (collections, items, settings) so edits redraw the screen.
func (a *app) orgAdminStamp() string {
	page := a.orgAdminPage.Get()
	orgID := a.orgAdminOrgID.Get()
	d := a.orgAdminData.Get()
	v := a.orgAdminVault()
	var b strings.Builder
	fmt.Fprintf(&b, "%d|%s|%p|", page, orgID, d)
	for _, o := range v.Organizations {
		if o.ID == orgID {
			fmt.Fprintf(&b, "%s|%d|%v%v%v%v|", o.Name, o.Type,
				o.LimitCollectionCreation, o.LimitCollectionDeletion,
				o.LimitItemDeletion, o.AllowAdminAccessToAllCollectionItems)
		}
	}
	for _, c := range v.Collections {
		if c.OrganizationID == orgID {
			fmt.Fprintf(&b, "%s:%s:%v%v%v;", c.ID, c.Name, c.ReadOnly, c.HidePasswords, c.Manage)
		}
	}
	for _, c := range v.Ciphers {
		if c.OrganizationID == orgID && !c.Deleted() {
			fmt.Fprintf(&b, "%s:%s,", c.ID, strings.Join(c.CollectionIDs, ","))
		}
	}
	return b.String()
}
