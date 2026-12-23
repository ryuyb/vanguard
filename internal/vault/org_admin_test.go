package vault

import "testing"

func TestVaultOrganizationUpdateAndRemove(t *testing.T) {
	v := Vault{
		Organizations: []Organization{
			{ID: "org-1", Name: "Acme", Type: OrgRoleOwner, Status: OrgStatusConfirmed, Enabled: true},
			{ID: "org-2", Name: "Family", Type: OrgRoleOwner, Status: OrgStatusConfirmed, Enabled: true},
		},
		Collections: []Collection{
			{ID: "col-1", OrganizationID: "org-1", Name: "Eng"},
			{ID: "col-2", OrganizationID: "org-2", Name: "Home"},
		},
		Ciphers: []Cipher{
			{ID: "c-1", OrganizationID: "org-1", Name: "Org item"},
			{ID: "c-2", Name: "Personal item"},
		},
	}
	v = v.UpdateOrganization("org-1", "Acme Studio", OrgLimits{
		LimitCollectionCreation: true,
		LimitItemDeletion:       true,
	})
	org, ok := v.OrganizationByID("org-1")
	if !ok || org.Name != "Acme Studio" || !org.LimitCollectionCreation || !org.LimitItemDeletion || org.LimitCollectionDeletion {
		t.Fatalf("updated org = %+v, ok=%v", org, ok)
	}
	if other, _ := v.OrganizationByID("org-2"); other.Name != "Family" {
		t.Fatalf("other org changed: %+v", other)
	}

	v = v.RemoveOrganization("org-1")
	if _, ok := v.OrganizationByID("org-1"); ok {
		t.Fatal("org-1 still present")
	}
	if _, ok := v.OrganizationByID("org-2"); !ok {
		t.Fatal("org-2 was removed")
	}
	if len(v.Collections) != 1 || v.Collections[0].ID != "col-2" {
		t.Fatalf("collections after removal = %+v", v.Collections)
	}
	if len(v.Ciphers) != 1 || v.Ciphers[0].ID != "c-2" {
		t.Fatalf("ciphers after removal = %+v", v.Ciphers)
	}
}
