package app

import (
	"slices"
	"strconv"
	"strings"

	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
