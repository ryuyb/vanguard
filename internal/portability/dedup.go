package portability

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"vanguard/internal/vault"
)

// PlanImport compares bundle against the existing vault, computing duplicate
// item indices, type counts, and the exact set of new vs reused folders.
func PlanImport(existing vault.Vault, bundle *ImportBundle, targetFolder string, skipDuplicates bool) ImportPlan {
	plan := ImportPlan{
		Bundle:           bundle,
		TargetFolder:     normalizeFolderPath(targetFolder),
		SkipDuplicates:   skipDuplicates,
		DuplicateIndices: map[int]bool{},
	}
	if bundle == nil {
		return plan
	}

	existingFP := make(map[string]bool, len(existing.Ciphers))
	for _, c := range existing.Ciphers {
		if c.Deleted() {
			continue
		}
		existingFP[cipherFingerprint(c)] = true
	}

	existingFolders := make(map[string]bool, len(existing.Folders))
	for _, f := range existing.Folders {
		existingFolders[f.Name] = true
	}

	// Track duplicates and type counts.
	for i, it := range bundle.Items {
		plan.Counts.Add(it.Cipher.Type)
		if existingFP[cipherFingerprint(it.Cipher)] {
			plan.DuplicateIndices[i] = true
			plan.DuplicateCount++
		}
	}

	// Collect all needed folder paths (including intermediate parent levels).
	needed := map[string]bool{}
	addFolderPath := func(raw string) {
		p := resolveItemFolderPath(raw, plan.TargetFolder)
		if p == "" {
			return
		}
		levels := vault.FolderSegments(p)
		for i := range levels {
			needed[strings.Join(levels[:i+1], "/")] = true
		}
	}
	for _, f := range bundle.Folders {
		addFolderPath(f)
	}
	for i, it := range bundle.Items {
		if skipDuplicates && plan.DuplicateIndices[i] {
			continue
		}
		plan.ToImportCount++
		plan.AttachmentCount += len(it.Attachments)
		addFolderPath(it.FolderPath)
	}

	for p := range needed {
		if existingFolders[p] {
			plan.ReusedFolders = append(plan.ReusedFolders, p)
		} else {
			plan.NewFolders = append(plan.NewFolders, p)
		}
	}
	// Sort parent paths before child paths (shorter depth first, then alphabetical).
	sortFolderPaths(plan.NewFolders)
	sortFolderPaths(plan.ReusedFolders)
	return plan
}

// ResolveFolderPath combines an item's source folder path with an optional
// target folder prefix.
func ResolveFolderPath(itemFolder, targetFolder string) string {
	return resolveItemFolderPath(itemFolder, normalizeFolderPath(targetFolder))
}

func resolveItemFolderPath(itemFolder, normTarget string) string {
	itemNorm := normalizeFolderPath(itemFolder)
	switch {
	case normTarget == "":
		return itemNorm
	case itemNorm == "":
		return normTarget
	default:
		return normTarget + "/" + itemNorm
	}
}

func sortFolderPaths(paths []string) {
	slices.SortFunc(paths, func(a, b string) int {
		da := strings.Count(a, "/")
		db := strings.Count(b, "/")
		if da != db {
			return da - db
		}
		return strings.Compare(strings.ToLower(a), strings.ToLower(b))
	})
}

// PlannedItems returns the slice of items to import according to plan, with
// each item's FolderPath resolved against plan.TargetFolder.
func PlannedItems(plan ImportPlan) []ImportItem {
	if plan.Bundle == nil {
		return nil
	}
	out := make([]ImportItem, 0, plan.ToImportCount)
	for i, it := range plan.Bundle.Items {
		if plan.SkipDuplicates && plan.DuplicateIndices[i] {
			continue
		}
		cp := it
		cp.FolderPath = resolveItemFolderPath(it.FolderPath, plan.TargetFolder)
		out = append(out, cp)
	}
	return out
}

// ApplyImportLocal merges plan directly into an in-memory vault.Vault (used by
// offline/local test vaults when no remote Bitwarden session is connected).
func ApplyImportLocal(v vault.Vault, plan ImportPlan) (vault.Vault, int, int) {
	return ApplyImportLocalWithAttachments(v, plan, nil)
}

// ApplyImportLocalWithAttachments merges plan into v and invokes onAttachment
// for every imported attachment binary.
func ApplyImportLocalWithAttachments(
	v vault.Vault,
	plan ImportPlan,
	onAttachment func(cipherID, attID string, data []byte),
) (vault.Vault, int, int) {
	for _, p := range plan.NewFolders {
		v = v.AddFolder(p)
	}
	items := PlannedItems(plan)
	imported := 0
	for _, it := range items {
		c := it.Cipher
		c.ID = ""
		if it.FolderPath != "" {
			if f, ok := v.FolderByPath(it.FolderPath); ok {
				c.FolderID = f.ID
			}
		}
		var stored vault.Cipher
		v, stored = v.Add(c)
		if len(it.Attachments) > 0 {
			atts := make([]vault.Attachment, 0, len(it.Attachments))
			for idx, ia := range it.Attachments {
				attID := stored.ID + "-att-" + string(rune('1'+idx))
				if idx >= 9 {
					attID = stored.ID + "-att-" + hex.EncodeToString([]byte{byte(idx)})
				}
				atts = append(atts, vault.Attachment{
					ID:       attID,
					FileName: ia.FileName,
					Size:     int64(len(ia.Data)),
				})
				if onAttachment != nil {
					onAttachment(stored.ID, attID, ia.Data)
				}
			}
			stored.Attachments = atts
			v = v.Put(stored)
		}
		imported++
	}
	skipped := 0
	if plan.SkipDuplicates {
		skipped = plan.DuplicateCount
	}
	return v, imported, skipped
}

// cipherFingerprint builds a stable content hash for duplicate detection across
// re-imports of the same backup file.
func cipherFingerprint(c vault.Cipher) string {
	h := sha256.New()
	write := func(parts ...string) {
		for _, p := range parts {
			h.Write([]byte(strings.TrimSpace(p)))
			h.Write([]byte{0})
		}
	}
	//nolint:gosec // G115: cipher types are 1-8, so '0'+type is a single digit
	write(string(rune('0'+int(c.Type))), strings.ToLower(strings.TrimSpace(c.Name)))
	switch c.Type {
	case vault.TypeLogin:
		if c.Login != nil {
			primaryURI := ""
			if len(c.Login.URIs) > 0 {
				primaryURI = strings.ToLower(strings.TrimRight(strings.TrimSpace(c.Login.URIs[0].URI), "/"))
			}
			write(c.Login.Username, c.Login.Password, c.Login.TOTP, primaryURI)
		}
	case vault.TypeNote:
		write(c.Notes)
	case vault.TypeCard:
		if c.Card != nil {
			write(c.Card.CardholderName, c.Card.Brand, c.Card.Number, c.Card.ExpMonth, c.Card.ExpYear, c.Card.Code)
		}
	case vault.TypeIdentity:
		if c.Identity != nil {
			i := c.Identity
			write(i.FirstName, i.LastName, i.Email, i.Phone, i.Username, i.SSN, i.PassportNumber, i.LicenseNumber)
		}
	case vault.TypeSSHKey:
		if c.SSHKey != nil {
			write(c.SSHKey.PrivateKey, c.SSHKey.PublicKey, c.SSHKey.KeyFingerprint)
		}
	case vault.TypeBankAccount:
		if b := c.BankAccount; b != nil {
			write(b.BankName, b.NameOnAccount, b.AccountType, b.AccountNumber, b.RoutingNumber,
				b.BranchNumber, b.PIN, b.SwiftCode, b.IBAN, b.BankContactPhone)
		}
	case vault.TypeDriversLicense:
		if d := c.DriversLicense; d != nil {
			write(d.FirstName, d.MiddleName, d.LastName, d.DateOfBirth, d.LicenseNumber,
				d.IssuingCountry, d.IssuingState, d.IssueDate, d.ExpirationDate,
				d.IssuingAuthority, d.LicenseClass)
		}
	case vault.TypePassport:
		if p := c.Passport; p != nil {
			write(p.Surname, p.GivenName, p.DateOfBirth, p.Sex, p.BirthPlace, p.Nationality,
				p.IssuingCountry, p.PassportNumber, p.PassportType, p.NationalIdentificationNumber,
				p.IssuingAuthority, p.IssueDate, p.ExpirationDate)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}
