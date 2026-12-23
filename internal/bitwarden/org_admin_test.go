package bitwarden

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

func TestOrganizationMembersListAndInvite(t *testing.T) {
	var invitedBody map[string]any
	var fallbackBody map[string]any
	invitePath := ""

	// First session: members list with mixed casing and invite via /users/invite.
	s, _, _ := newOrgTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/organizations/org-1/users":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"id": "ou-1", "userId": "u-1", "email": "owner@example.com", "name": "Owner",
					"status": 2, "type": 0, "accessAll": true,
					"collections": []map[string]any{{"id": "col-1", "manage": true}},
				},
				{
					"Id": "ou-2", "Email": "pending@example.com", "Status": 1, "Type": 2,
					"Groups":      []any{map[string]any{"id": "g-1"}, "g-2"},
					"Collections": []map[string]any{{"Id": "col-1", "ReadOnly": true, "HidePasswords": true}},
					"Permissions": map[string]any{"CreateNewCollections": true, "EditAssignedCollections": true},
				},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/organizations/org-1/users/invite":
			invitePath = r.URL.Path
			_ = json.NewDecoder(r.Body).Decode(&invitedBody)
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	})
	members, err := s.ListOrganizationMembers(context.Background(), "org-1")
	if err != nil {
		t.Fatalf("ListOrganizationMembers: %v", err)
	}
	if len(members) != 2 {
		t.Fatalf("members = %+v", members)
	}
	if members[0].ID != "ou-1" || !members[0].Confirmed() || !members[0].AccessAll || len(members[0].Collections) != 1 || !members[0].Collections[0].Manage {
		t.Fatalf("member 0 = %+v", members[0])
	}
	if members[1].ID != "ou-2" || members[1].Status != vault.OrgStatusAccepted || len(members[1].GroupIDs) != 2 ||
		len(members[1].Collections) != 1 || !members[1].Collections[0].ReadOnly || !members[1].Collections[0].HidePasswords ||
		!members[1].Permissions.CreateNewCollections || !members[1].Permissions.EditAssignedCollections {
		t.Fatalf("member 1 = %+v", members[1])
	}

	inv := vault.OrgInvite{
		Emails:      []string{"new@example.com", "other@example.com"},
		Type:        vault.OrgRoleUser,
		AccessAll:   false,
		Collections: []vault.CollectionAccess{{CollectionID: "col-1", ReadOnly: true}},
		GroupIDs:    []string{"g-1"},
	}
	if err := s.InviteOrganizationMembers(context.Background(), "org-1", inv); err != nil {
		t.Fatalf("InviteOrganizationMembers: %v", err)
	}
	if invitePath != "/api/organizations/org-1/users/invite" {
		t.Fatalf("invite path = %q", invitePath)
	}
	if emails, _ := invitedBody["emails"].([]any); len(emails) != 2 || invitedBody["type"].(float64) != 2 || invitedBody["accessAll"].(bool) {
		t.Fatalf("invite body = %+v", invitedBody)
	}
	if cols, _ := invitedBody["collections"].([]any); len(cols) != 1 {
		t.Fatalf("invite collections = %+v", invitedBody["collections"])
	}
	if groups, _ := invitedBody["groups"].([]any); len(groups) != 1 || groups[0] != "g-1" {
		t.Fatalf("invite groups = %+v", invitedBody["groups"])
	}

	// Older server without /users/invite falls back to POST /users.
	s2, _, _ := newOrgTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/organizations/org-1/users/invite" {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/organizations/org-1/users" {
			_ = json.NewDecoder(r.Body).Decode(&fallbackBody)
			w.WriteHeader(http.StatusOK)
			return
		}
		http.NotFound(w, r)
	})
	if err := s2.InviteOrganizationMembers(context.Background(), "org-1", inv); err != nil {
		t.Fatalf("invite fallback: %v", err)
	}
	if emails, _ := fallbackBody["emails"].([]any); len(emails) != 2 {
		t.Fatalf("fallback body = %+v", fallbackBody)
	}
}

func TestOrganizationMemberLifecycleRequests(t *testing.T) {
	var calls []string
	var confirmKey string
	s, orgKey, encOrgKey := newOrgTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		if r.Method == http.MethodPost && r.URL.Path == "/api/organizations/org-1/users/public-keys" {
			var body struct {
				IDs []string `json:"ids"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if len(body.IDs) != 1 || body.IDs[0] != "ou-1" {
				t.Errorf("public keys ids = %v", body.IDs)
			}
			userKey, _ := crypto.NewUserKey()
			_, pub, err := crypto.NewAccountKeys(userKey)
			if err != nil {
				t.Errorf("NewAccountKeys: %v", err)
			}
			// Older servers wrap the list under Data with PascalCase fields.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Data": []map[string]any{{"Id": "ou-1", "UserId": "u-1", "Key": pub}},
			})
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/organizations/org-1/users/ou-1/confirm" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			confirmKey, _ = body["key"].(string)
		}
		if r.Method == http.MethodPut && r.URL.Path == "/api/organizations/org-1/users/ou-1" {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["type"].(float64) != 1 || body["accessAll"].(bool) ||
				len(body["groups"].([]any)) != 1 || len(body["collections"].([]any)) != 1 {
				t.Errorf("update member body = %+v", body)
			}
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/organizations/org-1/users/ou-1/reinvite" {
			w.WriteHeader(http.StatusOK)
			return
		}
		if r.Method == http.MethodDelete && r.URL.Path == "/api/organizations/org-1/users/ou-1" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	_ = s.decryptOrganizations([]WireOrganization{{
		ID: "org-1", Name: "Acme", Key: encOrgKey, Status: vault.OrgStatusConfirmed, Enabled: true,
	}})
	_ = orgKey
	ctx := context.Background()
	draft := vault.OrgMemberDraft{
		Type:        vault.OrgRoleAdmin,
		AccessAll:   false,
		Collections: []vault.CollectionAccess{{CollectionID: "col-1", ReadOnly: false}},
		GroupIDs:    []string{"g-1"},
	}
	if err := s.UpdateOrganizationMember(ctx, "org-1", "ou-1", draft); err != nil {
		t.Fatalf("UpdateOrganizationMember: %v", err)
	}
	if err := s.ConfirmOrganizationMember(ctx, "org-1", "ou-1"); err != nil {
		t.Fatalf("ConfirmOrganizationMember: %v", err)
	}
	if err := s.RevokeOrganizationMember(ctx, "org-1", "ou-1"); err != nil {
		t.Fatalf("RevokeOrganizationMember: %v", err)
	}
	if err := s.RestoreOrganizationMember(ctx, "org-1", "ou-1"); err != nil {
		t.Fatalf("RestoreOrganizationMember: %v", err)
	}
	if err := s.ReinviteOrganizationMember(ctx, "org-1", "ou-1"); err != nil {
		t.Fatalf("ReinviteOrganizationMember: %v", err)
	}
	if err := s.RemoveOrganizationMember(ctx, "org-1", "ou-1"); err != nil {
		t.Fatalf("RemoveOrganizationMember: %v", err)
	}
	want := []string{
		"PUT /api/organizations/org-1/users/ou-1",
		"POST /api/organizations/org-1/users/public-keys",
		"POST /api/organizations/org-1/users/ou-1/confirm",
		"PUT /api/organizations/org-1/users/ou-1/revoke",
		"PUT /api/organizations/org-1/users/ou-1/restore",
		"POST /api/organizations/org-1/users/ou-1/reinvite",
		"DELETE /api/organizations/org-1/users/ou-1",
	}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("calls = %v, want %v", calls, want)
		}
	}
	if confirmKey == "" || (!strings.HasPrefix(confirmKey, "4.") && !strings.HasPrefix(confirmKey, "3.")) {
		t.Fatalf("confirm key = %q, want an RSA EncString", confirmKey)
	}
}

func TestOrganizationGroupsCRUDAndUnavailable(t *testing.T) {
	var calls []string
	var postBody, putBody map[string]any
	s, _, _ := newOrgTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/organizations/org-1/groups":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"id": "g-1", "name": "Platform", "accessAll": false},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/organizations/org-1/groups/g-1/details":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "g-1", "name": "Platform",
				"users":       []any{"ou-1", map[string]any{"organizationUserId": "ou-2"}},
				"collections": []map[string]any{{"id": "col-1", "readOnly": true}},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/organizations/org-1/groups":
			_ = json.NewDecoder(r.Body).Decode(&postBody)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "g-new", "name": "Ops"})
		case r.Method == http.MethodPut && r.URL.Path == "/api/organizations/org-1/groups/g-new":
			_ = json.NewDecoder(r.Body).Decode(&putBody)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "g-new", "name": "Ops Updated"})
		case r.Method == http.MethodDelete && r.URL.Path == "/api/organizations/org-1/groups/g-new":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	})
	ctx := context.Background()
	groups, err := s.ListOrganizationGroups(ctx, "org-1")
	if err != nil {
		t.Fatalf("ListOrganizationGroups: %v", err)
	}
	if len(groups) != 1 || groups[0].ID != "g-1" || len(groups[0].MemberIDs) != 2 ||
		len(groups[0].Collections) != 1 || !groups[0].Collections[0].ReadOnly {
		t.Fatalf("groups = %+v", groups)
	}

	created, err := s.SaveOrganizationGroup(ctx, "org-1", vault.OrgGroup{
		Name:      "Ops",
		MemberIDs: []string{"ou-1"},
		Collections: []vault.CollectionAccess{
			{CollectionID: "col-1", ReadOnly: false, Manage: true},
		},
	})
	if err != nil || created.ID != "g-new" {
		t.Fatalf("SaveOrganizationGroup(new) = %+v, %v", created, err)
	}
	if postBody["name"] != "Ops" || len(postBody["users"].([]any)) != 1 || len(postBody["collections"].([]any)) != 1 {
		t.Fatalf("create group body = %+v", postBody)
	}
	updated, err := s.SaveOrganizationGroup(ctx, "org-1", vault.OrgGroup{
		ID:        "g-new",
		Name:      "Ops Updated",
		AccessAll: true,
	})
	if err != nil || updated.ID != "g-new" || updated.Name != "Ops Updated" {
		t.Fatalf("SaveOrganizationGroup(update) = %+v, %v", updated, err)
	}
	if putBody["name"] != "Ops Updated" || putBody["accessAll"] != true {
		t.Fatalf("update group body = %+v", putBody)
	}
	if err := s.DeleteOrganizationGroup(ctx, "org-1", "g-new"); err != nil {
		t.Fatalf("DeleteOrganizationGroup: %v", err)
	}

	// A server with groups disabled refuses with its feature message.
	s2, _, _ := newOrgTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"Group support is disabled"}`, http.StatusBadRequest)
	})
	if _, err := s2.ListOrganizationGroups(ctx, "org-1"); !errors.Is(err, ErrOrgGroupsUnavailable) {
		t.Fatalf("disabled groups err = %v, want ErrOrgGroupsUnavailable", err)
	}
	// A plain permission 403 is not a missing feature and must stay an error.
	s3, _, _ := newOrgTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"Forbidden"}`, http.StatusForbidden)
	})
	if _, err := s3.ListOrganizationGroups(ctx, "org-1"); err == nil || errors.Is(err, ErrOrgGroupsUnavailable) {
		t.Fatalf("plain 403 groups err = %v, want a permission error", err)
	}
	_ = calls
}

func TestCollectionDetailsAndGrantsUpdate(t *testing.T) {
	ctx := context.Background()
	var getCount int
	var putCamel, putPascal map[string]any

	// Newer server: camelCase details; update sends camel grants preserving name/externalId.
	s, _, _ := newOrgTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/organizations/org-1/collections/col-1/details":
			getCount++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "col-1", "organizationId": "org-1", "name": "enc-name", "externalId": nil,
				"users":  []map[string]any{{"id": "ou-1", "readOnly": false, "manage": true}},
				"groups": []map[string]any{},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/organizations/org-1/collections/col-1":
			_ = json.NewDecoder(r.Body).Decode(&putCamel)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "col-1", "organizationId": "org-1", "name": "enc-name"})
		default:
			http.NotFound(w, r)
		}
	})
	details, err := s.GetCollectionDetails(ctx, "org-1", "col-1")
	if err != nil || len(details.Users) != 1 || details.Users[0].ID != "ou-1" || !details.Users[0].Manage || !details.Loaded {
		t.Fatalf("GetCollectionDetails = %+v, %v", details, err)
	}
	users := []vault.CollectionGrant{{ID: "ou-1", ReadOnly: true}, {ID: "ou-2", Manage: true}}
	groups := []vault.CollectionGrant{{ID: "g-1", ReadOnly: false, HidePasswords: true}}
	if err := s.UpdateCollectionGrants(ctx, "org-1", "col-1", users, groups); err != nil {
		t.Fatalf("UpdateCollectionGrants: %v", err)
	}
	if getCount != 2 {
		t.Fatalf("details fetched %d times, want 2 (get + update)", getCount)
	}
	if putCamel["name"] != "enc-name" {
		t.Fatalf("camel put name = %v", putCamel["name"])
	}
	gotUsers, _ := putCamel["users"].([]any)
	if len(gotUsers) != 2 {
		t.Fatalf("camel put users = %+v", putCamel["users"])
	}
	first, _ := gotUsers[0].(map[string]any)
	if first["id"] != "ou-1" || first["readOnly"] != true || first["manage"] != false {
		t.Fatalf("camel grant = %+v", first)
	}

	// Older server: PascalCase details; update uses PascalCase grants.
	s2, _, _ := newOrgTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/organizations/org-1/collections/col-1/details":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id": "col-1", "OrganizationId": "org-1", "Name": "enc-old", "ExternalId": "ext-1",
				"Users":  []map[string]any{{"Id": "ou-1", "ReadOnly": true}},
				"Groups": []map[string]any{},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/organizations/org-1/collections/col-1":
			_ = json.NewDecoder(r.Body).Decode(&putPascal)
			_ = json.NewEncoder(w).Encode(map[string]any{"id": "col-1"})
		default:
			http.NotFound(w, r)
		}
	})
	details2, err := s2.GetCollectionDetails(ctx, "org-1", "col-1")
	if err != nil || len(details2.Users) != 1 || details2.Users[0].ID != "ou-1" || !details2.Users[0].ReadOnly || !details2.Loaded {
		t.Fatalf("Pascal GetCollectionDetails = %+v, %v", details2, err)
	}
	if err := s2.UpdateCollectionGrants(ctx, "org-1", "col-1", []vault.CollectionGrant{{ID: "ou-1", Manage: true}}, nil); err != nil {
		t.Fatalf("Pascal UpdateCollectionGrants: %v", err)
	}
	if putPascal["name"] != "enc-old" || putPascal["externalId"] != "ext-1" {
		t.Fatalf("pascal put preserve name/ext = %+v", putPascal)
	}
	if gs, _ := putPascal["groups"].([]any); len(gs) != 0 {
		t.Fatalf("pascal put groups = %+v", putPascal["groups"])
	}
	us, _ := putPascal["users"].([]any)
	if len(us) != 1 {
		t.Fatalf("pascal put users = %+v", putPascal["users"])
	}
	u0, _ := us[0].(map[string]any)
	if u0["Id"] != "ou-1" || u0["Manage"] != true {
		t.Fatalf("pascal grant = %+v", u0)
	}
}

func TestUpdateOrganizationSettingsAndDelete(t *testing.T) {
	ctx := context.Background()
	var gotOrgBody map[string]any
	var gotDeleteBody map[string]any
	deleteCalls := 0
	s, _, _ := newOrgTestSession(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/organizations/org-1":
			// The billing email deliberately differs from the session email.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "org-1", "name": "Acme", "billingEmail": "billing@acme.test",
			})
		case r.Method == http.MethodPut && r.URL.Path == "/api/organizations/org-1":
			_ = json.NewDecoder(r.Body).Decode(&gotOrgBody)
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/organizations/org-1":
			deleteCalls++
			_ = json.NewDecoder(r.Body).Decode(&gotDeleteBody)
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	})
	limits := vault.OrgLimits{
		LimitCollectionCreation:              true,
		LimitCollectionDeletion:              true,
		LimitItemDeletion:                    true,
		AllowAdminAccessToAllCollectionItems: true,
	}
	if err := s.UpdateOrganizationSettings(ctx, "org-1", "Renamed", limits); err != nil {
		t.Fatalf("UpdateOrganizationSettings: %v", err)
	}
	if gotOrgBody["name"] != "Renamed" || gotOrgBody["billingEmail"] != "billing@acme.test" ||
		gotOrgBody["limitCollectionCreation"] != true ||
		gotOrgBody["limitCollectionDeletion"] != true ||
		gotOrgBody["limitItemDeletion"] != true ||
		gotOrgBody["allowAdminAccessToAllCollectionItems"] != true {
		t.Fatalf("org update body = %+v", gotOrgBody)
	}

	// Wrong master password refuses before touching the server.
	if err := s.DeleteOrganization(ctx, "org-1", "wrong-pass"); err == nil {
		t.Fatal("DeleteOrganization with wrong master password succeeded")
	}
	if deleteCalls != 0 {
		t.Fatalf("delete reached the server with a wrong master password")
	}
	if err := s.DeleteOrganization(ctx, "org-1", "master-pass"); err != nil {
		t.Fatalf("DeleteOrganization: %v", err)
	}
	if deleteCalls != 1 {
		t.Fatalf("delete calls = %d", deleteCalls)
	}
	wantHash := crypto.MasterPasswordHash(s.masterKey, "master-pass")
	if gotDeleteBody["masterPasswordHash"] != wantHash {
		t.Fatalf("delete body = %+v", gotDeleteBody)
	}
}
