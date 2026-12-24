package app

import (
	"fmt"
	"strconv"
	"strings"

	"vanguard/internal/vault"
	"vanguard/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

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
