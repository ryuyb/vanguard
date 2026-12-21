package bitwarden

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"net/http"
	"testing"

	"vanguard/internal/crypto"
	"vanguard/internal/vault"
)

// TestRemoteOrgRoundTrip drives the organization and sharing flows against a
// real Vaultwarden server. It runs when VANGUARD_E2E_SERVER names one; the
// account is the one VANGUARD_E2E_EMAIL/PASSWORD name, or a fresh account it
// registers, and when that account owns no organization the test creates one
// and deletes it again at the end. Everything it creates is removed, so the
// account is left as it was found.
func TestRemoteOrgRoundTrip(t *testing.T) {
	server := e2eServer(t)
	ctx := context.Background()

	sess, password := e2eAccount(t, server)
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
		org = createOrgForTest(t, ctx, sess, password)
		defer func() {
			if err := deleteOrgForTest(ctx, sess, password, org.ID); err != nil {
				t.Logf("cleanup DeleteOrganization %s: %v", org.ID, err)
			}
		}()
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

// createOrgForTest creates an organization owned by the signed-in account
// on a server that has none yet (an empty CI container): a fresh org key
// wrapped to the account's RSA public key, the account's encrypted private
// key echoed back so the server stores the pair.
func createOrgForTest(t *testing.T, ctx context.Context, sess *Session, password string) vault.Organization {
	t.Helper()
	priv, err := sess.ensurePrivateKey()
	if err != nil || priv == nil {
		t.Fatalf("ensurePrivateKey: %v", err)
	}
	orgKey, err := crypto.NewUserKey()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := crypto.EncryptRSA(orgKey, &priv.PublicKey, crypto.EncTypeRSA2048OAEP1)
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	body := map[string]any{
		"name":           "Vanguard E2E Org",
		"billingEmail":   sess.Email,
		"collectionName": "Vanguard E2E Org Default",
		"key":            wrapped,
		"planType":       0,
		"keys": map[string]any{
			"encryptedPrivateKey": sess.EncryptedPrivateKey,
			"publicKey":           base64.StdEncoding.EncodeToString(spki),
		},
	}
	var got struct {
		ID string `json:"id"`
	}
	if err := sess.API.do(ctx, http.MethodPost, sess.API.ep.API+"/organizations", body, nil, &got); err != nil {
		t.Fatalf("create organization: %v", err)
	}
	if got.ID == "" {
		t.Fatal("create organization: server returned no id")
	}
	if _, err := sess.Sync(ctx); err != nil {
		t.Fatalf("sync after organization create: %v", err)
	}
	if !sess.HasOrgKey(got.ID) {
		t.Fatalf("org key missing after creating organization %s", got.ID)
	}
	return vault.Organization{ID: got.ID, Name: "Vanguard E2E Org"}
}

// deleteOrgForTest removes an organization created for a test run. The
// server wants the master password hash in the body.
func deleteOrgForTest(ctx context.Context, sess *Session, password, orgID string) error {
	body := map[string]any{"masterPasswordHash": crypto.MasterPasswordHash(sess.masterKey, password)}
	return sess.API.do(ctx, http.MethodDelete, sess.API.ep.API+"/organizations/"+orgID, body, nil, nil)
}
