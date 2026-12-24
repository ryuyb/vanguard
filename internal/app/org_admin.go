package app

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"

	"vanguard/internal/bitwarden"
	"vanguard/internal/crypto"
	"vanguard/internal/vault"
	"vanguard/locales"

	"github.com/egoist/mygo/ui"
)

// orgAdminState holds the organization management backend view state.
type orgAdminState struct {
	orgAdminOpen            *ui.Signal[bool]
	orgAdminOrgID           *ui.Signal[string]
	orgAdminPage            *ui.Signal[orgAdminPage]
	orgAdminLoading         *ui.Signal[bool]
	orgAdminErr             *ui.Signal[string]
	orgAdminForbidden       *ui.Signal[bool]
	orgAdminData            *ui.Signal[*orgAdminData]
	orgAdminMemberQuery     *ui.Signal[string]
	orgAdminMemberStatus    *ui.Signal[string]
	orgAdminMemberRole      *ui.Signal[string]
	orgAdminGroupQuery      *ui.Signal[string]
	orgAdminCollectionQuery *ui.Signal[string]
	orgAdminInviteReq       *ui.Signal[*orgInviteRequest]
	orgAdminMemberReq       *ui.Signal[*orgMemberRequest]
	orgAdminGroupReq        *ui.Signal[*orgGroupRequest]
	orgAdminAccessReq       *ui.Signal[*orgCollectionAccessRequest]
	orgAdminDeleteReq       *ui.Signal[*orgDeleteRequest]
	// orgAdminGen invalidates in-flight organization management loads when
	// the organization changes, the view closes, or the vault locks.
	orgAdminGen atomic.Uint64
	// orgAdminSettingsBusy serializes organization settings saves so rapid
	// edits can't overwrite each other or double-submit.
	orgAdminSettingsBusy *ui.Signal[bool]
}

func (s *orgAdminState) init() {
	s.orgAdminOpen = ui.NewSignal(false)
	s.orgAdminOrgID = ui.NewSignal("")
	s.orgAdminPage = ui.NewSignal(orgAdminOverview)
	s.orgAdminLoading = ui.NewSignal(false)
	s.orgAdminErr = ui.NewSignal("")
	s.orgAdminForbidden = ui.NewSignal(false)
	s.orgAdminData = ui.NewSignal[*orgAdminData](nil)
	s.orgAdminMemberQuery = ui.NewSignal("")
	s.orgAdminMemberStatus = ui.NewSignal("")
	s.orgAdminMemberRole = ui.NewSignal("")
	s.orgAdminGroupQuery = ui.NewSignal("")
	s.orgAdminCollectionQuery = ui.NewSignal("")
	s.orgAdminInviteReq = ui.NewSignal[*orgInviteRequest](nil)
	s.orgAdminMemberReq = ui.NewSignal[*orgMemberRequest](nil)
	s.orgAdminGroupReq = ui.NewSignal[*orgGroupRequest](nil)
	s.orgAdminAccessReq = ui.NewSignal[*orgCollectionAccessRequest](nil)
	s.orgAdminDeleteReq = ui.NewSignal[*orgDeleteRequest](nil)
	s.orgAdminSettingsBusy = ui.NewSignal(false)
}

// orgAdminPage is the organization management backend's active page.
type orgAdminPage int

const (
	orgAdminOverview orgAdminPage = iota
	orgAdminMembers
	orgAdminGroups
	orgAdminRoles
	orgAdminCollections
	orgAdminSettings
)

// orgAdminData is the organization management data fetched from the server
// (or synthesized for the local test vault) for the open organization.
type orgAdminData struct {
	Members          []vault.OrgMember
	Groups           []vault.OrgGroup
	Collections      []vault.CollectionDetails
	GroupsSupported  bool
	CustomRolesKnown bool
}

// orgDeleteRequest opens the delete-organization dialog for OrgID.
type orgDeleteRequest struct {
	OrgID string
}

// orgInviteRequest opens the invite dialog for OrgID.
type orgInviteRequest struct {
	OrgID string
}

// orgMemberRequest opens a member's detail dialog.
type orgMemberRequest struct {
	OrgID    string
	MemberID string
}

// orgGroupRequest opens the group editor; GroupID is empty for a new group.
type orgGroupRequest struct {
	OrgID   string
	GroupID string
}

// orgCollectionAccessRequest opens the collection access dialog.
type orgCollectionAccessRequest struct {
	OrgID        string
	CollectionID string
}

// orgAdminCanManage reports whether the signed-in user's role may open the
// organization management backend. Custom roles with management permissions
// are progressively enabled when the server exposes them.
func orgAdminCanManage(o vault.Organization) bool {
	return o.Active() && o.IsAdminOrOwner()
}

// orgAdminSession returns the session for the account whose organization is
// being managed.
func (a *app) orgAdminSession() *bitwarden.Session {
	if sl := a.activeSlot(); sl != nil && sl.Session != nil {
		return sl.Session
	}
	return a.session
}

// orgAdminVaultPeek reads the active vault without tracking.
func (a *app) orgAdminVaultPeek() vault.Vault {
	if sl := a.activeSlot(); sl != nil && sl.Session != nil {
		return sl.Vault.Peek()
	}
	return a.vault.Peek()
}

// orgAdminVault reads the active vault reactively.
func (a *app) orgAdminVault() vault.Vault {
	if sl := a.activeSlotTracked(); sl != nil && sl.Session != nil {
		return sl.Vault.Get()
	}
	return a.vault.Get()
}

// updateOrgAdminVault updates whichever vault the management view shows.
func (a *app) updateOrgAdminVault(fn func(vault.Vault) vault.Vault) {
	if sl := a.activeSlot(); sl != nil && sl.Session != nil {
		sl.Vault.Update(fn)
		return
	}
	a.vault.Update(fn)
}

// orgAdminLinkOrg returns the organization whose management backend an entry
// point should open, or empty when the user administers none.
func (a *app) orgAdminLinkOrg() string {
	v := a.displayVaultPeek()
	if vf := a.vaultFilter.Peek(); vf != "" && vf != vault.VaultPersonal {
		if o, ok := v.OrganizationByID(vf); ok && orgAdminCanManage(o) {
			return o.ID
		}
		return ""
	}
	if id := a.orgAdminOrgID.Peek(); id != "" {
		if o, ok := v.OrganizationByID(id); ok && orgAdminCanManage(o) {
			return id
		}
	}
	for _, o := range v.ActiveOrganizations() {
		if orgAdminCanManage(o) {
			return o.ID
		}
	}
	return ""
}

func (a *app) orgAdminAvailable() bool {
	return a.orgAdminLinkOrg() != ""
}

// openOrgAdmin opens the organization management backend for orgID. Only
// administrators and owners have an entry point; reaching the view with any
// other role shows the forbidden page instead of data.
func (a *app) openOrgAdmin(orgID string) {
	v := a.orgAdminVaultPeek()
	org, ok := v.OrganizationByID(orgID)
	if !ok || !org.Active() {
		return
	}
	a.closeOrgAdminDialogs()
	a.orgAdminOrgID.Set(orgID)
	a.orgAdminPage.Set(orgAdminOverview)
	a.orgAdminMemberQuery.Set("")
	a.orgAdminMemberStatus.Set("")
	a.orgAdminMemberRole.Set("")
	a.orgAdminGroupQuery.Set("")
	a.orgAdminCollectionQuery.Set("")
	a.orgAdminOpen.Set(true)
	a.loadOrgAdmin(orgID)
}

// closeOrgAdmin returns to the vault columns, leaving the vault filters and
// selection as they were.
func (a *app) closeOrgAdmin() {
	a.orgAdminGen.Add(1)
	a.closeOrgAdminDialogs()
	a.orgAdminOpen.Set(false)
	a.orgAdminLoading.Set(false)
	a.orgAdminErr.Set("")
	a.orgAdminData.Set(nil)
	a.orgAdminSettingsBusy.Set(false)
}

func (a *app) closeOrgAdminDialogs() {
	a.orgAdminInviteReq.Set(nil)
	a.orgAdminMemberReq.Set(nil)
	a.orgAdminGroupReq.Set(nil)
	a.orgAdminAccessReq.Set(nil)
	a.orgAdminDeleteReq.Set(nil)
}

// loadOrgAdmin fetches the management data for orgID, or synthesizes it from
// the local vault when there is no server session. Each call takes a fresh
// generation so a slow response from a previous organization, account, or
// locked view is discarded on arrival.
func (a *app) loadOrgAdmin(orgID string) {
	gen := a.orgAdminGen.Add(1)
	v := a.orgAdminVaultPeek()
	org, ok := v.OrganizationByID(orgID)
	if !ok {
		a.closeOrgAdmin()
		return
	}
	if !orgAdminCanManage(org) {
		a.orgAdminData.Set(nil)
		a.orgAdminLoading.Set(false)
		a.orgAdminErr.Set("")
		a.orgAdminForbidden.Set(true)
		return
	}
	a.orgAdminForbidden.Set(false)
	a.orgAdminErr.Set("")
	a.orgAdminLoading.Set(true)

	sess := a.orgAdminSession()
	if sess == nil {
		a.loadOrgAdminLocal(orgID, org)
		return
	}
	if sess.Locked() {
		a.orgAdminLoading.Set(false)
		a.orgAdminErr.Set(locales.ToastLockedBody())
		return
	}
	collections := v.CollectionsForOrg(orgID)
	go func() {
		ctx := context.Background()
		fail := func(err error, forbidden bool) {
			a.postOrgAdminLoad(gen, orgID, sess, func() {
				a.orgAdminLoading.Set(false)
				if forbidden {
					a.orgAdminForbidden.Set(true)
					return
				}
				a.orgAdminErr.Set(bitwarden.ErrorMessage(err))
			})
		}
		if err := sess.EnsureToken(ctx); err != nil {
			fail(err, bitwarden.IsAPIStatus(err, 401, 403))
			return
		}
		members, err := sess.ListOrganizationMembers(ctx, orgID)
		if err != nil {
			fail(err, bitwarden.IsAPIStatus(err, 401, 403))
			return
		}
		groupsSupported := org.UseGroups
		var groups []vault.OrgGroup
		if groupsSupported {
			var gerr error
			groups, gerr = sess.ListOrganizationGroups(ctx, orgID)
			if gerr != nil {
				switch {
				case errors.Is(gerr, bitwarden.ErrOrgGroupsUnavailable):
					groupsSupported = false
					groups = nil
				case bitwarden.IsAPIStatus(gerr, 401, 403):
					fail(gerr, true)
					return
				default:
					fail(gerr, false)
					return
				}
			}
		}
		details := make([]vault.CollectionDetails, 0, len(collections))
		for _, col := range collections {
			d, derr := sess.GetCollectionDetails(ctx, orgID, col.ID)
			if derr != nil {
				if bitwarden.IsAPIStatus(derr, 403, 404) {
					// The details route is unavailable; keep the entry
					// unloaded so the access dialog refuses to replace grants.
					d = vault.CollectionDetails{CollectionID: col.ID}
				} else {
					fail(derr, false)
					return
				}
			}
			details = append(details, d)
		}
		a.postOrgAdminLoad(gen, orgID, sess, func() {
			a.orgAdminData.Set(&orgAdminData{
				Members:         members,
				Groups:          groups,
				Collections:     details,
				GroupsSupported: groupsSupported,
			})
			a.orgAdminLoading.Set(false)
		})
	}()
}

// orgAdminLoadValid reports whether a load started for orgID with sess is
// still the view's current request and the vault is still unlocked.
func (a *app) orgAdminLoadValid(gen uint64, orgID string, sess *bitwarden.Session) bool {
	if a.orgAdminGen.Load() != gen || a.orgAdminOrgID.Peek() != orgID {
		return false
	}
	if a.orgAdminSession() != sess {
		return false
	}
	if sess != nil && sess.Locked() {
		return false
	}
	return a.locked == nil || !a.locked.Peek()
}

// postOrgAdminLoad posts fn to the window thread only while the load is
// still current.
func (a *app) postOrgAdminLoad(gen uint64, orgID string, sess *bitwarden.Session, fn func()) {
	a.post(func() {
		if !a.orgAdminLoadValid(gen, orgID, sess) {
			return
		}
		fn()
	})
}

// loadOrgAdminLocal builds the local/test vault's organization management
// data: the signed-in account as a confirmed owner, no groups, and each
// collection without grants yet.
func (a *app) loadOrgAdminLocal(orgID string, org vault.Organization) {
	self := vault.OrgMember{
		ID:             "local-me",
		OrganizationID: orgID,
		Email:          a.user.Email,
		Name:           a.user.Name,
		Type:           org.Type,
		Status:         vault.OrgStatusConfirmed,
		AccessAll:      org.IsAdminOrOwner(),
	}
	if self.Type != vault.OrgRoleOwner && self.Type != vault.OrgRoleAdmin {
		self.Type = vault.OrgRoleOwner
	}
	if self.Name == "" {
		self.Name = displayName(self.Email)
	}
	cols := a.orgAdminVaultPeek().CollectionsForOrg(orgID)
	details := make([]vault.CollectionDetails, 0, len(cols))
	for _, col := range cols {
		details = append(details, vault.CollectionDetails{CollectionID: col.ID, Loaded: true})
	}
	a.orgAdminData.Set(&orgAdminData{
		Members:         []vault.OrgMember{self},
		Groups:          nil,
		Collections:     details,
		GroupsSupported: true,
	})
	a.orgAdminLoading.Set(false)
}

// isLocalOrgAdmin reports whether mutations should be applied to the local
// test vault instead of a server session.
func (a *app) isLocalOrgAdmin() bool {
	return a.orgAdminSession() == nil
}

// mutateOrgAdminData replaces the management data copy in the window thread.
func (a *app) mutateOrgAdminData(fn func(*orgAdminData)) {
	cur := a.orgAdminData.Peek()
	if cur == nil {
		return
	}
	next := &orgAdminData{
		Members:         slices.Clone(cur.Members),
		Groups:          slices.Clone(cur.Groups),
		Collections:     slices.Clone(cur.Collections),
		GroupsSupported: cur.GroupsSupported,
	}
	fn(next)
	a.orgAdminData.Set(next)
}

// runOrgAdminWrite performs a server write on a background goroutine and
// reports failure as a toast. onOK runs on the window thread after success.
func (a *app) runOrgAdminWrite(call func(ctx context.Context, sess *bitwarden.Session) error, onOK func()) {
	a.runOrgAdminWriteError(call, onOK, nil)
}

// runOrgAdminWriteError is runOrgAdminWrite with an optional error handler on
// the window thread; when onErr is nil a toast reports the failure.
func (a *app) runOrgAdminWriteError(call func(ctx context.Context, sess *bitwarden.Session) error, onOK func(), onErr func(error)) {
	sess := a.orgAdminSession()
	if sess == nil {
		return
	}
	if !a.ensureSessionReady() {
		return
	}
	valid := func() bool {
		return a.orgAdminSession() == sess && !sess.Locked() && (a.locked == nil || !a.locked.Peek())
	}
	go func() {
		ctx := context.Background()
		if err := sess.EnsureToken(ctx); err != nil {
			a.post(func() {
				if !valid() {
					return
				}
				if onErr != nil {
					onErr(err)
					return
				}
				a.toast(locales.ToastServerError(), bitwarden.ErrorMessage(err), "error")
			})
			return
		}
		if err := call(ctx, sess); err != nil {
			a.post(func() {
				if !valid() {
					return
				}
				if onErr != nil {
					onErr(err)
					return
				}
				a.toast(locales.ToastCouldNotSave(), bitwarden.ErrorMessage(err), "error")
			})
			return
		}
		a.post(func() {
			if !valid() {
				return
			}
			if onOK != nil {
				onOK()
			}
		})
	}()
}

/* ---------- validation helpers ---------- */

var orgInviteSplit = regexp.MustCompile(`[\s,;]+`)

// parseInviteEmails splits an email list and returns trimmed addresses.
func parseInviteEmails(raw string) []string {
	var out []string
	for _, part := range orgInviteSplit.Split(raw, -1) {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// orgMemberRoleChangeError reports why changing m to newType isn't allowed:
// the last owner can't be demoted.
func orgMemberRoleChangeError(m vault.OrgMember, members []vault.OrgMember, newType int) string {
	if m.Type == vault.OrgRoleOwner && newType != vault.OrgRoleOwner {
		owners := 0
		for _, other := range members {
			if other.Type == vault.OrgRoleOwner && other.Status != vault.OrgStatusRevoked {
				owners++
			}
		}
		if owners <= 1 {
			return locales.OrgAdminLastOwner()
		}
	}
	return ""
}

// orgMemberRemoveError reports why a member can't be removed: not yourself,
// and the organization must keep an owner.
func (a *app) orgMemberRemoveError(m vault.OrgMember, members []vault.OrgMember) string {
	if m.ID == "local-me" {
		return locales.OrgAdminRemoveSelf()
	}
	if sess := a.orgAdminSession(); sess != nil {
		if (m.UserID != "" && m.UserID == sess.UserID) || (sess.Email != "" && strings.EqualFold(m.Email, sess.Email)) {
			return locales.OrgAdminRemoveSelf()
		}
	}
	if m.Type == vault.OrgRoleOwner {
		owners := 0
		for _, other := range members {
			if other.Type == vault.OrgRoleOwner && other.Status != vault.OrgStatusRevoked {
				owners++
			}
		}
		if owners <= 1 {
			return locales.OrgAdminLastOwner()
		}
	}
	return ""
}

func cloneAccess(in []vault.CollectionAccess) []vault.CollectionAccess {
	return append([]vault.CollectionAccess(nil), in...)
}

func cloneGrants(in []vault.CollectionGrant) []vault.CollectionGrant {
	return append([]vault.CollectionGrant(nil), in...)
}

func cloneStrings(in []string) []string {
	return append([]string(nil), in...)
}

/* ---------- member mutations ---------- */

// commitOrgInvite invites the email addresses in inv to orgID.
func (a *app) commitOrgInvite(orgID string, inv vault.OrgInvite) {
	if a.isLocalOrgAdmin() {
		a.mutateOrgAdminData(func(d *orgAdminData) {
			seen := make(map[string]bool, len(d.Members))
			for _, m := range d.Members {
				seen[strings.ToLower(strings.TrimSpace(m.Email))] = true
			}
			for _, email := range inv.Emails {
				email = strings.TrimSpace(email)
				if email == "" || seen[strings.ToLower(email)] {
					continue
				}
				seen[strings.ToLower(email)] = true
				d.Members = append(d.Members, vault.OrgMember{
					ID:             "local-member-" + crypto.RandomID(),
					OrganizationID: orgID,
					Email:          email,
					Name:           displayName(email),
					Type:           inv.Type,
					Status:         vault.OrgStatusInvited,
					AccessAll:      inv.AccessAll,
					GroupIDs:       cloneStrings(inv.GroupIDs),
					Collections:    cloneAccess(inv.Collections),
				})
			}
		})
		a.toast(locales.OrgAdminInvited(), "", "")
		return
	}
	a.runOrgAdminWrite(func(ctx context.Context, sess *bitwarden.Session) error {
		return sess.InviteOrganizationMembers(ctx, orgID, inv)
	}, func() {
		a.toast(locales.OrgAdminInvited(), "", "")
		a.reloadOrgAdminIfOpen(orgID)
	})
}

// commitOrgMemberUpdate saves a member's role, groups, and collection grants.
func (a *app) commitOrgMemberUpdate(orgID, memberID string, draft vault.OrgMemberDraft) {
	if d := a.orgAdminData.Peek(); d != nil {
		if m, ok := orgMemberByID(d, memberID); ok {
			if msg := orgMemberRoleChangeError(m, d.Members, draft.Type); msg != "" {
				a.toast(msg, "", "")
				return
			}
		}
	}
	if a.isLocalOrgAdmin() {
		a.mutateOrgAdminData(func(d *orgAdminData) {
			for i := range d.Members {
				if d.Members[i].ID != memberID {
					continue
				}
				m := d.Members[i]
				m.Type = draft.Type
				m.AccessAll = draft.AccessAll
				m.GroupIDs = cloneStrings(draft.GroupIDs)
				m.Collections = cloneAccess(draft.Collections)
				m.Permissions = draft.Permissions
				d.Members[i] = m
			}
		})
		a.toast(locales.OrgAdminMemberUpdated(), "", "")
		return
	}
	a.runOrgAdminWrite(func(ctx context.Context, sess *bitwarden.Session) error {
		return sess.UpdateOrganizationMember(ctx, orgID, memberID, draft)
	}, func() {
		a.toast(locales.OrgAdminMemberUpdated(), "", "")
		a.reloadOrgAdminIfOpen(orgID)
	})
}

// orgMemberAction names one of the lifecycle transitions a member row offers.
type orgMemberActionKind string

const (
	orgActionConfirm  orgMemberActionKind = "confirm"
	orgActionRevoke   orgMemberActionKind = "revoke"
	orgActionRestore  orgMemberActionKind = "restore"
	orgActionReinvite orgMemberActionKind = "reinvite"
)

func (a *app) orgMemberActionToast(kind orgMemberActionKind) string {
	switch kind {
	case orgActionConfirm:
		return locales.OrgAdminMemberConfirmed()
	case orgActionRevoke:
		return locales.OrgAdminMemberRevoked()
	case orgActionRestore:
		return locales.OrgAdminMemberRestored()
	default:
		return locales.OrgAdminInviteResent()
	}
}

func (a *app) localMemberStatus(kind orgMemberActionKind) int {
	switch kind {
	case orgActionConfirm:
		return vault.OrgStatusConfirmed
	case orgActionRevoke:
		return vault.OrgStatusRevoked
	case orgActionRestore:
		return vault.OrgStatusConfirmed
	default:
		return vault.OrgStatusInvited
	}
}

// commitOrgMemberAction confirms, revokes, restores, or re-invites memberID.
func (a *app) commitOrgMemberAction(orgID, memberID string, kind orgMemberActionKind) {
	if a.isLocalOrgAdmin() {
		status := a.localMemberStatus(kind)
		a.mutateOrgAdminData(func(d *orgAdminData) {
			for i := range d.Members {
				if d.Members[i].ID == memberID {
					d.Members[i].Status = status
				}
			}
		})
		a.toast(a.orgMemberActionToast(kind), "", "")
		return
	}
	a.runOrgAdminWrite(func(ctx context.Context, sess *bitwarden.Session) error {
		switch kind {
		case orgActionConfirm:
			return sess.ConfirmOrganizationMember(ctx, orgID, memberID)
		case orgActionRevoke:
			return sess.RevokeOrganizationMember(ctx, orgID, memberID)
		case orgActionRestore:
			return sess.RestoreOrganizationMember(ctx, orgID, memberID)
		default:
			return sess.ReinviteOrganizationMember(ctx, orgID, memberID)
		}
	}, func() {
		a.toast(a.orgMemberActionToast(kind), "", "")
		a.reloadOrgAdminIfOpen(orgID)
	})
}

// commitOrgMemberRemove removes memberID from the organization.
func (a *app) commitOrgMemberRemove(orgID, memberID string) {
	if d := a.orgAdminData.Peek(); d != nil {
		if m, ok := orgMemberByID(d, memberID); ok {
			if msg := a.orgMemberRemoveError(m, d.Members); msg != "" {
				a.toast(msg, "", "")
				return
			}
		}
	}
	if a.isLocalOrgAdmin() {
		a.mutateOrgAdminData(func(d *orgAdminData) {
			d.Members = slices.DeleteFunc(d.Members, func(m vault.OrgMember) bool { return m.ID == memberID })
			for i := range d.Groups {
				d.Groups[i].MemberIDs = slices.DeleteFunc(slices.Clone(d.Groups[i].MemberIDs), func(id string) bool { return id == memberID })
			}
		})
		a.toast(locales.OrgAdminMemberRemoved(), "", "")
		return
	}
	a.runOrgAdminWrite(func(ctx context.Context, sess *bitwarden.Session) error {
		return sess.RemoveOrganizationMember(ctx, orgID, memberID)
	}, func() {
		a.toast(locales.OrgAdminMemberRemoved(), "", "")
		a.reloadOrgAdminIfOpen(orgID)
	})
}

/* ---------- group mutations ---------- */

func (a *app) commitOrgGroupSave(orgID string, g vault.OrgGroup) {
	g.Name = strings.TrimSpace(g.Name)
	if g.Name == "" {
		return
	}
	if a.isLocalOrgAdmin() {
		a.mutateOrgAdminData(func(d *orgAdminData) {
			if g.ID == "" {
				g.ID = "local-group-" + crypto.RandomID()
				g.OrganizationID = orgID
				d.Groups = append(d.Groups, g)
				return
			}
			for i := range d.Groups {
				if d.Groups[i].ID == g.ID {
					d.Groups[i] = g
					return
				}
			}
			d.Groups = append(d.Groups, g)
		})
		a.toast(locales.OrgAdminGroupSaved(), "", "")
		return
	}
	a.runOrgAdminWriteError(func(ctx context.Context, sess *bitwarden.Session) error {
		_, err := sess.SaveOrganizationGroup(ctx, orgID, g)
		return err
	}, func() {
		a.toast(locales.OrgAdminGroupSaved(), "", "")
		a.reloadOrgAdminIfOpen(orgID)
	}, func(err error) {
		if errors.Is(err, bitwarden.ErrOrgGroupsUnavailable) {
			a.markOrgGroupsUnavailable(orgID)
			return
		}
		a.toast(locales.ToastCouldNotSave(), bitwarden.ErrorMessage(err), "error")
	})
}

func (a *app) commitOrgGroupDelete(orgID, groupID string) {
	if a.isLocalOrgAdmin() {
		a.mutateOrgAdminData(func(d *orgAdminData) {
			d.Groups = slices.DeleteFunc(d.Groups, func(g vault.OrgGroup) bool { return g.ID == groupID })
			for i := range d.Members {
				d.Members[i].GroupIDs = slices.DeleteFunc(slices.Clone(d.Members[i].GroupIDs), func(id string) bool { return id == groupID })
			}
		})
		a.toast(locales.OrgAdminGroupDeleted(), "", "")
		return
	}
	a.runOrgAdminWriteError(func(ctx context.Context, sess *bitwarden.Session) error {
		return sess.DeleteOrganizationGroup(ctx, orgID, groupID)
	}, func() {
		a.toast(locales.OrgAdminGroupDeleted(), "", "")
		a.reloadOrgAdminIfOpen(orgID)
	}, func(err error) {
		if errors.Is(err, bitwarden.ErrOrgGroupsUnavailable) {
			a.markOrgGroupsUnavailable(orgID)
			return
		}
		a.toast(locales.ToastCouldNotSave(), bitwarden.ErrorMessage(err), "error")
	})
}

/* ---------- collection access ---------- */

func (a *app) commitOrgCollectionAccess(orgID, colID string, users, groups []vault.CollectionGrant) {
	if a.isLocalOrgAdmin() {
		a.mutateOrgAdminData(func(d *orgAdminData) {
			detail := vault.CollectionDetails{CollectionID: colID, Users: cloneGrants(users), Groups: cloneGrants(groups), Loaded: true}
			replaced := false
			for i := range d.Collections {
				if d.Collections[i].CollectionID == colID {
					d.Collections[i] = detail
					replaced = true
					break
				}
			}
			if !replaced {
				d.Collections = append(d.Collections, detail)
			}
		})
		a.toast(locales.OrgAdminAccessSaved(), "", "")
		return
	}
	a.runOrgAdminWrite(func(ctx context.Context, sess *bitwarden.Session) error {
		return sess.UpdateCollectionGrants(ctx, orgID, colID, users, groups)
	}, func() {
		a.toast(locales.OrgAdminAccessSaved(), "", "")
		a.reloadOrgAdminIfOpen(orgID)
	})
}

/* ---------- organization settings ---------- */

func (a *app) commitOrgSettings(orgID, name string, limits vault.OrgLimits) {
	name = strings.TrimSpace(name)
	if name == "" || a.orgAdminSettingsBusy.Peek() {
		return
	}
	if a.isLocalOrgAdmin() {
		a.updateOrgAdminVault(func(v vault.Vault) vault.Vault {
			return v.UpdateOrganization(orgID, name, limits)
		})
		a.toast(locales.OrgAdminSettingsSaved(), "", "")
		return
	}
	if sess := a.orgAdminSession(); sess == nil || sess.Locked() {
		return
	}
	a.orgAdminSettingsBusy.Set(true)
	a.runOrgAdminWriteError(func(ctx context.Context, sess *bitwarden.Session) error {
		return sess.UpdateOrganizationSettings(ctx, orgID, name, limits)
	}, func() {
		a.orgAdminSettingsBusy.Set(false)
		a.updateOrgAdminVault(func(v vault.Vault) vault.Vault {
			return v.UpdateOrganization(orgID, name, limits)
		})
		a.toast(locales.OrgAdminSettingsSaved(), "", "")
		a.beginSyncQuiet()
	}, func(err error) {
		a.orgAdminSettingsBusy.Set(false)
		a.toast(locales.ToastCouldNotSave(), bitwarden.ErrorMessage(err), "error")
		a.reloadOrgAdminIfOpen(orgID)
	})
}

// requestOrgDelete validates the typed organization name and master
// password, then deletes the organization. onErr and onOK are called on the
// window thread.
func (a *app) requestOrgDelete(orgID, confirmName, masterPassword string, onErr func(string), onOK func()) {
	org, ok := a.orgAdminVaultPeek().OrganizationByID(orgID)
	if !ok {
		return
	}
	if !org.IsAdminOrOwner() || org.Type != vault.OrgRoleOwner {
		onErr(locales.OrgAdminOwnerOnly())
		return
	}
	if strings.TrimSpace(confirmName) != org.Name {
		onErr(locales.OrgAdminDeleteNameMismatch())
		return
	}
	if strings.TrimSpace(masterPassword) == "" {
		onErr(locales.OrgAdminDeleteMasterRequired())
		return
	}
	if a.isLocalOrgAdmin() {
		a.applyOrgDelete(orgID)
		onOK()
		return
	}
	sess := a.orgAdminSession()
	if sess == nil {
		return
	}
	go func() {
		ctx := context.Background()
		if err := sess.EnsureToken(ctx); err != nil {
			a.post(func() { onErr(locales.OrgAdminDeleteOrgFailed(bitwarden.ErrorMessage(err))) })
			return
		}
		if err := sess.DeleteOrganization(ctx, orgID, masterPassword); err != nil {
			a.post(func() { onErr(locales.OrgAdminDeleteOrgFailed(bitwarden.ErrorMessage(err))) })
			return
		}
		a.post(func() {
			a.applyOrgDelete(orgID)
			onOK()
		})
	}()
}

func (a *app) applyOrgDelete(orgID string) {
	a.updateOrgAdminVault(func(v vault.Vault) vault.Vault {
		return v.RemoveOrganization(orgID)
	})
	if a.vaultFilter.Peek() == orgID {
		a.vaultFilter.Set("")
		a.collection.Set("")
		a.folder.Set("")
	}
	if id := a.collection.Peek(); id != "" {
		if _, ok := a.orgAdminVaultPeek().CollectionByID(id); !ok {
			a.collection.Set("")
		}
	}
	a.closeOrgAdmin()
	if a.orgAdminSession() != nil {
		a.beginSyncQuiet()
	}
}

// newAccessSignal is a signal of collection access grants that notifies when
// the list changes.
func newAccessSignal(initial []vault.CollectionAccess) *ui.Signal[[]vault.CollectionAccess] {
	return ui.NewSignalFunc(initial, slices.Equal)
}

// newGrantSignal is a signal of collection grants that notifies when the list
// changes.
func newGrantSignal(initial []vault.CollectionGrant) *ui.Signal[[]vault.CollectionGrant] {
	return ui.NewSignalFunc(initial, slices.Equal)
}

// resetOrgAdminUI closes the organization management backend and drops the
// member, group, and collection-access data it fetched, as locking, signing
// out, or switching accounts must.
func (a *app) resetOrgAdminUI() {
	a.orgAdminGen.Add(1)
	a.closeOrgAdminDialogs()
	a.orgAdminOpen.Set(false)
	a.orgAdminOrgID.Set("")
	a.orgAdminPage.Set(orgAdminOverview)
	a.orgAdminSettingsBusy.Set(false)
	a.orgAdminLoading.Set(false)
	a.orgAdminErr.Set("")
	a.orgAdminForbidden.Set(false)
	a.orgAdminData.Set(nil)
	a.orgAdminMemberQuery.Set("")
	a.orgAdminMemberStatus.Set("")
	a.orgAdminMemberRole.Set("")
	a.orgAdminGroupQuery.Set("")
	a.orgAdminCollectionQuery.Set("")
}

// markOrgGroupsUnavailable degrades the organization management data when
// the server reports that user groups are disabled.
func (a *app) markOrgGroupsUnavailable(orgID string) {
	if a.orgAdminOpen.Peek() && a.orgAdminOrgID.Peek() != orgID {
		return
	}
	a.mutateOrgAdminData(func(d *orgAdminData) {
		d.GroupsSupported = false
		d.Groups = nil
	})
}

// reloadOrgAdminIfOpen refreshes the management data after the collection
// tree changed, so a newly created collection gets its loaded details state.
func (a *app) reloadOrgAdminIfOpen(orgID string) {
	if a.orgAdminOpen.Peek() && a.orgAdminOrgID.Peek() == orgID {
		a.loadOrgAdmin(orgID)
	}
}
