package vault

import (
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// FolderByID returns the folder with id and whether there is one.
func (v Vault) FolderByID(id string) (Folder, bool) {
	for _, f := range v.Folders {
		if f.ID == id {
			return f, true
		}
	}
	return Folder{}, false
}

// FolderName is the name of a folder, for the detail header: its path, as
// Vaultwarden stores a folder's levels in the name itself.
func (v Vault) FolderName(id string) string {
	if f, ok := v.FolderByID(id); ok {
		return f.Name
	}
	return ""
}

// FolderSet returns the folder IDs that a folder choice at id covers: the
// folder itself and every folder under it, as choosing Work shows what is
// in Work/Dev too. A choice that names no folder covers itself alone.
func (v Vault) FolderSet(id string) map[string]bool {
	out := map[string]bool{}
	if id == "" {
		return out
	}
	root, ok := v.FolderByID(id)
	if !ok {
		out[id] = true
		return out
	}
	prefix := root.Name
	for _, f := range v.Folders {
		if f.ID == id || f.Name == prefix || strings.HasPrefix(f.Name, prefix+"/") {
			out[f.ID] = true
		}
	}
	return out
}

// FolderTree is the vault's folders as a tree: the levels come from the
// slashes in each folder's name, top-level folders first, each level
// sorted by name.
func (v Vault) FolderTree() []FolderNode {
	byPath := make(map[string]Folder, len(v.Folders))
	for _, f := range v.Folders {
		byPath[f.Name] = f
	}
	children := map[string][]Folder{}
	for _, f := range v.Folders {
		parent := FolderParent(f.Name)
		if parent != "" {
			if _, ok := byPath[parent]; !ok {
				// A name whose parent is missing shows at the top level.
				parent = ""
			}
		}
		children[parent] = append(children[parent], f)
	}
	var build func(path string) []FolderNode
	build = func(path string) []FolderNode {
		kids := slices.Clone(children[path])
		slices.SortFunc(kids, func(a, b Folder) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
		out := make([]FolderNode, len(kids))
		for i, f := range kids {
			out[i] = FolderNode{Folder: f, Children: build(f.Name)}
		}
		return out
	}
	return build("")
}

// FolderNode is one folder in the rail's tree, with the folders under it.
type FolderNode struct {
	Folder   Folder
	Children []FolderNode
}

// FolderBase is the folder's own name: the last level of its path.
func FolderBase(name string) string {
	if _, after, ok := strings.CutLast(name, "/"); ok {
		return after
	}
	return name
}

// FolderParent is the path of a folder's parent, or "" for a top-level
// folder.
func FolderParent(name string) string {
	if before, _, ok := strings.CutLast(name, "/"); ok {
		return before
	}
	return ""
}

// FolderSegments splits a folder name into its levels: a forward or a back
// slash separates them, as Vaultwarden stores them, and spaces around a
// level are trimmed. Empty levels are dropped.
func FolderSegments(name string) []string {
	name = strings.ReplaceAll(name, "\\", "/")
	var out []string
	for part := range strings.SplitSeq(name, "/") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// FolderPath normalizes a folder name to its levels joined by a forward
// slash; ok is false when the name has no level at all.
func FolderPath(name string) (string, bool) {
	parts := FolderSegments(name)
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "/"), true
}

// FolderByPath returns the folder with the normalized path, and whether
// there is one.
func (v Vault) FolderByPath(path string) (Folder, bool) {
	for _, f := range v.Folders {
		if f.Name == path {
			return f, true
		}
	}
	return Folder{}, false
}

// AddFolder returns the vault with a folder of path added: the path's
// levels, with any parent the vault does not hold yet added above it, as
// Vaultwarden lets a folder be "Work/Dev" and makes its levels itself. A
// path already in the vault changes nothing.
func (v Vault) AddFolder(name string) Vault {
	levels := FolderSegments(name)
	if len(levels) == 0 {
		return v
	}
	folders := slices.Clone(v.Folders)
	for i := range levels {
		p := strings.Join(levels[:i+1], "/")
		if _, exists := v.FolderByPath(p); exists {
			continue
		}
		base := Slug(levels[i])
		id := base
		for n := 2; v.HasFolderID(id); n++ {
			id = base + "-" + strconv.Itoa(n)
		}
		folders = append(folders, Folder{ID: id, Name: p})
	}
	return Vault{Ciphers: v.Ciphers, Folders: folders}
}

// HasFolderID reports whether a folder already uses id.
func (v Vault) HasFolderID(id string) bool {
	_, ok := v.FolderByID(id)
	return ok
}

// FolderRenameTarget is one folder whose path must change when a folder is
// renamed: the folder itself and every descendant under it.
type FolderRenameTarget struct {
	ID      string
	OldName string
	NewName string
}

// FolderRenamePlan returns the ordered list of folders to update (parent first,
// then descendants shallowest-to-deepest) when renaming folder id to name.
// Returns ok == false when the folder does not exist, name is empty, or
// renaming would move a folder inside itself or collide with an existing
// unrelated folder.
func (v Vault) FolderRenamePlan(id, name string) ([]FolderRenameTarget, bool) {
	f, ok := v.FolderByID(id)
	if !ok {
		return nil, false
	}
	path, ok := FolderPath(name)
	if !ok {
		return nil, false
	}
	oldPath := f.Name
	if path == oldPath {
		return nil, true
	}
	// Cannot move a folder under one of its own descendants.
	if strings.HasPrefix(path, oldPath+"/") {
		return nil, false
	}
	affected := map[string]bool{id: true}
	targets := []FolderRenameTarget{{ID: id, OldName: oldPath, NewName: path}}
	for _, g := range v.Folders {
		if g.ID == id {
			continue
		}
		if strings.HasPrefix(g.Name, oldPath+"/") {
			affected[g.ID] = true
			targets = append(targets, FolderRenameTarget{
				ID:      g.ID,
				OldName: g.Name,
				NewName: path + g.Name[len(oldPath):],
			})
		}
	}
	// Reject if any resulting path collides with an unrelated existing folder.
	for _, t := range targets {
		if existing, exists := v.FolderByPath(t.NewName); exists && !affected[existing.ID] {
			return nil, false
		}
	}
	slices.SortStableFunc(targets, func(a, b FolderRenameTarget) int {
		da := strings.Count(a.OldName, "/")
		db := strings.Count(b.OldName, "/")
		if da != db {
			return da - db
		}
		return strings.Compare(strings.ToLower(a.OldName), strings.ToLower(b.OldName))
	})
	return targets, true
}

// FolderDeletePlan returns all folders that will be deleted when removing
// folder id (descendants deepest-first, followed by the folder itself).
func (v Vault) FolderDeletePlan(id string) []Folder {
	f, ok := v.FolderByID(id)
	if !ok {
		return nil
	}
	var out []Folder
	for _, g := range v.Folders {
		if g.ID == id || strings.HasPrefix(g.Name, f.Name+"/") {
			out = append(out, g)
		}
	}
	slices.SortStableFunc(out, func(a, b Folder) int {
		da := strings.Count(a.Name, "/")
		db := strings.Count(b.Name, "/")
		if da != db {
			return db - da // deepest first
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}

// RenameFolder returns the vault with the folder of ID renamed to name:
// the levels below it move with it, so renaming Work to Job renames
// Work/Dev to Job/Dev. A folder with no name or an invalid target keeps its
// name.
func (v Vault) RenameFolder(id, name string) Vault {
	targets, ok := v.FolderRenamePlan(id, name)
	if !ok || len(targets) == 0 {
		return v
	}
	byID := make(map[string]string, len(targets))
	for _, t := range targets {
		byID[t.ID] = t.NewName
	}
	folders := slices.Clone(v.Folders)
	for i := range folders {
		if next, changed := byID[folders[i].ID]; changed {
			folders[i].Name = next
		}
	}
	return Vault{Ciphers: v.Ciphers, Folders: folders}
}

// RemoveFolder returns the vault without the folder of ID and the folders
// under it: their ciphers stay, with no folder, as removing a folder does
// not delete what it held.
func (v Vault) RemoveFolder(id string) Vault {
	f, ok := v.FolderByID(id)
	if !ok {
		return v
	}
	drop := map[string]bool{id: true}
	for _, g := range v.Folders {
		if strings.HasPrefix(g.Name, f.Name+"/") {
			drop[g.ID] = true
		}
	}
	folders := slices.DeleteFunc(slices.Clone(v.Folders), func(g Folder) bool { return drop[g.ID] })
	ciphers := slices.Clone(v.Ciphers)
	for i := range ciphers {
		if drop[ciphers[i].FolderID] {
			ciphers[i].FolderID = ""
		}
	}
	return Vault{Ciphers: ciphers, Folders: folders}
}

// NextID returns an ID no cipher has: one past the largest number the
// seeded vault's IDs reach.
func (v Vault) NextID() string {
	max := 0
	for _, c := range v.Ciphers {
		if n, err := strconv.Atoi(c.ID); err == nil && n > max {
			max = n
		}
	}
	return strconv.Itoa(max + 1)
}

// Slug makes a folder's ID from its name: the name lowered, every run of
// characters that is not a letter or a digit joined by one hyphen, and the
// hyphens trimmed off both ends. A name with none, as only symbols, gets
// "folder".
func Slug(name string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			hyphen = false
			continue
		}
		if !hyphen && b.Len() > 0 {
			b.WriteByte('-')
			hyphen = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "folder"
	}
	return s
}
