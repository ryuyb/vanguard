package bitwarden

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// ErrOrgGroupsUnavailable reports that the server does not offer
// organization user groups to this account (403 for a plan that lacks them,
// or 404 on an old server). Organization management degrades to members,
// collections, and settings.
var ErrOrgGroupsUnavailable = errors.New("organization groups are not available on this server")

// groupsUnavailable reports whether err means the server does not offer
// organization groups: a missing route, a plan/feature refusal, or
// Vaultwarden's "Group support is disabled" answer. A plain permission 403 is
// not swallowed so role changes still surface as authorization failures.
func groupsUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if IsAPIStatus(err, http.StatusNotFound, http.StatusMethodNotAllowed) {
		return true
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "group support is disabled") ||
		strings.Contains(msg, "groups support is disabled") ||
		strings.Contains(msg, "groups are not enabled") ||
		strings.Contains(msg, "groups are not available") ||
		strings.Contains(msg, "does not support groups") {
		return true
	}
	return IsAPIStatus(err, http.StatusForbidden) &&
		(strings.Contains(msg, "group") || strings.Contains(msg, "plan") || strings.Contains(msg, "upgrade"))
}

// IsAPIStatus reports whether err is a server API error with one of statuses.
func IsAPIStatus(err error, statuses ...int) bool {
	var ae *APIError
	if !errors.As(err, &ae) {
		return false
	}
	return slices.Contains(statuses, ae.Status)
}

func orgPath(orgID string) string {
	return "/organizations/" + orgID
}

/* ---------- tolerant JSON readers: Vaultwarden casing differs by version ---------- */

func jsonMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// jsonField reads key from m, accepting any casing the server used.
func jsonField(m map[string]any, key string) any {
	if m == nil {
		return nil
	}
	if v, ok := m[key]; ok {
		return v
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			return v
		}
	}
	return nil
}

func jsonString(v any) string {
	s, _ := v.(string)
	return s
}

func jsonBool(v any) bool {
	b, _ := v.(bool)
	return b
}

func jsonInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case float32:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	}
	return 0
}

func jsonSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func mapString(m map[string]any, key string) string {
	return jsonString(jsonField(m, key))
}

func mapBool(m map[string]any, key string) bool {
	return jsonBool(jsonField(m, key))
}

func mapInt(m map[string]any, key string) int {
	return jsonInt(jsonField(m, key))
}

func parseJSONList(v any) ([]map[string]any, error) {
	if v == nil {
		return nil, nil
	}
	if arr, ok := v.([]any); ok {
		out := make([]map[string]any, 0, len(arr))
		for _, item := range arr {
			if m := jsonMap(item); m != nil {
				out = append(out, m)
			}
		}
		return out, nil
	}
	if m := jsonMap(v); m != nil {
		for _, key := range []string{"data", "items", "users", "groups"} {
			if arr, ok := jsonField(m, key).([]any); ok {
				return parseJSONList(arr)
			}
		}
	}
	return nil, fmt.Errorf("unexpected organization list answer")
}

func parseOrgPermissions(m map[string]any) vault.OrgPermissions {
	pm := jsonMap(jsonField(m, "permissions"))
	return vault.OrgPermissions{
		CreateNewCollections:      mapBool(pm, "createNewCollections"),
		EditAnyCollection:         mapBool(pm, "editAnyCollection"),
		DeleteAnyCollection:       mapBool(pm, "deleteAnyCollection"),
		EditAssignedCollections:   mapBool(pm, "editAssignedCollections"),
		DeleteAssignedCollections: mapBool(pm, "deleteAssignedCollections"),
	}
}

func parseCollectionAccessList(v any) []vault.CollectionAccess {
	var out []vault.CollectionAccess
	for _, item := range jsonSlice(v) {
		m := jsonMap(item)
		if m == nil {
			continue
		}
		cid := mapString(m, "collectionId")
		if cid == "" {
			cid = mapString(m, "id")
		}
		if cid == "" {
			continue
		}
		out = append(out, vault.CollectionAccess{
			CollectionID:  cid,
			ReadOnly:      mapBool(m, "readOnly"),
			HidePasswords: mapBool(m, "hidePasswords"),
			Manage:        mapBool(m, "manage"),
		})
	}
	return out
}

func parseIDList(v any, keys ...string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, item := range jsonSlice(v) {
		if s, ok := item.(string); ok {
			add(s)
			continue
		}
		m := jsonMap(item)
		if m == nil {
			continue
		}
		for _, k := range keys {
			if id := mapString(m, k); id != "" {
				add(id)
				break
			}
		}
	}
	return out
}

func parseGroupIDs(v any) []string {
	return parseIDList(v, "groupId", "groupID", "id")
}

func parseUserIDs(v any) []string {
	return parseIDList(v, "organizationUserId", "organizationUserID", "userId", "userID", "id")
}

func parseCollectionGrants(v any) []vault.CollectionGrant {
	var out []vault.CollectionGrant
	for _, item := range jsonSlice(v) {
		m := jsonMap(item)
		if m == nil {
			continue
		}
		id := mapString(m, "organizationUserId")
		if id == "" {
			id = mapString(m, "organizationUserID")
		}
		if id == "" {
			id = mapString(m, "userId")
		}
		if id == "" {
			id = mapString(m, "groupId")
		}
		if id == "" {
			id = mapString(m, "groupID")
		}
		if id == "" {
			id = mapString(m, "id")
		}
		if id == "" {
			continue
		}
		out = append(out, vault.CollectionGrant{
			ID:            id,
			ReadOnly:      mapBool(m, "readOnly"),
			HidePasswords: mapBool(m, "hidePasswords"),
			Manage:        mapBool(m, "manage"),
		})
	}
	return out
}

func parseOrgMember(orgID string, m map[string]any) vault.OrgMember {
	return vault.OrgMember{
		ID:             mapString(m, "id"),
		OrganizationID: orgID,
		UserID:         mapString(m, "userId"),
		Email:          mapString(m, "email"),
		Name:           mapString(m, "name"),
		Type:           mapInt(m, "type"),
		Status:         mapInt(m, "status"),
		AccessAll:      mapBool(m, "accessAll"),
		ExternalID:     mapString(m, "externalId"),
		Permissions:    parseOrgPermissions(m),
		GroupIDs:       parseGroupIDs(jsonField(m, "groups")),
		Collections:    parseCollectionAccessList(jsonField(m, "collections")),
	}
}

func parseOrgGroup(orgID string, m map[string]any, withDetails bool) vault.OrgGroup {
	g := vault.OrgGroup{
		ID:             mapString(m, "id"),
		OrganizationID: orgID,
		Name:           mapString(m, "name"),
		AccessAll:      mapBool(m, "accessAll"),
		ExternalID:     mapString(m, "externalId"),
	}
	if withDetails {
		g.MemberIDs = parseUserIDs(jsonField(m, "users"))
		if g.MemberIDs == nil {
			g.MemberIDs = parseUserIDs(jsonField(m, "members"))
		}
		g.Collections = parseCollectionAccessList(jsonField(m, "collections"))
	} else {
		g.MemberIDs = parseUserIDs(jsonField(m, "users"))
		g.Collections = parseCollectionAccessList(jsonField(m, "collections"))
	}
	return g
}

func wireCollectionAccesses(in []vault.CollectionAccess) []map[string]any {
	out := make([]map[string]any, 0, len(in))
	for _, a := range in {
		if a.CollectionID == "" {
			continue
		}
		out = append(out, map[string]any{
			"id":            a.CollectionID,
			"readOnly":      a.ReadOnly,
			"hidePasswords": a.HidePasswords,
			"manage":        a.Manage,
		})
	}
	return out
}

func hasAnyOrgPermissions(p vault.OrgPermissions) bool {
	return p.CreateNewCollections || p.EditAnyCollection || p.DeleteAnyCollection ||
		p.EditAssignedCollections || p.DeleteAssignedCollections
}

func wireOrgPermissions(p vault.OrgPermissions) map[string]any {
	return map[string]any{
		"createNewCollections":      p.CreateNewCollections,
		"editAnyCollection":         p.EditAnyCollection,
		"deleteAnyCollection":       p.DeleteAnyCollection,
		"editAssignedCollections":   p.EditAssignedCollections,
		"deleteAssignedCollections": p.DeleteAssignedCollections,
	}
}

func wireOrgMemberBody(draft vault.OrgMemberDraft) map[string]any {
	groups := nonNilStrings(draft.GroupIDs)
	body := map[string]any{
		"type":        draft.Type,
		"accessAll":   draft.AccessAll,
		"collections": wireCollectionAccesses(draft.Collections),
		"groups":      groups,
	}
	if draft.Type == vault.OrgRoleCustom || hasAnyOrgPermissions(draft.Permissions) {
		body["permissions"] = wireOrgPermissions(draft.Permissions)
	}
	return body
}

/* ---------- organization members ---------- */

// ListOrganizationMembers returns the organization's members (organization
// user records) with their roles, statuses, groups, and direct collection
// grants. The server omits groups and collections unless asked, so the query
// enables both; older servers ignore the parameters but still return the
// members.
func (s *Session) ListOrganizationMembers(ctx context.Context, orgID string) ([]vault.OrgMember, error) {
	var raw any
	url := s.API.ep.API + orgPath(orgID) + "/users?includeCollections=true&includeGroups=true"
	if err := s.API.do(ctx, http.MethodGet, url, nil, nil, &raw); err != nil {
		return nil, err
	}
	items, err := parseJSONList(raw)
	if err != nil {
		return nil, err
	}
	out := make([]vault.OrgMember, 0, len(items))
	for _, m := range items {
		out = append(out, parseOrgMember(orgID, m))
	}
	return out, nil
}

// InviteOrganizationMembers invites one or more email addresses to the
// organization with the given role and access. Newer Bitwarden servers answer
// POST /users/invite; a server that lacks that route (404/405) falls back to
// POST /users with the same body.
func (s *Session) InviteOrganizationMembers(ctx context.Context, orgID string, inv vault.OrgInvite) error {
	emails := nonNilStrings(inv.Emails)
	if len(emails) == 0 {
		return errors.New("at least one email address is required")
	}
	body := wireOrgMemberBody(vault.OrgMemberDraft{
		Type:        inv.Type,
		AccessAll:   inv.AccessAll,
		Collections: inv.Collections,
		GroupIDs:    inv.GroupIDs,
		Permissions: inv.Permissions,
	})
	body["emails"] = emails
	base := s.API.ep.API + orgPath(orgID) + "/users"
	err := s.API.do(ctx, http.MethodPost, base+"/invite", body, nil, nil)
	if IsAPIStatus(err, http.StatusNotFound, http.StatusMethodNotAllowed) {
		err = s.API.do(ctx, http.MethodPost, base, body, nil, nil)
	}
	return err
}

// UpdateOrganizationMember changes a member's role, access-all flag, group
// membership, and direct collection grants. Updating access requires the
// member's encrypted organization key material to match; the server keeps
// members on their current key when only metadata changes.
func (s *Session) UpdateOrganizationMember(ctx context.Context, orgID, memberID string, draft vault.OrgMemberDraft) error {
	body := wireOrgMemberBody(draft)
	return s.API.do(ctx, http.MethodPut, s.API.ep.API+orgPath(orgID)+"/users/"+memberID, body, nil, nil)
}

func (s *Session) orgMemberAction(ctx context.Context, orgID, memberID, suffix string) error {
	return s.API.do(ctx, http.MethodPut, s.API.ep.API+orgPath(orgID)+"/users/"+memberID+"/"+suffix, nil, nil, nil)
}

// parseOrgPublicKey decodes an organization member's RSA public key: the
// server stores it as base64 SPKI DER, and some servers send PEM.
func parseOrgPublicKey(encoded string) (*rsa.PublicKey, error) {
	encoded = strings.TrimSpace(encoded)
	if encoded == "" {
		return nil, errors.New("organization member has no public key")
	}
	var der []byte
	if strings.Contains(encoded, "-----BEGIN ") {
		block, _ := pem.Decode([]byte(encoded))
		if block == nil {
			return nil, errors.New("invalid organization member public key PEM")
		}
		der = block.Bytes
	} else {
		decoded, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("organization member public key is not base64: %w", err)
		}
		der = decoded
	}
	if pub, err := x509.ParsePKIXPublicKey(der); err == nil {
		if rsaPub, ok := pub.(*rsa.PublicKey); ok {
			return rsaPub, nil
		}
		return nil, errors.New("organization member public key is not RSA")
	}
	if rsaPub, err := x509.ParsePKCS1PublicKey(der); err == nil {
		return rsaPub, nil
	}
	return nil, errors.New("invalid organization member public key")
}

// organizationMemberPublicKey fetches memberID's public key from the bulk
// public-keys endpoint.
func (s *Session) organizationMemberPublicKey(ctx context.Context, orgID, memberID string) (*rsa.PublicKey, error) {
	var raw any
	body := map[string]any{"ids": []string{memberID}}
	url := s.API.ep.API + orgPath(orgID) + "/users/public-keys"
	if err := s.API.do(ctx, http.MethodPost, url, body, nil, &raw); err != nil {
		return nil, err
	}
	items, err := parseJSONList(raw)
	if err != nil {
		return nil, err
	}
	for _, m := range items {
		if mapString(m, "id") == memberID {
			return parseOrgPublicKey(mapString(m, "key"))
		}
	}
	return nil, errors.New("organization member public key was not returned")
}

// ConfirmOrganizationMember confirms an accepted member so the organization
// key is delivered to them: the 64-byte organization key is wrapped with the
// member's RSA public key and posted to the confirm endpoint.
func (s *Session) ConfirmOrganizationMember(ctx context.Context, orgID, memberID string) error {
	kp, ok := s.orgKeyPair(orgID)
	if !ok {
		return errors.New("organization key is not available")
	}
	pub, err := s.organizationMemberPublicKey(ctx, orgID, memberID)
	if err != nil {
		return err
	}
	orgKey := make([]byte, 64)
	copy(orgKey[:32], kp.enc)
	copy(orgKey[32:], kp.mac)
	defer clear(orgKey)
	wrapped, err := crypto.EncryptRSA(orgKey, pub, crypto.EncTypeRSA2048OAEP1)
	if err != nil {
		return err
	}
	body := map[string]any{"key": wrapped}
	url := s.API.ep.API + orgPath(orgID) + "/users/" + memberID + "/confirm"
	err = s.API.do(ctx, http.MethodPost, url, body, nil, nil)
	if IsAPIStatus(err, http.StatusNotFound, http.StatusMethodNotAllowed) {
		err = s.API.do(ctx, http.MethodPut, url, body, nil, nil)
	}
	return err
}

// RevokeOrganizationMember revokes a member's access, keeping the record so
// it can be restored.
func (s *Session) RevokeOrganizationMember(ctx context.Context, orgID, memberID string) error {
	return s.orgMemberAction(ctx, orgID, memberID, "revoke")
}

// RestoreOrganizationMember restores a revoked member's access.
func (s *Session) RestoreOrganizationMember(ctx context.Context, orgID, memberID string) error {
	return s.orgMemberAction(ctx, orgID, memberID, "restore")
}

// ReinviteOrganizationMember sends the invitation email again.
func (s *Session) ReinviteOrganizationMember(ctx context.Context, orgID, memberID string) error {
	return s.API.do(ctx, http.MethodPost, s.API.ep.API+orgPath(orgID)+"/users/"+memberID+"/reinvite", nil, nil, nil)
}

// RemoveOrganizationMember removes a member from the organization. The server
// refuses removing the last owner.
func (s *Session) RemoveOrganizationMember(ctx context.Context, orgID, memberID string) error {
	return s.API.do(ctx, http.MethodDelete, s.API.ep.API+orgPath(orgID)+"/users/"+memberID, nil, nil, nil)
}

/* ---------- user groups ---------- */

// ListOrganizationGroups returns the organization's user groups with their
// member IDs and collection grants. A server that does not offer groups
// returns ErrOrgGroupsUnavailable so the caller can explain the limitation.
func (s *Session) ListOrganizationGroups(ctx context.Context, orgID string) ([]vault.OrgGroup, error) {
	var raw any
	base := s.API.ep.API + orgPath(orgID) + "/groups"
	if err := s.API.do(ctx, http.MethodGet, base, nil, nil, &raw); err != nil {
		if groupsUnavailable(err) {
			return nil, ErrOrgGroupsUnavailable
		}
		return nil, err
	}
	items, err := parseJSONList(raw)
	if err != nil {
		return nil, err
	}
	out := make([]vault.OrgGroup, 0, len(items))
	for _, m := range items {
		g := parseOrgGroup(orgID, m, false)
		if g.ID == "" {
			continue
		}
		var details any
		derr := s.API.do(ctx, http.MethodGet, base+"/"+g.ID+"/details", nil, nil, &details)
		if IsAPIStatus(derr, http.StatusNotFound, http.StatusMethodNotAllowed) {
			derr = s.API.do(ctx, http.MethodGet, base+"/"+g.ID, nil, nil, &details)
		}
		switch {
		case derr == nil:
			if dm := jsonMap(details); dm != nil {
				detailed := parseOrgGroup(orgID, dm, true)
				if detailed.ID == "" {
					detailed.ID = g.ID
				}
				if detailed.Name == "" {
					detailed.Name = g.Name
				}
				g = detailed
			}
		case groupsUnavailable(derr):
			// Older or restricted servers may lack the details route; keep the
			// list entry as it is.
			out = append(out, g)
			continue
		default:
			return nil, derr
		}
		// The details answer carries collection grants but not member IDs;
		// Vaultwarden lists those on the group's users route.
		var membersRaw any
		merr := s.API.do(ctx, http.MethodGet, base+"/"+g.ID+"/users", nil, nil, &membersRaw)
		switch {
		case merr == nil:
			g.MemberIDs = parseUserIDs(membersRaw)
		case IsAPIStatus(merr, http.StatusNotFound, http.StatusMethodNotAllowed), groupsUnavailable(merr):
			// A server that lacks the members route leaves the list as-is.
		default:
			return nil, merr
		}
		out = append(out, g)
	}
	return out, nil
}

// SaveOrganizationGroup creates (empty ID) or updates one user group with
// its member IDs and collection grants.
func (s *Session) SaveOrganizationGroup(ctx context.Context, orgID string, g vault.OrgGroup) (vault.OrgGroup, error) {
	name := strings.TrimSpace(g.Name)
	if name == "" {
		return vault.OrgGroup{}, errors.New("a group name is required")
	}
	var ext any
	if g.ExternalID != "" {
		ext = g.ExternalID
	}
	body := map[string]any{
		"name":        name,
		"accessAll":   g.AccessAll,
		"externalId":  ext,
		"collections": wireCollectionAccesses(g.Collections),
		"users":       nonNilStrings(g.MemberIDs),
	}
	base := s.API.ep.API + orgPath(orgID) + "/groups"
	method, url := http.MethodPost, base
	if g.ID != "" {
		method, url = http.MethodPut, base+"/"+g.ID
	}
	var raw any
	if err := s.API.do(ctx, method, url, body, nil, &raw); err != nil {
		if groupsUnavailable(err) {
			return vault.OrgGroup{}, ErrOrgGroupsUnavailable
		}
		return vault.OrgGroup{}, err
	}
	saved := vault.OrgGroup{
		ID:             g.ID,
		OrganizationID: orgID,
		Name:           name,
		AccessAll:      g.AccessAll,
		ExternalID:     g.ExternalID,
		MemberIDs:      nonNilStrings(g.MemberIDs),
		Collections:    append([]vault.CollectionAccess(nil), g.Collections...),
	}
	if m := jsonMap(raw); m != nil {
		parsed := parseOrgGroup(orgID, m, true)
		if parsed.ID != "" {
			saved.ID = parsed.ID
		}
		if parsed.Name != "" {
			saved.Name = parsed.Name
		}
		if len(parsed.MemberIDs) > 0 {
			saved.MemberIDs = parsed.MemberIDs
		}
		if len(parsed.Collections) > 0 {
			saved.Collections = parsed.Collections
		}
	}
	return saved, nil
}

// DeleteOrganizationGroup removes one user group from the organization.
func (s *Session) DeleteOrganizationGroup(ctx context.Context, orgID, groupID string) error {
	err := s.API.do(ctx, http.MethodDelete, s.API.ep.API+orgPath(orgID)+"/groups/"+groupID, nil, nil, nil)
	if groupsUnavailable(err) {
		return ErrOrgGroupsUnavailable
	}
	return err
}

/* ---------- collection access ---------- */

func collectionDetailsURL(s *Session, orgID, colID string) string {
	return s.API.ep.API + orgPath(orgID) + "/collections/" + colID + "/details"
}

func collectionURL(s *Session, orgID, colID string) string {
	return s.API.ep.API + orgPath(orgID) + "/collections/" + colID
}

func (s *Session) collectionDetailsRaw(ctx context.Context, orgID, colID string) (map[string]any, error) {
	var raw any
	if err := s.API.do(ctx, http.MethodGet, collectionDetailsURL(s, orgID, colID), nil, nil, &raw); err != nil {
		return nil, err
	}
	m := jsonMap(raw)
	if m == nil {
		return nil, fmt.Errorf("unexpected collection details answer")
	}
	return m, nil
}

func parseCollectionDetails(colID string, m map[string]any) vault.CollectionDetails {
	return vault.CollectionDetails{
		CollectionID: colID,
		Users:        parseCollectionGrants(jsonField(m, "users")),
		Groups:       parseCollectionGrants(jsonField(m, "groups")),
		Loaded:       true,
	}
}

// GetCollectionDetails returns one collection's member and group access
// grants.
func (s *Session) GetCollectionDetails(ctx context.Context, orgID, colID string) (vault.CollectionDetails, error) {
	m, err := s.collectionDetailsRaw(ctx, orgID, colID)
	if err != nil {
		return vault.CollectionDetails{}, err
	}
	return parseCollectionDetails(colID, m), nil
}

// UpdateCollectionGrants replaces a collection's member and group grants
// while preserving its encrypted name and external ID. The server requires
// both arrays on the update; older Vaultwarden answers the details endpoint
// in PascalCase, so the payload follows that casing when detected.
func (s *Session) UpdateCollectionGrants(ctx context.Context, orgID, colID string, users, groups []vault.CollectionGrant) error {
	details, err := s.collectionDetailsRaw(ctx, orgID, colID)
	if err != nil {
		return err
	}
	pascal := false
	if _, ok := details["Groups"]; ok {
		pascal = true
	}
	if _, ok := details["Users"]; ok {
		pascal = true
	}
	name := jsonString(jsonField(details, "name"))
	if name == "" {
		if prev, ok := s.wireCollectionByID(colID); ok {
			name = prev.Name
		}
	}
	makeGrants := func(in []vault.CollectionGrant) []map[string]any {
		out := make([]map[string]any, 0, len(in))
		for _, g := range in {
			if g.ID == "" {
				continue
			}
			if pascal {
				out = append(out, map[string]any{
					"Id": g.ID, "ReadOnly": g.ReadOnly, "HidePasswords": g.HidePasswords, "Manage": g.Manage,
				})
			} else {
				out = append(out, map[string]any{
					"id": g.ID, "readOnly": g.ReadOnly, "hidePasswords": g.HidePasswords, "manage": g.Manage,
				})
			}
		}
		return out
	}
	payload := map[string]any{
		"name":       name,
		"externalId": jsonField(details, "externalId"),
		"users":      makeGrants(users),
		"groups":     makeGrants(groups),
	}
	return s.API.do(ctx, http.MethodPut, collectionURL(s, orgID, colID), payload, nil, nil)
}

/* ---------- organization settings ---------- */

// UpdateOrganizationSettings renames the organization and updates its
// collection/item restrictions. Only an owner may call it. The organization's
// existing billing email is read back first and sent unchanged, so saving
// settings never replaces it with the signed-in administrator's email.
func (s *Session) UpdateOrganizationSettings(ctx context.Context, orgID, name string, limits vault.OrgLimits) error {
	var current any
	if err := s.API.do(ctx, http.MethodGet, s.API.ep.API+orgPath(orgID), nil, nil, &current); err != nil {
		return err
	}
	billingEmail := mapString(jsonMap(current), "billingEmail")
	if billingEmail == "" {
		return errors.New("organization billing email is not available")
	}
	body := map[string]any{
		"name":                                 name,
		"billingEmail":                         billingEmail,
		"limitCollectionCreation":              limits.LimitCollectionCreation,
		"limitCollectionDeletion":              limits.LimitCollectionDeletion,
		"limitItemDeletion":                    limits.LimitItemDeletion,
		"allowAdminAccessToAllCollectionItems": limits.AllowAdminAccessToAllCollectionItems,
	}
	return s.API.do(ctx, http.MethodPut, s.API.ep.API+orgPath(orgID), body, nil, nil)
}

// DeleteOrganization deletes the organization after confirming the user's
// master password hash. Only an owner may call it; the server may also
// require a second confirmation (two-step, revocation, or 2FA) that is not
// modelled here.
func (s *Session) DeleteOrganization(ctx context.Context, orgID, masterPassword string) error {
	s.mu.Lock()
	masterKey := slices.Clone(s.masterKey)
	s.mu.Unlock()
	if len(masterKey) == 0 {
		return errors.New("the session's master key is not available")
	}
	if err := s.VerifyMasterPassword(masterPassword); err != nil {
		return err
	}
	body := map[string]any{
		"masterPasswordHash": crypto.MasterPasswordHash(masterKey, masterPassword),
	}
	return s.API.do(ctx, http.MethodDelete, s.API.ep.API+orgPath(orgID), body, nil, nil)
}
