package vault

import "slices"

// CollectionAccess is one collection grant held by an organization member or
// user group: read-only means view items only, manage allows editing collection
// access, and HidePasswords conceals item secrets even when editing is allowed
// (matching Bitwarden's hidePasswords flag).
type CollectionAccess struct {
	CollectionID  string
	ReadOnly      bool
	HidePasswords bool
	Manage        bool
}

// CanEditItems reports whether the grant allows editing items in the
// collection. Manage implies edit access.
func (a CollectionAccess) CanEditItems() bool {
	return a.Manage || !a.ReadOnly
}

// OrgMember is a person's membership in one organization, as the
// organization management endpoints report it.
type OrgMember struct {
	ID             string
	OrganizationID string
	UserID         string
	Email          string
	Name           string
	Type           int
	Status         int
	AccessAll      bool
	ExternalID     string
	Permissions    OrgPermissions
	GroupIDs       []string
	Collections    []CollectionAccess
}

// Confirmed reports whether the member accepted the invitation and an
// administrator confirmed them, so the organization key was delivered.
func (m OrgMember) Confirmed() bool {
	return m.Status == OrgStatusConfirmed
}

// Owner reports whether the member is an organization owner.
func (m OrgMember) Owner() bool { return m.Type == OrgRoleOwner }

// AccessFor returns the member's direct access to collectionID.
func (m OrgMember) AccessFor(collectionID string) (CollectionAccess, bool) {
	for _, a := range m.Collections {
		if a.CollectionID == collectionID {
			return a, true
		}
	}
	return CollectionAccess{}, false
}

// InGroup reports whether the member belongs to groupID.
func (m OrgMember) InGroup(groupID string) bool {
	return slices.Contains(m.GroupIDs, groupID)
}

// OrgGroup is a user group in an organization: a set of members that shares
// collection access. Group access is merged with each member's direct grants.
type OrgGroup struct {
	ID             string
	OrganizationID string
	Name           string
	AccessAll      bool
	ExternalID     string
	MemberIDs      []string
	Collections    []CollectionAccess
}

// HasMember reports whether the group contains memberID (the organization
// user ID).
func (g OrgGroup) HasMember(memberID string) bool {
	return slices.Contains(g.MemberIDs, memberID)
}

// AccessFor returns the group's access to collectionID.
func (g OrgGroup) AccessFor(collectionID string) (CollectionAccess, bool) {
	for _, a := range g.Collections {
		if a.CollectionID == collectionID {
			return a, true
		}
	}
	return CollectionAccess{}, false
}

// CollectionGrant is one user's or group's access grant on a collection.
// ID is an organization user ID for user grants and a group ID for group
// grants.
type CollectionGrant struct {
	ID            string
	ReadOnly      bool
	HidePasswords bool
	Manage        bool
}

// CanEditItems reports whether the grant allows editing items.
func (g CollectionGrant) CanEditItems() bool { return g.Manage || !g.ReadOnly }

// CollectionDetails is the access configuration of one collection: which
// members and groups can view, edit, or manage it.
type CollectionDetails struct {
	CollectionID string
	Users        []CollectionGrant
	Groups       []CollectionGrant
}

// GrantForUser returns the grant held by organization user id.
func (d CollectionDetails) GrantForUser(id string) (CollectionGrant, bool) {
	return grantFor(d.Users, id)
}

// GrantForGroup returns the grant held by group id.
func (d CollectionDetails) GrantForGroup(id string) (CollectionGrant, bool) {
	return grantFor(d.Groups, id)
}

func grantFor(grants []CollectionGrant, id string) (CollectionGrant, bool) {
	for _, g := range grants {
		if g.ID == id {
			return g, true
		}
	}
	return CollectionGrant{}, false
}

// EffectiveAccess is the merged access a member has to a collection through
// direct grants and group membership. Bitwarden takes the union of member and
// group permissions, with hidePasswords taking precedence over edit access.
func EffectiveAccess(m OrgMember, groups []OrgGroup, collectionID string) (CollectionAccess, bool) {
	var out CollectionAccess
	found := false
	if a, ok := m.AccessFor(collectionID); ok {
		out = a
		found = true
	}
	for _, g := range groups {
		if !g.HasMember(m.ID) {
			continue
		}
		a, ok := g.AccessFor(collectionID)
		if !ok {
			continue
		}
		if !found {
			out = a
			found = true
			continue
		}
		out.ReadOnly = out.ReadOnly && a.ReadOnly
		out.Manage = out.Manage || a.Manage
		out.HidePasswords = out.HidePasswords || a.HidePasswords
	}
	if out.Manage {
		out.ReadOnly = false
	}
	if out.HidePasswords {
		out.ReadOnly = true
	}
	return out, found
}

// OrgInvite is a batch invitation to an organization.
type OrgInvite struct {
	Emails      []string
	Type        int
	AccessAll   bool
	Collections []CollectionAccess
	GroupIDs    []string
	Permissions OrgPermissions
}

// OrgMemberDraft is the editable state of one organization member.
type OrgMemberDraft struct {
	Type        int
	AccessAll   bool
	Collections []CollectionAccess
	GroupIDs    []string
	Permissions OrgPermissions
}

// OrgLimits are the organization-wide collection and item restrictions an
// owner can configure.
type OrgLimits struct {
	LimitCollectionCreation              bool
	LimitCollectionDeletion              bool
	LimitItemDeletion                    bool
	AllowAdminAccessToAllCollectionItems bool
}

// Limits returns o's configured restrictions.
func (o Organization) Limits() OrgLimits {
	return OrgLimits{
		LimitCollectionCreation:              o.LimitCollectionCreation,
		LimitCollectionDeletion:              o.LimitCollectionDeletion,
		LimitItemDeletion:                    o.LimitItemDeletion,
		AllowAdminAccessToAllCollectionItems: o.AllowAdminAccessToAllCollectionItems,
	}
}

// UpdateOrganization returns the vault with orgID's name and limits changed.
func (v Vault) UpdateOrganization(orgID, name string, limits OrgLimits) Vault {
	orgs := slices.Clone(v.Organizations)
	for i := range orgs {
		if orgs[i].ID != orgID {
			continue
		}
		if name != "" {
			orgs[i].Name = name
		}
		orgs[i].LimitCollectionCreation = limits.LimitCollectionCreation
		orgs[i].LimitCollectionDeletion = limits.LimitCollectionDeletion
		orgs[i].LimitItemDeletion = limits.LimitItemDeletion
		orgs[i].AllowAdminAccessToAllCollectionItems = limits.AllowAdminAccessToAllCollectionItems
		break
	}
	v.Organizations = orgs
	return v
}

// RemoveOrganization returns the vault without orgID, its collections, and
// its organization ciphers, clearing the active collection filter when it
// pointed into the removed organization.
func (v Vault) RemoveOrganization(orgID string) Vault {
	v.Organizations = slices.DeleteFunc(slices.Clone(v.Organizations), func(o Organization) bool {
		return o.ID == orgID
	})
	v.Collections = slices.DeleteFunc(slices.Clone(v.Collections), func(c Collection) bool {
		return c.OrganizationID == orgID
	})
	v.Ciphers = slices.DeleteFunc(slices.Clone(v.Ciphers), func(c Cipher) bool {
		return c.OrganizationID == orgID
	})
	return v
}
