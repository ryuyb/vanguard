package app

import (
	"vanguard/internal/vault"
	"vanguard/locales"
)

// readOnlyCount returns how many ciphers in ids cannot be modified because
// their type is unsupported by this version.
func (a *app) readOnlyCount(ids []string) int {
	v := a.displayVaultPeek()
	n := 0
	for _, id := range ids {
		if c := v.ByID(id); c.ID != "" && c.ReadOnly() {
			n++
		}
	}
	return n
}

// personalMetaIDs keeps IDs whose personal folder / favorite metadata can be
// changed (everything except unsupported newer cipher types; read-only org
// items ARE allowed to be favorited or placed into personal folders).
func (a *app) personalMetaIDs(ids []string) (out []string, skipped bool) {
	v := a.displayVaultPeek()
	for _, id := range ids {
		c := v.ByID(id)
		if c.ID == "" {
			continue
		}
		if !c.CanModifyPersonalMeta() {
			skipped = true
			continue
		}
		out = append(out, id)
	}
	return out, skipped
}

// deletableIDs keeps IDs that the current user has permission to trash or
// permanently delete.
func (a *app) deletableIDs(ids []string) (out []string, skippedReadOnly, skippedPerm bool) {
	v := a.displayVaultPeek()
	for _, id := range ids {
		c := v.ByID(id)
		if c.ID == "" {
			continue
		}
		if c.ReadOnly() {
			skippedReadOnly = true
			continue
		}
		if !c.CanDeleteIn(a.slotVaultPeek(a.slotForCipher(id))) {
			skippedPerm = true
			continue
		}
		out = append(out, id)
	}
	return out, skippedReadOnly, skippedPerm
}

// restorableIDs keeps IDs that the current user has permission to restore.
func (a *app) restorableIDs(ids []string) (out []string, skippedReadOnly, skippedPerm bool) {
	v := a.displayVaultPeek()
	for _, id := range ids {
		c := v.ByID(id)
		if c.ID == "" {
			continue
		}
		if c.ReadOnly() {
			skippedReadOnly = true
			continue
		}
		if !c.CanRestoreIn(a.slotVaultPeek(a.slotForCipher(id))) {
			skippedPerm = true
			continue
		}
		out = append(out, id)
	}
	return out, skippedReadOnly, skippedPerm
}

// archivableIDs keeps IDs that the current user has permission to archive or
// unarchive (excluding unsupported cipher types, trashed items, and view-only
// organization ciphers).
func (a *app) archivableIDs(ids []string) (out []string, skippedReadOnly, skippedPerm bool) {
	v := a.displayVaultPeek()
	for _, id := range ids {
		c := v.ByID(id)
		if c.ID == "" || c.Deleted() {
			continue
		}
		if c.ReadOnly() {
			skippedReadOnly = true
			continue
		}
		if !c.CanArchive() {
			skippedPerm = true
			continue
		}
		out = append(out, id)
	}
	return out, skippedReadOnly, skippedPerm
}

// readOnlyBodyFor explains why c cannot be modified in this version.
func readOnlyBodyFor(c vault.Cipher) string {
	if c.BlobUnreadable {
		return locales.ToastV2ReadOnlyBody()
	}
	return locales.ToastReadOnlyBody()
}

// refuseReadOnlyFor tells the user why nothing happened to a read-only item,
// and returns false for a guard's early return.
func (a *app) refuseReadOnlyFor(c vault.Cipher) bool {
	a.toast(locales.ToastReadOnlyTitle(), readOnlyBodyFor(c), "")
	return false
}

// canEditCipher is the guard for editing a cipher or its attachments: refuses
// both unsupported cipher types and view-only organization ciphers.
func (a *app) canEditCipher(c vault.Cipher) bool {
	if c.ReadOnly() {
		return a.refuseReadOnlyFor(c)
	}
	if !c.CanEdit() {
		a.toast(locales.ToastPermissionDeniedTitle(), locales.DetailNoEditPermission(), "")
		return false
	}
	return true
}

// canDeleteCipher is the guard for trashing or permanently deleting a cipher.
func (a *app) canDeleteCipher(c vault.Cipher) bool {
	if c.ReadOnly() {
		return a.refuseReadOnlyFor(c)
	}
	if !c.CanDeleteIn(a.slotVaultPeek(a.slotForCipher(c.ID))) {
		a.toast(locales.ToastPermissionDeniedTitle(), locales.DetailNoDeletePermission(), "")
		return false
	}
	return true
}

// canRestoreCipher is the guard for restoring a trashed cipher.
func (a *app) canRestoreCipher(c vault.Cipher) bool {
	if c.ReadOnly() {
		return a.refuseReadOnlyFor(c)
	}
	if !c.CanRestoreIn(a.slotVaultPeek(a.slotForCipher(c.ID))) {
		a.toast(locales.ToastPermissionDeniedTitle(), locales.DetailNoDeletePermission(), "")
		return false
	}
	return true
}

// canCloneCipher is the guard for cloning a cipher: refuses unsupported types
// and items whose passwords are hidden by the organization.
func (a *app) canCloneCipher(c vault.Cipher) bool {
	if c.ReadOnly() {
		return a.refuseReadOnlyFor(c)
	}
	if !c.CanClone() {
		a.toast(locales.ToastPermissionDeniedTitle(), locales.DetailHiddenNoClone(), "")
		return false
	}
	return true
}

// canArchiveCipher is the guard for archiving or unarchiving a cipher:
// refuses unsupported cipher types, trashed items, and view-only organization
// ciphers.
func (a *app) canArchiveCipher(c vault.Cipher) bool {
	if c.ReadOnly() {
		return a.refuseReadOnlyFor(c)
	}
	if !c.CanArchive() {
		a.toast(locales.ToastPermissionDeniedTitle(), locales.DetailNoArchivePermission(), "")
		return false
	}
	return true
}

// noteReadOnlySkipped says that a bulk action left unsupported items out.
func (a *app) noteReadOnlySkipped(skipped bool) {
	if skipped {
		a.toast(locales.ToastReadOnlyTitle(), locales.BulkReadOnlySkipped(), "")
	}
}

// noteBulkSkipped notifies the user when a bulk action skipped unsupported or
// permission-restricted items.
func (a *app) noteBulkSkipped(skippedReadOnly, skippedPerm bool) {
	if skippedReadOnly {
		a.toast(locales.ToastReadOnlyTitle(), locales.BulkReadOnlySkipped(), "")
	} else if skippedPerm {
		a.toast(locales.ToastPermissionDeniedTitle(), locales.BulkPermissionSkipped(), "")
	}
}
