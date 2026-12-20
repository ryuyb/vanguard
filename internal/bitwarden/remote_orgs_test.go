package bitwarden

import (
	"context"
	"errors"
	"os"
	"testing"

	"vanguard/internal/vault"
)

// TestRemoteOrgRoundTrip drives the organization and sharing flows against a
// real Vaultwarden server. It runs only when VANGUARD_E2E_SERVER,
// VANGUARD_E2E_EMAIL and VANGUARD_E2E_PASSWORD name an account that owns at
// least one organization; otherwise it is skipped. Everything it creates is
// removed again, so the account is left as it was found.
func TestRemoteOrgRoundTrip(t *testing.T) {
	server := e2eServer(t)
	email := os.Getenv("VANGUARD_E2E_EMAIL")
	password := os.Getenv("VANGUARD_E2E_PASSWORD")
	if email == "" || password == "" {
		t.Skip("set VANGUARD_E2E_EMAIL and VANGUARD_E2E_PASSWORD")
	}
	ctx := context.Background()

	sess, err := OpenSession(ctx, server, email, password)
	if err != nil {
		t.Fatalf("openSession: %v", err)
	}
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
	if !found {
		t.Skip("the account owns no organization with a usable key; create one first")
	}
	t.Logf("organization %q (%s), ciphers=%d collections=%d", org.Name, org.ID, len(v.Ciphers), len(v.Collections))

	// --- Collections CRUD ---

	col, err := sess.CreateCollection(ctx, org.ID, "Vanguard E2E/Ops")
	if err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}
	if col.ID == "" || col.Name != "Vanguard E2E/Ops" || col.OrganizationID != org.ID {
		t.Fatalf("CreateCollection = %+v", col)
	}
	t.Logf("created collection %s %q manage=%v", col.ID, col.Name, col.Manage)
	defer func() {
		if err := sess.DeleteCollection(ctx, org.ID, col.ID); err != nil {
			t.Logf("cleanup DeleteCollection %s: %v", col.ID, err)
		}
	}()

	renamed, err := sess.UpdateCollection(ctx, org.ID, col.ID, "Vanguard E2E/Platform")
	if err != nil {
		t.Fatalf("UpdateCollection: %v", err)
	}
	if renamed.ID != col.ID || renamed.Name != "Vanguard E2E/Platform" {
		t.Fatalf("UpdateCollection = %+v", renamed)
	}
	t.Logf("renamed collection -> %q manage=%v", renamed.Name, renamed.Manage)

	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after collection rename: %v", err)
	}
	got, ok := v.CollectionByID(col.ID)
	if !ok || got.Name != "Vanguard E2E/Platform" {
		t.Fatalf("synced collection = %+v (ok=%v)", got, ok)
	}
	if !sess.HasOrgKey(org.ID) {
		t.Fatalf("org key missing after sync")
	}

	// --- Organization cipher create + update + collection assignment ---

	orgCipher, err := sess.CreateCipher(ctx, vault.Cipher{
		Type: vault.TypeLogin, Name: "Vanguard E2E Org Login", OrganizationID: org.ID,
		CollectionIDs: []string{col.ID},
		Login:         &vault.Login{Username: "org-user@example.com", Password: "org-pass-1"},
		Notes:         "org note",
	})
	if err != nil {
		t.Fatalf("CreateCipher(org): %v", err)
	}
	if orgCipher.ID == "" || orgCipher.Name != "Vanguard E2E Org Login" || orgCipher.OrganizationID != org.ID {
		t.Fatalf("CreateCipher(org) = %+v", orgCipher)
	}
	if orgCipher.Login == nil || orgCipher.Login.Password != "org-pass-1" {
		t.Fatalf("CreateCipher(org) login = %+v", orgCipher.Login)
	}
	t.Logf("created org cipher %s", orgCipher.ID)
	defer func() {
		if err := sess.DeleteCipher(ctx, orgCipher.ID); err != nil {
			t.Logf("cleanup DeleteCipher %s: %v", orgCipher.ID, err)
		}
	}()

	orgCipher.Name = "Vanguard E2E Org Login Edited"
	orgCipher.Notes = "org note edited"
	orgCipher.Login.Password = "org-pass-2"
	orgCipher.Favorite = true
	edited, err := sess.UpdateCipher(ctx, orgCipher)
	if err != nil {
		t.Fatalf("UpdateCipher(org): %v", err)
	}
	if edited.Name != orgCipher.Name || edited.Login == nil || edited.Login.Password != "org-pass-2" || !edited.Favorite {
		t.Fatalf("UpdateCipher(org) = %+v login=%+v", edited, edited.Login)
	}

	secondCol, err := sess.CreateCollection(ctx, org.ID, "Vanguard E2E/Second")
	if err != nil {
		t.Fatalf("CreateCollection(second): %v", err)
	}
	defer func() {
		if err := sess.DeleteCollection(ctx, org.ID, secondCol.ID); err != nil {
			t.Logf("cleanup DeleteCollection %s: %v", secondCol.ID, err)
		}
	}()

	assigned, err := sess.UpdateCipherCollections(ctx, orgCipher.ID, []string{col.ID, secondCol.ID})
	if err != nil {
		t.Fatalf("UpdateCipherCollections: %v", err)
	}
	if len(assigned.CollectionIDs) != 2 {
		t.Fatalf("UpdateCipherCollections = %+v", assigned)
	}
	t.Logf("assigned cipher to collections: %v", assigned.CollectionIDs)

	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after org edits: %v", err)
	}
	synced := v.ByID(orgCipher.ID)
	if synced.Name != orgCipher.Name || len(synced.CollectionIDs) != 2 || synced.Login.Password != "org-pass-2" {
		t.Fatalf("synced org cipher = %+v login=%+v", synced, synced.Login)
	}

	// --- Share a personal cipher into the organization ---

	personal, err := sess.CreateCipher(ctx, vault.Cipher{
		Type: vault.TypeLogin, Name: "Vanguard E2E Personal",
		Login: &vault.Login{Username: "me@example.com", Password: "personal-pass"},
	})
	if err != nil {
		t.Fatalf("CreateCipher(personal): %v", err)
	}
	t.Logf("created personal cipher %s", personal.ID)
	defer func() {
		if err := sess.DeleteCipher(ctx, personal.ID); err != nil {
			t.Logf("cleanup DeleteCipher %s: %v", personal.ID, err)
		}
	}()

	shared, err := sess.ShareCipher(ctx, personal, org.ID, []string{col.ID})
	if err != nil {
		t.Fatalf("ShareCipher: %v", err)
	}
	if shared.OrganizationID != org.ID || shared.Name != "Vanguard E2E Personal" ||
		shared.Login == nil || shared.Login.Password != "personal-pass" {
		t.Fatalf("ShareCipher = %+v login=%+v", shared, shared.Login)
	}
	if len(shared.CollectionIDs) != 1 || shared.CollectionIDs[0] != col.ID {
		t.Fatalf("ShareCipher collections = %v", shared.CollectionIDs)
	}
	t.Logf("shared cipher %s into org", shared.ID)

	// --- Bulk share two personal ciphers ---

	bulkA, err := sess.CreateCipher(ctx, vault.Cipher{
		Type: vault.TypeLogin, Name: "Vanguard E2E Bulk A",
		Login: &vault.Login{Username: "a@example.com", Password: "bulk-a"},
	})
	if err != nil {
		t.Fatalf("CreateCipher(bulk A): %v", err)
	}
	defer func() {
		if err := sess.DeleteCipher(ctx, bulkA.ID); err != nil {
			t.Logf("cleanup DeleteCipher %s: %v", bulkA.ID, err)
		}
	}()
	bulkB, err := sess.CreateCipher(ctx, vault.Cipher{
		Type: vault.TypeLogin, Name: "Vanguard E2E Bulk B",
		Login: &vault.Login{Username: "b@example.com", Password: "bulk-b"},
	})
	if err != nil {
		t.Fatalf("CreateCipher(bulk B): %v", err)
	}
	defer func() {
		if err := sess.DeleteCipher(ctx, bulkB.ID); err != nil {
			t.Logf("cleanup DeleteCipher %s: %v", bulkB.ID, err)
		}
	}()

	if err := sess.ShareCiphers(ctx, []vault.Cipher{bulkA, bulkB}, org.ID, []string{col.ID}); err != nil {
		t.Fatalf("ShareCiphers: %v", err)
	}
	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("sync after bulk share: %v", err)
	}
	for _, id := range []string{bulkA.ID, bulkB.ID} {
		c := v.ByID(id)
		if c.OrganizationID != org.ID || len(c.CollectionIDs) != 1 || c.CollectionIDs[0] != col.ID {
			t.Fatalf("bulk shared cipher %s = %+v", id, c)
		}
		if c.Login == nil || c.Login.Password == "" {
			t.Fatalf("bulk shared cipher %s login = %+v", id, c.Login)
		}
	}
	if v.ByID(bulkA.ID).Login.Password != "bulk-a" || v.ByID(bulkB.ID).Login.Password != "bulk-b" {
		t.Fatalf("bulk shared credentials did not decrypt")
	}
	t.Logf("bulk shared %s and %s", bulkA.ID, bulkB.ID)

	// --- Attachment guard ---

	withAtt := vault.Cipher{ID: personal.ID, Name: "x", Attachments: []vault.Attachment{{ID: "att-1"}}}
	if _, err := sess.ShareCipher(ctx, withAtt, org.ID, []string{col.ID}); !errors.Is(err, ErrShareWithAttachments) {
		t.Fatalf("ShareCipher(attachment) err = %v", err)
	}

	// --- Org cipher permissions after sync ---

	v, err = sess.Sync(ctx)
	if err != nil {
		t.Fatalf("final sync: %v", err)
	}
	oc := v.ByID(orgCipher.ID)
	if !canEditOrgCipher(v, oc) {
		t.Fatalf("owner cannot edit the org cipher: %+v", oc)
	}
	if len(v.CollectionsForOrg(org.ID)) < 2 {
		t.Fatalf("collections for org = %+v", v.CollectionsForOrg(org.ID))
	}
}

func canEditOrgCipher(v vault.Vault, c vault.Cipher) bool {
	if !c.IsOrg() {
		return false
	}
	if _, ok := v.OrganizationByID(c.OrganizationID); !ok {
		return false
	}
	return c.CanEdit()
}
