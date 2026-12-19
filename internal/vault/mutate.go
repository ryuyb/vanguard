package vault

import (
	"slices"
	"time"
)

// Deleted reports whether the cipher is in the trash.
func (c Cipher) Deleted() bool { return c.DeletedAt != nil }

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
	return Vault{Ciphers: append(slices.Clone(v.Ciphers), c), Folders: v.Folders}, c
}

// Put returns the vault with the cipher of ID replaced by c, its UpdatedAt
// set; the item's CreatedAt and DeletedAt stay as they were. A cipher the
// vault does not hold is left alone.
func (v Vault) Put(c Cipher) Vault {
	ciphers := slices.Clone(v.Ciphers)
	for i := range ciphers {
		if ciphers[i].ID == c.ID {
			c.CreatedAt = ciphers[i].CreatedAt
			c.DeletedAt = ciphers[i].DeletedAt
			c.UpdatedAt = time.Now()
			ciphers[i] = c
			return Vault{Ciphers: ciphers, Folders: v.Folders}
		}
	}
	return v
}

// Remove returns the vault without the cipher of ID: the trash's Delete
// forever takes it out for good.
func (v Vault) Remove(id string) Vault {
	ciphers := slices.Clone(v.Ciphers)
	ciphers = slices.DeleteFunc(ciphers, func(c Cipher) bool { return c.ID == id })
	return Vault{Ciphers: ciphers, Folders: v.Folders}
}

// Trash puts the cipher of ID in the Trash, or takes it out when back is
// true. Its UpdatedAt stays where it was: moving to the Trash is not an
// edit of what the item holds.
func (v Vault) Trash(id string, to bool) Vault {
	ciphers := slices.Clone(v.Ciphers)
	for i := range ciphers {
		if ciphers[i].ID != id {
			continue
		}
		ciphers[i].DeletedAt = nil
		if to {
			now := time.Now()
			ciphers[i].DeletedAt = &now
		}
		break
	}
	return Vault{Ciphers: ciphers, Folders: v.Folders}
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
	return Vault{Ciphers: ciphers, Folders: v.Folders}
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
	return Vault{Ciphers: ciphers, Folders: v.Folders}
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
	return Vault{Ciphers: ciphers, Folders: v.Folders}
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
	return Vault{Ciphers: ciphers, Folders: v.Folders}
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
	return Vault{Ciphers: ciphers, Folders: v.Folders}
}

// Upsert stores a cipher the server answered with, replacing the one of the
// same ID or adding it.
func (v Vault) Upsert(c Cipher) Vault {
	ciphers := append([]Cipher(nil), v.Ciphers...)
	for i := range ciphers {
		if ciphers[i].ID == c.ID {
			ciphers[i] = c
			return Vault{Ciphers: ciphers, Folders: v.Folders}
		}
	}
	ciphers = append(ciphers, c)
	return Vault{Ciphers: ciphers, Folders: v.Folders}
}

// UpsertFolder stores a folder the server answered with.
func (v Vault) UpsertFolder(f Folder) Vault {
	folders := append([]Folder(nil), v.Folders...)
	for i := range folders {
		if folders[i].ID == f.ID {
			folders[i] = f
			return Vault{Ciphers: v.Ciphers, Folders: folders}
		}
	}
	folders = append(folders, f)
	return Vault{Ciphers: v.Ciphers, Folders: folders}
}
