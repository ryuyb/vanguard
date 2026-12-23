package bitwarden

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// TestRemoteOrganizationAdmin covers the organization management endpoints
// (members list, invitation, accept -> confirm -> update -> revoke -> restore
// -> remove, groups CRUD, collection access grants, settings update, and
// organization deletion) against a real Vaultwarden server. It reuses the
// account's existing organization when there is one, or creates and deletes a
// fresh one on an empty server, and removes every object it creates.
func TestRemoteOrganizationAdmin(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()
	sess, masterPassword := e2eAccount(t, server)
	ensure := func() {
		t.Helper()
		if err := sess.EnsureToken(ctx); err != nil {
			t.Fatalf("ensure token: %v", err)
		}
	}
	ensure()

	v, err := sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	var org vault.Organization
	found := false
	for _, o := range v.ActiveOrganizations() {
		if o.IsAdminOrOwner() && sess.HasOrgKey(o.ID) {
			org, found = o, true
			break
		}
	}
	createdOrg := !found
	if createdOrg {
		org = createOrgForTest(t, ctx, sess, masterPassword)
		defer func() {
			if err := sess.EnsureToken(ctx); err != nil {
				t.Errorf("cleanup ensure token: %v", err)
				return
			}
			if err := sess.DeleteOrganization(ctx, org.ID, masterPassword); err != nil {
				t.Errorf("cleanup DeleteOrganization %s: %v", org.ID, err)
			}
		}()
	}
	orgID := org.ID
	t.Logf("organization %q (%s)", org.Name, orgID)

	// --- Members list ---

	members, err := sess.ListOrganizationMembers(ctx, orgID)
	if err != nil {
		t.Fatalf("ListOrganizationMembers: %v", err)
	}
	if len(members) == 0 {
		t.Fatal("ListOrganizationMembers returned no members")
	}
	selfID := ""
	for _, m := range members {
		if m.Email == sess.Email || m.UserID == sess.UserID || m.Type == vault.OrgRoleOwner {
			selfID = m.ID
			if m.Status != vault.OrgStatusConfirmed {
				t.Logf("self member status = %d", m.Status)
			}
		}
	}
	if selfID == "" {
		t.Logf("members = %+v (could not identify self; continuing)", members)
	}
	t.Logf("listed %d members", len(members))

	// --- Organization settings round trip (restored at the end) ---

	ensure()
	originalLimits := org.Limits()
	newName := "Vanguard E2E Admin " + crypto.RandomID()[:8]
	newLimits := originalLimits
	newLimits.LimitItemDeletion = !originalLimits.LimitItemDeletion
	if err := sess.UpdateOrganizationSettings(ctx, orgID, newName, newLimits); err != nil {
		t.Fatalf("UpdateOrganizationSettings: %v", err)
	}
	if !createdOrg {
		t.Cleanup(func() {
			if err := sess.EnsureToken(ctx); err != nil {
				t.Logf("restore organization settings: ensure token: %v", err)
				return
			}
			if err := sess.UpdateOrganizationSettings(ctx, orgID, org.Name, originalLimits); err != nil {
				t.Logf("restore organization settings: %v", err)
			}
		})
	}
	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after settings update: %v", err)
	}
	updatedOrg, ok := v.OrganizationByID(orgID)
	if !ok || updatedOrg.Name != newName {
		t.Fatalf("organization after rename = %+v (ok=%v), want name %q", updatedOrg, ok, newName)
	}
	org = updatedOrg
	if updatedOrg.LimitItemDeletion != newLimits.LimitItemDeletion {
		t.Logf("LimitItemDeletion = %v, requested %v (server may not apply this restriction)", updatedOrg.LimitItemDeletion, newLimits.LimitItemDeletion)
	}

	// --- User groups ---

	ensure()
	var groupID string
	groupEnabled := org.UseGroups
	if !groupEnabled {
		if os.Getenv("VANGUARD_E2E_EXPECT_GROUPS") == "true" {
			t.Fatalf("organization groups are disabled on this server, but the integration matrix expects them enabled")
		}
		t.Logf("groups disabled on this server")
	}
	if groupEnabled {
		_, gerr := sess.ListOrganizationGroups(ctx, orgID)
		switch {
		case errors.Is(gerr, ErrOrgGroupsUnavailable):
			t.Logf("groups unavailable on this server: %v", gerr)
			groupEnabled = false
		case gerr != nil:
			t.Fatalf("ListOrganizationGroups: %v", gerr)
		}
	}
	if groupEnabled {
		group, err := sess.SaveOrganizationGroup(ctx, orgID, vault.OrgGroup{
			Name:      "Vanguard E2E Group " + crypto.RandomID()[:8],
			MemberIDs: nonNilStrings([]string{selfID}),
		})
		switch {
		case errors.Is(err, ErrOrgGroupsUnavailable):
			t.Logf("groups unavailable on create: %v", err)
			groupEnabled = false
		case err != nil:
			t.Fatalf("SaveOrganizationGroup(create): %v", err)
		}
		if groupEnabled {
			groupID = group.ID
			if groupID == "" {
				t.Fatal("SaveOrganizationGroup returned no id")
			}
			defer func() {
				if groupID == "" {
					return
				}
				if err := sess.DeleteOrganizationGroup(ctx, orgID, groupID); err != nil {
					t.Logf("cleanup DeleteOrganizationGroup %s: %v", groupID, err)
				}
			}()
			group.Name = "Vanguard E2E Group Renamed"
			updatedGroup, err := sess.SaveOrganizationGroup(ctx, orgID, group)
			if err != nil {
				t.Fatalf("SaveOrganizationGroup(update): %v", err)
			}
			if updatedGroup.ID != groupID {
				t.Fatalf("updated group id = %q, want %q", updatedGroup.ID, groupID)
			}
			groups, err := sess.ListOrganizationGroups(ctx, orgID)
			if err != nil {
				t.Fatalf("ListOrganizationGroups(after create): %v", err)
			}
			foundGroup := false
			for _, g := range groups {
				if g.ID == groupID && g.Name == "Vanguard E2E Group Renamed" {
					foundGroup = true
					if len(g.MemberIDs) != 1 || g.MemberIDs[0] != selfID {
						t.Fatalf("group members after update = %v, want [%s]", g.MemberIDs, selfID)
					}
				}
			}
			if !foundGroup {
				t.Fatalf("created group %s not found in list: %+v", groupID, groups)
			}
			if err := sess.DeleteOrganizationGroup(ctx, orgID, groupID); err != nil {
				t.Fatalf("DeleteOrganizationGroup: %v", err)
			}
			groups, err = sess.ListOrganizationGroups(ctx, orgID)
			if err != nil {
				t.Fatalf("ListOrganizationGroups(after delete): %v", err)
			}
			for _, g := range groups {
				if g.ID == groupID {
					t.Fatalf("deleted group %s still listed: %+v", groupID, groups)
				}
			}
			groupID = ""
			t.Logf("group CRUD ok")
		}
	}

	// --- Collection access grants ---

	ensure()
	col, err := sess.CreateCollection(ctx, orgID, "Vanguard E2E Admin/Ops")
	if err != nil {
		t.Fatalf("CreateCollection(admin): %v", err)
	}
	defer func() {
		if err := sess.DeleteCollection(ctx, orgID, col.ID); err != nil {
			t.Logf("cleanup DeleteCollection %s: %v", col.ID, err)
		}
	}()
	details, err := sess.GetCollectionDetails(ctx, orgID, col.ID)
	if err != nil {
		t.Fatalf("GetCollectionDetails: %v", err)
	}
	t.Logf("collection %s initial grants: users=%d groups=%d", col.ID, len(details.Users), len(details.Groups))

	if groupID != "" {
		if err := sess.UpdateCollectionGrants(ctx, orgID, col.ID,
			details.Users,
			append(details.Groups, vault.CollectionGrant{ID: groupID, ReadOnly: false, HidePasswords: true}),
		); err != nil {
			t.Fatalf("UpdateCollectionGrants(add group): %v", err)
		}
		after, err := sess.GetCollectionDetails(ctx, orgID, col.ID)
		if err != nil {
			t.Fatalf("GetCollectionDetails(after grant): %v", err)
		}
		foundGrant := false
		for _, g := range after.Groups {
			if g.ID == groupID {
				foundGrant = true
				if g.ReadOnly || !g.HidePasswords {
					t.Fatalf("group grant = %+v, want edit with hidden passwords", g)
				}
			}
		}
		if !foundGrant {
			t.Fatalf("group grant %s missing after update: %+v", groupID, after.Groups)
		}
		// Remove the grant again.
		if err := sess.UpdateCollectionGrants(ctx, orgID, col.ID, details.Users, details.Groups); err != nil {
			t.Fatalf("UpdateCollectionGrants(remove group): %v", err)
		}
	}

	// --- Invitation (email delivery is disabled in the container) ---

	ensure()
	inviteEmail := "vanguard-e2e-invite-" + crypto.RandomID() + "@example.com"
	err = sess.InviteOrganizationMembers(ctx, orgID, vault.OrgInvite{
		Emails:      []string{inviteEmail},
		Type:        vault.OrgRoleUser,
		AccessAll:   false,
		Collections: []vault.CollectionAccess{{CollectionID: col.ID, ReadOnly: true}},
	})
	if err != nil {
		if IsAPIStatus(err, 404, 405) {
			t.Fatalf("InviteOrganizationMembers route missing: %v", err)
		}
		// Containers have no SMTP; a server may refuse the invitation email.
		t.Logf("InviteOrganizationMembers: %v", err)
	} else {
		members, err = sess.ListOrganizationMembers(ctx, orgID)
		if err != nil {
			t.Fatalf("ListOrganizationMembers(after invite): %v", err)
		}
		invitedID := ""
		for _, m := range members {
			if strings.EqualFold(m.Email, inviteEmail) {
				invitedID = m.ID
				if m.Status != vault.OrgStatusInvited && m.Status != vault.OrgStatusAccepted {
					t.Fatalf("invited member status = %d", m.Status)
				}
				if acc, ok := m.AccessFor(col.ID); !ok || !acc.ReadOnly {
					t.Fatalf("invited member collection grants = %+v, want view-only on %s", m.Collections, col.ID)
				}
			}
		}
		if invitedID == "" {
			t.Logf("invitation not listed after invite (server may still deliver by email)")
		} else {
			t.Logf("invited member %s added to collection %s", invitedID, col.ID)
			if err := sess.ReinviteOrganizationMember(ctx, orgID, invitedID); err != nil {
				if IsAPIStatus(err, 404, 405) {
					t.Fatalf("ReinviteOrganizationMember route missing: %v", err)
				}
				// Vaultwarden 1.30.5 requires SMTP for a reinvite; the
				// container has none, but the route itself was reached.
				t.Logf("ReinviteOrganizationMember refused without SMTP: %v", err)
			}
			// The invitation's collection grant is visible in details, and
			// updating it persists the new permission flags.
			afterInvite, err := sess.GetCollectionDetails(ctx, orgID, col.ID)
			if err != nil {
				t.Fatalf("GetCollectionDetails(after invite): %v", err)
			}
			if g, ok := afterInvite.GrantForUser(invitedID); !ok || !g.ReadOnly || g.HidePasswords || g.Manage {
				t.Fatalf("invited grant = %+v (ok=%v), want view-only", g, ok)
			}
			changed := []vault.CollectionGrant{{ID: invitedID, ReadOnly: false, HidePasswords: true, Manage: false}}
			if err := sess.UpdateCollectionGrants(ctx, orgID, col.ID, changed, afterInvite.Groups); err != nil {
				t.Fatalf("UpdateCollectionGrants(invited): %v", err)
			}
			afterUpdate, err := sess.GetCollectionDetails(ctx, orgID, col.ID)
			if err != nil {
				t.Fatalf("GetCollectionDetails(after update): %v", err)
			}
			if g, ok := afterUpdate.GrantForUser(invitedID); !ok || g.ReadOnly || !g.HidePasswords {
				t.Fatalf("updated grant = %+v (ok=%v), want edit with hidden passwords", g, ok)
			}
			if err := sess.RemoveOrganizationMember(ctx, orgID, invitedID); err != nil {
				t.Logf("cleanup RemoveOrganizationMember %s: %v", invitedID, err)
			}
		}
	}

	// --- Existing account: accept -> confirm -> update -> revoke -> restore -> remove ---

	memberEmail := "vanguard-e2e-member-" + crypto.RandomID() + "@example.com"
	memberSess, err := RegisterAccount(ctx, server, "Vanguard E2E Member", memberEmail, e2ePassword, "vanguard e2e")
	if err != nil {
		t.Fatalf("register member account: %v", err)
	}
	defer func() {
		if err := memberSess.DeleteAccount(ctx, e2ePassword); err != nil {
			t.Logf("cleanup DeleteAccount %s: %v", memberEmail, err)
		}
	}()
	ensure()
	if err := sess.InviteOrganizationMembers(ctx, orgID, vault.OrgInvite{
		Emails:      []string{memberEmail},
		Type:        vault.OrgRoleUser,
		AccessAll:   false,
		Collections: []vault.CollectionAccess{{CollectionID: col.ID, ReadOnly: true}},
	}); err != nil {
		t.Fatalf("InviteOrganizationMembers(existing account): %v", err)
	}
	findMember := func(t *testing.T, email string) vault.OrgMember {
		t.Helper()
		list, err := sess.ListOrganizationMembers(ctx, orgID)
		if err != nil {
			t.Fatalf("ListOrganizationMembers(%s): %v", email, err)
		}
		for _, m := range list {
			if strings.EqualFold(m.Email, email) {
				return m
			}
		}
		t.Fatalf("member %s not found in %+v", email, list)
		return vault.OrgMember{}
	}
	// An existing account with a master password is automatically accepted when mail is disabled.
	member := findMember(t, memberEmail)
	if member.Status != vault.OrgStatusAccepted {
		t.Fatalf("existing account invite status = %d, want accepted (%d)", member.Status, vault.OrgStatusAccepted)
	}
	if acc, ok := member.AccessFor(col.ID); !ok || !acc.ReadOnly {
		t.Fatalf("existing member collection grants = %+v, want view-only on %s", member.Collections, col.ID)
	}
	if err := sess.ConfirmOrganizationMember(ctx, orgID, member.ID); err != nil {
		t.Fatalf("ConfirmOrganizationMember: %v", err)
	}
	member = findMember(t, memberEmail)
	if member.Status != vault.OrgStatusConfirmed {
		t.Fatalf("confirmed member status = %d, want confirmed", member.Status)
	}

	// Update role and collection grants through the member edit endpoint.
	if err := sess.UpdateOrganizationMember(ctx, orgID, member.ID, vault.OrgMemberDraft{
		Type: vault.OrgRoleAdmin,
	}); err != nil {
		t.Fatalf("UpdateOrganizationMember(role): %v", err)
	}
	member = findMember(t, memberEmail)
	if member.Type != vault.OrgRoleAdmin {
		t.Fatalf("updated member type = %d, want admin (%d)", member.Type, vault.OrgRoleAdmin)
	}
	if err := sess.UpdateOrganizationMember(ctx, orgID, member.ID, vault.OrgMemberDraft{
		Type:        vault.OrgRoleUser,
		AccessAll:   false,
		Collections: []vault.CollectionAccess{{CollectionID: col.ID, ReadOnly: false}},
	}); err != nil {
		t.Fatalf("UpdateOrganizationMember(grants): %v", err)
	}
	member = findMember(t, memberEmail)
	if member.Type != vault.OrgRoleUser {
		t.Fatalf("updated member type = %d, want user (%d)", member.Type, vault.OrgRoleUser)
	}
	if acc, ok := member.AccessFor(col.ID); !ok || acc.ReadOnly {
		t.Fatalf("updated member collection grants = %+v, want edit on %s", member.Collections, col.ID)
	}

	if err := sess.RevokeOrganizationMember(ctx, orgID, member.ID); err != nil {
		t.Fatalf("RevokeOrganizationMember: %v", err)
	}
	member = findMember(t, memberEmail)
	if member.Status != vault.OrgStatusRevoked {
		t.Fatalf("revoked member status = %d, want revoked (%d)", member.Status, vault.OrgStatusRevoked)
	}
	if err := sess.RestoreOrganizationMember(ctx, orgID, member.ID); err != nil {
		t.Fatalf("RestoreOrganizationMember: %v", err)
	}
	member = findMember(t, memberEmail)
	if member.Status < vault.OrgStatusAccepted {
		t.Fatalf("restored member status = %d, want active", member.Status)
	}
	if err := sess.RemoveOrganizationMember(ctx, orgID, member.ID); err != nil {
		t.Fatalf("RemoveOrganizationMember: %v", err)
	}
	remaining, err := sess.ListOrganizationMembers(ctx, orgID)
	if err != nil {
		t.Fatalf("ListOrganizationMembers(after remove): %v", err)
	}
	for _, m := range remaining {
		if strings.EqualFold(m.Email, memberEmail) {
			t.Fatalf("removed member %s still listed: %+v", memberEmail, remaining)
		}
	}
	t.Logf("member lifecycle ok for %s", memberEmail)
}
