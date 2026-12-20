package vault

import (
	"slices"
	"strings"
)

// CollectionNode is one collection in an organization's collection tree.
type CollectionNode struct {
	Collection Collection
	Children   []CollectionNode
}

// OrganizationByID returns the organization with id and whether it exists.
func (v Vault) OrganizationByID(id string) (Organization, bool) {
	for _, o := range v.Organizations {
		if o.ID == id {
			return o, true
		}
	}
	return Organization{}, false
}

// OrganizationName returns the name of organization id, or "".
func (v Vault) OrganizationName(id string) string {
	if o, ok := v.OrganizationByID(id); ok {
		return o.Name
	}
	return ""
}

// ActiveOrganizations returns confirmed, enabled organizations sorted by name.
func (v Vault) ActiveOrganizations() []Organization {
	var out []Organization
	for _, o := range v.Organizations {
		if o.Active() {
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b Organization) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// WritableOrganizations returns active organizations where the user has at
// least one writable collection (so items can be created or shared into them).
func (v Vault) WritableOrganizations() []Organization {
	var out []Organization
	for _, o := range v.ActiveOrganizations() {
		if len(v.WritableCollections(o.ID)) > 0 {
			out = append(out, o)
		}
	}
	return out
}

// CollectionByID returns the collection with id and whether it exists.
func (v Vault) CollectionByID(id string) (Collection, bool) {
	for _, c := range v.Collections {
		if c.ID == id {
			return c, true
		}
	}
	return Collection{}, false
}

// CollectionName returns the decrypted path name of collection id, or "".
func (v Vault) CollectionName(id string) string {
	if c, ok := v.CollectionByID(id); ok {
		return c.Name
	}
	return ""
}

// CollectionByPath returns the collection in orgID with normalized path name.
func (v Vault) CollectionByPath(orgID, path string) (Collection, bool) {
	for _, c := range v.Collections {
		if c.OrganizationID == orgID && c.Name == path {
			return c, true
		}
	}
	return Collection{}, false
}

// CollectionsForOrg returns all collections belonging to orgID, sorted by name.
func (v Vault) CollectionsForOrg(orgID string) []Collection {
	var out []Collection
	for _, c := range v.Collections {
		if c.OrganizationID == orgID {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Collection) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// WritableCollections returns collections in orgID where the user can add or
// edit items.
func (v Vault) WritableCollections(orgID string) []Collection {
	var out []Collection
	for _, c := range v.CollectionsForOrg(orgID) {
		if c.CanEditItems() {
			out = append(out, c)
		}
	}
	return out
}

// CollectionSet returns the collection IDs covered by selecting id: the
// collection itself and every nested collection under it in the same org.
func (v Vault) CollectionSet(id string) map[string]bool {
	out := map[string]bool{}
	if id == "" {
		return out
	}
	root, ok := v.CollectionByID(id)
	if !ok {
		out[id] = true
		return out
	}
	prefix := root.Name
	for _, c := range v.Collections {
		if c.OrganizationID != root.OrganizationID {
			continue
		}
		if c.ID == id || c.Name == prefix || strings.HasPrefix(c.Name, prefix+"/") {
			out[c.ID] = true
		}
	}
	return out
}

// CollectionTree builds the nested collection tree for orgID using "/"
// separators in collection names, matching FolderTree's hierarchy rules.
func (v Vault) CollectionTree(orgID string) []CollectionNode {
	cols := v.CollectionsForOrg(orgID)
	byPath := make(map[string]Collection, len(cols))
	for _, c := range cols {
		byPath[c.Name] = c
	}
	children := map[string][]Collection{}
	for _, c := range cols {
		parent := FolderParent(c.Name)
		if parent != "" {
			if _, ok := byPath[parent]; !ok {
				parent = ""
			}
		}
		children[parent] = append(children[parent], c)
	}
	var build func(path string) []CollectionNode
	build = func(path string) []CollectionNode {
		kids := slices.Clone(children[path])
		slices.SortFunc(kids, func(a, b Collection) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
		out := make([]CollectionNode, len(kids))
		for i, c := range kids {
			out[i] = CollectionNode{Collection: c, Children: build(c.Name)}
		}
		return out
	}
	return build("")
}

// CipherHasAnyCollection reports whether c belongs to any collection in set.
func CipherHasAnyCollection(c Cipher, set map[string]bool) bool {
	for _, id := range c.CollectionIDs {
		if set[id] {
			return true
		}
	}
	return false
}
