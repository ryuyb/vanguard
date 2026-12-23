package app

import (
	"fmt"
	"slices"
	"strconv"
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

/* ---------- members ---------- */

func (a *app) filteredOrgMembers() []vault.OrgMember {
	d := a.orgAdminData.Get()
	if d == nil {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(a.orgAdminMemberQuery.Get()))
	status := a.orgAdminMemberStatus.Get()
	role := a.orgAdminMemberRole.Get()
	var out []vault.OrgMember
	for _, m := range d.Members {
		if status != "" && orgStatusKey(m.Status) != status {
			continue
		}
		if role != "" {
			t, err := strconv.Atoi(role)
			if err != nil || m.Type != t {
				continue
			}
		}
		if q != "" && !strings.Contains(strings.ToLower(m.Name+" "+m.Email), q) {
			continue
		}
		out = append(out, m)
	}
	return out
}

func (a *app) orgAdminMembersPage() {
	orgID := a.orgAdminOrgID.Peek()
	d := a.orgAdminData.Peek()
	if d == nil {
		return
	}
	ui.Text(locales.OrgAdminMembersSubtitle()).Style(orgAdminMuted)
	ui.Row().Style(orgAdminToolbar).Children(func() {
		ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.TextInput(a.orgAdminMemberQuery).Placeholder(locales.OrgAdminSearchMembersPlaceholder()).Style(orgAdminSearch)
		})
		ui.SelectNamed(a.orgAdminMemberRole, []string{"", "0", "1", "2", "3", "4"}, func(v string) string {
			if v == "" {
				return locales.OrgAdminAllRoles()
			}
			n, _ := strconv.Atoi(v)
			return orgRoleLabel(n)
		}).Style(orgAdminSelect).Label(locales.OrgAdminRoleLabel())
		ui.Row().Style(dlgSave).Role(ui.RoleButton).Label(locales.OrgAdminInviteButton()).Focusable().OnClick(a.openOrgInvite).Children(func() {
			ui.Icon(plusSVG).Style(s.Width(12), s.Height(12), s.TextColor(cAccentText))
			ui.Text(locales.OrgAdminInviteButton())
		})
	})

	// Status filter chips.
	ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
		statuses := []struct{ key, label string }{
			{"", locales.OrgAdminStatusAll()},
			{"confirmed", locales.OrgAdminStatusConfirmed()},
			{"accepted", locales.OrgAdminStatusAccepted()},
			{"invited", locales.OrgAdminStatusInvited()},
			{"revoked", locales.OrgAdminStatusRevoked()},
		}
		for _, st := range statuses {
			key := st.key
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if a.orgAdminMemberStatus.Get() == key {
					return orgAdminChipOn
				}
				return orgAdminChip
			})).Role(ui.RoleButton).Label(st.label).Focusable().OnClick(func() { a.orgAdminMemberStatus.Set(key) }).Children(func() {
				ui.Text(st.label)
			})
		}
	})

	ui.Column().Style(orgAdminCard).Children(func() {
		ui.Show(func() bool { return len(d.Members) == 0 }, func() {
			ui.Box().Style(orgAdminEmpty).Children(func() {
				ui.Box().Style(orgAdminEmptyTile).Children(func() {
					ui.Icon(prefsUserSVG).Style(s.Width(20), s.Height(20), s.TextColor(cTextMuted))
				})
				ui.Text(locales.OrgAdminNoMembers()).Style(orgAdminEmptyTitle)
				ui.Text(locales.OrgAdminNoMembersBody()).Style(orgAdminMuted)
				ui.Row().Style(dlgSave).Role(ui.RoleButton).Label(locales.OrgAdminInviteButton()).Focusable().OnClick(a.openOrgInvite).Children(func() {
					ui.Text(locales.OrgAdminInviteButton())
				})
			})
		})
		ui.Show(func() bool { return len(d.Members) > 0 }, func() {
			ui.For(func() []vault.OrgMember { return a.filteredOrgMembers() }, func(m vault.OrgMember) string { return m.ID }, func(m vault.OrgMember) {
				a.orgAdminMemberRow(orgID, m)
			})
			ui.Show(func() bool { return len(a.filteredOrgMembers()) == 0 }, func() {
				ui.Box().Style(orgAdminEmpty).Children(func() {
					ui.Text(locales.OrgAdminNoMatches()).Style(orgAdminEmptyTitle)
					ui.Row().Style(orgAdminActionBtn).Role(ui.RoleButton).Label(locales.OrgAdminClearFilters()).Focusable().
						OnClick(func() {
							a.orgAdminMemberQuery.Set("")
							a.orgAdminMemberStatus.Set("")
							a.orgAdminMemberRole.Set("")
						}).Children(func() { ui.Text(locales.OrgAdminClearFilters()) })
				})
			})
		})
	})
}

func (a *app) orgAdminMemberRow(orgID string, m vault.OrgMember) {
	member := m
	statusBg, statusFg := orgStatusColors(m.Status)
	roleBg, roleFg := orgRoleColors(m.Type)
	first := false
	if d := a.orgAdminData.Peek(); d != nil && len(d.Members) > 0 && d.Members[0].ID == m.ID {
		first = true
	}
	style := orgAdminRow
	if first {
		style = orgAdminRowFirst
	}
	ui.Row().Style(style).Role(ui.RoleButton).Label(orgMemberName(m)).Focusable().OnClick(func() {
		a.orgAdminMemberReq.Set(&orgMemberRequest{OrgID: orgID, MemberID: member.ID})
	}).Children(func() {
		ui.Avatar(orgMemberName(m), nil).Style(orgAdminAvatar)
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(orgMemberName(m)).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
				if a.orgMemberIsSelf(m) {
					orgPill(locales.OrgAdminYouBadge(), cHoverBg, cTextMuted)
				}
			})
			ui.Text(m.Email).Style(s.FontSize(11.5), s.TextColor(cTextMuted), s.SingleLine(true))
		})
		ui.Column().Style(s.Align(s.End), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
				orgPill(roleLabelLocal(m.Type), roleBg, roleFg)
				orgPill(orgStatusLabel(m.Status), statusBg, statusFg)
			})
			if len(m.GroupIDs) > 0 || len(m.Collections) > 0 {
				ui.Text(fmt.Sprintf("%s %d · %s %d", locales.OrgAdminGroupsLabel(), len(m.GroupIDs), locales.OrgAdminCollectionsLabel(), len(m.Collections))).
					Style(s.FontSize(11), s.TextColor(cTextMuted), s.SingleLine(true))
			}
		})
		ui.Icon(chevronSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted), s.Rotate(-90), s.NoShrink(true))
	})
}

func roleLabelLocal(role int) string {
	return orgRoleLabel(role)
}

/* ---------- groups ---------- */

func (a *app) filteredOrgGroups() []vault.OrgGroup {
	d := a.orgAdminData.Get()
	if d == nil {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(a.orgAdminGroupQuery.Get()))
	var out []vault.OrgGroup
	for _, g := range d.Groups {
		if q != "" && !strings.Contains(strings.ToLower(g.Name), q) {
			continue
		}
		out = append(out, g)
	}
	return out
}

func (a *app) orgAdminGroupsPage() {
	orgID := a.orgAdminOrgID.Peek()
	d := a.orgAdminData.Peek()
	if d == nil {
		return
	}
	ui.Text(locales.OrgAdminGroupsSubtitle()).Style(orgAdminMuted)
	if !d.GroupsSupported {
		ui.Row().Style(orgAdminWarnCard).Children(func() {
			ui.Icon(infoSVG).Style(s.Width(16), s.Height(16), s.TextColor(cWarning), s.NoShrink(true), s.MarginTop(1))
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(3)).Children(func() {
				ui.Text(locales.OrgAdminGroupsUnavailableTitle()).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary))
				ui.Text(locales.OrgAdminGroupsUnavailableBody()).Style(orgAdminMuted)
			})
		})
		return
	}
	ui.Row().Style(orgAdminToolbar).Children(func() {
		ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.TextInput(a.orgAdminGroupQuery).Placeholder(locales.OrgAdminSearchGroupsPlaceholder()).Style(orgAdminSearch)
		})
		ui.Row().Style(dlgSave).Role(ui.RoleButton).Label(locales.OrgAdminNewGroupButton()).Focusable().
			OnClick(func() { a.orgAdminGroupReq.Set(&orgGroupRequest{OrgID: orgID}) }).Children(func() {
			ui.Icon(plusSVG).Style(s.Width(12), s.Height(12), s.TextColor(cAccentText))
			ui.Text(locales.OrgAdminNewGroupButton())
		})
	})
	ui.Column().Style(orgAdminCard).Children(func() {
		ui.Show(func() bool { return len(d.Groups) == 0 }, func() {
			ui.Box().Style(orgAdminEmpty).Children(func() {
				ui.Box().Style(orgAdminEmptyTile).Children(func() {
					ui.Icon(prefsUserSVG).Style(s.Width(20), s.Height(20), s.TextColor(cTextMuted))
				})
				ui.Text(locales.OrgAdminNoGroups()).Style(orgAdminEmptyTitle)
				ui.Text(locales.OrgAdminNoGroupsBody()).Style(orgAdminMuted)
				ui.Row().Style(dlgSave).Role(ui.RoleButton).Label(locales.OrgAdminNewGroupButton()).Focusable().
					OnClick(func() { a.orgAdminGroupReq.Set(&orgGroupRequest{OrgID: orgID}) }).Children(func() {
					ui.Text(locales.OrgAdminNewGroupButton())
				})
			})
		})
		ui.Show(func() bool { return len(d.Groups) > 0 }, func() {
			ui.For(func() []vault.OrgGroup { return a.filteredOrgGroups() }, func(g vault.OrgGroup) string { return g.ID }, func(g vault.OrgGroup) {
				a.orgAdminGroupRow(orgID, g)
			})
			ui.Show(func() bool { return len(a.filteredOrgGroups()) == 0 }, func() {
				ui.Box().Style(orgAdminEmpty).Children(func() {
					ui.Text(locales.OrgAdminNoMatches()).Style(orgAdminEmptyTitle)
					ui.Row().Style(orgAdminActionBtn).Role(ui.RoleButton).Label(locales.OrgAdminClearFilters()).Focusable().
						OnClick(func() { a.orgAdminGroupQuery.Set("") }).Children(func() {
						ui.Text(locales.OrgAdminClearFilters())
					})
				})
			})
		})
	})
}

func (a *app) orgAdminGroupRow(orgID string, g vault.OrgGroup) {
	group := g
	ui.Row().Style(orgAdminRow).Role(ui.RoleButton).Label(g.Name).Focusable().OnClick(func() {
		a.orgAdminGroupReq.Set(&orgGroupRequest{OrgID: orgID, GroupID: group.ID})
	}).Children(func() {
		ui.Box().Style(orgAdminEmptyTile, s.Width(32), s.Height(32), s.Radius(9)).Children(func() {
			ui.Icon(prefsUserSVG).Style(s.Width(15), s.Height(15), s.TextColor(cTeal))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(g.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
			ui.Text(fmt.Sprintf("%s %d · %s %d", locales.OrgAdminStatMembers(), len(g.MemberIDs), locales.OrgAdminCollectionsLabel(), len(g.Collections))).
				Style(s.FontSize(11.5), s.TextColor(cTextMuted), s.SingleLine(true))
		})
		ui.Icon(chevronSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextMuted), s.Rotate(-90), s.NoShrink(true))
	})
}

/* ---------- roles & permissions ---------- */

type orgRoleCapability struct {
	label string
	roles [4]bool // owner, admin, manager, user
}

func (a *app) orgAdminRolesPage() {
	ui.Text(locales.OrgAdminRolesSubtitle()).Style(orgAdminMuted)
	ui.Text(locales.OrgAdminRolesBuiltInTitle()).Style(orgAdminSectionLabel)
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(12), s.Width(s.Fill)).Children(func() {
		for _, role := range []int{vault.OrgRoleOwner, vault.OrgRoleAdmin, vault.OrgRoleManager, vault.OrgRoleUser} {
			r := role
			bg, fg := orgRoleColors(r)
			ui.Column().Style(orgAdminRoleCard).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Box().Style(orgAdminPill, s.Background(bg)).Children(func() {
						ui.Text(orgRoleLabel(r)).Style(s.TextColor(fg))
					})
				})
				ui.Text(orgRoleDesc(r)).Style(orgAdminHint)
			})
		}
	})

	ui.Text(locales.OrgAdminRolesMatrixTitle()).Style(orgAdminSectionLabel)
	ui.Column().Style(orgAdminCard).Children(func() {
		ui.Row().Style(orgAdminMatrixRow, s.BorderWidth(0), s.Background(cDetailBg)).Children(func() {
			ui.Text(locales.OrgAdminMatrixCapability()).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cTextMuted), s.Grow(1), s.Basis(0))
			for _, role := range []int{vault.OrgRoleOwner, vault.OrgRoleAdmin, vault.OrgRoleManager, vault.OrgRoleUser} {
				ui.Box().Style(s.Width(78), s.NoShrink(true)).Children(func() {
					ui.Text(orgRoleLabel(role)).Style(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(cTextSecondary))
				})
			}
		})
		caps := []orgRoleCapability{
			{locales.OrgAdminCapManageMembers(), [4]bool{true, true, false, false}},
			{locales.OrgAdminCapManageGroups(), [4]bool{true, true, false, false}},
			{locales.OrgAdminCapManageCollections(), [4]bool{true, true, true, false}},
			{locales.OrgAdminCapEditAnyCollection(), [4]bool{true, true, false, false}},
			{locales.OrgAdminCapOrgSettings(), [4]bool{true, false, false, false}},
			{locales.OrgAdminCapDeleteOrg(), [4]bool{true, false, false, false}},
		}
		for _, cap := range caps {
			ui.Row().Style(orgAdminMatrixRow).Children(func() {
				ui.Text(cap.label).Style(s.FontSize(12.5), s.TextColor(cTextPrimary), s.Grow(1), s.Basis(0))
				for _, ok := range cap.roles {
					ui.Box().Style(s.Width(78), s.NoShrink(true)).Children(func() {
						if ok {
							ui.Text("✓").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(cSuccess))
						} else {
							ui.Text("—").Style(s.FontSize(12.5), s.TextColor(cTextMuted))
						}
					})
				}
			})
		}
	})

	ui.Text(locales.OrgAdminRolesCustomTitle()).Style(orgAdminSectionLabel)
	ui.Row().Style(orgAdminWarnCard).Children(func() {
		ui.Icon(infoSVG).Style(s.Width(16), s.Height(16), s.TextColor(cWarning), s.NoShrink(true), s.MarginTop(1))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(3)).Children(func() {
			ui.Text(locales.OrgAdminRolesCustomUnavailable()).Style(orgAdminMuted)
			ui.Text(locales.OrgAdminRolesOwnerOnly()).Style(orgAdminHint)
		})
	})
}

/* ---------- collections & access ---------- */

func (a *app) filteredOrgCollections(orgID string) []vault.Collection {
	q := strings.ToLower(strings.TrimSpace(a.orgAdminCollectionQuery.Get()))
	var out []vault.Collection
	for _, c := range a.orgAdminVaultPeek().CollectionsForOrg(orgID) {
		if q != "" && !strings.Contains(strings.ToLower(c.Name), q) {
			continue
		}
		out = append(out, c)
	}
	return out
}

func (a *app) orgAdminCollectionsPage() {
	orgID := a.orgAdminOrgID.Peek()
	ui.Text(locales.OrgAdminCollectionsSubtitle()).Style(orgAdminMuted)
	ui.Row().Style(orgAdminToolbar).Children(func() {
		ui.Box().Style(s.Grow(1), s.Basis(0)).Children(func() {
			ui.TextInput(a.orgAdminCollectionQuery).Placeholder(locales.OrgAdminSearchCollectionsPlaceholder()).Style(orgAdminSearch)
		})
		ui.Show(func() bool {
			if org, ok := a.orgAdminVaultPeek().OrganizationByID(orgID); ok {
				return org.CanCreateCollections()
			}
			return false
		}, func() {
			ui.Row().Style(dlgSave).Role(ui.RoleButton).Label(locales.OrgAdminNewCollectionButton()).Focusable().
				OnClick(func() { a.newCollection(orgID, "") }).Children(func() {
				ui.Icon(plusSVG).Style(s.Width(12), s.Height(12), s.TextColor(cAccentText))
				ui.Text(locales.OrgAdminNewCollectionButton())
			})
		})
	})

	total := len(a.orgAdminVaultPeek().CollectionsForOrg(orgID))
	ui.Column().Style(orgAdminCard).Children(func() {
		ui.Show(func() bool { return total == 0 }, func() {
			ui.Box().Style(orgAdminEmpty).Children(func() {
				ui.Box().Style(orgAdminEmptyTile).Children(func() {
					ui.Icon(collectionSVG).Style(s.Width(20), s.Height(20), s.TextColor(cTextMuted))
				})
				ui.Text(locales.OrgAdminNoCollections()).Style(orgAdminEmptyTitle)
				ui.Text(locales.OrgAdminNoCollectionsBody()).Style(orgAdminMuted)
			})
		})
		ui.Show(func() bool { return total > 0 }, func() {
			ui.For(func() []vault.Collection { return a.filteredOrgCollections(orgID) }, func(c vault.Collection) string { return c.ID }, func(c vault.Collection) {
				col := c
				a.orgAdminCollectionRow(orgID, col)
			})
			ui.Show(func() bool { return len(a.filteredOrgCollections(orgID)) == 0 }, func() {
				ui.Box().Style(orgAdminEmpty).Children(func() {
					ui.Text(locales.OrgAdminNoMatches()).Style(orgAdminEmptyTitle)
					ui.Row().Style(orgAdminActionBtn).Role(ui.RoleButton).Label(locales.OrgAdminClearFilters()).Focusable().
						OnClick(func() { a.orgAdminCollectionQuery.Set("") }).Children(func() {
						ui.Text(locales.OrgAdminClearFilters())
					})
				})
			})
		})
	})
}

func (a *app) orgAdminCollectionRow(orgID string, col vault.Collection) {
	detail, loaded := orgCollectionDetailsByID(a.orgAdminData.Peek(), col.ID)
	org, _ := a.orgAdminVaultPeek().OrganizationByID(orgID)
	itemCount := a.orgAdminVaultPeek().Count(vault.Filter{Vault: orgID, Collection: col.ID, Scope: vault.ScopeAll})
	summary := fmt.Sprintf("%d %s", itemCount, locales.OrgAdminItemsLabel())
	if loaded {
		summary = fmt.Sprintf("%d %s · %d %s · %d %s", itemCount, locales.OrgAdminItemsLabel(), len(detail.Users), locales.OrgAdminStatMembers(), len(detail.Groups), locales.OrgAdminStatGroups())
	}
	ui.Row().Style(orgAdminRow).Children(func() {
		ui.Box().Style(orgAdminEmptyTile, s.Width(34), s.Height(34), s.Radius(9)).Children(func() {
			ui.Icon(collectionSVG).Style(s.Width(16), s.Height(16), s.TextColor(cAccent))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(col.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(cTextPrimary), s.SingleLine(true))
			ui.Text(summary).Style(s.FontSize(11.5), s.TextColor(cTextMuted), s.SingleLine(true))
		})
		if !loaded {
			orgPill(locales.OrgAdminAccessUnavailableShort(), cWarningSoft, cWarning)
		}
		ui.Show(func() bool { return col.HidePasswords }, func() {
			orgPill(locales.OrgAdminHidePasswords(), cWarningSoft, cWarning)
		})
		ui.Show(func() bool { return loaded && (org.IsAdminOrOwner() || col.Manage) }, func() {
			ui.Row().Style(orgAdminActionBtn).Role(ui.RoleButton).Label(locales.OrgAdminAccessTitle()).Focusable().
				OnClick(func() { a.openOrgAccessDialog(col.ID) }).Children(func() {
				ui.Text(locales.OrgAdminAccessTitle())
			})
		})
		ui.Show(func() bool { return org.CanEditCollection(col) }, func() {
			ui.Box().Style(railAction).Role(ui.RoleButton).Label(locales.CollectionRename()).Tooltip(locales.CollectionRename()).Focusable().
				OnClick(func() { a.renameCollection(col) }).Children(func() {
				ui.Icon(editSVG).Style(s.Width(13), s.Height(13))
			})
		})
		ui.Show(func() bool { return org.CanDeleteCollection(col) }, func() {
			ui.Box().Style(railAction).Role(ui.RoleButton).Label(locales.CollectionDelete()).Tooltip(locales.CollectionDelete()).Focusable().
				OnClick(func() { a.removeCollection(col) }).Children(func() {
				ui.Icon(trashSVG).Style(s.Width(13), s.Height(13))
			})
		})
	})
}

/* ---------- settings ---------- */

func (a *app) orgAdminSettingsPage() {
	orgID := a.orgAdminOrgID.Peek()
	org, ok := a.orgAdminVaultPeek().OrganizationByID(orgID)
	if !ok {
		return
	}
	isOwner := org.Type == vault.OrgRoleOwner
	ui.Text(locales.OrgAdminSettingsSubtitle()).Style(orgAdminMuted)

	// The four restriction switches share one set of signals so a save always
	// sends the whole current set; saves are serialized through the busy flag
	// and a failure reloads the server state instead of leaving stale toggles.
	limits := org.Limits()
	limitCreate := ui.NewSignal(limits.LimitCollectionCreation)
	limitDelete := ui.NewSignal(limits.LimitCollectionDeletion)
	limitItems := ui.NewSignal(limits.LimitItemDeletion)
	limitAdminAll := ui.NewSignal(limits.AllowAdminAccessToAllCollectionItems)
	currentLimits := func() vault.OrgLimits {
		return vault.OrgLimits{
			LimitCollectionCreation:              limitCreate.Peek(),
			LimitCollectionDeletion:              limitDelete.Peek(),
			LimitItemDeletion:                    limitItems.Peek(),
			AllowAdminAccessToAllCollectionItems: limitAdminAll.Peek(),
		}
	}
	saveLimits := func() {
		if a.orgAdminSettingsBusy.Peek() {
			return
		}
		if cur, ok := a.orgAdminVaultPeek().OrganizationByID(orgID); ok {
			a.commitOrgSettings(orgID, cur.Name, currentLimits())
		}
	}

	// Name + ID.
	name := ui.NewSignal(org.Name)
	errSig := ui.NewSignal("")
	ui.Column().Style(orgAdminCard).Children(func() {
		ui.Row().Style(orgAdminCardHead).Children(func() {
			ui.Text(locales.OrgAdminSettingsOrgName()).Style(orgAdminCardTitle)
			ui.Show(func() bool { return !isOwner }, func() {
				ui.Text(locales.OrgAdminOwnerOnly()).Style(orgAdminHint)
			})
		})
		ui.Column().Style(orgAdminCardPad).Children(func() {
			ui.Column().Style(orgAdminField).Children(func() {
				ui.Text(locales.OrgAdminSettingsOrgName()).Style(orgAdminFieldLbl)
				ui.TextInput(name).Placeholder(locales.OrgAdminSettingsOrgName()).Style(dlgInput).Disabled(!isOwner)
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Width(s.Fill)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text(locales.OrgAdminOrgID()).Style(orgAdminFieldLbl)
					ui.Text(org.ID).Style(s.FontSize(12), s.Font("SF Mono"), s.TextColor(cTextSecondary), s.SingleLine(true))
				})
				ui.Row().Style(orgAdminActionBtn).Role(ui.RoleButton).Label(locales.OrgAdminCopyID()).Focusable().
					OnClick(func() { a.copyText(org.ID) }).Children(func() {
					ui.Icon(fileSVG).Style(s.Width(12), s.Height(12), s.TextColor(cTextSecondary))
					ui.Text(locales.OrgAdminCopyID())
				})
			})
			ui.Show(func() bool { return errSig.Get() != "" }, func() {
				ui.Text(errSig).Style(orgAdminError)
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Justify(s.End), s.Width(s.Fill)).Children(func() {
				ui.Show(func() bool { return isOwner }, func() {
					ui.Row().Style(dlgSave).Role(ui.RoleButton).Label(locales.CommonSave()).Focusable().
						Disabled(func() bool { return a.orgAdminSettingsBusy.Get() }).OnClick(func() {
						if a.orgAdminSettingsBusy.Peek() {
							return
						}
						n := strings.TrimSpace(name.Peek())
						if n == "" {
							errSig.Set(locales.OrgAdminSettingsOrgNameRequired())
							return
						}
						errSig.Set("")
						a.commitOrgSettings(orgID, n, currentLimits())
					}).Children(func() { ui.Text(locales.CommonSave()) })
				})
			})
		})
	})

	// Restrictions.
	ui.Column().Style(orgAdminCard).Children(func() {
		ui.Row().Style(orgAdminCardHead).Children(func() {
			ui.Text(locales.OrgAdminSettingsLimits()).Style(orgAdminCardTitle)
			ui.Show(func() bool { return !isOwner }, func() {
				ui.Text(locales.OrgAdminOwnerOnly()).Style(orgAdminHint)
			})
		})
		ui.Column().Style(orgAdminCardPad).Children(func() {
			a.orgAdminLimitSwitch(locales.OrgAdminLimitCollectionCreation(), limitCreate, isOwner, saveLimits)
			a.orgAdminLimitSwitch(locales.OrgAdminLimitCollectionDeletion(), limitDelete, isOwner, saveLimits)
			a.orgAdminLimitSwitch(locales.OrgAdminLimitItemDeletion(), limitItems, isOwner, saveLimits)
			a.orgAdminLimitSwitch(locales.OrgAdminAllowAdminAccess(), limitAdminAll, isOwner, saveLimits)
		})
	})

	// Security policies (P2 note).
	ui.Column().Style(orgAdminCard).Children(func() {
		ui.Row().Style(orgAdminCardHead).Children(func() {
			ui.Text(locales.OrgAdminSecurityPolicies()).Style(orgAdminCardTitle)
		})
		ui.Column().Style(orgAdminCardPad).Children(func() {
			ui.Text(locales.OrgAdminSecurityPoliciesNote()).Style(orgAdminMuted)
		})
	})

	// Danger zone.
	ui.Text(locales.OrgAdminDangerZone()).Style(orgAdminSectionLabel)
	ui.Column().Style(orgAdminDangerCard).Children(func() {
		ui.Text(locales.OrgAdminDeleteOrgDesc()).Style(orgAdminText)
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Dynamic(func() s.Attr {
				if isOwner {
					return orgAdminDangerBtn
				}
				return s.Of(orgAdminDangerBtn, s.Opacity(0.5))
			})).Role(ui.RoleButton).Label(locales.OrgAdminDeleteButton()).Focusable().OnClick(func() {
				if !isOwner {
					a.toast(locales.OrgAdminOwnerOnly(), "", "")
					return
				}
				a.orgAdminDeleteReq.Set(&orgDeleteRequest{OrgID: orgID})
			}).Children(func() {
				ui.Icon(trashSVG).Style(s.Width(13), s.Height(13), s.TextColor(cDanger))
				ui.Text(locales.OrgAdminDeleteButton()).Style(s.TextColor(cDanger))
			})
			ui.Show(func() bool { return !isOwner }, func() {
				ui.Text(locales.OrgAdminOwnerOnly()).Style(orgAdminHint)
			})
		})
	})
}

// orgAdminLimitSwitch renders one owner-editable restriction switch bound to
// the shared signal for that restriction; it saves when toggled and refuses
// to change while another settings save is in flight.
func (a *app) orgAdminLimitSwitch(label string, sw *ui.Signal[bool], enabled bool, apply func()) {
	ui.Watch(sw.Get, func(v, prev bool) {
		if v == prev || !enabled {
			return
		}
		if a.orgAdminSettingsBusy.Peek() {
			sw.Set(prev)
			return
		}
		apply()
	})
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12),
		s.Width(s.Fill), s.Padding(4, 0),
	).Children(func() {
		ui.Text(label).Style(s.FontSize(12.5), s.TextColor(cTextPrimary), s.Grow(1), s.Basis(0))
		ui.Switch(sw, "").Label(label).Disabled(func() bool { return !enabled || a.orgAdminSettingsBusy.Get() })
	})
}

/* ---------- invite dialog ---------- */

func (a *app) orgInviteDialog(panel ui.Element, req *orgInviteRequest) {
	orgID := req.OrgID
	d := a.orgAdminData.Peek()
	emails := ui.NewSignal("")
	role := ui.NewSignal(strconv.Itoa(vault.OrgRoleUser))
	accessAll := ui.NewSignal(false)
	grants := newAccessSignal(nil)
	chosenGroups := ui.NewSet[string]()
	errSig := ui.NewSignal("")
	closeDlg := func() { a.orgAdminInviteReq.Set(nil) }

	submit := func() {
		if d == nil {
			closeDlg()
			return
		}
		list := parseInviteEmails(emails.Peek())
		if len(list) == 0 {
			errSig.Set(locales.OrgAdminInviteEmpty())
			return
		}
		existing := map[string]bool{}
		for _, m := range d.Members {
			existing[strings.ToLower(strings.TrimSpace(m.Email))] = true
		}
		for _, e := range list {
			if !validEmail(e) {
				errSig.Set(locales.OrgAdminInviteInvalid(e))
				return
			}
			key := strings.ToLower(e)
			if existing[key] {
				errSig.Set(locales.OrgAdminInviteExists(e))
				return
			}
			existing[key] = true
		}
		all := accessAll.Peek()
		cols := grants.Peek()
		if !all && len(cols) == 0 && chosenGroups.Len() == 0 {
			errSig.Set(locales.OrgAdminInviteNoAccess())
			return
		}
		roleNum, _ := strconv.Atoi(role.Peek())
		a.commitOrgInvite(orgID, vault.OrgInvite{
			Emails:      list,
			Type:        roleNum,
			AccessAll:   all,
			Collections: cloneAccess(cols),
			GroupIDs:    chosenGroups.PeekKeys(),
		})
		closeDlg()
	}

	panel.Style(dlgBody, s.Width(500))
	ui.Row().Style(dlgHead).Children(func() {
		ui.Box().Style(dlgBadge, s.Background(cOrgSoft)).Children(func() {
			ui.Icon(plusSVG).Style(s.Width(17), s.Height(17), s.TextColor(cOrg))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(locales.OrgAdminInviteTitle()).Style(dlgTitle)
			ui.Text(locales.OrgAdminInviteSubtitle()).Style(dlgSub)
		})
		ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
			OnClick(closeDlg).Children(func() {
			ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
		})
	})
	ui.ScrollView().Style(dlgScroll).Children(func() {
		ui.Column().Style(dlgFields).Children(func() {
			ui.Column().Style(dlgSection).Children(func() {
				ui.Column().Style(orgAdminField).Children(func() {
					ui.Text(locales.OrgAdminEmailsLabel()).Style(orgAdminFieldLbl)
					ui.TextArea(emails).Placeholder(locales.OrgAdminEmailsPlaceholder()).Style(dlgArea, s.Height(74)).AutoFocus()
				})
				ui.Column().Style(orgAdminField).Children(func() {
					ui.Text(locales.OrgAdminRoleLabel()).Style(orgAdminFieldLbl)
					ui.SelectNamed(role, []string{
						strconv.Itoa(vault.OrgRoleUser),
						strconv.Itoa(vault.OrgRoleManager),
						strconv.Itoa(vault.OrgRoleAdmin),
						strconv.Itoa(vault.OrgRoleOwner),
					}, func(v string) string {
						n, _ := strconv.Atoi(v)
						return orgRoleLabel(n)
					}).Style(dlgSelect).Label(locales.OrgAdminRoleLabel())
					ui.DynamicOn(role.Get, func(v string) {
						n, _ := strconv.Atoi(v)
						ui.Text(orgRoleDesc(n)).Style(dlgHint)
					})
				})
				ui.Column().Style(orgAdminField).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
						ui.Switch(accessAll, "").Label(locales.OrgAdminAccessAllLabel())
						ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
							ui.Text(locales.OrgAdminAccessAllLabel()).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cTextPrimary))
						})
					})
					ui.Text(locales.OrgAdminAccessAllHint()).Style(dlgHint)
				})
			})
			ui.Show(func() bool { return !accessAll.Get() }, func() {
				ui.Column().Style(dlgSection).Children(func() {
					ui.Text(locales.OrgAdminCollectionAccessLabel()).Style(orgAdminSectionLabel)
					a.orgCollectionAccessEditor(orgID, grants)
				})
				ui.Show(func() bool { return d != nil && len(d.Groups) > 0 }, func() {
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.OrgAdminGroupsLabel()).Style(orgAdminSectionLabel)
						a.orgGroupChecklist(chosenGroups)
					})
				})
			})
			ui.Show(func() bool { return errSig.Get() != "" }, func() {
				ui.Text(errSig).Style(dlgError)
			})
		})
	})
	ui.Row().Style(dlgFoot).Children(func() {
		ui.Box()
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
			ui.PrimaryButton(locales.OrgAdminInviteButton()).Style(dlgSave).OnClick(submit)
		})
	})
}

func (a *app) orgGroupChecklist(chosen *ui.Set[string]) {
	d := a.orgAdminData.Peek()
	if d == nil {
		return
	}
	if len(d.Groups) == 0 {
		ui.Text(locales.OrgAdminNoGroupsToAssign()).Style(dlgHint)
		return
	}
	ui.Column().Style(orgAdminAccessList).Children(func() {
		ui.Column().Style(s.Grow(0), s.Width(s.Fill), s.Gap(2)).Children(func() {
			ui.For(func() []vault.OrgGroup { return d.Groups }, func(g vault.OrgGroup) string { return g.ID }, func(g vault.OrgGroup) {
				checked := ui.NewSignal(chosen.PeekHas(g.ID))
				ui.Watch(checked.Get, func(on, _ bool) {
					if on {
						chosen.Add(g.ID)
					} else {
						chosen.Delete(g.ID)
					}
				})
				ui.Row().Style(orgAdminAccessRow).OnClick(func() { checked.Set(!checked.Peek()) }).Children(func() {
					ui.Checkbox(checked, "")
					ui.Text(g.Name).Style(s.FontSize(12.5), s.TextColor(cTextPrimary), s.Grow(1), s.Basis(0), s.SingleLine(true))
				})
			})
		})
	})
}

/* ---------- member dialog ---------- */

func (a *app) orgMemberDialog(panel ui.Element, req *orgMemberRequest) {
	d := a.orgAdminData.Peek()
	m, ok := orgMemberByID(d, req.MemberID)
	if !ok {
		closeDlg := func() { a.orgAdminMemberReq.Set(nil) }
		panel.Style(dlgBody, s.Width(480)).Children(func() {
			ui.Text(locales.OrgAdminMemberDetail()).Style(dlgTitle)
			ui.Button(locales.CommonClose()).Style(dlgCancel).OnClick(closeDlg)
		})
		return
	}
	orgID := req.OrgID
	closeDlg := func() { a.orgAdminMemberReq.Set(nil) }
	role := ui.NewSignal(strconv.Itoa(m.Type))
	accessAll := ui.NewSignal(m.AccessAll)
	grants := newAccessSignal(cloneAccess(m.Collections))
	chosenGroups := ui.NewSet[string](m.GroupIDs...)
	errSig := ui.NewSignal("")
	self := a.orgMemberIsSelf(m)
	roleBg, roleFg := orgRoleColors(m.Type)
	statusBg, statusFg := orgStatusColors(m.Status)

	save := func() {
		roleNum, _ := strconv.Atoi(role.Peek())
		if msg := orgMemberRoleChangeError(m, d.Members, roleNum); msg != "" {
			errSig.Set(msg)
			return
		}
		a.commitOrgMemberUpdate(orgID, m.ID, vault.OrgMemberDraft{
			Type:        roleNum,
			AccessAll:   accessAll.Peek(),
			Collections: cloneAccess(grants.Peek()),
			GroupIDs:    chosenGroups.PeekKeys(),
		})
		closeDlg()
	}

	panel.Style(dlgBody, s.Width(520))
	ui.Row().Style(dlgHead).Children(func() {
		ui.Avatar(orgMemberName(m), nil).Style(s.Width(38), s.Height(38), s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(3)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Text(orgMemberName(m)).Style(dlgTitle)
				if self {
					orgPill(locales.OrgAdminYouBadge(), cHoverBg, cTextMuted)
				}
			})
			ui.Text(m.Email).Style(dlgSub, s.SingleLine(true))
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
			orgPill(orgRoleLabel(m.Type), roleBg, roleFg)
			orgPill(orgStatusLabel(m.Status), statusBg, statusFg)
		})
		ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
			OnClick(closeDlg).Children(func() {
			ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
		})
	})

	ui.ScrollView().Style(dlgScroll).Children(func() {
		ui.Column().Style(dlgFields).Children(func() {
			// Lifecycle actions.
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
				ui.Show(func() bool { return m.Status == vault.OrgStatusAccepted }, func() {
					ui.Row().Style(orgAdminActionBtn).Role(ui.RoleButton).Label(locales.OrgAdminConfirmButton()).Focusable().
						OnClick(func() {
							a.commitOrgMemberAction(orgID, m.ID, orgActionConfirm)
							closeDlg()
						}).Children(func() { ui.Text(locales.OrgAdminConfirmButton()) })
				})
				ui.Show(func() bool { return m.Status == vault.OrgStatusInvited }, func() {
					ui.Row().Style(orgAdminActionBtn).Role(ui.RoleButton).Label(locales.OrgAdminReinviteButton()).Focusable().
						OnClick(func() {
							a.commitOrgMemberAction(orgID, m.ID, orgActionReinvite)
							closeDlg()
						}).Children(func() { ui.Text(locales.OrgAdminReinviteButton()) })
				})
				ui.Show(func() bool { return m.Status == vault.OrgStatusConfirmed || m.Status == vault.OrgStatusAccepted }, func() {
					ui.Row().Style(orgAdminActionBtn).Role(ui.RoleButton).Label(locales.OrgAdminRevokeButton()).Focusable().
						OnClick(func() {
							a.commitOrgMemberAction(orgID, m.ID, orgActionRevoke)
							closeDlg()
						}).Children(func() { ui.Text(locales.OrgAdminRevokeButton()) })
				})
				ui.Show(func() bool { return m.Status == vault.OrgStatusRevoked }, func() {
					ui.Row().Style(orgAdminActionBtn).Role(ui.RoleButton).Label(locales.OrgAdminRestoreButton()).Focusable().
						OnClick(func() {
							a.commitOrgMemberAction(orgID, m.ID, orgActionRestore)
							closeDlg()
						}).Children(func() { ui.Text(locales.OrgAdminRestoreButton()) })
				})
				ui.Box().Style(s.Grow(1), s.Basis(0))
				ui.Show(func() bool { return !self }, func() {
					ui.Row().Style(orgAdminDangerBtn).Role(ui.RoleButton).Label(locales.OrgAdminRemoveButton()).Focusable().
						OnClick(func() {
							if msg := a.orgMemberRemoveError(m, d.Members); msg != "" {
								errSig.Set(msg)
								return
							}
							name := orgMemberName(m)
							a.ask(locales.OrgAdminRemoveConfirmTitle(name), locales.OrgAdminRemoveConfirmBody(), func() {
								a.commitOrgMemberRemove(orgID, m.ID)
								closeDlg()
							})
						}).Children(func() { ui.Text(locales.OrgAdminRemoveButton()) })
				})
			})

			ui.Column().Style(dlgSection).Children(func() {
				ui.Column().Style(orgAdminField).Children(func() {
					ui.Text(locales.OrgAdminRoleLabel()).Style(orgAdminFieldLbl)
					opts := []string{
						strconv.Itoa(vault.OrgRoleUser),
						strconv.Itoa(vault.OrgRoleManager),
						strconv.Itoa(vault.OrgRoleAdmin),
						strconv.Itoa(vault.OrgRoleOwner),
					}
					if m.Type == vault.OrgRoleCustom {
						opts = append(opts, strconv.Itoa(vault.OrgRoleCustom))
					}
					ui.SelectNamed(role, opts, func(v string) string {
						n, _ := strconv.Atoi(v)
						return orgRoleLabel(n)
					}).Style(dlgSelect).Label(locales.OrgAdminRoleLabel())
					ui.DynamicOn(role.Get, func(v string) {
						n, _ := strconv.Atoi(v)
						ui.Text(orgRoleDesc(n)).Style(dlgHint)
					})
				})
				ui.Column().Style(orgAdminField).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
						ui.Switch(accessAll, "").Label(locales.OrgAdminAccessAllLabel())
						ui.Text(locales.OrgAdminAccessAllLabel()).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cTextPrimary))
					})
					ui.Text(locales.OrgAdminAccessAllHint()).Style(dlgHint)
				})
			})

			if d.GroupsSupported {
				ui.Show(func() bool { return len(d.Groups) > 0 }, func() {
					ui.Column().Style(dlgSection).Children(func() {
						ui.Text(locales.OrgAdminGroupsLabel()).Style(orgAdminSectionLabel)
						a.orgGroupChecklist(chosenGroups)
					})
				})
			} else {
				ui.Text(locales.OrgAdminGroupsUnavailableBody()).Style(dlgHint)
			}

			ui.Show(func() bool { return !accessAll.Get() }, func() {
				ui.Column().Style(dlgSection).Children(func() {
					ui.Text(locales.OrgAdminCollectionAccessLabel()).Style(orgAdminSectionLabel)
					a.orgCollectionAccessEditor(orgID, grants)
				})
			})
			ui.Show(func() bool { return errSig.Get() != "" }, func() {
				ui.Text(errSig).Style(dlgError)
			})
		})
	})
	ui.Row().Style(dlgFoot).Children(func() {
		ui.Box()
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
			ui.PrimaryButton(locales.CommonSave()).Style(dlgSave).OnClick(save)
		})
	})
}

/* ---------- group dialog ---------- */

func (a *app) orgGroupDialog(panel ui.Element, req *orgGroupRequest) {
	orgID := req.OrgID
	d := a.orgAdminData.Peek()
	var existing vault.OrgGroup
	isNew := req.GroupID == ""
	if !isNew {
		var ok bool
		existing, ok = orgGroupByID(d, req.GroupID)
		if !ok {
			closeDlg := func() { a.orgAdminGroupReq.Set(nil) }
			panel.Style(dlgBody, s.Width(460)).Children(func() {
				ui.Text(locales.OrgAdminNavGroups()).Style(dlgTitle)
				ui.Button(locales.CommonClose()).Style(dlgCancel).OnClick(closeDlg)
			})
			return
		}
	}
	closeDlg := func() { a.orgAdminGroupReq.Set(nil) }
	name := ui.NewSignal(existing.Name)
	members := ui.NewSet[string](existing.MemberIDs...)
	grants := newAccessSignal(cloneAccess(existing.Collections))
	accessAll := ui.NewSignal(existing.AccessAll)
	errSig := ui.NewSignal("")
	title := locales.OrgAdminGroupTitleEdit()
	if isNew {
		title = locales.OrgAdminGroupTitleNew()
	}
	save := func() {
		n := strings.TrimSpace(name.Peek())
		if n == "" {
			errSig.Set(locales.OrgAdminGroupNameRequired())
			return
		}
		ids := members.PeekKeys()
		slices.Sort(ids)
		a.commitOrgGroupSave(orgID, vault.OrgGroup{
			ID:             existing.ID,
			OrganizationID: orgID,
			Name:           n,
			AccessAll:      accessAll.Peek(),
			ExternalID:     existing.ExternalID,
			MemberIDs:      ids,
			Collections:    cloneAccess(grants.Peek()),
		})
		closeDlg()
	}

	panel.Style(dlgBody, s.Width(500))
	ui.Row().Style(dlgHead).Children(func() {
		ui.Box().Style(dlgBadge, s.Background(cTealSoft)).Children(func() {
			ui.Icon(prefsUserSVG).Style(s.Width(17), s.Height(17), s.TextColor(cTeal))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(title).Style(dlgTitle)
			if name := a.orgAdminVaultPeek().OrganizationName(orgID); name != "" {
				ui.Text(name).Style(dlgSub)
			}
		})
		ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
			OnClick(closeDlg).Children(func() {
			ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
		})
	})
	ui.ScrollView().Style(dlgScroll).Children(func() {
		ui.Column().Style(dlgFields).Children(func() {
			ui.Column().Style(dlgSection).Children(func() {
				ui.Column().Style(orgAdminField).Children(func() {
					ui.Text(locales.OrgAdminGroupNameLabel()).Style(orgAdminFieldLbl)
					ui.TextInput(name).Placeholder(locales.OrgAdminGroupNamePlaceholder()).Style(dlgInput).AutoFocus()
				})
				ui.Column().Style(orgAdminField).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10)).Children(func() {
						ui.Switch(accessAll, "").Label(locales.OrgAdminAccessAllLabel())
						ui.Text(locales.OrgAdminAccessAllLabel()).Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(cTextPrimary))
					})
					ui.Text(locales.OrgAdminAccessAllHint()).Style(dlgHint)
				})
			})
			if d != nil && len(d.Members) > 0 {
				ui.Column().Style(dlgSection).Children(func() {
					ui.Text(locales.OrgAdminGroupMembersLabel()).Style(orgAdminSectionLabel)
					a.orgMemberChecklist(members)
				})
			} else {
				ui.Column().Style(dlgSection).Children(func() {
					ui.Text(locales.OrgAdminGroupMembersLabel()).Style(orgAdminSectionLabel)
					ui.Text(locales.OrgAdminNoMembersToGrant()).Style(dlgHint)
				})
			}
			ui.Show(func() bool { return !accessAll.Get() }, func() {
				ui.Column().Style(dlgSection).Children(func() {
					ui.Text(locales.OrgAdminCollectionAccessLabel()).Style(orgAdminSectionLabel)
					a.orgCollectionAccessEditor(orgID, grants)
				})
			})
			ui.Show(func() bool { return errSig.Get() != "" }, func() {
				ui.Text(errSig).Style(dlgError)
			})
		})
	})
	ui.Row().Style(dlgFoot).Children(func() {
		ui.Show(func() bool { return !isNew }, func() {
			ui.Row().Style(orgAdminDangerBtn).Role(ui.RoleButton).Label(locales.OrgAdminDeleteGroup()).Focusable().
				OnClick(func() {
					a.ask(locales.OrgAdminDeleteGroup(), locales.OrgAdminDeleteGroupConfirm(existing.Name), func() {
						a.commitOrgGroupDelete(orgID, existing.ID)
						closeDlg()
					})
				}).Children(func() { ui.Text(locales.OrgAdminDeleteGroup()) })
		})
		ui.Box()
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
			ui.PrimaryButton(locales.CommonSave()).Style(dlgSave).OnClick(save)
		})
	})
}

func (a *app) orgMemberChecklist(chosen *ui.Set[string]) {
	d := a.orgAdminData.Peek()
	if d == nil {
		return
	}
	ui.Column().Style(orgAdminAccessList).Children(func() {
		ui.Column().Style(s.Grow(0), s.Width(s.Fill), s.Gap(2)).Children(func() {
			ui.For(func() []vault.OrgMember { return d.Members }, func(m vault.OrgMember) string { return m.ID }, func(m vault.OrgMember) {
				checked := ui.NewSignal(chosen.PeekHas(m.ID))
				ui.Watch(checked.Get, func(on, _ bool) {
					if on {
						chosen.Add(m.ID)
					} else {
						chosen.Delete(m.ID)
					}
				})
				ui.Row().Style(orgAdminAccessRow).OnClick(func() { checked.Set(!checked.Peek()) }).Children(func() {
					ui.Checkbox(checked, "")
					ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
						ui.Text(orgMemberName(m)).Style(s.FontSize(12.5), s.TextColor(cTextPrimary), s.SingleLine(true))
						ui.Text(m.Email).Style(s.FontSize(11), s.TextColor(cTextMuted), s.SingleLine(true))
					})
				})
			})
		})
	})
}

/* ---------- collection access dialog ---------- */

func (a *app) orgCollectionAccessDialog(panel ui.Element, req *orgCollectionAccessRequest) {
	d := a.orgAdminData.Peek()
	orgID := req.OrgID
	colID := req.CollectionID
	col, ok := a.orgAdminVaultPeek().CollectionByID(colID)
	if !ok {
		closeDlg := func() { a.orgAdminAccessReq.Set(nil) }
		panel.Style(dlgBody, s.Width(480)).Children(func() {
			ui.Text(locales.OrgAdminAccessTitle()).Style(dlgTitle)
			ui.Button(locales.CommonClose()).Style(dlgCancel).OnClick(closeDlg)
		})
		return
	}
	detail, loaded := orgCollectionDetailsByID(d, colID)
	closeDlg := func() { a.orgAdminAccessReq.Set(nil) }
	if !loaded {
		panel.Style(dlgBody, s.Width(480))
		ui.Row().Style(dlgHead).Children(func() {
			ui.Box().Style(dlgBadge, s.Background(cWarningSoft)).Children(func() {
				ui.Icon(warnSVG).Style(s.Width(17), s.Height(17), s.TextColor(cWarning))
			})
			ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
				ui.Text(locales.OrgAdminAccessTitle()).Style(dlgTitle)
				ui.Text(col.Name).Style(dlgSub, s.SingleLine(true))
			})
			ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
				OnClick(closeDlg).Children(func() {
				ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
			})
		})
		ui.Column().Style(dlgSection).Children(func() {
			ui.Text(locales.OrgAdminAccessUnavailable()).Style(orgAdminError)
		})
		ui.Row().Style(dlgFoot).Children(func() {
			ui.Box()
			ui.Button(locales.CommonClose()).Style(dlgCancel).OnClick(closeDlg)
		})
		return
	}
	userGrants := newGrantSignal(cloneGrants(detail.Users))
	groupGrants := newGrantSignal(cloneGrants(detail.Groups))

	save := func() {
		a.commitOrgCollectionAccess(orgID, colID, userGrants.Peek(), groupGrants.Peek())
		closeDlg()
	}

	panel.Style(dlgBody, s.Width(520))
	ui.Row().Style(dlgHead).Children(func() {
		ui.Box().Style(dlgBadge, s.Background(cAccentSoft)).Children(func() {
			ui.Icon(collectionSVG).Style(s.Width(17), s.Height(17), s.TextColor(cAccent))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(locales.OrgAdminAccessTitle()).Style(dlgTitle)
			ui.Text(col.Name+" · "+locales.OrgAdminAccessSubtitle()).Style(dlgSub, s.SingleLine(true))
		})
		ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
			OnClick(closeDlg).Children(func() {
			ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
		})
	})
	ui.ScrollView().Style(dlgScroll).Children(func() {
		ui.Column().Style(dlgFields).Children(func() {
			ui.Column().Style(dlgSection).Children(func() {
				ui.Text(locales.OrgAdminStatMembers()).Style(orgAdminSectionLabel)
				if d == nil || len(d.Members) == 0 {
					ui.Text(locales.OrgAdminNoMembersToGrant()).Style(dlgHint)
				} else {
					ui.Column().Style(orgAdminAccessList).Children(func() {
						ui.Column().Style(s.Grow(0), s.Width(s.Fill), s.Gap(2)).Children(func() {
							ui.For(func() []vault.OrgMember { return d.Members }, func(m vault.OrgMember) string { return m.ID }, func(m vault.OrgMember) {
								a.orgGrantRow(userGrants, m.ID, orgMemberName(m), m.Email)
							})
						})
					})
				}
			})
			ui.Show(func() bool { return d != nil && d.GroupsSupported && len(d.Groups) > 0 }, func() {
				ui.Column().Style(dlgSection).Children(func() {
					ui.Text(locales.OrgAdminGroupsLabel()).Style(orgAdminSectionLabel)
					ui.Column().Style(orgAdminAccessList).Children(func() {
						ui.Column().Style(s.Grow(0), s.Width(s.Fill), s.Gap(2)).Children(func() {
							ui.For(func() []vault.OrgGroup { return d.Groups }, func(g vault.OrgGroup) string { return g.ID }, func(g vault.OrgGroup) {
								a.orgGrantRow(groupGrants, g.ID, g.Name, "")
							})
						})
					})
				})
			})
		})
	})
	ui.Row().Style(dlgFoot).Children(func() {
		ui.Box()
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
			ui.PrimaryButton(locales.CommonSave()).Style(dlgSave).OnClick(save)
		})
	})
}

// orgGrantRow is one member/group row of the collection access dialog: a
// checkbox, a permission select, and a hide-passwords checkbox.
func (a *app) orgGrantRow(grants *ui.Signal[[]vault.CollectionGrant], id, name, sub string) {
	g, found := orgGrantFor(grants.Peek(), id)
	on := ui.NewSignal(found)
	perm := ui.NewSignal(orgAccessPermKey(vault.CollectionAccess{ReadOnly: g.ReadOnly, HidePasswords: g.HidePasswords, Manage: g.Manage}))
	hide := ui.NewSignal(g.HidePasswords)
	apply := func() {
		cur := slices.Clone(grants.Peek())
		idx := -1
		for i, x := range cur {
			if x.ID == id {
				idx = i
				break
			}
		}
		if !on.Peek() {
			if idx >= 0 {
				cur = slices.Delete(cur, idx, idx+1)
				grants.Set(cur)
			}
			return
		}
		key := perm.Peek()
		grant := vault.CollectionGrant{
			ID:            id,
			ReadOnly:      key == "view",
			Manage:        key == "manage",
			HidePasswords: hide.Peek(),
		}
		if idx >= 0 {
			cur[idx] = grant
		} else {
			cur = append(cur, grant)
		}
		grants.Set(cur)
	}
	ui.Watch(on.Get, func(_, _ bool) { apply() })
	ui.Watch(perm.Get, func(_, _ string) { apply() })
	ui.Watch(hide.Get, func(_, _ bool) { apply() })

	ui.Row().Style(orgAdminAccessRow).Children(func() {
		ui.Checkbox(on, "").Style(s.NoShrink(true))
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(1)).Children(func() {
			ui.Text(name).Style(s.FontSize(12.5), s.TextColor(cTextPrimary), s.SingleLine(true))
			if sub != "" {
				ui.Text(sub).Style(s.FontSize(11), s.TextColor(cTextMuted), s.SingleLine(true))
			}
		})
		ui.SelectNamed(perm, []string{"view", "edit", "manage"}, orgPermLabel).Style(
			s.Width(96), s.Height(28), s.Radius(7), s.FontSize(11.5),
			s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cInputBorder),
		).Disabled(func() bool { return !on.Peek() })
		ui.Checkbox(hide, locales.OrgAdminHidePasswords()).Style(s.FontSize(11.5)).Disabled(func() bool { return !on.Peek() })
	})
}

/* ---------- delete organization dialog ---------- */

func (a *app) orgDeleteDialog(panel ui.Element, req *orgDeleteRequest) {
	orgID := req.OrgID
	org, _ := a.orgAdminVaultPeek().OrganizationByID(orgID)
	confirmName := ui.NewSignal("")
	master := ui.NewSignal("")
	errSig := ui.NewSignal("")
	closeDlg := func() { a.orgAdminDeleteReq.Set(nil) }
	submit := func() {
		a.requestOrgDelete(orgID, confirmName.Peek(), master.Peek(), func(msg string) {
			errSig.Set(msg)
		}, func() {
			closeDlg()
		})
	}
	panel.Style(dlgBody, s.Width(460))
	ui.Row().Style(dlgHead).Children(func() {
		ui.Box().Style(dlgBadge, s.Background(cDangerSoft)).Children(func() {
			ui.Icon(warnSVG).Style(s.Width(17), s.Height(17), s.TextColor(cDanger))
		})
		ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(2)).Children(func() {
			ui.Text(locales.OrgAdminDeleteButton()).Style(dlgTitle)
			ui.Text(org.Name).Style(dlgSub)
		})
		ui.Box().Style(dlgClose).Role(ui.RoleButton).Label(locales.CommonClose()).Tooltip(locales.CommonClose()).Focusable().
			OnClick(closeDlg).Children(func() {
			ui.Icon(closeSVG).Style(s.Width(14), s.Height(14))
		})
	})
	ui.Column().Style(dlgSection).Children(func() {
		ui.Text(locales.OrgAdminDeleteOrgDesc()).Style(orgAdminMuted)
		ui.Column().Style(orgAdminField).Children(func() {
			ui.Text(locales.OrgAdminDeleteConfirmLabel()).Style(orgAdminFieldLbl)
			ui.TextInput(confirmName).Placeholder(org.Name).Style(dlgInput).AutoFocus()
		})
		ui.Column().Style(orgAdminField).Children(func() {
			ui.Text(locales.OrgAdminDeleteMasterPassword()).Style(orgAdminFieldLbl)
			ui.TextInput(master).Password(func() bool { return true }).Placeholder(locales.OrgAdminDeleteMasterPassword()).Style(dlgInput)
		})
		ui.Show(func() bool { return errSig.Get() != "" }, func() {
			ui.Text(errSig).Style(dlgError)
		})
	})
	ui.Row().Style(dlgFoot).Children(func() {
		ui.Box()
		ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Button(locales.CommonCancel()).Style(dlgCancel).OnClick(closeDlg)
			ui.PrimaryButton(locales.OrgAdminDeleteButton()).Style(orgAdminDangerPrimary).OnClick(submit)
		})
	})
}

/* ---------- editors shared by dialogs ---------- */

// orgCollectionAccessEditor renders a checklist of the organization's
// collections with permission and hide-passwords controls, updating grants.
func (a *app) orgCollectionAccessEditor(orgID string, grants *ui.Signal[[]vault.CollectionAccess]) {
	cols := a.orgAdminVaultPeek().CollectionsForOrg(orgID)
	if len(cols) == 0 {
		ui.Text(locales.OrgAdminNoCollectionsToGrant()).Style(dlgHint)
		return
	}
	ui.Column().Style(orgAdminAccessList).Children(func() {
		ui.Column().Style(s.Grow(0), s.Width(s.Fill), s.Gap(2)).Children(func() {
			ui.For(func() []vault.Collection { return a.orgAdminVaultPeek().CollectionsForOrg(orgID) }, func(col vault.Collection) string { return col.ID }, func(col vault.Collection) {
				acc, found := orgCollectionAccessFor(grants.Peek(), col.ID)
				on := ui.NewSignal(found)
				perm := ui.NewSignal(orgAccessPermKey(acc))
				hide := ui.NewSignal(acc.HidePasswords)
				apply := func() {
					cur := slices.Clone(grants.Peek())
					idx := -1
					for i, x := range cur {
						if x.CollectionID == col.ID {
							idx = i
							break
						}
					}
					if !on.Peek() {
						if idx >= 0 {
							cur = slices.Delete(cur, idx, idx+1)
							grants.Set(cur)
						}
						return
					}
					key := perm.Peek()
					next := vault.CollectionAccess{
						CollectionID:  col.ID,
						ReadOnly:      key == "view",
						Manage:        key == "manage",
						HidePasswords: hide.Peek(),
					}
					if idx >= 0 {
						cur[idx] = next
					} else {
						cur = append(cur, next)
					}
					grants.Set(cur)
				}
				ui.Watch(on.Get, func(_, _ bool) { apply() })
				ui.Watch(perm.Get, func(_, _ string) { apply() })
				ui.Watch(hide.Get, func(_, _ bool) { apply() })

				ui.Row().Style(orgAdminAccessRow).Children(func() {
					ui.Checkbox(on, "").Style(s.NoShrink(true))
					ui.Text(col.Name).Style(s.FontSize(12.5), s.TextColor(cTextPrimary), s.Grow(1), s.Basis(0), s.SingleLine(true))
					ui.SelectNamed(perm, []string{"view", "edit", "manage"}, orgPermLabel).Style(
						s.Width(96), s.Height(28), s.Radius(7), s.FontSize(11.5),
						s.Background(cCardBg), s.BorderWidth(1), s.BorderColor(cInputBorder),
					).Disabled(func() bool { return !on.Peek() })
					ui.Checkbox(hide, locales.OrgAdminHidePasswords()).Style(s.FontSize(11.5)).Disabled(func() bool { return !on.Peek() })
				})
			})
		})
	})
}

func orgCollectionAccessFor(list []vault.CollectionAccess, colID string) (vault.CollectionAccess, bool) {
	for _, a := range list {
		if a.CollectionID == colID {
			return a, true
		}
	}
	return vault.CollectionAccess{}, false
}

func orgGrantFor(list []vault.CollectionGrant, id string) (vault.CollectionGrant, bool) {
	for _, g := range list {
		if g.ID == id {
			return g, true
		}
	}
	return vault.CollectionGrant{}, false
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
