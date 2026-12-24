package vault

import (
	"slices"
	"time"
)

func (v Vault) withCiphers(ciphers []Cipher) Vault {
	v.Ciphers = ciphers
	return v
}

func (v Vault) withFolders(folders []Folder) Vault {
	v.Folders = folders
	return v
}

func (v Vault) withCollections(cols []Collection) Vault {
	v.Collections = cols
	return v
}

// Deleted reports whether the cipher is in the trash.
func (c Cipher) Deleted() bool { return c.DeletedAt != nil }

// Archived reports whether the cipher is archived.
func (c Cipher) Archived() bool { return c.ArchivedAt != nil }

// Add returns the vault with c added and the cipher as it was stored, its
// ID made if it has none and its times set: a new item starts at the top
// of its section only when it is a favorite, so its place is its name's.
func (v Vault) Add(c Cipher) (Vault, Cipher) {
	now := time.Now()
	if c.ID == "" {
		c.ID = v.NextID()
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	return v.withCiphers(append(slices.Clone(v.Ciphers), c)), c
}

// Put returns the vault with the cipher of ID replaced by c, its UpdatedAt
// set; the item's CreatedAt, DeletedAt, and ArchivedAt stay as they were.
// A cipher the vault does not hold is left alone.
func (v Vault) Put(c Cipher) Vault {
	ciphers := slices.Clone(v.Ciphers)
	for i := range ciphers {
		if ciphers[i].ID == c.ID {
			c.CreatedAt = ciphers[i].CreatedAt
			c.DeletedAt = ciphers[i].DeletedAt
			c.ArchivedAt = ciphers[i].ArchivedAt
			c.UpdatedAt = time.Now()
			ciphers[i] = c
			return v.withCiphers(ciphers)
		}
	}
	return v
}

// Remove returns the vault without the cipher of ID: the trash's Delete
// forever takes it out for good.
func (v Vault) Remove(id string) Vault {
	ciphers := slices.Clone(v.Ciphers)
	ciphers = slices.DeleteFunc(ciphers, func(c Cipher) bool { return c.ID == id })
	return v.withCiphers(ciphers)
}

// Trash puts the cipher of ID in the Trash, or takes it out when to is
// false. Its UpdatedAt stays where it was: moving to the Trash is not an
// edit of what the item holds.
func (v Vault) Trash(id string, to bool) Vault {
	ciphers := slices.Clone(v.Ciphers)
	for i := range ciphers {
		if ciphers[i].ID != id {
			continue
		}
		ciphers[i].DeletedAt = nil
		if to {
			now := time.Now().UTC()
			ciphers[i].DeletedAt = &now
		}
		break
	}
	return v.withCiphers(ciphers)
}

// Archive moves the cipher of ID to the archive (to == true) or restores it
// to the active vault (to == false). Trashed ciphers are left unchanged, and
// UpdatedAt stays where it was.
func (v Vault) Archive(id string, to bool) Vault {
	ciphers := slices.Clone(v.Ciphers)
	for i := range ciphers {
		if ciphers[i].ID != id || ciphers[i].Deleted() {
			continue
		}
		if to {
			if ciphers[i].ArchivedAt == nil {
				now := time.Now().UTC()
				ciphers[i].ArchivedAt = &now
			}
		} else {
			ciphers[i].ArchivedAt = nil
		}
		break
	}
	return v.withCiphers(ciphers)
}

// ArchiveMany moves every non-deleted cipher in ids to the archive (to == true)
// or restores it to the active vault (to == false).
func (v Vault) ArchiveMany(ids []string, to bool) Vault {
	if len(ids) == 0 {
		return v
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	now := time.Now().UTC()
	ciphers := slices.Clone(v.Ciphers)
	for i := range ciphers {
		if !set[ciphers[i].ID] || ciphers[i].Deleted() {
			continue
		}
		if to {
			if ciphers[i].ArchivedAt == nil {
				t := now
				ciphers[i].ArchivedAt = &t
			}
		} else {
			ciphers[i].ArchivedAt = nil
		}
	}
	return v.withCiphers(ciphers)
}

// SetFavorite sets the favorite flag of the cipher of ID: the item's
// UpdatedAt stays where it was, as the flag is not part of its content.
func (v Vault) SetFavorite(id string, on bool) Vault {
	ciphers := slices.Clone(v.Ciphers)
	for i := range ciphers {
		if ciphers[i].ID == id {
			ciphers[i].Favorite = on
			break
		}
	}
	return v.withCiphers(ciphers)
}

// MoveCiphers assigns folderID (empty for no folder) to every cipher in ids.
func (v Vault) MoveCiphers(ids []string, folderID string) Vault {
	if len(ids) == 0 {
		return v
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	ciphers := slices.Clone(v.Ciphers)
	for i := range ciphers {
		if set[ciphers[i].ID] {
			ciphers[i].FolderID = folderID
		}
	}
	return v.withCiphers(ciphers)
}

// TrashMany moves every cipher in ids to the trash (to == true) or restores it.
func (v Vault) TrashMany(ids []string, to bool) Vault {
	if len(ids) == 0 {
		return v
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	now := time.Now()
	ciphers := slices.Clone(v.Ciphers)
	for i := range ciphers {
		if !set[ciphers[i].ID] {
			continue
		}
		if to {
			t := now
			ciphers[i].DeletedAt = &t
		} else {
			ciphers[i].DeletedAt = nil
		}
	}
	return v.withCiphers(ciphers)
}

// RemoveMany permanently removes every cipher in ids from the vault.
func (v Vault) RemoveMany(ids []string) Vault {
	if len(ids) == 0 {
		return v
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	ciphers := slices.DeleteFunc(slices.Clone(v.Ciphers), func(c Cipher) bool { return set[c.ID] })
	return v.withCiphers(ciphers)
}

// SetFavoriteMany sets the favorite flag on every cipher in ids.
func (v Vault) SetFavoriteMany(ids []string, on bool) Vault {
	if len(ids) == 0 {
		return v
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	ciphers := slices.Clone(v.Ciphers)
	for i := range ciphers {
		if set[ciphers[i].ID] {
			ciphers[i].Favorite = on
		}
	}
	return v.withCiphers(ciphers)
}

// Upsert stores a cipher the server answered with, replacing the one of the
// same ID or adding it.
func (v Vault) Upsert(c Cipher) Vault {
	ciphers := append([]Cipher(nil), v.Ciphers...)
	for i := range ciphers {
		if ciphers[i].ID == c.ID {
			ciphers[i] = c
			return v.withCiphers(ciphers)
		}
	}
	ciphers = append(ciphers, c)
	return v.withCiphers(ciphers)
}

// UpsertFolder stores a folder the server answered with.
func (v Vault) UpsertFolder(f Folder) Vault {
	folders := append([]Folder(nil), v.Folders...)
	for i := range folders {
		if folders[i].ID == f.ID {
			folders[i] = f
			return v.withFolders(folders)
		}
	}
	folders = append(folders, f)
	return v.withFolders(folders)
}

// UpsertCollection stores a collection returned by the server (or created locally).
func (v Vault) UpsertCollection(col Collection) Vault {
	cols := append([]Collection(nil), v.Collections...)
	for i := range cols {
		if cols[i].ID == col.ID {
			cols[i] = col
			return v.withCollections(cols)
		}
	}
	cols = append(cols, col)
	return v.withCollections(cols)
}

// RemoveCollection removes collection id and detaches it from any ciphers.
func (v Vault) RemoveCollection(id string) Vault {
	cols := slices.DeleteFunc(slices.Clone(v.Collections), func(c Collection) bool { return c.ID == id })
	ciphers := slices.Clone(v.Ciphers)
	for i := range ciphers {
		if slices.Contains(ciphers[i].CollectionIDs, id) {
			ciphers[i].CollectionIDs = slices.DeleteFunc(slices.Clone(ciphers[i].CollectionIDs), func(cid string) bool {
				return cid == id
			})
		}
	}
	v.Collections = cols
	v.Ciphers = ciphers
	return v
}

// SetCipherCollections updates the collection IDs assigned to cipher id.
func (v Vault) SetCipherCollections(id string, collectionIDs []string) Vault {
	ciphers := slices.Clone(v.Ciphers)
	for i := range ciphers {
		if ciphers[i].ID == id {
			ciphers[i].CollectionIDs = slices.Clone(collectionIDs)
			break
		}
	}
	return v.withCiphers(ciphers)
}
