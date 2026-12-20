package app

import (
	"vanguard/internal/vault"
	"vanguard/locales"
)

// readOnlyCount returns how many ciphers in ids this version cannot edit:
// their type is newer than it understands (see vault.Cipher.ReadOnly), so
// their payload was never decrypted and writing them back would drop it.
// They stay visible, searchable and favorite-able, but edits, moves,
// trashes, deletes, clones, exports and attachment changes skip them.
func (a *app) readOnlyCount(ids []string) int {
	v := a.vault.Peek()
	n := 0
	for _, id := range ids {
		if c := v.ByID(id); c.ID != "" && c.ReadOnly() {
			n++
		}
	}
	return n
}

// writableIDs keeps only the IDs of ciphers this version can change, and
// reports whether any read-only item was left out so the caller can say so.
func (a *app) writableIDs(ids []string) (out []string, skipped bool) {
	v := a.vault.Peek()
	for _, id := range ids {
		c := v.ByID(id)
		if c.ID == "" {
			continue
		}
		if c.ReadOnly() {
			skipped = true
			continue
		}
		out = append(out, id)
	}
	return out, skipped
}

// refuseReadOnly tells the user why nothing happened to a read-only item,
// and returns false for a guard's early return.
func (a *app) refuseReadOnly() bool {
	a.toast(locales.ToastReadOnlyTitle(), locales.ToastReadOnlyBody(), "")
	return false
}

// canEditCipher is the guard of a single-item action: false for a
// read-only item, with the reason shown.
func (a *app) canEditCipher(c vault.Cipher) bool {
	if !c.ReadOnly() {
		return true
	}
	return a.refuseReadOnly()
}

// noteReadOnlySkipped says that a bulk action left read-only items out,
// when it did.
func (a *app) noteReadOnlySkipped(skipped bool) {
	if skipped {
		a.toast(locales.ToastReadOnlyTitle(), locales.BulkReadOnlySkipped(), "")
	}
}
